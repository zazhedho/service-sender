package config

import (
	"strings"
	"testing"

	domainemail "service-sender/internal/domain/email"
)

func TestEmailConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Config)
		want string
	}{
		{name: "valid", edit: func(*Config) {}},
		{name: "short idempotency secret", edit: func(c *Config) { c.Email.IdempotencySecret = "short" }, want: "EMAIL_IDEMPOTENCY_SECRET"},
		{name: "missing default sender", edit: func(c *Config) { c.Email.DefaultSenderID = "missing" }, want: "EMAIL_DEFAULT_SENDER_ID"},
		{name: "placeholder secret", edit: func(c *Config) {
			c.App.Env = "production"
			c.Email.IdempotencySecret = "change_me_secret_which_is_long_enough"
		}, want: "EMAIL_IDEMPOTENCY_SECRET"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validConfig()
			cfg.Email = Email{
				IdempotencySecret: strings.Repeat("s", 32),
				Senders:           []domainemail.Sender{{ID: "main", Email: "no-reply@example.com", Name: "Example"}},
				DefaultSenderID:   "main", AppName: "Example", ResetURLHosts: []string{"app.example.com"},
			}
			tc.edit(&cfg)
			err := cfg.Validate()
			if tc.want == "" && err != nil {
				t.Fatalf("Validate = %v", err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("Validate = %v, want %s error", err, tc.want)
			}
		})
	}
}

func TestPlaceholderSecretsAllowedOnlyInDevelopment(t *testing.T) {
	for _, env := range []string{"dev", "local", "test", "production"} {
		t.Run(env, func(t *testing.T) {
			cfg := validConfig()
			cfg.App.Env = env
			cfg.Email = Email{
				IdempotencySecret: "change_me_with_a_long_placeholder_secret",
				Senders:           []domainemail.Sender{{ID: "main", Email: "no-reply@example.com", Name: "Example"}},
				DefaultSenderID:   "main", AppName: "Example",
			}
			if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "EMAIL_IDEMPOTENCY_SECRET must be replaced") {
				t.Fatalf("Validate = %v, want placeholder secret error", err)
			}
		})
	}
	development := validConfig()
	development.App.Env = "development"
	development.Email = Email{
		IdempotencySecret: "change_me_with_a_long_placeholder_secret",
		Senders:           []domainemail.Sender{{ID: "main", Email: "no-reply@example.com", Name: "Example"}},
		DefaultSenderID:   "main", AppName: "Example",
	}
	if err := development.Validate(); err != nil {
		t.Fatalf("development Validate = %v, want nil", err)
	}
}

func TestResetURLHostsRequiredOutsideDevelopment(t *testing.T) {
	cfg := validConfig()
	cfg.Email = Email{
		IdempotencySecret: strings.Repeat("s", 32),
		Senders:           []domainemail.Sender{{ID: "main", Email: "no-reply@example.com", Name: "Example"}},
		DefaultSenderID:   "main", AppName: "Example",
	}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "EMAIL_RESET_URL_HOSTS") {
		t.Fatalf("production config without reset hosts = %v, want EMAIL_RESET_URL_HOSTS error", err)
	}
	cfg.App.Env = "development"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("development config without reset hosts = %v, want nil", err)
	}
}

func TestParseEmailSenders(t *testing.T) {
	tests := []struct {
		name string
		json string
		ok   bool
	}{
		{name: "valid", json: `[{"id":"main","email":"no-reply@example.com","name":"Example"}]`, ok: true},
		{name: "unknown field", json: `[{"id":"main","email":"no-reply@example.com","name":"Example","extra":true}]`},
		{name: "duplicate ID", json: `[{"id":"main","email":"one@example.com","name":"One"},{"id":"main","email":"two@example.com","name":"Two"}]`},
		{name: "duplicate email", json: `[{"id":"one","email":"same@example.com","name":"One"},{"id":"two","email":"SAME@example.com","name":"Two"}]`},
		{name: "unsafe display name", json: `[{"id":"main","email":"no-reply@example.com","name":"Example\nInjected"}]`},
		{name: "trailing value", json: `[{"id":"main","email":"no-reply@example.com","name":"Example"}] []`},
		{name: "empty", json: `[]`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			senders, errText := parseEmailSenders(tc.json)
			if (errText == "") != tc.ok || (tc.ok && len(senders) != 1) {
				t.Fatalf("parseEmailSenders = (%+v, %q), want success=%v", senders, errText, tc.ok)
			}
		})
	}
}
