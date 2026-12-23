package message

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	domainmessage "service-sender/internal/domain/message"
)

type Repository struct {
	db *gorm.DB
}

const (
	outboxPersistenceTimeout = 5 * time.Second
	outboxJobIDCondition     = "job_id = ?"
)

type outboxClaim struct {
	JobID      string
	RoutingKey string
	Attempts   int
}

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) Find(ctx context.Context, id string) (domainmessage.Job, error) {
	if _, err := uuid.Parse(id); err != nil {
		return domainmessage.Job{}, domainmessage.ErrNotFound
	}
	var job domainmessage.Job
	if err := r.db.WithContext(ctx).Where("id = ?", id).Take(&job).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domainmessage.Job{}, domainmessage.ErrNotFound
		}
		return domainmessage.Job{}, fmt.Errorf("find message: %w", err)
	}
	return job, nil
}

func (r *Repository) Enqueue(ctx context.Context, items []domainmessage.NewMessage) ([]domainmessage.Job, error) {
	jobs := make([]domainmessage.Job, len(items))
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return items[order[i]].Job.Recipient < items[order[j]].Job.Recipient
	})
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, itemIndex := range order {
			item := items[itemIndex]
			job, exists, err := insertMessage(ctx, tx, item)
			if err != nil {
				return err
			}
			jobs[itemIndex] = job
			if exists {
				continue
			}
			if err := insertOutbox(tx, item.Outbox, job.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("enqueue messages: %w", err)
	}
	return jobs, nil
}

func insertMessage(ctx context.Context, tx *gorm.DB, item domainmessage.NewMessage) (domainmessage.Job, bool, error) {
	job := item.Job
	if job.IdempotencyKey != nil && *job.IdempotencyKey == "" {
		job.IdempotencyKey = nil
	}
	if job.IdempotencyKey == nil {
		if err := tx.Create(&job).Error; err != nil {
			return domainmessage.Job{}, false, fmt.Errorf("insert message: %w", err)
		}
		return job, false, nil
	}
	return insertIdempotentMessage(ctx, tx, job)
}

func insertIdempotentMessage(ctx context.Context, tx *gorm.DB, job domainmessage.Job) (domainmessage.Job, bool, error) {
	existing, err := findIdempotent(ctx, tx, job)
	if err != nil {
		return domainmessage.Job{}, false, err
	}
	if existing != nil {
		matched, err := matchIdempotentMessage(existing, job)
		return matched, true, err
	}
	result := tx.Clauses(clause.OnConflict{
		Columns:     []clause.Column{{Name: "channel"}, {Name: "idempotency_key"}, {Name: "recipient"}},
		TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "idempotency_key IS NOT NULL"}}},
		DoNothing:   true,
	}).Create(&job)
	if result.Error != nil {
		return domainmessage.Job{}, false, fmt.Errorf("insert message: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		existing, err = findIdempotent(ctx, tx, job)
		if err != nil {
			return domainmessage.Job{}, false, err
		}
		matched, err := matchIdempotentMessage(existing, job)
		return matched, true, err
	}
	return job, false, nil
}

func matchIdempotentMessage(existing *domainmessage.Job, job domainmessage.Job) (domainmessage.Job, error) {
	if existing == nil {
		return domainmessage.Job{}, errors.New("message conflict row disappeared")
	}
	if !bytes.Equal(existing.RequestHash, job.RequestHash) {
		return domainmessage.Job{}, domainmessage.ErrIdempotencyConflict
	}
	return *existing, nil
}

func insertOutbox(tx *gorm.DB, outbox domainmessage.OutboxEntry, jobID string) error {
	outbox.JobID = jobID
	if err := tx.Create(&outbox).Error; err != nil {
		return fmt.Errorf("insert message outbox: %w", err)
	}
	return nil
}

func findIdempotent(ctx context.Context, tx *gorm.DB, job domainmessage.Job) (*domainmessage.Job, error) {
	var existing domainmessage.Job
	err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("channel = ? AND idempotency_key = ? AND recipient = ?", job.Channel, job.IdempotencyKey, job.Recipient).
		Take(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find idempotent message: %w", err)
	}
	return &existing, nil
}

