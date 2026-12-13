package ratelimit

import "time"

// Bucket is a token bucket: it holds up to Burst tokens and refills at Rate tokens per second. It is not safe for
// concurrent use; each bucket has one owning goroutine (a connection's read pump, for example). The caller passes
// the time, so tests need no clock.
type Bucket struct {
	rate, burst float64
	tokens      float64
	last        time.Time
}

// NewBucket returns a full bucket.
func NewBucket(ratePerSec float64, burst int) *Bucket {
	return &Bucket{rate: ratePerSec, burst: float64(burst), tokens: float64(burst)}
}

// Allow takes one token if there is one.
func (b *Bucket) Allow(now time.Time) bool {
	if !b.last.IsZero() {
		if d := now.Sub(b.last).Seconds(); d > 0 {
			b.tokens = min(b.burst, b.tokens+d*b.rate)
		}
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// Wait is how long until Allow would succeed: 0 when a token is there now.
func (b *Bucket) Wait(now time.Time) time.Duration {
	t := b.peek(now)
	if t >= 1 {
		return 0
	}
	if b.rate <= 0 {
		return time.Duration(1<<63 - 1)
	}
	return time.Duration((1 - t) / b.rate * float64(time.Second))
}

// Refund gives back one token taken for something that didn't happen, up to Burst.
func (b *Bucket) Refund() { b.tokens = min(b.burst, b.tokens+1) }

// Full reports whether the bucket has refilled completely, so its owner can forget it.
func (b *Bucket) Full(now time.Time) bool { return b.peek(now) >= b.burst }

func (b *Bucket) peek(now time.Time) float64 {
	t := b.tokens
	if !b.last.IsZero() {
		if d := now.Sub(b.last).Seconds(); d > 0 {
			t = min(b.burst, t+d*b.rate)
		}
	}
	return t
}
