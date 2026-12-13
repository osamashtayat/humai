package session

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/osamashtayat/humai/backend/internal/matchmaker"
	"github.com/osamashtayat/humai/backend/internal/moderation"
	"github.com/osamashtayat/humai/backend/internal/protocol"
)

type reportSink struct {
	mu  sync.Mutex
	got []moderation.Report
}

func (r *reportSink) Submit(rep moderation.Report) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got = append(r.got, rep)
	return true
}

func (r *reportSink) all() []moderation.Report {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]moderation.Report(nil), r.got...)
}

type blocker struct {
	mu      sync.Mutex
	blocked []uint64
}

func (b *blocker) Block(h uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.blocked = append(b.blocked, h)
}

func (b *blocker) all() []uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]uint64(nil), b.blocked...)
}

// startWith is start with options: two players, match_found 2 s after the pairing.
func startWith(t *testing.T, o Options) (*Lobby, *conn, *conn) {
	t.Helper()
	l := newTestLobby(o)
	l.UseQueue(&queue{})
	a, b := newConn(1, l), newConn(2, l)
	a.do(protocol.FindSession{AgeConfirmed: true})
	b.do(protocol.FindSession{AgeConfirmed: true})
	now := time.Now()
	l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetHuman, Intended: matchmaker.TargetHuman,
		A: matchmaker.Ticket{ID: 1}, B: matchmaker.Ticket{ID: 2}, RevealAt: now.Add(2 * time.Second)})
	t.Cleanup(func() { a.cancel(); b.cancel() })
	time.Sleep(2 * time.Second)
	synctest.Wait()
	a.take()
	b.take()
	return l, a, b
}

func TestReportAfterReveal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sink, bl := &reportSink{}, &blocker{}
		var logs bytes.Buffer
		l, a, b := startWith(t, Options{Reports: sink, Blocker: bl, Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
		say(t, a, b, "a1", "hello there")
		time.Sleep(3 * time.Second)
		say(t, b, a, "b1", "you are awful")
		time.Sleep(120 * time.Second)
		synctest.Wait()
		a.take()
		b.take()
		a.do(protocol.SubmitGuess{Guess: protocol.GuessHuman})
		synctest.Wait()
		only[protocol.RevealResult](t, a.take())

		time.Sleep(59 * time.Second) // a is back in the lobby; its report still reaches the room
		a.do(protocol.Report{Reason: protocol.ReportHarassment})
		synctest.Wait()
		only[protocol.ReportAck](t, a.take())
		a.do(protocol.Report{Reason: protocol.ReportHate}) // a repeat is acked, not stored twice
		synctest.Wait()
		only[protocol.ReportAck](t, a.take())

		got := sink.all()
		if len(got) != 1 {
			t.Fatalf("reports %+v", got)
		}
		r := got[0]
		if r.Reason != "harassment" || r.Partner != "human" || r.ReportedIPHash != "2" || r.ModelID != "" ||
			len(r.Messages) != 2 ||
			r.Messages[0] != (moderation.ReportMessage{From: moderation.FromReporter, AtMs: 0, Text: "hello there"}) ||
			r.Messages[1] != (moderation.ReportMessage{From: moderation.FromReported, AtMs: 3000, Text: "you are awful"}) {
			t.Fatalf("report %+v", r)
		}
		if bl := bl.all(); len(bl) != 1 || bl[0] != 2 {
			t.Fatalf("blocked %v, want the partner's hash 2", bl)
		}
		if evs := types(b.take()); len(evs) != 1 || evs[0] != "reveal_result" { // b's own vote window ran out
			t.Fatalf("the reported player was told: %v", evs)
		}
		finish(t, l)
		if strings.Contains(logs.String(), "hello") || strings.Contains(logs.String(), "awful") {
			t.Fatalf("logs hold message text: %s", logs.String())
		}
	})
}