func (r *Repository) ProcessOutbox(ctx context.Context, limit int, now time.Time, fn func(context.Context, []domainmessage.OutboxEntry) []domainmessage.OutboxResult) (int, error) {
	if limit <= 0 {
		return 0, nil
	}
	if fn == nil {
		return 0, errors.New("outbox processor is nil")
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	processed := 0
	// The tx outlives ctx so confirmed results can be saved on shutdown, but only for
	// outboxPersistenceTimeout: after that, a stuck query or commit is aborted.
	txCtx, cancelTx := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelTx()
	stopGrace := context.AfterFunc(ctx, func() { time.AfterFunc(outboxPersistenceTimeout, cancelTx) })
	defer stopGrace()
	err := r.db.WithContext(txCtx).Transaction(func(tx *gorm.DB) error {
		claims, err := selectOutboxClaims(tx, limit, now)
		if err != nil {
			return err
		}
		for _, claim := range claims {
			if contextDone(ctx) {
				break
			}
			count, keepGoing, err := r.processOutboxClaim(ctx, tx, claim, now, fn)
			if err != nil {
				return err
			}
			processed += count
			if !keepGoing {
				break
			}
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("process message outbox: %w", err)
	}
	return processed, nil
}

func selectOutboxClaims(tx *gorm.DB, limit int, now time.Time) ([]outboxClaim, error) {
	var claims []outboxClaim
	err := tx.Model(&domainmessage.OutboxEntry{}).Select("job_id", "routing_key", "attempts").
		Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
		Where("next_try_at <= ?", now).Order("next_try_at ASC, job_id ASC").Limit(limit).Find(&claims).Error
	if err != nil {
		return nil, fmt.Errorf("select message outbox: %w", err)
	}
	return claims, nil
}

func (r *Repository) processOutboxClaim(ctx context.Context, tx *gorm.DB, claim outboxClaim, now time.Time, fn func(context.Context, []domainmessage.OutboxEntry) []domainmessage.OutboxResult) (int, bool, error) {
	var payload struct{ Payload []byte }
	if err := tx.Model(&domainmessage.OutboxEntry{}).Select("payload").Where(outboxJobIDCondition, claim.JobID).Take(&payload).Error; err != nil {
		return 0, false, fmt.Errorf("load message outbox payload: %w", err)
	}
	entry := domainmessage.OutboxEntry{JobID: claim.JobID, RoutingKey: claim.RoutingKey, Attempts: claim.Attempts, Payload: payload.Payload}
	results := fn(ctx, []domainmessage.OutboxEntry{entry})
	if len(results) == 0 {
		if contextDone(ctx) {
			return 0, false, nil
		}
		return 0, false, fmt.Errorf("outbox processor omitted result for %s", entry.JobID)
	}
	if len(results) != 1 || results[0].JobID != entry.JobID {
		return 0, false, fmt.Errorf("outbox processor returned invalid result for %s", entry.JobID)
	}
	result := results[0]
	if !result.Published && contextDone(ctx) {
		return 0, false, nil
	}
	if err := persistOutboxResult(ctx, tx, entry.JobID, result, now); err != nil {
		return 0, false, err
	}
	return 1, result.Published, nil
}

func contextDone(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return true
	default:
		return false
	}
}

func persistOutboxResult(ctx context.Context, tx *gorm.DB, jobID string, result domainmessage.OutboxResult, now time.Time) error {
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), outboxPersistenceTimeout)
	defer cancel()
	persistTx := tx.WithContext(persistCtx)
	if result.Published {
		if err := persistTx.Model(&domainmessage.Job{}).Where("id = ? AND status = ?", jobID, domainmessage.StatusQueued).
			Updates(map[string]any{"status": domainmessage.StatusPublished, "published_at": now, "updated_at": now}).Error; err != nil {
			return fmt.Errorf("mark message published: %w", err)
		}
		if err := persistTx.Where(outboxJobIDCondition, jobID).Delete(&domainmessage.OutboxEntry{}).Error; err != nil {
			return fmt.Errorf("delete published outbox: %w", err)
		}
		return nil
	}
	if err := persistTx.Model(&domainmessage.OutboxEntry{}).Where(outboxJobIDCondition, jobID).
		UpdateColumns(map[string]any{"attempts": gorm.Expr("attempts + 1"), "next_try_at": result.NextTryAt}).Error; err != nil {
		return fmt.Errorf("back off message outbox: %w", err)
	}
	return nil
}

func (r *Repository) DeleteFinishedBefore(ctx context.Context, before time.Time, limit int) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	result := r.db.WithContext(ctx).Exec(`DELETE FROM messages WHERE id IN (
		SELECT id FROM messages
		WHERE status IN ('sent', 'failed') AND created_at < ?
		ORDER BY created_at ASC
		LIMIT ? FOR UPDATE SKIP LOCKED
	)`, before, limit)
	if result.Error != nil {
		return 0, fmt.Errorf("delete finished messages: %w", result.Error)
	}
	return result.RowsAffected, nil
}
