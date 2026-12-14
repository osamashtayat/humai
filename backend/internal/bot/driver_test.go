package bot

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/osamashtayat/humai/backend/internal/ai"
	"github.com/osamashtayat/humai/backend/internal/persona"
	"github.com/osamashtayat/humai/backend/internal/protocol"
	"github.com/osamashtayat/humai/backend/prompts"
)

// model is a fake Completer: each call waits delay (or until its context ends) and answers with the next reply.
type model struct {
	mu        sync.Mutex
	delay     time.Duration
	replies   []string                       // "" means an error; past the end, the last one repeats
	answer    func(history []ai.Turn) string // when set, it decides the reply instead
	requests  [][]ai.Turn
	at        []time.Time // when each call started
	cancelled int
}

func (m *model) Pick(*rand.Rand) (string, error) { return "m1", nil }

func (m *model) Complete(ctx context.Context, id string, req ai.Request, _ *rand.Rand) (ai.Reply, error) {
	if err := req.Validate(); err != nil {
		return ai.Reply{}, err
	}
	m.mu.Lock()
	n := len(m.requests)
	m.requests = append(m.requests, req.History)
	m.at = append(m.at, time.Now())
	var reply string
	if m.answer != nil {
		reply = m.answer(req.History)
	} else {
		reply = m.replies[min(n, len(m.replies)-1)]
	}
	m.mu.Unlock()
	select {
	case <-ctx.Done():
		m.mu.Lock()
		m.cancelled++
		m.mu.Unlock()
		return ai.Reply{}, ctx.Err()
	case <-time.After(m.delay):
	}
	if reply == "" {
		return ai.Reply{}, ai.ErrUnavailable
	}
	return ai.Reply{Raw: reply, Bubbles: ai.ParseLines(reply), Model: id}, nil
}

func (m *model) history(i int) []ai.Turn {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i >= len(m.requests) {
		return nil
	}
	return m.requests[i]
}

func (m *model) calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.requests)
}

// round runs a driver with a fixed, quiet persona: never opens on its own, never slow, a fixed typing speed. The
// test plays the room: it sends server events and acks the bot's messages with ack().
type round struct {
	t      *testing.T
	d      *Driver
	m      *model
	events chan protocol.ServerEvent
	cancel context.CancelFunc
	done   chan struct{}

	mu   sync.Mutex
	acts []protocol.ClientEvent
	at   []time.Time
}

func quietProfile() persona.Profile {
	p := persona.Generate(rand.New(rand.NewPCG(7, 7)), time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC), persona.Recent{})
	p.OpenerChance, p.SlowReplyChance, p.TypoRate, p.MsPerChar = 0, 0, 0, [2]int{50, 50}
	return p
}

func start(t *testing.T, m *model, p persona.Profile, seed uint64) *round {
	t.Helper()
	return startPaced(t, m, p, seed, DefaultPacing())
}

func startPaced(t *testing.T, m *model, p persona.Profile, seed uint64, pace Pacing) *round {
	t.Helper()
	d := &Driver{router: m, rng: rand.New(rand.NewPCG(seed, 1)), profile: p, prompt: prompts.Partner, model: "m1", seed: seed,
		pacing: pace.withDefaults()}
	r := &round{t: t, d: d, m: m, events: make(chan protocol.ServerEvent, 64), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	go func() {
		defer close(r.done)
		d.Run(ctx, r.events, r.act)
	}()
	r.events <- match(time.Now())
	synctest.Wait()
	return r
}

func (r *round) act(ev protocol.ClientEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.acts = append(r.acts, ev)
	r.at = append(r.at, time.Now())
}

func (r *round) stop() {
	r.cancel()
	<-r.done
	checkTyping(r.t, r.snapshot())
}

func (r *round) snapshot() []protocol.ClientEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.acts)
}

func (r *round) say(text string) {
	r.events <- protocol.PartnerChatMessage{ID: "p", Text: text, At: time.Now().UnixMilli()}
	synctest.Wait()
}

// messages returns the bot's chat messages so far, acking the new ones as the room would.
func (r *round) messages() []string {
	var out []string
	for _, ev := range r.snapshot() {
		if m, ok := ev.(protocol.ChatMessage); ok {
			out = append(out, strings.ToLower(m.Text))
		}
	}
	return out
}

