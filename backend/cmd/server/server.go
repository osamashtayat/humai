package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/osamashtayat/humai/backend/internal/config"
)

// Timeouts for the HTTP server. Only header reads are bounded server-wide: a WebSocket (BE-03) is hijacked from this
// server, and net/http leaves any server read or write deadline on the hijacked connection, which would cut every
// game off after a few seconds. Plain HTTP routes get their write bound from http.TimeoutHandler instead.
const (
	readHeaderTimeout = 5 * time.Second
	idleTimeout       = 60 * time.Second
	maxHeaderBytes    = 8 << 10
	handlerTimeout    = 10 * time.Second

	stopAdmittingTimeout = 5 * time.Second
	httpShutdownTimeout  = 5 * time.Second
	flushTimeout         = 10 * time.Second
)

// hook is one shutdown step a later task registers from main.
type hook struct {
	name string
	fn   func(context.Context) error
}

type server struct {
	cfg      config.Config
	log      *slog.Logger
	http     *http.Server
	mux      *http.ServeMux
	draining atomic.Bool
	// trace wraps plain HTTP routes for Sentry tracing and panic reports (OPS-12). Identity when Sentry is off.
	trace func(http.Handler) http.Handler

	stopAdmitting []hook // stop taking new work (matchmaker refuses find_session)
	drain         []hook // wait for running work (rooms), bounded by SHUTDOWN_GRACE together
	flush         []hook // write out buffers (analytics) after the listener is closed
}

func newServer(cfg config.Config, logger *slog.Logger) *server {
	mux := http.NewServeMux()
	s := &server{cfg: cfg, log: logger, mux: mux, trace: func(h http.Handler) http.Handler { return h }}
	mux.Handle("GET /healthz", http.TimeoutHandler(http.HandlerFunc(s.healthz), handlerTimeout, ""))
	s.http = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	return s
}

// handleTimed registers a plain HTTP route that main wires, bounded by the handler timeout like /healthz, and traced
// when Sentry is on.
func (s *server) handleTimed(pattern string, h http.Handler) {
	s.mux.Handle(pattern, s.trace(http.TimeoutHandler(h, handlerTimeout, "")))
}

// handleUntraced is handleTimed without tracing, for the Sentry tunnel itself.
func (s *server) handleUntraced(pattern string, h http.Handler) {
	s.mux.Handle(pattern, http.TimeoutHandler(h, handlerTimeout, ""))
}

// handle registers a route that main wires. It is not wrapped in the handler timeout: /ws is long-lived.
func (s *server) handle(pattern string, h http.Handler) { s.mux.Handle(pattern, h) }

func (s *server) onStopAdmitting(name string, fn func(context.Context) error) {
	s.stopAdmitting = append(s.stopAdmitting, hook{name, fn})
}
func (s *server) onDrain(name string, fn func(context.Context) error) {
	s.drain = append(s.drain, hook{name, fn})
}
func (s *server) onFlush(name string, fn func(context.Context) error) {
	s.flush = append(s.flush, hook{name, fn})
}

// healthz is 200 while serving and 503 while draining, so a proxy stops sending new players during a deploy.
func (s *server) healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	status, code := "ok", http.StatusOK
	if s.draining.Load() {
		status, code = "draining", http.StatusServiceUnavailable
	}
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": status})
}

// serve runs the HTTP server on ln until ctx is cancelled, then shuts down (plan §3.5).
func (s *server) serve(ctx context.Context, ln net.Listener) error {
	served := make(chan error, 1)
	go func() { served <- s.http.Serve(ln) }()

	select {
	case err := <-served:
		return fmt.Errorf("http server stopped: %w", err)
	case <-ctx.Done():
	}
	return s.shutdown(served)
}

// shutdown: stop admitting, let running rounds finish (the listener stays open so players can still resume),
// close HTTP, flush, exit. Every step runs even if an earlier one fails; failures are joined into the result.
func (s *server) shutdown(served <-chan error) error {
	start := time.Now()
	s.draining.Store(true)
	s.log.Info("shutdown started", "grace", s.cfg.ShutdownGrace)
	var errs []error

	errs = append(errs, s.runHooks("stop admitting", s.stopAdmitting, stopAdmittingTimeout)...)
	errs = append(errs, s.runHooks("drain", s.drain, s.cfg.ShutdownGrace)...)

	ctx, cancel := context.WithTimeout(context.Background(), httpShutdownTimeout)
	if err := s.http.Shutdown(ctx); err != nil {
		errs = append(errs, fmt.Errorf("http shutdown: %w", err))
	}
	cancel()
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		errs = append(errs, fmt.Errorf("http server: %w", err))
	}

	errs = append(errs, s.runHooks("flush", s.flush, flushTimeout)...)

	err := errors.Join(errs...)
	if err != nil {
		s.log.Error("shutdown finished with errors", "took", time.Since(start), "err", err)
	} else {
		s.log.Info("shutdown finished", "took", time.Since(start))
	}
	return err
}

// runHooks runs hooks in order under one shared deadline.
func (s *server) runHooks(phase string, hooks []hook, timeout time.Duration) []error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var errs []error
	for _, h := range hooks {
		if err := h.fn(ctx); err != nil {
			s.log.Warn("shutdown step failed", "phase", phase, "step", h.name, "err", err)
			errs = append(errs, fmt.Errorf("%s %s: %w", phase, h.name, err))
		}
	}
	return errs
}
