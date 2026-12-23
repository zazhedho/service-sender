package email

import "errors"

var (
	ErrSubjectRequired     = errors.New("subject is required")
	ErrBodyRequired        = errors.New("email body is required")
	ErrTemplateNotFound    = errors.New("email template not found")
	ErrDedicatedTemplate   = errors.New("OTP and password-reset templates require their dedicated endpoint")
	ErrUnknownSender       = errors.New("email sender is unknown")
	ErrTooManyRecipients   = errors.New("too many email recipients")
	ErrAttachmentsTooLarge = errors.New("email attachments are too large")
	ErrInvalidResetURL     = errors.New("reset URL is invalid")
	ErrInvalidAppName      = errors.New("app name is invalid")
	ErrNoRecipients        = errors.New("no email recipients")
	ErrInvalidEmail        = errors.New("email address is invalid")
	ErrInvalidContent      = errors.New("email content is invalid")
	ErrInvalidType         = errors.New("email type is invalid")
	ErrIDGeneration        = errors.New("could not generate message ID")
)
