package email

import domainemail "service-sender/internal/domain/email"

type SendRequest struct {
	Type           string                   `json:"type" binding:"required,oneof=campaign info notification"`
	To             []string                 `json:"to" binding:"required,min=1,max=50,dive,required,email,max=254"`
	SenderID       string                   `json:"sender_id" binding:"omitempty,max=100"`
	Subject        string                   `json:"subject" binding:"omitempty,max=200"`
	TextBody       string                   `json:"text_body" binding:"omitempty,max=10000"`
	HTMLBody       string                   `json:"html_body" binding:"omitempty,max=50000"`
	ReplyTo        string                   `json:"reply_to" binding:"omitempty,email,max=254"`
	TemplateKey    string                   `json:"template_key" binding:"omitempty,max=100"`
	TemplateData   map[string]any           `json:"template_data"`
	IdempotencyKey string                   `json:"idempotency_key" binding:"omitempty,max=100"`
	Attachments    []domainemail.Attachment `json:"-"`
}

type OTPRequest struct {
	To               string `json:"to" binding:"required,email,max=254"`
	Code             string `json:"code" binding:"required,max=1000"`
	ExpiresInMinutes int    `json:"expires_in_minutes" binding:"required,min=1"`
	AppName          string `json:"app_name" binding:"omitempty,max=100"`
	SenderID         string `json:"sender_id" binding:"omitempty,max=100"`
	IdempotencyKey   string `json:"idempotency_key" binding:"omitempty,max=100"`
}

type PasswordResetRequest struct {
	To               string `json:"to" binding:"required,email,max=254"`
	ResetURL         string `json:"reset_url" binding:"required,max=2048"`
	ExpiresInMinutes int    `json:"expires_in_minutes" binding:"required,min=1"`
	AppName          string `json:"app_name" binding:"omitempty,max=100"`
	SenderID         string `json:"sender_id" binding:"omitempty,max=100"`
	IdempotencyKey   string `json:"idempotency_key" binding:"omitempty,max=100"`
}
