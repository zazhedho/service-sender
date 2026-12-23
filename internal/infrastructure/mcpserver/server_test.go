package mcpserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"service-sender/internal/config"
)

func TestHandlerRequiresOneValidBearerToken(t *testing.T) {
	_, handler := New(config.MCP{ServerKey: "fake-server-key"})
	for _, test := range []struct {
		name   string
		header []string
		want   int
	}{
		{name: "missing", want: http.StatusUnauthorized},
		{name: "wrong scheme", header: []string{"Basic fake-server-key"}, want: http.StatusUnauthorized},
		{name: "wrong key", header: []string{"Bearer wrong-key"}, want: http.StatusUnauthorized},
		{name: "duplicate", header: []string{"Bearer fake-server-key", "Bearer fake-server-key"}, want: http.StatusUnauthorized},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"initialize","id":1}`))
			request.Header.Set("Content-Type", "application/json")
			for _, value := range test.header {
				request.Header.Add("Authorization", value)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.want {
				t.Fatalf("status = %d, want %d", response.Code, test.want)
			}
		})
	}

	request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"initialize","id":1}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer fake-server-key")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code == http.StatusUnauthorized {
		t.Fatal("correct bearer key was rejected before reaching the MCP transport")
	}
}
