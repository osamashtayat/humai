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

// allow reports whether a call may go to this model now, and whether that call is the half-open probe. In
// half-open state exactly one probe is let through; only the probe's result decides the breaker's next state, so a
// call that started before the breaker tripped can't close or re-open it when it finally returns.
func (b *breaker) allow(now time.Time) (ok, probe bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.state {
	case open:
		if now.Before(b.openUntil) {
			return false, false
		}
		b.state = halfOpen
		b.probing = false
		fallthrough
	case halfOpen:
		if b.probing {
			return false, false
		}
		b.probing = true
		return true, true
	}
	return true, false
}

// healthy is allow without taking the half-open probe: used when choosing a model for a new room.
func (b *breaker) healthy(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state == closed || (b.state == open && !now.Before(b.openUntil))
}

// record counts a call's result. probe is what allow returned for that call.
func (b *breaker) record(now time.Time, failed, probe bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if probe {
		if b.state != halfOpen {
			return
		}
		b.probing = false
		if failed {
			b.trip(now)
		} else {
			b.reset()
		}
		return
	}
	if b.state != closed { // a stale call from before the breaker tripped: the probe decides, not this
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

// release ends a call without a verdict on the model (the caller cancelled, or the request was our fault). If it
// was the probe, the slot frees up so the next call can probe.
func (b *breaker) release(probe bool) {
	if !probe {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == halfOpen {
		b.probing = false
	}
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
