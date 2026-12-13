package main

import (
	"context"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"slices"
	"sync"
	"time"
)

// run starts the clients, ramps them, triggers the reconnect storm if asked, stops them, waits for the server to
// settle and returns the report. Progress goes to progress.
func run(ctx context.Context, cfg config, progress io.Writer) (*report, error) {
	st := newStats()
	relay := newRelayTracker(st)

	var sc *scraper
	if cfg.metricsURL != "" {
		sc = newScraper(cfg.metricsURL)
		if _, err := sc.scrape(ctx); err != nil {
			return nil, fmt.Errorf("baseline scrape of %s: %w (start the server with METRICS_ADDR, or pass -metrics '')", cfg.metricsURL, err)
		}
		pctx, stopPoll := context.WithCancel(ctx)
		defer stopPoll()
		go sc.poll(pctx, cfg.scrapeEvery)
	}

	start := time.Now()
	cctx, stopClients := context.WithCancel(ctx)
	defer stopClients()
	clients := make([]*client, cfg.n)
	var wg sync.WaitGroup
	launched := make(chan struct{})
	go func() { // ramp: client i starts at i/n of the ramp
		defer close(launched)
		for i := range clients {
			sleep(cctx, time.Until(start.Add(time.Duration(float64(cfg.ramp)*float64(i)/float64(cfg.n)))))
			if cctx.Err() != nil {
				return
			}
			c := newClient(i, cfg.url, cfg.spoofIPs, cfg.beh, st, relay, cfg.seed)
			clients[i] = c
			wg.Go(func() { c.run(cctx) })
		}
	}()

	end := start.Add(cfg.ramp + cfg.hold)
	tick := time.NewTicker(cfg.progress)
	defer tick.Stop()
	var dropTimer <-chan time.Time
	if cfg.dropAt > 0 && cfg.dropShare > 0 {
		dropTimer = time.After(cfg.dropAt)
	}
	stopAt := time.After(time.Until(end))
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case <-stopAt:
			break loop
		case <-dropTimer:
			<-launched // the drop is after the ramp in every preset; never race the launcher for clients[]
			dropped := drop(clients, cfg.dropShare, cfg.seed)
			fmt.Fprintf(progress, "%s  reconnect storm: dropped %d sockets at once\n", since(start), dropped)
		case <-tick.C:
			fmt.Fprintln(progress, progressLine(start, st, relay))
		}
	}
	stopClients()
	<-launched
	wg.Wait()
	ran := time.Since(start)
	fmt.Fprintf(progress, "%s  clients stopped; waiting up to %s for the server to settle\n", since(start), cfg.settle)

	rep := buildReport(cfg, st, ran)
	if sc != nil {
		settle(ctx, sc, cfg.settle)
		rep.Server = serverReport(sc, cfg)
	}
	rep.evaluate(cfg)
	return rep, nil
}

// drop asks share of the clients to drop their socket abruptly. They reconnect at once and resume.
func drop(clients []*client, share float64, seed uint64) int {
	rng := rand.New(rand.NewPCG(seed, 0xd809))
	var n int
	for _, i := range rng.Perm(len(clients))[:int(share*float64(len(clients)))] {
		if c := clients[i]; c != nil {
			select {
			case c.drop <- struct{}{}:
				n++
			default:
			}
		}
	}
	return n
}

// settle waits until the server's goroutines are back near the baseline, its sockets are closed, or the time is up.
// Rounds that lost both players end after the resume grace; rounds with a bot run out their clock.
func settle(ctx context.Context, sc *scraper, limit time.Duration) {
	first, _, _, _ := sc.results()
	base := first["go_goroutines"]
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		m, err := sc.scrape(ctx)
		if err == nil && m["humai_connections_open"] == 0 && m["go_goroutines"] <= base+goroutineSlack(base) {
			return
		}
		sleep(ctx, 2*time.Second)
	}
}

// goroutineSlack is how far above the baseline the goroutine count may end: idle HTTP keep-alives and timers.
func goroutineSlack(base float64) float64 { return max(20, base*0.05) }

func since(start time.Time) string { return fmt.Sprintf("t=%5.0fs", time.Since(start).Seconds()) }

