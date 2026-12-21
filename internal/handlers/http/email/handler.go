package email

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/zazhedho/gokit"
	"github.com/zazhedho/logus"

	domainemail "service-sender/internal/domain/email"
	domainmessage "service-sender/internal/domain/message"
	dtoemail "service-sender/internal/dto/email"
)

type Handler struct {
	service Service
}

func New(service Service) *Handler { return &Handler{service: service} }

func (h *Handler) Send(ctx *gin.Context) {
	var req dtoemail.SendRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		badRequest(ctx, "Send", err)
		return
	}
	jobs, err := h.service.Send(ctx.Request.Context(), req)
	h.respond(ctx, "Send", jobs, err)
}

func (h *Handler) SendOTP(ctx *gin.Context) {
	var req dtoemail.OTPRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		badRequest(ctx, "SendOTP", err)
		return
	}
	jobs, err := h.service.SendOTP(ctx.Request.Context(), req)
	h.respond(ctx, "SendOTP", jobs, err)
}

func (h *Handler) SendPasswordReset(ctx *gin.Context) {
	var req dtoemail.PasswordResetRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		badRequest(ctx, "SendPasswordReset", err)
		return
	}
	jobs, err := h.service.SendPasswordReset(ctx.Request.Context(), req)
	h.respond(ctx, "SendPasswordReset", jobs, err)
}

func (h *Handler) respond(ctx *gin.Context, method string, jobs []domainmessage.Job, err error) {
	if err != nil {
		fail(ctx, method, err)
		return
	}
	result := make([]jobResponse, len(jobs))
	for i, job := range jobs {
		result[i] = jobResponse{JobID: job.ID, Recipient: job.Recipient, Status: job.Status}
	}
	ctx.JSON(http.StatusAccepted, gokit.Response(http.StatusAccepted, "Email accepted and queued", gokit.RequestID(ctx), map[string]any{
		"jobs": result,
	}))
}

type jobResponse struct {
	JobID     string               `json:"job_id"`
	Recipient string               `json:"recipient"`
	Status    domainmessage.Status `json:"status"`
}

func badRequest(ctx *gin.Context, method string, err error) {
	logus.LogContextf(ctx, logus.LevelWarn, "[EmailHandler][%s]; BindJSON; Error: %v", method, err)
	ctx.JSON(http.StatusBadRequest, gokit.ErrorResponse(http.StatusBadRequest, gokit.MsgInvalidRequest, gokit.RequestID(ctx), "invalid request body"))
}

func fail(ctx *gin.Context, method string, err error) {
	status, detail := emailErrorResponse(err)
	level := logus.LevelError
	if status < http.StatusInternalServerError {
		level = logus.LevelWarn
	}
	logus.LogContextf(ctx, level, "[EmailHandler][%s]; Service.%s; Error: %v", method, method, err)
	if status == http.StatusInternalServerError {
		ctx.JSON(status, gokit.InternalServerError(gokit.RequestID(ctx)))
		return
	}
	message := gokit.MsgInvalidRequest
	if status == http.StatusConflict {
		message = "The request conflicts with the current state of the resource"
	}
	ctx.JSON(status, gokit.ErrorResponse(status, message, gokit.RequestID(ctx), detail))
}

func emailErrorResponse(err error) (int, string) {
	switch {
	case errors.Is(err, domainmessage.ErrIdempotencyConflict):
		return http.StatusConflict, "idempotency key conflicts with an existing request"
	case errors.Is(err, domainemail.ErrSubjectRequired), errors.Is(err, domainemail.ErrBodyRequired),
		errors.Is(err, domainemail.ErrTemplateNotFound), errors.Is(err, domainemail.ErrUnknownSender),
		errors.Is(err, domainemail.ErrTooManyRecipients), errors.Is(err, domainemail.ErrAttachmentsTooLarge),
		errors.Is(err, domainemail.ErrInvalidResetURL), errors.Is(err, domainemail.ErrInvalidAppName),
		errors.Is(err, domainemail.ErrNoRecipients), errors.Is(err, domainemail.ErrInvalidEmail),
		errors.Is(err, domainemail.ErrInvalidContent), errors.Is(err, domainemail.ErrInvalidType),
		errors.Is(err, domainemail.ErrDedicatedTemplate):
		return http.StatusBadRequest, err.Error()
	default:
		return http.StatusInternalServerError, gokit.MsgSomethingWrong
	}
}
