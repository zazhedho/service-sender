package rabbitmq

import (
	"context"
	"errors"
	"testing"
)

func TestPublishWithoutConnectionReturnsUnavailable(t *testing.T) {
	if err := (&Publisher{}).Publish(context.Background(), "message.email.v1", "job-1", []byte("{}")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Publish error = %v, want ErrUnavailable", err)
	}
}