func (r *round) ackAll() {
	for _, ev := range r.snapshot() {
		if m, ok := ev.(protocol.ChatMessage); ok {
			r.events <- protocol.MessageAck{ClientMsgID: m.ClientMsgID, ID: "x" + m.ClientMsgID, At: 1}
		}
	}
	synctest.Wait()
}

// checkTyping: a chat message is always preceded by typing that wasn't stopped, so no bubble arrives after
// typing stop (the backlog's acceptance).
func checkTyping(t *testing.T, acts []protocol.ClientEvent) {
	t.Helper()
	typing := false
	for i, ev := range acts {
		switch e := ev.(type) {
		case protocol.Typing:
			typing = e.State == protocol.TypingStart
		case protocol.ChatMessage:
			if !typing {
				t.Fatalf("act %d: chat_message without typing first: %v", i, acts)
			}
			typing = false
		}
	}
}

func TestDriverAnswersAtAHumanPace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{delay: 500 * time.Millisecond, replies: []string{"hey\nwhats up"}}
		r := start(t, m, quietProfile(), 3)
		r.say("hi")
		said := time.Now()
		time.Sleep(time.Minute)
		synctest.Wait()
		got := r.messages()
		if len(got) != 2 || got[0] != "hey" || got[1] != "whats up" {
			t.Fatalf("messages %q", got)
		}
		r.mu.Lock()
		first := r.at[0]
		_, isTyping := r.acts[0].(protocol.Typing)
		r.mu.Unlock()
		// settle 0.7–1.5 s (maybe a 3–5 s wait for one more message), then reading (0.8 s for "hi") and thinking
		// 1–3 s before typing shows.
		pace := DefaultPacing()
		if wait := first.Sub(said); !isTyping || wait < settleMin+pace.ReadMin+pace.ThinkMin ||
			wait > settleMax+waitMoreMax+pace.ReadMin+pace.ThinkMax {
			t.Fatalf("typing after %v (%T)", wait, r.acts[0])
		}
		r.stop()
	})
}

func TestDriverTypingSpeedAndGaps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for seed := range uint64(20) {
			m := &model{delay: 10 * time.Millisecond, replies: []string{"thats a long one honestly\nok"}}
			r := startPaced(t, m, quietProfile(), seed, Pacing{MinReply: time.Nanosecond}) // no reply floor
			r.say("so")
			time.Sleep(time.Minute)
			synctest.Wait()
			r.mu.Lock()
			var starts, msgs []time.Time
			for i, ev := range r.acts {
				switch e := ev.(type) {
				case protocol.Typing:
					if e.State == protocol.TypingStart {
						starts = append(starts, r.at[i])
					}
				case protocol.ChatMessage:
					msgs = append(msgs, r.at[i])
				}
			}
			r.mu.Unlock()
			if len(msgs) != 2 {
				t.Fatalf("seed %d: %d messages", seed, len(msgs))
			}
			// The first bubble: 25 runes × 50 ms ± 15%, plus at most one typing-stop-typing pause.
			typed := msgs[0].Sub(starts[0])
			if typed < 1062*time.Millisecond || typed > 1438*time.Millisecond+pauseMax {
				t.Fatalf("seed %d: typed for %v", seed, typed)
			}
			if gap := msgs[1].Sub(msgs[0]); gap < gapMin+typingFloor || gap > gapMax+typingFloor+pauseMax {
				t.Fatalf("seed %d: next bubble after %v", seed, gap)
			}
			r.stop()
		}
	})
}

// A new message while the model thinks cancels the call; nothing from that turn ever reaches the history.
func TestDriverInterruptedWhileThinking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{delay: 5 * time.Second, replies: []string{"first answer", "second answer"}}
		r := start(t, m, quietProfile(), 1)
		r.say("hi")
		for m.calls() == 0 {
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(2 * time.Second) // past the reading delay: typing shows while the model is slow
		synctest.Wait()
		r.say("hello??")
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := r.messages(); len(got) != 1 || got[0] != "second answer" {
			t.Fatalf("messages %q", got)
		}
		if m.cancelled != 1 {
			t.Fatalf("cancelled %d calls", m.cancelled)
		}
		if h := m.history(1); len(h) != 2 || h[0].Text != "hi" || h[1].Text != "hello??" {
			t.Fatalf("second request history %+v", h)
		}
		r.stop()
	})
}

