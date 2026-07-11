package service

import (
	"context"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ManishMani-Dev/FoodDash/proto/restaurantpb"
	"github.com/ManishMani-Dev/FoodDash/services/restaurant-service/internal/repository"
)

// Handler implements restaurantpb.RestaurantServiceServer directly. For this
// service the business logic is thin, so we keep service+transport in one type.
// (The user/order services show the fuller layered split.)
type Handler struct {
	repo repository.RestaurantRepository
}

func NewHandler(repo repository.RestaurantRepository) *Handler {
	return &Handler{repo: repo}
}

func (h *Handler) ListRestaurants(ctx context.Context, req *restaurantpb.ListRestaurantsRequest) (*restaurantpb.ListRestaurantsResponse, error) {
	list, err := h.repo.ListByCity(ctx, req.City)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to list restaurants")
	}
	out := make([]*restaurantpb.Restaurant, 0, len(list))
	for _, r := range list {
		out = append(out, &restaurantpb.Restaurant{Id: r.ID, Name: r.Name, City: r.City, OwnerId: r.OwnerID})
	}
	return &restaurantpb.ListRestaurantsResponse{Restaurants: out}, nil
}

func (h *Handler) GetMenu(ctx context.Context, req *restaurantpb.GetMenuRequest) (*restaurantpb.Menu, error) {
	items, err := h.repo.GetMenu(ctx, req.RestaurantId)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to load menu")
	}
	return &restaurantpb.Menu{RestaurantId: req.RestaurantId, Items: toPBItems(items)}, nil
}

// GetMenuItems is the cross-service call: order-service uses it to validate that
// requested items exist, are available, and to get authoritative prices.
func (h *Handler) GetMenuItems(ctx context.Context, req *restaurantpb.GetMenuItemsRequest) (*restaurantpb.GetMenuItemsResponse, error) {
	items, err := h.repo.GetItemsByIDs(ctx, req.Ids)
	if err != nil {
		return nil, status.Error(codes.Internal, "failed to load items")
	}
	return &restaurantpb.GetMenuItemsResponse{Items: toPBItems(items)}, nil
}

func (h *Handler) AddMenuItem(ctx context.Context, req *restaurantpb.AddMenuItemRequest) (*restaurantpb.MenuItem, error) {
	if req.Name == "" || req.PriceCents < 0 {
		return nil, status.Error(codes.InvalidArgument, "name required, price must be >= 0")
	}
	item := &repository.MenuItem{
		ID:           uuid.NewString(),
		RestaurantID: req.RestaurantId,
		Name:         req.Name,
		PriceCents:   req.PriceCents,
		Available:    true,
	}
	if err := h.repo.AddItem(ctx, item); err != nil {
		return nil, status.Error(codes.Internal, "failed to add item")
	}
	return &restaurantpb.MenuItem{
		Id: item.ID, RestaurantId: item.RestaurantID, Name: item.Name,
		PriceCents: item.PriceCents, Available: item.Available,
	}, nil
}

func toPBItems(items []repository.MenuItem) []*restaurantpb.MenuItem {
	out := make([]*restaurantpb.MenuItem, 0, len(items))
	for _, m := range items {
		out = append(out, &restaurantpb.MenuItem{
			Id: m.ID, RestaurantId: m.RestaurantID, Name: m.Name,
			PriceCents: m.PriceCents, Available: m.Available,
		})
	}
	return out
}
