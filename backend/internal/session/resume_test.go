package session

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/osamashtayat/humai/backend/internal/matchmaker"
	"github.com/osamashtayat/humai/backend/internal/protocol"
	"github.com/osamashtayat/humai/backend/internal/ws"
)

// drop closes a's socket the way a phone switching apps does, and returns the lastSeq its client would resume with.
func drop(a *conn) uint64 {
	a.cancel()
	synctest.Wait()
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.delivered
}

func resume(t *testing.T, l *Lobby, id uint64, token string, lastSeq uint64) (*conn, []protocol.ServerEvent) {
	t.Helper()
	c := newConn(id, l)
	t.Cleanup(c.cancel)
	c.do(protocol.Resume{Token: token, LastSeq: lastSeq})
	synctest.Wait()
	return c, c.take()
}

func expired(t *testing.T, evs []protocol.ServerEvent) {
	t.Helper()
	if e := only[protocol.ErrorEvent](t, evs); e.Code != protocol.ErrSessionExpired {
		t.Fatalf("got %+v, want session.expired", e)
	}
}

func wantTypes(t *testing.T, evs []protocol.ServerEvent, want ...string) {
	t.Helper()
	got := types(evs)
	if len(got) != len(want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("events %v, want %v", got, want)
		}
	}
}

// The acceptance test: dropping and resuming within 15 s loses no message and repeats none with seq <= lastSeq.
func TestResumeWithinGrace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		say(t, a, b, "c1", "hi")
		last := drop(a)
		b.do(protocol.ChatMessage{ClientMsgID: "c2", Text: "still there?"})
		b.do(protocol.ChatMessage{ClientMsgID: "c3", Text: "hello?"})
		synctest.Wait()
		b.take()
		time.Sleep(DefaultResumeGrace - time.Second)

		a2, evs := resume(t, l, 11, a.token, last)
		wantTypes(t, evs, "chat_message", "chat_message", "timer_sync", "partner_typing")
		if m := evs[0].(protocol.PartnerChatMessage); m.Text != "still there?" {
			t.Fatalf("replayed %+v", m)
		}
		if s := evs[2].(protocol.TimerSync); s.EndsAt-s.ServerNow != (120*time.Second - 14*time.Second).Milliseconds() {
			t.Fatalf("timer_sync %+v", s)
		}
		if a2.seq != a.seq+2 || a2.sent[last] != a.sent[last] {
			t.Fatal("the resumed stream must continue the old seq with the same events")
		}
		if a.ctx.Err() == nil {
			t.Fatal("old connection still open")
		}

		// The new connection is the seat now: both ways, and the grace no longer runs.
		say(t, a2, b, "c4", "back")
		say(t, b, a2, "c5", "wb")
		time.Sleep(DefaultResumeGrace)
		synctest.Wait()
		if evs := b.take(); len(evs) != 0 {
			t.Fatalf("partner saw %v after the resume", types(evs))
		}
		time.Sleep(2 * time.Minute) // past the chat and the vote window
		synctest.Wait()
		wantTypes(t, a2.take(), "round_end", "reveal_result")
		wantTypes(t, b.take(), "round_end", "reveal_result")
		finish(t, l)
	})
}

// The client retries its unacked messages right after resume, on the same socket, before the replay arrives.
func TestChatRightAfterResume(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		last := drop(a)
		a2 := newConn(11, l)
		defer a2.cancel()
		a2.do(protocol.Resume{Token: a.token, LastSeq: last})
		a2.do(protocol.ChatMessage{ClientMsgID: "retry", Text: "did this arrive?"})
		synctest.Wait()
		wantTypes(t, a2.take(), "timer_sync", "partner_typing", "message_ack")
		if m := only[protocol.PartnerChatMessage](t, b.take()); m.Text != "did this arrive?" {
			t.Fatalf("partner got %+v", m)
		}
		// And a find_session in that window can't put the seat's connection in the queue as well.
		a2.do(protocol.FindSession{AgeConfirmed: true})
		synctest.Wait()
		if evs := a2.take(); len(evs) != 0 {
			t.Fatalf("find_session inside the round answered %v", types(evs))
		}
		a2.cancel()
		b.cancel()
		synctest.Wait()
		time.Sleep(DefaultResumeGrace)
		finish(t, l)
	})
}