// Interrupted after its first bubble: the sent bubble stays in history, the unsent ones never enter it.
func TestDriverInterruptedWhileTyping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{delay: 100 * time.Millisecond, replies: []string{"one\ntwo\nthree", "ok"}}
		r := start(t, m, quietProfile(), 2)
		r.say("hi")
		for len(r.messages()) == 0 {
			time.Sleep(50 * time.Millisecond)
		}
		synctest.Wait()
		r.ackAll()
		r.say("wait")
		acts := r.snapshot()
		if stop, ok := acts[len(acts)-1].(protocol.Typing); !ok || stop.State != protocol.TypingStop {
			// between bubbles typing may already be off; then nothing is owed
			if _, gap := acts[len(acts)-1].(protocol.ChatMessage); !gap {
				t.Fatalf("last act %T %+v", acts[len(acts)-1], acts[len(acts)-1])
			}
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := r.messages(); !slices.Equal(got, []string{"one", "ok"}) {
			t.Fatalf("messages %q", got)
		}
		h := m.history(1)
		var texts []string
		for _, turn := range h {
			texts = append(texts, strings.ToLower(turn.Text))
		}
		if !slices.Equal(texts, []string{"hi", "one", "wait"}) {
			t.Fatalf("history after the interruption %q", texts)
		}
		r.stop()
	})
}

// A bubble the room blocked (moderation) never reached the player, so it isn't history either.
func TestDriverRejectedBubbleLeavesNoHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{delay: 100 * time.Millisecond, replies: []string{"bad word", "fine"}}
		r := start(t, m, quietProfile(), 4)
		r.say("hi")
		time.Sleep(20 * time.Second)
		synctest.Wait()
		r.events <- protocol.MessageRejected{ClientMsgID: "b1", Code: protocol.ErrChatBlockedContent}
		synctest.Wait()
		r.say("what")
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if h := m.history(1); len(h) != 2 || h[1].Text != "what" {
			t.Fatalf("history %+v", h)
		}
		r.stop()
	})
}

func TestDriverOpens(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := quietProfile()
		p.OpenerChance = 1
		m := &model{delay: 100 * time.Millisecond, replies: []string{"heyy"}}
		matched := time.Now()
		r := start(t, m, p, 5)
		time.Sleep(time.Minute)
		synctest.Wait()
		if h := m.history(0); len(h) != 1 || h[0].Role != ai.Note || h[0].Text != ai.OpenerNote {
			t.Fatalf("opener request %+v", h)
		}
		r.mu.Lock()
		first := r.at[0].Sub(matched)
		r.mu.Unlock()
		pace := DefaultPacing()
		if first < openMin+pace.ReadMin+pace.ThinkMin || first > openMax+pace.ReadMin+pace.ThinkMax {
			t.Fatalf("opened after %v", first)
		}
		if got := r.messages(); len(got) != 1 {
			t.Fatalf("messages %q", got)
		}
		r.stop()
	})
}

// A bot that doesn't open nudges once after 8–15 s of silence, and only once.
func TestDriverNudgesOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{delay: 100 * time.Millisecond, replies: []string{"hello?"}}
		r := start(t, m, quietProfile(), 6)
		time.Sleep(nudgeMin - time.Millisecond)
		synctest.Wait()
		if m.calls() != 0 {
			t.Fatal("nudged too early")
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if m.calls() != 1 || m.history(0)[0].Role != ai.Note {
			t.Fatalf("%d calls", m.calls())
		}
		r.stop()
	})
}

func TestDriverNoNudgeWhenThePlayerSpeaks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{delay: 100 * time.Millisecond, replies: []string{"yo"}}
		r := start(t, m, quietProfile(), 6)
		r.say("hi")
		time.Sleep(time.Minute)
		synctest.Wait()
		for i := range m.calls() {
			if m.history(i)[0].Role == ai.Note {
				t.Fatal("a nudge after the player spoke")
			}
		}
		r.stop()
	})
}

