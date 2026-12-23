package message

import (
	"context"
	"time"

	domainmessage "service-sender/internal/domain/message"
)

type Repository interface {
	Find(context.Context, string) (domainmessage.Job, error)
	ProcessOutbox(context.Context, int, time.Time, func(context.Context, []domainmessage.OutboxEntry) []domainmessage.OutboxResult) (int, error)
	DeleteFinishedBefore(context.Context, time.Time, int) (int64, error)
	Enqueue(context.Context, []domainmessage.NewMessage) ([]domainmessage.Job, error)
}

type Publisher interface {
	Publish(context.Context, string, string, []byte) error
}

type EventSource interface {
	Events(context.Context, string) ([]domainmessage.ProviderEvent, error)
}
