package email

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	domainemail "service-sender/internal/domain/email"
)

func requestHash(key []byte, payload domainemail.PayloadV1, attachments []domainemail.Attachment) []byte {
	canonical := struct {
		SchemaVersion int                       `json:"schema_version"`
		Channel       string                    `json:"channel"`
		Type          string                    `json:"type"`
		From          domainemail.PayloadSender `json:"from"`
		To            string                    `json:"to"`
		ReplyTo       *string                   `json:"reply_to"`
		Subject       string                    `json:"subject"`
		TextBody      string                    `json:"text_body"`
		HTMLBody      string                    `json:"html_body"`
		Attachments   []canonicalAttachment     `json:"attachments"`
		AppName       string                    `json:"app_name"`
	}{
		SchemaVersion: payload.SchemaVersion, Channel: payload.Channel, Type: payload.Type,
		From: payload.From, To: payload.To, ReplyTo: payload.ReplyTo, Subject: payload.Subject,
		TextBody: payload.TextBody, HTMLBody: payload.HTMLBody, AppName: payload.AppName,
		Attachments: make([]canonicalAttachment, 0, len(attachments)),
	}
	for _, attachment := range attachments {
		digest := sha256.Sum256(attachment.Content)
		canonical.Attachments = append(canonical.Attachments, canonicalAttachment{Name: attachment.Name, ContentHash: hex.EncodeToString(digest[:])})
	}
	encoded, _ := json.Marshal(canonical)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(encoded)
	return mac.Sum(nil)
}

type canonicalAttachment struct {
	Name        string `json:"name"`
	ContentHash string `json:"content_sha256"`
}
