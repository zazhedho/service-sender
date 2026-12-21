package config

import (
	"time"

	"github.com/zazhedho/gokit"

	domainmessage "service-sender/internal/domain/message"
)

const maxSizeMB = 1024

func FromEnv() Config {
	appName := gokit.GetEnv("APP_NAME", "")
	queues := make([]Queue, 0, len(domainmessage.Channels))
	for _, channel := range domainmessage.Channels {
		queues = append(queues, Queue{Name: channel.Queue(), RoutingKey: channel.RoutingKey()})
	}
	return Config{
		App: App{
			Name:     appName,
			Env:      gokit.GetEnv("APP_ENV", ""),
			Port:     gokit.GetEnv("PORT", ""),
			Timezone: gokit.GetEnv("APP_TIMEZONE", "Asia/Jakarta"),
		},
		HTTP: HTTP{
			ReadHeaderTimeout: gokit.GetEnv("HTTP_READ_HEADER_TIMEOUT", 10*time.Second),
			ReadTimeout:       gokit.GetEnv("HTTP_READ_TIMEOUT", 35*time.Second),
			WriteTimeout:      gokit.GetEnv("HTTP_WRITE_TIMEOUT", 35*time.Second),
			IdleTimeout:       gokit.GetEnv("HTTP_IDLE_TIMEOUT", 60*time.Second),
			ShutdownTimeout:   gokit.GetEnv("HTTP_SHUTDOWN_TIMEOUT", 15*time.Second),
			ShutdownDelay:     gokit.GetEnv("HTTP_SHUTDOWN_DELAY", 5*time.Second),
			MaxBodyBytes:      megabytes("HTTP_MAX_BODY_MB", 10),
			TrustedProxies:    gokit.GetEnv("TRUSTED_PROXIES", []string(nil)),
		},
		Database: Database{
			URL:             gokit.GetEnv("DATABASE_URL", ""),
			Host:            gokit.GetEnv("DB_HOST", ""),
			Port:            gokit.GetEnv("DB_PORT", ""),
			Username:        gokit.GetEnv("DB_USERNAME", ""),
			Password:        gokit.GetEnv("DB_PASS", ""),
			Name:            gokit.GetEnv("DB_NAME", ""),
			SSLMode:         gokit.GetEnv("DB_SSLMODE", "disable"),
			MaxOpenConns:    gokit.GetEnv("DB_MAX_OPEN_CONNS", 100),
			MaxIdleConns:    gokit.GetEnv("DB_MAX_IDLE_CONNS", 10),
			ConnMaxLifetime: gokit.GetEnv("DB_CONN_MAX_LIFETIME", time.Hour),
			ConnMaxIdleTime: gokit.GetEnv("DB_CONN_MAX_IDLE_TIME", 5*time.Minute),
		},
		Migrate: Migrate{
			Run:  gokit.GetEnv("RUN_MIGRATION", true),
			Path: gokit.GetEnv("PATH_MIGRATE", "file://migrations"),
		},
		API:      API{Key: gokit.GetEnv("EMAIL_API_KEY", "")},
		RabbitMQ: RabbitMQ{URL: gokit.GetEnv("RABBITMQ_URL", ""), Queues: queues},
		Outbox: Outbox{
			BatchSize:      gokit.GetEnv("OUTBOX_BATCH_SIZE", 100),
			PollInterval:   gokit.GetEnv("OUTBOX_POLL_INTERVAL", time.Second),
			PublishTimeout: gokit.GetEnv("OUTBOX_PUBLISH_TIMEOUT", 10*time.Second),
		},
		Retention: Retention{Days: gokit.GetEnv("EMAIL_RETENTION_DAYS", 90)},
		Email:     emailFromEnv(appName),
		MCP:       mcpFromEnv(),
	}
}

func megabytes(key string, def int) int64 {
	n := gokit.GetEnv(key, def)
	if n < 1 || n > maxSizeMB {
		return 0
	}
	return int64(n) << 20
}
