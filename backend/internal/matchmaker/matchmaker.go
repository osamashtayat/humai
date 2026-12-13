package matchmaker

import (
	"container/list"
	"context"
	"errors"
	"math/rand/v2"
	"sync/atomic"
	"time"
)

// Target is who a ticket is meant to meet.
type Target uint8

const (
	TargetHuman Target = iota + 1
	TargetAI
)

func (t Target) String() string {
	switch t {
	case TargetHuman:
		return "human"
	case TargetAI:
		return "ai"
	}
	return "unknown"
}

// Ticket is one player asking for a round. ID must be unique among live tickets.
type Ticket struct {
	ID     uint64
	IPHash uint64
}

// Outcome is the single result for a ticket, or for two tickets in a human pair.
type Outcome struct {
	// Partner is TargetHuman for a human pair (A and B), TargetAI for an AI round (A only).
	Partner Target
	A, B    Ticket
	// Intended is what the matchmaker aimed for: TargetHuman with Partner TargetAI means the ticket fell back.
	Intended Target
	// RevealAt is the earliest time match_found may be sent. It may be in the past.
	RevealAt time.Time
	// QueuedAt is when A (and B) entered the matchmaker, for wait_ms in analytics.
	QueuedAtA, QueuedAtB time.Time
}

// FellBack reports an AI round that was meant to be human.
func (o Outcome) FellBack() bool { return o.Partner == TargetAI && o.Intended == TargetHuman }

// Sink receives every outcome. Matched runs on the matchmaker goroutine and must not block: the session layer
// starts a room goroutine or posts to an inbox and returns.
type Sink interface {
	Matched(Outcome)
}

// ErrStopped is returned by Enqueue once the matchmaker stops admitting (shutdown) or has stopped.
var ErrStopped = errors.New("matchmaker: not admitting")

// Config tunes the matchmaker. Zero values take the defaults below.
type Config struct {
	TargetShare float64 // AI_TARGET_SHARE, 0..1 (D1: 0.5)
	FallbackMin time.Duration
	FallbackMax time.Duration
	RevealMin   time.Duration // seed for the reveal histogram until real data exists
	RevealMax   time.Duration
	LookAhead   int     // how many queued tickets a newcomer may skip over (same-IP guard)
	EWMAAlpha   float64 // weight of the newest fallback observation in f
	Rand        *rand.Rand
}

const (
	DefaultFallbackMin = 5 * time.Second
	DefaultFallbackMax = 10 * time.Second
	DefaultRevealMin   = 2 * time.Second
	DefaultRevealMax   = 5 * time.Second
	DefaultLookAhead   = 8
	DefaultEWMAAlpha   = 0.05
	inboxSize          = 1024
	histogramSize      = 512
	histogramMinData   = 20
)

// Matchmaker is the queue actor. Create it with New, start Run in a goroutine, then call the other methods from
// any goroutine.
type Matchmaker struct {
	sink Sink

	enqueue  chan request
	cancel   chan uint64
	expire   chan uint64
	requeue  chan request
	setShare chan float64

	stopping atomic.Bool
	done     chan struct{}

	queueLen atomic.Int64
	humanRds atomic.Int64 // player-rounds with a human partner (a pair counts 2)
	aiRds    atomic.Int64

	// Owned by Run.
	cfg   Config
	rng   *rand.Rand
	queue list.List                // of *waiting, head = oldest
	byID  map[uint64]*list.Element // ticket id → queue element
	f     float64                  // EWMA of fallbacks among human-target tickets
	hist  histogram
}

type request struct {
	t        Ticket
	queuedAt time.Time
}

type waiting struct {
	t        Ticket
	queuedAt time.Time
	revealAt time.Time
	timer    *time.Timer
}

// New returns a matchmaker that reports to sink.
func New(cfg Config, sink Sink) *Matchmaker {
	if cfg.FallbackMin <= 0 {
		cfg.FallbackMin = DefaultFallbackMin
	}
	if cfg.FallbackMax < cfg.FallbackMin {
		cfg.FallbackMax = max(DefaultFallbackMax, cfg.FallbackMin)
	}
	if cfg.RevealMin <= 0 {
		cfg.RevealMin = DefaultRevealMin
	}
	if cfg.RevealMax < cfg.RevealMin {
		cfg.RevealMax = max(DefaultRevealMax, cfg.RevealMin)
	}
	if cfg.LookAhead <= 0 {
		cfg.LookAhead = DefaultLookAhead
	}
	if cfg.EWMAAlpha <= 0 || cfg.EWMAAlpha > 1 {
		cfg.EWMAAlpha = DefaultEWMAAlpha
	}
	cfg.TargetShare = clamp01(cfg.TargetShare)
	rng := cfg.Rand
	if rng == nil {
		rng = rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	}
	return &Matchmaker{
		sink:     sink,
		enqueue:  make(chan request, inboxSize),
		cancel:   make(chan uint64, inboxSize),
		expire:   make(chan uint64, inboxSize),
		requeue:  make(chan request, inboxSize),
		setShare: make(chan float64, 1),
		done:     make(chan struct{}),
		cfg:      cfg,
		rng:      rng,
		byID:     make(map[uint64]*list.Element),
		hist:     histogram{samples: make([]time.Duration, 0, histogramSize)},
	}
}

