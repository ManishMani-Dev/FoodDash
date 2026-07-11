package handler

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ManishMani-Dev/FoodDash/api-gateway/internal/middleware"
	"github.com/ManishMani-Dev/FoodDash/pkg/auth"
	"github.com/ManishMani-Dev/FoodDash/pkg/httpx"
	"github.com/ManishMani-Dev/FoodDash/proto/orderpb"
)

// ---- Orders (customer) ----

type placeOrderReq struct {
	RestaurantID string `json:"restaurant_id"`
	Lines        []struct {
		MenuItemID string `json:"menu_item_id"`
		Quantity   int32  `json:"quantity"`
	} `json:"lines"`
}

func (h *Handler) PlaceOrder(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFrom(r.Context()) // guaranteed non-nil after RequireAuth
	var req placeOrderReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid body")
		return
	}
	lines := make([]*orderpb.OrderLine, 0, len(req.Lines))
	for _, l := range req.Lines {
		lines = append(lines, &orderpb.OrderLine{MenuItemId: l.MenuItemID, Quantity: l.Quantity})
	}
	// user_id comes from the JWT, NOT the request body — clients can't order as someone else.
	res, err := h.clients.Order.PlaceOrder(r.Context(), &orderpb.PlaceOrderRequest{
		UserId: claims.UserID, RestaurantId: req.RestaurantID, Lines: lines,
	})
	if err != nil {
		httpx.Error(w, grpcToHTTP(err), grpcMessage(err))
		return
	}
	httpx.JSON(w, http.StatusCreated, res)
}

func (h *Handler) GetOrder(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFrom(r.Context())
	id := chi.URLParam(r, "id")
	res, err := h.clients.Order.GetOrder(r.Context(), &orderpb.GetOrderRequest{Id: id})
	if err != nil {
		httpx.Error(w, grpcToHTTP(err), grpcMessage(err))
		return
	}
	// Resource-level authorization: a customer may only view THEIR order.
	// Admins and the owning restaurant/driver flows could be added similarly.
	if claims.Role == auth.RoleCustomer && res.UserId != claims.UserID {
		httpx.Error(w, http.StatusForbidden, "not your order")
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

func (h *Handler) ListMyOrders(w http.ResponseWriter, r *http.Request) {
	claims := middleware.ClaimsFrom(r.Context())
	res, err := h.clients.Order.ListUserOrders(r.Context(), &orderpb.ListUserOrdersRequest{UserId: claims.UserID})
	if err != nil {
		httpx.Error(w, grpcToHTTP(err), grpcMessage(err))
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// UpdateOrderStatus is used by restaurant/driver/admin roles (RBAC on the route).
type updateStatusReq struct {
	Status string `json:"status"`
}

func (h *Handler) UpdateOrderStatus(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req updateStatusReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid body")
		return
	}
	res, err := h.clients.Order.UpdateStatus(r.Context(), &orderpb.UpdateStatusRequest{Id: id, Status: req.Status})
	if err != nil {
		httpx.Error(w, grpcToHTTP(err), grpcMessage(err))
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// ---- gRPC ↔ HTTP error translation ----
// The gateway's job at the edge is to turn gRPC status codes into HTTP codes.

func grpcToHTTP(err error) int {
	switch status.Code(err) {
	case codes.InvalidArgument:
		return http.StatusBadRequest
	case codes.NotFound:
		return http.StatusNotFound
	case codes.AlreadyExists:
		return http.StatusConflict
	case codes.Unauthenticated:
		return http.StatusUnauthorized
	case codes.PermissionDenied:
		return http.StatusForbidden
	case codes.FailedPrecondition:
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

func grpcMessage(err error) string {
	if s, ok := status.FromError(err); ok {
		return s.Message()
	}
	return "internal error"
}
