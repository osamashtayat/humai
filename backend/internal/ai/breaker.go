package ai

import (
	"sync"
	"time"
)

// Breaker settings (plan §4.1).
const (
	breakerWindow      = 20               // recent calls looked at
	breakerMinCalls    = 10               // calls needed before the failure rate counts
	breakerFailRate    = 0.5              // open at ≥ 50% failures over the window
	breakerConsecutive = 5                // or at 5 failures in a row
	breakerOpenFor     = 30 * time.Second // then one half-open probe
)

type breakerState uint8

const (
	closed breakerState = iota
	open
	halfOpen
)

// breaker is one model's circuit breaker. Many rooms call through it at once, so it holds a small mutex around
// its counters (plan §3: mutexes only for small counters); nothing slow happens under the lock.
type breaker struct {
	mu        sync.Mutex
	state     breakerState
	results   [breakerWindow]bool // true = failure
	n, next   int
	streak    int
	openUntil time.Time
	probing   bool
}

// allow reports whether a call may go to this model now. In half-open state exactly one probe is let through.
func (b *breaker) allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.state {
	case open:
		if now.Before(b.openUntil) {
			return false
		}
		b.state = halfOpen
		b.probing = false
		fallthrough
	case halfOpen:
		if b.probing {
			return false
		}
		b.probing = true
		return true
	}
	return true
}

// healthy is allow without taking the half-open probe: used when choosing a model for a new room.
func (b *breaker) healthy(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state == closed || (b.state == open && !now.Before(b.openUntil))
}

func (b *breaker) record(now time.Time, failed bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == halfOpen {
		b.probing = false
		if failed {
			b.trip(now)
		} else {
			b.reset()
		}
		return
	}
	b.results[b.next] = failed
	b.next = (b.next + 1) % breakerWindow
	b.n = min(b.n+1, breakerWindow)
	if failed {
		b.streak++
	} else {
		b.streak = 0
	}
	fails := 0
	for i := range b.n {
		if b.results[i] {
			fails++
		}
	}
	if b.streak >= breakerConsecutive || (b.n >= breakerMinCalls && float64(fails)/float64(b.n) >= breakerFailRate) {
		b.trip(now)
	}
}

// release frees a half-open probe slot without a verdict (the caller cancelled).
func (b *breaker) release() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.probing = false
}

func (b *breaker) trip(now time.Time) {
	b.state = open
	b.openUntil = now.Add(breakerOpenFor)
}

// reset closes the breaker and forgets its window. The caller holds b.mu, so the mutex itself is left alone.
func (b *breaker) reset() {
	b.state = closed
	b.results = [breakerWindow]bool{}
	b.n, b.next, b.streak = 0, 0, 0
	b.openUntil = time.Time{}
	b.probing = false
}

func (b *breaker) isOpen() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state != closed
}
