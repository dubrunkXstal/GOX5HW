package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	_ "example.com/order-service/docs"
	httpSwagger "github.com/swaggo/http-swagger/v2"

	"example.com/order-service/internal/order"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/go-chi/chi/v5"
)

type OrderService interface {
	Create(ctx context.Context, input order.CreateOrderInput) (order.Order, error)
	GetByID(ctx context.Context, id int64) (order.Order, error)
	List(ctx context.Context) ([]order.Order, error)
	UpdateStatus(ctx context.Context, id int64, status order.Status) (order.Order, error)
	History(ctx context.Context, id int64) ([]order.StatusChange, error)
}

type Handler struct {
	service OrderService
}

// @Summary Create an order
// @Description Provide at least one item with a nonempty name, positive quantity, and positive price in minor currency units. The new order starts in status new.
// @Tags orders
// @Accept json
// @Produce json
// @Param order body order.CreateOrderInput true "Order items"
// @Success 201 {object} order.Order
// @Failure 400 {object} errorResponse "Malformed JSON or invalid order items"
// @Failure 500 {object} errorResponse "Internal server error"
// @Router /api/v1/orders [post]
func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	var input order.CreateOrderInput

	if !decodeBody(w, r, &input) {
		return
	}

	created, err := h.service.Create(r.Context(), input)

	if err != nil {
		writeServiceError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, created)
}

func NewRouter(service OrderService, logger *slog.Logger) http.Handler {
	h := &Handler{service: service}
	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(requestLoggingMiddleware(logger))
	router.Use(recoveryMiddleware(logger))

	router.Get("/health", h.health)
	router.Get("/swagger/*", httpSwagger.WrapHandler)

	router.Route("/api/v1/orders", func(r chi.Router) {
		r.Post("/", h.createOrder)
		r.Get("/", h.listOrders)
		r.Get("/{id}", h.getOrder)
		r.Patch("/{id}/status", h.updateStatus)
		r.Get("/{id}/history", h.history)
	})

	return router
}

// @Summary Check service health
// @Tags health
// @Produce json
// @Success 200 {object} map[string]string "Service status: ok"
// @Router /health [get]
func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// @Summary List orders in creation order
// @Tags orders
// @Produce json
// @Success 200 {array} order.Order
// @Failure 500 {object} errorResponse "Internal server error"
// @Router /api/v1/orders [get]
func (h *Handler) listOrders(w http.ResponseWriter, r *http.Request) {
	orders, err := h.service.List(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, orders)
}

// @Summary Get an order by ID
// @Tags orders
// @Produce json
// @Param id path int64 true "Order ID" minimum(1)
// @Success 200 {object} order.Order
// @Failure 400 {object} errorResponse "Invalid order ID"
// @Failure 404 {object} errorResponse "Order not found"
// @Failure 500 {object} errorResponse "Internal server error"
// @Router /api/v1/orders/{id} [get]
func (h *Handler) getOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := readOrderID(w, r)
	if !ok {
		return
	}
	value, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

// @Summary Change an order's status
// @Description A new order can move to processing or cancelled. A processing order can move to completed or cancelled. Completed and cancelled orders are final.
// @Tags orders
// @Accept json
// @Produce json
// @Param id path int64 true "Order ID" minimum(1)
// @Param input body order.UpdateStatusInput true "Requested status"
// @Success 200 {object} order.Order
// @Failure 400 {object} errorResponse "Invalid order ID, malformed JSON, or unknown status"
// @Failure 404 {object} errorResponse "Order not found"
// @Failure 409 {object} errorResponse "Status transition is not allowed"
// @Failure 500 {object} errorResponse "Internal server error"
// @Router /api/v1/orders/{id}/status [patch]
func (h *Handler) updateStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := readOrderID(w, r)
	if !ok {
		return
	}
	var input order.UpdateStatusInput
	if !decodeBody(w, r, &input) {
		return
	}
	updated, err := h.service.UpdateStatus(r.Context(), id, input.Status)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// @Summary Get an order's status history in chronological order
// @Tags orders
// @Produce json
// @Param id path int64 true "Order ID" minimum(1)
// @Success 200 {array} order.StatusChange
// @Failure 400 {object} errorResponse "Invalid order ID"
// @Failure 404 {object} errorResponse "Order not found"
// @Failure 500 {object} errorResponse "Internal server error"
// @Router /api/v1/orders/{id}/history [get]
func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	id, ok := readOrderID(w, r)
	if !ok {
		return
	}
	changes, err := h.service.History(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, changes)
}

func readOrderID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid order ID", Code: "INVALID_ORDER_ID"})
		return 0, false
	}
	return id, true
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	if dec.Decode(dst) != nil || dec.Decode(&json.RawMessage{}) != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON body", Code: "INVALID_JSON"})
		return false
	}
	return true
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, order.ErrInvalidOrder):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid order", Code: "INVALID_ORDER"})
	case errors.Is(err, order.ErrInvalidStatus):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid status", Code: "INVALID_STATUS"})
	case errors.Is(err, order.ErrOrderNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "order not found", Code: "ORDER_NOT_FOUND"})
	case errors.Is(err, order.ErrInvalidStatusTransition):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "status transition is not allowed", Code: "INVALID_STATUS_TRANSITION"})
	default:
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal server error", Code: "INTERNAL_ERROR"})
	}
}

type errorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
