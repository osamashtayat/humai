// Package config turns the process environment into a typed, validated Config.
//
// Load fails at startup with an error that names the offending key, so a bad deploy stops before it serves anyone.
// Every key read here is listed in .env.example with an empty value; an empty or unset key takes its default.
// Error messages never contain the value of a secret.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// AIProvider selects the model backend. Fake is the default so a fresh checkout never spends money.
type AIProvider string

const (
	AIProviderFake AIProvider = "fake"
	AIProviderLive AIProvider = "live"
)

// Environment keys. Keep .env.example in step with this list (a test checks it).
const (
	KeyHTTPAddr         = "HTTP_ADDR"
	KeyLogLevel         = "LOG_LEVEL"
	KeyShutdownGrace    = "SHUTDOWN_GRACE"
	KeyAIProvider       = "AI_PROVIDER"
	KeyAnthropicAPIKey  = "ANTHROPIC_API_KEY"
	KeyOpenRouterAPIKey = "OPENROUTER_API_KEY"

	// WebSocket transport and admission (BE-03).
	KeyMaxConcurrentUsers = "MAX_CONCURRENT_USERS"
	KeyMaxConnsPerIP      = "MAX_CONNS_PER_IP"
	KeyTrustedProxies     = "TRUSTED_PROXIES"
	KeyAllowedOrigins     = "ALLOWED_ORIGINS"
	// Per-client limits (BE-17).
	KeyRoundsPerHour = "ROUNDS_PER_HOUR"
	// Matchmaker (BE-04).
	KeyAITargetShare        = "AI_TARGET_SHARE"
	KeyAIModels             = "AI_MODELS"
	KeyPromptWeights        = "PROMPT_WEIGHTS" // BE-13
	KeyAIDailyBudgetUSD     = "AI_DAILY_BUDGET_USD"
	KeyAIMaxConcurrentRooms = "AI_MAX_CONCURRENT_ROOMS"
	KeyAIFakeFail           = "AI_FAKE_FAIL"
	// Bot reply pace (BE-26).
	KeyBotTypingSpeed = "BOT_TYPING_SPEED"
	KeyBotThinkTime   = "BOT_THINK_TIME"
	KeyBotMinReply    = "BOT_MIN_REPLY"
	// Metrics and profiling (BE-19).
	KeyMetricsAddr = "METRICS_ADDR"
	// Analytics (BE-14).
	KeyAnalyticsDB = "ANALYTICS_DB"
	// Reported conversations (BE-18).
	KeyReportsPublicKey = "REPORTS_PUBLIC_KEY"
	// The owner's private stats page (BE-27).
	KeyOwnerToken    = "OWNER_TOKEN"
	KeyOwnerTimezone = "OWNER_TIMEZONE"

	KeySentryDSN              = "SENTRY_DSN"          // OPS-12
	KeySentryFrontendDSN      = "SENTRY_FRONTEND_DSN" // OPS-12
	KeySentryEnvironment      = "SENTRY_ENVIRONMENT"
	KeySentryTracesSampleRate = "SENTRY_TRACES_SAMPLE_RATE"
)

// Keys lists every key Load reads, in .env.example order.
//
//archcheck:allow package-state: read-only list of keys, written once here and read by tests
var Keys = []string{
	KeyHTTPAddr, KeyLogLevel, KeyShutdownGrace, KeyAIProvider, KeyAnthropicAPIKey, KeyOpenRouterAPIKey,
	KeyMaxConcurrentUsers, KeyMaxConnsPerIP, KeyTrustedProxies, KeyAllowedOrigins, KeyRoundsPerHour,
	KeyAITargetShare, KeyAIModels, KeyPromptWeights, KeyAIDailyBudgetUSD, KeyAIMaxConcurrentRooms, KeyAIFakeFail,
	KeyBotTypingSpeed, KeyBotThinkTime, KeyBotMinReply,
	KeyMetricsAddr,
	KeyAnalyticsDB,
	KeyReportsPublicKey,
	KeyOwnerToken, KeyOwnerTimezone,
	KeySentryDSN, KeySentryFrontendDSN, KeySentryEnvironment, KeySentryTracesSampleRate,
}

