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
