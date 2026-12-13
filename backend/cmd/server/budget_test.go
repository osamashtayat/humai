package main

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/osamashtayat/humai/backend/internal/ai"
)

// The matchmaker's share follows the budget: lowered near the hour's allowance, 0 when it is spent, back at the next
// hour, and set only when it changes.
func TestSteerShare(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// synctest starts at midnight UTC on 2000-01-01: 24 hours left, 0.10 per hour.
		b := ai.NewBudget(ai.BudgetOptions{DailyUSD: 2.4, MaxRooms: 10})
		var (
			mu  sync.Mutex
			got []float64
		)
		set := func(_ context.Context, s float64) error {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, s)
			return nil
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { steerShare(ctx, b, set, 0.5, shareEvery, slog.New(slog.DiscardHandler)); close(done) }()
		check := func(want ...float64) {
			t.Helper()
			time.Sleep(shareEvery)
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			if len(got) != len(want) {
				t.Fatalf("shares %v, want %v", got, want)
			}
			for i := range got {
				if d := got[i] - want[i]; d > 1e-9 || d < -1e-9 {
					t.Fatalf("shares %v, want %v", got, want)
				}
			}
		}
		check()
		b.Spend(0.09)
		check(0.25)
		b.Spend(0.01)
		check(0.25, 0)
		check(0.25, 0) // unchanged: not set again
		time.Sleep(time.Hour)
		check(0.25, 0, 0.5)
		cancel()
		<-done
	})
}
