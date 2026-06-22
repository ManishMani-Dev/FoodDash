package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"math/rand"
	"time"

	"github.com/example/fooddash/pkg/rabbitmq"
	"github.com/example/fooddash/services/order-service/internal/events"
	"github.com/example/fooddash/services/order-service/internal/model"
)

// Workers consume RabbitMQ task queues. This demonstrates the "task queue"
// half of messaging: a job is delivered to exactly one worker which Acks on
// success or Nacks (requeue) on failure.
type Workers struct {
	svc    *OrderService
	rabbit *rabbitmq.Client
	log    *slog.Logger
}

func NewWorkers(svc *OrderService, rabbit *rabbitmq.Client, log *slog.Logger) *Workers {
	return &Workers{svc: svc, rabbit: rabbit, log: log}
}

// StartDriverAssign consumes driver.assign tasks. In a real system this would
// query a driver pool; here it simulates work, then advances the order through
// its lifecycle (ACCEPTED → COOKING → ON_THE_WAY → DELIVERED), each step
// emitting a Kafka status event the customer sees over SSE.
func (w *Workers) StartDriverAssign(ctx context.Context) {
	go func() {
		err := w.rabbit.Consume(ctx, rabbitmq.QueueDriverAssign, func(msgCtx context.Context, body []byte) error {
			var task events.DriverAssignTask
			if err := json.Unmarshal(body, &task); err != nil {
				return err // malformed → will requeue; a DLQ would catch poison messages
			}
			w.log.Info("assigning driver", "order_id", task.OrderID)

			// Simulate the order progressing. Each UpdateStatus publishes an event.
			// We pass msgCtx (which carries the trace from the publisher) so the
			// resulting order.status_changed events stay on the same trace id.
			progression := []model.Status{
				model.StatusAccepted, model.StatusCooking, model.StatusOnTheWay, model.StatusDelivered,
			}
			for _, st := range progression {
				time.Sleep(time.Duration(2+rand.Intn(2)) * time.Second)
				if _, err := w.svc.UpdateStatus(msgCtx, task.OrderID, st); err != nil {
					w.log.Error("status update failed", "order_id", task.OrderID, "to", st, "err", err)
					// Don't requeue the whole task for a transient mid-progression
					// error in this demo; just stop progressing this order.
					return nil
				}
			}
			return nil
		})
		if err != nil {
			w.log.Error("driver.assign consumer stopped", "err", err)
		}
	}()
}

// StartNotify consumes notify.send tasks and "sends" them (logs them here).
func (w *Workers) StartNotify(ctx context.Context) {
	go func() {
		err := w.rabbit.Consume(ctx, rabbitmq.QueueNotifySend, func(_ context.Context, body []byte) error {
			var task events.NotifyTask
			if err := json.Unmarshal(body, &task); err != nil {
				return err
			}
			w.log.Info("notification sent", "user_id", task.UserID, "channel", task.Channel, "msg", task.Message)
			return nil
		})
		if err != nil {
			w.log.Error("notify.send consumer stopped", "err", err)
		}
	}()
}
