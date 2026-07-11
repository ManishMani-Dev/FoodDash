package handler

import (
	"context"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ManishMani-Dev/FoodDash/proto/orderpb"
	"github.com/ManishMani-Dev/FoodDash/services/order-service/internal/model"
	"github.com/ManishMani-Dev/FoodDash/services/order-service/internal/repository"
	"github.com/ManishMani-Dev/FoodDash/services/order-service/internal/service"
)

type GRPCHandler struct {
	svc *service.OrderService
}

func NewGRPCHandler(svc *service.OrderService) *GRPCHandler { return &GRPCHandler{svc: svc} }

func (h *GRPCHandler) PlaceOrder(ctx context.Context, req *orderpb.PlaceOrderRequest) (*orderpb.Order, error) {
	lines := make([]service.LineInput, 0, len(req.Lines))
	for _, l := range req.Lines {
		lines = append(lines, service.LineInput{MenuItemID: l.MenuItemId, Quantity: l.Quantity})
	}
	order, err := h.svc.PlaceOrder(ctx, req.UserId, req.RestaurantId, lines)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrEmptyOrder):
			return nil, status.Error(codes.InvalidArgument, "order has no items")
		case errors.Is(err, service.ErrItemUnavailable):
			return nil, status.Error(codes.FailedPrecondition, "an item is unavailable")
		default:
			return nil, status.Error(codes.Internal, "could not place order")
		}
	}
	return toPB(order), nil
}

func (h *GRPCHandler) GetOrder(ctx context.Context, req *orderpb.GetOrderRequest) (*orderpb.Order, error) {
	o, err := h.svc.GetByID(ctx, req.Id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, status.Error(codes.NotFound, "order not found")
		}
		return nil, status.Error(codes.Internal, "lookup failed")
	}
	return toPB(o), nil
}

func (h *GRPCHandler) ListUserOrders(ctx context.Context, req *orderpb.ListUserOrdersRequest) (*orderpb.ListUserOrdersResponse, error) {
	list, err := h.svc.ListByUser(ctx, req.UserId)
	if err != nil {
		return nil, status.Error(codes.Internal, "list failed")
	}
	out := make([]*orderpb.Order, 0, len(list))
	for _, o := range list {
		out = append(out, toPB(o))
	}
	return &orderpb.ListUserOrdersResponse{Orders: out}, nil
}

func (h *GRPCHandler) UpdateStatus(ctx context.Context, req *orderpb.UpdateStatusRequest) (*orderpb.Order, error) {
	o, err := h.svc.UpdateStatus(ctx, req.Id, model.Status(req.Status))
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrNotFound):
			return nil, status.Error(codes.NotFound, "order not found")
		case errors.Is(err, service.ErrInvalidTransition):
			return nil, status.Error(codes.FailedPrecondition, "illegal status transition")
		default:
			return nil, status.Error(codes.Internal, "update failed")
		}
	}
	return toPB(o), nil
}

func toPB(o *model.Order) *orderpb.Order {
	items := make([]*orderpb.OrderItem, 0, len(o.Items))
	for _, it := range o.Items {
		items = append(items, &orderpb.OrderItem{
			MenuItemId: it.MenuItemID, Name: it.Name, Quantity: it.Quantity, PriceCents: it.PriceCents,
		})
	}
	return &orderpb.Order{
		Id: o.ID, UserId: o.UserID, RestaurantId: o.RestaurantID,
		Items: items, TotalCents: o.TotalCents, Status: string(o.Status),
		CreatedAt: o.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}
