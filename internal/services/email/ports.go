package email

import (
	"context"

	domainmessage "service-sender/internal/domain/message"
)

type Enqueuer interface {
	Enqueue(context.Context, []domainmessage.NewMessage) ([]domainmessage.Job, error)
}
