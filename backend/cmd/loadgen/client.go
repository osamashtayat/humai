package main

import (
	"context"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/osamashtayat/humai/backend/internal/protocol"
)

// behaviour is how a synthetic player acts. Times are for pace 1 (a person); tests shrink them with pace.
type behaviour struct {
	pace         float64 // multiplies every think, read and typing time
	charsPerSec  float64 // typing speed
	maxMessages  int     // per round
	openerShare  float64 // rounds where this player speaks first
	earlyVote    float64 // rounds where the player asks to vote early, once allowed (D2, D11)
	leaveEarly   float64 // rounds where the player skips after 45 s (D13)
	noVote       float64 // rounds where the player lets the vote window run out (D12)
	reconnect    float64 // after a reveal: close the socket and come back on a new one, instead of queueing again
	queueTimeout time.Duration
}

func defaultBehaviour() behaviour {
	return behaviour{pace: 1, charsPerSec: 5.5, maxMessages: 12, openerShare: 0.5, earlyVote: 0.2, leaveEarly: 0.03,
		noVote: 0.05, reconnect: 0.3, queueTimeout: 90 * time.Second}
}

// client is one synthetic player. It owns its state: only its run goroutine touches it; the reader goroutine only
// forwards decoded frames.
type client struct {
	id    int
	url   string
	ip    string // X-Forwarded-For, empty to send none
	beh   behaviour
	st    *stats
	relay *relayTracker
	rng   *rand.Rand
	drop  chan struct{} // the orchestrator asks for an abrupt drop (reconnect storm)

	conn        *websocket.Conn
	frames      chan frame
	lastSeq     uint64
	round       *round    // non-nil from match_found to reveal_result (or a skip)
	state       state     // counted in the stats gauges
	findAt      time.Time // queue (again) at this time; zero: not planned
	searchSince time.Time
}

// state is what the stats gauges count a client as.
type state int

const (
	idle state = iota
	searching
	playing
)

func (c *client) setState(s state) {
	if s == c.state {
		return
	}
	c.gauge(c.state, -1)
	c.gauge(s, 1)
	c.state = s
}

func (c *client) gauge(s state, delta int64) {
	switch s {
	case searching:
		c.st.searching.Add(delta)
	case playing:
		c.st.inRound.Add(delta)
	}
}

type frame struct {
	seq uint64
	ev  protocol.ServerEvent
	err error // the socket ended
}

// round is what the player knows about the current round.
type round struct {
	id, token             string
	offset                time.Duration // server clock minus local clock
	endsAt, earliestGuess time.Time     // local clock
	mine, theirs          int
	pending               map[string]time.Time // clientMsgId → when sent
	keys                  []string             // relay keys this client noted, forgotten at the end
	nextID                int

	replyAt   time.Time // when to start typing the next message (zero: nothing planned)
	sendAt    time.Time // non-zero while "typing"
	text      string
	voteAt    time.Time // planned early vote (zero: none)
	leaveAt   time.Time // planned skip (zero: none)
	closed    bool      // round_end received: chat closed for this player
	guessAt   time.Time
	guessed   bool
	resuming  bool // resume sent, waiting for its first answer
	partnerOn bool // partner typing indicator, only tracked
}

func newClient(id int, url string, spoofIP bool, beh behaviour, st *stats, relay *relayTracker, seed uint64) *client {
	c := &client{id: id, url: url, beh: beh, st: st, relay: relay, drop: make(chan struct{}, 1),
		rng: rand.New(rand.NewPCG(seed, uint64(id)))}
	if spoofIP {
		c.ip = syntheticIP(id)
	}
	return c
}

// syntheticIP gives each client its own address in 10.0.0.0/8, so per-IP limits apply per client when the server
// trusts the load generator as a proxy (TRUSTED_PROXIES).
func syntheticIP(id int) string {
	id++ // never 10.0.0.0
	return "10." + strconv.Itoa(id>>16&255) + "." + strconv.Itoa(id>>8&255) + "." + strconv.Itoa(id&255)
}

// dur scales a person's time by the pace and adds jitter: lo..hi seconds.
func (c *client) dur(lo, hi float64) time.Duration {
	s := lo + c.rng.Float64()*(hi-lo)
	return time.Duration(s * c.beh.pace * float64(time.Second))
}

// run plays until ctx ends: connect, queue, play rounds, reconnect when the socket drops.
func (c *client) run(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		if err := c.connect(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			c.st.dialFailures.Add(1)
			c.st.error("dial")
			sleep(ctx, backoff+c.dur(0, 1))
			backoff = min(2*backoff, 30*time.Second)
			continue
		}
		backoff = time.Second
		wait := c.play(ctx)
		c.hangUp()
		if c.round == nil {
			c.setState(idle) // a search ends with its socket
		}
		if wait > 0 {
			sleep(ctx, wait)
		}
	}
	c.endRound()
}

