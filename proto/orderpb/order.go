// Package orderpb mirrors proto/order.proto (hand-written, json codec).
package orderpb

import (
	"context"

	"google.golang.org/grpc"
)

// ---- Messages ----

type PlaceOrderRequest struct {
	UserId       string       `json:"user_id"`
	RestaurantId string       `json:"restaurant_id"`
	Lines        []*OrderLine `json:"lines"`
}
type OrderLine struct {
	MenuItemId string `json:"menu_item_id"`
	Quantity   int32  `json:"quantity"`
}
type Order struct {
	Id           string       `json:"id"`
	UserId       string       `json:"user_id"`
	RestaurantId string       `json:"restaurant_id"`
	Items        []*OrderItem `json:"items"`
	TotalCents   int64        `json:"total_cents"`
	Status       string       `json:"status"`
	CreatedAt    string       `json:"created_at"`
}
type OrderItem struct {
	MenuItemId string `json:"menu_item_id"`
	Name       string `json:"name"`
	Quantity   int32  `json:"quantity"`
	PriceCents int64  `json:"price_cents"`
}
type GetOrderRequest struct {
	Id string `json:"id"`
}
type ListUserOrdersRequest struct {
	UserId string `json:"user_id"`
}
type ListUserOrdersResponse struct {
	Orders []*Order `json:"orders"`
}
type UpdateStatusRequest struct {
	Id     string `json:"id"`
	Status string `json:"status"`
}

// ---- Server ----

type OrderServiceServer interface {
	PlaceOrder(context.Context, *PlaceOrderRequest) (*Order, error)
	GetOrder(context.Context, *GetOrderRequest) (*Order, error)
	ListUserOrders(context.Context, *ListUserOrdersRequest) (*ListUserOrdersResponse, error)
	UpdateStatus(context.Context, *UpdateStatusRequest) (*Order, error)
}

func unary[T any](fn func(any, context.Context, *T) (any, error)) func(any, context.Context, func(any) error, grpc.UnaryServerInterceptor) (any, error) {
	return func(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
		in := new(T)
		if err := dec(in); err != nil {
			return nil, err
		}
		return fn(srv, ctx, in)
	}
}

var serviceDesc = grpc.ServiceDesc{
	ServiceName: "order.OrderService",
	HandlerType: (*OrderServiceServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "PlaceOrder", Handler: unary(func(s any, ctx context.Context, in *PlaceOrderRequest) (any, error) {
			return s.(OrderServiceServer).PlaceOrder(ctx, in)
		})},
		{MethodName: "GetOrder", Handler: unary(func(s any, ctx context.Context, in *GetOrderRequest) (any, error) {
			return s.(OrderServiceServer).GetOrder(ctx, in)
		})},
		{MethodName: "ListUserOrders", Handler: unary(func(s any, ctx context.Context, in *ListUserOrdersRequest) (any, error) {
			return s.(OrderServiceServer).ListUserOrders(ctx, in)
		})},
		{MethodName: "UpdateStatus", Handler: unary(func(s any, ctx context.Context, in *UpdateStatusRequest) (any, error) {
			return s.(OrderServiceServer).UpdateStatus(ctx, in)
		})},
	},
}

func RegisterOrderServiceServer(s *grpc.Server, srv OrderServiceServer) {
	s.RegisterService(&serviceDesc, srv)
}

// ---- Client ----

type OrderServiceClient interface {
	PlaceOrder(context.Context, *PlaceOrderRequest, ...grpc.CallOption) (*Order, error)
	GetOrder(context.Context, *GetOrderRequest, ...grpc.CallOption) (*Order, error)
	ListUserOrders(context.Context, *ListUserOrdersRequest, ...grpc.CallOption) (*ListUserOrdersResponse, error)
	UpdateStatus(context.Context, *UpdateStatusRequest, ...grpc.CallOption) (*Order, error)
}

type client struct{ cc grpc.ClientConnInterface }

func NewOrderServiceClient(cc grpc.ClientConnInterface) OrderServiceClient { return &client{cc} }

func (c *client) PlaceOrder(ctx context.Context, in *PlaceOrderRequest, opts ...grpc.CallOption) (*Order, error) {
	out := new(Order)
	return out, c.cc.Invoke(ctx, "/order.OrderService/PlaceOrder", in, out, opts...)
}
func (c *client) GetOrder(ctx context.Context, in *GetOrderRequest, opts ...grpc.CallOption) (*Order, error) {
	out := new(Order)
	return out, c.cc.Invoke(ctx, "/order.OrderService/GetOrder", in, out, opts...)
}
func (c *client) ListUserOrders(ctx context.Context, in *ListUserOrdersRequest, opts ...grpc.CallOption) (*ListUserOrdersResponse, error) {
	out := new(ListUserOrdersResponse)
	return out, c.cc.Invoke(ctx, "/order.OrderService/ListUserOrders", in, out, opts...)
}
func (c *client) UpdateStatus(ctx context.Context, in *UpdateStatusRequest, opts ...grpc.CallOption) (*Order, error) {
	out := new(Order)
	return out, c.cc.Invoke(ctx, "/order.OrderService/UpdateStatus", in, out, opts...)
}