// Defaults.
const (
	DefaultHTTPAddr      = ":8080"
	DefaultShutdownGrace = 150 * time.Second // plan §3.5: running rooms get up to 150 s to finish

	DefaultMaxConcurrentUsers = 12000            // plan §0.1: the launch target for one VPS
	DefaultMaxConnsPerIP      = 3                // plan §5.2
	DefaultRoundsPerHour      = 30               // plan §5.2: rounds one client IP hash may start per hour
	DefaultAITargetShare      = 0.5              // D1: a real 50% mix
	DefaultAIDailyBudgetUSD   = 20.0             // D8
	DefaultAIMaxRooms         = 6000             // plan §0.1: provider rate limits, not memory; OPS-05 sets it
	DefaultMetricsAddr        = "127.0.0.1:9090" // loopback: /metrics and pprof never face the internet by default
	DefaultAnalyticsDB        = "humai.db"       // relative to the working directory; OPS-04 points it at the data volume
	DefaultSentryEnvironment  = "development"    // production sets SENTRY_ENVIRONMENT=production (deploy/humai.env.example)
	MinOwnerTokenLen          = 32               // OWNER_TOKEN: long enough that guessing it is hopeless
	DefaultSentryTracesRate   = 0.1              // share of plain HTTP requests and page loads traced (OPS-12)
)

// Config is the validated server configuration.
type Config struct {
	HTTPAddr      string
	LogLevel      slog.Level
	ShutdownGrace time.Duration
	AIProvider    AIProvider

	AnthropicAPIKey  string
	OpenRouterAPIKey string

	// MaxConcurrentUsers caps open WebSockets; over it a connection gets an in-band server.busy (plan §5.2).
	MaxConcurrentUsers int
	// MaxConnsPerIP caps open WebSockets per client IP hash.
	MaxConnsPerIP int
	// RoundsPerHour caps find_session per client IP hash; skipped rounds count too (BE-17).
	RoundsPerHour int
	// TrustedProxies are the ranges whose X-Forwarded-For is believed. Empty: none, the TCP peer is the client.
	TrustedProxies []netip.Prefix
	// AllowedOrigins are extra Origin host patterns allowed to open a WebSocket (coder/websocket OriginPatterns,
	// e.g. "localhost:5173"). The server's own host is always allowed.
	AllowedOrigins []string
	// AITargetShare is the real share of rounds with an AI partner the matchmaker aims for (D1).
	AITargetShare float64
	// AIModels is the raw JSON model list (BE-08). Empty means the built-in launch mix. cmd/server parses it with
	// ai.ParseModels, because config is a leaf package and may not import ai.
	AIModels string
	// PromptWeights is the raw partner prompt mix, e.g. "partner.v2=50,partner.v4=50" (BE-13). Empty means the live
	// version for every room. cmd/server parses it with prompts.ParseWeights.
	PromptWeights string
	// AIFakeFail is the share of calls that fail per model id with AI_PROVIDER=fake: the load test's failing-model
	// scenario (plan §7.2, BE-20). Empty means none fail.
	AIFakeFail map[string]float64
	// AIDailyBudgetUSD caps model spend per UTC day (D8, plan §5.3).
	AIDailyBudgetUSD float64
	// AIMaxConcurrentRooms caps running AI rounds (plan §4.6).
	AIMaxConcurrentRooms int
	// The bot's reply pace (BE-26). Zero means bot.DefaultPacing's value, so the defaults live in one place.
	// BotTypingSpeed multiplies every persona's typing speed (2 = twice as fast).
	BotTypingSpeed float64
	// BotThinkMin and BotThinkMax bound the pause between reading the player's message and starting to type.
	BotThinkMin, BotThinkMax time.Duration
	// BotMinReply is the soonest a reply arrives after the player's last message.
	BotMinReply time.Duration
	// MetricsAddr is the admin listener for /metrics (and pprof when it is a loopback address). Empty: disabled.
	MetricsAddr string
	// AnalyticsDB is the SQLite file for anonymous round outcomes (plan §5.4). Empty: analytics off.
	AnalyticsDB string
	// ReportsPublicKey is the age public key reports are encrypted to (D6); the private key is never on the server.
	// Empty: a report still blocks the partner, but no conversation is kept. cmd/server parses it (moderation).
	ReportsPublicKey string
	// OwnerToken unlocks the owner's stats page at /api/owner (BE-27). Empty: the page doesn't exist (404).
	OwnerToken string
	// OwnerLocation is the time zone the owner page counts days in (OWNER_TIMEZONE). nil: UTC.
	OwnerLocation *time.Location

	// SentryDSN is the server's Sentry project (OPS-12). Empty: no error tracking, nothing leaves the server.
	SentryDSN string
	// SentryFrontendDSN is the browser's Sentry project. The browser never talks to Sentry: it posts to the server's
	// /api/monitor tunnel, which forwards to this project. Empty: the tunnel is off and the SPA doesn't load Sentry.
	SentryFrontendDSN string
	// SentryEnvironment tags every Sentry event (production, staging, development).
	SentryEnvironment string
	// SentryTracesSampleRate is the share of HTTP requests (server) and page loads (browser) traced, 0 to 1.
	SentryTracesSampleRate float64
}