func (c *client) connect(ctx context.Context) error {
	c.st.dials.Add(1)
	h := http.Header{}
	if c.ip != "" {
		h.Set("X-Forwarded-For", c.ip)
	}
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(dctx, c.url, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		return err
	}
	conn.SetReadLimit(64 << 10)
	c.conn = conn
	c.frames = make(chan frame, 64)
	c.st.open.Add(1)
	go c.read(ctx, conn, c.frames)
	return nil
}

// read forwards frames until the socket ends. It never touches client state.
func (c *client) read(ctx context.Context, conn *websocket.Conn, out chan<- frame) {
	defer close(out)
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			out <- frame{err: err}
			return
		}
		seq, ev, err := protocol.DecodeServer(data)
		if err != nil {
			c.st.error("decode")
			continue
		}
		out <- frame{seq: seq, ev: ev}
	}
}

// hangUp closes the socket and waits for the reader to finish.
func (c *client) hangUp() {
	if c.conn == nil {
		return
	}
	c.conn.CloseNow()
	for range c.frames { // drain until the reader closes it
	}
	c.conn, c.frames = nil, nil
	c.st.open.Add(-1)
}

func (c *client) send(ctx context.Context, ev protocol.ClientEvent) bool {
	data, err := protocol.EncodeClient(ev)
	if err != nil {
		c.st.error("encode")
		return false
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := c.conn.Write(wctx, websocket.MessageText, data); err != nil {
		return false
	}
	return true
}

// play runs one connection. It returns how long to wait before the next connection.
func (c *client) play(ctx context.Context) time.Duration {
	if c.round != nil {
		c.round.resuming = true
		if !c.send(ctx, protocol.Resume{Token: c.round.token, LastSeq: c.lastSeq}) {
			return c.dur(1, 2)
		}
	} else {
		c.lastSeq = 0
		c.findAt = time.Now()
	}
	tick := time.NewTicker(max(10*time.Millisecond, time.Duration(float64(500*time.Millisecond)*c.beh.pace)))
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return 0
		case <-c.drop:
			c.st.drops.Add(1)
			return 0 // run hangs up and reconnects at once, resuming if in a round
		case f, ok := <-c.frames:
			if !ok || f.err != nil {
				if ctx.Err() == nil {
					c.st.unexpectedCloses.Add(1)
				}
				return c.dur(0.5, 1.5)
			}
			c.lastSeq = max(c.lastSeq, f.seq)
			if wait, leave := c.handle(f.ev); leave {
				return wait
			}
		case now := <-tick.C:
			if c.round != nil {
				c.step(ctx, now)
				continue
			}
			if !c.findAt.IsZero() && now.After(c.findAt) {
				c.findAt = time.Time{}
				if !c.send(ctx, protocol.FindSession{AgeConfirmed: true}) {
					return c.dur(1, 2)
				}
				c.setState(searching)
				c.searchSince = now
			}
			if c.state == searching && now.Sub(c.searchSince) > c.beh.queueTimeout {
				c.st.queueTimeouts.Add(1)
				c.setState(idle)
				return c.dur(1, 3)
			}
		}
	}
}

