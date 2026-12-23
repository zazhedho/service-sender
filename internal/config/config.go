package config

import (
	"fmt"
	"strings"
	"time"

	domainemail "service-sender/internal/domain/email"
)

type Config struct {
	App       App
	HTTP      HTTP
	Database  Database
	Migrate   Migrate
	API       API
	RabbitMQ  RabbitMQ
	Outbox    Outbox
	Retention Retention
	Email     Email
	MCP       MCP
}

type App struct{ Name, Env, Port, Timezone string }

type HTTP struct {
	ReadHeaderTimeout, ReadTimeout, WriteTimeout, IdleTimeout, ShutdownTimeout time.Duration
	ShutdownDelay                                                              time.Duration
	MaxBodyBytes                                                               int64
	TrustedProxies                                                             []string
}

type Database struct {
	URL, Host, Port, Username, Password, Name, SSLMode string
	MaxOpenConns, MaxIdleConns                         int
	ConnMaxLifetime, ConnMaxIdleTime                   time.Duration
}

type Migrate struct {
	Run, Only bool
	Path      string
}

type API struct{ Key string }

type RabbitMQ struct {
	URL    string
	Queues []Queue
}

type Queue struct {
	Name, RoutingKey string
}

type Outbox struct {
	BatchSize      int
	PollInterval   time.Duration
	PublishTimeout time.Duration
}

type Retention struct{ Days int }

type Email struct {
	IdempotencySecret string
	Senders           []domainemail.Sender
	DefaultSenderID   string
	AppName           string
	ResetURLHosts     []string
	sendersError      string
}

type MCP struct {
	Enabled     bool
	Addr        string
	ServerKey   string
	BrevoAPIKey string
}

func (d Database) DSN(timezone string) string {
	if d.URL != "" {
		return d.URL
	}
	var b strings.Builder
	for i, kv := range [][2]string{
		{"host", d.Host}, {"port", d.Port}, {"user", d.Username}, {"password", d.Password},
		{"dbname", d.Name}, {"sslmode", d.SSLMode}, {"TimeZone", timezone},
	} {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(kv[0] + "='" + dsnEscaper.Replace(kv[1]) + "'")
	}
	return b.String()
}

var dsnEscaper = strings.NewReplacer(`\`, `\\`, `'`, `\'`)

func (d Database) String() string {
	return fmt.Sprintf("Database{URL:%s Host:%q Port:%q Username:%q Password:%s Name:%q SSLMode:%q}",
		redact(d.URL), d.Host, d.Port, d.Username, redact(d.Password), d.Name, d.SSLMode)
}

func (c Config) String() string {
	return fmt.Sprintf("Config{App:%+v HTTP:%+v Database:%s Migrate:%+v API:%s RabbitMQ:%s Outbox:%+v Retention:%+v MCP:%s}",
		c.App, c.HTTP, c.Database, c.Migrate, redact(c.API.Key), redact(c.RabbitMQ.URL), c.Outbox, c.Retention, redact(c.MCP.ServerKey))
}

func (c Config) GoString() string   { return c.String() }
func (d Database) GoString() string { return d.String() }

func redact(value string) string {
	if strings.TrimSpace(value) == "" {
		return "unset"
	}
	return "set"
}
