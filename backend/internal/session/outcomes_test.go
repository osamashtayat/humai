package session

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/osamashtayat/humai/backend/internal/analytics"
	"github.com/osamashtayat/humai/backend/internal/matchmaker"
	"github.com/osamashtayat/humai/backend/internal/protocol"
)

type recorder struct {
	mu  sync.Mutex
	got []analytics.Outcome
}

func (r *recorder) Record(o analytics.Outcome) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got = append(r.got, o)
}

func (r *recorder) take() []analytics.Outcome {
	r.mu.Lock()
	defer r.mu.Unlock()
	got := r.got
	r.got = nil
	return got
}

// startRecorded is start with an outcome recorder: two players queued at t0, match_found at t0+2 s.
func startRecorded(t *testing.T) (*Lobby, *recorder, *conn, *conn) {
	t.Helper()
	rec := &recorder{}
	l := newTestLobby(Options{Outcomes: rec})
	l.UseQueue(&queue{})
	a, b := newConn(1, l), newConn(2, l)
	a.do(protocol.FindSession{AgeConfirmed: true})
	b.do(protocol.FindSession{AgeConfirmed: true})
	now := time.Now()
	l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetHuman, Intended: matchmaker.TargetHuman,
		A: matchmaker.Ticket{ID: 1}, B: matchmaker.Ticket{ID: 2}, RevealAt: now.Add(2 * time.Second),
		QueuedAtA: now, QueuedAtB: now.Add(-time.Second)})
	t.Cleanup(func() { a.cancel(); b.cancel() })
	time.Sleep(2 * time.Second)
	synctest.Wait()
	a.take()
	b.take()
	return l, rec, a, b
}

func TestOutcomesHumanRound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, rec, a, b := startRecorded(t)
		start := time.Now()
		say(t, a, b, "a1", "hi")
		say(t, b, a, "b1", "hey")
		say(t, b, a, "b2", "sup")
		time.Sleep(120 * time.Second)
		synctest.Wait()
		a.do(protocol.SubmitGuess{Guess: protocol.GuessHuman})
		synctest.Wait()
		if got := rec.take(); len(got) != 1 || got[0] != (analytics.Outcome{
			Start: start, Partner: analytics.Human, Intended: analytics.Human, Wait: 2 * time.Second,
			Guess: analytics.Human, EndReason: analytics.EndTimeout, Duration: 120 * time.Second,
			MessageCount: 3, PlayerMessages: 1,
		}) {
			t.Fatalf("a's outcome %+v", got)
		}
		time.Sleep(20 * time.Second) // b never votes (D12)
		synctest.Wait()
		got := rec.take()
		if len(got) != 1 || got[0].Guess != "" || got[0].PlayerMessages != 2 || got[0].Wait != 3*time.Second ||
			got[0].BotOpened != nil {
			t.Fatalf("b's outcome %+v", got)
		}
		finish(t, l)
	})
}

func TestOutcomesSkip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, rec, a, b := startRecorded(t)
		time.Sleep(50 * time.Second)
		say(t, a, b, "a1", "hi")
		a.do(protocol.LeaveSession{})
		synctest.Wait()
		got := rec.take()
		if len(got) != 1 || got[0].EndReason != analytics.EndAbandoned || got[0].Guess != "" ||
			got[0].Duration != 50*time.Second || got[0].MessageCount != 1 {
			t.Fatalf("skipper's outcome %+v", got)
		}
		b.take()
		b.do(protocol.SubmitGuess{Guess: protocol.GuessAI})
		synctest.Wait()
		got = rec.take()
		if len(got) != 1 || got[0].EndReason != analytics.EndPartnerLeft || got[0].Guess != analytics.AI {
			t.Fatalf("partner's outcome %+v", got)
		}
		finish(t, l)
	})
}

