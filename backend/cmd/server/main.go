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
	"runtime/debug"
	"syscall"
	"time"
	_ "time/tzdata" // OWNER_TIMEZONE works on a server without the tz database

	"github.com/osamashtayat/humai/backend/internal/ai"
	"github.com/osamashtayat/humai/backend/internal/analytics"
	"github.com/osamashtayat/humai/backend/internal/bot"
	"github.com/osamashtayat/humai/backend/internal/config"
	"github.com/osamashtayat/humai/backend/internal/matchmaker"
	"github.com/osamashtayat/humai/backend/internal/moderation"
	"github.com/osamashtayat/humai/backend/internal/obs"
	"github.com/osamashtayat/humai/backend/internal/owner"
	"github.com/osamashtayat/humai/backend/internal/persona"
	"github.com/osamashtayat/humai/backend/internal/ratelimit"
	"github.com/osamashtayat/humai/backend/internal/session"
	"github.com/osamashtayat/humai/backend/internal/ws"
	"github.com/osamashtayat/humai/backend/prompts"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "server:", err)
		os.Exit(1)
	}
}

// sentryFlushTimeout bounds sending queued Sentry events at exit.
const sentryFlushTimeout = 2 * time.Second

// buildRelease names this build for Sentry: humai@<first 12 characters of the commit>, from the VCS stamp go build
// adds in a git checkout (the deploy workflow builds from one). "humai@dev" without one, and a "+dirty" suffix
// for a modified tree.
func buildRelease() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "humai@dev"
	}
	rev, dirty := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return "humai@dev"
	}
	rev = rev[:min(12, len(rev))]
	if dirty {
		rev += "+dirty"
	}
	return "humai@" + rev
}

// personaMemory is how many players the persona anti-repeat remembers (a few hundred bytes each, RAM only).
const personaMemory = 50_000

