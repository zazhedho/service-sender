package message

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	domainmessage "service-sender/internal/domain/message"
)

type serviceStub struct {
	job    domainmessage.Job
	events []domainmessage.ProviderEvent
	err    error
}

func (s *serviceStub) Status(context.Context, string) (domainmessage.Job, []domainmessage.ProviderEvent, error) {
	return s.job, s.events, s.err
}

func TestGetMessageStatusWithoutProviderIDSkipsEvents(t *testing.T) {
	service := &serviceStub{job: domainmessage.Job{ID: "job-1", Channel: domainmessage.ChannelEmail, Status: domainmessage.StatusQueued}}
	result := callTool(t, service, map[string]any{"job_id": "job-1"})
	var output map[string]json.RawMessage
	decodeOutput(t, result.StructuredContent, &output)
	var events []domainmessage.ProviderEvent
	decodeOutput(t, output["events"], &events)
	if len(events) != 0 {
		t.Fatalf("events = %+v, want none", events)
	}
}

func TestGetMessageStatusIncludesEvents(t *testing.T) {
	providerID := "provider-1"
	service := &serviceStub{
		job:    domainmessage.Job{ID: "job-1", Channel: domainmessage.ChannelEmail, Status: domainmessage.StatusSent, ProviderMessageID: &providerID},
		events: []domainmessage.ProviderEvent{{Email: "person@example.com", Event: "delivered", Date: "2026-12-18T10:00:00Z"}},
	}
	result := callTool(t, service, map[string]any{"job_id": "job-1"})
	var output struct {
		JobID  string                        `json:"job_id"`
		Events []domainmessage.ProviderEvent `json:"events"`
	}
	decodeOutput(t, result.StructuredContent, &output)
	if output.JobID != "job-1" || len(output.Events) != 1 || output.Events[0].Event != "delivered" {
		t.Fatalf("output = %+v", output)
	}
}

func TestGetMessageStatusNotFound(t *testing.T) {
	result := callTool(t, &serviceStub{err: domainmessage.ErrNotFound}, map[string]any{"job_id": "missing"})
	if !result.IsError {
		t.Fatalf("result = %+v, want tool error", result)
	}
}

func TestStatusOutputOmitsPrivateFields(t *testing.T) {
	providerID := "provider-1"
	service := &serviceStub{job: domainmessage.Job{
		ID: "job-1", Channel: domainmessage.ChannelEmail, Type: "info", Recipient: "person@example.com",
		Status: domainmessage.StatusSent, ProviderMessageID: &providerID, RequestHash: []byte("secret"),
		IdempotencyKey: stringPointer("secret-key"), CreatedAt: time.Now(),
	}}
	result := callTool(t, service, map[string]any{"job_id": "job-1"})
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if json.Valid(encoded) && (contains(encoded, "request_hash") || contains(encoded, "idempotency_key")) {
		t.Fatalf("tool output includes private fields: %s", encoded)
	}
}

func callTool(t *testing.T, service *serviceStub, args map[string]any) *mcpsdk.CallToolResult {
	t.Helper()
	server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "test", Version: "1"}, nil)
	Register(server, service)
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "test-client", Version: "1"}, nil)
	serverTransport, clientTransport := mcpsdk.NewInMemoryTransports()
	serverSession, err := server.Connect(context.Background(), serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	clientSession, err := client.Connect(context.Background(), clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })
	result, err := clientSession.CallTool(context.Background(), &mcpsdk.CallToolParams{Name: "get_message_status", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func decodeOutput(t *testing.T, value any, output any) {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, output); err != nil {
		t.Fatal(err)
	}
}

func contains(value []byte, part string) bool {
	return bytes.Contains(value, []byte(part))
}

func stringPointer(value string) *string { return &value }
