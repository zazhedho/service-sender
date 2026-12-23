package message

import (
	"context"
	"fmt"
	"time"

	domainmessage "service-sender/internal/domain/message"
)

type Options struct {
	BatchSize      int
	PollInterval   time.Duration
	PublishTimeout time.Duration
	RetentionDays  int
	EventSources   map[domainmessage.Channel]EventSource
	Now            func() time.Time
}

type Service struct {
	repo      Repository
	publisher Publisher
	options   Options
}

func NewService(repo Repository, publisher Publisher, options Options) *Service {
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.PublishTimeout <= 0 {
		options.PublishTimeout = 10 * time.Second
	}
	return &Service{repo: repo, publisher: publisher, options: options}
}

func (s *Service) Enqueue(ctx context.Context, items []domainmessage.NewMessage) ([]domainmessage.Job, error) {
	return s.repo.Enqueue(ctx, items)
}

func (s *Service) Get(ctx context.Context, id string) (domainmessage.Job, error) {
	return s.repo.Find(ctx, id)
}

func (s *Service) Status(ctx context.Context, id string) (domainmessage.Job, []domainmessage.ProviderEvent, error) {
	job, err := s.repo.Find(ctx, id)
	if err != nil {
		return job, nil, err
	}
	if job.ProviderMessageID == nil || *job.ProviderMessageID == "" {
		return job, nil, nil
	}
	source := s.options.EventSources[job.Channel]
	if source == nil {
		return job, nil, nil
	}
	events, err := source.Events(ctx, *job.ProviderMessageID)
	if err != nil {
		return job, nil, fmt.Errorf("get provider events: %w", err)
	}
	return job, events, nil
}
