package brevo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBrevoEventsRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/smtp/statistics/events" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("messageId") != "provider id/1" {
			t.Errorf("messageId = %q", r.URL.Query().Get("messageId"))
		}
		if r.Header.Get("api-key") != "fake-brevo-key" {
			t.Errorf("api-key = %q", r.Header.Get("api-key"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"events": []Event{{Email: "person@example.com", Event: "delivered"}}})
	}))
	defer server.Close()
	client := NewClient("fake-brevo-key")
	client.baseURL = server.URL + "/v3"
	events, err := client.GetEvents(context.Background(), "provider id/1")
	if err != nil || len(events) != 1 || events[0].Event != "delivered" {
		t.Fatalf("GetEvents = (%+v, %v)", events, err)
	}
}
