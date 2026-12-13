package bot

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"go.uber.org/goleak"

	"github.com/osamashtayat/humai/backend/internal/protocol"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

type recorder struct {
	acts []protocol.ClientEvent
	at   []time.Time
}

func (r *recorder) act(ev protocol.ClientEvent) {
	r.acts = append(r.acts, ev)
	r.at = append(r.at, time.Now())
}

func match(now time.Time) protocol.MatchFound {
	ms := now.UnixMilli()
	return protocol.MatchFound{RoundID: "r", ServerNow: ms, EndsAt: ms + 120_000, EarliestGuessAt: ms + 45_000,
		ResumeToken: "0123456789abcdef"}
}

// The fake waits for the player to settle, shows typing, then answers once per burst.
func TestRepliesAfterSettleAndTyping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var rec recorder
		events := make(chan protocol.ServerEvent, 8)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		f := NewFake(1)
		go func() { f.Run(ctx, events, rec.act); close(done) }()

		events <- match(time.Now())
		time.Sleep(10 * time.Second) // any opener goes out by now
		synctest.Wait()
		rec = recorder{}

		start := time.Now()
		events <- protocol.PartnerChatMessage{ID: "m1", Text: "hi"}
		time.Sleep(500 * time.Millisecond)
		events <- protocol.PartnerChatMessage{ID: "m2", Text: "you there"} // same burst: one reply
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if len(rec.acts) != 2 {
			t.Fatalf("acts %v", rec.acts)
		}
		if ty, ok := rec.acts[0].(protocol.Typing); !ok || ty.State != protocol.TypingStart {
			t.Fatalf("first act %v, want typing start", rec.acts[0])
		}
		if d := rec.at[0].Sub(start); d < 500*time.Millisecond+settleMin {
			t.Fatalf("typing started %v after the first message: didn't wait for the burst to settle", d)
		}
		msg, ok := rec.acts[1].(protocol.ChatMessage)
		if !ok || msg.Text == "" || rec.at[1].Sub(rec.at[0]) < typingMin {
			t.Fatalf("second act %v after %v", rec.acts[1], rec.at[1].Sub(rec.at[0]))
		}

		events <- protocol.RoundEnd{Reason: protocol.RoundEndTimeout}
		events <- protocol.PartnerChatMessage{ID: "m3", Text: "late"}
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if len(rec.acts) != 2 {
			t.Fatalf("acted after round_end: %v", rec.acts[2:])
		}
		cancel()
		<-done
	})
}

// Across many rounds some bots decide early and a few leave late, after the 45 s threshold (D2).
func TestDecideAndLeavePolicy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var decided, left int
		const rounds = 400
		for seed := range uint64(rounds) {
			var rec recorder
			events := make(chan protocol.ServerEvent, 1)
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { NewFake(seed).Run(ctx, events, rec.act); close(done) }()
			start := time.Now()
			events <- match(start)
			time.Sleep(121 * time.Second)
			synctest.Wait()
			cancel()
			<-done
			for i, a := range rec.acts {
				switch a.(type) {
				case protocol.RequestVote:
					decided++
					if rec.at[i].Sub(start) < 45*time.Second {
						t.Fatalf("decided at %v, before the threshold", rec.at[i].Sub(start))
					}
				case protocol.LeaveSession:
					left++
					if rec.at[i].Sub(start) < 100*time.Second {
						t.Fatalf("left at %v, not late in the round", rec.at[i].Sub(start))
					}
				}
			}
		}
		if decided < rounds*8/100 || decided > rounds*22/100 || left == 0 || left > rounds*10/100 {
			t.Fatalf("decided %d, left %d of %d rounds", decided, left, rounds)
		}
	})
}
