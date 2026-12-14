package bot

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/osamashtayat/humai/backend/internal/ai"
	"github.com/osamashtayat/humai/backend/internal/persona"
	"github.com/osamashtayat/humai/backend/internal/protocol"
	"github.com/osamashtayat/humai/backend/internal/session"
	"github.com/osamashtayat/humai/backend/prompts"
)

// Pacing (plan §4.5, BE-26). Reading, thinking, the reply floor and the typing speed scale are in Pacing; the
// persona's MsPerChar range sets the typing speed; these are the parts every persona shares (settleMin/Max and the
// decide/leave chances are shared with Fake).
const (
	slowMin, slowMax         = 3 * time.Second, 8 * time.Second                // added to a "slow" reply
	gapMin, gapMax           = 500 * time.Millisecond, 1100 * time.Millisecond // between bubbles
	openMin, openMax         = 2 * time.Second, 6 * time.Second                // when the bot opens
	nudgeMin, nudgeMax       = 8 * time.Second, 15 * time.Second               // when it opens after silence instead
	waitMoreMin, waitMoreMax = 3 * time.Second, 5 * time.Second                // waiting for one more message
	typingFloor              = 600 * time.Millisecond                          // the shortest typing a bubble shows
	typingStall              = 8 * time.Second                                 // the longest it waits for a typing partner
	pauseMin, pauseMax       = 500 * time.Millisecond, 1500 * time.Millisecond // typing-stop-typing
	waitMoreChance           = 0.15                                            // waits for one more player message
	pauseChance              = 0.12                                            // a bubble's typing stops and restarts
	maxCalls                 = 20                                              // model calls per room (plan §4.5)
	maxHistory               = 40                                              // turns kept
	maxTurnBytes             = 512                                             // per turn
	leaveNote                = "gtg in a sec"                                  // the line after the call cap
)

// Completer is the part of ai.Router the driver uses.
type Completer interface {
	Pick(rng *rand.Rand) (string, error)
	Complete(ctx context.Context, modelID string, req ai.Request, rng *rand.Rand) (ai.Reply, error)
}

// Factory builds one Driver per AI round. Its New runs on the matchmaker goroutine (session.Options.NewBot), which
// is also the only user of the persona memory, so the memory needs no lock.
type Factory struct {
	router Completer
	memory *persona.Memory
	prompt func(rng *rand.Rand) prompts.ID
	pacing Pacing
	now    func() time.Time
}

// FactoryOptions configures NewFactory.
type FactoryOptions struct {
	Router Completer
	// Memory remembers what each player met lately (nil: no anti-repeat).
	Memory *persona.Memory
	// Prompt picks the partner prompt version for a room (BE-13's weights); nil: prompts.Partner.
	Prompt func(rng *rand.Rand) prompts.ID
	// Pacing sets how fast the bot answers (BE-26); zero fields take DefaultPacing's.
	Pacing Pacing
}

// NewFactory returns a factory.
func NewFactory(o FactoryOptions) *Factory {
	f := &Factory{router: o.Router, memory: o.Memory, prompt: o.Prompt, pacing: o.Pacing.withDefaults(), now: time.Now}
	if f.prompt == nil {
		f.prompt = func(*rand.Rand) prompts.ID { return prompts.Partner }
	}
	return f
}

// New returns the driver for one round. It only draws the persona, the prompt and the model: cheap, no I/O.
func (f *Factory) New(seed, playerKey uint64) session.Bot {
	rng := rand.New(rand.NewPCG(seed, seed^0xd71e))
	var recent persona.Recent
	if f.memory != nil {
		recent = f.memory.Recent(playerKey)
	}
	p := persona.Generate(rng, f.now(), recent)
	if f.memory != nil {
		f.memory.Remember(playerKey, p)
	}
	d := &Driver{router: f.router, rng: rng, profile: p, prompt: f.prompt(rng), pacing: f.pacing, seed: seed}
	d.model, _ = f.router.Pick(rng) // no healthy model: every call fails, and the bot goes quiet after one line
	return d
}

// Driver plays the AI seat with a model (BE-11, plan §4.5): it waits for the player to finish, reads while the model
// thinks, types each bubble at the persona's speed, and drops what it hadn't sent when the player interrupts. Only
// bubbles the room accepted enter the history the model sees. It opens some rounds, nudges in others, and like a
// player sometimes decides early or leaves (D2, D13), all from its seeded rng.
type Driver struct {
	router  Completer
	rng     *rand.Rand // the Run goroutine's; calls get their own
	profile persona.Profile
	prompt  prompts.ID
	pacing  Pacing
	model   string
	seed    uint64

	mu    sync.Mutex // guards stats: RoundStats runs on the room goroutine
	stats struct {
		byModel   map[string]int
		failovers int
	}
}

