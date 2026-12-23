package config

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/zazhedho/gokit"

	domainemail "service-sender/internal/domain/email"
)

const maxRetentionDays = 106751

func (c Config) Validate() error {
	var problems []string
	if err := gokit.EnvErrors(); err != nil {
		problems = append(problems, strings.ReplaceAll(err.Error(), "\n", "; "))
	}
	for _, check := range [][]string{
		c.validateApp(), c.validateHTTP(), c.validateDatabase(), c.validateAPI(),
		c.validateRabbitMQ(), c.validateWorkers(), c.validateEmail(), c.validateMCP(), c.validatePlaceholders(),
	} {
		problems = append(problems, check...)
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

func (c Config) validateApp() []string {
	var problems []string
	if strings.TrimSpace(c.App.Name) == "" {
		problems = append(problems, "APP_NAME is required")
	}
	if strings.TrimSpace(c.App.Env) == "" {
		problems = append(problems, "APP_ENV is required")
	}
	if !validPort(c.App.Port) {
		problems = append(problems, "PORT must be a number between 1 and 65535")
	}
	if c.App.Timezone == "" || c.App.Timezone == "Local" {
		problems = append(problems, "APP_TIMEZONE must be an IANA time zone name")
	} else if _, err := time.LoadLocation(c.App.Timezone); err != nil {
		problems = append(problems, "APP_TIMEZONE is not a known time zone")
	}
	return problems
}

func (c Config) validateHTTP() []string {
	var problems []string
	for _, check := range []struct {
		key   string
		value time.Duration
	}{
		{"HTTP_READ_HEADER_TIMEOUT", c.HTTP.ReadHeaderTimeout},
		{"HTTP_READ_TIMEOUT", c.HTTP.ReadTimeout},
		{"HTTP_WRITE_TIMEOUT", c.HTTP.WriteTimeout},
		{"HTTP_IDLE_TIMEOUT", c.HTTP.IdleTimeout},
		{"HTTP_SHUTDOWN_TIMEOUT", c.HTTP.ShutdownTimeout},
	} {
		if check.value <= 0 {
			problems = append(problems, check.key+" must be greater than zero")
		}
	}
	if c.HTTP.ShutdownDelay < 0 || c.HTTP.ShutdownDelay >= c.HTTP.ShutdownTimeout {
		problems = append(problems, "HTTP_SHUTDOWN_DELAY must be zero or more and less than HTTP_SHUTDOWN_TIMEOUT")
	}
	if c.HTTP.MaxBodyBytes <= 0 {
		problems = append(problems, "HTTP_MAX_BODY_MB must be between 1 and 1024")
	}
	for _, proxy := range c.HTTP.TrustedProxies {
		if !validProxy(proxy) {
			problems = append(problems, "TRUSTED_PROXIES must contain IP addresses or CIDRs")
			break
		}
	}
	return problems
}

func (c Config) validateDatabase() []string {
	d := c.Database
	var problems []string
	if d.URL == "" {
		for _, check := range []struct{ key, value string }{
			{"DB_HOST", d.Host}, {"DB_PORT", d.Port}, {"DB_USERNAME", d.Username}, {"DB_NAME", d.Name},
		} {
			if strings.TrimSpace(check.value) == "" {
				problems = append(problems, check.key+" is required when DATABASE_URL is empty")
			}
		}
		if d.Port != "" && !validPort(d.Port) {
			problems = append(problems, "DB_PORT must be a number between 1 and 65535")
		}
	}
	switch d.SSLMode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
	default:
		problems = append(problems, "DB_SSLMODE must be a supported PostgreSQL SSL mode")
	}
	if d.MaxOpenConns <= 0 || d.MaxIdleConns < 0 || d.ConnMaxLifetime <= 0 || d.ConnMaxIdleTime <= 0 {
		problems = append(problems, "DB connection pool settings are invalid")
	}
	return problems
}

func (c Config) validateAPI() []string {
	if len(c.API.Key) < 32 {
		return []string{"EMAIL_API_KEY must be at least 32 characters"}
	}
	return nil
}

func (c Config) validateRabbitMQ() []string {
	if c.RabbitMQ.URL == "" {
		return []string{"RABBITMQ_URL is required"}
	}
	u, err := url.Parse(c.RabbitMQ.URL)
	if err != nil || (u.Scheme != "amqp" && u.Scheme != "amqps") || u.Hostname() == "" {
		return []string{"RABBITMQ_URL must be a valid amqp or amqps URL"}
	}
	return nil
}

func (c Config) validateWorkers() []string {
	var problems []string
	if c.Outbox.BatchSize < 1 {
		problems = append(problems, "OUTBOX_BATCH_SIZE must be greater than zero")
	}
	if c.Outbox.PollInterval <= 0 {
		problems = append(problems, "OUTBOX_POLL_INTERVAL must be greater than zero")
	}
	if c.Outbox.PublishTimeout <= 0 {
		problems = append(problems, "OUTBOX_PUBLISH_TIMEOUT must be greater than zero")
	}
	if c.Retention.Days < 1 || c.Retention.Days > maxRetentionDays {
		problems = append(problems, "EMAIL_RETENTION_DAYS must be between 1 and 106751")
	}
	return problems
}

func (c Config) validateEmail() []string {
	var problems []string
	if len(c.Email.IdempotencySecret) < 32 {
		problems = append(problems, "EMAIL_IDEMPOTENCY_SECRET must be at least 32 characters")
	}
	if c.Email.sendersError != "" {
		problems = append(problems, c.Email.sendersError)
	}
	if len(c.Email.Senders) == 0 {
		problems = append(problems, "EMAIL_VERIFIED_SENDERS must contain at least one sender")
	}
	if !hasSender(c.Email.Senders, c.Email.DefaultSenderID) {
		problems = append(problems, "EMAIL_DEFAULT_SENDER_ID must match a verified sender")
	}
	if strings.TrimSpace(c.Email.AppName) == "" || strings.ContainsAny(c.Email.AppName, "\r\n") || len([]rune(c.Email.AppName)) > 100 {
		problems = append(problems, "EMAIL_APP_NAME must be nonempty, at most 100 characters, and contain no newlines")
	}
	if !c.isDevelopment() && len(c.Email.ResetURLHosts) == 0 {
		problems = append(problems, "EMAIL_RESET_URL_HOSTS must contain at least one host outside development")
	}
	return problems
}

func hasSender(senders []domainemail.Sender, id string) bool {
	for _, sender := range senders {
		if sender.ID == id {
			return true
		}
	}
	return false
}

func (c Config) validateMCP() []string {
	if !c.MCP.Enabled {
		return nil
	}
	var problems []string
	host, port, err := net.SplitHostPort(c.MCP.Addr)
	if err != nil || host == "" || !validPort(port) {
		problems = append(problems, "MCP_ADDR must contain a valid host and port")
	}
	if len(c.MCP.ServerKey) < 32 || strings.IndexFunc(c.MCP.ServerKey, unicode.IsSpace) >= 0 {
		problems = append(problems, "MCP_SERVER_KEY must be at least 32 characters and must not contain whitespace")
	}
	return problems
}

func (c Config) validatePlaceholders() []string {
	if c.isDevelopment() {
		return nil
	}
	var problems []string
	secrets := []struct{ key, value string }{
		{"EMAIL_API_KEY", c.API.Key}, {"EMAIL_IDEMPOTENCY_SECRET", c.Email.IdempotencySecret},
		{"BREVO_API_KEY", c.MCP.BrevoAPIKey},
	}
	if c.MCP.Enabled {
		secrets = append(secrets, struct{ key, value string }{"MCP_SERVER_KEY", c.MCP.ServerKey})
	}
	for _, secret := range secrets {
		value := strings.ToLower(strings.TrimSpace(secret.value))
		if strings.HasPrefix(value, "change_me") || strings.HasPrefix(value, "changeme") || strings.HasPrefix(value, "your_") {
			problems = append(problems, secret.key+" must be replaced outside development")
		}
	}
	return problems
}

func validProxy(value string) bool {
	if _, err := netip.ParseAddr(value); err == nil {
		return true
	}
	_, err := netip.ParsePrefix(value)
	return err == nil
}

func validPort(value string) bool {
	port, err := strconv.Atoi(value)
	return err == nil && port >= 1 && port <= 65535
}

func (c Config) isDevelopment() bool {
	return strings.EqualFold(strings.TrimSpace(c.App.Env), "development")
}
