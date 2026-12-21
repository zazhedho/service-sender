package message

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	domainmessage "service-sender/internal/domain/message"
)

type contextBlockingPublisher struct{ calls int }

func (p *contextBlockingPublisher) Publish(ctx context.Context, _, _ string, _ []byte) error {
	p.calls++
	<-ctx.Done()
	return ctx.Err()
}

func TestRelayOnceAckPublishes(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	repo := &repositoryStub{entries: []domainmessage.OutboxEntry{
		{JobID: "job-1", RoutingKey: "message.fake.v1", Payload: []byte("one")},
		{JobID: "job-2", RoutingKey: "message.fake.v1", Payload: []byte("two")},
	}}
	pub := &publisherStub{}
	svc := NewService(repo, pub, Options{BatchSize: 2, Now: func() time.Time { return now }})
	count, err := svc.RelayOnce(context.Background())
	if err != nil || count != 2 || len(pub.calls) != 2 || len(repo.results) != 2 {
		t.Fatalf("RelayOnce = %d, %v; publish calls/results = %d/%d", count, err, len(pub.calls), len(repo.results))
	}
	for i, call := range pub.calls {
		entry := repo.entries[i]
		if call.routingKey != entry.RoutingKey || call.messageID != entry.JobID || string(call.body) != string(entry.Payload) {
			t.Errorf("publish[%d] = %+v, want entry %+v", i, call, entry)
		}
		if !repo.results[i].Published {
			t.Errorf("result[%d] = %+v, want published", i, repo.results[i])
		}
	}
}

func TestRelayOnceErrorBacksOff(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		attempts int
		wait     time.Duration
	}{{0, time.Second}, {3, 8 * time.Second}, {20, 5 * time.Minute}} {
		t.Run(fmt.Sprintf("attempt-%d", tc.attempts), func(t *testing.T) {
			repo := &repositoryStub{entries: []domainmessage.OutboxEntry{{JobID: "job", RoutingKey: "message.fake.v1", Attempts: tc.attempts}}}
			pub := &publisherStub{err: errors.New("broker unavailable")}
			svc := NewService(repo, pub, Options{BatchSize: 1, Now: func() time.Time { return now }})
			if _, err := svc.RelayOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(repo.results) != 1 || repo.results[0].Published || !repo.results[0].NextTryAt.Equal(now.Add(tc.wait)) {
				t.Fatalf("result = %+v, want backoff %s", repo.results, tc.wait)
			}
		})
	}
}

func TestRelayOnceStopsBatchAfterPublishTimeout(t *testing.T) {
	repo := &repositoryStub{entries: []domainmessage.OutboxEntry{
		{JobID: "job-1", RoutingKey: "message.email.v1", Payload: []byte("one")},
		{JobID: "job-2", RoutingKey: "message.email.v1", Payload: []byte("two")},
	}}
	pub := &contextBlockingPublisher{}
	svc := NewService(repo, pub, Options{BatchSize: 2, PublishTimeout: 20 * time.Millisecond})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	start := time.Now()
	_, err := svc.RelayOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("RelayOnce took %s, want it bounded by the publish context", elapsed)
	}
	if pub.calls != 1 || len(repo.results) != 1 || repo.results[0].Published {
		t.Fatalf("publish calls/results = %d/%+v, want one failed publish and no later entry", pub.calls, repo.results)
	}
}

func TestRunRelayStopsOnCtx(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	repo := &repositoryStub{processOverride: func(context.Context, int, time.Time, func(context.Context, []domainmessage.OutboxEntry) []domainmessage.OutboxResult) (int, error) {
		return 0, nil
	}}
	done := make(chan struct{})
	go func() {
		NewService(repo, nil, Options{BatchSize: 1, PollInterval: time.Hour}).RunRelay(ctx)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("RunRelay did not stop after context cancellation")
	}
}

func TestRelayLoopsImmediatelyWhenBatchFull(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	repo := &repositoryStub{processOverride: func(_ context.Context, limit int, _ time.Time, _ func(context.Context, []domainmessage.OutboxEntry) []domainmessage.OutboxResult) (int, error) {
		calls++
		if calls == 2 {
			cancel()
		}
		return limit, nil
	}}
	done := make(chan struct{})
	go func() {
		NewService(repo, nil, Options{BatchSize: 1, PollInterval: time.Hour}).RunRelay(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("full relay batch waited for the poll interval")
	}
	if calls != 2 {
		t.Fatalf("ProcessOutbox calls = %d, want 2", calls)
	}
}
