package email

import (
	"context"

	domainemail "service-sender/internal/domain/email"
	domainmessage "service-sender/internal/domain/message"
	dtoemail "service-sender/internal/dto/email"
)

type Service interface {
	Send(context.Context, dtoemail.SendRequest) ([]domainmessage.Job, error)
	Senders() []domainemail.Sender
}