// Load reads the configuration through getenv (os.Getenv in main, a map in tests) and validates it.
// All problems are reported together, each naming its key.
func Load(getenv func(string) string) (Config, error) {
	get := func(key string) string { return strings.TrimSpace(getenv(key)) }
	cfg := Config{
		HTTPAddr:         DefaultHTTPAddr,
		LogLevel:         slog.LevelInfo,
		ShutdownGrace:    DefaultShutdownGrace,
		AIProvider:       AIProviderFake,
		AnthropicAPIKey:  get(KeyAnthropicAPIKey),
		OpenRouterAPIKey: get(KeyOpenRouterAPIKey),
		AIModels:         get(KeyAIModels),
		PromptWeights:    get(KeyPromptWeights),
		ReportsPublicKey: get(KeyReportsPublicKey),
		OwnerToken:       get(KeyOwnerToken),

		SentryEnvironment:      DefaultSentryEnvironment,
		SentryTracesSampleRate: DefaultSentryTracesRate,

		MaxConcurrentUsers:   DefaultMaxConcurrentUsers,
		MaxConnsPerIP:        DefaultMaxConnsPerIP,
		RoundsPerHour:        DefaultRoundsPerHour,
		AITargetShare:        DefaultAITargetShare,
		AIDailyBudgetUSD:     DefaultAIDailyBudgetUSD,
		AIMaxConcurrentRooms: DefaultAIMaxRooms,
		MetricsAddr:          DefaultMetricsAddr,
		AnalyticsDB:          DefaultAnalyticsDB,
	}
	var errs []error
	bad := func(key, format string, args ...any) {
		errs = append(errs, fmt.Errorf("%s: %s", key, fmt.Sprintf(format, args...)))
	}

	if v := get(KeyHTTPAddr); v != "" {
		if _, port, err := net.SplitHostPort(v); err != nil {
			bad(KeyHTTPAddr, "%q is not host:port (e.g. :8080)", v)
		} else if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
			bad(KeyHTTPAddr, "port %q is not a number from 0 to 65535", port)
		} else {
			cfg.HTTPAddr = v
		}
	}

	switch v := get(KeyMetricsAddr); {
	case v == "":
	case strings.EqualFold(v, "off"):
		cfg.MetricsAddr = ""
	default:
		if _, port, err := net.SplitHostPort(v); err != nil {
			bad(KeyMetricsAddr, "%q is not host:port (e.g. 127.0.0.1:9090) or off", v)
		} else if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
			bad(KeyMetricsAddr, "port %q is not a number from 0 to 65535", port)
		} else {
			cfg.MetricsAddr = v
		}
	}

	switch v := get(KeyAnalyticsDB); {
	case v == "":
	case strings.EqualFold(v, "off"):
		cfg.AnalyticsDB = ""
	case strings.ContainsAny(v, "?#"):
		bad(KeyAnalyticsDB, "%q must be a plain file path, without ? or #", v)
	default:
		cfg.AnalyticsDB = v
	}

	if v := get(KeyLogLevel); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			bad(KeyLogLevel, "%q is not one of debug, info, warn, error", v)
		}
	}

	if v := get(KeyShutdownGrace); v != "" {
		d, err := time.ParseDuration(v)
		switch {
		case err != nil:
			bad(KeyShutdownGrace, "%q is not a duration (e.g. 150s)", v)
		case d <= 0 || d > 10*time.Minute:
			bad(KeyShutdownGrace, "%s is outside (0, 10m]", d)
		default:
			cfg.ShutdownGrace = d
		}
	}

	if v := get(KeyAIProvider); v != "" {
		switch p := AIProvider(strings.ToLower(v)); p {
		case AIProviderFake, AIProviderLive:
			cfg.AIProvider = p
		default:
			bad(KeyAIProvider, "%q is not fake or live", v)
		}
	}
	if cfg.AIProvider == AIProviderLive {
		// The default model goes through OpenRouter (ADR-0005). ANTHROPIC_API_KEY is needed only when AI_MODELS
		// lists an Anthropic model; cmd/server checks that, because config may not import ai.
		if cfg.OpenRouterAPIKey == "" {
			bad(KeyOpenRouterAPIKey, "required when %s=live", KeyAIProvider)
		}
	}

	positive := func(key string, max int, dst *int) {
		v := get(key)
		if v == "" {
			return
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > max {
			bad(key, "%q is not a whole number from 1 to %d", v, max)
			return
		}
		*dst = n
	}
	positive(KeyMaxConcurrentUsers, 1_000_000, &cfg.MaxConcurrentUsers)
	positive(KeyMaxConnsPerIP, 1000, &cfg.MaxConnsPerIP)
	positive(KeyRoundsPerHour, 100_000, &cfg.RoundsPerHour)

	for _, item := range list(get(KeyTrustedProxies)) {
		p, err := netip.ParsePrefix(item)
		if err != nil {
			a, aerr := netip.ParseAddr(item) // a bare address means just that address
			if aerr != nil {
				bad(KeyTrustedProxies, "%q is not a CIDR range or an IP address", item)
				continue
			}
			p = netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen())
		}
		cfg.TrustedProxies = append(cfg.TrustedProxies, p.Masked())
	}
	for _, item := range list(get(KeyAllowedOrigins)) {
		if strings.Contains(item, "://") || strings.Contains(item, "/") {
			bad(KeyAllowedOrigins, "%q must be a host pattern like example.com or localhost:5173, without scheme or path", item)
			continue
		}
		cfg.AllowedOrigins = append(cfg.AllowedOrigins, item)
	}

	if v := get(KeyBotTypingSpeed); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || f < 0.25 || f > 10 {
			bad(KeyBotTypingSpeed, "%q is not a number from 0.25 to 10", v)
		} else {
			cfg.BotTypingSpeed = f
		}
	}
	if v := get(KeyBotThinkTime); v != "" {
		lo, hi, ok := strings.Cut(v, "-")
		a, err1 := time.ParseDuration(strings.TrimSpace(lo))
		b, err2 := time.ParseDuration(strings.TrimSpace(hi))
		if !ok || err1 != nil || err2 != nil || a <= 0 || b < a || b > 20*time.Second {
			bad(KeyBotThinkTime, "%q is not a range like 1s-3s within (0, 20s]", v)
		} else {
			cfg.BotThinkMin, cfg.BotThinkMax = a, b
		}
	}
	if v := get(KeyBotMinReply); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 || d > 30*time.Second {
			bad(KeyBotMinReply, "%q is not a duration within (0, 30s], e.g. 4s", v)
		} else {
			cfg.BotMinReply = d
		}
	}

	if v := get(KeyAITargetShare); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || f < 0 || f > 1 {
			bad(KeyAITargetShare, "%q is not a number from 0 to 1", v)
		} else {
			cfg.AITargetShare = f
		}
	}

	if v := get(KeyAIDailyBudgetUSD); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
			bad(KeyAIDailyBudgetUSD, "%q is not a number of dollars above 0 (use AI_TARGET_SHARE=0 for no AI)", v)
		} else {
			cfg.AIDailyBudgetUSD = f
		}
	}
	if v := get(KeyAIMaxConcurrentRooms); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			bad(KeyAIMaxConcurrentRooms, "%q is not a whole number of at least 1", v)
		} else {
			cfg.AIMaxConcurrentRooms = n
		}
	}
	if v := get(KeyAIFakeFail); v != "" {
		if cfg.AIProvider != AIProviderFake {
			bad(KeyAIFakeFail, "only works with %s=fake", KeyAIProvider)
		}
		cfg.AIFakeFail = map[string]float64{}
		for _, item := range list(v) {
			id, rate, ok := strings.Cut(item, "=")
			f, err := strconv.ParseFloat(strings.TrimSpace(rate), 64)
			if id = strings.TrimSpace(id); !ok || id == "" || err != nil || f < 0 || f > 1 {
				bad(KeyAIFakeFail, "%q is not model-id=share with a share from 0 to 1", item)
				continue
			}
			cfg.AIFakeFail[id] = f
		}
	}
	for _, k := range []struct {
		key string
		dst *string
	}{{KeySentryDSN, &cfg.SentryDSN}, {KeySentryFrontendDSN, &cfg.SentryFrontendDSN}} {
		v := get(k.key)
		if v == "" {
			continue
		}
		if !validDSN(v) {
			// The DSN's key is not a secret (it's public by design), but keep it out of the error anyway.
			bad(k.key, "is not a Sentry DSN like https://<key>@<host>/<project id>")
			continue
		}
		*k.dst = v
	}
	if v := get(KeySentryEnvironment); v != "" {
		cfg.SentryEnvironment = v
	}
	if v := get(KeySentryTracesSampleRate); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || f < 0 || f > 1 {
			bad(KeySentryTracesSampleRate, "%q is not a number from 0 to 1", v)
		} else {
			cfg.SentryTracesSampleRate = f
		}
	}

	if n := len(cfg.OwnerToken); n > 0 && n < MinOwnerTokenLen {
		bad(KeyOwnerToken, "is %d characters; use at least %d random ones (openssl rand -hex 24)", n, MinOwnerTokenLen)
	}
	if v := get(KeyOwnerTimezone); v != "" {
		loc, err := time.LoadLocation(v)
		if err != nil {
			bad(KeyOwnerTimezone, "%q is not a time zone name like Asia/Amman or UTC", v)
		} else {
			cfg.OwnerLocation = loc
		}
	}

	if cfg.ReportsPublicKey != "" && cfg.AnalyticsDB == "" {
		bad(KeyReportsPublicKey, "reports are stored in the %s database, which is off", KeyAnalyticsDB)
	}

	if cfg.MetricsAddr != "" && cfg.MetricsAddr == cfg.HTTPAddr && !strings.HasSuffix(cfg.HTTPAddr, ":0") {
		bad(KeyMetricsAddr, "must not be the public %s: /metrics and pprof would be on the internet", KeyHTTPAddr)
	}

	if err := errors.Join(errs...); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