var (
	_ session.Bot         = (*Driver)(nil)
	_ session.BotReporter = (*Driver)(nil)
)

// RoundStats implements session.BotReporter.
func (d *Driver) RoundStats() session.BotStats {
	d.mu.Lock()
	defer d.mu.Unlock()
	st := session.BotStats{PromptVersion: d.prompt.String(), PersonaVibe: d.profile.Vibe, FailoverCount: d.stats.failovers}
	best := 0
	for m, n := range d.stats.byModel {
		if n > best || (n == best && m < st.ModelID) {
			st.ModelID, best = m, n
		}
	}
	return st // no model answered: ModelID stays empty (NULL), so no model is credited with the round
}

func (d *Driver) currentModel() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.model
}

func (d *Driver) answered(r ai.Reply) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stats.byModel == nil {
		d.stats.byModel = map[string]int{}
	}
	d.stats.byModel[r.Model]++
	if r.FailedOver {
		d.stats.failovers++
	}
}

// result is one finished model call.
type result struct {
	turn  int
	reply ai.Reply
	err   error
}

// sent is a bubble the room hasn't acked yet.
type sent struct {
	text    string
	players int // player turns in the history when it was sent
}

// state is the driver's round, owned by the Run goroutine.
type state struct {
	chatting bool
	roundID  string
	system   ai.System
	history  []ai.Turn
	pending  map[string]sent // sent bubbles waiting for their ack, by clientMsgId
	players  int             // player turns so far, to place a late ack before the messages that overtook it
	sentIDs  int
	calls    int
	scripted bool // the one scripted line for a model failure is used
	capped   bool // the call cap's goodbye line is used
	opened   bool // somebody spoke, or the bot opened

	partnerTyping bool
	settleSince   time.Time // when settling began, for the typing stall cap
	lastSaid      time.Time // the player's last message, for the reply floor
	unread        int       // runes the player sent since the bot's last turn began, for the reading time

	openAt, nudgeAt time.Time
	replyAt         time.Time // settling: when the turn starts
	waitedMore      bool      // this turn already waited for one more message

	// A turn in flight.
	turn        int // increments per turn; stale results are ignored
	cancel      context.CancelFunc
	thinking    bool      // a call is running
	retried     bool      // a bad reply was regenerated once already
	readyAt     time.Time // the reading delay ends
	read        bool      // the reading delay is over: bubbles may be typed
	bubbles     []string  // to type, in order
	typingShown bool
	typingSince time.Time // the indicator went on while the model was still answering: that time counts as typing
	floorAt     time.Time // the first bubble of this turn goes out no sooner (Pacing.MinReply)
	typingUntil time.Time // the current bubble goes out
	pauseAt     time.Time // typing-stop-typing: when typing stops
	resumeAt    time.Time // and when it starts again
	gapUntil    time.Time // between bubbles

	decideAt, leaveAt time.Time
}

// Run implements session.Bot.
func (d *Driver) Run(ctx context.Context, events <-chan protocol.ServerEvent, act func(protocol.ClientEvent)) {
	st := &state{pending: map[string]sent{}}
	results := make(chan result, 1)
	var calls sync.WaitGroup
	defer calls.Wait()
	defer func() {
		if st.cancel != nil {
			st.cancel()
		}
	}()
	static, err1 := prompts.Static(d.prompt)
	tail, err2 := prompts.Render(prompts.Persona, d.profile.Vars())
	if err := errors.Join(err1, err2); err != nil {
		return // a prompt that doesn't render is a build bug (prompts tests): the bot stays silent
	}
	st.system = ai.System{Static: static, Persona: tail}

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
			d.on(ctx, st, ev, time.Now(), act, results, &calls)
		case r := <-results:
			d.landed(ctx, st, r, time.Now(), results, &calls)
		case <-timer.C:
		}
		d.fire(ctx, st, time.Now(), act, results, &calls)
	}
}

