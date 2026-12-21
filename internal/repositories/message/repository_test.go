package message

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	domainmessage "service-sender/internal/domain/message"
	"service-sender/internal/testutil/pgtest"
)

func TestEnqueueWritesJobAndOutbox(t *testing.T) {
	db := pgtest.Open(t)
	repo := NewRepository(db)
	created := enqueueOne(t, repo, "recipient@example.com", "", []byte("hash"), domainmessage.StatusQueued)
	if created.ID == "" || created.Channel != domainmessage.ChannelEmail || created.Status != domainmessage.StatusQueued {
		t.Fatalf("job = %+v", created)
	}
	var outboxCount int64
	if err := db.Table("message_outbox").Where("job_id = ?", created.ID).Count(&outboxCount).Error; err != nil {
		t.Fatal(err)
	}
	if outboxCount != 1 {
		t.Fatalf("outbox rows = %d, want 1", outboxCount)
	}
}

func TestFindMapsMissingAndMalformedIDsToNotFound(t *testing.T) {
	repo := NewRepository(pgtest.Open(t))
	for _, id := range []string{"not-a-uuid", uuid.NewString()} {
		if _, err := repo.Find(context.Background(), id); !errors.Is(err, domainmessage.ErrNotFound) {
			t.Errorf("Find(%q) error = %v, want ErrNotFound", id, err)
		}
	}
}

func TestEnqueueIdempotentSameHashReturnsExisting(t *testing.T) {
	db := pgtest.Open(t)
	repo := NewRepository(db)
	first := enqueueOne(t, repo, "recipient@example.com", "key-1", []byte("same"), domainmessage.StatusQueued)
	second := enqueueOne(t, repo, "recipient@example.com", "key-1", []byte("same"), domainmessage.StatusQueued)
	if first.ID != second.ID {
		t.Fatalf("IDs = %q and %q, want same job", first.ID, second.ID)
	}
	assertCounts(t, db, 1, 1)
}

func TestEnqueueConflictRollsBackAll(t *testing.T) {
	db := pgtest.Open(t)
	repo := NewRepository(db)
	existing := enqueueOne(t, repo, "existing@example.com", "key-1", []byte("old"), domainmessage.StatusQueued)
	items := []domainmessage.NewMessage{
		newMessage("new@example.com", "", []byte("new"), domainmessage.StatusQueued),
		newMessage("existing@example.com", "key-1", []byte("different"), domainmessage.StatusQueued),
	}
	if _, err := repo.Enqueue(context.Background(), items); !errors.Is(err, domainmessage.ErrIdempotencyConflict) {
		t.Fatalf("Enqueue error = %v, want idempotency conflict", err)
	}
	job, err := repo.Find(context.Background(), existing.ID)
	if err != nil || string(job.RequestHash) != "old" {
		t.Fatalf("existing job = %+v, error = %v", job, err)
	}
	assertCounts(t, db, 1, 1)
}

func TestEnqueuePartialOverlapCreatesOnlyNew(t *testing.T) {
	db := pgtest.Open(t)
	repo := NewRepository(db)
	existing := enqueueOne(t, repo, "existing@example.com", "key-1", []byte("same"), domainmessage.StatusQueued)
	jobs, err := repo.Enqueue(context.Background(), []domainmessage.NewMessage{
		newMessage("existing@example.com", "key-1", []byte("same"), domainmessage.StatusQueued),
		newMessage("new@example.com", "key-2", []byte("new"), domainmessage.StatusQueued),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 || jobs[0].ID != existing.ID || jobs[1].Recipient != "new@example.com" {
		t.Fatalf("jobs = %+v", jobs)
	}
	assertCounts(t, db, 2, 2)
}

func TestEnqueueConcurrentSameKeyOneJob(t *testing.T) {
	db := pgtest.Open(t)
	repo := NewRepository(db)
	start := make(chan struct{})
	ids := make(chan string, 2)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			jobs, err := repo.Enqueue(context.Background(), []domainmessage.NewMessage{newMessage("same@example.com", "race-key", []byte("same"), domainmessage.StatusQueued)})
			if err != nil {
				errs <- err
				return
			}
			ids <- jobs[0].ID
		}()
	}
	close(start)
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var got []string
	for id := range ids {
		got = append(got, id)
	}
	if len(got) != 2 || got[0] != got[1] {
		t.Fatalf("IDs = %v, want the same ID twice", got)
	}
	assertCounts(t, db, 1, 1)
}

