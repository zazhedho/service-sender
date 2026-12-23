package email

import "time"

type PayloadV1 struct {
	SchemaVersion int                 `json:"schema_version"`
	JobID         string              `json:"job_id"`
	Channel       string              `json:"channel"`
	Type          string              `json:"type"`
	From          PayloadSender       `json:"from"`
	To            string              `json:"to"`
	ReplyTo       *string             `json:"reply_to"`
	Subject       string              `json:"subject"`
	TextBody      string              `json:"text_body"`
	HTMLBody      string              `json:"html_body"`
	Attachments   []PayloadAttachment `json:"attachments"`
	AppName       string              `json:"app_name"`
	CreatedAt     time.Time           `json:"created_at"`
}
