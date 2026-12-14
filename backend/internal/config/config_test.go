package config

import (
	"bufio"
	"bytes"
	"encoding/json"
	"log/slog"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func env(kv map[string]string) func(string) string {
	return func(k string) string { return kv[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatalf("Load with empty env: %v", err)
	}
	want := Config{HTTPAddr: ":8080", LogLevel: slog.LevelInfo, ShutdownGrace: 150 * time.Second, AIProvider: AIProviderFake,
		MaxConcurrentUsers: 12000, MaxConnsPerIP: 3, RoundsPerHour: 30, AITargetShare: 0.5, AIDailyBudgetUSD: 20,
		AIMaxConcurrentRooms: 6000, MetricsAddr: "127.0.0.1:9090",
		AnalyticsDB: "humai.db", SentryEnvironment: "development", SentryTracesSampleRate: 0.1}
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("defaults = %+v, want %+v", cfg, want)
	}
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		check   func(t *testing.T, c Config)
		wantErr []string // substrings, each must appear
	}{
		{name: "addr with host", env: map[string]string{KeyHTTPAddr: "127.0.0.1:9000"},
			check: func(t *testing.T, c Config) { eq(t, c.HTTPAddr, "127.0.0.1:9000") }},
		{name: "addr trimmed", env: map[string]string{KeyHTTPAddr: "  :9001 "},
			check: func(t *testing.T, c Config) { eq(t, c.HTTPAddr, ":9001") }},
		{name: "addr without port", env: map[string]string{KeyHTTPAddr: "localhost"}, wantErr: []string{KeyHTTPAddr}},
		{name: "addr bad port", env: map[string]string{KeyHTTPAddr: ":http"}, wantErr: []string{KeyHTTPAddr}},
		{name: "addr port too big", env: map[string]string{KeyHTTPAddr: ":70000"}, wantErr: []string{KeyHTTPAddr}},
		{name: "log level debug", env: map[string]string{KeyLogLevel: "DEBUG"},
			check: func(t *testing.T, c Config) { eq(t, c.LogLevel, slog.LevelDebug) }},
		{name: "log level bad", env: map[string]string{KeyLogLevel: "loud"}, wantErr: []string{KeyLogLevel}},
		{name: "grace", env: map[string]string{KeyShutdownGrace: "30s"},
			check: func(t *testing.T, c Config) { eq(t, c.ShutdownGrace, 30*time.Second) }},
		{name: "grace not a duration", env: map[string]string{KeyShutdownGrace: "150"}, wantErr: []string{KeyShutdownGrace}},
		{name: "grace zero", env: map[string]string{KeyShutdownGrace: "0s"}, wantErr: []string{KeyShutdownGrace}},
		{name: "grace too long", env: map[string]string{KeyShutdownGrace: "1h"}, wantErr: []string{KeyShutdownGrace}},
		{name: "provider fake explicit", env: map[string]string{KeyAIProvider: "Fake"},
			check: func(t *testing.T, c Config) { eq(t, c.AIProvider, AIProviderFake) }},
		{name: "provider unknown", env: map[string]string{KeyAIProvider: "openai"}, wantErr: []string{KeyAIProvider}},
		{name: "live with both keys", env: map[string]string{KeyAIProvider: "live", KeyAnthropicAPIKey: "a", KeyOpenRouterAPIKey: "o"},
			check: func(t *testing.T, c Config) { eq(t, c.AIProvider, AIProviderLive) }},
		{name: "live without keys", env: map[string]string{KeyAIProvider: "live"}, wantErr: []string{KeyOpenRouterAPIKey}},
		{name: "live without the anthropic key", env: map[string]string{KeyAIProvider: "live", KeyOpenRouterAPIKey: "o"},
			check: func(t *testing.T, c Config) { eq(t, c.AIProvider, AIProviderLive) }},
		{name: "user caps", env: map[string]string{KeyMaxConcurrentUsers: "500", KeyMaxConnsPerIP: "5"},
			check: func(t *testing.T, c Config) { eq(t, c.MaxConcurrentUsers, 500); eq(t, c.MaxConnsPerIP, 5) }},
		{name: "user cap zero", env: map[string]string{KeyMaxConcurrentUsers: "0"}, wantErr: []string{KeyMaxConcurrentUsers}},
		{name: "per-ip cap not a number", env: map[string]string{KeyMaxConnsPerIP: "three"}, wantErr: []string{KeyMaxConnsPerIP}},
		{name: "trusted proxies", env: map[string]string{KeyTrustedProxies: "173.245.48.0/20, 10.0.0.1 ,2400:cb00::/32"},
			check: func(t *testing.T, c Config) {
				want := []netip.Prefix{netip.MustParsePrefix("173.245.48.0/20"), netip.MustParsePrefix("10.0.0.1/32"),
					netip.MustParsePrefix("2400:cb00::/32")}
				if !slices.Equal(c.TrustedProxies, want) {
					t.Fatalf("got %v, want %v", c.TrustedProxies, want)
				}
			}},
		{name: "trusted proxy bad", env: map[string]string{KeyTrustedProxies: "10.0.0.0/8,cloudflare"}, wantErr: []string{KeyTrustedProxies}},
		{name: "origins", env: map[string]string{KeyAllowedOrigins: "localhost:5173, *.humai.example"},
			check: func(t *testing.T, c Config) {
				if !slices.Equal(c.AllowedOrigins, []string{"localhost:5173", "*.humai.example"}) {
					t.Fatalf("got %v", c.AllowedOrigins)
				}
			}},
		{name: "origin with scheme", env: map[string]string{KeyAllowedOrigins: "https://humai.example"}, wantErr: []string{KeyAllowedOrigins}},
		{name: "target share", env: map[string]string{KeyAITargetShare: "0.35"},
			check: func(t *testing.T, c Config) { eq(t, c.AITargetShare, 0.35) }},
		{name: "target share out of range", env: map[string]string{KeyAITargetShare: "50"}, wantErr: []string{KeyAITargetShare}},
		{name: "target share NaN", env: map[string]string{KeyAITargetShare: "NaN"}, wantErr: []string{KeyAITargetShare}},
		{name: "target share not a number", env: map[string]string{KeyAITargetShare: "half"}, wantErr: []string{KeyAITargetShare}},
		{name: "budget", env: map[string]string{KeyAIDailyBudgetUSD: "2.5", KeyAIMaxConcurrentRooms: "10"},
			check: func(t *testing.T, c Config) { eq(t, c.AIDailyBudgetUSD, 2.5); eq(t, c.AIMaxConcurrentRooms, 10) }},
		{name: "budget zero", env: map[string]string{KeyAIDailyBudgetUSD: "0"}, wantErr: []string{KeyAIDailyBudgetUSD}},
		{name: "budget Inf", env: map[string]string{KeyAIDailyBudgetUSD: "Inf"}, wantErr: []string{KeyAIDailyBudgetUSD}},
		{name: "ai rooms zero", env: map[string]string{KeyAIMaxConcurrentRooms: "0"}, wantErr: []string{KeyAIMaxConcurrentRooms}},
		{name: "fake fail", env: map[string]string{KeyAIFakeFail: "deepseek-v4.1-flash=1, haiku-5.5=0.25"},
			check: func(t *testing.T, c Config) {
				eq(t, len(c.AIFakeFail), 2)
				eq(t, c.AIFakeFail["deepseek-v4.1-flash"], 1.0)
				eq(t, c.AIFakeFail["haiku-5.5"], 0.25)
			}},
		{name: "fake fail bad share", env: map[string]string{KeyAIFakeFail: "x=2"}, wantErr: []string{KeyAIFakeFail}},
		{name: "fake fail no id", env: map[string]string{KeyAIFakeFail: "=1"}, wantErr: []string{KeyAIFakeFail}},
		{name: "fake fail with live", env: map[string]string{KeyAIProvider: "live", KeyAnthropicAPIKey: "a",
			KeyOpenRouterAPIKey: "b", KeyAIFakeFail: "x=1"}, wantErr: []string{KeyAIFakeFail}},
		{name: "metrics addr", env: map[string]string{KeyMetricsAddr: "10.0.0.2:9100"},
			check: func(t *testing.T, c Config) { eq(t, c.MetricsAddr, "10.0.0.2:9100") }},
		{name: "ai models kept raw", env: map[string]string{KeyAIModels: ` [{"id":"x"}] `},
			check: func(t *testing.T, c Config) { eq(t, c.AIModels, `[{"id":"x"}]`) }},
		{name: "analytics db", env: map[string]string{KeyAnalyticsDB: "/var/lib/humai/a.db"},
			check: func(t *testing.T, c Config) { eq(t, c.AnalyticsDB, "/var/lib/humai/a.db") }},
		{name: "analytics off", env: map[string]string{KeyAnalyticsDB: "off"},
			check: func(t *testing.T, c Config) { eq(t, c.AnalyticsDB, "") }},
		{name: "analytics db with a query", env: map[string]string{KeyAnalyticsDB: "a.db?mode=memory"}, wantErr: []string{KeyAnalyticsDB}},
		{name: "rounds per hour", env: map[string]string{KeyRoundsPerHour: "60"},
			check: func(t *testing.T, c Config) { eq(t, c.RoundsPerHour, 60) }},
		{name: "rounds per hour bad", env: map[string]string{KeyRoundsPerHour: "0"}, wantErr: []string{KeyRoundsPerHour}},
		{name: "reports key without analytics", env: map[string]string{KeyReportsPublicKey: "age1x", KeyAnalyticsDB: "off"},
			wantErr: []string{KeyReportsPublicKey}},
		{name: "owner page", env: map[string]string{KeyOwnerToken: strings.Repeat("ab", 16), KeyOwnerTimezone: "Asia/Amman"},
			check: func(t *testing.T, c Config) {
				eq(t, c.OwnerToken, strings.Repeat("ab", 16))
				eq(t, c.OwnerLocation.String(), "Asia/Amman")
			}},
		{name: "owner token too short", env: map[string]string{KeyOwnerToken: "hunter2hunter2"}, wantErr: []string{KeyOwnerToken}},
		{name: "owner timezone bad", env: map[string]string{KeyOwnerTimezone: "Amman"}, wantErr: []string{KeyOwnerTimezone}},
		{name: "metrics off", env: map[string]string{KeyMetricsAddr: "OFF"},
			check: func(t *testing.T, c Config) { eq(t, c.MetricsAddr, "") }},
		{name: "metrics on the public port", env: map[string]string{KeyMetricsAddr: ":8080"}, wantErr: []string{KeyMetricsAddr}},
		{name: "metrics addr bad", env: map[string]string{KeyMetricsAddr: "9090"}, wantErr: []string{KeyMetricsAddr}},
		{name: "sentry", env: map[string]string{KeySentryDSN: "https://k@o1.ingest.de.sentry.io/42",
			KeySentryFrontendDSN: "https://f@o1.ingest.de.sentry.io/43", KeySentryEnvironment: "production",
			KeySentryTracesSampleRate: "0"},
			check: func(t *testing.T, c Config) {
				eq(t, c.SentryDSN, "https://k@o1.ingest.de.sentry.io/42")
				eq(t, c.SentryFrontendDSN, "https://f@o1.ingest.de.sentry.io/43")
				eq(t, c.SentryEnvironment, "production")
				eq(t, c.SentryTracesSampleRate, 0.0)
			}},
		{name: "sentry dsn without key", env: map[string]string{KeySentryDSN: "https://o1.ingest.sentry.io/42"}, wantErr: []string{KeySentryDSN}},
		{name: "sentry dsn without project", env: map[string]string{KeySentryFrontendDSN: "https://k@o1.ingest.sentry.io/"}, wantErr: []string{KeySentryFrontendDSN}},
		{name: "sentry dsn over http", env: map[string]string{KeySentryDSN: "http://k@o1.ingest.sentry.io/42"}, wantErr: []string{KeySentryDSN}},
		{name: "sentry traces rate bad", env: map[string]string{KeySentryTracesSampleRate: "1.5"}, wantErr: []string{KeySentryTracesSampleRate}},
		{name: "bot pace", env: map[string]string{KeyBotTypingSpeed: "1.5", KeyBotThinkTime: "500ms - 2s", KeyBotMinReply: "6s"},
			check: func(t *testing.T, c Config) {
				eq(t, c.BotTypingSpeed, 1.5)
				eq(t, c.BotThinkMin, 500*time.Millisecond)
				eq(t, c.BotThinkMax, 2*time.Second)
				eq(t, c.BotMinReply, 6*time.Second)
			}},
		{name: "bot typing speed zero", env: map[string]string{KeyBotTypingSpeed: "0"}, wantErr: []string{KeyBotTypingSpeed}},
		{name: "bot think one value", env: map[string]string{KeyBotThinkTime: "2s"}, wantErr: []string{KeyBotThinkTime}},
		{name: "bot think backwards", env: map[string]string{KeyBotThinkTime: "3s-1s"}, wantErr: []string{KeyBotThinkTime}},
		{name: "bot min reply too long", env: map[string]string{KeyBotMinReply: "1m"}, wantErr: []string{KeyBotMinReply}},
		{name: "every problem reported", env: map[string]string{KeyHTTPAddr: "x", KeyLogLevel: "x", KeyShutdownGrace: "x", KeyAIProvider: "x"},
			wantErr: []string{KeyHTTPAddr, KeyLogLevel, KeyShutdownGrace, KeyAIProvider}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Load(env(tt.env))
			if len(tt.wantErr) > 0 {
				if err == nil {
					t.Fatalf("Load succeeded with %+v, want an error naming %v", cfg, tt.wantErr)
				}
				for _, s := range tt.wantErr {
					if !strings.Contains(err.Error(), s) {
						t.Errorf("error %q does not name %s", err, s)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			tt.check(t, cfg)
		})
	}
}

func TestErrorsAndLogsHideSecrets(t *testing.T) {
	const secret = "sk-very-secret"
	_, err := Load(env(map[string]string{KeyAIProvider: "live", KeyOpenRouterAPIKey: secret, KeyShutdownGrace: "bad"}))
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("error must exist and not contain the key: %v", err)
	}
	cfg, err := Load(env(map[string]string{KeyAIProvider: "live", KeyAnthropicAPIKey: secret, KeyOpenRouterAPIKey: secret}))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("config", "config", cfg)
	if strings.Contains(buf.String(), secret) {
		t.Fatalf("logged config contains a secret: %s", buf.String())
	}
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatal(err)
	}
	if got := line["config"].(map[string]any)["anthropicKeySet"]; got != true {
		t.Fatalf("anthropicKeySet = %v, want true", got)
	}
}

// TestEnvExampleListsEveryKey keeps .env.example and Keys in step.
func TestEnvExampleListsEveryKey(t *testing.T) {
	f, err := os.Open("../../../.env.example")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var listed []string
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf(".env.example line %q has no =", line)
		}
		if value != "" {
			t.Errorf(".env.example: %s must have an empty value", key)
		}
		listed = append(listed, key)
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(listed, Keys) {
		t.Fatalf(".env.example keys = %v, want %v (same order)", listed, Keys)
	}
}

func eq[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}
