package pgtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres" // Register the PostgreSQL migration driver.
	_ "github.com/golang-migrate/migrate/v4/source/file"       // Register the file migration source driver.
	_ "github.com/jackc/pgx/v5/stdlib"                         // Register the pgx database/sql driver.
	"gorm.io/gorm"

	"service-sender/internal/config"
	"service-sender/internal/infrastructure/database"
)

func Open(t *testing.T) *gorm.DB {
	t.Helper()
	raw := os.Getenv("SERVICE_SENDER_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("SERVICE_SENDER_TEST_DATABASE_URL is not set")
	}
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatal(err)
	}
	schema := "sender_" + hex.EncodeToString(suffix)
	admin, err := sql.Open("pgx", raw)
	if err != nil {
		t.Fatal("open test database")
	}
	t.Cleanup(func() { _ = admin.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := admin.Conn(ctx)
	if err != nil {
		t.Fatal("connect to test database")
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := conn.ExecContext(ctx, "CREATE SCHEMA \""+schema+"\""); err != nil {
		t.Fatal("create test schema")
	}
	t.Cleanup(func() {
		_, _ = conn.ExecContext(context.Background(), "DROP SCHEMA \""+schema+"\" CASCADE")
	})
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal("test database URL is invalid")
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	db, sqlDB, err := database.Open(config.Database{
		URL: u.String(), MaxOpenConns: 4, MaxIdleConns: 2,
		ConnMaxLifetime: time.Hour, ConnMaxIdleTime: time.Minute,
	}, "UTC")
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	source := "file://" + migrationsDir(t)
	instance, err := migrate.New(source, u.String())
	if err != nil {
		t.Fatal("create test migrator")
	}
	t.Cleanup(func() { _, _ = instance.Close() })
	if err := instance.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("apply project migrations: %v", err)
	}
	return db
}

func migrationsDir(t *testing.T) string {
	t.Helper()
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate test helper")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(here), "..", "..", "..", "migrations"))
}

func MigrationFiles(t *testing.T, suffix string) []string {
	t.Helper()
	dir := migrationsDir(t)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), suffix) {
			files = append(files, filepath.Join(dir, entry.Name()))
		}
	}
	sort.Strings(files)
	return files
}
