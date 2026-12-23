package message

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/zazhedho/gokit"
	"github.com/zazhedho/logus"

	domainmessage "service-sender/internal/domain/message"
)

type Handler struct {
	service Service
}

func New(service Service) *Handler { return &Handler{service: service} }

func (h *Handler) Get(ctx *gin.Context) {
	job, events, err := h.service.Status(ctx.Request.Context(), ctx.Param("job_id"))
	if errors.Is(err, domainmessage.ErrNotFound) {
		logID := gokit.RequestID(ctx)
		ctx.JSON(http.StatusNotFound, gokit.ErrorResponse(http.StatusNotFound, gokit.MsgResourceNotFound, logID, "message not found"))
		return
	}
	if err != nil && job.ID == "" {
		logus.LogContext(ctx, logus.LevelError, "message status lookup failed:", err)
		ctx.JSON(http.StatusInternalServerError, gokit.InternalServerError(gokit.RequestID(ctx)))
		return
	}
	if err != nil {
		logus.LogContext(ctx, logus.LevelWarn, "message provider events unavailable:", err)
		events = nil
	}
	if events == nil {
		events = []domainmessage.ProviderEvent{}
	}
	ctx.JSON(http.StatusOK, gokit.Response(http.StatusOK, "Get message status successfully", gokit.RequestID(ctx), statusResponse{
		JobID: job.ID, Channel: job.Channel, Type: job.Type, Recipient: job.Recipient, Status: job.Status,
		Attempts: job.Attempts, ProviderMessageID: job.ProviderMessageID, LastError: job.LastError,
		CreatedAt: job.CreatedAt, PublishedAt: job.PublishedAt, ProcessingAt: job.ProcessingAt,
		SentAt: job.SentAt, FailedAt: job.FailedAt, Events: events,
	}))
}

type statusResponse struct {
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