// A reply that would give the bot away is regenerated once; a second bad one becomes a scripted line.
func TestDriverRegeneratesOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{delay: 100 * time.Millisecond, replies: []string{`{"tool": "send"}`, "lol fine"}}
		r := start(t, m, quietProfile(), 7)
		r.say("hi")
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := r.messages(); m.calls() != 2 || len(got) != 1 || got[0] != "lol fine" {
			t.Fatalf("%d calls, messages %q", m.calls(), got)
		}
		r.stop()

		m = &model{delay: 100 * time.Millisecond, replies: []string{"as an ai I cannot"}}
		r = start(t, m, quietProfile(), 7)
		r.say("hi")
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := r.messages(); m.calls() != 2 || len(got) != 1 || strings.Contains(got[0], "as an ai") {
			t.Fatalf("%d calls, messages %q", m.calls(), got)
		}
		r.stop()
	})
}

// When the models fail, the bot says one scripted line per room, then stays quiet.
func TestDriverModelFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{delay: 100 * time.Millisecond, replies: []string{""}}
		r := start(t, m, quietProfile(), 8)
		r.say("hi")
		time.Sleep(time.Minute)
		r.say("hello?")
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := r.messages(); m.calls() != 2 || len(got) != 1 {
			t.Fatalf("%d calls, messages %q", m.calls(), got)
		}
		r.stop()
	})
}

// After maxCalls the bot stops calling: one "gtg" line, then silence.
func TestDriverCallCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{delay: 10 * time.Millisecond, replies: []string{"ok"}}
		r := start(t, m, quietProfile(), 9)
		for range maxCalls + 3 {
			r.say("again")
			time.Sleep(30 * time.Second)
			synctest.Wait()
			r.ackAll()
		}
		got := r.messages()
		if m.calls() != maxCalls || len(got) != maxCalls+1 || got[maxCalls] != leaveNote {
			t.Fatalf("%d calls, %d messages, last %q", m.calls(), len(got), got[len(got)-1])
		}
		r.stop()
	})
}

func TestDriverHistoryCaps(t *testing.T) {
	var st state
	long := strings.Repeat("é", maxTurnBytes) // 2 bytes each: cut in the middle of the text and of a rune
	st.add(ai.Turn{Role: ai.Bot, Text: "first"})
	st.add(ai.Turn{Role: ai.Player, Text: long})
	if got := st.history[1].Text; len(got) > maxTurnBytes || !strings.HasPrefix(long, got) {
		t.Fatalf("turn of %d bytes", len(got))
	}
	for i := range maxHistory * 2 {
		role := ai.Player
		if i%2 == 1 {
			role = ai.Bot
		}
		st.add(ai.Turn{Role: role, Text: "x"})
	}
	if len(st.history) > maxHistory || st.history[0].Role == ai.Bot {
		t.Fatalf("%d turns, first %v", len(st.history), st.history[0].Role)
	}
}

func TestDriverStopsAtRoundEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{delay: 3 * time.Second, replies: []string{"late"}}
		r := start(t, m, quietProfile(), 10)
		r.say("hi")
		time.Sleep(3 * time.Second)
		r.events <- protocol.RoundEnd{Reason: protocol.RoundEndTimeout}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := r.messages(); len(got) != 0 {
			t.Fatalf("messages after round_end %q", got)
		}
		r.stop()
	})
}

func TestDriverStats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{delay: 10 * time.Millisecond, replies: []string{"ok"}}
		r := start(t, m, quietProfile(), 11)
		r.say("hi")
		time.Sleep(time.Minute)
		synctest.Wait()
		st := r.d.RoundStats()
		if st.ModelID != "m1" || st.PromptVersion != prompts.Partner.String() || st.PersonaVibe == "" {
			t.Fatalf("stats %+v", st)
		}
		r.stop()
	})
}

func TestFactory(t *testing.T) {
	f := NewFactory(FactoryOptions{Router: &model{}, Memory: persona.NewMemory(10)})
	a := f.New(1, 42).(*Driver)
	b := f.New(2, 42).(*Driver)
	if a.model != "m1" || a.profile.City == "" || a.prompt != prompts.Partner {
		t.Fatalf("driver %+v", a)
	}
	if a.profile.City == b.profile.City {
		t.Fatal("the same player met the same city twice in a row")
	}
}

