// Package consumer bridges Kafka → SSE hub. It reads order.status_changed (and
// order.placed) events and broadcasts them to subscribed browser clients.
package consumer

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/example/fooddash/pkg/kafkabus"
	"github.com/example/fooddash/services/notification-service/internal/sse"
)

// statusEvent matches order-service's events.OrderStatusChanged / OrderPlaced
// (we only need order_id + status here).
type statusEvent struct {
	OrderID string `json:"order_id"`
	Status  string `json:"status"`
}

// Start launches one consumer per topic, each in its own goroutine, all feeding
// the same hub. Two topics, one consumer group per topic.
func Start(ctx context.Context, brokers []string, hub *sse.Hub, log *slog.Logger) {
	topics := []string{kafkabus.TopicOrderPlaced, kafkabus.TopicOrderStatusChanged}
	for _, topic := range topics {
		t := topic
		go func() {
			c := kafkabus.NewConsumer(brokers, t, "notification-service")
			defer c.Close()
			log.Info("kafka consumer started", "topic", t)
			err := c.Run(ctx, func(_ context.Context, key, value []byte) error {
				var ev statusEvent
				if err := json.Unmarshal(value, &ev); err != nil {
					log.Error("bad event", "topic", t, "err", err)
					return nil
				}
				hub.Broadcast(sse.Event{OrderID: ev.OrderID, Status: ev.Status})
				log.Info("broadcast", "order_id", ev.OrderID, "status", ev.Status)
				return nil
			})
			if err != nil {
				log.Error("consumer stopped", "topic", t, "err", err)
			}
		}()
	}
}
