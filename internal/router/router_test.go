package router

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"service-sender/internal/config"
	"service-sender/internal/router/module"
)

func TestNewRejectsIncompleteDeps(t *testing.T) {
	if _, err := New(module.Deps{}); err == nil {
		t.Fatal("New accepted incomplete dependencies")
	}
}

func TestReadyzReturns503WhenDrainingOrDatabasePingFails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mock.ExpectPing().WillReturnError(errors.New("database unavailable"))
	engine, err := New(module.Deps{
		Config:    config.Config{},
		DB:        &gorm.DB{},
		SQLDB:     db,
		Lifecycle: &module.Lifecycle{},
	})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz status = %d, want 503", response.Code)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	draining := &module.Lifecycle{}
	draining.Drain()
	db2, mock2, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db2.Close() })
	engine, err = New(module.Deps{DB: &gorm.DB{}, SQLDB: db2, Lifecycle: draining})
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	engine.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("draining readyz status = %d, want 503", response.Code)
	}
	if err := mock2.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