func TestEnqueueOverlappingRecipientsDoesNotDeadlock(t *testing.T) {
	db := pgtest.Open(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(10)
	if err := db.Exec(`CREATE OR REPLACE FUNCTION service_sender_test_pause_idempotent_insert() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.idempotency_key = 'deadlock-key' THEN PERFORM pg_sleep(0.1); END IF;
  RETURN NEW;
END;
$$`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TRIGGER service_sender_test_pause_idempotent_insert BEFORE INSERT ON messages FOR EACH ROW EXECUTE FUNCTION service_sender_test_pause_idempotent_insert()`).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Exec(`DROP TRIGGER IF EXISTS service_sender_test_pause_idempotent_insert ON messages`).Error
		_ = db.Exec(`DROP FUNCTION IF EXISTS service_sender_test_pause_idempotent_insert()`).Error
	})

	repo := NewRepository(db)
	requests := [][]domainmessage.NewMessage{
		{newMessage("a@example.com", "deadlock-key", []byte("same"), domainmessage.StatusQueued), newMessage("b@example.com", "deadlock-key", []byte("same"), domainmessage.StatusQueued)},
		{newMessage("b@example.com", "deadlock-key", []byte("same"), domainmessage.StatusQueued), newMessage("a@example.com", "deadlock-key", []byte("same"), domainmessage.StatusQueued)},
	}
	start := make(chan struct{})
	type result struct {
		index int
		jobs  []domainmessage.Job
		err   error
	}
	results := make(chan result, len(requests))
	for requestIndex, request := range requests {
		requestIndex := requestIndex
		request := request
		go func() {
			<-start
			jobs, err := repo.Enqueue(context.Background(), request)
			results <- result{index: requestIndex, jobs: jobs, err: err}
		}()
	}
	close(start)
	for range requests {
		got := <-results
		i := got.index
		request := requests[i]
		if got.err != nil {
			t.Fatalf("Enqueue request %d error = %v", i, got.err)
		}
		if len(got.jobs) != len(request) {
			t.Fatalf("Enqueue request %d jobs = %d, want %d", i, len(got.jobs), len(request))
		}
		for j := range request {
			if got.jobs[j].Recipient != request[j].Job.Recipient {
				t.Fatalf("Enqueue request %d job[%d] recipient = %q, want request order %q", i, j, got.jobs[j].Recipient, request[j].Job.Recipient)
			}
		}
	}
}

func TestProcessOutboxPublishes(t *testing.T) {
	db := pgtest.Open(t)
	repo := NewRepository(db)
	job := enqueueOne(t, repo, "recipient@example.com", "", []byte("hash"), domainmessage.StatusQueued)
	processed, err := repo.ProcessOutbox(context.Background(), 10, time.Now().Add(time.Second), func(_ context.Context, entries []domainmessage.OutboxEntry) []domainmessage.OutboxResult {
		return outboxResults(entries, true, time.Time{})
	})
	if err != nil || processed != 1 {
		t.Fatalf("ProcessOutbox = %d, %v; want 1, nil", processed, err)
	}
	got, err := repo.Find(context.Background(), job.ID)
	if err != nil || got.Status != domainmessage.StatusPublished || got.PublishedAt == nil {
		t.Fatalf("job = %+v, error = %v", got, err)
	}
	assertCounts(t, db, 1, 0)
}

func TestProcessOutboxPublishOnlyFromQueued(t *testing.T) {
	db := pgtest.Open(t)
	repo := NewRepository(db)
	job := enqueueOne(t, repo, "recipient@example.com", "", []byte("hash"), domainmessage.StatusProcessing)
	if err := db.Table("messages").Where("id = ?", job.ID).Update("status", domainmessage.StatusProcessing).Error; err != nil {
		t.Fatal(err)
	}
	processed, err := repo.ProcessOutbox(context.Background(), 10, time.Now().Add(time.Second), func(_ context.Context, entries []domainmessage.OutboxEntry) []domainmessage.OutboxResult {
		return outboxResults(entries, true, time.Time{})
	})
	if err != nil || processed != 1 {
		t.Fatalf("ProcessOutbox = %d, %v; want 1, nil", processed, err)
	}
	got, err := repo.Find(context.Background(), job.ID)
	if err != nil || got.Status != domainmessage.StatusProcessing {
		t.Fatalf("job = %+v, error = %v", got, err)
	}
	assertCounts(t, db, 1, 0)
}

func TestProcessOutboxFailureBacksOff(t *testing.T) {
	db := pgtest.Open(t)
	repo := NewRepository(db)
	job := enqueueOne(t, repo, "recipient@example.com", "", []byte("hash"), domainmessage.StatusQueued)
	nextTry := time.Now().Add(time.Minute).UTC().Truncate(time.Microsecond)
	processed, err := repo.ProcessOutbox(context.Background(), 10, time.Now().Add(time.Second), func(_ context.Context, entries []domainmessage.OutboxEntry) []domainmessage.OutboxResult {
		return outboxResults(entries, false, nextTry)
	})
	if err != nil || processed != 1 {
		t.Fatalf("ProcessOutbox = %d, %v; want 1, nil", processed, err)
	}
	var got domainmessage.OutboxEntry
	if err := db.Table("message_outbox").Where("job_id = ?", job.ID).Take(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.Attempts != 1 || !got.NextTryAt.Equal(nextTry) {
		t.Fatalf("outbox = %+v, want attempts 1 and next_try_at %s", got, nextTry)
	}
	updated, err := repo.Find(context.Background(), job.ID)
	if err != nil || updated.Status != domainmessage.StatusQueued {
		t.Fatalf("job = %+v, error = %v", updated, err)
	}
}

func TestProcessOutboxSkipLocked(t *testing.T) {
	db := pgtest.Open(t)
	repo := NewRepository(db)
	for i := 0; i < 10; i++ {
		enqueueOne(t, repo, fmt.Sprintf("r%d@example.com", i), "", []byte(fmt.Sprintf("hash-%d", i)), domainmessage.StatusQueued)
	}
	firstEntered, secondEntered, releaseFirst := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	var mu sync.Mutex
	seen := make(map[string]int)
	fn := func(_ context.Context, entries []domainmessage.OutboxEntry) []domainmessage.OutboxResult {
		for _, entry := range entries {
			mu.Lock()
			seen[entry.JobID]++
			mu.Unlock()
		}
		switch calls.Add(1) {
		case 1:
			close(firstEntered)
			<-releaseFirst
		case 2:
			close(secondEntered)
		}
		return outboxResults(entries, true, time.Time{})
	}
	results := make(chan error, 2)
	go func() {
		_, err := repo.ProcessOutbox(context.Background(), 5, time.Now().Add(time.Second), fn)
		results <- err
	}()
	<-firstEntered
	go func() {
		_, err := repo.ProcessOutbox(context.Background(), 5, time.Now().Add(time.Second), fn)
		results <- err
	}()
	select {
	case <-secondEntered:
	case <-time.After(5 * time.Second):
		close(releaseFirst)
		t.Fatal("second relay did not claim the unlocked rows")
	}
	close(releaseFirst)
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 10 {
		t.Fatalf("delivered %d unique jobs, want 10", len(seen))
	}
	for id, count := range seen {
		if count != 1 {
			t.Errorf("job %s delivered %d times", id, count)
		}
	}
}

func TestProcessOutboxCtxCanceledInsideFn(t *testing.T) {
	db := pgtest.Open(t)
	repo := NewRepository(db)
	for i := 0; i < 2; i++ {
		enqueueOne(t, repo, fmt.Sprintf("r%d@example.com", i), "", []byte(fmt.Sprintf("hash-%d", i)), domainmessage.StatusQueued)
	}
	ctx, cancel := context.WithCancel(context.Background())
	processed, err := repo.ProcessOutbox(ctx, 10, time.Now().Add(time.Second), func(_ context.Context, entries []domainmessage.OutboxEntry) []domainmessage.OutboxResult {
		cancel()
		return outboxResults(entries, true, time.Time{})
	})
	if err != nil || processed != 1 {
		t.Fatalf("ProcessOutbox = %d, %v; want one confirmed entry committed", processed, err)
	}
	var published, queued int64
	if err := db.Table("messages").Where("status = ?", domainmessage.StatusPublished).Count(&published).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("messages").Where("status = ?", domainmessage.StatusQueued).Count(&queued).Error; err != nil {
		t.Fatal(err)
	}
	if published != 1 || queued != 1 {
		t.Fatalf("published/queued jobs = %d/%d, want 1/1", published, queued)
	}
	assertCounts(t, db, 2, 1)
}

func TestProcessOutboxLoadsOnePayloadAtATime(t *testing.T) {
	db := pgtest.Open(t)
	repo := NewRepository(db)
	for i := 0; i < 4; i++ {
		item := newMessage(fmt.Sprintf("payload-%d@example.com", i), "", []byte(fmt.Sprintf("hash-%d", i)), domainmessage.StatusQueued)
		item.Outbox.Payload = []byte(fmt.Sprintf("large-payload-%d", i))
		if _, err := repo.Enqueue(context.Background(), []domainmessage.NewMessage{item}); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	processed, err := repo.ProcessOutbox(context.Background(), 10, time.Now().Add(time.Second), func(_ context.Context, entries []domainmessage.OutboxEntry) []domainmessage.OutboxResult {
		if len(entries) != 1 {
			t.Errorf("callback received %d payloads, want one", len(entries))
		}
		if len(entries) > 0 {
			got = append(got, string(entries[0].Payload))
		}
		return outboxResults(entries, true, time.Time{})
	})
	if err != nil || processed != 4 {
		t.Fatalf("ProcessOutbox = %d, %v; want 4, nil", processed, err)
	}
	if len(got) != 4 {
		t.Fatalf("payload callbacks = %d, want one per row", len(got))
	}
}

func TestDeleteFinishedBefore(t *testing.T) {
	db := pgtest.Open(t)
	repo := NewRepository(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	statuses := []domainmessage.Status{domainmessage.StatusQueued, domainmessage.StatusPublished, domainmessage.StatusProcessing, domainmessage.StatusRetrying, domainmessage.StatusSent, domainmessage.StatusFailed}
	for i, status := range statuses {
		job := enqueueOne(t, repo, fmt.Sprintf("old-%d@example.com", i), "", []byte(fmt.Sprintf("old-%d", i)), status)
		if err := db.Table("messages").Where("id = ?", job.ID).Updates(map[string]any{"created_at": now.Add(-time.Hour), "updated_at": now.Add(-time.Hour)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	recent := enqueueOne(t, repo, "recent@example.com", "", []byte("recent"), domainmessage.StatusSent)
	if err := db.Table("messages").Where("id = ?", recent.ID).Updates(map[string]any{"created_at": now, "updated_at": now}).Error; err != nil {
		t.Fatal(err)
	}
	deleted, err := repo.DeleteFinishedBefore(context.Background(), now.Add(-time.Minute), 1)
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteFinishedBefore = %d, %v; want 1, nil", deleted, err)
	}
	var remaining []domainmessage.Job
	if err := db.Order("recipient").Find(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 6 {
		t.Fatalf("remaining jobs = %d, want 6", len(remaining))
	}
	var oldTerminal, oldNonterminal int
	var recentFound bool
	for _, job := range remaining {
		if job.Recipient == "recent@example.com" {
			recentFound = true
			continue
		}
		if job.Status.Terminal() {
			oldTerminal++
		} else {
			oldNonterminal++
		}
	}
	if !recentFound || oldTerminal != 1 || oldNonterminal != 4 {
		t.Fatalf("remaining old terminal/nonterminal/recent = %d/%d/%t, want 1/4/true", oldTerminal, oldNonterminal, recentFound)
	}
}

func enqueueOne(t *testing.T, repo *Repository, recipient, key string, hash []byte, status domainmessage.Status) domainmessage.Job {
	t.Helper()
	jobs, err := repo.Enqueue(context.Background(), []domainmessage.NewMessage{newMessage(recipient, key, hash, status)})
	if err != nil {
		t.Fatal(err)
	}
	return jobs[0]
}

func newMessage(recipient, key string, hash []byte, status domainmessage.Status) domainmessage.NewMessage {
	now := time.Now().UTC().Truncate(time.Microsecond)
	jobID := fmt.Sprintf("00000000-0000-7000-8000-%012d", testJobID.Add(1))
	var idempotencyKey *string
	if key != "" {
		idempotencyKey = &key
	}
	return domainmessage.NewMessage{
		Job: domainmessage.Job{
			ID: jobID, Channel: domainmessage.ChannelEmail, Type: "info", SenderID: "sender", Recipient: recipient,
			IdempotencyKey: idempotencyKey, RequestHash: hash, Status: status, CreatedAt: now, UpdatedAt: now,
		},
		Outbox: domainmessage.OutboxEntry{JobID: jobID, RoutingKey: "message.email.v1", Payload: []byte("{}"), NextTryAt: now, CreatedAt: now},
	}
}

func outboxResults(entries []domainmessage.OutboxEntry, published bool, nextTry time.Time) []domainmessage.OutboxResult {
	results := make([]domainmessage.OutboxResult, 0, len(entries))
	for _, entry := range entries {
		results = append(results, domainmessage.OutboxResult{JobID: entry.JobID, Published: published, NextTryAt: nextTry})
	}
	return results
}

var testJobID atomic.Uint64

func assertCounts(t *testing.T, db *gorm.DB, jobs, outbox int64) {
	t.Helper()
	var jobCount, outboxCount int64
	if err := db.Table("messages").Count(&jobCount).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Table("message_outbox").Count(&outboxCount).Error; err != nil {
		t.Fatal(err)
	}
	if jobCount != jobs || outboxCount != outbox {
		t.Fatalf("row counts jobs/outbox = %d/%d, want %d/%d", jobCount, outboxCount, jobs, outbox)
	}
}
