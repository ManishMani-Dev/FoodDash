// Package rabbitmq wraps amqp091-go for task-queue style messaging. Unlike
// Kafka (an event log), this is a work queue: a task is delivered to exactly
// one worker, which Acks on success or Nacks (requeue) on failure.
package rabbitmq

import (
	"context"
	"encoding/json"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// headerCarrier adapts an AMQP header table to an OTel TextMapCarrier so the W3C
// trace context travels with each task. This keeps the publisher's trace id
// alive across the async RabbitMQ hop into the worker.
type headerCarrier struct{ t amqp.Table }

func (c headerCarrier) Get(key string) string {
	if v, ok := c.t[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func (c headerCarrier) Set(key, val string) { c.t[key] = val }

func (c headerCarrier) Keys() []string {
	keys := make([]string, 0, len(c.t))
	for k := range c.t {
		keys = append(keys, k)
	}
	return keys
}

var _ propagation.TextMapCarrier = headerCarrier{}

// Queues used across the system.
const (
	QueueDriverAssign = "driver.assign" // assign a driver to a new order
	QueueNotifySend   = "notify.send"   // send an email/SMS notification
)

// Client holds a connection + channel. One per service is fine for the demo.
type Client struct {
	conn *amqp.Connection
	ch   *amqp.Channel
}

func Connect(url string) (*Client, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, err
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	// Fair dispatch: don't hand a worker a new task until it Acks the current
	// one. Prevents a slow worker from hoarding a backlog.
	if err := ch.Qos(10, 0, false); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &Client{conn: conn, ch: ch}, nil
}

// DeclareQueue declares a durable queue (survives broker restart).
func (c *Client) DeclareQueue(name string) error {
	_, err := c.ch.QueueDeclare(name, true, false, false, false, nil)
	return err
}

// Publish sends a persistent JSON task to a queue, with the current trace
// context injected into the AMQP headers.
func (c *Client) Publish(ctx context.Context, queue string, task any) error {
	data, err := json.Marshal(task)
	if err != nil {
		return err
	}
	ctx, span := otel.Tracer("rabbitmq").Start(ctx, "rabbitmq publish "+queue, trace.WithSpanKind(trace.SpanKindProducer))
	defer span.End()
	headers := amqp.Table{}
	otel.GetTextMapPropagator().Inject(ctx, headerCarrier{headers})
	return c.ch.PublishWithContext(ctx, "", queue, false, false, amqp.Publishing{
		DeliveryMode: amqp.Persistent, // task survives broker restart
		ContentType:  "application/json",
		Headers:      headers,
		Body:         data,
	})
}

// Consume delivers tasks to handle. On handle error the message is requeued.
// The context passed to handle continues the PUBLISHER's trace (extracted from
// the AMQP headers), so the worker's work is part of the same trace id.
func (c *Client) Consume(ctx context.Context, queue string, handle func(ctx context.Context, body []byte) error) error {
	deliveries, err := c.ch.Consume(queue, "", false, false, false, false, nil) // autoAck=false
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return nil
			}
			msgCtx := otel.GetTextMapPropagator().Extract(ctx, headerCarrier{d.Headers})
			msgCtx, span := otel.Tracer("rabbitmq").Start(msgCtx, "rabbitmq consume "+queue, trace.WithSpanKind(trace.SpanKindConsumer))
			err := handle(msgCtx, d.Body)
			span.End()
			if err != nil {
				_ = d.Nack(false, true) // requeue on failure
				continue
			}
			_ = d.Ack(false) // success → remove from queue
		}
	}
}

func (c *Client) Close() {
	if c.ch != nil {
		_ = c.ch.Close()
	}
	if c.conn != nil {
		_ = c.conn.Close()
	}
}
