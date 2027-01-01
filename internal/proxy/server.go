package proxy

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"time"

	"tokensaver/internal/presence"
)

// Serve runs the proxy until the context or local admin shutdown completes.
// The ready callback runs after the listener and private state are ready and
// receives the actual bound address.
func Serve(ctx context.Context, cfg Config, state State, ready func(State)) error {
	if state.Token == "" {
		return errors.New("proxy admin token is required")
	}
	h, err := NewHandler(cfg, state.Token)
	if err != nil {
		return err
	}
	defer h.Close()
	listener, err := net.Listen("tcp", cfg.Bind)
	if err != nil {
		return err
	}
	defer listener.Close()
	state.Bind = listener.Addr().String()
	state.ConfigID = cfg.ID()
	if err := WriteState(state); err != nil {
		return err
	}
	defer func() { _ = RemoveStateAt(state.StatePath) }()

	// Count only live provider connections. Health checks, admin requests
	// and sockets that have yet to send a provider request are excluded.
	h.clients = make(map[net.Conn]string)
	stopPresence := presence.Publish(h.connections)
	defer stopPresence()
	server := &http.Server{
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, connectionKey{}, c)
		},
		ConnState:         h.connectionState,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Minute,
		IdleTimeout:       time.Minute,
		// Request bodies are capped by MaxBytesReader. Avoid a write deadline
		// so long-lived provider streams are not cut off.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	if ready != nil {
		ready(state)
	}
	shutdown := func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
		}
	}
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown()
		err := <-done
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-h.shutdown:
		shutdown()
		err := <-done
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

type connectionKey struct{}

func (h *Handler) connectionState(conn net.Conn, state http.ConnState) {
	if state == http.StateClosed || state == http.StateHijacked {
		h.mu.Lock()
		delete(h.clients, conn)
		h.mu.Unlock()
	}
}

func (h *Handler) connections() presence.Counts {
	c := presence.New()
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, name := range h.clients {
		c.AddProxy(name)
	}
	return c
}
