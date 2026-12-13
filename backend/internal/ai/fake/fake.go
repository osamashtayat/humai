// Package fake is a model provider for development, tests and load tests (AI_PROVIDER=fake): canned replies after
// a latency drawn from the M0 measurements, with optional failures. It never touches the network.
package fake

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/osamashtayat/humai/backend/internal/ai"
)

// Options configures a Provider. Zero values give the M0 latency (median ~600 ms, p95 ~1.1 s) and no failures.
type Options struct {
	Median   time.Duration // log-normal median latency
	Sigma    float64       // log-normal spread
	FailRate float64       // share of calls that fail with ai.ErrUnavailable (a fake 429)
	// FailModels overrides FailRate for the listed model ids (ModelSpec.ID): the load test's "one model is down"
	// scenario (plan §7.2), so the router's breaker and failover run against a model that keeps failing.
	FailModels map[string]float64
	Replies    []string // canned replies in the lines format
	Seed       uint64
}

// Provider is safe for concurrent use.
type Provider struct {
	opts Options
	mu   sync.Mutex // guards rng only
	rng  *rand.Rand
}

// DefaultReplies sound like the M0 replies that passed every check.
func DefaultReplies() []string {
	return []string{"heyy", "lol what", "nah\nwhy would i be", "idk what that says lol", "im not doing math rn",
		"fair", "wait what", "same tbh", "honestly its fine\npeople are too dramatic about it", "lol are you"}
}

// New returns a fake provider.
func New(o Options) *Provider {
	if o.Median <= 0 {
		o.Median = 600 * time.Millisecond
	}
	if o.Sigma <= 0 {
		o.Sigma = 0.37 // p95 ≈ median × e^(1.645σ) ≈ 1.1 s
	}
	if len(o.Replies) == 0 {
		o.Replies = DefaultReplies()
	}
	return &Provider{opts: o, rng: rand.New(rand.NewPCG(o.Seed, o.Seed^0x5eed))}
}

func (p *Provider) draw(model string) (time.Duration, bool, string) {
	rate, ok := p.opts.FailModels[model]
	if !ok {
		rate = p.opts.FailRate
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	d := time.Duration(float64(p.opts.Median) * math.Exp(p.opts.Sigma*p.rng.NormFloat64()))
	fail := p.rng.Float64() < rate
	return d, fail, p.opts.Replies[p.rng.IntN(len(p.opts.Replies))]
}

// Complete waits the drawn latency (or until ctx ends) and returns a canned reply.
func (p *Provider) Complete(ctx context.Context, m ai.ModelSpec, req ai.Request) (ai.Reply, error) {
	d, fail, text := p.draw(m.ID)
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ai.Reply{}, fmt.Errorf("%w: %w", ai.ErrUnavailable, ctx.Err())
	case <-t.C:
	}
	if fail {
		return ai.Reply{}, fmt.Errorf("%w: fake 429 from %s", ai.ErrUnavailable, m.ID)
	}
	return ai.Reply{Bubbles: ai.ParseLines(text), Raw: text, ServedBy: "fake",
		Usage: ai.Usage{InputTokens: 1300, OutputTokens: 12, CacheReadTokens: 1000}}, nil
}
