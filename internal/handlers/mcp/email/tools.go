package email

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	domainemail "service-sender/internal/domain/email"
	domainmessage "service-sender/internal/domain/message"
	dtoemail "service-sender/internal/dto/email"
)

const maxEmailAttachmentBytes = 10 << 20

type SendEmailInput struct {
	SenderID       string                     `json:"sender_id,omitempty" jsonschema:"verified sender ID; omit to use the configured default"`
	To             []string                   `json:"to" jsonschema:"recipient email addresses"`
	Subject        string                     `json:"subject" jsonschema:"email subject, maximum 200 characters"`
	TextBody       string                     `json:"text_body,omitempty" jsonschema:"plain text content, maximum 10000 characters"`
	HTMLBody       string                     `json:"html_body,omitempty" jsonschema:"HTML content, maximum 50000 characters"`
	ReplyTo        string                     `json:"reply_to,omitempty" jsonschema:"optional reply-to email address"`
	Type           string                     `json:"type,omitempty" jsonschema:"campaign, info, or notification; defaults to notification"`
	TemplateKey    string                     `json:"template_key,omitempty" jsonschema:"optional email template key"`
	TemplateData   map[string]any             `json:"template_data,omitempty" jsonschema:"optional template values"`
	IdempotencyKey string                     `json:"idempotency_key,omitempty" jsonschema:"optional idempotency key, maximum 100 characters"`
	Attachments    []SendEmailAttachmentInput `json:"attachments,omitempty" jsonschema:"optional Base64 files, at most 10 MiB decoded total"`
}

type SendEmailAttachmentInput struct {
	Name          string `json:"name" jsonschema:"filename without a path"`
	ContentBase64 string `json:"content_base64" jsonschema:"file bytes encoded as standard Base64"`
}

type SendEmailOutput struct {
	Jobs []emailJob `json:"jobs"`
}

type emailJob struct {
	JobID     string               `json:"job_id"`
	Recipient string               `json:"recipient"`
	Status    domainmessage.Status `json:"status"`
}

type emailSendersOutput struct {
	Senders []domainemail.Sender `json:"senders"`
}

func Register(server *mcpsdk.Server, service Service) {
	closedWorld, openWorld, destructive := false, true, true
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "list_email_senders",
		Description: "List email senders verified by the operator. Use one of these sender IDs when choosing a sender.",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &closedWorld},
	}, func(_ context.Context, _ *mcpsdk.CallToolRequest, _ struct{}) (*mcpsdk.CallToolResult, emailSendersOutput, error) {
		return nil, emailSendersOutput{Senders: service.Senders()}, nil
	})
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "send_email",
		Description: "Queue email for delivery using a verified sender. Success means accepted and queued, not delivered.",
		Annotations: &mcpsdk.ToolAnnotations{DestructiveHint: &destructive, OpenWorldHint: &openWorld},
	}, sendEmailTool(service))
}

func sendEmailTool(service Service) func(context.Context, *mcpsdk.CallToolRequest, SendEmailInput) (*mcpsdk.CallToolResult, SendEmailOutput, error) {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, input SendEmailInput) (*mcpsdk.CallToolResult, SendEmailOutput, error) {
		attachments, err := decodeEmailAttachments(input.Attachments)
		if err != nil {
			return nil, SendEmailOutput{}, err
		}
		if strings.TrimSpace(input.Type) == "" {
			input.Type = "notification"
		}
		jobs, err := service.Send(ctx, dtoemail.SendRequest{
			Type: input.Type, To: input.To, SenderID: input.SenderID, Subject: input.Subject,
			TextBody: input.TextBody, HTMLBody: input.HTMLBody, ReplyTo: input.ReplyTo,
			TemplateKey: input.TemplateKey, TemplateData: input.TemplateData,
			IdempotencyKey: input.IdempotencyKey, Attachments: attachments,
		})
		if err != nil {
			if isEmailInputError(err) || errors.Is(err, domainmessage.ErrIdempotencyConflict) {
				return nil, SendEmailOutput{}, err
			}
			return nil, SendEmailOutput{}, errors.New("email could not be queued")
		}
		output := SendEmailOutput{Jobs: make([]emailJob, len(jobs))}
		for i, job := range jobs {
			output.Jobs[i] = emailJob{JobID: job.ID, Recipient: job.Recipient, Status: job.Status}
		}
		return nil, output, nil
	}
}

func decodeEmailAttachments(inputs []SendEmailAttachmentInput) ([]domainemail.Attachment, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	attachments := make([]domainemail.Attachment, 0, len(inputs))
	totalBytes := 0
	for _, input := range inputs {
		if !utf8.ValidString(input.Name) || strings.TrimSpace(input.Name) == "" || input.Name == "." || input.Name == ".." || len(input.Name) > 255 ||
			strings.ContainsAny(input.Name, `/\`) || strings.IndexFunc(input.Name, unicode.IsControl) >= 0 {
			return nil, errors.New("invalid attachment; check its filename and Base64 content")
		}
		content, err := base64.StdEncoding.Strict().DecodeString(input.ContentBase64)
		if err != nil || len(content) == 0 {
			return nil, errors.New("invalid attachment; check its filename and Base64 content")
		}
		if len(content) > maxEmailAttachmentBytes-totalBytes {
			return nil, errors.New("attachments exceed the 10 MiB total limit")
		}
		totalBytes += len(content)
		attachments = append(attachments, domainemail.Attachment{Name: input.Name, Content: content})
	}
	return attachments, nil
}

func isEmailInputError(err error) bool {
	return errors.Is(err, domainemail.ErrSubjectRequired) || errors.Is(err, domainemail.ErrBodyRequired) ||
		errors.Is(err, domainemail.ErrTemplateNotFound) || errors.Is(err, domainemail.ErrUnknownSender) ||
		errors.Is(err, domainemail.ErrTooManyRecipients) || errors.Is(err, domainemail.ErrAttachmentsTooLarge) ||
		errors.Is(err, domainemail.ErrInvalidResetURL) || errors.Is(err, domainemail.ErrInvalidAppName) ||
		errors.Is(err, domainemail.ErrNoRecipients) || errors.Is(err, domainemail.ErrInvalidEmail) ||
		errors.Is(err, domainemail.ErrInvalidContent) || errors.Is(err, domainemail.ErrInvalidType) ||
		errors.Is(err, domainemail.ErrDedicatedTemplate)
}
