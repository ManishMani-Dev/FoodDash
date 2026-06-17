// Package restaurantpb mirrors proto/restaurant.proto (hand-written, json codec).
package restaurantpb

import (
	"context"

	"google.golang.org/grpc"
)

// ---- Messages ----

type ListRestaurantsRequest struct {
	City string `json:"city"`
}
type ListRestaurantsResponse struct {
	Restaurants []*Restaurant `json:"restaurants"`
}
type Restaurant struct {
	Id      string `json:"id"`
	Name    string `json:"name"`
	City    string `json:"city"`
	OwnerId string `json:"owner_id"`
}
type GetMenuRequest struct {
	RestaurantId string `json:"restaurant_id"`
}
type Menu struct {
	RestaurantId string      `json:"restaurant_id"`
	Items        []*MenuItem `json:"items"`
}
type MenuItem struct {
	Id           string `json:"id"`
	RestaurantId string `json:"restaurant_id"`
	Name         string `json:"name"`
	PriceCents   int64  `json:"price_cents"`
	Available    bool   `json:"available"`
}
type GetMenuItemsRequest struct {
	Ids []string `json:"ids"`
}
type GetMenuItemsResponse struct {
	Items []*MenuItem `json:"items"`
}
type AddMenuItemRequest struct {
	RestaurantId string `json:"restaurant_id"`
	Name         string `json:"name"`
	PriceCents   int64  `json:"price_cents"`
}

// ---- Server ----

type RestaurantServiceServer interface {
	ListRestaurants(context.Context, *ListRestaurantsRequest) (*ListRestaurantsResponse, error)
	GetMenu(context.Context, *GetMenuRequest) (*Menu, error)
	GetMenuItems(context.Context, *GetMenuItemsRequest) (*GetMenuItemsResponse, error)
	AddMenuItem(context.Context, *AddMenuItemRequest) (*MenuItem, error)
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
	ServiceName: "restaurant.RestaurantService",
	HandlerType: (*RestaurantServiceServer)(nil),
	Methods: []grpc.MethodDesc{
		{MethodName: "ListRestaurants", Handler: unary(func(s any, ctx context.Context, in *ListRestaurantsRequest) (any, error) {
			return s.(RestaurantServiceServer).ListRestaurants(ctx, in)
		})},
		{MethodName: "GetMenu", Handler: unary(func(s any, ctx context.Context, in *GetMenuRequest) (any, error) {
			return s.(RestaurantServiceServer).GetMenu(ctx, in)
		})},
		{MethodName: "GetMenuItems", Handler: unary(func(s any, ctx context.Context, in *GetMenuItemsRequest) (any, error) {
			return s.(RestaurantServiceServer).GetMenuItems(ctx, in)
		})},
		{MethodName: "AddMenuItem", Handler: unary(func(s any, ctx context.Context, in *AddMenuItemRequest) (any, error) {
			return s.(RestaurantServiceServer).AddMenuItem(ctx, in)
		})},
	},
}

func RegisterRestaurantServiceServer(s *grpc.Server, srv RestaurantServiceServer) {
	s.RegisterService(&serviceDesc, srv)
}

// ---- Client ----

type RestaurantServiceClient interface {
	ListRestaurants(context.Context, *ListRestaurantsRequest, ...grpc.CallOption) (*ListRestaurantsResponse, error)
	GetMenu(context.Context, *GetMenuRequest, ...grpc.CallOption) (*Menu, error)
	GetMenuItems(context.Context, *GetMenuItemsRequest, ...grpc.CallOption) (*GetMenuItemsResponse, error)
	AddMenuItem(context.Context, *AddMenuItemRequest, ...grpc.CallOption) (*MenuItem, error)
}

type client struct{ cc grpc.ClientConnInterface }

func NewRestaurantServiceClient(cc grpc.ClientConnInterface) RestaurantServiceClient {
	return &client{cc}
}

func (c *client) ListRestaurants(ctx context.Context, in *ListRestaurantsRequest, opts ...grpc.CallOption) (*ListRestaurantsResponse, error) {
	out := new(ListRestaurantsResponse)
	return out, c.cc.Invoke(ctx, "/restaurant.RestaurantService/ListRestaurants", in, out, opts...)
}
func (c *client) GetMenu(ctx context.Context, in *GetMenuRequest, opts ...grpc.CallOption) (*Menu, error) {
	out := new(Menu)
	return out, c.cc.Invoke(ctx, "/restaurant.RestaurantService/GetMenu", in, out, opts...)
}
func (c *client) GetMenuItems(ctx context.Context, in *GetMenuItemsRequest, opts ...grpc.CallOption) (*GetMenuItemsResponse, error) {
	out := new(GetMenuItemsResponse)
	return out, c.cc.Invoke(ctx, "/restaurant.RestaurantService/GetMenuItems", in, out, opts...)
}
func (c *client) AddMenuItem(ctx context.Context, in *AddMenuItemRequest, opts ...grpc.CallOption) (*MenuItem, error) {
	out := new(MenuItem)
	return out, c.cc.Invoke(ctx, "/restaurant.RestaurantService/AddMenuItem", in, out, opts...)
}
