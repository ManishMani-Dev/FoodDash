// Package rabbitmq wraps amqp091-go for task-queue style messaging. Unlike
// Kafka (an event log), this is a work queue: a task is delivered to exactly
// one worker, which Acks on success or Nacks (requeue) on failure.
package rabbitmq

import (
	"context"
	"encoding/json"

	amqp "github.com/rabbitmq/amqp091-go"
)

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

// Publish sends a persistent JSON task to a queue.
func (c *Client) Publish(ctx context.Context, queue string, task any) error {
	data, err := json.Marshal(task)
	if err != nil {
		return err
	}
	return c.ch.PublishWithContext(ctx, "", queue, false, false, amqp.Publishing{
		DeliveryMode: amqp.Persistent, // task survives broker restart
		ContentType:  "application/json",
		Body:         data,
	})
}

// Consume delivers tasks to handle. On handle error the message is requeued.
func (c *Client) Consume(ctx context.Context, queue string, handle func(body []byte) error) error {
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
			if err := handle(d.Body); err != nil {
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
