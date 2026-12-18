package email

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	domainemail "service-sender/internal/domain/email"
	domainmessage "service-sender/internal/domain/message"
	dtoemail "service-sender/internal/dto/email"
)

type serviceStub struct {
	request dtoemail.SendRequest
	jobs    []domainmessage.Job
	senders []domainemail.Sender
	err     error
	called  bool
}

func (s *serviceStub) Send(_ context.Context, req dtoemail.SendRequest) ([]domainmessage.Job, error) {
	s.called = true
	s.request = req
	return s.jobs, s.err
}

func (s *serviceStub) Senders() []domainemail.Sender { return s.senders }

func TestSendEmailToolReturnsJobs(t *testing.T) {
	service := &serviceStub{jobs: []domainmessage.Job{{ID: "job-1", Recipient: "person@example.com", Status: domainmessage.StatusQueued}}}
	session := connectTestClient(t, service)
	result, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name: "send_email",
		Arguments: map[string]any{
			"type": "info", "to": []any{"person@example.com"}, "subject": "Notice", "text_body": "Hello",
		},
	})
	if err != nil || result.IsError {
		t.Fatalf("CallTool = (%+v, %v)", result, err)
	}
	if !service.called || service.request.Type != "info" || service.request.To[0] != "person@example.com" {
		t.Fatalf("service request = %+v, called=%v", service.request, service.called)
	}
	var output struct {
		Jobs []struct {
			JobID     string `json:"job_id"`
			Recipient string `json:"recipient"`
			Status    string `json:"status"`
		} `json:"jobs"`
	}
	encoded, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &output); err != nil {
		t.Fatal(err)
	}
	if len(output.Jobs) != 1 || output.Jobs[0].JobID != "job-1" || output.Jobs[0].Recipient != "person@example.com" || output.Jobs[0].Status != "queued" {
		t.Fatalf("tool output = %+v", output)
	}
}

func TestSendEmailToolAttachmentLimits(t *testing.T) {
	valid := base64.StdEncoding.EncodeToString(make([]byte, 10<<20))
	attachments, err := decodeEmailAttachments([]SendEmailAttachmentInput{{Name: "file.bin", ContentBase64: valid}})
	if err != nil || len(attachments) != 1 || len(attachments[0].Content) != 10<<20 {
		t.Fatalf("decode max attachment = %d, %v", len(attachments), err)
	}
	tooLarge := base64.StdEncoding.EncodeToString(make([]byte, (10<<20)+1))
	if _, err := decodeEmailAttachments([]SendEmailAttachmentInput{{Name: "file.bin", ContentBase64: tooLarge}}); err == nil {
		t.Fatal("decode accepted attachment total above 10 MiB")
	}
	for _, input := range []SendEmailAttachmentInput{
		{Name: "../file.bin", ContentBase64: base64.StdEncoding.EncodeToString([]byte("x"))},
		{Name: "file.bin", ContentBase64: "%%%"},
	} {
		if _, err := decodeEmailAttachments([]SendEmailAttachmentInput{input}); err == nil {
			t.Errorf("decode accepted invalid attachment %+v", input)
		}
	}
}

func connectTestClient(t *testing.T, service *serviceStub) *mcpsdk.ClientSession {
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
	return clientSession
}
