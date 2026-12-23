package router

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"service-sender/internal/router/module"
	"service-sender/internal/testutil/routertest"
)

func TestNewRejectsIncompleteDeps(t *testing.T) {
	if _, err := New(module.Deps{}); err == nil {
		t.Fatal("New accepted incomplete dependencies")
	}
}

func TestReadyzReturns503WhenDrainingOrDatabasePingFails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	deps, mock := routertest.NewDepsWithMock(t, nil)
	mock.ExpectPing().WillReturnError(errors.New("database unavailable"))
	engine, err := New(deps)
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

	draining := routertest.NewDeps(t, nil)
	draining.Lifecycle.Drain()
	engine, err = New(draining)
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	engine.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("draining readyz status = %d, want 503", response.Code)
	}
}
