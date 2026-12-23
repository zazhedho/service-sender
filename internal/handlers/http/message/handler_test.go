package message

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	domainmessage "service-sender/internal/domain/message"
	httpshared "service-sender/internal/handlers/http/shared"
)

type serviceStub struct {
	job    domainmessage.Job
	events []domainmessage.ProviderEvent
	err    error
	calls  int
}

func (s *serviceStub) Status(context.Context, string) (domainmessage.Job, []domainmessage.ProviderEvent, error) {
	s.calls++
	return s.job, s.events, s.err
}

func TestGetMessage200(t *testing.T) {
	providerID, lastError := "provider-1", "temporary failure"
	publishedAt, processingAt, sentAt := time.Now(), time.Now(), time.Now()
	service := &serviceStub{
		job: domainmessage.Job{
			ID: "job-1", Channel: domainmessage.ChannelEmail, Type: "info", Recipient: "person@example.com",
			Status: domainmessage.StatusSent, Attempts: 2, ProviderMessageID: &providerID, LastError: &lastError,
			RequestHash: []byte("secret hash"), IdempotencyKey: stringPointer("secret key"), CreatedAt: time.Now(),
			PublishedAt: &publishedAt, ProcessingAt: &processingAt, SentAt: &sentAt,
		},
		events: []domainmessage.ProviderEvent{{Event: "delivered"}},
	}
	recorder := performRequest(t, service, "secret")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var envelope struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"job_id", "channel", "type", "recipient", "status", "attempts", "provider_message_id", "last_error", "created_at", "published_at", "processing_at", "sent_at", "failed_at"} {
		if _, ok := envelope.Data[key]; !ok {
			t.Errorf("response is missing data.%s", key)
		}
	}
	if strings.Contains(recorder.Body.String(), "request_hash") || strings.Contains(recorder.Body.String(), "idempotency_key") {
		t.Fatalf("response contains private idempotency metadata: %s", recorder.Body.String())
	}
}

func TestGetMessage404(t *testing.T) {
	recorder := performRequest(t, &serviceStub{err: domainmessage.ErrNotFound}, "secret")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}

func TestGetMessage401WithoutKey(t *testing.T) {
	service := &serviceStub{}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/api/messages/:job_id", httpshared.RequireAPIKey(""), New(service).Get)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/messages/job-1", nil))
	if recorder.Code != http.StatusUnauthorized || service.calls != 0 {
		t.Fatalf("status/calls = %d/%d, want 401/0", recorder.Code, service.calls)
	}
}

func performRequest(t *testing.T, service *serviceStub, apiKey string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/api/messages/:job_id", httpshared.RequireAPIKey(apiKey), New(service).Get)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/messages/job-1", nil)
	request.Header.Set("X-API-Key", apiKey)
	router.ServeHTTP(recorder, request)
	return recorder
}

func stringPointer(value string) *string { return &value }
