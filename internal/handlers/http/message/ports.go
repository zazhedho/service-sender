package message

import (
	"context"

	domainmessage "service-sender/internal/domain/message"
)

type Service interface {
	Status(context.Context, string) (domainmessage.Job, []domainmessage.ProviderEvent, error)
}
