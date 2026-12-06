package memory

import (
	"context"
	"slices"
	"sync"

	"example.com/order-service/internal/order"
)

type OrderRepository struct {
	items  []order.Order
	nextID int64
	mu     sync.RWMutex
}

func NewOrderRepository() *OrderRepository {
	return &OrderRepository{
		items:  make([]order.Order, 0),
		nextID: 1,
	}
}

func (r *OrderRepository) Create(_ context.Context, value order.Order) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	value.ID = r.nextID
	r.nextID++

	copied := cloneOrder(value)

	r.items = append(r.items, copied)
	return copied, nil
}

func (r *OrderRepository) GetByID(_ context.Context, id int64) (order.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, item := range r.items {
		if item.ID == id {
			copied := cloneOrder(item)

			return copied, nil
		}
	}
	return order.Order{}, order.ErrOrderNotFound
}

func (r *OrderRepository) List(_ context.Context) ([]order.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	orders := make([]order.Order, len(r.items))

	for i, item := range r.items {
		orders[i] = cloneOrder(item)
	}

	return orders, nil
}

func (r *OrderRepository) Update(_ context.Context, value order.Order) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for i, item := range r.items {
		if item.ID == value.ID {
			r.items[i] = cloneOrder(value)
			return r.items[i], nil
		}
	}

	return order.Order{}, order.ErrOrderNotFound
}

func (r *OrderRepository) History(_ context.Context, id int64) ([]order.StatusChange, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, item := range r.items {
		if item.ID == id {
			return slices.Clone(item.History), nil
		}
	}
	return nil, order.ErrOrderNotFound
}

func cloneOrder(value order.Order) order.Order {
	clone := value

	clone.Items = slices.Clone(value.Items)
	clone.History = slices.Clone(value.History)

	return clone
}