// A client that missed the last frames before the drop asks from an older lastSeq and gets exactly those again.
func TestResumePartialReplay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		say(t, b, a, "c1", "one")
		say(t, b, a, "c2", "two")
		last := drop(a) - 1 // "two" never arrived
		a2, evs := resume(t, l, 11, a.token, last)
		wantTypes(t, evs, "chat_message", "timer_sync", "partner_typing")
		if m := evs[0].(protocol.PartnerChatMessage); m.Text != "two" {
			t.Fatalf("replayed %+v", m)
		}
		if a2.seq != a.seq+2 {
			t.Fatalf("seq %d after replay, old stream ended at %d", a2.seq, a.seq)
		}
		a2.cancel()
		b.cancel()
		synctest.Wait()
		time.Sleep(DefaultResumeGrace)
		finish(t, l)
	})
}

// More than the ring holds happened while away: no partial replay, the round is lost.
func TestResumeGapExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		last := drop(a)
		for i := range ws.ReplayFrames + 1 {
			b.do(protocol.ChatMessage{ClientMsgID: "c" + string(rune('a'+i)), Text: "msg " + string(rune('a'+i))})
		}
		synctest.Wait()
		b.take()
		c, evs := resume(t, l, 11, a.token, last)
		expired(t, evs)
		if c.seq != last+1 {
			t.Fatalf("session.expired numbered %d: a client that drops seq <= %d never sees it", c.seq, last)
		}
		// A lastSeq from the future is no better.
		_, evs = resume(t, l, 12, a.token, a.seq+1)
		expired(t, evs)
		time.Sleep(DefaultResumeGrace)
		synctest.Wait()
		if e := only[protocol.RoundEnd](t, b.take()); e.Reason != protocol.RoundEndPartnerLeft {
			t.Fatalf("partner got %+v", e)
		}
		b.cancel()
		synctest.Wait()
		finish(t, l)
	})
}

func TestResumeAfterGrace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		last := drop(a)
		time.Sleep(DefaultResumeGrace)
		synctest.Wait()
		if e := only[protocol.RoundEnd](t, b.take()); e.Reason != protocol.RoundEndPartnerLeft {
			t.Fatalf("partner got %+v", e)
		}
		_, evs := resume(t, l, 11, a.token, last)
		expired(t, evs)
		time.Sleep(DefaultVoteWindow)
		synctest.Wait()
		only[protocol.RevealResult](t, b.take())
		finish(t, l)
		_, evs = resume(t, l, 12, a.token, last) // the round is over: the token is gone
		expired(t, evs)
	})
}

func TestResumeWrongToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		last := drop(a)
		_, evs := resume(t, l, 11, "0123456789abcdef", last)
		expired(t, evs)
		// The partner's token can't take over the dropped seat either: it is b's, and b is still here.
		a2, evs := resume(t, l, 12, b.token, b.delivered)
		wantTypes(t, evs, "timer_sync", "partner_typing")
		if b.ctx.Err() == nil {
			t.Fatal("a resume with b's token replaces b's connection")
		}
		a2.cancel()
		synctest.Wait()
		time.Sleep(DefaultResumeGrace)
		finish(t, l)
	})
}

// A resume on a connection that is still searching is refused without touching its ticket.
func TestResumeWhileQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, q, a, b := start(t)
		c := newConn(11, l)
		defer c.cancel()
		c.do(protocol.FindSession{AgeConfirmed: true})
		c.take()
		c.do(protocol.Resume{Token: a.token, LastSeq: 0})
		synctest.Wait()
		expired(t, c.take())
		if len(q.cancelled) != 0 {
			t.Fatal("ticket cancelled")
		}
		a.cancel()
		b.cancel()
		synctest.Wait()
		time.Sleep(DefaultResumeGrace)
		finish(t, l)
	})
}

// Dropped in the vote window and back in time: the vote still counts.
func TestResumeDuringVoting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		only[protocol.RoundEnd](t, a.take())
		only[protocol.RoundEnd](t, b.take())
		last := drop(a)
		time.Sleep(5 * time.Second)
		a2, evs := resume(t, l, 11, a.token, last)
		wantTypes(t, evs, "timer_sync") // no typing outside the chat
		a2.do(protocol.SubmitGuess{Guess: protocol.GuessAI})
		synctest.Wait()
		if r := only[protocol.RevealResult](t, a2.take()); r.YourGuess == nil || *r.YourGuess != protocol.GuessAI {
			t.Fatalf("reveal %+v", r)
		}
		b.do(protocol.SubmitGuess{Guess: protocol.GuessHuman})
		synctest.Wait()
		only[protocol.RevealResult](t, b.take())
		finish(t, l)
	})
}

