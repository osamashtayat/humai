package bot

import (
	"context"
	"math/rand/v2"
	"strconv"
	"time"

	"github.com/osamashtayat/humai/backend/internal/protocol"
	"github.com/osamashtayat/humai/backend/internal/session"
)

// Fake pacing. Rough human numbers, enough that a round feels alive; BE-11 does the real thing.
const (
	settleMin, settleMax = 700 * time.Millisecond, 1500 * time.Millisecond // after the player's last message
	msPerChar            = 60 * time.Millisecond
	typingMin, typingMax = 800 * time.Millisecond, 6 * time.Second
	openerChance         = 0.4
	decideChance         = 0.15 // "decides early" after the threshold (D2)
	leaveChance          = 0.05 // "leaves" late in the round (D2, D13)
)

// Fake is a scripted bot: it answers each burst of player messages with one canned line after a settle and a typing
// delay, sometimes opens, and in some rounds decides early or leaves, so neither tells the player they had a human.
type Fake struct {
	rng     *rand.Rand
	replies []string
}

var _ session.Bot = (*Fake)(nil)

// NewFake returns a fake bot seeded for one round.
func NewFake(seed uint64) *Fake {
	return &Fake{rng: rand.New(rand.NewPCG(seed, seed^0xb07)), replies: []string{
		"heyy", "lol what", "nah", "idk tbh", "fair", "wait what", "same", "haha yeah", "hm maybe", "why do you ask",
	}}
}

type fakeState struct {
	chatting       bool
	sent, received int
	openerAt       time.Time
	replyAt        time.Time // settling: when typing starts
	typingUntil    time.Time // typing: when the message goes
	decideAt       time.Time
	leaveAt        time.Time
}

// Run implements session.Bot.
func (f *Fake) Run(ctx context.Context, events <-chan protocol.ServerEvent, act func(protocol.ClientEvent)) {
	var st fakeState
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		if next := st.next(); !next.IsZero() {
			timer.Reset(time.Until(next))
		} else {
			timer.Reset(time.Hour)
		}
		select {
		case <-ctx.Done():
			return
		case ev := <-events:
			f.on(&st, ev, time.Now())
		case <-timer.C:
			f.fire(&st, time.Now(), act)
		}
	}
}

func (f *Fake) on(st *fakeState, ev protocol.ServerEvent, now time.Time) {
	switch e := ev.(type) {
	case protocol.MatchFound:
		st.chatting = true
		at := func(ms int64) time.Time { return now.Add(time.Duration(ms-e.ServerNow) * time.Millisecond) }
		earliest, ends := at(e.EarliestGuessAt), at(e.EndsAt)
		if f.rng.Float64() < openerChance {
			st.openerAt = now.Add(f.between(2*time.Second, 5*time.Second))
		}
		switch r := f.rng.Float64(); {
		case r < decideChance:
			st.decideAt = earliest.Add(f.between(5*time.Second, max(ends.Sub(earliest)-15*time.Second, 6*time.Second)))
		case r < decideChance+leaveChance:
			st.leaveAt = ends.Add(-f.between(5*time.Second, 20*time.Second))
		}
	case protocol.PartnerChatMessage:
		if !st.chatting {
			return
		}
		st.received++
		st.openerAt = time.Time{}
		if st.typingUntil.IsZero() { // a new message during settling pushes the reply back
			st.replyAt = now.Add(f.between(settleMin, settleMax))
		}
	case protocol.RoundEnd, protocol.RevealResult:
		*st = fakeState{} // the chat is over for this seat; it never votes, which scores nothing (D12)
	}
}

func (f *Fake) fire(st *fakeState, now time.Time, act func(protocol.ClientEvent)) {
	due := func(t time.Time) bool { return !t.IsZero() && !now.Before(t) }
	switch {
	case due(st.leaveAt):
		st.leaveAt = time.Time{}
		act(protocol.LeaveSession{})
	case due(st.decideAt):
		st.decideAt = time.Time{}
		act(protocol.RequestVote{}) // refused (vote.too_early) without 2 messages each; the bot just carries on
	case due(st.typingUntil):
		st.typingUntil = time.Time{}
		st.sent++
		act(protocol.ChatMessage{ClientMsgID: "b" + strconv.Itoa(st.sent), Text: f.replies[f.rng.IntN(len(f.replies))]})
	case due(st.replyAt) || due(st.openerAt):
		st.replyAt, st.openerAt = time.Time{}, time.Time{}
		act(protocol.Typing{State: protocol.TypingStart})
		st.typingUntil = now.Add(min(max(time.Duration(4+f.rng.IntN(20))*msPerChar, typingMin), typingMax))
	}
}

func (st *fakeState) next() time.Time {
	var n time.Time
	for _, t := range []time.Time{st.openerAt, st.replyAt, st.typingUntil, st.decideAt, st.leaveAt} {
		if !t.IsZero() && (n.IsZero() || t.Before(n)) {
			n = t
		}
	}
	return n
}

func (f *Fake) between(lo, hi time.Duration) time.Duration {
	if hi <= lo {
		return lo
	}
	return lo + time.Duration(f.rng.Int64N(int64(hi-lo)))
}
