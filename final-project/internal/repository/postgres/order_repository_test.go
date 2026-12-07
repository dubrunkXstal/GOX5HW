package postgres_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/postgres"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func testPool(t *testing.T, ctx context.Context) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	admin, err := postgres.OpenPool(ctx, url)
	require.NoError(t, err)
	t.Cleanup(admin.Close)

	var suffix [8]byte
	_, err = rand.Read(suffix[:])
	require.NoError(t, err)
	schema := fmt.Sprintf("orders_test_%x", suffix)
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		require.NoError(t, err)
	})

	config := admin.Config()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	files, err := filepath.Glob("../../../migrations/*.up.sql")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, file := range files {
		sql, err := os.ReadFile(file)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(sql))
		require.NoError(t, err, file)
	}
	return pool
}

func sampleOrder() order.Order {
	created := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	return order.Order{
		Items:      []order.Item{{Name: "Tea", Quantity: 2, Price: 100}, {Name: "Milk", Quantity: 1, Price: 50}},
		TotalPrice: 250, Status: order.StatusNew, CreatedAt: created,
		History: []order.StatusChange{{Status: order.StatusNew, ChangedAt: created}},
	}
}

func TestCreatePersistsOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	repo := postgres.NewOrderRepository(testPool(t, ctx))
	want := sampleOrder()
	created, err := repo.Create(ctx, want)
	require.NoError(t, err)
	require.Positive(t, created.ID)

	got, err := repo.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, created.ID, got.ID)
	require.Equal(t, want.Items, got.Items)
	require.Equal(t, want.TotalPrice, got.TotalPrice)
	require.Equal(t, want.Status, got.Status)
	require.True(t, want.CreatedAt.Equal(got.CreatedAt))

	history, err := repo.History(ctx, created.ID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Equal(t, order.StatusNew, history[0].Status)
	require.True(t, want.CreatedAt.Equal(history[0].ChangedAt))
}

func TestListGroupsItemsByOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	repo := postgres.NewOrderRepository(testPool(t, ctx))
	got, err := repo.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []order.Order{}, got)

	first, err := repo.Create(ctx, sampleOrder())
	require.NoError(t, err)
	coffee := sampleOrder()
	coffee.Items = []order.Item{{Name: "Coffee", Quantity: 3, Price: 90}}
	coffee.TotalPrice = 270
	second, err := repo.Create(ctx, coffee)
	require.NoError(t, err)

	got, err = repo.List(ctx)
	require.NoError(t, err)
	require.Len(t, got, 2)
	for i, want := range []order.Order{first, second} {
		require.Equal(t, want.ID, got[i].ID)
		require.Equal(t, want.Items, got[i].Items)
		require.Equal(t, want.TotalPrice, got[i].TotalPrice)
		require.Equal(t, want.Status, got[i].Status)
		require.True(t, want.CreatedAt.Equal(got[i].CreatedAt))
	}
}

func TestConcurrentTerminalTransitions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	repo := postgres.NewOrderRepository(testPool(t, ctx))
	created, err := repo.Create(ctx, sampleOrder())
	require.NoError(t, err)
	processing, err := repo.Update(ctx, nextStatus(created, order.StatusProcessing))
	require.NoError(t, err)

	type result struct {
		status order.Status
		err    error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for _, status := range []order.Status{order.StatusCompleted, order.StatusCancelled} {
		go func(update order.Order) {
			<-start
			_, err := repo.Update(ctx, update)
			results <- result{update.Status, err}
		}(nextStatus(processing, status))
	}
	close(start)
	winner, loser := <-results, <-results
	if winner.err != nil {
		winner, loser = loser, winner
	}
	require.NoError(t, winner.err)
	require.ErrorIs(t, loser.err, order.ErrInvalidStatusTransition)

	stored, err := repo.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, winner.status, stored.Status)
	history, err := repo.History(ctx, created.ID)
	require.NoError(t, err)
	require.Len(t, history, 3)
	require.Equal(t, order.StatusNew, history[0].Status)
	require.Equal(t, order.StatusProcessing, history[1].Status)
	require.Equal(t, winner.status, history[2].Status)
}

func nextStatus(value order.Order, status order.Status) order.Order {
	value.Status = status
	value.History = append(slices.Clone(value.History), order.StatusChange{Status: status, ChangedAt: time.Now()})
	return value
}

func TestUpdateRollsBackWhenHistoryInsertFails(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool := testPool(t, ctx)
	repo := postgres.NewOrderRepository(pool)
	created, err := repo.Create(ctx, sampleOrder())
	require.NoError(t, err)
	original, err := repo.History(ctx, created.ID)
	require.NoError(t, err)
	require.Len(t, original, 1)
	require.Equal(t, order.StatusNew, original[0].Status)

	_, err = pool.Exec(ctx, `ALTER TABLE order_status_history
		ADD CONSTRAINT test_reject_processing CHECK (status <> 'processing')`)
	require.NoError(t, err)
	created.Status = order.StatusProcessing
	created.History = append(created.History, order.StatusChange{Status: created.Status, ChangedAt: created.CreatedAt.Add(time.Second)})
	_, err = repo.Update(ctx, created)
	var dbErr *pgconn.PgError
	require.ErrorAs(t, err, &dbErr)
	require.Equal(t, "23514", dbErr.Code)
	require.Equal(t, "test_reject_processing", dbErr.ConstraintName)

	stored, err := repo.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, order.StatusNew, stored.Status)
	history, err := repo.History(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, original, history)
}

func TestCreateRollsBackOnConstraintFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool := testPool(t, ctx)
	repo := postgres.NewOrderRepository(pool)
	for name, invalidate := range map[string]func(*order.Order){
		"second item": func(o *order.Order) { o.Items[1].Quantity = 0 },
		"history":     func(o *order.Order) { o.History[0].Status = "unknown" },
	} {
		t.Run(name, func(t *testing.T) {
			value := sampleOrder()
			invalidate(&value)
			_, err := repo.Create(ctx, value)
			var dbErr *pgconn.PgError
			require.ErrorAs(t, err, &dbErr)
			require.Equal(t, "23514", dbErr.Code)

			var orders, items, history int
			err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM orders),
				(SELECT count(*) FROM order_items), (SELECT count(*) FROM order_status_history)`).Scan(&orders, &items, &history)
			require.NoError(t, err)
			require.Zero(t, orders)
			require.Zero(t, items)
			require.Zero(t, history)
		})
	}
}
