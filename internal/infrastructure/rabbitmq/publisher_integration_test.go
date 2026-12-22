package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/rabbitmq/amqp091-go"
)

func TestPublishDeclaresTopologyAndConfirms(t *testing.T) {
	publisher, raw := integrationPublisher(t)
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	prepareQueue(t, ctx, publisher, raw)
	messageID := fmt.Sprintf("topology-%d", time.Now().UnixNano())
	if err := publishUntilReady(ctx, publisher, "message.email.v1", messageID); err != nil {
		t.Fatal(err)
	}
	conn, channel := integrationChannel(t, raw)
	defer func() {
		_ = channel.Close()
		_ = conn.Close()
	}()
	for _, name := range []string{"message.email", "message.email.dlq"} {
		if _, err := channel.QueueDeclarePassive(name, true, false, false, false, nil); err != nil {
			t.Fatalf("queue %s was not declared: %v", name, err)
		}
	}
	if _, err := channel.QueueDeclare("message.email", true, false, false, false, amqp091.Table{
		"x-queue-type":           "quorum",
		"x-dead-letter-exchange": "messages.dlx",
		"x-dead-letter-strategy": "at-least-once",
		"x-overflow":             "reject-publish",
	}); err != nil {
		t.Fatalf("main queue lacks at-least-once dead-lettering arguments: %v", err)
	}
	delivery, ok, err := channel.Get("message.email", true)
	if err != nil || !ok {
		t.Fatalf("Get published message = %t, %v", ok, err)
	}
	if delivery.MessageId != messageID || delivery.Type != "message.email.v1" || delivery.ContentType != "application/json" || delivery.DeliveryMode != amqp091.Persistent || delivery.Timestamp.IsZero() {
		t.Fatalf("published properties = %+v", delivery)
	}
}

func TestPublishUnroutableFails(t *testing.T) {
	publisher, raw := integrationPublisher(t)
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	prepareQueue(t, ctx, publisher, raw)
	err := publisher.Publish(ctx, "missing.routing.key", fmt.Sprintf("unroutable-%d", time.Now().UnixNano()), []byte("{}"))
	if !errors.Is(err, ErrUnroutable) {
		t.Fatalf("Publish error = %v, want ErrUnroutable", err)
	}
}

func TestReconnectAfterBrokerCloses(t *testing.T) {
	publisher, raw := integrationPublisher(t)
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	prepareQueue(t, ctx, publisher, raw)
	if err := publishUntilReady(ctx, publisher, "message.email.v1", fmt.Sprintf("before-close-%d", time.Now().UnixNano())); err != nil {
		t.Fatal(err)
	}
	publisher.stateMu.RLock()
	conn := publisher.conn
	publisher.stateMu.RUnlock()
	if conn == nil {
		t.Fatal("publisher has no active broker connection")
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if err := publishUntilReady(ctx, publisher, "message.email.v1", fmt.Sprintf("after-close-%d", time.Now().UnixNano())); err != nil {
		t.Fatal(err)
	}
}

func integrationPublisher(t *testing.T) (*Publisher, string) {
	t.Helper()
	raw := os.Getenv("SERVICE_SENDER_TEST_RABBITMQ_URL")
	if raw == "" {
		t.Skip("SERVICE_SENDER_TEST_RABBITMQ_URL is not set")
	}
	publisher := New(raw, []QueueSpec{{Queue: "message.email", RoutingKey: "message.email.v1"}})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = publisher.Close(ctx)
		if conn, channel, err := dialIntegrationChannel(raw); err == nil {
			_, _ = channel.QueuePurge("message.email", false)
			_ = channel.Close()
			_ = conn.Close()
		}
	})
	return publisher, raw
}

func prepareQueue(t *testing.T, ctx context.Context, publisher *Publisher, raw string) {
	t.Helper()
	if err := publishUntilReady(ctx, publisher, "message.email.v1", fmt.Sprintf("ready-%d", time.Now().UnixNano())); err != nil {
		t.Fatal(err)
	}
	conn, channel := integrationChannel(t, raw)
	defer func() {
		_ = channel.Close()
		_ = conn.Close()
	}()
	if _, err := channel.QueuePurge("message.email", false); err != nil {
		t.Fatal(err)
	}
}

func publishUntilReady(ctx context.Context, publisher *Publisher, routingKey, messageID string) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	var lastErr error
	for {
		lastErr = publisher.Publish(ctx, routingKey, messageID, []byte("{}"))
		if lastErr == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("publisher did not recover: %w (last publish error: %w)", ctx.Err(), lastErr)
		case <-ticker.C:
		}
	}
}

func integrationChannel(t *testing.T, raw string) (*amqp091.Connection, *amqp091.Channel) {
	t.Helper()
	conn, channel, err := dialIntegrationChannel(raw)
	if err != nil {
		t.Fatal(err)
	}
	return conn, channel
}

func dialIntegrationChannel(raw string) (*amqp091.Connection, *amqp091.Channel, error) {
	conn, err := amqp091.Dial(raw)
	if err != nil {
		return nil, nil, err
	}
	channel, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	return conn, channel, nil
}