func progressLine(start time.Time, st *stats, relay *relayTracker) string {
	errs, rej, lat := st.snapshot()
	return fmt.Sprintf("%s  open=%d searching=%d playing=%d rounds=%d (ai %d) sent=%d relay p99=%s errors=%d rejected=%d pending=%d",
		since(start), st.open.Load(), st.searching.Load(), st.inRound.Load(), st.humanRounds.Load()+st.aiRounds.Load(),
		st.aiRounds.Load(), st.sent.Load(), lat.P99.Round(time.Millisecond), total(errs), total(rej), relay.pending())
}

func total(m map[string]int64) int64 {
	var t int64
	for _, v := range m {
		t += v
	}
	return t
}

// report is the run's result, printed as text and optionally written as JSON.
type report struct {
	Scenario   string  `json:"scenario"`
	Clients    int     `json:"clients"`
	RanSeconds float64 `json:"ranSeconds"`

	Dials            int64 `json:"dials"`
	DialFailures     int64 `json:"dialFailures"`
	UnexpectedCloses int64 `json:"unexpectedCloses"`
	QueueTimeouts    int64 `json:"queueTimeouts"`

	HumanRounds int64   `json:"humanRounds"` // player-rounds that ended in a reveal, by partner
	AIRounds    int64   `json:"aiRounds"`
	AIShare     float64 `json:"aiShare"`
	Sent        int64   `json:"sent"`
	Received    int64   `json:"received"`
	EarlyVotes  int64   `json:"earlyVotes"`
	Leaves      int64   `json:"leaves"`
	Guesses     int64   `json:"guesses"`

	Drops          int64 `json:"drops"`
	ResumesOK      int64 `json:"resumesOk"`
	ResumesExpired int64 `json:"resumesExpired"`

	Relay    latencyMS        `json:"relayMs"`
	Errors   map[string]int64 `json:"errors"`
	Rejected map[string]int64 `json:"rejected"`
	Server   *server          `json:"server,omitempty"`
	Checks   []check          `json:"checks"`
	Pass     bool             `json:"pass"`
}

type latencyMS struct {
	N   int     `json:"n"`
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	P99 float64 `json:"p99"`
	Max float64 `json:"max"`
}

func toMS(l latency) latencyMS {
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	return latencyMS{N: l.N, P50: ms(l.P50), P95: ms(l.P95), P99: ms(l.P99), Max: ms(l.Max)}
}

// server is what /metrics showed: before the run, the peak during it, and after the settle.
type server struct {
	GoroutinesBefore    float64            `json:"goroutinesBefore"`
	GoroutinesPeak      float64            `json:"goroutinesPeak"`
	GoroutinesAfter     float64            `json:"goroutinesAfter"`
	MemoryPeakBytes     float64            `json:"memoryPeakBytes"` // go_memory_total_bytes; check RSS on the host too
	ConnectionsPeak     float64            `json:"connectionsPeak"`
	ConnectionsAfter    float64            `json:"connectionsAfter"`
	RoomsPeak           float64            `json:"roomsPeak"`
	AIRoomsPeak         float64            `json:"aiRoomsPeak"`
	QueuePeak           float64            `json:"queuePeak"`
	RealAIShare         float64            `json:"realAiShare"`
	LLMCalls            float64            `json:"llmCalls"`
	LLMFailures         float64            `json:"llmFailures"`
	LLMFailovers        float64            `json:"llmFailovers"`
	BreakerOpenPeak     map[string]float64 `json:"breakerOpenPeak"`
	AISpendUSD          float64            `json:"aiSpendUsd"`
	BudgetExhaustedPeak float64            `json:"budgetExhaustedPeak"`
	ModerationBlocked   float64            `json:"moderationBlocked"`
	ScrapeFailures      int                `json:"scrapeFailures"`
}

type check struct {
	Name   string `json:"name"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail"`
}

