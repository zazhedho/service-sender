package message

import (
	"context"
	"time"

	"github.com/zazhedho/logus"
)

const (
	retentionBatchSize = 1000
	retentionInterval  = time.Hour
)

func (s *Service) PurgeOnce(ctx context.Context) (int64, error) {
	before := s.options.Now().Add(-time.Duration(s.options.RetentionDays) * 24 * time.Hour)
	return s.repo.DeleteFinishedBefore(ctx, before, retentionBatchSize)
}

func (s *Service) RunRetention(ctx context.Context) {
	for ctx.Err() == nil {
		for {
			deleted, err := s.PurgeOnce(ctx)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				logus.Log(logus.LevelError, "message retention failed:", err)
				break
			}
			if deleted < retentionBatchSize {
				break
			}
		}
		timer := time.NewTimer(retentionInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
