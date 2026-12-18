package message

import (
	"context"
	"errors"
	"fmt"
	"sync"

	httpmessage "service-sender/internal/handlers/http/message"
	repositorymessage "service-sender/internal/repositories/message"
	"service-sender/internal/router/module"
	servicemessage "service-sender/internal/services/message"
)

type wired struct {
	handler *httpmessage.Handler
}

func wire(d module.Deps) (*wired, error) {
	if d.Lifecycle == nil {
		return nil, errors.New("message module requires lifecycle")
	}
	repo := repositorymessage.NewRepository(d.DB)
	svc := servicemessage.NewService(repo, d.Publisher, servicemessage.Options{
		BatchSize: d.Config.Outbox.BatchSize, PollInterval: d.Config.Outbox.PollInterval,
		RetentionDays: d.Config.Retention.Days,
	})
	ctx, cancel := context.WithCancel(context.Background())
	var workers sync.WaitGroup
	workers.Add(2)
	go func() { defer workers.Done(); svc.RunRelay(ctx) }()
	go func() { defer workers.Done(); svc.RunRetention(ctx) }()
	done := make(chan struct{})
	go func() { workers.Wait(); close(done) }()
	d.Lifecycle.OnDrain(cancel)
	d.Lifecycle.OnClose("message background workers", func(ctx context.Context) error {
		cancel()
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return fmt.Errorf("wait for message background workers: %w", ctx.Err())
		}
	})
	return &wired{handler: httpmessage.New(svc)}, nil
}
