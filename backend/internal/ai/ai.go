// Package ai is the one door to the language models (plan §4.1, §4.2; D3, D4; ADR-0001). The Router is the only
// caller of providers: it picks a model per room by weight, bounds every call with a timeout, fails over once to
// the next healthy model, keeps a circuit breaker per model, and counts calls, failures and cost.
//
// Provider adapters live in subpackages (anthropic, openaicompat, fake) and are wired in cmd/server. Each model's
// quirks (thinking off for Haiku, reasoning effort none for DeepSeek, provider pins) live in its ModelSpec and its
// adapter, never in the bot.
//
// Player text only ever travels in Request.History as a player turn. It is never logged, and errors never contain it.
package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Role says who wrote a turn.
type Role uint8

const (
	// Player turns are what the human typed; they become user messages.
	Player Role = iota + 1
	// Bot turns are bubbles the player actually saw; they become assistant messages.
	Bot
	// Note is a synthetic user-side cue from the server, e.g. OpenerNote. It is never player text.
	Note
)

// OpenerNote is the only non-player user message ever sent: models need a user turn before the bot may speak
// first (plan §4.5). The M0 probe used the same text.
const OpenerNote = "[chat connected. your partner hasn't typed anything yet. you can open.]"

// Turn is one chat message.
type Turn struct {
	Role Role
	Text string
}

// System is the system prompt in two parts: Static is byte-identical for every session on a model (the cached
// prefix); Persona is the per-session tail.
type System struct {
	Static  string
	Persona string
}

// Request is one bot turn.
type Request struct {
	System  System
	History []Turn // only what the player actually saw (plan §0.2-9)
	MaxOut  int    // 0 means DefaultMaxOut
	Session string // the room id: sticky routing and cache affinity, never shown to anyone
}

// DefaultMaxOut is the output token cap (plan §0.1: ~120, enforced again in code by the mechanics).
const DefaultMaxOut = 120

// MaxBubbles is how many lines of a reply become bubbles.
const MaxBubbles = 3

// Usage is what one call consumed.
type Usage struct {
	InputTokens     int64 // all input, cached included
	OutputTokens    int64
	CacheReadTokens int64
	CacheWriteToks  int64
	ReasoningTokens int64
	CostUSD         float64
}

// Reply is a model's answer, parsed into bubbles.
type Reply struct {
	Bubbles    []string // 1–MaxBubbles, raw from the model; persona.Clean runs after
	Raw        string   // the model's text, for the mechanics and evals; never logged
	Model      string   // our id of the model that answered (after any failover)
	ServedBy   string   // the upstream provider that served it, when the API says
	FailedOver bool     // a first model failed and this one answered
	Usage      Usage
}

// Sentinel errors. Adapters wrap them with %w; the Router decides on failover with errors.Is.
var (
	// ErrUnavailable: 429, 5xx, a network error or a timeout. Fails over.
	ErrUnavailable = errors.New("ai: model unavailable")
	// ErrRefused: the model refused (Anthropic stop_reason "refusal"). Fails over.
	ErrRefused = errors.New("ai: model refused")
	// ErrInvalidOutput: nothing usable came back (empty, cut off before any line). Fails over.
	ErrInvalidOutput = errors.New("ai: invalid model output")
	// ErrBadRequest: the provider rejected our request (4xx other than 429). Our bug; no failover, opens no breaker.
	ErrBadRequest = errors.New("ai: request rejected")
	// ErrNoModel: every model is unknown or its breaker is open.
	ErrNoModel = errors.New("ai: no healthy model")
	// ErrBudget: the AI budget is spent (BE-09).
	ErrBudget = errors.New("ai: budget spent")
)

// Provider is implemented by each adapter.
type Provider interface {
	Complete(ctx context.Context, m ModelSpec, req Request) (Reply, error)
}

// ParseLines turns a reply in the lines format (ADR-0001) into at most MaxBubbles non-empty bubbles.
func ParseLines(raw string) []string {
	var out []string
	for line := range strings.SplitSeq(raw, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
			if len(out) == MaxBubbles {
				break
			}
		}
	}
	return out
}

// Grouped merges consecutive turns from the same side into one message, one bubble per line, the way both
// adapters send history. Note turns count as the user side. If the history doesn't start with a user-side turn,
// OpenerNote is put first (the bot opened); providers need a user message first.
func Grouped(h []Turn) []Turn {
	var out []Turn
	for _, t := range h {
		role := t.Role
		if role == Note {
			role = Player
		}
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Text += "\n" + t.Text
			continue
		}
		out = append(out, Turn{Role: role, Text: t.Text})
	}
	if len(out) > 0 && out[0].Role == Bot {
		out = append([]Turn{{Role: Player, Text: OpenerNote}}, out...)
	}
	return out
}

// errLastTurnIsBot: a request must end on a user-side turn; ending on the bot would be assistant prefill, which
// Haiku 5.5 rejects and which would make the bot continue its own message.
var (
	errLastTurnIsBot = errors.New("ai: history must end with a player or note turn")
	errNoSystem      = errors.New("ai: the static system prompt is empty")
)

// Validate checks a request before it leaves the process.
func (r Request) Validate() error {
	if strings.TrimSpace(r.System.Static) == "" {
		return fmt.Errorf("%w: %w", ErrBadRequest, errNoSystem)
	}
	g := Grouped(r.History)
	if len(g) == 0 || g[len(g)-1].Role == Bot {
		return fmt.Errorf("%w: %w", ErrBadRequest, errLastTurnIsBot)
	}
	return nil
}
