package email

import (
	"strings"

	httpemail "service-sender/internal/handlers/http/email"
	mcpemail "service-sender/internal/handlers/mcp/email"
	repositorymessage "service-sender/internal/repositories/message"
	"service-sender/internal/router/module"
	serviceemail "service-sender/internal/services/email"
	servicemessage "service-sender/internal/services/message"
)

type wired struct {
	handler *httpemail.Handler
}

func wire(d module.Deps) *wired {
	messageService := servicemessage.NewService(repositorymessage.NewRepository(d.DB), d.Publisher, servicemessage.Options{})
	service := serviceemail.NewService(messageService, serviceemail.Options{
		Senders: d.Config.Email.Senders, DefaultSenderID: d.Config.Email.DefaultSenderID,
		AppName: d.Config.Email.AppName, HashKey: []byte(d.Config.Email.IdempotencySecret),
		ResetURLHosts:     d.Config.Email.ResetURLHosts,
		AllowHTTPResetURL: strings.EqualFold(strings.TrimSpace(d.Config.App.Env), "development"),
	})
	if d.MCP != nil {
		mcpemail.Register(d.MCP, service)
	}
	return &wired{handler: httpemail.New(service)}
}