func (d *Driver) on(ctx context.Context, st *state, ev protocol.ServerEvent, now time.Time, act func(protocol.ClientEvent),
	results chan result, calls *sync.WaitGroup) {
	switch e := ev.(type) {
	case protocol.MatchFound:
		st.chatting, st.roundID = true, e.RoundID
		at := func(ms int64) time.Time { return now.Add(time.Duration(ms-e.ServerNow) * time.Millisecond) }
		earliest, ends := at(e.EarliestGuessAt), at(e.EndsAt)
		if d.rng.Float64() < d.profile.OpenerChance {
			st.openAt = now.Add(d.between(openMin, openMax))
		} else {
			st.nudgeAt = now.Add(d.between(nudgeMin, nudgeMax))
		}
		switch r := d.rng.Float64(); {
		case r < decideChance:
			st.decideAt = earliest.Add(d.between(5*time.Second, max(ends.Sub(earliest)-15*time.Second, 6*time.Second)))
		case r < decideChance+leaveChance:
			st.leaveAt = ends.Add(-d.between(5*time.Second, 20*time.Second))
		}
	case protocol.PartnerChatMessage:
		if !st.chatting {
			return
		}
		st.opened = true
		st.openAt, st.nudgeAt = time.Time{}, time.Time{}
		d.interrupt(st, act)
		st.add(ai.Turn{Role: ai.Player, Text: e.Text})
		st.players++
		st.lastSaid = now
		st.unread += len([]rune(e.Text))
		if st.replyAt.IsZero() {
			st.settleSince = now
			st.waitedMore = false
		}
		st.replyAt = now.Add(d.between(settleMin, settleMax)) // more messages push the reply back
	case protocol.PartnerTyping:
		st.partnerTyping = e.State == protocol.TypingStart
	case protocol.MessageAck:
		if b, ok := st.pending[e.ClientMsgID]; ok { // delivered: now it is part of the conversation
			delete(st.pending, e.ClientMsgID)
			st.addBot(b)
		}
	case protocol.MessageRejected:
		delete(st.pending, e.ClientMsgID) // blocked (moderation): the player never saw it
	case protocol.RoundEnd, protocol.RevealResult:
		d.interrupt(st, act)
		*st = state{pending: map[string]sent{}, system: st.system, turn: st.turn} // it never votes (D12)
	}
}

// interrupt drops the turn in flight: the call is cancelled and bubbles not yet sent never enter history.
func (d *Driver) interrupt(st *state, act func(protocol.ClientEvent)) {
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.turn++
	st.thinking, st.retried, st.read = false, false, false
	st.bubbles = nil
	st.readyAt, st.typingUntil, st.pauseAt, st.resumeAt, st.gapUntil = time.Time{}, time.Time{}, time.Time{},
		time.Time{}, time.Time{}
	st.typingSince, st.floorAt = time.Time{}, time.Time{}
	if st.typingShown {
		st.typingShown = false
		act(protocol.Typing{State: protocol.TypingStop})
	}
}

// startTurn begins a turn: the model call starts now, and reading and thinking run alongside it.
func (d *Driver) startTurn(ctx context.Context, st *state, now time.Time, opener bool, results chan result,
	calls *sync.WaitGroup) {
	st.readyAt = now.Add(d.reading(st.unread) + d.between(d.pacing.ThinkMin, d.pacing.ThinkMax))
	st.unread = 0
	if !opener && !st.lastSaid.IsZero() {
		st.floorAt = st.lastSaid.Add(d.pacing.MinReply)
	}
	if d.rng.Float64() < d.profile.SlowReplyChance {
		st.readyAt = st.readyAt.Add(d.between(slowMin, slowMax))
	}
	if opener {
		st.add(ai.Turn{Role: ai.Note, Text: ai.OpenerNote})
	}
	d.call(ctx, st, results, calls)
}

func (d *Driver) call(ctx context.Context, st *state, results chan result, calls *sync.WaitGroup) {
	if st.calls >= maxCalls {
		st.thinking = false
		if !st.capped {
			st.capped = true
			st.bubbles = []string{leaveNote}
		}
		return
	}
	st.calls++
	rng := rand.New(rand.NewPCG(d.seed, uint64(st.calls))) // the router's failover pick, owned by this call
	if d.currentModel() == "" {                            // every breaker was open when the round started: try again now
		if m, err := d.router.Pick(rng); err == nil {
			d.mu.Lock()
			d.model = m
			d.mu.Unlock()
		}
	}
	model := d.currentModel()
	st.thinking = true
	cctx, cancel := context.WithCancel(ctx)
	st.cancel = cancel
	req := ai.Request{System: st.system, History: append([]ai.Turn(nil), st.history...), Session: st.roundID}
	turn := st.turn
	calls.Go(func() {
		reply, err := d.router.Complete(cctx, model, req, rng)
		select {
		case results <- result{turn: turn, reply: reply, err: err}:
		case <-cctx.Done(): // interrupted or the round is over: nobody reads it
		}
	})
}

