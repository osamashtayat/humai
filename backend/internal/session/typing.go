package session

import (
	"time"

	"github.com/osamashtayat/humai/backend/internal/protocol"
)

// Typing normalization (plan §0.2-4): a human's raw typing signals (start, pause, delete, stop without sending) are
// reshaped so the partner sees the same kind of stream a bot produces.
const (
	typingDebounce = 300 * time.Millisecond  // a start that stops sooner never shows
	typingMinShown = 1200 * time.Millisecond // once shown, the indicator stays at least this long
	typingIdle     = 5 * time.Second         // no fresh start for this long counts as a stop
)

// typingNormalizer turns one seat's raw signals into the partner_typing events its partner sees. It is driven by the
// room goroutine with explicit times, so it needs no lock and no timers of its own: the room asks next() when to call
// tick() again.
type typingNormalizer struct {
	clientTyping bool
	lastStart    time.Time // last start (or refresh) from the client
	pendingAt    time.Time // when a debounced start shows; zero if none pending
	shown        bool
	shownAt      time.Time
	stopAt       time.Time // when a shown indicator goes off; zero if not scheduled
}

func (t *typingNormalizer) start(now time.Time) {
	t.clientTyping = true
	t.lastStart = now
	t.stopAt = time.Time{}
	if !t.shown && t.pendingAt.IsZero() {
		t.pendingAt = now.Add(typingDebounce)
	}
}

func (t *typingNormalizer) stop(now time.Time) {
	t.clientTyping = false
	t.pendingAt = time.Time{}
	if t.shown && t.stopAt.IsZero() {
		t.stopAt = later(now, t.shownAt.Add(typingMinShown))
	}
}

// message: the seat's message was relayed. The indicator goes off at once, before the message, as a bot's does.
func (t *typingNormalizer) message() []protocol.TypingState {
	t.clientTyping = false
	t.pendingAt = time.Time{}
	t.stopAt = time.Time{}
	if t.shown {
		t.shown = false
		return []protocol.TypingState{protocol.TypingStop}
	}
	return nil
}

// tick returns the events due at now.
func (t *typingNormalizer) tick(now time.Time) []protocol.TypingState {
	var out []protocol.TypingState
	if !t.pendingAt.IsZero() && !now.Before(t.pendingAt) {
		t.pendingAt = time.Time{}
		t.shown, t.shownAt = true, now
		out = append(out, protocol.TypingStart)
	}
	if t.shown && t.clientTyping && !now.Before(t.lastStart.Add(typingIdle)) {
		t.stop(now)
	}
	if t.shown && !t.stopAt.IsZero() && !now.Before(t.stopAt) {
		t.shown, t.stopAt = false, time.Time{}
		out = append(out, protocol.TypingStop)
	}
	return out
}

// next is when tick has something to do; zero if nothing is scheduled.
func (t *typingNormalizer) next() time.Time {
	var n time.Time
	n = earliest(n, t.pendingAt)
	n = earliest(n, t.stopAt)
	if t.shown && t.clientTyping {
		n = earliest(n, t.lastStart.Add(typingIdle))
	}
	return n
}

// reset drops everything without emitting (the seat left the chat).
func (t *typingNormalizer) reset() { *t = typingNormalizer{} }

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// earliest returns the earlier non-zero time.
func earliest(a, b time.Time) time.Time {
	switch {
	case a.IsZero():
		return b
	case b.IsZero():
		return a
	case b.Before(a):
		return b
	}
	return a
}
