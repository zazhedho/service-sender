package config

import (
	"strings"
	"testing"
	"time"
)

func TestValidateRequiresDatabase(t *testing.T) {
	cfg := validConfig()
	cfg.Database = Database{}

	err := cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("Validate = %v, want missing database error", err)
	}
}

func TestValidateRequiresRabbitMQ(t *testing.T) {
	cfg := validConfig()
	cfg.RabbitMQ.URL = ""

	err := cfg.Validate()
	if err == nil || !strings.Contains(err.Error(), "RABBITMQ_URL") {
		t.Fatalf("Validate = %v, want missing RabbitMQ error", err)
	}
}

func TestValidateRetentionDaysCannotOverflow(t *testing.T) {
	cfg := validConfig()
	cfg.Retention.Days = 106752
	if problems := cfg.validateWorkers(); len(problems) != 1 || !strings.Contains(problems[0], "EMAIL_RETENTION_DAYS") {
		t.Fatalf("validateWorkers = %v, want an EMAIL_RETENTION_DAYS range error", problems)
	}
	cfg.Retention.Days = 106751
	if problems := cfg.validateWorkers(); len(problems) != 0 {
		t.Fatalf("validateWorkers at safe boundary = %v, want no error", problems)
	}
}

func TestOutboxPublishTimeoutFromEnv(t *testing.T) {
	t.Setenv("OUTBOX_PUBLISH_TIMEOUT", "250ms")
	if got := FromEnv().Outbox.PublishTimeout; got != 250*time.Millisecond {
		t.Fatalf("publish timeout = %s, want 250ms", got)
	}
	cfg := validConfig()
	cfg.Outbox.PublishTimeout = 0
	if problems := cfg.validateWorkers(); len(problems) != 1 || !strings.Contains(problems[0], "OUTBOX_PUBLISH_TIMEOUT") {
		t.Fatalf("validateWorkers = %v, want publish timeout error", problems)
	}
}

func TestRabbitMQQueuesFromChannels(t *testing.T) {
	t.Setenv("RABBITMQ_URL", "amqp://localhost:5673/")
	got := FromEnv().RabbitMQ.Queues
	want := []Queue{{Name: "message.email", RoutingKey: "message.email.v1"}}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("RabbitMQ queues = %+v, want %+v", got, want)
	}
}

func validConfig() Config {
	return Config{
		App: App{Name: "sender-test", Env: "test", Port: "8080", Timezone: "UTC"},
		HTTP: HTTP{
			ReadHeaderTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second,
			IdleTimeout: time.Second, ShutdownTimeout: time.Second, MaxBodyBytes: 10 << 20,
		},
		Database: Database{
			URL: "postgres://localhost/test?sslmode=disable", SSLMode: "disable",
			MaxOpenConns: 100, MaxIdleConns: 10, ConnMaxLifetime: time.Hour, ConnMaxIdleTime: 5 * time.Minute,
		},
		API:       API{Key: strings.Repeat("k", 32)},
		RabbitMQ:  RabbitMQ{URL: "amqp://test:test@localhost:5672/"},
		Outbox:    Outbox{BatchSize: 100, PollInterval: 1, PublishTimeout: time.Second},
		Retention: Retention{Days: 90},
		MCP:       MCP{Addr: "127.0.0.1:8081"},
	}
}
