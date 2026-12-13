package ratelimit

import (
	"sync"
	"time"
)

// Limits defaults (plan §5.2, BE-17).
const (
	DefaultRoundsPerHour = 30
	DefaultBlockFor      = 24 * time.Hour
	sweepEvery           = time.Minute
)

// LimitsOptions tunes Limits. Zero values take the defaults.
type LimitsOptions struct {
	RoundsPerHour int           // rounds a client IP hash may start per hour, all at once or spread out
	BlockFor      time.Duration // how long Block keeps a hash out (BE-18 reports)
	Now           func() time.Time
}

// Limits holds the per-client limits shared by every connection of one IP hash: rounds per hour on find_session and
// the temporary block list. It is safe for concurrent use. Everything lives in RAM, keyed by the salted hash, and is
// forgotten once it no longer limits anything; nothing about the address is ever written.
type Limits struct {
	perHour  int
	blockFor time.Duration
	now      func() time.Time

	mu        sync.Mutex
	rounds    map[uint64]*Bucket
	blocked   map[uint64]time.Time // hash → until
	lastSweep time.Time
}

// NewLimits returns empty limits.
func NewLimits(o LimitsOptions) *Limits {
	if o.RoundsPerHour <= 0 {
		o.RoundsPerHour = DefaultRoundsPerHour
	}
	if o.BlockFor <= 0 {
		o.BlockFor = DefaultBlockFor
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Limits{perHour: o.RoundsPerHour, blockFor: o.BlockFor, now: o.Now,
		rounds: map[uint64]*Bucket{}, blocked: map[uint64]time.Time{}}
}

// StartRound takes one round for hash. When the hash is blocked or out of rounds it returns false and how long until
// it may try again. Skipped and abandoned rounds keep their token, so Skip can't be used to drain the AI budget.
func (l *Limits) StartRound(hash uint64) (retryAfter time.Duration, ok bool) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now)
	if until, ok := l.blocked[hash]; ok && now.Before(until) {
		return until.Sub(now), false
	}
	b := l.rounds[hash]
	if b == nil {
		b = NewBucket(float64(l.perHour)/3600, l.perHour)
		l.rounds[hash] = b
	}
	if !b.Allow(now) {
		return b.Wait(now), false
	}
	return 0, true
}

// CancelRound gives back the round StartRound took when no round came of it (cancel_search, or the tab closed
// while searching).
func (l *Limits) CancelRound(hash uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b := l.rounds[hash]; b != nil {
		b.Refund()
	}
}

// Block keeps hash from starting rounds for BlockFor (or extends a running block to that).
func (l *Limits) Block(hash uint64) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if until := now.Add(l.blockFor); until.After(l.blocked[hash]) {
		l.blocked[hash] = until
	}
}

// Blocked reports whether hash is blocked now, and for how much longer.
func (l *Limits) Blocked(hash uint64) (time.Duration, bool) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if until, ok := l.blocked[hash]; ok && now.Before(until) {
		return until.Sub(now), true
	}
	return 0, false
}

// Counts returns how many hashes are tracked and how many are blocked, for /metrics.
func (l *Limits) Counts() (tracked, blocked int) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sweep(now)
	return len(l.rounds), len(l.blocked)
}

// sweep forgets full buckets and expired blocks, at most once a minute. The caller holds mu.
func (l *Limits) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < sweepEvery {
		return
	}
	l.lastSweep = now
	for h, b := range l.rounds {
		if b.Full(now) {
			delete(l.rounds, h)
		}
	}
	for h, until := range l.blocked {
		if !now.Before(until) {
			delete(l.blocked, h)
		}
	}
}
