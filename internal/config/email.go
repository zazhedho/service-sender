package config

import (
	"encoding/json"
	"io"
	"net/mail"
	"strings"
	"unicode"

	"github.com/zazhedho/gokit"

	domainemail "service-sender/internal/domain/email"
)

func emailFromEnv(appName string) Email {
	var cfg Email
	cfg.IdempotencySecret = gokit.GetEnv("EMAIL_IDEMPOTENCY_SECRET", "")
	cfg.DefaultSenderID = gokit.GetEnv("EMAIL_DEFAULT_SENDER_ID", "")
	cfg.AppName = gokit.GetEnv("EMAIL_APP_NAME", "")
	if strings.TrimSpace(cfg.AppName) == "" {
		cfg.AppName = appName
	}
	cfg.ResetURLHosts = splitHosts(gokit.GetEnv("EMAIL_RESET_URL_HOSTS", ""))
	cfg.Senders, cfg.sendersError = parseEmailSenders(gokit.GetEnv("EMAIL_VERIFIED_SENDERS", ""))
	return cfg
}

func parseEmailSenders(raw string) ([]domainemail.Sender, string) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var senders []domainemail.Sender
	if err := decoder.Decode(&senders); err != nil {
		return nil, "EMAIL_VERIFIED_SENDERS must be a JSON array of id, email and name"
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF || len(senders) == 0 {
		return nil, "EMAIL_VERIFIED_SENDERS must be a single nonempty JSON array"
	}
	ids, emails := make(map[string]bool), make(map[string]bool)
	for _, sender := range senders {
		if sender.ID == "" || strings.IndexFunc(sender.ID, unicode.IsSpace) >= 0 || ids[sender.ID] {
			return nil, "EMAIL_VERIFIED_SENDERS requires unique nonempty IDs without whitespace"
		}
		address, err := mail.ParseAddress(sender.Email)
		email := strings.ToLower(sender.Email)
		if strings.ContainsAny(sender.Email+sender.Name, "\r\n") || err != nil || address.Address != sender.Email || emails[email] {
			return nil, "EMAIL_VERIFIED_SENDERS requires unique bare email addresses and safe display names"
		}
		ids[sender.ID], emails[email] = true, true
	}
	return senders, ""
}

func splitHosts(raw string) []string {
	var hosts []string
	for _, host := range strings.Split(raw, ",") {
		if host = strings.TrimSpace(host); host != "" {
			hosts = append(hosts, host)
		}
	}
	return hosts
}
