package message

import (
	"context"
	"fmt"
	"time"

	"github.com/zazhedho/logus"
)

const (
	retentionBatchSize = 1000
	retentionInterval  = time.Hour
	maxRetentionDays   = 106751
)

func (s *Service) PurgeOnce(ctx context.Context) (int64, error) {
	if s.options.RetentionDays < 1 || s.options.RetentionDays > maxRetentionDays {
		return 0, fmt.Errorf("retention days must be between 1 and %d", maxRetentionDays)
	}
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