func buildReport(cfg config, st *stats, ran time.Duration) *report {
	errs, rej, lat := st.snapshot()
	r := &report{Scenario: cfg.scenario, Clients: cfg.n, RanSeconds: ran.Round(time.Second).Seconds(),
		Dials: st.dials.Load(), DialFailures: st.dialFailures.Load(), UnexpectedCloses: st.unexpectedCloses.Load(),
		QueueTimeouts: st.queueTimeouts.Load(), HumanRounds: st.humanRounds.Load(), AIRounds: st.aiRounds.Load(),
		Sent: st.sent.Load(), Received: st.received.Load(), EarlyVotes: st.earlyVotes.Load(), Leaves: st.leaves.Load(),
		Guesses: st.guesses.Load(), Drops: st.drops.Load(), ResumesOK: st.resumesOK.Load(),
		ResumesExpired: st.resumesExpired.Load(), Relay: toMS(lat), Errors: errs, Rejected: rej}
	if n := r.HumanRounds + r.AIRounds; n > 0 {
		r.AIShare = float64(r.AIRounds) / float64(n)
	}
	return r
}

func serverReport(sc *scraper, cfg config) *server {
	first, last, peak, failures := sc.results()
	delta := func(name string) float64 { return last.sum(name) - first.sum(name) }
	s := &server{
		GoroutinesBefore: first["go_goroutines"], GoroutinesPeak: peak["go_goroutines"],
		GoroutinesAfter: last["go_goroutines"], MemoryPeakBytes: peak["go_memory_total_bytes"],
		ConnectionsPeak: peak["humai_connections_open"], ConnectionsAfter: last["humai_connections_open"],
		RoomsPeak: peak["humai_rooms_open"], AIRoomsPeak: peak["humai_ai_rooms_open"], QueuePeak: peak["humai_queue_length"],
		RealAIShare: last["humai_ai_share_real"], LLMCalls: delta("humai_llm_calls_total"),
		LLMFailures: delta("humai_llm_failures_total"), LLMFailovers: delta("humai_llm_failovers_total"),
		BreakerOpenPeak: peak.with("humai_llm_breaker_open"), AISpendUSD: delta("humai_llm_cost_usd_total"),
		BudgetExhaustedPeak: peak["humai_ai_budget_exhausted"], ModerationBlocked: delta("humai_moderation_blocked_total"),
		ScrapeFailures: failures,
	}
	return s
}

// evaluate applies the pass criteria of plan §7.2 that a client can see, plus the server's numbers when scraped.
func (r *report) evaluate(cfg config) {
	add := func(name string, pass bool, format string, args ...any) {
		r.Checks = append(r.Checks, check{Name: name, Pass: pass, Detail: fmt.Sprintf(format, args...)})
	}
	add("rounds played", r.HumanRounds+r.AIRounds > 0, "%d human, %d AI", r.HumanRounds, r.AIRounds)
	if r.Relay.N > 0 || r.HumanRounds > 0 {
		add("relay p99", r.Relay.N > 0 && r.Relay.P99 < float64(cfg.maxP99.Microseconds())/1000,
			"%.1f ms over %d messages (pass under %s)", r.Relay.P99, r.Relay.N, cfg.maxP99)
	}
	add("no server.busy", r.Errors["server.busy"] == 0, "%d", r.Errors["server.busy"])
	add("no rate.limited", r.Errors["rate.limited"] == 0,
		"%d (if not 0: is this host in the server's TRUSTED_PROXIES?)", r.Errors["rate.limited"])
	add("no rejected messages", total(r.Rejected) == 0, "%v", r.Rejected)
	add("connections", r.DialFailures == 0, "%d dials, %d failed", r.Dials, r.DialFailures)
	if r.Drops > 0 {
		resumed := r.ResumesOK + r.ResumesExpired
		add("resume after the storm", r.ResumesOK > 0 && float64(r.ResumesExpired) <= 0.05*float64(max(1, resumed)),
			"%d dropped, %d resumed, %d expired", r.Drops, r.ResumesOK, r.ResumesExpired)
	}
	s := r.Server
	if s == nil {
		r.Pass = !slices.ContainsFunc(r.Checks, func(c check) bool { return !c.Pass })
		return
	}
	add("memory under GOMEMLIMIT", s.MemoryPeakBytes < float64(cfg.memLimit),
		"peak %.0f MiB, limit %d MiB (go_memory_total_bytes; check RSS on the host too)", s.MemoryPeakBytes/(1<<20), cfg.memLimit>>20)
	add("goroutines back to baseline", s.GoroutinesAfter <= s.GoroutinesBefore+goroutineSlack(s.GoroutinesBefore),
		"before %.0f, peak %.0f, after %.0f", s.GoroutinesBefore, s.GoroutinesPeak, s.GoroutinesAfter)
	add("sockets closed after the run", s.ConnectionsAfter == 0, "%.0f open", s.ConnectionsAfter)
	add("metrics scraped", s.ScrapeFailures == 0, "%d failed scrapes", s.ScrapeFailures)
	if cfg.scenario == "failing" {
		key := `humai_llm_breaker_open{model="` + cfg.failingModel + `"}`
		_, seen := s.BreakerOpenPeak[key]
		add("breaker opened for the failing model", s.BreakerOpenPeak[key] == 1, "%s peak %v (series seen: %v)",
			cfg.failingModel, s.BreakerOpenPeak[key], seen)
		add("failover kept AI rounds going", s.LLMFailovers > 0 && r.AIRounds > 0,
			"%.0f failovers, %d AI rounds", s.LLMFailovers, r.AIRounds)
	}
	r.Pass = !slices.ContainsFunc(r.Checks, func(c check) bool { return !c.Pass })
}

