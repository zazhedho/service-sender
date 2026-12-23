package routertest

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"service-sender/internal/config"
	"service-sender/internal/router/module"
)

func newDryRunDB(t *testing.T) (*gorm.DB, *sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{
		DryRun:                 true,
		DisableAutomaticPing:   true,
		SkipDefaultTransaction: true,
	})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	return db, sqlDB, mock
}

func NewDepsWithMock(t *testing.T, mutate func(*config.Config)) (module.Deps, sqlmock.Sqlmock) {
	t.Helper()
	db, sqlDB, mock := newDryRunDB(t)
	lifecycle := &module.Lifecycle{}
	t.Cleanup(func() {
		lifecycle.Drain()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := lifecycle.Close(ctx); err != nil {
			t.Errorf("close test lifecycle: %v", err)
		}
	})
	cfg := config.Config{
		App: config.App{Name: "sender-test", Env: "test", Port: "8080", Timezone: "UTC"},
		HTTP: config.HTTP{
			ReadHeaderTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second,
			IdleTimeout: time.Second, ShutdownTimeout: time.Second, MaxBodyBytes: 10 << 20,
		},
		Database:  config.Database{URL: "postgres://localhost/fake?sslmode=disable", MaxOpenConns: 1, MaxIdleConns: 1, ConnMaxLifetime: time.Hour, ConnMaxIdleTime: time.Minute},
		Migrate:   config.Migrate{Path: "file://migrations"},
		API:       config.API{Key: "fake-api-key-fake-api-key-fake-key"},
		RabbitMQ:  config.RabbitMQ{URL: "amqp://localhost:5672/"},
		Outbox:    config.Outbox{BatchSize: 100, PollInterval: time.Second},
		Retention: config.Retention{Days: 90},
		MCP:       config.MCP{Addr: "127.0.0.1:8081"},
	}
	if mutate != nil {
		mutate(&cfg)
	}
	return module.Deps{Config: cfg, DB: db, SQLDB: sqlDB, Lifecycle: lifecycle}, mock
}

func NewDeps(t *testing.T, mutate func(*config.Config)) module.Deps {
	t.Helper()
	d, _ := NewDepsWithMock(t, mutate)
	return d
}

func NewExecDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{
		DisableAutomaticPing:   true,
		SkipDefaultTransaction: true,
	})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	return db, mock
}

func RouteSet(engine *gin.Engine) map[string]bool {
	set := map[string]bool{}
	for _, route := range engine.Routes() {
		set[route.Method+" "+route.Path] = true
	}
	return set
}

func SortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func Mount(t *testing.T, register func(gin.IRouter, module.Deps) error, d module.Deps) *gin.Engine {
	t.Helper()
	engine := gin.New()
	if err := register(engine.Group("/api"), d); err != nil {
		t.Fatalf("register: %v", err)
	}
	return engine
}

func Serve(handler http.Handler, method, path string) int {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequestWithContext(context.Background(), method, path, nil))
	return recorder.Code
}
