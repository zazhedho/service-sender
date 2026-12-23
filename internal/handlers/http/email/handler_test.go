package email

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	domainemail "service-sender/internal/domain/email"
	domainmessage "service-sender/internal/domain/message"
	dtoemail "service-sender/internal/dto/email"
	httpshared "service-sender/internal/handlers/http/shared"
)

type serviceStub struct {
	sendRequest  dtoemail.SendRequest
	otpRequest   dtoemail.OTPRequest
	resetRequest dtoemail.PasswordResetRequest
	jobs         []domainmessage.Job
	err          error
	calls        int
}

func (s *serviceStub) Send(_ context.Context, req dtoemail.SendRequest) ([]domainmessage.Job, error) {
	s.calls++
	s.sendRequest = req
	return s.jobs, s.err
}

func (s *serviceStub) SendOTP(_ context.Context, req dtoemail.OTPRequest) ([]domainmessage.Job, error) {
	s.calls++
	s.otpRequest = req
	return s.jobs, s.err
}

func (s *serviceStub) SendPasswordReset(_ context.Context, req dtoemail.PasswordResetRequest) ([]domainmessage.Job, error) {
	s.calls++
	s.resetRequest = req
	return s.jobs, s.err
}

func TestSend202(t *testing.T) {
	service := &serviceStub{jobs: testJobs()}
	response := perform(t, service, http.MethodPost, "/api/email/send", `{"type":"info","to":["person@example.com"],"subject":"Notice","text_body":"Hello"}`, "secret")
	if response.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var envelope struct {
		Data struct {
			Jobs []map[string]json.RawMessage `json:"jobs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.Data.Jobs) != 1 {
		t.Fatalf("jobs = %v, want one job", envelope.Data.Jobs)
	}
	for _, key := range []string{"job_id", "recipient", "status"} {
		if _, ok := envelope.Data.Jobs[0][key]; !ok {
			t.Errorf("job response is missing %q", key)
		}
	}
	if len(envelope.Data.Jobs[0]) != 3 {
		t.Fatalf("job response has unexpected fields: %v", envelope.Data.Jobs[0])
	}
}

func TestSend401(t *testing.T) {
	service := &serviceStub{jobs: testJobs()}
	response := perform(t, service, http.MethodPost, "/api/email/send", `{"type":"info","to":["person@example.com"]}`, "")
	if response.Code != http.StatusUnauthorized || service.calls != 0 {
		t.Fatalf("status/calls = %d/%d, want 401/0", response.Code, service.calls)
	}
}

func TestSend409(t *testing.T) {
	service := &serviceStub{err: domainmessage.ErrIdempotencyConflict}
	response := perform(t, service, http.MethodPost, "/api/email/send", `{"type":"info","to":["person@example.com"],"subject":"Notice","text_body":"Hello"}`, "secret")
	if response.Code != http.StatusConflict {
		t.Fatalf("status = %d, body = %s, want 409", response.Code, response.Body.String())
	}
}

func TestSend400Validation(t *testing.T) {
	tooLongSubject := fmt.Sprintf(`{"type":"info","to":["person@example.com"],"subject":%q,"text_body":"Hello"}`, strings.Repeat("s", 201))
	for _, body := range []string{
		tooLongSubject,
		`{"type":"info","to":["invalid"],"subject":"Notice","text_body":"Hello"}`,
		`{"type":"unknown","to":["person@example.com"],"subject":"Notice","text_body":"Hello"}`,
	} {
		service := &serviceStub{jobs: testJobs()}
		response := perform(t, service, http.MethodPost, "/api/email/send", body, "secret")
		if response.Code != http.StatusBadRequest || service.calls != 0 {
			t.Errorf("body %s: status/calls = %d/%d, want 400/0", body, response.Code, service.calls)
		}
	}
}

func TestIDGenerationFailureIsServerError(t *testing.T) {
	status, _ := emailErrorResponse(domainemail.ErrIDGeneration)
	if status != http.StatusInternalServerError {
		t.Fatalf("emailErrorResponse(ErrIDGeneration) status = %d, want 500", status)
	}
}

func TestOTP202(t *testing.T) {
	service := &serviceStub{jobs: testJobs()}
	response := perform(t, service, http.MethodPost, "/api/email/otp", `{"to":"person@example.com","code":"482913","expires_in_minutes":5}`, "secret")
	if response.Code != http.StatusAccepted || service.otpRequest.Code != "482913" {
		t.Fatalf("status/request = %d/%+v, want 202 and OTP request", response.Code, service.otpRequest)
	}
}

func TestPasswordReset400BadURL(t *testing.T) {
	service := &serviceStub{err: domainemail.ErrInvalidResetURL}
	response := perform(t, service, http.MethodPost, "/api/email/password-reset", `{"to":"person@example.com","reset_url":"javascript:alert(1)","expires_in_minutes":15}`, "secret")
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s, want 400", response.Code, response.Body.String())
	}
}

func TestXAppNameHeaderIgnored(t *testing.T) {
	service := &serviceStub{jobs: testJobs()}
	response := performWithHeaders(t, service, http.MethodPost, "/api/email/otp", `{"to":"person@example.com","code":"482913","expires_in_minutes":5}`, "secret", map[string]string{"X-App-Name": "Evil"})
	if response.Code != http.StatusAccepted || service.otpRequest.AppName != "" {
		t.Fatalf("status/app_name = %d/%q, want 202/empty", response.Code, service.otpRequest.AppName)
	}
}

func testJobs() []domainmessage.Job {
	return []domainmessage.Job{{ID: "job-1", Recipient: "person@example.com", Status: domainmessage.StatusQueued}}
}

func perform(t *testing.T, service *serviceStub, method, path, body, apiKey string) *httptest.ResponseRecorder {
	return performWithHeaders(t, service, method, path, body, apiKey, nil)
}

func performWithHeaders(t *testing.T, service *serviceStub, method, path, body, apiKey string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/api/email/send", httpshared.RequireAPIKey(apiKey), New(service).Send)
	router.POST("/api/email/otp", httpshared.RequireAPIKey(apiKey), New(service).SendOTP)
	router.POST("/api/email/password-reset", httpshared.RequireAPIKey(apiKey), New(service).SendPasswordReset)
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-API-Key", apiKey)
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}
