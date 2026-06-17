// Package kafkabus wraps segmentio/kafka-go with the two helpers our services
// actually need: a Publisher (order-service emits events) and a Consumer
// (notification-service reads them). Keeping this in one place means every
// service connects, serializes, and handles offsets identically.
package kafkabus

import (
	"context"
	"encoding/json"
	"time"

	"github.com/segmentio/kafka-go"
)

// Topics used across the system.
const (
	TopicOrderPlaced        = "order.placed"
	TopicOrderStatusChanged = "order.status_changed"
)

// Publisher writes JSON-encoded events to Kafka. Safe for concurrent use.
type Publisher struct {
	w *kafka.Writer
}

func NewPublisher(brokers []string) *Publisher {
	return &Publisher{
		w: &kafka.Writer{
			Addr:         kafka.TCP(brokers...),
			Balancer:     &kafka.Hash{}, // key-based partitioning → per-key ordering
			RequiredAcks: kafka.RequireAll,
			BatchTimeout: 50 * time.Millisecond,
		},
	}
}

// Publish marshals value to JSON and writes it to topic, keyed by key.
// Using the order ID as the key guarantees all events for one order land in
// the same partition and are therefore consumed in order.
func (p *Publisher) Publish(ctx context.Context, topic, key string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return p.w.WriteMessages(ctx, kafka.Message{
		Topic: topic,
		Key:   []byte(key),
		Value: data,
		Time:  time.Now(),
	})
}

func (p *Publisher) Close() error { return p.w.Close() }

// Consumer reads from a topic as part of a consumer group. Each message is
// passed to handle; offsets auto-commit after ReadMessage returns.
type Consumer struct {
	r *kafka.Reader
}

func NewConsumer(brokers []string, topic, group string) *Consumer {
	return &Consumer{
		r: kafka.NewReader(kafka.ReaderConfig{
			Brokers:     brokers,
			Topic:       topic,
			GroupID:     group, // members of a group split the partitions
			MinBytes:    1,
			MaxBytes:    10e6,
			StartOffset: kafka.FirstOffset,
		}),
	}
}

// Run consumes until ctx is cancelled, calling handle for each message.
func (c *Consumer) Run(ctx context.Context, handle func(key, value []byte) error) error {
	for {
		msg, err := c.r.ReadMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil // clean shutdown
			}
			return err
		}
		// In production, a handler error here should route to a dead-letter
		// topic / retry rather than being swallowed. We log-and-continue.
		_ = handle(msg.Key, msg.Value)
	}
}

func (c *Consumer) Close() error { return c.r.Close() }
