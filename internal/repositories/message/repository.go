package message

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	domainmessage "service-sender/internal/domain/message"
)

type Repository struct {
	db *gorm.DB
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
	jobs := make([]domainmessage.Job, 0, len(items))
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, item := range items {
			job := item.Job
			if job.IdempotencyKey != nil && *job.IdempotencyKey == "" {
				job.IdempotencyKey = nil
			}
			if job.IdempotencyKey != nil {
				existing, err := findIdempotent(ctx, tx, job)
				if err != nil {
					return err
				}
				if existing != nil {
					if !bytes.Equal(existing.RequestHash, job.RequestHash) {
						return domainmessage.ErrIdempotencyConflict
					}
					jobs = append(jobs, *existing)
					continue
				}
				result := tx.Clauses(clause.OnConflict{
					Columns:     []clause.Column{{Name: "channel"}, {Name: "idempotency_key"}, {Name: "recipient"}},
					TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "idempotency_key IS NOT NULL"}}},
					DoNothing:   true,
				}).Create(&job)
				if result.Error != nil {
					return fmt.Errorf("insert message: %w", result.Error)
				}
				if result.RowsAffected == 0 {
					existing, err = findIdempotent(ctx, tx, job)
					if err != nil {
						return err
					}
					if existing == nil {
						return errors.New("message conflict row disappeared")
					}
					if !bytes.Equal(existing.RequestHash, job.RequestHash) {
						return domainmessage.ErrIdempotencyConflict
					}
					jobs = append(jobs, *existing)
					continue
				}
			} else if err := tx.Create(&job).Error; err != nil {
				return fmt.Errorf("insert message: %w", err)
			}

			outbox := item.Outbox
			outbox.JobID = job.ID
			if err := tx.Create(&outbox).Error; err != nil {
				return fmt.Errorf("insert message outbox: %w", err)
			}
			jobs = append(jobs, job)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("enqueue messages: %w", err)
	}
	return jobs, nil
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
	processed := 0
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var entries []domainmessage.OutboxEntry
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("next_try_at <= ?", now).Order("next_try_at ASC").Limit(limit).Find(&entries).Error; err != nil {
			return fmt.Errorf("select message outbox: %w", err)
		}
		if len(entries) == 0 {
			return nil
		}
		results := fn(ctx, entries)
		if err := ctx.Err(); err != nil {
			return err
		}
		byID := make(map[string]domainmessage.OutboxResult, len(results))
		for _, result := range results {
			if _, duplicate := byID[result.JobID]; duplicate {
				return fmt.Errorf("duplicate outbox result for %s", result.JobID)
			}
			byID[result.JobID] = result
		}
		if len(byID) != len(entries) {
			return fmt.Errorf("outbox processor returned %d results for %d entries", len(byID), len(entries))
		}
		for _, entry := range entries {
			result, ok := byID[entry.JobID]
			if !ok {
				return fmt.Errorf("outbox processor omitted result for %s", entry.JobID)
			}
			if result.Published {
				if err := tx.Model(&domainmessage.Job{}).Where("id = ? AND status = ?", entry.JobID, domainmessage.StatusQueued).
					Updates(map[string]any{"status": domainmessage.StatusPublished, "published_at": now, "updated_at": now}).Error; err != nil {
					return fmt.Errorf("mark message published: %w", err)
				}
				if err := tx.Where("job_id = ?", entry.JobID).Delete(&domainmessage.OutboxEntry{}).Error; err != nil {
					return fmt.Errorf("delete published outbox: %w", err)
				}
			} else if err := tx.Model(&domainmessage.OutboxEntry{}).Where("job_id = ?", entry.JobID).
				UpdateColumns(map[string]any{"attempts": gorm.Expr("attempts + 1"), "next_try_at": result.NextTryAt}).Error; err != nil {
				return fmt.Errorf("back off message outbox: %w", err)
			}
		}
		processed = len(entries)
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("process message outbox: %w", err)
	}
	return processed, nil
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
