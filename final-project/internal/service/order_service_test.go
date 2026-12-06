package service_test

import (
	"context"
	"testing"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/require"
)

type fakeRepository struct {
	stored       order.Order
	createCalled bool
	updateCalled bool
}

func (f *fakeRepository) Create(_ context.Context, value order.Order) (order.Order, error) {
	f.createCalled = true
	value.ID = 42
	f.stored = value
	return value, nil
}

func (f *fakeRepository) GetByID(_ context.Context, id int64) (order.Order, error) {
	if f.stored.ID == 0 || f.stored.ID != id {
		return order.Order{}, order.ErrOrderNotFound
	}
	return f.stored, nil
}

func (f *fakeRepository) List(_ context.Context) ([]order.Order, error) {
	if f.stored.ID == 0 {
		return []order.Order{}, nil
	}
	return []order.Order{f.stored}, nil
}

func (f *fakeRepository) Update(_ context.Context, value order.Order) (order.Order, error) {
	f.updateCalled = true
	f.stored = value
	return value, nil
}

func (f *fakeRepository) History(_ context.Context, id int64) ([]order.StatusChange, error) {
	if f.stored.ID == id {
		return f.stored.History, nil
	}

	return nil, order.ErrOrderNotFound
}

func TestCreateOrder(t *testing.T) {
	repo := &fakeRepository{}
	svc := service.NewOrderService(repo)
	items := []order.Item{{Name: "Tea", Quantity: 2, Price: 100}, {Name: "Milk", Quantity: 1, Price: 50}}
	got, err := svc.Create(context.Background(), order.CreateOrderInput{Items: items})
	require.NoError(t, err)
	require.True(t, repo.createCalled)
	require.Equal(t, repo.stored, got)
	require.EqualValues(t, 42, got.ID)
	require.Equal(t, items, got.Items)
	require.EqualValues(t, 250, got.TotalPrice)
	require.Equal(t, order.StatusNew, got.Status)
	require.False(t, got.CreatedAt.IsZero())
	require.Equal(t, []order.StatusChange{{Status: order.StatusNew, ChangedAt: got.CreatedAt}}, got.History)
}

func TestCreateInvalidOrder(t *testing.T) {
	cases := map[string][]order.Item{
		"no items":          nil,
		"empty name":        {{Quantity: 1, Price: 10}},
		"zero quantity":     {{Name: "Tea", Price: 10}},
		"negative quantity": {{Name: "Tea", Quantity: -1, Price: 10}},
		"zero price":        {{Name: "Tea", Quantity: 1}},
		"negative price":    {{Name: "Tea", Quantity: 1, Price: 10}, {Name: "Milk", Quantity: 1, Price: -10}},
	}
	for name, items := range cases {
		t.Run(name, func(t *testing.T) {
			repo := &fakeRepository{}
			svc := service.NewOrderService(repo)
			_, err := svc.Create(context.Background(), order.CreateOrderInput{Items: items})
			require.ErrorIs(t, err, order.ErrInvalidOrder)
			require.False(t, repo.createCalled)
		})
	}
}

func TestGetByID(t *testing.T) {
	ctx := context.Background()
	want := order.Order{ID: 42, Status: order.StatusNew}
	svc := service.NewOrderService(&fakeRepository{stored: want})
	got, err := svc.GetByID(ctx, want.ID)
	require.NoError(t, err)
	require.Equal(t, want, got)
	_, err = svc.GetByID(ctx, 99)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
}

func TestList(t *testing.T) {
	ctx := context.Background()
	repo := &fakeRepository{}
	svc := service.NewOrderService(repo)
	got, err := svc.List(ctx)
	require.NoError(t, err)
	require.Empty(t, got)
	repo.stored = order.Order{ID: 42, Status: order.StatusNew}
	got, err = svc.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []order.Order{repo.stored}, got)
}

func TestAllowedTransition(t *testing.T) {
	cases := []struct{ from, to order.Status }{
		{order.StatusNew, order.StatusProcessing},
		{order.StatusNew, order.StatusCancelled},
		{order.StatusProcessing, order.StatusCompleted},
		{order.StatusProcessing, order.StatusCancelled},
	}
	for _, tc := range cases {
		t.Run(string(tc.from)+" to "+string(tc.to), func(t *testing.T) {
			repo := &fakeRepository{stored: order.Order{ID: 42, Status: tc.from}}
			svc := service.NewOrderService(repo)
			got, err := svc.UpdateStatus(context.Background(), 42, tc.to)
			require.NoError(t, err)
			require.True(t, repo.updateCalled)
			require.Equal(t, tc.to, got.Status)
			require.Equal(t, got, repo.stored)
		})
	}
}

func TestInvalidTransition(t *testing.T) {
	all := []order.Status{order.StatusNew, order.StatusProcessing, order.StatusCompleted, order.StatusCancelled}
	forbidden := map[order.Status][]order.Status{
		order.StatusNew:        {order.StatusNew, order.StatusCompleted},
		order.StatusProcessing: {order.StatusNew, order.StatusProcessing},
		order.StatusCompleted:  all,
		order.StatusCancelled:  all,
	}
	for from, targets := range forbidden {
		for _, to := range targets {
			t.Run(string(from)+" to "+string(to), func(t *testing.T) {
				repo := &fakeRepository{stored: order.Order{ID: 42, Status: from}}
				svc := service.NewOrderService(repo)
				_, err := svc.UpdateStatus(context.Background(), 42, to)
				require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
				require.False(t, repo.updateCalled)
			})
		}
	}
}

func TestHistory(t *testing.T) {
	ctx := context.Background()
	svc := service.NewOrderService(&fakeRepository{})
	items := []order.Item{{Name: "Tea", Quantity: 1, Price: 10}}
	created, err := svc.Create(ctx, order.CreateOrderInput{Items: items})
	require.NoError(t, err)
	want := []order.Status{order.StatusNew, order.StatusProcessing, order.StatusCompleted}
	for _, status := range want[1:] {
		_, err := svc.UpdateStatus(ctx, created.ID, status)
		require.NoError(t, err)
	}
	history, err := svc.History(ctx, created.ID)
	require.NoError(t, err)
	require.Len(t, history, len(want))
	previous := created.CreatedAt
	for i, entry := range history {
		require.Equal(t, want[i], entry.Status)
		require.False(t, entry.ChangedAt.Before(previous))
		previous = entry.ChangedAt
	}

	history, err = svc.History(ctx, 99)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
	require.Nil(t, history)
}
