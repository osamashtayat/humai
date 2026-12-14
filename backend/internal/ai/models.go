package ai

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
)

// ModelSpec is one model the router may use (plan §4.2). It is configuration, not code: AI_MODELS holds a JSON
// array of these.
type ModelSpec struct {
	ID       string `json:"id"`       // our name, also in analytics and metrics
	Provider string `json:"provider"` // anthropic | openrouter
	Model    string `json:"model"`    // the provider's model id
	Weight   int    `json:"weight"`   // share of rooms, relative to the other models

	// Anthropic.
	Thinking string `json:"thinking,omitzero"` // "disabled" (required for Haiku 5.5, ADR-0001)

	// OpenRouter.
	ReasoningEffort string   `json:"reasoningEffort,omitzero"` // "none" (required for DeepSeek, ADR-0001)
	ProviderOrder   []string `json:"providerOrder,omitzero"`
	AllowFallbacks  bool     `json:"allowFallbacks,omitzero"`
	DataCollection  string   `json:"dataCollection,omitzero"` // "deny": providers that train on prompts are skipped
	ZDR             bool     `json:"zdr,omitzero"`            // only zero-data-retention endpoints

	// Prices in USD per million tokens, for providers that don't report cost (Anthropic).
	InPerM         float64 `json:"inPerM,omitzero"`
	OutPerM        float64 `json:"outPerM,omitzero"`
	CacheReadPerM  float64 `json:"cacheReadPerM,omitzero"`
	CacheWritePerM float64 `json:"cacheWritePerM,omitzero"`
}

// Providers.
const (
	ProviderAnthropic  = "anthropic"
	ProviderOpenRouter = "openrouter"
)

// DefaultModels is the launch model (ADR-0005, which revises D4): DeepSeek V4.1 Flash through OpenRouter, pinned to
// DeepInfra fp8 with Fireworks as the fallback provider. Haiku 5.5 is no longer a default; HaikuModel keeps its
// settings for an AI_MODELS that wants it back.
func DefaultModels() []ModelSpec {
	return []ModelSpec{
		{ID: "deepseek-v4.1-flash", Provider: ProviderOpenRouter, Model: "deepseek/deepseek-v4.1-flash", Weight: 100,
			ReasoningEffort: "none", ProviderOrder: []string{"deepinfra/fp8", "fireworks"}, AllowFallbacks: true,
			DataCollection: "deny", ZDR: true}, // zdr checked live 2026-12-13 (docs/ai.md)
	}
}

// HaikuModel is Claude Haiku 5.5 direct with the settings ADR-0001 requires, prices checked 2026-12-13. It was 45%
// of the launch mix until ADR-0005; it stays for evals of older recordings and for AI_MODELS.
func HaikuModel() ModelSpec {
	return ModelSpec{ID: "haiku-5.5", Provider: ProviderAnthropic, Model: "claude-haiku-5-5", Weight: 45,
		Thinking: "disabled", InPerM: 0.10, OutPerM: 0.50, CacheReadPerM: 0.01, CacheWritePerM: 0.125}
}

// ParseModels reads AI_MODELS. Empty means DefaultModels. Every model is checked for the settings ADR-0001
// requires, so a config that would turn thinking or reasoning back on fails at startup.
func ParseModels(raw string) ([]ModelSpec, error) {
	if strings.TrimSpace(raw) == "" {
		return DefaultModels(), nil
	}
	var ms []ModelSpec
	if err := json.Unmarshal([]byte(raw), &ms, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("not a JSON array of models: %w", err)
	}
	if err := ValidateModels(ms); err != nil {
		return nil, err
	}
	return ms, nil
}

// ValidateModels checks a model list.
func ValidateModels(ms []ModelSpec) error {
	if len(ms) == 0 {
		return errors.New("no models")
	}
	seen := map[string]bool{}
	var errs []error
	for i, m := range ms {
		bad := func(format string, args ...any) {
			errs = append(errs, fmt.Errorf("model %d (%q): %s", i, m.ID, fmt.Sprintf(format, args...)))
		}
		switch {
		case m.ID == "":
			bad("id is empty")
		case seen[m.ID]:
			bad("duplicate id")
		}
		seen[m.ID] = true
		if m.Model == "" {
			bad("model is empty")
		}
		if m.Weight < 0 {
			bad("weight is negative")
		}
		switch m.Provider {
		case ProviderAnthropic:
			if m.Thinking != "disabled" {
				bad(`anthropic models need "thinking": "disabled" (ADR-0001)`)
			}
		case ProviderOpenRouter:
			if m.ReasoningEffort != "none" {
				bad(`openrouter models need "reasoningEffort": "none" (ADR-0001)`)
			}
			if m.DataCollection != "deny" {
				bad(`openrouter models need "dataCollection": "deny": player messages must not reach providers that keep or train on them (docs/ai.md)`)
			}
		default:
			bad("provider %q is not anthropic or openrouter", m.Provider)
		}
	}
	total := 0
	for _, m := range ms {
		total += m.Weight
	}
	if total == 0 {
		errs = append(errs, errors.New("all weights are 0"))
	}
	return errors.Join(errs...)
}
