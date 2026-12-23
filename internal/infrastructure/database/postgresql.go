package database

import (
	"database/sql"
	"errors"
	"net"
	"net/url"
	"strings"
	"syscall"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/zazhedho/logus"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"service-sender/internal/config"
)

func Open(cfg config.Database, timezone string) (*gorm.DB, *sql.DB, error) {
	connCfg, err := pgx.ParseConfig(cfg.DSN(timezone))
	if err != nil {
		return nil, nil, failed("connect to database: " + classify(err))
	}
	connCfg.RuntimeParams = sessionParams(connCfg.RuntimeParams, timezone, cfg.URL != "" && urlNamesTimeZone(cfg.URL))
	return attach(stdlib.OpenDB(*connCfg), cfg)
}

func attach(sqlDB *sql.DB, cfg config.Database) (*gorm.DB, *sql.DB, error) {
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		TranslateError: true,
		Logger:         gormlogger.Discard,
	})
	if err != nil {
		_ = sqlDB.Close()
		return nil, nil, failed("connect to database: " + classify(err))
	}
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)
	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	return db, sqlDB, nil
}

func sessionParams(params map[string]string, timezone string, zoneInURL bool) map[string]string {
	out := make(map[string]string, len(params)+1)
	for key, value := range params {
		if strings.EqualFold(key, "timezone") {
			if zoneInURL {
				out[key] = value
			}
			continue
		}
		out[key] = value
	}
	for key := range out {
		if strings.EqualFold(key, "timezone") {
			return out
		}
	}
	out["TimeZone"] = timezone
	return out
}

func urlNamesTimeZone(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	for key := range u.Query() {
		if strings.EqualFold(key, "timezone") {
			return true
		}
	}
	return false
}

func failed(message string) error {
	logus.Log(logus.LevelError, message)
	return errors.New(message)
}

func classify(err error) string {
	var parseErr *pgconn.ParseConfigError
	var pgErr *pgconn.PgError
	var netErr net.Error
	switch {
	case errors.As(err, &parseErr):
		return "invalid configuration"
	case errors.As(err, &pgErr) && (pgErr.Code == "28P01" || pgErr.Code == "28000"):
		return "authentication failed"
	case errors.As(err, &pgErr):
		return "server rejected the connection parameters"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timed out"
	default:
		return "unreachable"
	}
}
