package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/osamashtayat/humai/backend/internal/ai"
	"github.com/osamashtayat/humai/backend/internal/ai/anthropic"
	"github.com/osamashtayat/humai/backend/internal/ai/fake"
	"github.com/osamashtayat/humai/backend/internal/ai/openaicompat"
	"github.com/osamashtayat/humai/backend/internal/config"
	"github.com/osamashtayat/humai/backend/internal/obs"
)

// newRouter builds the model router (BE-08). With AI_PROVIDER=fake every provider is the fake, so the same model
// list, weights and breakers run without network or cost; live uses the real adapters with the keys from config.
func newRouter(cfg config.Config, onSpend func(usd float64), logger *slog.Logger) (*ai.Router, error) {
	models, err := ai.ParseModels(cfg.AIModels)
	if err != nil {
		return nil, fmt.Errorf("config: %s: %w", config.KeyAIModels, err)
	}
	providers := map[string]ai.Provider{}
	switch cfg.AIProvider {
	case config.AIProviderLive:
		// One client for both: no overall timeout here, the router's per-call context bounds each request.
		httpClient := &http.Client{Transport: &http.Transport{
			MaxIdleConnsPerHost: 64, IdleConnTimeout: 90 * time.Second, ForceAttemptHTTP2: true,
		}}
		keys := map[string]string{ai.ProviderAnthropic: cfg.AnthropicAPIKey, ai.ProviderOpenRouter: cfg.OpenRouterAPIKey}
		for _, m := range models {
			if keys[m.Provider] == "" {
				return nil, fmt.Errorf("config: %s: model %q needs %s", config.KeyAIModels, m.ID, keyName(m.Provider))
			}
		}
		providers[ai.ProviderAnthropic] = anthropic.New(cfg.AnthropicAPIKey, "", httpClient)
		providers[ai.ProviderOpenRouter] = openaicompat.New(cfg.OpenRouterAPIKey, "", httpClient)
	default:
		f := fake.New(fake.Options{Seed: uint64(time.Now().UnixNano()), FailModels: cfg.AIFakeFail})
		providers[ai.ProviderAnthropic] = f
		providers[ai.ProviderOpenRouter] = f
	}
	r, err := ai.NewRouter(ai.RouterOptions{Models: models, Providers: providers, Logger: logger, OnSpend: onSpend})
	if err != nil {
		return nil, fmt.Errorf("config: %s: %w", config.KeyAIModels, err)
	}
	return r, nil
}

// keyName is the environment key a provider's API key comes from.
func keyName(provider string) string {
	if provider == ai.ProviderAnthropic {
		return config.KeyAnthropicAPIKey
	}
	return config.KeyOpenRouterAPIKey
}

// registerAIMetrics exposes the router's per-model counters.
func registerAIMetrics(reg *obs.Registry, r *ai.Router) {
	per := func(f func(ai.ModelStats) float64) func() map[string]float64 {
		return func() map[string]float64 {
			out := map[string]float64{}
			for id, s := range r.Stats() {
				out[id] = f(s)
			}
			return out
		}
	}
	reg.CounterVecFunc("humai_llm_calls_total", "Model calls by model.", "model",
		per(func(s ai.ModelStats) float64 { return float64(s.Calls) }))
	reg.CounterVecFunc("humai_llm_failures_total", "Model calls that failed for a reason that counts against the model.",
		"model", per(func(s ai.ModelStats) float64 { return float64(s.Failures) }))
	reg.CounterVecFunc("humai_llm_failovers_total", "Calls that failed on this model and were retried on another.", "model",
		per(func(s ai.ModelStats) float64 { return float64(s.Failovers) }))
	reg.CounterVecFunc("humai_llm_cost_usd_total", "Model spend in US dollars since start.", "model",
		per(func(s ai.ModelStats) float64 { return s.CostUSD }))
	reg.GaugeVecFunc("humai_llm_breaker_open", "1 while the model's circuit breaker is open.", "model",
		per(func(s ai.ModelStats) float64 {
			if s.BreakerOpen {
				return 1
			}
			return 0
		}))
}
