package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/zazhedho/logus"
)

var ErrShutdownTimeout = errors.New("app: shutdown timed out with requests still in flight")

type servingServer struct {
	server   *http.Server
	listener net.Listener
}

type serveResult struct {
	err error
}

func (a *App) Serve(ctx context.Context) error {
	if err := a.buildRoutes(); err != nil {
		return a.closeAfter(err)
	}
	listener := a.listener
	if listener == nil {
		var lc net.ListenConfig
		var err error
		listener, err = lc.Listen(ctx, "tcp", a.server.Addr)
		if err != nil {
			return a.closeAfter(fmt.Errorf("listen: %w", err))
		}
	}
	servers := []servingServer{{server: a.server, listener: listener}}
	if a.mcpHTTP != nil {
		servers = append(servers, servingServer{server: a.mcpHTTP, listener: a.mcpListener})
	}
	for _, item := range servers {
		logus.Log(logus.LevelInfo, "Listening on", item.listener.Addr())
	}
	results := make(chan serveResult, len(servers))
	for _, item := range servers {
		go func(item servingServer) { results <- serveResult{err: item.server.Serve(item.listener)} }(item)
	}
	remaining := len(servers)
	var result error
	select {
	case <-ctx.Done():
	case served := <-results:
		remaining--
		if !errors.Is(served.err, http.ErrServerClosed) && served.err != nil {
			result = fmt.Errorf("HTTP server stopped unexpectedly: %w", served.err)
		}
	}
	if a.lifecycle != nil {
		a.lifecycle.Drain()
	}
	deadline := time.Now().Add(a.cfg.HTTP.ShutdownTimeout)
	shutdownCtx, cancel := context.WithDeadline(context.WithoutCancel(ctx), deadline)
	defer cancel()
	if delay := a.cfg.HTTP.ShutdownDelay; delay > 0 {
		select {
		case <-time.After(delay):
		case <-shutdownCtx.Done():
		}
	}
	for _, item := range servers {
		if err := item.server.Shutdown(shutdownCtx); err != nil {
			_ = item.server.Close()
			if errors.Is(err, context.DeadlineExceeded) {
				err = ErrShutdownTimeout
			} else {
				err = fmt.Errorf("shutdown: %w", err)
			}
			result = errors.Join(result, err)
		}
	}
	for range remaining {
		served := <-results
		if served.err != nil && !errors.Is(served.err, http.ErrServerClosed) {
			result = errors.Join(result, served.err)
		}
	}
	if closeErr := a.closeBy(deadline); closeErr != nil {
		result = errors.Join(result, closeErr)
	}
	if result == nil {
		logus.Log(logus.LevelInfo, "Shutdown complete")
	}
	return result
}

func (a *App) closeAfter(err error) error {
	if closeErr := a.Close(); closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return err
}
