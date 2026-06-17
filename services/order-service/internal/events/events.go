// Package events defines the message payloads order-service publishes. Keeping
// them as explicit typed structs (not inline maps) means consumers and
// producers share one definition and the compiler catches drift.
package events

// OrderPlaced is published to Kafka topic order.placed when a new order is created.
type OrderPlaced struct {
	OrderID      string `json:"order_id"`
	UserID       string `json:"user_id"`
	RestaurantID string `json:"restaurant_id"`
	TotalCents   int64  `json:"total_cents"`
	Status       string `json:"status"`
}

// OrderStatusChanged is published to Kafka topic order.status_changed on every
// status transition. The notification-service turns these into SSE updates.
type OrderStatusChanged struct {
	OrderID string `json:"order_id"`
	UserID  string `json:"user_id"`
	Status  string `json:"status"`
}

// DriverAssignTask is enqueued to RabbitMQ queue driver.assign. A worker picks
// it up, finds a free driver, and calls back to advance the order status.
type DriverAssignTask struct {
	OrderID      string `json:"order_id"`
	RestaurantID string `json:"restaurant_id"`
}

// NotifyTask is enqueued to RabbitMQ queue notify.send for email/SMS dispatch.
type NotifyTask struct {
	UserID  string `json:"user_id"`
	Channel string `json:"channel"` // email | sms
	Message string `json:"message"`
}