func TestReportWindowCloses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sink := &reportSink{}
		l, a, b := startWith(t, Options{Reports: sink})
		time.Sleep(50 * time.Second)
		a.do(protocol.LeaveSession{}) // a skip also opens a's report window
		synctest.Wait()
		b.take()
		time.Sleep(ReportWindow)
		a.do(protocol.Report{Reason: protocol.ReportSpam})
		synctest.Wait()
		if e := only[protocol.ErrorEvent](t, a.take()); e.Code != protocol.ErrReportWindowClosed {
			t.Fatalf("got %+v", e)
		}
		b.do(protocol.SubmitGuess{Guess: protocol.GuessAI})
		synctest.Wait()
		b.take()
		finish(t, l)
		b.do(protocol.Report{Reason: protocol.ReportSpam}) // the room is gone: the lobby answers
		if e := only[protocol.ErrorEvent](t, b.take()); e.Code != protocol.ErrReportWindowClosed {
			t.Fatalf("got %+v", e)
		}
		if got := sink.all(); len(got) != 0 {
			t.Fatalf("reports %+v", got)
		}
	})
}

func TestReportDuringRoundAndRingBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sink := &reportSink{}
		l, a, b := startWith(t, Options{Reports: sink})
		for i := range 45 {
			say(t, a, b, fmt.Sprintf("a%d", i), fmt.Sprintf("msg %d", i))
		}
		b.do(protocol.Report{Reason: protocol.ReportSpam})
		synctest.Wait()
		only[protocol.ReportAck](t, b.take())
		got := sink.all()
		if len(got) != 1 || len(got[0].Messages) != ringSize || got[0].Messages[0].Text != "msg 5" ||
			got[0].Messages[ringSize-1].Text != "msg 44" || got[0].Messages[0].From != moderation.FromReported {
			t.Fatalf("report %+v", got)
		}
		a.cancel()
		b.cancel()
		synctest.Wait()
		finish(t, l)
	})
}

func TestReportBeforeMatchFound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newTestLobby(Options{Reports: &reportSink{}})
		l.UseQueue(&queue{})
		a := newConn(1, l)
		t.Cleanup(a.cancel)
		a.do(protocol.Report{Reason: protocol.ReportSpam}) // never in a round
		if e := only[protocol.ErrorEvent](t, a.take()); e.Code != protocol.ErrReportWindowClosed {
			t.Fatalf("got %+v", e)
		}
	})
}

func TestReportAIPartner(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sink, bl := &reportSink{}, &blocker{}
		bot := reportingBot{newEchoBot()}
		l := newTestLobby(Options{Reports: sink, Blocker: bl, NewBot: func(uint64, uint64) Bot { return bot }})
		l.UseQueue(&queue{})
		a := newConn(1, l)
		t.Cleanup(a.cancel)
		a.do(protocol.FindSession{AgeConfirmed: true})
		l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetAI, Intended: matchmaker.TargetAI,
			A: matchmaker.Ticket{ID: 1}, RevealAt: time.Now()})
		synctest.Wait()
		a.do(protocol.ChatMessage{ClientMsgID: "c1", Text: "hi"})
		synctest.Wait()
		a.do(protocol.Report{Reason: protocol.ReportOther})
		synctest.Wait()
		evs := a.take()
		if _, ok := evs[len(evs)-1].(protocol.ReportAck); !ok {
			t.Fatalf("events %v", types(evs))
		}
		got := sink.all()
		if len(got) != 1 || got[0].Partner != "ai" || got[0].ModelID != "haiku-5.5" || got[0].PersonaVibe != "dry" ||
			got[0].ReportedIPHash != "" || len(got[0].Messages) != 2 || got[0].Messages[1].Text != "beep" {
			t.Fatalf("report %+v", got)
		}
		if len(bl.all()) != 0 {
			t.Fatal("an AI partner has no IP to block")
		}
		a.cancel()
		synctest.Wait()
		finish(t, l)
	})
}

// No report: nothing is submitted, and the room (with its ring) is gone once the window passes.
func TestNoReportKeepsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sink := &reportSink{}
		l, a, b := startWith(t, Options{Reports: sink})
		say(t, a, b, "a1", "hi")
		time.Sleep(140 * time.Second)
		synctest.Wait()
		if l.RoomsOpen() != 1 {
			t.Fatal("room should still hold the report window")
		}
		time.Sleep(ReportWindow)
		synctest.Wait()
		if l.RoomsOpen() != 0 {
			t.Fatal("room still open after the report window")
		}
		if len(sink.all()) != 0 {
			t.Fatal("a report was submitted")
		}
		finish(t, l)
	})
}