func TestOutcomesEarlyGuessThenLeaveUnvoted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, rec, a, b := startRecorded(t)
		time.Sleep(46 * time.Second)
		say(t, a, b, "a1", "1")
		say(t, a, b, "a2", "2")
		say(t, b, a, "b1", "1")
		say(t, b, a, "b2", "2")
		a.do(protocol.RequestVote{})
		synctest.Wait()
		a.cancel() // leaves during its vote window without voting
		synctest.Wait()
		time.Sleep(DefaultResumeGrace) // held for a resume first (BE-06); the grace ends before the vote window
		synctest.Wait()
		got := rec.take()
		if len(got) != 1 || got[0].EndReason != analytics.EndEarlyGuess || got[0].Guess != "" || got[0].MessageCount != 4 {
			t.Fatalf("a's outcome %+v", got)
		}
		b.do(protocol.LeaveSession{}) // b's chat already closed with partner_left; leaving its vote keeps that reason
		synctest.Wait()
		if got := rec.take(); len(got) != 1 || got[0].EndReason != analytics.EndPartnerLeft || got[0].Guess != "" {
			t.Fatalf("b's outcome %+v", got)
		}
		finish(t, l)
	})
}

type reportingBot struct{ *echoBot }

func (reportingBot) RoundStats() BotStats {
	return BotStats{ModelID: "haiku-5.5", FailoverCount: 1, PromptVersion: "partner.v2", PersonaVibe: "dry"}
}

func TestOutcomesAIRound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := &recorder{}
		bot := reportingBot{newEchoBot()}
		l := newTestLobby(Options{Outcomes: rec, NewBot: func(uint64, uint64) Bot { return bot }})
		l.UseQueue(&queue{})
		a := newConn(1, l)
		t.Cleanup(a.cancel)
		a.do(protocol.FindSession{AgeConfirmed: true})
		queued := time.Now()
		l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetAI, Intended: matchmaker.TargetHuman,
			A: matchmaker.Ticket{ID: 1}, RevealAt: queued.Add(7 * time.Second), QueuedAtA: queued})
		time.Sleep(7 * time.Second)
		synctest.Wait()
		a.do(protocol.ChatMessage{ClientMsgID: "c1", Text: "hi"}) // the player opens; the bot echoes
		time.Sleep(120 * time.Second)
		synctest.Wait()
		a.do(protocol.SubmitGuess{Guess: protocol.GuessHuman})
		synctest.Wait()
		got := rec.take()
		if len(got) != 1 {
			t.Fatalf("outcomes %+v", got)
		}
		o := got[0]
		if o.Partner != analytics.AI || o.Intended != analytics.Human || !o.FellBack || o.Wait != 7*time.Second ||
			o.BotOpened == nil || *o.BotOpened || o.ModelID != "haiku-5.5" || o.FailoverCount != 1 ||
			o.PromptVersion != "partner.v2" || o.PersonaVibe != "dry" || o.Guess != analytics.Human ||
			o.MessageCount != 2 || o.PlayerMessages != 1 {
			t.Fatalf("outcome %+v", o)
		}
		finish(t, l)
	})
}

// A round that never started (ghost match) records nothing.
func TestOutcomesGhost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := &recorder{}
		l := newTestLobby(Options{Outcomes: rec})
		l.UseQueue(&queue{})
		a, b := newConn(1, l), newConn(2, l)
		a.do(protocol.FindSession{AgeConfirmed: true})
		b.do(protocol.FindSession{AgeConfirmed: true})
		l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetHuman, Intended: matchmaker.TargetHuman,
			A: matchmaker.Ticket{ID: 1}, B: matchmaker.Ticket{ID: 2}, RevealAt: time.Now().Add(2 * time.Second)})
		a.cancel()
		synctest.Wait()
		time.Sleep(3 * time.Second)
		synctest.Wait()
		b.cancel()
		synctest.Wait()
		finish(t, l)
		if got := rec.take(); len(got) != 0 {
			t.Fatalf("outcomes %+v", got)
		}
	})
}

func TestRevealCarriesGlobalAccuracy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		acc := 0.61
		l := newTestLobby(Options{GlobalAccuracy: func() *float64 { return &acc }, NewBot: func(uint64, uint64) Bot { return newEchoBot() }})
		l.UseQueue(&queue{})
		a := newConn(1, l)
		t.Cleanup(a.cancel)
		a.do(protocol.FindSession{AgeConfirmed: true})
		l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetAI, Intended: matchmaker.TargetAI,
			A: matchmaker.Ticket{ID: 1}, RevealAt: time.Now()})
		time.Sleep(140 * time.Second)
		synctest.Wait()
		evs := a.take()
		r, ok := evs[len(evs)-1].(protocol.RevealResult)
		if !ok || r.Stats.GlobalAccuracy == nil || *r.Stats.GlobalAccuracy != 0.61 {
			t.Fatalf("last event %+v", evs[len(evs)-1])
		}
		finish(t, l)
	})
}
