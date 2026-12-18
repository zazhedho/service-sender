package message

import (
	"context"
	"errors"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	domainmessage "service-sender/internal/domain/message"
)

type GetMessageStatusInput struct {
	JobID string `json:"job_id" jsonschema:"message job UUID"`
}

type StatusOutput struct {
	JobID             string                        `json:"job_id"`
	Channel           domainmessage.Channel         `json:"channel"`
	Type              string                        `json:"type"`
	Recipient         string                        `json:"recipient"`
	Status            domainmessage.Status          `json:"status"`
	Attempts          int                           `json:"attempts"`
	ProviderMessageID *string                       `json:"provider_message_id"`
	LastError         *string                       `json:"last_error"`
	CreatedAt         time.Time                     `json:"created_at"`
	PublishedAt       *time.Time                    `json:"published_at"`
	ProcessingAt      *time.Time                    `json:"processing_at"`
	SentAt            *time.Time                    `json:"sent_at"`
	FailedAt          *time.Time                    `json:"failed_at"`
	Events            []domainmessage.ProviderEvent `json:"events"`
}

func Register(server *mcpsdk.Server, service Service) {
	openWorld := true
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "get_message_status",
		Description: "Get the current status of a queued message and available provider events.",
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &openWorld},
	}, func(ctx context.Context, _ *mcpsdk.CallToolRequest, input GetMessageStatusInput) (*mcpsdk.CallToolResult, StatusOutput, error) {
		job, events, err := service.Status(ctx, input.JobID)
		if err != nil && job.ID == "" {
			if errors.Is(err, domainmessage.ErrNotFound) {
				return nil, StatusOutput{}, errors.New("message not found")
			}
			return nil, StatusOutput{}, errors.New("message status is unavailable")
		}
		if events == nil {
			events = []domainmessage.ProviderEvent{}
		}
		return nil, StatusOutput{
			JobID: job.ID, Channel: job.Channel, Type: job.Type, Recipient: job.Recipient,
			Status: job.Status, Attempts: job.Attempts, ProviderMessageID: job.ProviderMessageID,
			LastError: job.LastError, CreatedAt: job.CreatedAt, PublishedAt: job.PublishedAt,
			ProcessingAt: job.ProcessingAt, SentAt: job.SentAt, FailedAt: job.FailedAt, Events: events,
		}, nil
	})
}