// landed handles a finished call: clean bubbles to type, one regeneration for a reply that gives the bot away, a
// scripted filler when it fails twice, and one scripted line for a model failure, else silence.
func (d *Driver) landed(ctx context.Context, st *state, r result, now time.Time, results chan result, calls *sync.WaitGroup) {
	if r.turn != st.turn || !st.thinking {
		return
	}
	st.thinking = false
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	if r.err != nil {
		if !st.scripted {
			st.scripted = true
			st.bubbles = persona.Filler(d.profile, d.rng)
		}
		return
	}
	d.answered(r.reply)
	c := persona.Clean(r.reply.Raw, d.profile, d.rng)
	if c.Problem == persona.ProblemNone {
		st.bubbles = c.Bubbles
		return
	}
	if !st.retried {
		st.retried = true
		d.call(ctx, st, results, calls)
		return
	}
	st.bubbles = persona.Filler(d.profile, d.rng)
}

func (d *Driver) fire(ctx context.Context, st *state, now time.Time, act func(protocol.ClientEvent), results chan result,
	calls *sync.WaitGroup) {
	due := func(t time.Time) bool { return !t.IsZero() && !now.Before(t) }
	if !st.chatting {
		return
	}
	if due(st.leaveAt) {
		st.leaveAt = time.Time{}
		d.interrupt(st, act)
		act(protocol.LeaveSession{})
		st.chatting = false // left: nothing more to say this round
		return
	}
	if due(st.decideAt) {
		st.decideAt = time.Time{}
		act(protocol.RequestVote{}) // refused (vote.too_early) without 2 messages each; the bot just carries on
	}
	switch {
	case due(st.openAt) || due(st.nudgeAt):
		st.openAt, st.nudgeAt = time.Time{}, time.Time{}
		if !st.opened {
			st.opened = true
			d.startTurn(ctx, st, now, true, results, calls)
		}
	case due(st.replyAt):
		switch {
		case st.partnerTyping && now.Sub(st.settleSince) < typingStall:
			st.replyAt = now.Add(d.between(settleMin, settleMax)) // still typing: wait for them to finish
			return
		case !st.waitedMore && d.rng.Float64() < waitMoreChance:
			st.waitedMore = true // sometimes waits to see if one more message comes
			st.replyAt = now.Add(d.between(waitMoreMin, waitMoreMax))
			return
		}
		st.replyAt = time.Time{}
		d.startTurn(ctx, st, now, false, results, calls)
	}
	d.typeNext(st, now, act)
}

// typeNext advances the typing of the bubbles in hand once the reading delay is over.
func (d *Driver) typeNext(st *state, now time.Time, act func(protocol.ClientEvent)) {
	due := func(t time.Time) bool { return !t.IsZero() && !now.Before(t) }
	if !st.readyAt.IsZero() {
		if now.Before(st.readyAt) {
			return
		}
		st.readyAt, st.read = time.Time{}, true
	}
	if !st.read {
		return
	}
	if len(st.bubbles) == 0 {
		if st.thinking && !st.typingShown { // the model is slow: people pause, then start typing anyway
			st.typingShown, st.typingSince = true, now
			act(protocol.Typing{State: protocol.TypingStart})
		}
		if !st.thinking {
			st.read = false // turn over
			st.typingSince, st.floorAt = time.Time{}, time.Time{}
			if st.typingShown {
				st.typingShown = false
				act(protocol.Typing{State: protocol.TypingStop})
			}
		}
		return
	}
	switch {
	case due(st.gapUntil):
		st.gapUntil = time.Time{}
	case !st.gapUntil.IsZero():
		return
	case due(st.pauseAt):
		st.pauseAt = time.Time{}
		st.typingShown = false
		act(protocol.Typing{State: protocol.TypingStop})
		return
	case due(st.resumeAt):
		st.resumeAt = time.Time{}
		st.typingShown = true
		act(protocol.Typing{State: protocol.TypingStart})
		return
	case !st.pauseAt.IsZero() || !st.resumeAt.IsZero():
		return
	case due(st.typingUntil):
		st.typingUntil = time.Time{}
		text := st.bubbles[0]
		st.bubbles = st.bubbles[1:]
		st.sentIDs++
		id := "b" + strconv.Itoa(st.sentIDs)
		st.pending[id] = sent{text: text, players: st.players}
		st.typingShown = false // the room turns the indicator off before the message
		act(protocol.ChatMessage{ClientMsgID: id, Text: text})
		if len(st.bubbles) > 0 {
			st.gapUntil = now.Add(d.between(gapMin, gapMax))
		}
		return
	case !st.typingUntil.IsZero():
		return
	}
	// Start typing the next bubble. Typing shown while the model was still answering counts towards it, and the
	// turn's first bubble never beats the reply floor.
	from := now
	if !st.typingSince.IsZero() {
		from, st.typingSince = st.typingSince, time.Time{}
	}
	until := later(from.Add(d.typing(st.bubbles[0])), now.Add(typingFloor))
	if !st.floorAt.IsZero() {
		until = later(until, st.floorAt)
		st.floorAt = time.Time{}
	}
	if !st.typingShown {
		st.typingShown = true
		act(protocol.Typing{State: protocol.TypingStart})
	}
	st.typingUntil = until
	if d.rng.Float64() < pauseChance {
		pause := d.between(pauseMin, pauseMax)
		st.pauseAt = now.Add(until.Sub(now) / 2)
		st.resumeAt = st.pauseAt.Add(pause)
		st.typingUntil = st.typingUntil.Add(pause)
	}
}

