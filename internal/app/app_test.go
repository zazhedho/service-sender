package app

import (
	"context"
	"database/sql"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"service-sender/internal/config"
)

type countingListener struct {
	net.Listener
	accepts atomic.Int32
}

func (l *countingListener) Accept() (net.Conn, error) {
	l.accepts.Add(1)
	return l.Listener.Accept()
}

func TestRunMigrateOnlyDoesNotListen(t *testing.T) {
	cfg := appTestConfig()
	cfg.Migrate = config.Migrate{Run: true, Only: true}
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener := &countingListener{Listener: inner}
	t.Cleanup(func() { _ = listener.Close() })

	var migrations atomic.Int32
	routesBuilt := false
	err = execute(context.Background(), cfg, deps{
		openDB:   func(config.Database, string) (*gorm.DB, *sql.DB, error) { return nil, nil, nil },
		listener: listener,
		migrate: func(context.Context) error {
			migrations.Add(1)
			return nil
		},
		routes: func(*gin.Engine) { routesBuilt = true },
	})
	if err != nil {
		t.Fatalf("execute = %v", err)
	}
	if migrations.Load() != 1 || listener.accepts.Load() != 0 || routesBuilt {
		t.Fatalf("migrations=%d accepts=%d routes=%v", migrations.Load(), listener.accepts.Load(), routesBuilt)
	}
}

func TestMCPBindErrorFailsStartup(t *testing.T) {
	cfg := appTestConfig()
	cfg.MCP = config.MCP{Enabled: true, Addr: "bad address", ServerKey: "fake-key"}
	_, err := newApp(context.Background(), cfg, deps{
		openDB: func(config.Database, string) (*gorm.DB, *sql.DB, error) { return nil, nil, nil },
	})
	if err == nil || !strings.Contains(err.Error(), "MCP") {
		t.Fatalf("newApp = %v, want MCP bind error", err)
	}
}

func TestMCPDisabledLeavesDepsNil(t *testing.T) {
	cfg := appTestConfig()
	a, err := newApp(context.Background(), cfg, deps{
		openDB: func(config.Database, string) (*gorm.DB, *sql.DB, error) { return nil, nil, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	if a.ModuleDeps().MCP != nil {
		t.Fatal("MCP dependency is non-nil while MCP is disabled")
	}
}

func appTestConfig() config.Config {
	return config.Config{
		App:      config.App{Name: "sender-test", Env: "test", Port: "0", Timezone: "UTC"},
		Database: config.Database{URL: "postgres://localhost/test?sslmode=disable"},
		HTTP: config.HTTP{
			ReadHeaderTimeout: time.Second, ReadTimeout: time.Second,
			WriteTimeout: time.Second, IdleTimeout: time.Second, ShutdownTimeout: time.Second,
		},
		Migrate:   config.Migrate{Path: "file://migrations"},
		API:       config.API{Key: strings.Repeat("k", 32)},
		RabbitMQ:  config.RabbitMQ{URL: "amqp://test:test@localhost:5672/"},
		Outbox:    config.Outbox{BatchSize: 100, PollInterval: time.Second},
		Retention: config.Retention{Days: 90},
		MCP:       config.MCP{Addr: "127.0.0.1:8081"},
	}
}
