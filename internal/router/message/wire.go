package message

import (
	"context"
	"errors"
	"fmt"
	"sync"

	domainmessage "service-sender/internal/domain/message"
	httpmessage "service-sender/internal/handlers/http/message"
	mcpmessage "service-sender/internal/handlers/mcp/message"
	"service-sender/internal/infrastructure/brevo"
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
	var eventSources map[domainmessage.Channel]servicemessage.EventSource
	if d.Config.MCP.BrevoAPIKey != "" {
		eventSources = map[domainmessage.Channel]servicemessage.EventSource{
			domainmessage.ChannelEmail: brevoEventSource{client: brevo.NewClient(d.Config.MCP.BrevoAPIKey)},
		}
	}
	svc := servicemessage.NewService(repo, d.Publisher, servicemessage.Options{
		BatchSize: d.Config.Outbox.BatchSize, PollInterval: d.Config.Outbox.PollInterval,
		PublishTimeout: d.Config.Outbox.PublishTimeout,
		RetentionDays:  d.Config.Retention.Days, EventSources: eventSources,
	})
	if d.MCP != nil {
		mcpmessage.Register(d.MCP, svc)
	}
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

type brevoEventSource struct {
	client *brevo.Client
}

func (s brevoEventSource) Events(ctx context.Context, messageID string) ([]domainmessage.ProviderEvent, error) {
	events, err := s.client.GetEvents(ctx, messageID)
	if err != nil {
		return nil, err
	}
	result := make([]domainmessage.ProviderEvent, len(events))
	for i, event := range events {
		result[i] = domainmessage.ProviderEvent{Email: event.Email, Event: event.Event, Date: event.Date, Reason: event.Reason}
	}
	return result, nil
}
