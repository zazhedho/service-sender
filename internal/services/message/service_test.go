package message

import (
	"context"
	"errors"
	"testing"
	"time"

	domainmessage "service-sender/internal/domain/message"
)

type repositoryStub struct {
	job             domainmessage.Job
	findErr         error
	entries         []domainmessage.OutboxEntry
	results         []domainmessage.OutboxResult
	processErr      error
	processOverride func(context.Context, int, time.Time, func(context.Context, []domainmessage.OutboxEntry) []domainmessage.OutboxResult) (int, error)
	deleteBefore    time.Time
	deleteLimit     int
	deleteCount     int64
	enqueueInput    []domainmessage.NewMessage
	enqueueResult   []domainmessage.Job
	enqueueErr      error
}

func (r *repositoryStub) Find(context.Context, string) (domainmessage.Job, error) {
	return r.job, r.findErr
}

func (r *repositoryStub) ProcessOutbox(ctx context.Context, limit int, now time.Time, fn func(context.Context, []domainmessage.OutboxEntry) []domainmessage.OutboxResult) (int, error) {
	if r.processOverride != nil {
		return r.processOverride(ctx, limit, now, fn)
	}
	r.results = fn(ctx, r.entries)
	return len(r.entries), r.processErr
}

func (r *repositoryStub) DeleteFinishedBefore(_ context.Context, before time.Time, limit int) (int64, error) {
	r.deleteBefore, r.deleteLimit = before, limit
	return r.deleteCount, nil
}

func (r *repositoryStub) Enqueue(_ context.Context, items []domainmessage.NewMessage) ([]domainmessage.Job, error) {
	r.enqueueInput = items
	return r.enqueueResult, r.enqueueErr
}

type publisherStub struct {
	calls []publishCall
	err   error
}

type publishCall struct {
	routingKey string
	messageID  string
	body       []byte
}

func (p *publisherStub) Publish(_ context.Context, routingKey, messageID string, body []byte) error {
	p.calls = append(p.calls, publishCall{routingKey: routingKey, messageID: messageID, body: body})
	return p.err
}

type eventSourceStub struct {
	events []domainmessage.ProviderEvent
	err    error
	calls  int
	id     string
}

func (s *eventSourceStub) Events(_ context.Context, id string) ([]domainmessage.ProviderEvent, error) {
	s.calls++
	s.id = id
	return s.events, s.err
}

func TestStatusSkipsEventsWithoutProviderID(t *testing.T) {
	source := &eventSourceStub{events: []domainmessage.ProviderEvent{{Event: "delivered"}}}
	svc := NewService(&repositoryStub{job: domainmessage.Job{ID: "job-1", Channel: domainmessage.ChannelEmail}}, nil, Options{
		EventSources: map[domainmessage.Channel]EventSource{domainmessage.ChannelEmail: source},
	})
	job, events, err := svc.Status(context.Background(), "job-1")
	if err != nil || job.ID != "job-1" || len(events) != 0 || source.calls != 0 {
		t.Fatalf("Status = (%+v, %v, %v), event calls = %d", job, events, err, source.calls)
	}
}

func TestStatusUsesChannelEventSource(t *testing.T) {
	providerID := "provider-1"
	fakeChannel := domainmessage.Channel("fake")
	source := &eventSourceStub{events: []domainmessage.ProviderEvent{{Event: "delivered"}}}
	svc := NewService(&repositoryStub{job: domainmessage.Job{ID: "job-1", Channel: fakeChannel, ProviderMessageID: &providerID}}, nil, Options{
		EventSources: map[domainmessage.Channel]EventSource{fakeChannel: source},
	})
	job, events, err := svc.Status(context.Background(), "job-1")
	if err != nil || job.ID != "job-1" || len(events) != 1 || source.calls != 1 || source.id != providerID {
		t.Fatalf("Status = (%+v, %v, %v), source calls/id = %d/%q", job, events, err, source.calls, source.id)
	}

	emailID := "email-provider-1"
	emailRepo := &repositoryStub{job: domainmessage.Job{ID: "email-job", Channel: domainmessage.ChannelEmail, ProviderMessageID: &emailID}}
	emailSvc := NewService(emailRepo, nil, Options{})
	_, events, err = emailSvc.Status(context.Background(), "email-job")
	if err != nil || len(events) != 0 {
		t.Fatalf("email without event source = (%v, %v), want no events", events, err)
	}
}

func TestStatusReturnsJobWithWrappedEventError(t *testing.T) {
	providerID := "provider-1"
	upstreamErr := errors.New("provider unavailable")
	job := domainmessage.Job{ID: "job-1", Channel: domainmessage.Channel("fake"), ProviderMessageID: &providerID}
	svc := NewService(&repositoryStub{job: job}, nil, Options{
		EventSources: map[domainmessage.Channel]EventSource{job.Channel: &eventSourceStub{err: upstreamErr}},
	})
	got, _, err := svc.Status(context.Background(), job.ID)
	if got.ID != job.ID || !errors.Is(err, upstreamErr) {
		t.Fatalf("Status = (%+v, %v), want job and wrapped provider error", got, err)
	}
}

func TestEnqueueDelegates(t *testing.T) {
	items := []domainmessage.NewMessage{{Job: domainmessage.Job{ID: "job-1"}}}
	jobs := []domainmessage.Job{{ID: "job-1"}}
	repo := &repositoryStub{enqueueResult: jobs}
	got, err := NewService(repo, nil, Options{}).Enqueue(context.Background(), items)
	if err != nil || len(got) != 1 || len(repo.enqueueInput) != 1 || repo.enqueueInput[0].Job.ID != "job-1" {
		t.Fatalf("Enqueue = (%+v, %v), input = %+v", got, err, repo.enqueueInput)
	}
}
