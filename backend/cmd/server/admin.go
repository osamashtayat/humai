package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/osamashtayat/humai/backend/internal/obs"
)

const adminShutdownTimeout = 1 * time.Second

// serveAdmin starts the admin listener (/metrics, and pprof when addr is loopback) and returns its shutdown hook.
// It has no write timeout: a CPU profile streams for as long as it was asked to.
func serveAdmin(addr string, metrics *obs.Registry, logger *slog.Logger) (func(context.Context) error, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("metrics listen on %s: %w", addr, err)
	}
	pprof := obs.IsLoopback(addr)
	srv := &http.Server{
		Handler:           obs.AdminHandler(metrics, pprof),
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	logger.Info("admin listener", "addr", ln.Addr().String(), "pprof", pprof)
	if !pprof {
		logger.Warn("metrics listener is not on loopback: firewall it, it must not be public", "addr", addr)
	}
	return func(ctx context.Context) error {
		// A running CPU profile or trace would hold Shutdown for its whole duration and eat the shared flush
		// deadline, so give it a short grace and then cut it off.
		sctx, cancel := context.WithTimeout(ctx, adminShutdownTimeout)
		defer cancel()
		var err error
		if serr := srv.Shutdown(sctx); serr != nil {
			err = srv.Close()
		}
		if serr := <-done; !errors.Is(serr, http.ErrServerClosed) {
			err = errors.Join(err, serr)
		}
		return err
	}, nil
}