// LogValue lets the config be logged at startup without its secrets.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("httpAddr", c.HTTPAddr),
		slog.String("logLevel", c.LogLevel.String()),
		slog.Duration("shutdownGrace", c.ShutdownGrace),
		slog.String("aiProvider", string(c.AIProvider)),
		slog.Bool("anthropicKeySet", c.AnthropicAPIKey != ""),
		slog.Bool("openRouterKeySet", c.OpenRouterAPIKey != ""),
		slog.Bool("aiModelsSet", c.AIModels != ""),
		slog.String("promptWeights", c.PromptWeights),
		slog.Int("maxConcurrentUsers", c.MaxConcurrentUsers),
		slog.Int("maxConnsPerIP", c.MaxConnsPerIP),
		slog.Int("roundsPerHour", c.RoundsPerHour),
		slog.Any("trustedProxies", c.TrustedProxies),
		slog.Any("allowedOrigins", c.AllowedOrigins),
		slog.Float64("aiTargetShare", c.AITargetShare),
		slog.Float64("aiDailyBudgetUSD", c.AIDailyBudgetUSD),
		slog.Int("aiMaxConcurrentRooms", c.AIMaxConcurrentRooms),
		slog.Any("aiFakeFail", c.AIFakeFail),
		slog.Float64("botTypingSpeed", c.BotTypingSpeed),
		slog.Duration("botThinkMin", c.BotThinkMin),
		slog.Duration("botThinkMax", c.BotThinkMax),
		slog.Duration("botMinReply", c.BotMinReply),
		slog.String("metricsAddr", c.MetricsAddr),
		slog.String("analyticsDB", c.AnalyticsDB),
		slog.Bool("reportsKeySet", c.ReportsPublicKey != ""),
		slog.Bool("ownerPageOn", c.OwnerToken != ""),
		slog.String("ownerTimezone", c.OwnerLocation.String()),
		slog.Bool("sentrySet", c.SentryDSN != ""),
		slog.Bool("sentryFrontendSet", c.SentryFrontendDSN != ""),
		slog.String("sentryEnvironment", c.SentryEnvironment),
		slog.Float64("sentryTracesSampleRate", c.SentryTracesSampleRate),
	)
}

// validDSN reports whether v looks like a Sentry DSN: https://<public key>@<host>/<numeric project id>.
func validDSN(v string) bool {
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.User == nil || u.User.Username() == "" || u.Host == "" {
		return false
	}
	id := strings.TrimPrefix(u.Path, "/")
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	_, err = strconv.ParseUint(id, 10, 64)
	return err == nil && u.RawQuery == "" && u.Fragment == ""
}

// list splits a comma-separated value, dropping empty items.
func list(v string) []string {
	var out []string
	for item := range strings.SplitSeq(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}
