// Command loadgen is the load generator for the OPS-05 load test (plan §7.2, BE-20). It runs N synthetic players
// against a running server: each one connects, confirms its age, queues, chats with human-like reading and typing
// times, sometimes votes early or skips, votes, and then queues again or comes back on a new socket. It measures
// human↔human relay latency (p50/p95/p99), counts errors and rejections, scrapes the server's /metrics during the
// run, and checks the pass criteria of plan §7.2. It exits 1 when a check fails.
//
// Scenarios (plan §7.2), each a preset that flags can override:
//
//	-scenario ramp      12,000 clients in 60 s, then hold 60 s          (a viral spike)
//	-scenario steady    6,000 clients for 10 minutes; the server's AI_TARGET_SHARE gives the 50% AI rooms
//	-scenario storm     steady 6,000, and 2 minutes in, 30% of the sockets drop at once and resume
//	-scenario failing   steady 6,000 against a server started with AI_FAKE_FAIL=<model-id>=1: the breaker opens
//	                    and failover keeps the AI rounds going
//
// Start the server with AI_PROVIDER=fake (the M0 latency distribution) and TRUSTED_PROXIES set to the load
// generator's address: each client then sends its own X-Forwarded-For address, so per-IP limits apply per client.
// docs/loadtest.md has the commands and what each check means.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	cfg, err := parseFlags(os.Args[1:], os.Stderr)
	if err != nil {
		if err == flag.ErrHelp {
			os.Exit(0)
		}
		fmt.Fprintln(os.Stderr, "loadgen:", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	rep, err := run(ctx, cfg, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "loadgen:", err)
		os.Exit(2)
	}
	rep.print(os.Stdout)
	if cfg.jsonPath != "" {
		b, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(cfg.jsonPath, append(b, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "loadgen:", err)
			os.Exit(2)
		}
	}
	if !rep.Pass {
		os.Exit(1)
	}
}

// config is one run.
type config struct {
	url, metricsURL string
	scenario        string
	n               int
	ramp, hold      time.Duration
	settle          time.Duration // after the clients stop: how long goroutines get to return to the baseline
	dropAt          time.Duration // reconnect storm: when, from the start (0: no storm)
	dropShare       float64
	failingModel    string // failing scenario: the model id whose breaker must open
	spoofIPs        bool
	seed            uint64
	memLimit        int64         // bytes; the server's GOMEMLIMIT
	maxP99          time.Duration // relay p99 pass mark
	progress        time.Duration
	scrapeEvery     time.Duration
	jsonPath        string
	beh             behaviour
}

// preset fills a scenario's values. Flags the user set win over it.
func preset(name string) (config, error) {
	c := config{dropShare: 0.3}
	switch name {
	case "ramp":
		c.n, c.ramp, c.hold = 12_000, 60*time.Second, 60*time.Second
	case "steady", "failing":
		c.n, c.ramp, c.hold = 6_000, 60*time.Second, 10*time.Minute
	case "storm":
		c.n, c.ramp, c.hold, c.dropAt = 6_000, 60*time.Second, 5*time.Minute, 3*time.Minute
	case "custom":
		c.n, c.ramp, c.hold = 100, 10*time.Second, 3*time.Minute
	default:
		return c, fmt.Errorf("unknown scenario %q (ramp, steady, storm, failing, custom)", name)
	}
	c.scenario = name
	return c, nil
}

func parseFlags(args []string, errOut io.Writer) (config, error) {
	fs := flag.NewFlagSet("loadgen", flag.ContinueOnError)
	fs.SetOutput(errOut)
	scenario := fs.String("scenario", "custom", "ramp, steady, storm, failing or custom")
	url := fs.String("url", "ws://127.0.0.1:8080/ws", "game WebSocket URL")
	metricsURL := fs.String("metrics", "http://127.0.0.1:9090/metrics", "server /metrics URL; empty skips the server checks")
	n := fs.Int("n", 0, "clients (default: the scenario's)")
	ramp := fs.Duration("ramp", 0, "time to start all clients (default: the scenario's)")
	hold := fs.Duration("hold", 0, "how long to run after the ramp (default: the scenario's)")
	settle := fs.Duration("settle", 3*time.Minute, "after the clients stop, how long the server gets to return to its baseline goroutines (rounds left alone finish first)")
	dropAt := fs.Duration("drop-at", 0, "reconnect storm: when to drop sockets, from the start (default: the scenario's)")
	dropShare := fs.Float64("drop-share", 0.3, "reconnect storm: share of clients whose socket drops at once")
	failing := fs.String("failing-model", "", "failing scenario: the model id given to AI_FAKE_FAIL; its breaker must open")
	spoof := fs.Bool("spoof-ips", true, "send a distinct X-Forwarded-For per client (the server must trust this host in TRUSTED_PROXIES)")
	seed := fs.Uint64("seed", 1, "random seed")
	memLimit := fs.Int64("memlimit", 5600<<20, "the server's GOMEMLIMIT in bytes: peak Go memory must stay under it")
	maxP99 := fs.Duration("max-p99", 100*time.Millisecond, "relay p99 pass mark")
	progress := fs.Duration("progress", 10*time.Second, "progress line interval on stderr")
	jsonPath := fs.String("json", "", "also write the report as JSON to this file")
	pace := fs.Float64("pace", 1, "multiplies every think, read and typing time (below 1 chats faster than a person)")
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	if fs.NArg() > 0 {
		return config{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	c, err := preset(*scenario)
	if err != nil {
		return c, err
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if set["n"] {
		c.n = *n
	}
	if set["ramp"] {
		c.ramp = *ramp
	}
	if set["hold"] {
		c.hold = *hold
	}
	if set["drop-at"] {
		c.dropAt = *dropAt
	}
	c.url, c.metricsURL, c.settle, c.dropShare, c.failingModel = *url, *metricsURL, *settle, *dropShare, *failing
	c.spoofIPs, c.seed, c.memLimit, c.maxP99, c.progress, c.jsonPath = *spoof, *seed, *memLimit, *maxP99, *progress, *jsonPath
	c.scrapeEvery = 5 * time.Second
	c.beh = defaultBehaviour()
	c.beh.pace = *pace
	switch {
	case c.n < 1:
		return c, fmt.Errorf("-n must be at least 1")
	case c.ramp < 0 || c.hold <= 0:
		return c, fmt.Errorf("-ramp must be >= 0 and -hold > 0")
	case c.dropShare < 0 || c.dropShare > 1:
		return c, fmt.Errorf("-drop-share must be from 0 to 1")
	case *pace <= 0:
		return c, fmt.Errorf("-pace must be > 0")
	case c.scenario == "failing" && c.failingModel == "":
		return c, fmt.Errorf("-scenario failing needs -failing-model (the id in the server's AI_FAKE_FAIL)")
	case !strings.HasPrefix(c.url, "ws://") && !strings.HasPrefix(c.url, "wss://"):
		return c, fmt.Errorf("-url must be ws:// or wss://")
	}
	return c, nil
}
