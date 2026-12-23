package email

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	domainemail "service-sender/internal/domain/email"
	domainmessage "service-sender/internal/domain/message"
	dtoemail "service-sender/internal/dto/email"
)

type enqueuerStub struct {
	calls int
	items []domainmessage.NewMessage
	err   error
}

func (e *enqueuerStub) Enqueue(_ context.Context, items []domainmessage.NewMessage) ([]domainmessage.Job, error) {
	e.calls++
	e.items = items
	if e.err != nil {
		return nil, e.err
	}
	jobs := make([]domainmessage.Job, len(items))
	for i, item := range items {
		jobs[i] = item.Job
	}
	return jobs, nil
}

func TestSendOneJobPerRecipientDeduped(t *testing.T) {
	enq := &enqueuerStub{}
	svc := testService(enq)
	jobs, err := svc.Send(context.Background(), dtoemail.SendRequest{
		Type: "info", To: []string{"A@X.com", " a@x.com ", "b@x.com"}, TemplateKey: "info_default",
		TemplateData: map[string]any{"Title": "Notice", "Message": "Hello"},
	})
	if err != nil || len(jobs) != 2 || enq.calls != 1 || len(enq.items) != 2 {
		t.Fatalf("Send = (%+v, %v), enqueuer calls/items = %d/%d", jobs, err, enq.calls, len(enq.items))
	}
	if jobs[0].Recipient != "a@x.com" || jobs[1].Recipient != "b@x.com" {
		t.Fatalf("recipients = %q, %q", jobs[0].Recipient, jobs[1].Recipient)
	}
}

func TestSendTooManyRecipients(t *testing.T) {
	var to []string
	for i := 0; i < 51; i++ {
		to = append(to, fmt.Sprintf("person%d@example.com", i))
	}
	enq := &enqueuerStub{}
	_, err := testService(enq).Send(context.Background(), dtoemail.SendRequest{Type: "info", To: to, Subject: "Notice", TextBody: "Hello"})
	if !errors.Is(err, domainemail.ErrTooManyRecipients) || enq.calls != 0 {
		t.Fatalf("Send error/calls = %v/%d, want ErrTooManyRecipients/0", err, enq.calls)
	}
}

func TestSendAttachmentFanoutLimit(t *testing.T) {
	attachment := domainemail.Attachment{Name: "large.bin", Content: make([]byte, 1<<20)}
	tooMany := make([]string, 26)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("person%d@example.com", i)
	}
	enq := &enqueuerStub{}
	_, err := testService(enq).Send(context.Background(), dtoemail.SendRequest{Type: "info", To: tooMany, Subject: "Notice", TextBody: "Hello", Attachments: []domainemail.Attachment{attachment}})
	if !errors.Is(err, domainemail.ErrAttachmentsTooLarge) || enq.calls != 0 {
		t.Fatalf("26 MiB fanout error/calls = %v/%d", err, enq.calls)
	}
	jobs, err := testService(&enqueuerStub{}).Send(context.Background(), dtoemail.SendRequest{
		Type: "info", To: tooMany[:25], Subject: "Notice", TextBody: "Hello", Attachments: []domainemail.Attachment{attachment},
	})
	if err != nil || len(jobs) != 25 {
		t.Fatalf("25 MiB fanout = %d jobs, %v; want 25, nil", len(jobs), err)
	}
}

func TestSendUnknownSender(t *testing.T) {
	enq := &enqueuerStub{}
	_, err := testService(enq).Send(context.Background(), dtoemail.SendRequest{Type: "info", To: []string{"person@example.com"}, SenderID: "missing", Subject: "Notice", TextBody: "Hello"})
	if !errors.Is(err, domainemail.ErrUnknownSender) || enq.calls != 0 {
		t.Fatalf("Send error/calls = %v/%d, want unknown sender/0", err, enq.calls)
	}
}

func TestSendRejectsSubjectNewline(t *testing.T) {
	_, err := testService(&enqueuerStub{}).Send(context.Background(), dtoemail.SendRequest{
		Type: "info", To: []string{"person@example.com"}, Subject: "Notice\r\nInjected: value", TextBody: "Hello",
	})
	if !errors.Is(err, domainemail.ErrInvalidContent) {
		t.Fatalf("Send error = %v, want invalid content", err)
	}
}

