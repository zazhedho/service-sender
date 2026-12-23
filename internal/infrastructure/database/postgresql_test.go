package database

import (
	"errors"
	"net"
	"syscall"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jackc/pgx/v5/pgconn"

	"service-sender/internal/config"
)

func TestOpenInvalidURLReturnsSafeError(t *testing.T) {
	_, _, err := Open(config.Database{URL: "postgres://%"}, "UTC")
	if err == nil || err.Error() != "connect to database: invalid configuration" {
		t.Fatalf("Open error = %v", err)
	}
}

func TestClassifyConnectionFailures(t *testing.T) {
	for _, test := range []struct {
		err  error
		want string
	}{
		{&pgconn.PgError{Code: "28P01"}, "authentication failed"},
		{&pgconn.PgError{Code: "3D000"}, "server rejected the connection parameters"},
		{syscall.ECONNREFUSED, "connection refused"},
		{&net.DNSError{IsTimeout: true}, "timed out"},
		{errors.New("other"), "unreachable"},
	} {
		if got := classify(test.err); got != test.want {
			t.Errorf("classify(%v) = %q, want %q", test.err, got, test.want)
		}
	}
}

func TestAttachClosesPoolWhenPingFails(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectPing().WillReturnError(&pgconn.PgError{Code: "28P01"})
	mock.ExpectClose()
	opened, pool, err := attach(db, config.Database{MaxOpenConns: 1})
	if err == nil || opened != nil || pool != nil {
		t.Fatalf("attach = %v, %v, %v", opened, pool, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
