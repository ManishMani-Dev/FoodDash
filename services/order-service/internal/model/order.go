package model

import "time"

// Order status values and the legal transitions between them. Encoding the
// state machine here (not scattered across handlers) is a production practice:
// it makes "can this order go from X to Y?" answerable in one place.
type Status string

const (
	StatusPlaced    Status = "PLACED"
	StatusAccepted  Status = "ACCEPTED"
	StatusCooking   Status = "COOKING"
	StatusOnTheWay  Status = "ON_THE_WAY"
	StatusDelivered Status = "DELIVERED"
	StatusCancelled Status = "CANCELLED"
)

// transitions defines which next-states are allowed from each state.
var transitions = map[Status][]Status{
	StatusPlaced:    {StatusAccepted, StatusCancelled},
	StatusAccepted:  {StatusCooking, StatusCancelled},
	StatusCooking:   {StatusOnTheWay, StatusCancelled},
	StatusOnTheWay:  {StatusDelivered},
	StatusDelivered: {},
	StatusCancelled: {},
}

// CanTransition reports whether from→to is a legal status change.
func CanTransition(from, to Status) bool {
	for _, allowed := range transitions[from] {
		if allowed == to {
			return true
		}
	}
	return false
}

type Order struct {
	ID           string
	UserID       string
	RestaurantID string
	Items        []OrderItem
	TotalCents   int64
	Status       Status
	CreatedAt    time.Time
}

type OrderItem struct {
	MenuItemID string
	Name       string
	Quantity   int32
	PriceCents int64
}
