package message

import (
	"context"
	"errors"
	"time"

	"github.com/zazhedho/logus"

	domainmessage "service-sender/internal/domain/message"
)

func (s *Service) RelayOnce(ctx context.Context) (int, error) {
	now := s.options.Now()
	return s.repo.ProcessOutbox(ctx, s.options.BatchSize, now, func(ctx context.Context, entries []domainmessage.OutboxEntry) []domainmessage.OutboxResult {
		results := make([]domainmessage.OutboxResult, 0, len(entries))
		for _, entry := range entries {
			if ctx.Err() != nil {
				break
			}
			err := errors.New("message publisher is unavailable")
			if s.publisher != nil {
				publishCtx, cancel := context.WithTimeout(ctx, s.options.PublishTimeout)
				err = s.publisher.Publish(publishCtx, entry.RoutingKey, entry.JobID, entry.Payload)
				cancel()
			}
			if err != nil {
				if ctx.Err() != nil {
					break
				}
				if entry.Attempts >= 10 {
					logus.Logf(logus.LevelWarn, "outbox publish retry; job_id=%s attempts=%d: %v", entry.JobID, entry.Attempts+1, err)
				}
				results = append(results, domainmessage.OutboxResult{
					JobID: entry.JobID, NextTryAt: now.Add(retryDelay(entry.Attempts)),
				})
				break
			}
			results = append(results, domainmessage.OutboxResult{JobID: entry.JobID, Published: true})
		}
		return results
	})
}

func (s *Service) RunRelay(ctx context.Context) {
	for ctx.Err() == nil {
		count, err := s.RelayOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			logus.Log(logus.LevelError, "outbox relay failed:", err)
		}
		if count >= s.options.BatchSize && s.options.BatchSize > 0 {
			continue
		}
		timer := time.NewTimer(s.options.PollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func retryDelay(attempts int) time.Duration {
	if attempts < 0 {
		attempts = 0
	}
	if attempts >= 9 {
		return 5 * time.Minute
	}
	delay := time.Second << uint(attempts)
	if delay > 5*time.Minute {
		return 5 * time.Minute
	}
	return delay
}