// reading is how long the player's unread messages take to read, ±20%, within [ReadMin, ReadMax].
func (d *Driver) reading(runes int) time.Duration {
	t := time.Duration(float64(time.Duration(runes)*d.pacing.ReadPerChar) * (0.8 + 0.4*d.rng.Float64()))
	return min(max(t, d.pacing.ReadMin), d.pacing.ReadMax)
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// typing is how long a bubble takes at the persona's speed scaled by Pacing.TypingSpeed, ±15%, at most MaxTyping.
func (d *Driver) typing(text string) time.Duration {
	lo, hi := d.profile.MsPerChar[0], d.profile.MsPerChar[1]
	ms := lo
	if hi > lo {
		ms += d.rng.IntN(hi - lo + 1)
	}
	jitter := 0.85 + 0.3*d.rng.Float64()
	t := time.Duration(float64(len([]rune(text))*ms)*jitter/d.pacing.TypingSpeed) * time.Millisecond
	return min(t, d.pacing.MaxTyping)
}

func (d *Driver) between(lo, hi time.Duration) time.Duration {
	if hi <= lo {
		return lo
	}
	return lo + time.Duration(d.rng.Int64N(int64(hi-lo)))
}

// add appends a turn, capped in size, and trims the history.
func (st *state) add(t ai.Turn) {
	st.history = append(st.history, clip(t))
	st.trim()
}

// clip caps a turn at maxTurnBytes.
func clip(t ai.Turn) ai.Turn {
	if len(t.Text) > maxTurnBytes {
		t.Text = strings.ToValidUTF8(t.Text[:maxTurnBytes], "") // drops a rune cut in half
	}
	return t
}

// trim keeps the last maxHistory turns; the oldest go first, and the history never starts with a bot turn.
func (st *state) trim() {
	if len(st.history) > maxHistory {
		st.history = st.history[len(st.history)-maxHistory:]
		for len(st.history) > 0 && st.history[0].Role == ai.Bot {
			st.history = st.history[1:]
		}
	}
}

// addBot adds an acked bubble. Player messages that reached the bot after it was sent (the two crossed in the room)
// stay after it, so the history reads as the player saw it and never ends on the bot while a message waits.
func (st *state) addBot(b sent) {
	t := ai.Turn{Role: ai.Bot, Text: b.text}
	later := st.players - b.players
	i := len(st.history)
	for ; i > 0 && later > 0; i-- {
		if st.history[i-1].Role == ai.Player {
			later--
		}
	}
	if later > 0 { // the messages it crossed were trimmed away already
		i = len(st.history)
	}
	st.history = slices.Insert(st.history, i, clip(t))
	st.trim()
}

func (st *state) next() time.Time {
	var n time.Time
	for _, t := range []time.Time{st.openAt, st.nudgeAt, st.replyAt, st.readyAt, st.typingUntil, st.pauseAt,
		st.resumeAt, st.gapUntil, st.decideAt, st.leaveAt} {
		if !t.IsZero() && (n.IsZero() || t.Before(n)) {
			n = t
		}
	}
	return n
}
