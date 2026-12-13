package fake

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/osamashtayat/humai/backend/internal/ai"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

var spec = ai.ModelSpec{ID: "fake-a"}

func TestRepliesAfterLatency(t *testing.T) {
	p := New(Options{Median: 5 * time.Millisecond, Sigma: 0.01, Seed: 1})
	start := time.Now()
	r, err := p.Complete(context.Background(), spec, ai.Request{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Bubbles) == 0 || len(r.Bubbles) > ai.MaxBubbles {
		t.Fatalf("bubbles %q", r.Bubbles)
	}
	if time.Since(start) < 4*time.Millisecond {
		t.Fatal("replied before its latency")
	}
}

func TestFailRate(t *testing.T) {
	p := New(Options{Median: time.Microsecond, FailRate: 1})
	if _, err := p.Complete(context.Background(), spec, ai.Request{}); !errors.Is(err, ai.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

// FailModels makes one model fail while the others answer (the load test's failing-model scenario).
func TestFailModels(t *testing.T) {
	p := New(Options{Median: time.Microsecond, FailModels: map[string]float64{"down": 1}})
	if _, err := p.Complete(context.Background(), ai.ModelSpec{ID: "down"}, ai.Request{}); !errors.Is(err, ai.ErrUnavailable) {
		t.Fatalf("down: err = %v", err)
	}
	if _, err := p.Complete(context.Background(), spec, ai.Request{}); err != nil {
		t.Fatalf("%s: err = %v", spec.ID, err)
	}
}

func TestCancel(t *testing.T) {
	p := New(Options{Median: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Complete(ctx, spec, ai.Request{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

// The default latency matches M0: median about 600 ms.
func TestDefaultLatencyMedian(t *testing.T) {
	p := New(Options{Seed: 7})
	var below int
	for range 2000 {
		d, _, _ := p.draw(spec.ID)
		if d < 600*time.Millisecond {
			below++
		}
	}
	if below < 900 || below > 1100 {
		t.Fatalf("%d of 2000 draws under 600 ms, want about half", below)
	}
}
