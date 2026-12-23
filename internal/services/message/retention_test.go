package message

import (
	"context"
	"testing"
	"time"
)

func TestPurgeOnceUsesRetentionDays(t *testing.T) {
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	repo := &repositoryStub{}
	count, err := NewService(repo, nil, Options{RetentionDays: 90, Now: func() time.Time { return now }}).PurgeOnce(context.Background())
	if err != nil || count != repo.deleteCount || repo.deleteLimit != retentionBatchSize || !repo.deleteBefore.Equal(now.Add(-90*24*time.Hour)) {
		t.Fatalf("PurgeOnce = %d, %v; delete before/limit = %s/%d", count, err, repo.deleteBefore, repo.deleteLimit)
	}
}

func TestPurgeOnceRejectsOverflowingRetentionDays(t *testing.T) {
	repo := &repositoryStub{}
	_, err := NewService(repo, nil, Options{RetentionDays: 106752}).PurgeOnce(context.Background())
	if err == nil || repo.deleteCount != 0 || !repo.deleteBefore.IsZero() {
		t.Fatalf("PurgeOnce = %v, delete count/cutoff = %d/%s; want range error without deletion", err, repo.deleteCount, repo.deleteBefore)
	}
}
