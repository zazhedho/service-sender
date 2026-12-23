package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source"
	_ "github.com/golang-migrate/migrate/v4/source/file" // Register the file migration source driver.
	"github.com/zazhedho/logus"
)

func (a *App) Migrate(ctx context.Context) error {
	if a.migrate != nil {
		return a.migrate(ctx)
	}
	if err := migrateProject(ctx, a.sqlDB, a.cfg.Migrate.Path); err != nil {
		return fmt.Errorf("project migrations: %w", err)
	}
	logus.Log(logus.LevelInfo, "Migration Success")
	return nil
}

func migrateProject(ctx context.Context, db *sql.DB, sourceURL string) error {
	src, err := source.Open(sourceURL)
	if err != nil {
		return fmt.Errorf("open source: %w", err)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = src.Close()
		return fmt.Errorf("acquire connection: %w", err)
	}
	defer func() { _ = conn.Close() }()
	driver, err := postgres.WithConnection(ctx, conn, &postgres.Config{})
	if err != nil {
		_ = src.Close()
		return fmt.Errorf("open driver: %w", err)
	}
	m, err := migrate.NewWithInstance("file", src, "postgres", driver)
	if err != nil {
		_ = src.Close()
		_ = driver.Close()
		return fmt.Errorf("create migrator: %w", err)
	}
	defer func() { _, _ = m.Close() }()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("apply: %w", err)
	}
	return nil
}