func TestSendUsesDefaultSender(t *testing.T) {
	enq := &enqueuerStub{}
	jobs, err := testService(enq).Send(context.Background(), dtoemail.SendRequest{Type: "info", To: []string{"person@example.com"}, Subject: "Notice", TextBody: "Hello"})
	if err != nil || len(jobs) != 1 || jobs[0].SenderID != "main" {
		t.Fatalf("Send = (%+v, %v), want default sender main", jobs, err)
	}
}

func TestSendTextOnlyKeepsCallerContentWithoutHTMLTemplate(t *testing.T) {
	enq := &enqueuerStub{}
	_, err := testService(enq).Send(context.Background(), dtoemail.SendRequest{
		Type: "info", To: []string{"person@example.com"}, Subject: "Notice", TextBody: "Caller content",
	})
	if err != nil || len(enq.items) != 1 {
		t.Fatalf("Send = %v, items = %d", err, len(enq.items))
	}
	var payload domainemail.PayloadV1
	if err := json.Unmarshal(enq.items[0].Outbox.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.TextBody != "Caller content" || payload.HTMLBody != "" {
		t.Fatalf("payload body = text %q, html %q", payload.TextBody, payload.HTMLBody)
	}
}

func TestSendHTMLOnlyKeepsCallerContentWithoutTextTemplate(t *testing.T) {
	enq := &enqueuerStub{}
	_, err := testService(enq).Send(context.Background(), dtoemail.SendRequest{
		Type: "info", To: []string{"person@example.com"}, Subject: "Notice", HTMLBody: "<p>Caller content</p>",
	})
	if err != nil || len(enq.items) != 1 {
		t.Fatalf("Send = %v, items = %d", err, len(enq.items))
	}
	var payload domainemail.PayloadV1
	if err := json.Unmarshal(enq.items[0].Outbox.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.TextBody != "" || payload.HTMLBody != "<p>Caller content</p>" {
		t.Fatalf("payload body = text %q, html %q", payload.TextBody, payload.HTMLBody)
	}
}

func TestSendRejectsDedicatedTemplateKeys(t *testing.T) {
	for _, key := range []string{"otp", "password_reset", " otp "} {
		enq := &enqueuerStub{}
		_, err := testService(enq).Send(context.Background(), dtoemail.SendRequest{
			Type: "info", To: []string{"person@example.com"}, TemplateKey: key,
			TemplateData: map[string]any{"Code": "123456", "ResetURL": "https://evil.example/token", "ExpiresInMinutes": 5},
		})
		if err == nil || enq.calls != 0 {
			t.Errorf("Send template %q error/calls = %v/%d, want rejection before enqueue", key, err, enq.calls)
		}
	}
}

func TestAppNameRejectsNewline(t *testing.T) {
	_, err := testService(&enqueuerStub{}).SendOTP(context.Background(), dtoemail.OTPRequest{
		To: "person@example.com", Code: "482913", ExpiresInMinutes: 5, AppName: "Example\nInjected",
	})
	if !errors.Is(err, domainemail.ErrInvalidAppName) {
		t.Fatalf("SendOTP error = %v, want invalid app name", err)
	}
}

func TestOTPSubjectExcludesCode(t *testing.T) {
	enq := &enqueuerStub{}
	jobs, err := testService(enq).SendOTP(context.Background(), dtoemail.OTPRequest{To: "person@example.com", Code: "482913", ExpiresInMinutes: 5})
	if err != nil || len(jobs) != 1 {
		t.Fatalf("SendOTP = (%+v, %v)", jobs, err)
	}
	var payload domainemail.PayloadV1
	if err := json.Unmarshal(enq.items[0].Outbox.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(payload.Subject, "482913") || !strings.Contains(payload.TextBody, "482913") {
		t.Fatalf("OTP subject/body = %q/%q", payload.Subject, payload.TextBody)
	}
	subject, _, _, err := renderEmailContent("", "", "", "otp", map[string]any{
		"Subject": "482913", "AppName": "injected", "Code": "482913", "ExpiresInMinutes": 5,
	}, "Example")
	if err != nil || strings.Contains(subject, "482913") || strings.Contains(subject, "injected") {
		t.Fatalf("protected OTP render subject = %q, %v", subject, err)
	}
}

func TestOTPSubjectDoesNotUseRequestAppName(t *testing.T) {
	enq := &enqueuerStub{}
	_, err := testService(enq).SendOTP(context.Background(), dtoemail.OTPRequest{
		To: "person@example.com", Code: "482913", ExpiresInMinutes: 5, AppName: "482913",
	})
	if err != nil {
		t.Fatal(err)
	}
	var payload domainemail.PayloadV1
	if err := json.Unmarshal(enq.items[0].Outbox.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(payload.Subject, "482913") {
		t.Fatalf("OTP code leaked into subject %q", payload.Subject)
	}
}

func TestPasswordResetSubjectDoesNotUseRequestAppName(t *testing.T) {
	resetURL := "https://reset.example.com/token"
	enq := &enqueuerStub{}
	_, err := testService(enq).SendPasswordReset(context.Background(), dtoemail.PasswordResetRequest{
		To: "person@example.com", ResetURL: resetURL, ExpiresInMinutes: 15, AppName: resetURL,
	})
	if err != nil {
		t.Fatal(err)
	}
	var payload domainemail.PayloadV1
	if err := json.Unmarshal(enq.items[0].Outbox.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(payload.Subject, resetURL) {
		t.Fatalf("reset URL leaked into subject %q", payload.Subject)
	}
}

type resetURLCase struct {
	name    string
	url     string
	allow   bool
	hosts   []string
	wantErr bool
}

func TestResetURLRules(t *testing.T) {
	cases := []resetURLCase{
		{name: "http requires opt in", url: "http://reset.example.com/token", hosts: []string{"reset.example.com"}, wantErr: true},
		{name: "http allowed", url: "http://reset.example.com/token", allow: true, hosts: []string{"reset.example.com"}},
		{name: "javascript rejected", url: "javascript:alert(1)", allow: true, wantErr: true},
		{name: "host allowlist", url: "https://evil.example.com/token", hosts: []string{"reset.example.com"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { assertResetURLRule(t, tc) })
	}
}

func assertResetURLRule(t *testing.T, tc resetURLCase) {
	t.Helper()
	enq := &enqueuerStub{}
	svc := testServiceWithOptions(enq, Options{AllowHTTPResetURL: tc.allow, ResetURLHosts: tc.hosts})
	jobs, err := svc.SendPasswordReset(context.Background(), dtoemail.PasswordResetRequest{
		To: "person@example.com", ResetURL: tc.url, ExpiresInMinutes: 15,
	})
	if tc.wantErr {
		if !errors.Is(err, domainemail.ErrInvalidResetURL) || enq.calls != 0 {
			t.Fatalf("SendPasswordReset error/calls = %v/%d", err, enq.calls)
		}
		return
	}
	if err != nil || len(jobs) != 1 {
		t.Fatalf("SendPasswordReset = (%+v, %v)", jobs, err)
	}
	var payload domainemail.PayloadV1
	if err := json.Unmarshal(enq.items[0].Outbox.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(payload.Subject, tc.url) {
		t.Fatalf("reset URL leaked into subject %q", payload.Subject)
	}
}

func TestPayloadV1JSONShape(t *testing.T) {
	encoded, err := json.Marshal(domainemail.PayloadV1{})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	want := []string{"schema_version", "job_id", "channel", "type", "from", "to", "reply_to", "subject", "text_body", "html_body", "attachments", "app_name", "created_at"}
	if len(got) != len(want) {
		t.Fatalf("JSON keys = %v, want %v", got, want)
	}
	for _, key := range want {
		if _, ok := got[key]; !ok {
			t.Errorf("JSON is missing %q", key)
		}
	}
	var from map[string]json.RawMessage
	if err := json.Unmarshal(got["from"], &from); err != nil {
		t.Fatal(err)
	}
	if len(from) != 2 || from["email"] == nil || from["name"] == nil {
		t.Fatalf("from JSON = %v, want email and name", from)
	}
}

func TestRequestHashKeyedAndStable(t *testing.T) {
	key := []byte(strings.Repeat("secret", 8))
	payload := domainemail.PayloadV1{SchemaVersion: 1, Channel: "email", Type: "otp", To: "person@example.com", Subject: "Verify", TextBody: "Code 482913", AppName: "Example"}
	attachments := []domainemail.Attachment{{Name: "a.bin", Content: []byte("content")}}
	one := requestHash(key, payload, attachments)
	changedIdentity := payload
	changedIdentity.JobID, changedIdentity.CreatedAt = "different", time.Now()
	if got := requestHash(key, changedIdentity, attachments); !equalBytes(got, one) {
		t.Fatal("job ID and created_at changed the request hash")
	}
	if equalBytes(requestHash([]byte(strings.Repeat("other", 8)), payload, attachments), one) {
		t.Fatal("different HMAC key produced the same hash")
	}
	changedCode := payload
	changedCode.TextBody = "Code 000000"
	if equalBytes(requestHash(key, changedCode, attachments), one) {
		t.Fatal("different code produced the same hash")
	}
	if len(one) != sha256.Size {
		t.Fatalf("hash length = %d, want %d", len(one), sha256.Size)
	}
}

func TestJobNeverHoldsBodyOrCode(t *testing.T) {
	secretBody, code := "private body", "482913"
	for _, send := range []func() (domainmessage.Job, error){
		func() (domainmessage.Job, error) {
			jobs, err := testService(&enqueuerStub{}).SendOTP(context.Background(), dtoemail.OTPRequest{To: "person@example.com", Code: code, ExpiresInMinutes: 5})
			if err != nil || len(jobs) != 1 {
				return domainmessage.Job{}, fmt.Errorf("SendOTP = (%+v, %w)", jobs, err)
			}
			return jobs[0], nil
		},
		func() (domainmessage.Job, error) {
			jobs, err := testService(&enqueuerStub{}).Send(context.Background(), dtoemail.SendRequest{
				Type: "info", To: []string{"person@example.com"}, Subject: "Notice", TextBody: secretBody,
			})
			if err != nil || len(jobs) != 1 {
				return domainmessage.Job{}, fmt.Errorf("Send = (%+v, %w)", jobs, err)
			}
			return jobs[0], nil
		},
	} {
		job, err := send()
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(job)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), code) || strings.Contains(string(encoded), secretBody) {
			t.Fatalf("job contains sensitive body data: %s", encoded)
		}
	}
}

func TestSendPassesOneBatchToEnqueuer(t *testing.T) {
	enq := &enqueuerStub{}
	jobs, err := testService(enq).Send(context.Background(), dtoemail.SendRequest{Type: "info", To: []string{"a@example.com", "b@example.com"}, Subject: "Notice", TextBody: "Hello"})
	if err != nil || len(jobs) != 2 || enq.calls != 1 || len(enq.items) != 2 {
		t.Fatalf("Send = (%+v, %v), calls/items = %d/%d", jobs, err, enq.calls, len(enq.items))
	}
	for i, item := range enq.items {
		if item.Job.Channel != domainmessage.ChannelEmail || item.Job.Status != domainmessage.StatusQueued || item.Outbox.RoutingKey != "message.email.v1" {
			t.Errorf("item %d = %+v", i, item)
		}
	}
}

func testService(enq *enqueuerStub) *Service { return testServiceWithOptions(enq, Options{}) }

func testServiceWithOptions(enq *enqueuerStub, override Options) *Service {
	ids := 0
	options := Options{
		Senders:         []domainemail.Sender{{ID: "main", Email: "no-reply@example.com", Name: "Example"}},
		DefaultSenderID: "main", AppName: "Example", HashKey: []byte(strings.Repeat("h", 32)),
		NewID: func() string { ids++; return fmt.Sprintf("0193f6c2-0000-7000-8000-%012d", ids) },
		Now:   func() time.Time { return time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC) },
	}
	if override.AllowHTTPResetURL {
		options.AllowHTTPResetURL = true
	}
	if override.ResetURLHosts != nil {
		options.ResetURLHosts = override.ResetURLHosts
	}
	return NewService(enq, options)
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