// Enqueue asks for a round. The outcome arrives later through the Sink, exactly once, unless the ticket is
// cancelled first. It blocks only if the inbox is full (admission keeps it from growing without limit).
func (m *Matchmaker) Enqueue(ctx context.Context, t Ticket) error {
	return m.send(ctx, m.enqueue, request{t: t, queuedAt: time.Now()})
}

// Cancel removes a waiting ticket (cancel_search, or the socket closed). A ticket already matched is not affected:
// the session layer treats a player who leaves before match_found like a closed tab and calls Requeue for the
// partner (plan §3.2).
func (m *Matchmaker) Cancel(id uint64) {
	select {
	case m.cancel <- id:
	case <-m.done:
	}
}

// Requeue puts a human-target ticket back at the head of the queue, keeping its original queue time (from the
// Outcome), so its fallback deadline and reveal time count from when the player first asked. The session layer
// calls it for the survivor of a ghost match, which never notices. If that deadline has passed, it falls back to
// AI at once.
func (m *Matchmaker) Requeue(ctx context.Context, t Ticket, queuedAt time.Time) error {
	select {
	case m.requeue <- request{t: t, queuedAt: queuedAt}:
		return nil
	case <-m.done:
		return ErrStopped
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SetTargetShare changes the AI target share (the budget guard, BE-09, lowers it toward 0). The latest call wins.
func (m *Matchmaker) SetTargetShare(share float64) {
	share = clamp01(share)
	for {
		select {
		case m.setShare <- share:
			return
		case <-m.done:
			return
		default:
			select { // replace a value Run hasn't picked up yet
			case <-m.setShare:
			default:
			}
		}
	}
}

// StopAdmitting makes Enqueue return ErrStopped (the player sees server.busy). Waiting tickets still get outcomes.
// It has the shutdown hook signature.
func (m *Matchmaker) StopAdmitting(context.Context) error {
	m.stopping.Store(true)
	return nil
}

// Stats is a snapshot for /metrics (BE-19).
type Stats struct {
	QueueLen    int64
	HumanRounds int64   // player-rounds with a human partner
	AIRounds    int64   // player-rounds with an AI partner
	RealAIShare float64 // AIRounds / all; 0 before any round
}

// Stats returns counters; safe from any goroutine.
func (m *Matchmaker) Stats() Stats {
	h, a := m.humanRds.Load(), m.aiRds.Load()
	s := Stats{QueueLen: m.queueLen.Load(), HumanRounds: h, AIRounds: a}
	if h+a > 0 {
		s.RealAIShare = float64(a) / float64(h+a)
	}
	return s
}

func (m *Matchmaker) send(ctx context.Context, ch chan request, r request) error {
	if m.stopping.Load() {
		return ErrStopped
	}
	select {
	case ch <- r:
		return nil
	case <-m.done:
		return ErrStopped
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Run owns the queue until ctx ends. Tickets still waiting then get no outcome: the server is going away.
func (m *Matchmaker) Run(ctx context.Context) {
	defer close(m.done)
	defer m.stopTimers()
	for {
		select {
		case r := <-m.enqueue:
			m.add(r)
		case r := <-m.requeue:
			m.readd(r)
		case id := <-m.cancel:
			m.remove(id)
		case id := <-m.expire:
			m.fallback(id)
		case s := <-m.setShare:
			m.cfg.TargetShare = s
		case <-ctx.Done():
			return
		}
	}
}

func (m *Matchmaker) add(r request) {
	if _, dup := m.byID[r.t.ID]; dup {
		return // a ticket is in the queue at most once
	}
	revealAt := r.queuedAt.Add(m.hist.sample(m.rng, m.cfg.RevealMin, m.cfg.RevealMax))
	if m.rng.Float64() < m.pAI() {
		m.emit(Outcome{Partner: TargetAI, A: r.t, Intended: TargetAI, RevealAt: revealAt, QueuedAtA: r.queuedAt})
		return
	}
	if m.pair(r.t, r.queuedAt, revealAt) {
		return
	}
	deadline := r.queuedAt.Add(m.uniform(m.cfg.FallbackMin, m.cfg.FallbackMax))
	m.wait(r.t, r.queuedAt, deadline, revealAt, false)
}

func (m *Matchmaker) readd(r request) {
	if _, dup := m.byID[r.t.ID]; dup {
		return
	}
	revealAt := r.queuedAt.Add(m.hist.sample(m.rng, m.cfg.RevealMin, m.cfg.RevealMax))
	if m.pair(r.t, r.queuedAt, revealAt) {
		return
	}
	deadline := r.queuedAt.Add(m.uniform(m.cfg.FallbackMin, m.cfg.FallbackMax))
	m.wait(r.t, r.queuedAt, deadline, revealAt, true)
}

// pair matches t with the oldest compatible waiting ticket within LookAhead, and reports whether it did.
func (m *Matchmaker) pair(t Ticket, queuedAt, revealAt time.Time) bool {
	i := 0
	for e := m.queue.Front(); e != nil && i < m.cfg.LookAhead; e, i = e.Next(), i+1 {
		w := e.Value.(*waiting)
		if w.t.IPHash == t.IPHash {
			continue
		}
		m.unlink(e)
		// Record the wait each player will see (pairing time or the reveal floor, whichever is later), so AI
		// reveals are drawn from exactly what human matches look like.
		shown := later(time.Now(), later(w.revealAt, revealAt))
		m.hist.add(shown.Sub(w.queuedAt))
		m.hist.add(shown.Sub(queuedAt))
		m.observe(false)
		m.observe(false)
		m.emit(Outcome{Partner: TargetHuman, A: w.t, B: t, Intended: TargetHuman,
			RevealAt: later(w.revealAt, revealAt), QueuedAtA: w.queuedAt, QueuedAtB: queuedAt})
		return true
	}
	return false
}

func (m *Matchmaker) wait(t Ticket, queuedAt, deadline, revealAt time.Time, front bool) {
	w := &waiting{t: t, queuedAt: queuedAt, revealAt: revealAt}
	var e *list.Element
	if front {
		e = m.queue.PushFront(w)
	} else {
		e = m.queue.PushBack(w)
	}
	m.byID[t.ID] = e
	m.queueLen.Store(int64(m.queue.Len()))
	id := t.ID
	w.timer = time.AfterFunc(time.Until(deadline), func() {
		select {
		case m.expire <- id:
		case <-m.done:
		}
	})
}

func (m *Matchmaker) remove(id uint64) {
	if e, ok := m.byID[id]; ok {
		m.unlink(e)
	}
}

// fallback gives an expired human-target ticket an AI partner. A timer that fires after the ticket was paired or
// cancelled finds nothing and does nothing.
func (m *Matchmaker) fallback(id uint64) {
	e, ok := m.byID[id]
	if !ok {
		return
	}
	w := e.Value.(*waiting)
	m.unlink(e)
	m.observe(true)
	m.emit(Outcome{Partner: TargetAI, A: w.t, Intended: TargetHuman, RevealAt: w.revealAt, QueuedAtA: w.queuedAt})
}

func (m *Matchmaker) unlink(e *list.Element) {
	w := e.Value.(*waiting)
	w.timer.Stop()
	m.queue.Remove(e)
	delete(m.byID, w.t.ID)
	m.queueLen.Store(int64(m.queue.Len()))
}

func (m *Matchmaker) emit(o Outcome) {
	if o.Partner == TargetHuman {
		m.humanRds.Add(2)
	} else {
		m.aiRds.Add(1)
	}
	m.sink.Matched(o)
}

func (m *Matchmaker) stopTimers() {
	for e := m.queue.Front(); e != nil; e = e.Next() {
		e.Value.(*waiting).timer.Stop()
	}
}

// observe feeds one human-target ticket's fate into f.
func (m *Matchmaker) observe(fellBack bool) {
	x := 0.0
	if fellBack {
		x = 1
	}
	m.f += m.cfg.EWMAAlpha * (x - m.f)
}

// pAI is the chance a new ticket targets AI so that the real share p + (1−p)·f stays at the target (plan §0.2-2).
func (m *Matchmaker) pAI() float64 {
	if m.f >= 1 {
		return 0
	}
	return clamp01((m.cfg.TargetShare - m.f) / (1 - m.f))
}

func (m *Matchmaker) uniform(lo, hi time.Duration) time.Duration {
	if hi <= lo {
		return lo
	}
	return lo + time.Duration(m.rng.Int64N(int64(hi-lo)))
}

// histogram keeps the most recent real human match waits; sampling one at random reproduces their distribution.
type histogram struct {
	samples []time.Duration
	next    int
}

func (h *histogram) add(d time.Duration) {
	if len(h.samples) < cap(h.samples) {
		h.samples = append(h.samples, d)
		return
	}
	h.samples[h.next] = d
	h.next = (h.next + 1) % len(h.samples)
}

func (h *histogram) sample(rng *rand.Rand, seedMin, seedMax time.Duration) time.Duration {
	if len(h.samples) < histogramMinData {
		return seedMin + time.Duration(rng.Int64N(int64(seedMax-seedMin)+1))
	}
	return h.samples[rng.IntN(len(h.samples))]
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func clamp01(x float64) float64 { return min(1, max(0, x)) }
