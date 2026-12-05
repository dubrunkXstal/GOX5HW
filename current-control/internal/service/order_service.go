package service

import (
	"context"
	"time"

	"example.com/order-service/internal/order"
)

type OrderService struct {
	repository order.Repository
}

func NewOrderService(repository order.Repository) *OrderService {
	return &OrderService{repository: repository}
}

func (s *OrderService) Create(ctx context.Context, input order.CreateOrderInput) (order.Order, error) {
	// TODO: validate input, calculate total, set initial status and history,
	// then save the order through the repository interface.

	if len(input.Items) == 0 {
		return order.Order{}, order.ErrInvalidOrder
	}

	totalPrice := int64(0)

	for _, item := range input.Items {
		if item.Name == "" || item.Quantity <= 0 || item.Price <= 0 {
			return order.Order{}, order.ErrInvalidOrder
		}

		totalPrice += item.Price * int64(item.Quantity)
	}

	now := time.Now()

	newOrder := order.Order{
		Items:      input.Items,
		TotalPrice: totalPrice,
		Status:     order.StatusNew,
		CreatedAt:  now,
		History: []order.StatusChange{
			{Status: order.StatusNew, ChangedAt: now},
		},
	}

	return s.repository.Create(ctx, newOrder)
}

func (s *OrderService) GetByID(ctx context.Context, id int64) (order.Order, error) {
	// TODO: implement the scenario through the repository interface.
	return s.repository.GetByID(ctx, id)
}

func (s *OrderService) List(ctx context.Context) ([]order.Order, error) {
	// TODO: implement the scenario through the repository interface.
	return s.repository.List(ctx)
}

func (s *OrderService) UpdateStatus(ctx context.Context, id int64, status order.Status) (order.Order, error) {
	// TODO: validate the requested transition, update current status and history,
	// then persist the changed order.

	if status != order.StatusNew &&
		status != order.StatusProcessing &&
		status != order.StatusCancelled &&
		status != order.StatusCompleted {
		return order.Order{}, order.ErrInvalidStatus
	}

	target, err := s.GetByID(ctx, id)

	if err != nil {
		return order.Order{}, err
	}

	switch target.Status {
	case order.StatusNew:
		if status != order.StatusProcessing && status != order.StatusCancelled {
			return order.Order{}, order.ErrInvalidStatusTransition
		}
	case order.StatusProcessing:
		if status != order.StatusCompleted && status != order.StatusCancelled {
			return order.Order{}, order.ErrInvalidStatusTransition
		}
	default:
		return order.Order{}, order.ErrInvalidStatusTransition
	}

	target.Status = status
	target.History = append(target.History, order.StatusChange{
		Status:    status,
		ChangedAt: time.Now(),
	})

	return s.repository.Update(ctx, target)
}

func (s *OrderService) History(ctx context.Context, id int64) ([]order.StatusChange, error) {
	// TODO: return status changes in chronological order.

	target, err := s.GetByID(ctx, id)

	if err != nil {
		return nil, err
	}

	return target.History, nil
}
