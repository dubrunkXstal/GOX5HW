package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/require"
)

func newTestRouter() http.Handler {
	repo := memory.NewOrderRepository()
	svc := service.NewOrderService(repo)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return handler.NewRouter(svc, logger)
}

func TestHealth(t *testing.T) {
	router := newTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.JSONEq(t, `{"status":"ok"}`, rec.Body.String())
}

func TestListOrdersStartsEmpty(t *testing.T) {
	router := newTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/orders", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `[]`, rec.Body.String())
}

const ordersPath = "/api/v1/orders"

func requestJSON(t *testing.T, router http.Handler, method, path, body string, wantStatus int) string {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, wantStatus, rec.Code, "%s %s: %s", method, path, rec.Body.String())
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	return rec.Body.String()
}

func TestOrderLifecycle(t *testing.T) {
	router := newTestRouter()
	const items = `[{"name":"Tea","quantity":2,"price":100},{"name":"Milk","quantity":1,"price":50}]`
	created := requestJSON(t, router, "POST", ordersPath, `{"items":`+items+`}`, 201)
	var fields struct {
		ID        int64     `json:"id"`
		CreatedAt time.Time `json:"created_at"`
	}
	require.NoError(t, json.Unmarshal([]byte(created), &fields))
	require.Positive(t, fields.ID)
	require.False(t, fields.CreatedAt.IsZero())
	const shape = `{"id":%d,"created_at":%q,"items":%s,"total_price":250,"status":%q}`
	stamp := fields.CreatedAt.Format(time.RFC3339Nano)
	require.JSONEq(t, fmt.Sprintf(shape, fields.ID, stamp, items, "new"), created)
	path := fmt.Sprintf("%s/%d", ordersPath, fields.ID)
	require.JSONEq(t, created, requestJSON(t, router, "GET", path, "", 200))
	require.JSONEq(t, "["+created+"]", requestJSON(t, router, "GET", ordersPath, "", 200))
	initial := fmt.Sprintf(`[{"status":"new","changed_at":%q}]`, stamp)
	require.JSONEq(t, initial, requestJSON(t, router, "GET", path+"/history", "", 200))
	rejected := requestJSON(t, router, "PATCH", path+"/status", `{"status":"completed"}`, 409)
	require.JSONEq(t, `{"error":"status transition is not allowed","code":"INVALID_STATUS_TRANSITION"}`, rejected)
	require.JSONEq(t, initial, requestJSON(t, router, "GET", path+"/history", "", 200))
	updated := requestJSON(t, router, "PATCH", path+"/status", `{"status":"processing"}`, 200)
	require.JSONEq(t, fmt.Sprintf(shape, fields.ID, stamp, items, "processing"), updated)
	require.JSONEq(t, updated, requestJSON(t, router, "GET", path, "", 200))
	checkUpdatedHistory(t, requestJSON(t, router, "GET", path+"/history", "", 200), fields.CreatedAt)
}

func checkUpdatedHistory(t *testing.T, body string, createdAt time.Time) {
	t.Helper()
	var entries []struct {
		Status    string    `json:"status"`
		ChangedAt time.Time `json:"changed_at"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &entries))
	require.Len(t, entries, 2)
	require.Equal(t, "new", entries[0].Status)
	require.True(t, createdAt.Equal(entries[0].ChangedAt))
	require.Equal(t, "processing", entries[1].Status)
	require.False(t, entries[1].ChangedAt.Before(entries[0].ChangedAt))
}

type failingListService struct{ handler.OrderService }

func (failingListService) List(context.Context) ([]order.Order, error) {
	return nil, errors.New("private storage failure")
}

func TestListInternalError(t *testing.T) {
	router := handler.NewRouter(failingListService{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	body := requestJSON(t, router, http.MethodGet, ordersPath, "", http.StatusInternalServerError)
	require.JSONEq(t, `{"error":"internal server error","code":"INTERNAL_ERROR"}`, body)
}

func TestOrderErrors(t *testing.T) {
	cases := []struct {
		name, method, suffix, body string
		status                     int
		code, message              string
	}{
		{"invalid patch ID", "PATCH", "/0/status", `{"status":"processing"}`, 400, "INVALID_ORDER_ID", "invalid order ID"},
		{"invalid history ID", "GET", "/-1/history", "", 400, "INVALID_ORDER_ID", "invalid order ID"},
		{"extra JSON value", "POST", "", `{"items":[]} {}`, 400, "INVALID_JSON", "invalid JSON body"},
		{"malformed create", "POST", "", `{`, 400, "INVALID_JSON", "invalid JSON body"},
		{"empty order", "POST", "", `{"items":[]}`, 400, "INVALID_ORDER", "invalid order"},
		{"invalid item", "POST", "", `{"items":[{"name":"Tea","quantity":0,"price":10}]}`, 400, "INVALID_ORDER", "invalid order"},
		{"invalid ID", "GET", "/abc", "", 400, "INVALID_ORDER_ID", "invalid order ID"},
		{"malformed patch", "PATCH", "/99/status", `{`, 400, "INVALID_JSON", "invalid JSON body"},
		{"unknown status", "PATCH", "/99/status", `{"status":"shipped"}`, 400, "INVALID_STATUS", "invalid status"},
		{"missing order", "GET", "/99", "", 404, "ORDER_NOT_FOUND", "order not found"},
		{"missing status target", "PATCH", "/99/status", `{"status":"processing"}`, 404, "ORDER_NOT_FOUND", "order not found"},
		{"missing history", "GET", "/99/history", "", 404, "ORDER_NOT_FOUND", "order not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := requestJSON(t, newTestRouter(), tc.method, ordersPath+tc.suffix, tc.body, tc.status)
			require.JSONEq(t, fmt.Sprintf(`{"error":%q,"code":%q}`, tc.message, tc.code), body)
		})
	}
}
