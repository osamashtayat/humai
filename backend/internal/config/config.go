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

	// Matchmaker (BE-04).
	KeyAITargetShare = "AI_TARGET_SHARE"
)

// Keys lists every key Load reads, in .env.example order.
var Keys = []string{
	KeyHTTPAddr, KeyLogLevel, KeyShutdownGrace, KeyAIProvider, KeyAnthropicAPIKey, KeyOpenRouterAPIKey,
	KeyAITargetShare,
}

// Defaults.
const (
	DefaultHTTPAddr      = ":8080"
	DefaultShutdownGrace = 150 * time.Second // plan §3.5: running rooms get up to 150 s to finish
	DefaultAITargetShare = 0.5               // D1: a real 50% mix
)

// Config is the validated server configuration.
type Config struct {
	HTTPAddr      string
	LogLevel      slog.Level
	ShutdownGrace time.Duration
	AIProvider    AIProvider

	AnthropicAPIKey  string
	OpenRouterAPIKey string

	// AITargetShare is the real share of rounds with an AI partner the matchmaker aims for (D1).
	AITargetShare float64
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
		AITargetShare:    DefaultAITargetShare,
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
		// D3: Haiku goes to Anthropic direct, DeepSeek through OpenRouter, so live needs both.
		if cfg.AnthropicAPIKey == "" {
			bad(KeyAnthropicAPIKey, "required when %s=live", KeyAIProvider)
		}
		if cfg.OpenRouterAPIKey == "" {
			bad(KeyOpenRouterAPIKey, "required when %s=live", KeyAIProvider)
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
		slog.Float64("aiTargetShare", c.AITargetShare),
	)
}
