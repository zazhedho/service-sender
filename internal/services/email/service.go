package email

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	domainemail "service-sender/internal/domain/email"
	domainmessage "service-sender/internal/domain/message"
	dtoemail "service-sender/internal/dto/email"
)

const (
	maxAttachmentBytes      = 10 << 20
	maxAttachmentFanoutSize = 25 << 20
)

type Options struct {
	Senders           []domainemail.Sender
	DefaultSenderID   string
	AppName           string
	HashKey           []byte
	ResetURLHosts     []string
	AllowHTTPResetURL bool
	NewID             func() string
	Now               func() time.Time
}

type Service struct {
	enqueuer Enqueuer
	options  Options
	senders  map[string]domainemail.Sender
}

func NewService(enqueuer Enqueuer, options Options) *Service {
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.NewID == nil {
		options.NewID = func() string {
			id, err := uuid.NewV7()
			if err != nil {
				return ""
			}
			return id.String()
		}
	}
	senders := make(map[string]domainemail.Sender, len(options.Senders))
	for _, sender := range options.Senders {
		senders[sender.ID] = sender
	}
	return &Service{enqueuer: enqueuer, options: options, senders: senders}
}

func (s *Service) Send(ctx context.Context, req dtoemail.SendRequest) ([]domainmessage.Job, error) {
	if req.Type != "campaign" && req.Type != "info" && req.Type != "notification" {
		return nil, domainemail.ErrInvalidType
	}
	if templateKey := strings.TrimSpace(req.TemplateKey); templateKey == "otp" || templateKey == "password_reset" {
		return nil, domainemail.ErrDedicatedTemplate
	}
	return s.send(ctx, sendInput{
		messageType: req.Type, recipients: req.To, senderID: req.SenderID, subject: req.Subject,
		textBody: req.TextBody, htmlBody: req.HTMLBody, replyTo: req.ReplyTo, templateKey: req.TemplateKey,
		templateData: req.TemplateData, idempotencyKey: req.IdempotencyKey, attachments: req.Attachments,
	})
}

func (s *Service) SendOTP(ctx context.Context, req dtoemail.OTPRequest) ([]domainmessage.Job, error) {
	if strings.TrimSpace(req.Code) == "" || utf8.RuneCountInString(req.Code) > 1000 || req.ExpiresInMinutes < 1 {
		return nil, domainemail.ErrInvalidContent
	}
	return s.send(ctx, sendInput{
		messageType: "otp", recipients: []string{req.To}, senderID: req.SenderID, appName: req.AppName,
		templateKey: "otp", templateData: map[string]any{"Code": req.Code, "ExpiresInMinutes": req.ExpiresInMinutes},
		idempotencyKey: req.IdempotencyKey,
	})
}

func (s *Service) SendPasswordReset(ctx context.Context, req dtoemail.PasswordResetRequest) ([]domainmessage.Job, error) {
	if req.ExpiresInMinutes < 1 {
		return nil, domainemail.ErrInvalidContent
	}
	resetURL, err := validateResetURL(req.ResetURL, s.options.AllowHTTPResetURL, s.options.ResetURLHosts)
	if err != nil {
		return nil, err
	}
	return s.send(ctx, sendInput{
		messageType: "password_reset", recipients: []string{req.To}, senderID: req.SenderID, appName: req.AppName,
		templateKey: "password_reset", templateData: map[string]any{"ResetURL": resetURL, "ExpiresInMinutes": req.ExpiresInMinutes},
		idempotencyKey: req.IdempotencyKey,
	})
}

func (s *Service) Senders() []domainemail.Sender {
	return append([]domainemail.Sender(nil), s.options.Senders...)
}

type sendInput struct {
	messageType    string
	recipients     []string
	senderID       string
	appName        string
	subject        string
	textBody       string
	htmlBody       string
	replyTo        string
	templateKey    string
	templateData   map[string]any
	idempotencyKey string
	attachments    []domainemail.Attachment
}

func (s *Service) send(ctx context.Context, input sendInput) ([]domainmessage.Job, error) {
	prepared, err := s.prepareSend(input)
	if err != nil {
		return nil, err
	}
	items, err := s.newMessages(prepared)
	if err != nil {
		return nil, err
	}
	return s.enqueuer.Enqueue(ctx, items)
}

type preparedSend struct {
	input          sendInput
	recipients     []string
	sender         domainemail.Sender
	appName        string
	subject        string
	textBody       string
	htmlBody       string
	replyTo        *string
	idempotencyKey *string
	templateKey    *string
}