// handle reacts to one server event. leave ends the connection; the next one starts after wait.
func (c *client) handle(ev protocol.ServerEvent) (wait time.Duration, leave bool) {
	now := time.Now()
	r := c.round
	if r != nil && r.resuming {
		e, isErr := ev.(protocol.ErrorEvent)
		switch {
		case isErr && (e.Code == protocol.ErrServerBusy || e.Code == protocol.ErrRateLimited):
			// refused at admission: the resume was never read; try again on the next socket
		case isErr && e.Code == protocol.ErrSessionExpired:
			r.resuming = false
			c.st.resumesExpired.Add(1)
			c.endRound()
			c.findAt = now.Add(c.dur(1, 3))
			return 0, false
		default:
			r.resuming = false
			c.st.resumesOK.Add(1)
		}
	}
	switch e := ev.(type) {
	case protocol.Searching:
	case protocol.MatchFound:
		c.setState(playing)
		off := time.Duration(e.ServerNow-now.UnixMilli()) * time.Millisecond
		c.round = &round{id: e.RoundID, token: e.ResumeToken, offset: off, pending: map[string]time.Time{},
			endsAt: time.UnixMilli(e.EndsAt).Add(-off), earliestGuess: time.UnixMilli(e.EarliestGuessAt).Add(-off)}
		r = c.round
		if c.rng.Float64() < c.beh.openerShare {
			r.replyAt = now.Add(c.dur(2, 6))
		} else {
			r.replyAt = now.Add(c.dur(8, 14))
		}
		roll := c.rng.Float64()
		switch {
		case roll < c.beh.leaveEarly:
			r.leaveAt = r.earliestGuess.Add(c.dur(0, 40))
		case roll < c.beh.leaveEarly+c.beh.earlyVote:
			r.voteAt = r.earliestGuess.Add(c.dur(0, 50))
		}
	case protocol.PartnerChatMessage:
		c.st.received.Add(1)
		if r == nil {
			return
		}
		r.theirs++
		key := r.id + "/" + e.ID
		r.keys = append(r.keys, key)
		c.relay.recv(key, now)
		if r.sendAt.IsZero() && !r.closed {
			r.replyAt = now.Add(c.dur(1, 3)) // read it, then answer
		}
	case protocol.MessageAck:
		if r == nil {
			return
		}
		if sent, ok := r.pending[e.ClientMsgID]; ok {
			delete(r.pending, e.ClientMsgID)
			key := r.id + "/" + e.ID
			r.keys = append(r.keys, key)
			c.relay.sent(key, sent)
		}
	case protocol.MessageRejected:
		c.st.reject(string(e.Code))
		if r != nil {
			delete(r.pending, e.ClientMsgID)
		}
	case protocol.PartnerTyping:
		if r != nil {
			r.partnerOn = e.State == protocol.TypingStart
		}
	case protocol.TimerSync:
		if r != nil {
			r.offset = time.Duration(e.ServerNow-now.UnixMilli()) * time.Millisecond
			r.endsAt = time.UnixMilli(e.EndsAt).Add(-r.offset)
		}
	case protocol.RoundEnd:
		if r == nil || r.closed {
			return
		}
		r.closed, r.sendAt, r.replyAt = true, time.Time{}, time.Time{}
		if c.rng.Float64() >= c.beh.noVote {
			voteEnds := time.UnixMilli(e.VoteEndsAt).Add(-r.offset)
			r.guessAt = now.Add(min(c.dur(2, 8), max(0, voteEnds.Sub(now)-time.Second)))
		}
	case protocol.PartnerDeciding:
	case protocol.RevealResult:
		switch e.Partner {
		case protocol.PartnerHuman:
			c.st.humanRounds.Add(1)
		case protocol.PartnerAI:
			c.st.aiRounds.Add(1)
		}
		c.endRound()
		if c.rng.Float64() < c.beh.reconnect {
			return c.dur(2, 5), true
		}
		c.findAt = now.Add(c.dur(2, 5))
	case protocol.ReportAck:
	case protocol.ErrorEvent:
		c.st.error(string(e.Code))
		retry := time.Duration(max(1, e.RetryAfterSec)) * time.Second
		switch e.Code {
		case protocol.ErrServerBusy, protocol.ErrRateLimited:
			// At admission the server closes the socket after this one frame; while draining it refuses find_session.
			if r == nil {
				c.setState(idle)
				return retry, true
			}
		case protocol.ErrServerAICapacity:
			c.setState(idle)
			c.findAt = now.Add(retry)
		case protocol.ErrSessionExpired:
			c.endRound()
			c.findAt = now.Add(c.dur(1, 3))
		}
	}
	return 0, false
}

// step does what is due in the round.
func (c *client) step(ctx context.Context, now time.Time) {
	r := c.round
	if r.resuming {
		return
	}
	if r.closed {
		if !r.guessed && !r.guessAt.IsZero() && now.After(r.guessAt) {
			r.guessed = true
			g := protocol.GuessHuman
			if c.rng.IntN(2) == 0 {
				g = protocol.GuessAI
			}
			if c.send(ctx, protocol.SubmitGuess{Guess: g}) {
				c.st.guesses.Add(1)
			}
		}
		return
	}
	if !r.leaveAt.IsZero() && now.After(r.leaveAt) && now.After(r.earliestGuess) {
		r.leaveAt = time.Time{}
		if c.send(ctx, protocol.LeaveSession{}) {
			c.st.leaves.Add(1) // no reveal comes for a leaver: the round is over for this player
			c.endRound()
			c.findAt = now.Add(c.dur(2, 5))
		}
		return
	}
	if !r.voteAt.IsZero() && now.After(r.voteAt) && now.After(r.earliestGuess) && r.mine >= 2 && r.theirs >= 2 {
		r.voteAt = time.Time{}
		if c.send(ctx, protocol.RequestVote{}) {
			c.st.earlyVotes.Add(1)
		}
		return
	}
	if !r.sendAt.IsZero() {
		if now.After(r.sendAt) {
			r.sendAt = time.Time{}
			r.nextID++
			id := "c" + strconv.Itoa(r.nextID)
			if c.send(ctx, protocol.ChatMessage{ClientMsgID: id, Text: r.text}) {
				r.pending[id] = time.Now()
				r.mine++
				c.st.sent.Add(1)
			}
			r.replyAt = now.Add(c.dur(10, 25)) // say something again if the partner goes quiet
		}
		return
	}
	if !r.replyAt.IsZero() && now.After(r.replyAt) && r.mine < c.beh.maxMessages && now.Before(r.endsAt) {
		r.replyAt = time.Time{}
		prev := r.text
		for r.text == prev { // the server blocks a line repeated too often in a row (BE-16)
			r.text = pickLine(c.rng)
		}
		c.send(ctx, protocol.Typing{State: protocol.TypingStart})
		r.sendAt = now.Add(time.Duration(float64(len(r.text)) / c.beh.charsPerSec * c.beh.pace * float64(time.Second)))
	}
}

// endRound forgets the round's relay entries and clears it.
func (c *client) endRound() {
	if c.round == nil {
		return
	}
	c.relay.forget(c.round.keys)
	c.round = nil
	c.setState(idle)
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