// The vote window ran out while away: the resume still shows the reveal, and the connection is back in the lobby.
func TestResumeAfterRevealWhileAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		a.take()
		b.take()
		time.Sleep(DefaultVoteWindow - 5*time.Second)
		last := drop(a)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		only[protocol.RevealResult](t, b.take())
		a2, evs := resume(t, l, 11, a.token, last)
		if r := only[protocol.RevealResult](t, evs); r.YourGuess != nil {
			t.Fatalf("reveal %+v", r)
		}
		a2.do(protocol.FindSession{AgeConfirmed: true})
		only[protocol.Searching](t, a2.take())
		time.Sleep(DefaultResumeGrace)
		finish(t, l)
	})
}

// The client noticed the drop before the server did: the resume takes over and closes the old socket.
func TestResumeReplacesLiveSocket(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		say(t, b, a, "c1", "hi")
		a2, evs := resume(t, l, 11, a.token, a.delivered)
		wantTypes(t, evs, "timer_sync", "partner_typing")
		if a.ctx.Err() == nil {
			t.Fatal("old socket still open")
		}
		say(t, a2, b, "c2", "yo")
		time.Sleep(DefaultResumeGrace)
		synctest.Wait()
		if evs := b.take(); len(evs) != 0 {
			t.Fatalf("partner saw %v: the closed old socket must not detach the seat", types(evs))
		}
		a2.cancel()
		b.cancel()
		synctest.Wait()
		time.Sleep(DefaultResumeGrace)
		finish(t, l)
	})
}

// While a seat is away its partner's typing isn't queued for it; the resume sends the current state.
func TestResumeTypingState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		last := drop(a)
		b.do(protocol.Typing{State: protocol.TypingStart})
		synctest.Wait()
		time.Sleep(time.Second)
		synctest.Wait()
		_, evs := resume(t, l, 11, a.token, last)
		wantTypes(t, evs, "timer_sync", "partner_typing")
		if p := evs[1].(protocol.PartnerTyping); p.State != protocol.TypingStart {
			t.Fatalf("typing %+v", p)
		}
		b.cancel()
		synctest.Wait()
		time.Sleep(time.Minute)
		finish(t, l)
	})
}

func TestTimerSync(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := NewLobby(Options{TimerSync: 30 * time.Second})
		l.UseQueue(&queue{})
		a, b := newConn(1, l), newConn(2, l)
		defer a.cancel()
		defer b.cancel()
		a.do(protocol.FindSession{AgeConfirmed: true})
		b.do(protocol.FindSession{AgeConfirmed: true})
		pairNow(l)
		synctest.Wait()
		a.take()
		b.take()
		for i := 1; i <= 3; i++ {
			time.Sleep(30 * time.Second)
			synctest.Wait()
			for _, c := range []*conn{a, b} {
				s := only[protocol.TimerSync](t, c.take())
				if s.EndsAt-s.ServerNow != (120-30*int64(i))*1000 {
					t.Fatalf("sync %d: %+v", i, s)
				}
			}
		}
		time.Sleep(30 * time.Second) // the chat closes at 120 s: round_end, no more syncs
		synctest.Wait()
		only[protocol.RoundEnd](t, a.take())
		time.Sleep(DefaultVoteWindow)
		synctest.Wait()
		only[protocol.RevealResult](t, a.take())
		wantTypes(t, b.take(), "round_end", "reveal_result")
		finish(t, l)
	})
}

// pairNow pairs players 1 and 2 with match_found due at once.
func pairNow(l *Lobby) {
	now := time.Now()
	l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetHuman, Intended: matchmaker.TargetHuman,
		A: matchmaker.Ticket{ID: 1, IPHash: 1}, B: matchmaker.Ticket{ID: 2, IPHash: 2}, RevealAt: now,
		QueuedAtA: now, QueuedAtB: now, DeadlineA: now.Add(time.Second), DeadlineB: now.Add(time.Second)})
}
