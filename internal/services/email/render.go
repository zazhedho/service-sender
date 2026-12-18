package email

import (
	"fmt"
	"net/mail"
	"net/url"
	"strings"
	"unicode/utf8"

	domainemail "service-sender/internal/domain/email"
)

func normalizeRecipients(raw []string) ([]string, error) {
	capacity := min(len(raw), 51)
	seen := make(map[string]struct{}, capacity)
	recipients := make([]string, 0, min(capacity, 50))
	for _, value := range raw {
		address := strings.ToLower(strings.TrimSpace(value))
		if address == "" {
			continue
		}
		if _, ok := seen[address]; ok {
			continue
		}
		if len(recipients) == 50 {
			return nil, domainemail.ErrTooManyRecipients
		}
		parsed, err := mail.ParseAddress(address)
		if err != nil || parsed.Address != address {
			return nil, domainemail.ErrInvalidEmail
		}
		seen[address] = struct{}{}
		recipients = append(recipients, address)
	}
	if len(recipients) == 0 {
		return nil, domainemail.ErrNoRecipients
	}
	return recipients, nil
}

func validEmail(value string) bool {
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value
}

func validateAppName(value string) (string, error) {
	if strings.ContainsAny(value, "\r\n") {
		return "", domainemail.ErrInvalidAppName
	}
	value = strings.TrimSpace(value)
	if value == "" || utf8.RuneCountInString(value) > 100 {
		return "", domainemail.ErrInvalidAppName
	}
	return value, nil
}

func validateResetURL(raw string, allowHTTP bool, allowedHosts []string) (string, error) {
	value := strings.TrimSpace(raw)
	parsed, err := url.Parse(value)
	if err != nil || value == "" || parsed.Opaque != "" || parsed.User != nil || parsed.Hostname() == "" {
		return "", domainemail.ErrInvalidResetURL
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "https" && (!allowHTTP || scheme != "http") {
		return "", domainemail.ErrInvalidResetURL
	}
	if len(allowedHosts) > 0 {
		allowed := false
		for _, host := range allowedHosts {
			if strings.EqualFold(strings.TrimSpace(host), parsed.Hostname()) {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", domainemail.ErrInvalidResetURL
		}
	}
	return value, nil
}

func validateRenderedContent(subject, textBody, htmlBody, templateKey, idempotencyKey string) error {
	if strings.ContainsAny(subject, "\r\n") || utf8.RuneCountInString(subject) > 200 || utf8.RuneCountInString(textBody) > 10000 || utf8.RuneCountInString(htmlBody) > 50000 {
		return fmt.Errorf("%w: rendered content exceeds the allowed size", domainemail.ErrInvalidContent)
	}
	if utf8.RuneCountInString(templateKey) > 100 || utf8.RuneCountInString(idempotencyKey) > 100 {
		return domainemail.ErrInvalidContent
	}
	return nil
}

func defaultTemplateKey(messageType string) string {
	switch messageType {
	case "campaign":
		return "campaign_default"
	case "info":
		return "info_default"
	case "notification":
		return "notification_default"
	case "otp", "password_reset":
		return messageType
	default:
		return ""
	}
}
