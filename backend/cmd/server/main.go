// Command server is the HUMAI game server. main only wires: config → logger → dependencies → HTTP → shutdown.
//
//	go run ./cmd/server          # listens on :8080 with AI_PROVIDER=fake; see .env.example for every key
package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/osamashtayat/humai/backend/internal/config"
	"github.com/osamashtayat/humai/backend/internal/obs"
	"github.com/osamashtayat/humai/backend/internal/ratelimit"
	"github.com/osamashtayat/humai/backend/internal/ws"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "server:", err)
		os.Exit(1)
	}
}

// run starts the server and blocks until ctx is cancelled (SIGTERM / SIGINT) and shutdown has finished.
func run(ctx context.Context, getenv func(string) string, logOut io.Writer) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	logger := obs.NewLogger(logOut, cfg.LogLevel)

	srv := newServer(cfg, logger)

	hasher := ratelimit.NewIPHasher() // fresh salt per process; hashes are never stored
	sockets := ws.NewHandler(ws.Options{
		MaxConns:       cfg.MaxConcurrentUsers,
		MaxConnsPerIP:  cfg.MaxConnsPerIP,
		AllowedOrigins: cfg.AllowedOrigins,
		ClientIP:       ratelimit.NewClientIP(cfg.TrustedProxies).From,
		HashIP:         hasher.Hash,
		Lobby:          lobby{}, // BE-04 replaces this with the matchmaker
		Logger:         logger,
	})
	srv.handle("GET /ws", sockets)
	srv.onStopAdmitting("ws", sockets.StopAdmitting)
	srv.onFlush("ws", sockets.Close) // after the rooms drained: close what's left with 1001
	// Later tasks register here, in this order of shutdown:
	//   srv.onStopAdmitting("matchmaker", mm.StopAdmitting)  // BE-04: new find_session → server.busy
	//   srv.onDrain("rooms", rooms.Wait)                      // BE-05: running rounds finish, up to SHUTDOWN_GRACE
	//   srv.onFlush("analytics", analyticsWriter.Flush)       // BE-14

	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.HTTPAddr, err)
	}
	logger.Info("server starting", "config", cfg, "addr", ln.Addr().String())
	return srv.serve(ctx, ln)
}