func (s *Service) prepareSend(input sendInput) (preparedSend, error) {
	recipients, err := normalizeRecipients(input.recipients)
	if err != nil {
		return preparedSend{}, err
	}
	senderID := strings.TrimSpace(input.senderID)
	if senderID == "" {
		senderID = s.options.DefaultSenderID
	}
	sender, ok := s.senders[senderID]
	if !ok {
		return preparedSend{}, domainemail.ErrUnknownSender
	}
	appName, err := validateAppName(resolveAppName(input.appName, s.options.AppName))
	if err != nil {
		return preparedSend{}, err
	}
	templateKey := strings.TrimSpace(input.templateKey)
	idempotencyKey := strings.TrimSpace(input.idempotencyKey)
	if input.replyTo != "" {
		input.replyTo = strings.TrimSpace(input.replyTo)
		if !validEmail(input.replyTo) {
			return preparedSend{}, domainemail.ErrInvalidEmail
		}
	}
	subject, textBody, htmlBody, err := renderEmailContent(input.subject, input.textBody, input.htmlBody, templateKey, input.templateData, appName)
	if err != nil {
		return preparedSend{}, err
	}
	if err := validateRenderedContent(subject, textBody, htmlBody, templateKey, idempotencyKey); err != nil {
		return preparedSend{}, err
	}
	if err := validateAttachments(input.attachments, len(recipients)); err != nil {
		return preparedSend{}, err
	}
	if utf8.RuneCountInString(input.replyTo) > 254 {
		return preparedSend{}, domainemail.ErrInvalidEmail
	}
	var replyTo *string
	if input.replyTo != "" {
		replyTo = &input.replyTo
	}
	var key *string
	if idempotencyKey != "" {
		key = &idempotencyKey
	}
	var template *string
	if templateKey != "" {
		template = &templateKey
	}
	return preparedSend{
		input: input, recipients: recipients, sender: sender, appName: appName,
		subject: subject, textBody: textBody, htmlBody: htmlBody,
		replyTo: replyTo, idempotencyKey: key, templateKey: template,
	}, nil
}

func validateAttachments(attachments []domainemail.Attachment, recipientCount int) error {
	attachmentBytes := 0
	for _, attachment := range attachments {
		if len(attachment.Content) > maxAttachmentBytes-attachmentBytes {
			return domainemail.ErrAttachmentsTooLarge
		}
		attachmentBytes += len(attachment.Content)
	}
	if attachmentBytes > 0 && attachmentBytes > maxAttachmentFanoutSize/recipientCount {
		return domainemail.ErrAttachmentsTooLarge
	}
	return nil
}

func (s *Service) newMessages(prepared preparedSend) ([]domainmessage.NewMessage, error) {
	now := s.options.Now().UTC()
	items := make([]domainmessage.NewMessage, 0, len(prepared.recipients))
	for _, recipient := range prepared.recipients {
		item, err := s.newMessage(prepared, recipient, now)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (s *Service) newMessage(prepared preparedSend, recipient string, now time.Time) (domainmessage.NewMessage, error) {
	jobID := s.options.NewID()
	if _, err := uuid.Parse(jobID); err != nil {
		return domainmessage.NewMessage{}, domainemail.ErrIDGeneration
	}
	payload := domainemail.PayloadV1{
		SchemaVersion: 1, JobID: jobID, Channel: string(domainmessage.ChannelEmail), Type: prepared.input.messageType,
		From: domainemail.PayloadSender{Email: prepared.sender.Email, Name: prepared.sender.Name}, To: recipient, ReplyTo: prepared.replyTo,
		Subject: prepared.subject, TextBody: prepared.textBody, HTMLBody: prepared.htmlBody, Attachments: make([]domainemail.PayloadAttachment, 0, len(prepared.input.attachments)),
		AppName: prepared.appName, CreatedAt: now,
	}
	for _, attachment := range prepared.input.attachments {
		payload.Attachments = append(payload.Attachments, domainemail.PayloadAttachment{
			Name: attachment.Name, ContentBase64: base64.StdEncoding.EncodeToString(attachment.Content),
		})
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return domainmessage.NewMessage{}, fmt.Errorf("marshal email payload: %w", err)
	}
	hash := requestHash(s.options.HashKey, payload, prepared.input.attachments)
	subjectCopy := prepared.subject
	job := domainmessage.Job{
		ID: jobID, Channel: domainmessage.ChannelEmail, Type: prepared.input.messageType, SenderID: prepared.sender.ID,
		Recipient: recipient, Subject: &subjectCopy, TemplateKey: prepared.templateKey, IdempotencyKey: prepared.idempotencyKey,
		RequestHash: hash, Status: domainmessage.StatusQueued, CreatedAt: now, UpdatedAt: now,
	}
	return domainmessage.NewMessage{Job: job, Outbox: domainmessage.OutboxEntry{
		JobID: jobID, RoutingKey: domainmessage.ChannelEmail.RoutingKey(), Payload: encoded, NextTryAt: now, CreatedAt: now,
	}}, nil
}

func resolveAppName(request, configured string) string {
	if strings.ContainsAny(request, "\r\n") || strings.TrimSpace(request) != "" {
		return request
	}
	return configured
}
