package main

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// stats collects what every client saw. Counters are atomics; the maps and the latency samples share one mutex.
type stats struct {
	dials, dialFailures              atomic.Int64
	open, searching, inRound         atomic.Int64 // gauges
	humanRounds, aiRounds            atomic.Int64
	sent, received                   atomic.Int64
	earlyVotes, leaves, guesses      atomic.Int64
	drops, resumesOK, resumesExpired atomic.Int64
	queueTimeouts, unexpectedCloses  atomic.Int64

	mu       sync.Mutex
	errors   map[string]int64 // error{code} by code, plus local failures ("dial", "decode", …)
	rejected map[string]int64 // message_rejected by code
	relay    []time.Duration
}

// maxRelaySamples bounds memory: a 10-minute run at 6k clients sends a few hundred thousand messages.
const maxRelaySamples = 2_000_000

func newStats() *stats {
	return &stats{errors: map[string]int64{}, rejected: map[string]int64{}}
}

func (s *stats) error(code string) {
	s.mu.Lock()
	s.errors[code]++
	s.mu.Unlock()
}

func (s *stats) reject(code string) {
	s.mu.Lock()
	s.rejected[code]++
	s.mu.Unlock()
}

func (s *stats) addRelay(d time.Duration) {
	s.mu.Lock()
	if len(s.relay) < maxRelaySamples {
		s.relay = append(s.relay, d)
	}
	s.mu.Unlock()
}

// latency is a percentile summary.
type latency struct {
	N                  int
	P50, P95, P99, Max time.Duration
}

func summarize(samples []time.Duration) latency {
	if len(samples) == 0 {
		return latency{}
	}
	s := slices.Clone(samples)
	slices.Sort(s)
	at := func(p float64) time.Duration { return s[min(len(s)-1, int(p*float64(len(s))))] }
	return latency{N: len(s), P50: at(0.50), P95: at(0.95), P99: at(0.99), Max: s[len(s)-1]}
}

// snapshot copies the maps and summarizes the latency samples.
func (s *stats) snapshot() (errs, rejected map[string]int64, relay latency) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.errors), maps.Clone(s.rejected), summarize(s.relay)
}

// relayTracker measures human↔human relay latency: the sender notes when it sent a message, the receiver when the
// partner's chat_message arrived, matched by round id and the server's message id (the sender learns the id from its
// message_ack, which the server sends after relaying, so either side can come second). Both clients run in this
// process, so one clock serves both. The figure includes the loopback or LAN hop on each side: an upper bound of the
// server-side relay time.
type relayTracker struct {
	st *stats
	mu sync.Mutex
	m  map[string]relayEntry
}

type relayEntry struct{ sent, recv time.Time }

func newRelayTracker(st *stats) *relayTracker {
	return &relayTracker{st: st, m: map[string]relayEntry{}}
}

func (t *relayTracker) sent(key string, at time.Time) { t.note(key, relayEntry{sent: at}) }
func (t *relayTracker) recv(key string, at time.Time) { t.note(key, relayEntry{recv: at}) }

func (t *relayTracker) note(key string, e relayEntry) {
	t.mu.Lock()
	old, ok := t.m[key]
	if !ok {
		t.m[key] = e
		t.mu.Unlock()
		return
	}
	delete(t.m, key)
	t.mu.Unlock()
	if e.sent.IsZero() {
		e.sent = old.sent
	} else {
		e.recv = old.recv
	}
	if !e.sent.IsZero() && !e.recv.IsZero() {
		t.st.addRelay(max(0, e.recv.Sub(e.sent)))
	}
}

// forget drops entries whose other half will never come (messages to a bot, or not delivered after an early vote).
func (t *relayTracker) forget(keys []string) {
	t.mu.Lock()
	for _, k := range keys {
		delete(t.m, k)
	}
	t.mu.Unlock()
}

func (t *relayTracker) pending() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.m)
}