func (r *report) print(w io.Writer) {
	fmt.Fprintf(w, "loadgen %s: %d clients, ran %.0fs\n", r.Scenario, r.Clients, r.RanSeconds)
	fmt.Fprintf(w, "  rounds   %d human, %d AI (AI share %.2f); %d early votes, %d skips, %d guesses\n",
		r.HumanRounds, r.AIRounds, r.AIShare, r.EarlyVotes, r.Leaves, r.Guesses)
	fmt.Fprintf(w, "  messages %d sent, %d received\n", r.Sent, r.Received)
	fmt.Fprintf(w, "  relay    p50 %.1f ms, p95 %.1f ms, p99 %.1f ms, max %.1f ms over %d human↔human messages\n",
		r.Relay.P50, r.Relay.P95, r.Relay.P99, r.Relay.Max, r.Relay.N)
	fmt.Fprintf(w, "  sockets  %d dials, %d failed, %d closed by the server, %d queue timeouts\n",
		r.Dials, r.DialFailures, r.UnexpectedCloses, r.QueueTimeouts)
	if r.Drops > 0 {
		fmt.Fprintf(w, "  storm    %d dropped, %d resumed, %d expired\n", r.Drops, r.ResumesOK, r.ResumesExpired)
	}
	fmt.Fprintf(w, "  errors   %s\n  rejected %s\n", sorted(r.Errors), sorted(r.Rejected))
	if s := r.Server; s != nil {
		fmt.Fprintf(w, "  server   goroutines %.0f → peak %.0f → %.0f; Go memory peak %.0f MiB; sockets peak %.0f; rooms peak %.0f (AI %.0f); queue peak %.0f\n",
			s.GoroutinesBefore, s.GoroutinesPeak, s.GoroutinesAfter, s.MemoryPeakBytes/(1<<20), s.ConnectionsPeak,
			s.RoomsPeak, s.AIRoomsPeak, s.QueuePeak)
		fmt.Fprintf(w, "  models   %.0f calls, %.0f failures, %.0f failovers, $%.4f fake spend, budget exhausted peak %.0f, breakers %s\n",
			s.LLMCalls, s.LLMFailures, s.LLMFailovers, s.AISpendUSD, s.BudgetExhaustedPeak, sortedF(s.BreakerOpenPeak))
	}
	for _, c := range r.Checks {
		mark := "PASS"
		if !c.Pass {
			mark = "FAIL"
		}
		fmt.Fprintf(w, "  %s  %s: %s\n", mark, c.Name, c.Detail)
	}
}

func sorted(m map[string]int64) string {
	if len(m) == 0 {
		return "none"
	}
	var out string
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out += fmt.Sprintf("%s=%d ", k, m[k])
	}
	return out
}

func sortedF(m map[string]float64) string {
	if len(m) == 0 {
		return "none"
	}
	var out string
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out += fmt.Sprintf("%s=%.0f ", k, m[k])
	}
	return out
}