// run starts the server and blocks until ctx is cancelled (SIGTERM / SIGINT) and shutdown has finished.
func run(ctx context.Context, getenv func(string) string, logOut io.Writer) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	// Error tracking (OPS-12): off unless SENTRY_DSN is set. Started before the logger, whose records it receives.
	release := buildRelease()
	tracker, err := obs.StartSentry(obs.SentryOptions{DSN: cfg.SentryDSN, Environment: cfg.SentryEnvironment,
		Release: release, TracesSampleRate: cfg.SentryTracesSampleRate})
	if err != nil {
		return fmt.Errorf("config: %s: %w", config.KeySentryDSN, err)
	}
	logger := obs.NewLogger(logOut, cfg.LogLevel, tracker.LogHandler())

	// The AI spend and capacity guard (BE-09): the router reports every reply's cost to it, the lobby asks it before
	// seating a bot, and steerShare below lowers the matchmaker's AI share as the hour's allowance runs out.
	budget := ai.NewBudget(ai.BudgetOptions{DailyUSD: cfg.AIDailyBudgetUSD, MaxRooms: cfg.AIMaxConcurrentRooms, Logger: logger})

	router, err := newRouter(cfg, budget.Spend, logger)
	if err != nil {
		return err
	}
	// BE-11's bot driver picks one per room with prompts.Pick; parsed now so a bad PROMPT_WEIGHTS fails at startup.
	promptWeights, err := prompts.ParseWeights(cfg.PromptWeights)
	if err != nil {
		return fmt.Errorf("config: %s: %w", config.KeyPromptWeights, err)
	}
	for _, w := range promptWeights {
		logger.Info("partner prompt", "version", w.ID.String(), "weight", w.Weight)
	}

	srv := newServer(cfg, logger)
	srv.trace = tracker.Middleware
	// Runs last of all, after the other flush hooks, so their errors are sent too.
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), sentryFlushTimeout)
		defer cancel()
		_ = tracker.Flush(ctx)
	}()
	monitor, err := obs.NewBrowserMonitor(obs.BrowserMonitorOptions{DSN: cfg.SentryFrontendDSN,
		Environment: cfg.SentryEnvironment, Release: release, TracesSampleRate: cfg.SentryTracesSampleRate, Logger: logger})
	if err != nil {
		return fmt.Errorf("config: %s: %w", config.KeySentryFrontendDSN, err)
	}
	srv.handleUntraced("GET /api/monitor", monitor)  // the browser's Sentry settings, 404 when off
	srv.handleUntraced("POST /api/monitor", monitor) // its same-origin tunnel to Sentry

	filter, err := moderation.New(moderation.Options{}) // BE-16: every message, the bot's too, before relay
	if err != nil {
		return err
	}

	// Anonymous round outcomes (BE-14): rooms record, the writer batches into SQLite on its own goroutine.
	var outcomes session.Recorder // nil with ANALYTICS_DB=off: nothing is recorded
	var writer *analytics.Writer
	var db *analytics.DB // nil with ANALYTICS_DB=off: /api/stats answers with zero counts
	if cfg.AnalyticsDB != "" {
		db, err = analytics.Open(ctx, cfg.AnalyticsDB)
		if err != nil {
			return err
		}
		defer db.Close()
		writer = analytics.NewWriter(db, analytics.WriterOptions{Logger: logger})
		go writer.Run()
		defer writer.Close(context.Background()) // an early return still stops it; after the flush hook it's a no-op
		outcomes = writer
	}
	stats := analytics.NewStats(db, analytics.StatsOptions{Logger: logger}) // BE-15: 30 s cache, single-flight refresh
	defer stats.Wait()                                                      // before db.Close: no query left running
	srv.handleTimed("GET /api/stats", stats)

	// Reported conversations (BE-18): encrypted on their own goroutine, purged after 14 days.
	var reports session.ReportSink // nil without REPORTS_PUBLIC_KEY: reports block but keep nothing
	var reportStore *moderation.ReportStore
	if cfg.ReportsPublicKey != "" {
		reportStore, err = moderation.NewReportStore(db.WriteConn(), moderation.ReportStoreOptions{
			Recipient: cfg.ReportsPublicKey, Logger: logger})
		if err != nil {
			return fmt.Errorf("config: %s: %w", config.KeyReportsPublicKey, err)
		}
		go reportStore.Run()
		defer reportStore.Close(context.Background())
		reports = reportStore
	} else {
		logger.Warn("REPORTS_PUBLIC_KEY is not set: reports block the reported player but keep no conversation")
	}

	bots := bot.NewFactory(bot.FactoryOptions{Router: router, Memory: persona.NewMemory(personaMemory),
		Prompt: promptPicker(promptWeights),
		Pacing: bot.Pacing{TypingSpeed: cfg.BotTypingSpeed, ThinkMin: cfg.BotThinkMin, ThinkMax: cfg.BotThinkMax,
			MinReply: cfg.BotMinReply}})

	// Lobby → matchmaker → rooms (BE-04, BE-05). The lobby is the matchmaker's sink and the matchmaker is the lobby's
	// queue, so one is built first and handed the other.
	limits := ratelimit.NewLimits(ratelimit.LimitsOptions{RoundsPerHour: cfg.RoundsPerHour}) // BE-17, RAM only
	lobby := session.NewLobby(session.Options{
		Limiter:   limits,
		Blocker:   limits,
		Reports:   reports,
		Logger:    logger,
		Moderator: filter,
		Outcomes:  outcomes,
		// reveal_result's globalAccuracy: the cached value, never a query on a room goroutine.
		GlobalAccuracy: stats.GlobalAccuracy,
		AIRooms:        budget,
		// BE-11: the LLM driver plays every AI round through the router (fake providers unless AI_PROVIDER=live).
		// The persona memory belongs to the matchmaker goroutine, which is where NewBot runs.
		NewBot: bots.New,
	})
	mm := matchmaker.New(matchmaker.Config{TargetShare: cfg.AITargetShare}, lobby)
	lobby.UseQueue(mm)
	mmCtx, stopMM := context.WithCancel(context.Background()) // outlives SIGTERM: queued players still get outcomes
	defer stopMM()
	go mm.Run(mmCtx)
	go steerShare(mmCtx, budget, mm.SetTargetShare, cfg.AITargetShare, shareEvery, logger)

	hasher := ratelimit.NewIPHasher() // fresh salt per process; hashes are never stored
	sockets := ws.NewHandler(ws.Options{
		MaxConns:       cfg.MaxConcurrentUsers,
		MaxConnsPerIP:  cfg.MaxConnsPerIP,
		AllowedOrigins: cfg.AllowedOrigins,
		ClientIP:       ratelimit.NewClientIP(cfg.TrustedProxies).From,
		HashIP:         hasher.Hash,
		Lobby:          lobby,
		Logger:         logger,
	})
	srv.handle("GET /ws", sockets)
	srv.onStopAdmitting("ws", sockets.StopAdmitting)
	srv.onStopAdmitting("matchmaker", mm.StopAdmitting) // new find_session → server.busy
	srv.onStopAdmitting("rooms", lobby.StopAdmitting)   // no new rooms; late pairs get server.busy
	srv.onDrain("rooms", lobby.Wait)                    // running rounds finish, up to SHUTDOWN_GRACE
	srv.onFlush("ws", sockets.Close)                    // after the rooms drained: close what's left with 1001
	srv.onFlush("rooms", lobby.Stop)
	srv.onFlush("matchmaker", func(context.Context) error { stopMM(); return nil })

	// The owner's private stats page (BE-27). Without OWNER_TOKEN, or without its cookie, /api/owner answers like any
	// unknown path. Registered for every method, so the mux never answers 405, and untimed, untraced, so its 404 is
	// byte for byte the mux's own and its token path never reaches Sentry.
	if cfg.OwnerToken != "" {
		opts := owner.Options{Token: cfg.OwnerToken, Location: cfg.OwnerLocation, Logger: logger,
			Live: func() owner.Live {
				return owner.Live{Online: int(sockets.Open()), Waiting: int(mm.Stats().QueueLen), Rooms: int(lobby.RoomsOpen())}
			}}
		if db != nil {
			opts.Counts = db
		}
		page := owner.New(opts)
		srv.handle(owner.PagePath, page)
		srv.handle(owner.PagePath+"/", page)
	}

	// Metrics (BE-19). Each feature registers its own numbers here as it lands, from its Stats() or counters:
	//   ws: humai_connections_open, humai_rejected_messages_total{code}   matchmaker: humai_queue_length,
	//   humai_rounds_total{partner}, humai_ai_share_real   rooms: humai_rooms_open   budget: humai_ai_spend_usd_today and the rest in budget.go
	//   analytics: humai_analytics_dropped_total
	metrics := obs.NewRegistry()
	obs.RegisterRuntime(metrics, time.Now())
	metrics.GaugeFunc("humai_connections_open", "Open game WebSockets.", func() float64 { return float64(sockets.Open()) })
	metrics.GaugeFunc("humai_draining", "1 while the server is shutting down.", func() float64 {
		if srv.draining.Load() {
			return 1
		}
		return 0
	})
	metrics.GaugeFunc("humai_rooms_open", "Running rounds, human and AI.", func() float64 { return float64(lobby.RoomsOpen()) })
	metrics.GaugeFunc("humai_queue_length", "Players waiting for a partner.", func() float64 {
		return float64(mm.Stats().QueueLen)
	})
	metrics.CounterVecFunc("humai_rounds_total", "Player-rounds by partner kind.", "partner", func() map[string]float64 {
		st := mm.Stats()
		return map[string]float64{"human": float64(st.HumanRounds), "ai": float64(st.AIRounds)}
	})
	metrics.GaugeFunc("humai_ai_share_real", "Real share of player-rounds with an AI partner (D1).", func() float64 {
		return mm.Stats().RealAIShare
	})
	registerAIMetrics(metrics, router)
	registerBudgetMetrics(metrics, budget)
	metrics.GaugeFunc("humai_ratelimit_tracked", "Client IP hashes with a round limit in use.", func() float64 {
		tracked, _ := limits.Counts()
		return float64(tracked)
	})
	metrics.GaugeFunc("humai_ratelimit_blocked", "Client IP hashes on the temporary block list.", func() float64 {
		_, blocked := limits.Counts()
		return float64(blocked)
	})
	metrics.CounterVecFunc("humai_moderation_blocked_total", "Chat messages blocked by the moderation filter, by rule.",
		"rule", func() map[string]float64 {
			out := map[string]float64{}
			for r, n := range filter.Blocked() {
				out[string(r)] = float64(n)
			}
			return out
		})
	if reportStore != nil {
		srv.onFlush("reports", reportStore.Close) // after the rooms stopped, like analytics
		metrics.CounterVecFunc("humai_reports_total", "Reports by what happened to them.", "result",
			func() map[string]float64 {
				st := reportStore.Stats()
				return map[string]float64{"stored": float64(st.Stored), "dropped": float64(st.Dropped),
					"failed": float64(st.Failed), "purged": float64(st.Purged)}
			})
	}
	if writer != nil {
		srv.onFlush("analytics", writer.Close) // after the rooms stopped: nothing records after this
		metrics.CounterFunc("humai_analytics_dropped_total", "Round outcomes dropped because the buffer was full.",
			func() float64 { return float64(writer.Stats().Dropped) })
		metrics.CounterFunc("humai_analytics_written_total", "Round outcomes written to SQLite.",
			func() float64 { return float64(writer.Stats().Written) })
		metrics.CounterFunc("humai_analytics_write_errors_total", "Round outcomes lost to a failed insert.",
			func() float64 { return float64(writer.Stats().Failed) })
	}

	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", cfg.HTTPAddr, err)
	}
	if cfg.MetricsAddr != "" { // after the public listener, so a failed listen leaves nothing running
		stopAdmin, err := serveAdmin(cfg.MetricsAddr, metrics, logger)
		if err != nil {
			ln.Close()
			return err
		}
		// Registered after every other flush hook (they're added above), so /metrics watches the whole drain.
		srv.onFlush("admin", stopAdmin)
	}
	logger.Info("server starting", "config", cfg, "addr", ln.Addr().String())
	return srv.serve(ctx, ln)
}
