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
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// headerCarrier adapts Kafka message headers to an OTel TextMapCarrier so the
// W3C trace context (traceparent) travels WITH each message. This is what keeps
// the producer's trace id alive across the async Kafka hop into the consumer.
type headerCarrier struct{ h *[]kafka.Header }

func (c headerCarrier) Get(key string) string {
	for _, hd := range *c.h {
		if hd.Key == key {
			return string(hd.Value)
		}
	}
	return ""
}

func (c headerCarrier) Set(key, val string) {
	for i := range *c.h {
		if (*c.h)[i].Key == key {
			(*c.h)[i].Value = []byte(val)
			return
		}
	}
	*c.h = append(*c.h, kafka.Header{Key: key, Value: []byte(val)})
}

func (c headerCarrier) Keys() []string {
	keys := make([]string, 0, len(*c.h))
	for _, hd := range *c.h {
		keys = append(keys, hd.Key)
	}
	return keys
}

var _ propagation.TextMapCarrier = headerCarrier{}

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
	msg := kafka.Message{
		Topic: topic,
		Key:   []byte(key),
		Value: data,
		Time:  time.Now(),
	}
	// Producer span + inject trace context into the message headers. No-ops when
	// tracing is disabled (global propagator is the default no-op).
	ctx, span := otel.Tracer("kafkabus").Start(ctx, "kafka publish "+topic, trace.WithSpanKind(trace.SpanKindProducer))
	defer span.End()
	otel.GetTextMapPropagator().Inject(ctx, headerCarrier{&msg.Headers})
	return p.w.WriteMessages(ctx, msg)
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

// Run consumes until ctx is cancelled, calling handle for each message. The
// context passed to handle continues the PRODUCER's trace (extracted from the
// message headers), so the work the consumer does shows up under the same trace
// id as the request that published the event.
func (c *Consumer) Run(ctx context.Context, handle func(ctx context.Context, key, value []byte) error) error {
	for {
		msg, err := c.r.ReadMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil // clean shutdown
			}
			return err
		}
		msgCtx := otel.GetTextMapPropagator().Extract(ctx, headerCarrier{&msg.Headers})
		msgCtx, span := otel.Tracer("kafkabus").Start(msgCtx, "kafka consume "+msg.Topic, trace.WithSpanKind(trace.SpanKindConsumer))
		// In production, a handler error here should route to a dead-letter
		// topic / retry rather than being swallowed. We log-and-continue.
		_ = handle(msgCtx, msg.Key, msg.Value)
		span.End()
	}
}

func (c *Consumer) Close() error { return c.r.Close() }
