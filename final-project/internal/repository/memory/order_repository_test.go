package memory_test

import (
	"context"
	"testing"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/memory"
	"github.com/stretchr/testify/require"
)

func TestCreateAndList(t *testing.T) {
	ctx := context.Background()
	repo := memory.NewOrderRepository()
	all, err := repo.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []order.Order{}, all)

	first, err := repo.Create(ctx, order.Order{Status: order.StatusNew})
	require.NoError(t, err)
	second, err := repo.Create(ctx, order.Order{Status: order.StatusNew})
	require.NoError(t, err)
	require.Positive(t, first.ID)
	require.NotEqual(t, first.ID, second.ID)
	second.Status = order.StatusProcessing
	updated, err := repo.Update(ctx, second)
	require.NoError(t, err)
	require.Equal(t, second, updated)
	all, err = repo.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []order.Order{first, second}, all)
}

func TestStoredSlicesAreIsolatedFromInputAndReads(t *testing.T) {
	ctx := context.Background()
	repo := memory.NewOrderRepository()
	input := order.Order{Items: []order.Item{{Name: "Tea"}}, History: []order.StatusChange{{Status: order.StatusNew}}}
	created, err := repo.Create(ctx, input)
	require.NoError(t, err)
	input.Items[0].Name = "changed input"
	created.Items[0].Name = "changed result"
	created.History[0].Status = order.StatusCancelled

	all, err := repo.List(ctx)
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.Equal(t, "Tea", all[0].Items[0].Name)
	all[0].Items[0].Name = "changed list"
	history, err := repo.History(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, []order.StatusChange{{Status: order.StatusNew}}, history)
	history[0].Status = order.StatusCompleted
	got, err := repo.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, "Tea", got.Items[0].Name)
	require.Equal(t, order.StatusNew, got.History[0].Status)
}

func TestMissingOrder(t *testing.T) {
	ctx := context.Background()
	repo := memory.NewOrderRepository()
	_, err := repo.GetByID(ctx, 99)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
	_, err = repo.Update(ctx, order.Order{ID: 99})
	require.ErrorIs(t, err, order.ErrOrderNotFound)
	_, err = repo.History(ctx, 99)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
}
