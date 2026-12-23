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
	listener, err := a.listen(ctx)
	if err != nil {
		return a.closeAfter(err)
	}
	servers := a.servers(listener)
	results := startServers(servers)
	remaining, result := waitForFirstServer(ctx, results, len(servers))
	if a.lifecycle != nil {
		a.lifecycle.Drain()
	}
	deadline := time.Now().Add(a.cfg.HTTP.ShutdownTimeout)
	shutdownCtx, cancel := context.WithDeadline(context.WithoutCancel(ctx), deadline)
	defer cancel()
	result = errors.Join(result, a.shutdownServers(shutdownCtx, servers))
	result = errors.Join(result, waitForServers(results, remaining))
	result = errors.Join(result, a.closeBy(deadline))
	if result == nil {
		logus.Log(logus.LevelInfo, "Shutdown complete")
	}
	return result
}

func (a *App) listen(ctx context.Context) (net.Listener, error) {
	listener := a.listener
	if listener == nil {
		var lc net.ListenConfig
		var err error
		listener, err = lc.Listen(ctx, "tcp", a.server.Addr)
		if err != nil {
			return nil, fmt.Errorf("listen: %w", err)
		}
	}
	return listener, nil
}

func (a *App) servers(listener net.Listener) []servingServer {
	servers := []servingServer{{server: a.server, listener: listener}}
	if a.mcpHTTP != nil {
		servers = append(servers, servingServer{server: a.mcpHTTP, listener: a.mcpListener})
	}
	return servers
}

func startServers(servers []servingServer) <-chan serveResult {
	for _, item := range servers {
		logus.Log(logus.LevelInfo, "Listening on", item.listener.Addr())
	}
	results := make(chan serveResult, len(servers))
	for _, item := range servers {
		go func(item servingServer) { results <- serveResult{err: item.server.Serve(item.listener)} }(item)
	}
	return results
}

func waitForFirstServer(ctx context.Context, results <-chan serveResult, serverCount int) (int, error) {
	remaining := serverCount
	var result error
	select {
	case <-ctx.Done():
	case served := <-results:
		remaining--
		if !errors.Is(served.err, http.ErrServerClosed) && served.err != nil {
			result = fmt.Errorf("HTTP server stopped unexpectedly: %w", served.err)
		}
	}
	return remaining, result
}

func (a *App) shutdownServers(shutdownCtx context.Context, servers []servingServer) error {
	var result error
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
	return result
}

func waitForServers(results <-chan serveResult, remaining int) error {
	var result error
	for range remaining {
		served := <-results
		if served.err != nil && !errors.Is(served.err, http.ErrServerClosed) {
			result = errors.Join(result, served.err)
		}
	}
	return result
}

func (a *App) closeAfter(err error) error {
	if closeErr := a.Close(); closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return err
}
