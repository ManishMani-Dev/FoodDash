package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/ManishMani-Dev/FoodDash/pkg/kafkabus"
	"github.com/ManishMani-Dev/FoodDash/pkg/rabbitmq"
	"github.com/ManishMani-Dev/FoodDash/proto/restaurantpb"
	"github.com/ManishMani-Dev/FoodDash/services/order-service/internal/events"
	"github.com/ManishMani-Dev/FoodDash/services/order-service/internal/model"
	"github.com/ManishMani-Dev/FoodDash/services/order-service/internal/repository"
)

var (
	ErrEmptyOrder        = errors.New("order has no items")
	ErrItemUnavailable   = errors.New("a requested item is unavailable")
	ErrInvalidTransition = errors.New("illegal status transition")
)

// OrderService is the orchestrator. It depends on interfaces/abstractions:
//   - repo:        persistence
//   - restaurants: gRPC client to validate items + get authoritative prices
//   - kafka:       event publisher (order.placed / order.status_changed)
//   - rabbit:      task enqueuer (driver.assign / notify.send)
type OrderService struct {
	repo        repository.OrderRepository
	restaurants restaurantpb.RestaurantServiceClient
	kafka       *kafkabus.Publisher
	rabbit      *rabbitmq.Client
	log         *slog.Logger
}

func New(
	repo repository.OrderRepository,
	restaurants restaurantpb.RestaurantServiceClient,
	kafka *kafkabus.Publisher,
	rabbit *rabbitmq.Client,
	log *slog.Logger,
) *OrderService {
	return &OrderService{repo: repo, restaurants: restaurants, kafka: kafka, rabbit: rabbit, log: log}
}

type LineInput struct {
	MenuItemID string
	Quantity   int32
}

// PlaceOrder is the showcase method: it calls another service over gRPC,
// persists transactionally, publishes a Kafka event, and enqueues a RabbitMQ
// task — all the patterns in one flow.
func (s *OrderService) PlaceOrder(ctx context.Context, userID, restaurantID string, lines []LineInput) (*model.Order, error) {
	if len(lines) == 0 {
		return nil, ErrEmptyOrder
	}

	// 1) Synchronous gRPC call to restaurant-service: validate items + price them.
	//    NEVER trust a client-supplied price — always look it up authoritatively.
	ids := make([]string, 0, len(lines))
	qty := make(map[string]int32, len(lines))
	for _, l := range lines {
		ids = append(ids, l.MenuItemID)
		qty[l.MenuItemID] += l.Quantity
	}
	resp, err := s.restaurants.GetMenuItems(ctx, &restaurantpb.GetMenuItemsRequest{Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("price lookup failed: %w", err)
	}
	priced := make(map[string]*restaurantpb.MenuItem, len(resp.Items))
	for _, it := range resp.Items {
		priced[it.Id] = it
	}

	// 2) Build the order from AUTHORITATIVE prices, compute total server-side.
	var total int64
	items := make([]model.OrderItem, 0, len(lines))
	for id, q := range qty {
		it, ok := priced[id]
		if !ok || !it.Available {
			return nil, ErrItemUnavailable
		}
		items = append(items, model.OrderItem{
			MenuItemID: it.Id, Name: it.Name, Quantity: q, PriceCents: it.PriceCents,
		})
		total += it.PriceCents * int64(q)
	}

	order := &model.Order{
		ID:           uuid.NewString(),
		UserID:       userID,
		RestaurantID: restaurantID,
		Items:        items,
		TotalCents:   total,
		Status:       model.StatusPlaced,
		CreatedAt:    time.Now(),
	}

	// 3) Persist transactionally.
	if err := s.repo.Create(ctx, order); err != nil {
		return nil, fmt.Errorf("persist order: %w", err)
	}

	// 4) Publish order.placed to Kafka (keyed by order ID for per-order ordering).
	//    Best-effort: a publish failure shouldn't fail the order. In production
	//    you'd use the transactional-outbox pattern to guarantee delivery.
	if err := s.kafka.Publish(ctx, kafkabus.TopicOrderPlaced, order.ID, events.OrderPlaced{
		OrderID: order.ID, UserID: userID, RestaurantID: restaurantID,
		TotalCents: total, Status: string(model.StatusPlaced),
	}); err != nil {
		s.log.Error("kafka publish order.placed failed", "order_id", order.ID, "err", err)
	}

	// 5) Enqueue a driver-assignment task to RabbitMQ (work to be done by a worker).
	if err := s.rabbit.Publish(ctx, rabbitmq.QueueDriverAssign, events.DriverAssignTask{
		OrderID: order.ID, RestaurantID: restaurantID,
	}); err != nil {
		s.log.Error("rabbit enqueue driver.assign failed", "order_id", order.ID, "err", err)
	}

	return order, nil
}

func (s *OrderService) GetByID(ctx context.Context, id string) (*model.Order, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *OrderService) ListByUser(ctx context.Context, userID string) ([]*model.Order, error) {
	return s.repo.ListByUser(ctx, userID)
}

// UpdateStatus enforces the state machine, persists, and emits a status-changed
// event so the customer's SSE stream updates live.
func (s *OrderService) UpdateStatus(ctx context.Context, id string, to model.Status) (*model.Order, error) {
	order, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !model.CanTransition(order.Status, to) {
		return nil, ErrInvalidTransition
	}
	if err := s.repo.UpdateStatus(ctx, id, to); err != nil {
		return nil, err
	}
	order.Status = to

	if err := s.kafka.Publish(ctx, kafkabus.TopicOrderStatusChanged, order.ID, events.OrderStatusChanged{
		OrderID: order.ID, UserID: order.UserID, Status: string(to),
	}); err != nil {
		s.log.Error("kafka publish status_changed failed", "order_id", id, "err", err)
	}

	// Tell the customer via a notification task too (email/SMS).
	_ = s.rabbit.Publish(ctx, rabbitmq.QueueNotifySend, events.NotifyTask{
		UserID: order.UserID, Channel: "email",
		Message: fmt.Sprintf("Your order %s is now %s", order.ID, to),
	})

	return order, nil
}
