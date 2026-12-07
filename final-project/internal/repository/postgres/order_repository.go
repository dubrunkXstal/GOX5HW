package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"example.com/order-service/internal/order"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type OrderRepository struct {
	pool *pgxpool.Pool
}

func NewOrderRepository(pool *pgxpool.Pool) *OrderRepository {
	return &OrderRepository{pool: pool}
}

func (r *OrderRepository) Create(ctx context.Context, value order.Order) (order.Order, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return order.Order{}, err
	}
	defer tx.Rollback(ctx)

	err = tx.QueryRow(ctx,
		`INSERT INTO orders (total_price, status, created_at)
		 VALUES ($1, $2, $3)
		 RETURNING id`, value.TotalPrice, value.Status, value.CreatedAt).Scan(&value.ID)

	if err != nil {
		return order.Order{}, err
	}

	for position, item := range value.Items {
		_, err = tx.Exec(ctx,
			`INSERT INTO order_items (order_id, position, name, quantity, price)
			 VALUES ($1, $2, $3, $4, $5)`, value.ID, position, item.Name, item.Quantity, item.Price)

		if err != nil {
			return order.Order{}, err
		}
	}

	for sequence, change := range value.History {
		_, err = tx.Exec(ctx,
			`INSERT INTO order_status_history (order_id, sequence, changed_at, status)
			 VALUES ($1, $2, $3, $4)`, value.ID, sequence, change.ChangedAt, change.Status)

		if err != nil {
			return order.Order{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return order.Order{}, err
	}

	return cloneOrder(value), nil
}

func (r *OrderRepository) GetByID(ctx context.Context, id int64) (order.Order, error) {
	row := r.pool.QueryRow(ctx,
		`SELECT id, total_price, status, created_at
		 FROM orders
		 WHERE id = $1`, id)

	var get order.Order

	err := row.Scan(&get.ID, &get.TotalPrice, &get.Status, &get.CreatedAt)

	if errors.Is(err, pgx.ErrNoRows) {
		return order.Order{}, order.ErrOrderNotFound
	}

	if err != nil {
		return order.Order{}, err
	}

	if get.Items, err = r.getItems(ctx, id); err != nil {
		return order.Order{}, err
	}

	return get, nil
}

func (r *OrderRepository) List(ctx context.Context) ([]order.Order, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT o.id, o.total_price, o.status, o.created_at,
       			i.position, i.name, i.quantity, i.price
		FROM orders AS o
		LEFT JOIN order_items AS i ON i.order_id = o.id
		ORDER BY o.id, i.position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	orders := make([]order.Order, 0)

	for rows.Next() {
		var current order.Order
		var position *int32
		var name *string
		var quantity, price *int64

		if err := rows.Scan(
			&current.ID, &current.TotalPrice, &current.Status, &current.CreatedAt,
			&position, &name, &quantity, &price,
		); err != nil {
			return nil, err
		}

		if len(orders) == 0 || orders[len(orders)-1].ID != current.ID {
			current.Items = make([]order.Item, 0)
			orders = append(orders, current)
		}

		if position != nil {
			last := &orders[len(orders)-1]
			last.Items = append(last.Items, order.Item{
				Name:     *name,
				Quantity: int(*quantity),
				Price:    *price,
			})
		}
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return orders, nil
}

func (r *OrderRepository) Update(ctx context.Context, value order.Order) (order.Order, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return order.Order{}, err
	}
	defer tx.Rollback(ctx)

	var current order.Status
	err = tx.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1 FOR UPDATE`, value.ID).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return order.Order{}, order.ErrOrderNotFound
	}
	if err != nil {
		return order.Order{}, err
	}

	allowed := (current == order.StatusNew && (value.Status == order.StatusProcessing || value.Status == order.StatusCancelled)) ||
		(current == order.StatusProcessing && (value.Status == order.StatusCompleted || value.Status == order.StatusCancelled))
	if !allowed {
		return order.Order{}, order.ErrInvalidStatusTransition
	}
	if len(value.History) == 0 || value.History[len(value.History)-1].Status != value.Status {
		return order.Order{}, fmt.Errorf("missing status change for order %d", value.ID)
	}
	change := value.History[len(value.History)-1]
	_, err = tx.Exec(ctx, `UPDATE orders SET status = $1 WHERE id = $2`, value.Status, value.ID)
	if err != nil {
		return order.Order{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO order_status_history (order_id, sequence, status, changed_at)
		SELECT $1, COALESCE(MAX(sequence), -1) + 1, $2, $3
		FROM order_status_history WHERE order_id = $1`, value.ID, change.Status, change.ChangedAt)
	if err != nil {
		return order.Order{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return order.Order{}, err
	}
	return cloneOrder(value), nil
}

func (r *OrderRepository) History(ctx context.Context, id int64) ([]order.StatusChange, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT status, changed_at
		 FROM order_status_history
		 WHERE order_id = $1
		 ORDER BY sequence`, id)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var history []order.StatusChange

	for rows.Next() {
		var change order.StatusChange

		if err := rows.Scan(&change.Status, &change.ChangedAt); err != nil {
			return nil, err
		}

		history = append(history, change)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(history) == 0 {
		return nil, order.ErrOrderNotFound
	}

	return history, nil
}

func (r *OrderRepository) getItems(ctx context.Context, id int64) ([]order.Item, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT name, quantity, price
		 FROM order_items
		 WHERE order_id = $1
		 ORDER BY position`, id)
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	var items []order.Item

	for rows.Next() {
		var item order.Item

		if err := rows.Scan(&item.Name, &item.Quantity, &item.Price); err != nil {
			return nil, err
		}

		items = append(items, item)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(items) == 0 {
		return nil, fmt.Errorf("order %d has no items", id)
	}

	return items, nil
}

func cloneOrder(value order.Order) order.Order {
	clone := value

	clone.Items = slices.Clone(value.Items)
	clone.History = slices.Clone(value.History)

	return clone
}