// The player's message overtook the ack of the bot's bubble in the room: the bubble still goes before it, so the
// next request ends on the player.
func TestDriverAckAfterACrossingMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{delay: 100 * time.Millisecond, replies: []string{"hey", "ok"}}
		r := start(t, m, quietProfile(), 12)
		r.say("hi")
		for len(r.messages()) == 0 {
			time.Sleep(50 * time.Millisecond)
		}
		synctest.Wait()
		r.say("you there") // reaches the bot before the ack
		r.ackAll()
		time.Sleep(time.Minute)
		synctest.Wait()
		var texts []string
		for _, turn := range m.history(1) {
			texts = append(texts, strings.ToLower(turn.Text))
		}
		if !slices.Equal(texts, []string{"hi", "hey", "you there"}) {
			t.Fatalf("history %q", texts)
		}
		r.stop()
	})
}

// Interrupted at each point of a turn: the bot never sends a stale bubble and always answers the latest message.
func TestDriverInterruptedAnywhere(t *testing.T) {
	for _, after := range []time.Duration{
		300 * time.Millisecond,  // settling
		2 * time.Second,         // reading or thinking
		3800 * time.Millisecond, // typing the first bubble (it goes out 4 s after "one" at the soonest)
		4600 * time.Millisecond, // typing, a pause or the gap
		5500 * time.Millisecond, // the second bubble
	} {
		t.Run(after.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				for seed := range uint64(10) {
					m := &model{delay: 300 * time.Millisecond, answer: func(h []ai.Turn) string {
						if h[len(h)-1].Text == "two" {
							return "cccc"
						}
						return "aaaa aaaa\nbbbb bbbb"
					}}
					r := start(t, m, quietProfile(), seed)
					r.say("one")
					time.Sleep(after)
					synctest.Wait()
					before := len(r.messages())
					r.ackAll()
					r.say("two")
					time.Sleep(time.Minute)
					synctest.Wait()
					got := r.messages()
					if got[len(got)-1] != "cccc" || slices.Contains(got[before:], "aaaa aaaa") || slices.Contains(got[before:], "bbbb bbbb") {
						t.Fatalf("seed %d: messages %q (%d before the interruption)", seed, got, before)
					}
					r.stop() // checks the whole act stream: no bubble after typing stop
				}
			})
		})
	}
}

// Like a player, the bot sometimes decides early or leaves, never before earliestGuessAt (D2, D13).
func TestDriverDecidesOrLeavesAfterTheThreshold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		decided, left := 0, 0
		for seed := range uint64(200) {
			m := &model{delay: 10 * time.Millisecond, replies: []string{"ok"}}
			matched := time.Now()
			r := start(t, m, quietProfile(), seed)
			time.Sleep(2 * time.Minute)
			synctest.Wait()
			r.mu.Lock()
			for i, ev := range r.acts {
				switch ev.(type) {
				case protocol.RequestVote, protocol.LeaveSession:
					if r.at[i].Sub(matched) < 45*time.Second {
						t.Fatalf("seed %d: %T after %v", seed, ev, r.at[i].Sub(matched))
					}
					if _, ok := ev.(protocol.LeaveSession); ok {
						left++
					} else {
						decided++
					}
				}
			}
			r.mu.Unlock()
			r.stop()
		}
		if decided < 15 || decided > 45 || left < 3 || left > 20 {
			t.Fatalf("decided %d, left %d of 200 rounds", decided, left)
		}
	})
}

// No healthy model when the round started: the bot picks again at its first call.
func TestDriverPicksAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{delay: 10 * time.Millisecond, replies: []string{"ok"}}
		r := start(t, m, quietProfile(), 13)
		r.d.mu.Lock()
		r.d.model = ""
		r.d.mu.Unlock()
		r.say("hi")
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := r.messages(); len(got) != 1 || got[0] != "ok" || r.d.RoundStats().ModelID != "m1" {
			t.Fatalf("messages %q, stats %+v", got, r.d.RoundStats())
		}
		r.stop()
	})
}
