package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sync/atomic"
	"time"
)

// DefaultTimeout bounds one model call (plan §4.1: 2.5 s). The bot's 0.8–1.8 s reading pause hides most of it.
const DefaultTimeout = 2500 * time.Millisecond

// Router routes bot turns to models. It is safe for concurrent use by every room.
type Router struct {
	models    []ModelSpec
	providers map[string]Provider // by ModelSpec.Provider
	breakers  map[string]*breaker // by model id
	stats     map[string]*modelStats
	timeout   time.Duration
	now       func() time.Time
	log       *slog.Logger
	onSpend   func(usd float64)
}

type modelStats struct {
	calls, failures, failovers atomic.Int64
	microUSD                   atomic.Int64
}

// RouterOptions configures NewRouter. Timeout and Now default to DefaultTimeout and time.Now.
type RouterOptions struct {
	Models    []ModelSpec
	Providers map[string]Provider
	Timeout   time.Duration
	Now       func() time.Time
	Logger    *slog.Logger
	// OnSpend gets the cost of every reply (the budget guard, BE-09). It must be quick and safe for concurrent use.
	OnSpend func(usd float64)
}

// NewRouter checks that every model has a provider.
func NewRouter(o RouterOptions) (*Router, error) {
	if err := ValidateModels(o.Models); err != nil {
		return nil, err
	}
	r := &Router{models: o.Models, providers: o.Providers, timeout: o.Timeout, now: o.Now, log: o.Logger, onSpend: o.OnSpend,
		breakers: map[string]*breaker{}, stats: map[string]*modelStats{}}
	if r.timeout <= 0 {
		r.timeout = DefaultTimeout
	}
	if r.now == nil {
		r.now = time.Now
	}
	if r.log == nil {
		r.log = slog.New(slog.DiscardHandler)
	}
	for _, m := range o.Models {
		if o.Providers[m.Provider] == nil {
			return nil, fmt.Errorf("ai: no provider %q for model %q", m.Provider, m.ID)
		}
		r.breakers[m.ID] = &breaker{}
		r.stats[m.ID] = &modelStats{}
	}
	return r, nil
}

// Pick chooses the model for a new room, by weight among models whose breaker isn't open (plan §4.1: once per
// room, so the persona's voice stays the same). rng belongs to the caller.
func (r *Router) Pick(rng *rand.Rand) (string, error) {
	return r.pick(rng, nil)
}

func (r *Router) pick(rng *rand.Rand, exclude map[string]bool) (string, error) {
	now := r.now()
	total := 0
	for _, m := range r.models {
		if !exclude[m.ID] && r.breakers[m.ID].healthy(now) {
			total += m.Weight
		}
	}
	if total == 0 {
		return "", ErrNoModel
	}
	n := rng.IntN(total)
	for _, m := range r.models {
		if exclude[m.ID] || !r.breakers[m.ID].healthy(now) {
			continue
		}
		if n < m.Weight {
			return m.ID, nil
		}
		n -= m.Weight
	}
	return "", ErrNoModel
}

// Complete asks modelID for the next bot turn. On a failure that warrants it (unavailable, refused, invalid
// output) it records the failure on that model's breaker and tries once more on another healthy model chosen by
// weight. A cancelled ctx (the player interrupted, the round ended) aborts the call and counts against nobody.
func (r *Router) Complete(ctx context.Context, modelID string, req Request, rng *rand.Rand) (Reply, error) {
	if err := req.Validate(); err != nil {
		return Reply{}, err
	}
	if req.MaxOut <= 0 {
		req.MaxOut = DefaultMaxOut
	}
	tried := map[string]bool{}
	first := modelID
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt == 1 {
			next, err := r.pick(rng, tried)
			if err != nil {
				return Reply{}, errors.Join(lastErr, err)
			}
			r.stats[first].failovers.Add(1) // counted when the retry starts, whether or not it succeeds
			modelID = next
		}
		tried[modelID] = true
		reply, err := r.call(ctx, modelID, req)
		if err == nil {
			reply.FailedOver = modelID != first
			return reply, nil
		}
		if ctx.Err() != nil || !failsOver(err) {
			return Reply{}, err
		}
		lastErr = err
	}
	return Reply{}, lastErr
}

func (r *Router) call(ctx context.Context, modelID string, req Request) (Reply, error) {
	spec, ok := r.spec(modelID)
	if !ok {
		return Reply{}, fmt.Errorf("%w: unknown model %q", ErrNoModel, modelID)
	}
	b := r.breakers[modelID]
	ok, probe := b.allow(r.now())
	if !ok {
		return Reply{}, fmt.Errorf("%w: %s breaker open", ErrUnavailable, modelID)
	}
	st := r.stats[modelID]
	st.calls.Add(1)

	cctx, cancel := context.WithTimeout(ctx, r.timeout)
	reply, err := r.providers[spec.Provider].Complete(cctx, spec, req)
	timedOut := errors.Is(cctx.Err(), context.DeadlineExceeded) // read before cancel, which sets Canceled
	cancel()
	if err == nil && len(reply.Bubbles) == 0 {
		err = ErrInvalidOutput
	}
	switch {
	case ctx.Err() != nil: // the caller gave up: not the model's fault, and not a success either
		b.release(probe)
		return Reply{}, ctx.Err()
	case err != nil:
		if timedOut && !errors.Is(err, ErrUnavailable) {
			err = fmt.Errorf("%w: timeout after %s: %w", ErrUnavailable, r.timeout, err)
		}
		if failsOver(err) {
			b.record(r.now(), true, probe)
			st.failures.Add(1)
		} else {
			b.release(probe) // our own bad request says nothing about the model's health
		}
		r.log.Warn("model call failed", "model", modelID, "err", err) // errors never carry player text
		return Reply{}, err
	}
	b.record(r.now(), false, probe)
	reply.Model = modelID
	st.microUSD.Add(int64(reply.Usage.CostUSD * 1e6))
	if r.onSpend != nil {
		r.onSpend(reply.Usage.CostUSD)
	}
	return reply, nil
}

func (r *Router) spec(id string) (ModelSpec, bool) {
	for _, m := range r.models {
		if m.ID == id {
			return m, true
		}
	}
	return ModelSpec{}, false
}

func failsOver(err error) bool {
	return errors.Is(err, ErrUnavailable) || errors.Is(err, ErrRefused) || errors.Is(err, ErrInvalidOutput)
}

// ModelStats is a snapshot for /metrics.
type ModelStats struct {
	Calls, Failures, Failovers int64
	CostUSD                    float64
	BreakerOpen                bool
}

// Stats returns per-model counters; safe from any goroutine.
func (r *Router) Stats() map[string]ModelStats {
	out := make(map[string]ModelStats, len(r.models))
	for _, m := range r.models {
		s := r.stats[m.ID]
		out[m.ID] = ModelStats{Calls: s.calls.Load(), Failures: s.failures.Load(), Failovers: s.failovers.Load(),
			CostUSD: float64(s.microUSD.Load()) / 1e6, BreakerOpen: r.breakers[m.ID].isOpen()}
	}
	return out
}
