package email

import (
	"context"

	domainmessage "service-sender/internal/domain/message"
	dtoemail "service-sender/internal/dto/email"
)

type Service interface {
	Send(context.Context, dtoemail.SendRequest) ([]domainmessage.Job, error)
	SendOTP(context.Context, dtoemail.OTPRequest) ([]domainmessage.Job, error)
	SendPasswordReset(context.Context, dtoemail.PasswordResetRequest) ([]domainmessage.Job, error)
}
