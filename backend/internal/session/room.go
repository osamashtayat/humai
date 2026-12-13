package session

import (
	"context"
	"crypto/rand"
	"hash/fnv"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/osamashtayat/humai/backend/internal/analytics"
	"github.com/osamashtayat/humai/backend/internal/matchmaker"
	"github.com/osamashtayat/humai/backend/internal/moderation"
	"github.com/osamashtayat/humai/backend/internal/protocol"
	"github.com/osamashtayat/humai/backend/internal/ws"
)

// maxRepeats is how many identical messages in a row a seat may send; the next one is spam (BE-16).
const maxRepeats = 2

// maxAcks bounds the clientMsgIds a seat remembers for retries. The chat rate limit (2/s) and the 120 s clock keep a
// real round far below it.
const maxAcks = 512

type phase uint8

const (
	phaseMatched  phase = iota // paired, match_found not sent yet
	phaseChatting              // in the chat
	phaseVoting                // chat closed for this seat, vote window open
	phaseDone                  // revealed, skipped or gone; the connection is back with the lobby
)

type seat struct {
	conn     Conn // nil when the player was already gone when the pair arrived
	bot      bool // a bot seat: its Conn is a botConn, it is never requeued or handed to the lobby
	ticket   matchmaker.Ticket
	queuedAt time.Time
	deadline time.Time

	phase      phase
	gone       bool // left before match_found (cancel_search or closed socket)
	accepted   int  // messages acked this round (D11 counts these)
	acks       map[string]protocol.MessageAck
	voteEndsAt time.Time
	guess      *protocol.Guess
	typing     typingNormalizer // this seat's typing, as its partner sees it
	doneAt     time.Time        // when this seat's round ended (reveal or skip), for its report window
	reported   bool             // one report per seat per round
	lastText   uint64           // hash of the seat's last message, case and spacing folded (never the text)
	repeats    int              // how many times in a row it was sent
	stopWatch  func() bool
	token      string    // resume token (human seats of a started round)
	graceEnds  time.Time // non-zero while the seat's connection is gone and it may still resume (BE-06)

	// For the analytics outcome (BE-14), set when this seat's chat closes.
	endReason analytics.EndReason
	closedAt  time.Time
	seen      int // accepted messages in the room by then, both sides
}

func (s *seat) detached() bool { return !s.graceEnds.IsZero() }

func (s *seat) send(ev protocol.ServerEvent) {
	if s.conn != nil {
		s.conn.Send(ev)
	}
}

type roomMsg struct {
	from uint64
	ev   protocol.ClientEvent // nil means the connection is gone
	conn Conn                 // the new connection, on a resume routed by the lobby
}

// Room is one round: two human seats, or a human and a bot seat (BE-07). Its run goroutine owns all of its state; other goroutines only post to its inbox.
type Room struct {
	lobby    *Lobby
	id       string
	revealAt time.Time
	seats    [2]*seat
	inbox    chan roomMsg
	postMu   sync.RWMutex // tryPost holds it shared; the end of run takes it to stop posts before the last drain
	closed   bool         // under postMu: run has returned, nothing reads the inbox any more
	done     chan struct{}
	bot      Bot      // nil in a human round
	botConn  *botConn // the bot seat's connection

	intended matchmaker.Target // what the matchmaker aimed for, for analytics
	fellBack bool
	opener   *seat // the seat whose message was accepted first; nil while nobody has spoken
	stopBot  func()

	// ring holds the last ringSize accepted messages, only so a report can capture them (D6). Nothing else reads
	// it, it is never logged, and it is dropped when the room ends: ReportWindow after the last seat is done.
	ring     []ringMsg
	ringNext int

	started         bool
	startedAt       time.Time
	endsAt          time.Time
	earliestGuessAt time.Time
	nextMsg         uint64
	nextSync        time.Time
}

var _ ws.Owner = (*Room)(nil)

func newRoom(l *Lobby, o matchmaker.Outcome, a, b Conn, bot Bot) *Room {
	r := &Room{
		lobby:    l,
		id:       rand.Text(),
		revealAt: o.RevealAt,
		intended: o.Intended,
		fellBack: o.FellBack(),
		inbox:    make(chan roomMsg, 32),
		done:     make(chan struct{}),
	}
	r.seats[0] = &seat{conn: a, ticket: o.A, queuedAt: o.QueuedAtA, deadline: o.DeadlineA, gone: a == nil,
		acks: map[string]protocol.MessageAck{}}
	r.seats[1] = &seat{conn: b, ticket: o.B, queuedAt: o.QueuedAtB, deadline: o.DeadlineB, gone: b == nil,
		acks: map[string]protocol.MessageAck{}}
	if bot != nil {
		r.bot = bot
		r.botConn = b.(*botConn)
		r.seats[1].bot = true
	}
	for _, s := range r.seats {
		if _, isBot := s.conn.(*botConn); s.conn != nil && !isBot { // a bot seat ends with the room, not a socket
			id := s.conn.ID()
			// A closed socket reaches the room even if Disconnected went to the lobby during the hand-over.
			s.stopWatch = context.AfterFunc(s.conn.Context(), func() { r.post(roomMsg{from: id}) })
		}
	}
	return r
}

// HandleEvent implements ws.Owner. It never blocks for long: the room drains its inbox continuously.
func (r *Room) HandleEvent(p *ws.Player, ev protocol.ClientEvent) {
	r.post(roomMsg{from: p.ID(), ev: ev})
}

// Disconnected implements ws.Owner.
func (r *Room) Disconnected(p *ws.Player) { r.post(roomMsg{from: p.ID()}) }

// post delivers m to the room; false once the room has ended. A message it accepts is always read: by the loop, or
// by the drain at the end of run.
func (r *Room) post(m roomMsg) bool {
	r.postMu.RLock()
	defer r.postMu.RUnlock()
	if r.closed {
		return false
	}
	select {
	case r.inbox <- m:
		return true
	case <-r.done:
		return false
	}
}

func (r *Room) run(ctx context.Context) {
	defer r.drain()
	defer close(r.done)
	defer func() { clear(r.ring); r.ring = nil }() // the report buffer goes with the room (D6)
	if r.bot != nil {
		botCtx, stopBot := context.WithCancel(ctx)
		botDone := make(chan struct{})
		id := r.botConn.id
		act := func(ev protocol.ClientEvent) {
			select { // gives up once the bot is stopped, so a full inbox at the end can't hold the room
			case r.inbox <- roomMsg{from: id, ev: ev}:
			case <-botCtx.Done():
			}
		}
		go func() {
			defer close(botDone)
			r.bot.Run(botCtx, r.botConn.events, act)
		}()
		r.stopBot = stopBot // called once the player is done: the bot doesn't play into the report window
		defer func() { stopBot(); <-botDone }()
	}
	defer func() {
		for _, s := range r.seats {
			if s.stopWatch != nil {
				s.stopWatch()
			}
			if s.token != "" {
				r.lobby.forget(s.token)
			}
		}
	}()
	timer := time.NewTimer(0)
	defer timer.Stop()
	if !timer.Stop() {
		<-timer.C
	}
	r.settleGhosts(ctx)
	drain := r.lobby.drainc
	for !r.finished(drain == nil) {
		if next := r.next(); !next.IsZero() {
			timer.Reset(time.Until(next))
		}
		select {
		case <-ctx.Done():
			return
		case m := <-r.inbox:
			r.handle(ctx, m, time.Now())
		case <-timer.C:
			r.tick(ctx, time.Now())
		case <-drain: // shutdown: the report window ends now
			drain = nil
		}
		if r.stopBot != nil && r.humansDone() {
			r.stopBot()
			r.stopBot = nil
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}
}

// humansDone: every human seat is done. A bot seat never keeps a room alive on its own.
func (r *Room) humansDone() bool {
	for _, s := range r.seats {
		if !s.bot && (s.phase != phaseDone || s.detached()) {
			return false
		}
	}
	return true
}

// finished: every human seat is done and, for a round that started, its report window (D6) has passed or the
// server is shutting down.
func (r *Room) finished(draining bool) bool {
	if !r.humansDone() {
		return false
	}
	return !r.started || draining || !time.Now().Before(r.reportUntil()) // a zero time is always before now
}

// reportUntil is when the last human seat's report window closes. A seat whose socket is closed can't report, so
// it keeps nothing alive: with both gone the room (and its ring) ends at once.
func (r *Room) reportUntil() time.Time {
	var t time.Time
	for _, s := range r.seats {
		if !s.bot && s.conn != nil && s.conn.Context().Err() == nil && s.doneAt.After(t) {
			t = s.doneAt
		}
	}
	if t.IsZero() {
		return t
	}
	return t.Add(ReportWindow)
}

// next is the earliest time the room has something to do on its own.
func (r *Room) next() time.Time {
	if !r.started {
		return r.revealAt
	}
	if r.humansDone() {
		return r.reportUntil() // never zero here: finished would have ended the loop
	}
	var n time.Time
	for _, s := range r.seats {
		n = earliest(n, s.graceEnds)
		switch s.phase {
		case phaseChatting:
			n = earliest(n, r.endsAt)
			n = earliest(n, r.nextSync)
			n = earliest(n, s.typing.next())
		case phaseVoting:
			n = earliest(n, s.voteEndsAt)
		}
	}
	return n
}

func (r *Room) seatOf(id uint64) (s, other *seat) {
	for i, st := range r.seats {
		if st.conn != nil && st.conn.ID() == id {
			return st, r.seats[1-i]
		}
	}
	return nil, nil
}

// settleGhosts ends a round that can't start because a seat left before match_found: the survivor goes back to the
// head of the queue with its original queue time and deadline and never notices (plan §3.2, issue #12).
func (r *Room) settleGhosts(ctx context.Context) {
	if r.started {
		return
	}
	for _, s := range r.seats {
		if s.conn != nil && s.conn.Context().Err() != nil {
			s.gone = true
		}
	}
	if !r.seats[0].gone && !r.seats[1].gone {
		return
	}
	for _, s := range r.seats {
		if s.phase == phaseDone {
			continue
		}
		s.phase = phaseDone
		if s.gone {
			r.release(s)
			continue
		}
		if s.bot { // an AI round whose player left before match_found: nobody to requeue
			continue
		}
		r.lobby.requeue(ctx, s.conn, s.ticket, s.queuedAt, s.deadline)
	}
}

func (r *Room) handle(ctx context.Context, m roomMsg, now time.Time) {
	if m.conn != nil {
		r.resume(m.conn, m.ev.(protocol.Resume), now)
		return
	}
	s, o := r.seatOf(m.from)
	if s == nil {
		return
	}
	if ev, ok := m.ev.(protocol.Report); ok { // during the round or up to ReportWindow after it (D6)
		r.report(s, o, ev, now)
		return
	}
	if s.phase == phaseDone {
		// The seat is back with the lobby, but this event crossed the hand-back (find_session right after the
		// reveal, say): the lobby answers it.
		if m.ev != nil && s.conn != nil && !s.bot {
			r.lobby.handle(s.conn, m.ev)
		}
		return
	}
	if !r.started {
		switch m.ev.(type) {
		case nil, protocol.CancelSearch: // gone before match_found: the same path as a closed tab (issue #12)
			s.gone = true
			r.settleGhosts(ctx)
		}
		return
	}
	switch ev := m.ev.(type) {
	case nil:
		r.detach(s, o, now)
	case protocol.ChatMessage:
		r.chat(s, o, ev, now)
	case protocol.Typing:
		if s.phase != phaseChatting {
			return
		}
		if ev.State == protocol.TypingStart {
			s.typing.start(now)
		} else {
			s.typing.stop(now)
		}
		r.relayTyping(s, o, s.typing.tick(now))
	case protocol.RequestVote:
		switch {
		case s.phase != phaseChatting:
			s.send(protocol.ErrorEvent{Code: protocol.ErrVoteAlreadyCast})
		case now.Before(r.earliestGuessAt) || s.accepted < 2 || o.accepted < 2:
			s.send(protocol.ErrorEvent{Code: protocol.ErrVoteTooEarly})
		default:
			r.closeChat(s, o, protocol.RoundEndEarlyGuess, now)
			if o.phase == phaseChatting {
				o.send(protocol.PartnerDeciding{})
			}
		}
	case protocol.LeaveSession:
		if now.Before(r.earliestGuessAt) {
			s.send(protocol.ErrorEvent{Code: protocol.ErrLeaveTooEarly})
			return
		}
		r.abandon(s, o, now)
	case protocol.SubmitGuess:
		switch {
		case s.phase == phaseChatting:
			s.send(protocol.ErrorEvent{Code: protocol.ErrVoteTooEarly})
		case s.guess != nil:
			s.send(protocol.ErrorEvent{Code: protocol.ErrVoteAlreadyCast})
		default:
			g := ev.Guess
			s.guess = &g
			r.reveal(s)
		}
	}
	// find_session, cancel_search and resume (sent on a new connection, so the lobby routes it) mean nothing inside a
	// started round; report waits for BE-18.
}

func (r *Room) chat(s, o *seat, ev protocol.ChatMessage, now time.Time) {
	if s.phase != phaseChatting {
		return // the seat's own chat is closed; its client has locked the composer
	}
	if ack, ok := s.acks[ev.ClientMsgID]; ok {
		s.send(ack) // a retry: acked again, never relayed twice
		return
	}
	if h := repeatHash(ev.Text); h == s.lastText {
		s.repeats++
	} else {
		s.lastText, s.repeats = h, 1
	}
	if s.repeats > maxRepeats || !r.lobby.opts.Moderator.Allow(ev.Text) {
		s.send(protocol.MessageRejected{ClientMsgID: ev.ClientMsgID, Code: protocol.ErrChatBlockedContent})
		return
	}
	r.nextMsg++
	ack := protocol.MessageAck{ClientMsgID: ev.ClientMsgID, ID: "m" + strconv.FormatUint(r.nextMsg, 10), At: now.UnixMilli()}
	if len(s.acks) < maxAcks {
		s.acks[ev.ClientMsgID] = ack
	}
	s.accepted++
	r.remember(s, ev.Text, now)
	if r.opener == nil {
		r.opener = s
	}
	stops := s.typing.message()
	// A partner who locked their chat to vote (D2) gets nothing: the sender may keep typing into a closed chat.
	if o.phase == phaseChatting {
		r.relayTyping(s, o, stops)
		o.send(protocol.PartnerChatMessage{ID: ack.ID, Text: ev.Text, At: ack.At})
	}
	s.send(ack)
}

// relayTyping shows s's typing to o. A detached partner gets none: typing would only crowd its replay ring, and a
// resume sends the current state instead.
func (r *Room) relayTyping(s, o *seat, states []protocol.TypingState) {
	if o.phase != phaseChatting || o.detached() {
		return
	}
	for _, st := range states {
		o.send(protocol.PartnerTyping{State: st})
	}
}

// closeChat ends the chat for s (timeout, early guess or partner left) and opens its 20 s vote window (D12).
func (r *Room) closeChat(s, o *seat, reason protocol.RoundEndReason, now time.Time) {
	r.relayTyping(s, o, s.typing.message())
	s.typing.reset()
	s.endReason, s.closedAt, s.seen = endReasonOf(reason), now, int(r.nextMsg)
	s.phase = phaseVoting
	s.voteEndsAt = now.Add(r.lobby.opts.VoteWindow)
	s.send(protocol.RoundEnd{Reason: reason, VoteEndsAt: s.voteEndsAt.UnixMilli()})
}

// abandon ends the round for s with no reveal and no score (skip, D13, or a closed socket); the partner, if still
// chatting, gets partner_left and its vote window at once (D2).
func (r *Room) abandon(s, o *seat, now time.Time) {
	r.relayTyping(s, o, s.typing.message())
	s.typing.reset()
	if s.phase == phaseChatting { // a seat that leaves during its vote window keeps the reason its chat closed for
		s.endReason, s.closedAt, s.seen = analytics.EndAbandoned, now, int(r.nextMsg)
	}
	r.record(s)
	s.phase, s.doneAt = phaseDone, now
	r.release(s)
	if o.phase == phaseChatting {
		r.closeChat(o, s, protocol.RoundEndPartnerLeft, now)
	}
}

// reveal tells s who the partner was. YourGuess and Correct are null without a vote (D12); the model and persona are
// never named.
func (r *Room) reveal(s *seat) {
	partner, truth := protocol.PartnerHuman, protocol.GuessHuman
	if r.partnerOf(s).bot {
		partner, truth = protocol.PartnerAI, protocol.GuessAI
	}
	res := protocol.RevealResult{Partner: partner, YourGuess: s.guess}
	if r.lobby.opts.GlobalAccuracy != nil {
		res.Stats.GlobalAccuracy = r.lobby.opts.GlobalAccuracy()
	}
	if s.guess != nil {
		correct := *s.guess == truth
		res.Correct = &correct
	}
	r.record(s)
	s.phase, s.doneAt = phaseDone, time.Now()
	r.release(s) // first, so a find_session sent on seeing the reveal reaches the lobby
	s.send(res)
}

func (r *Room) partnerOf(s *seat) *seat {
	if r.seats[0] == s {
		return r.seats[1]
	}
	return r.seats[0]
}

// release hands a human seat's connection back to the lobby. A bot seat has nowhere to go.
func (r *Room) release(s *seat) {
	if !s.bot && s.conn != nil {
		var from *Room
		if r.started {
			from = r // a report may still come for ReportWindow
		}
		r.lobby.release(s.conn, from)
	}
}

func (r *Room) tick(ctx context.Context, now time.Time) {
	if !r.started {
		if now.Before(r.revealAt) {
			return
		}
		r.settleGhosts(ctx)
		if r.humansDone() {
			return
		}
		r.start(now)
		return
	}
	for i, s := range r.seats {
		o := r.seats[1-i]
		if s.phase == phaseChatting {
			r.relayTyping(s, o, s.typing.tick(now))
		}
	}
	for i, s := range r.seats {
		o := r.seats[1-i]
		if s.phase == phaseChatting && !now.Before(r.endsAt) {
			r.closeChat(s, o, protocol.RoundEndTimeout, r.endsAt)
		}
	}
	for _, s := range r.seats {
		if s.phase == phaseVoting && !now.Before(s.voteEndsAt) {
			r.reveal(s)
		}
	}
	if !r.nextSync.IsZero() && !now.Before(r.nextSync) {
		r.nextSync = now.Add(r.lobby.opts.TimerSync)
		for _, s := range r.seats {
			if s.phase == phaseChatting {
				s.send(r.timerSync(now))
			}
		}
	}
	for i, s := range r.seats {
		if s.detached() && !now.Before(s.graceEnds) {
			s.graceEnds = time.Time{} // gone for good: BE-05 rules from here
			if s.phase != phaseDone {
				r.abandon(s, r.seats[1-i], now)
			}
		}
	}
}

// drain runs last: once no post can land any more, it answers the resumes that reached the inbox too late.
func (r *Room) drain() {
	r.postMu.Lock()
	r.closed = true
	r.postMu.Unlock()
	for {
		select {
		case m := <-r.inbox:
			if m.conn != nil {
				r.refuseResume(m.conn, m.ev.(protocol.Resume).LastSeq)
			}
		default:
			return
		}
	}
}

// refuseResume answers a resume this room can't take: the connection goes back to the lobby, and session.expired is
// numbered after the client's lastSeq so a client that drops seq <= lastSeq still reads it.
func (r *Room) refuseResume(c Conn, lastSeq uint64) {
	r.lobby.release(c, nil)
	c.Continue(lastSeq, nil)
	c.Send(protocol.ErrorEvent{Code: protocol.ErrSessionExpired})
}

func (r *Room) timerSync(now time.Time) protocol.TimerSync {
	return protocol.TimerSync{ServerNow: now.UnixMilli(), EndsAt: r.endsAt.UnixMilli()}
}

// detach holds a seat whose connection dropped for the resume grace (BE-06). The round goes on: what the seat is
// sent meanwhile is numbered and kept by its old connection for the replay; the partner sees its typing stop and
// nothing else until the grace ends (then partner_left, as for a closed tab).
func (r *Room) detach(s, o *seat, now time.Time) {
	if s.detached() || s.bot {
		return
	}
	s.graceEnds = now.Add(r.lobby.opts.ResumeGrace)
	r.relayTyping(s, o, s.typing.message())
	s.typing.reset()
}

// resume moves a seat to the connection c that presented its token: the events after LastSeq are replayed with their
// own seq, then timer_sync and the partner's typing state. A token this room doesn't hold, a seat already gone, or a
// gap larger than the replay ring gets session.expired.
func (r *Room) resume(c Conn, ev protocol.Resume, now time.Time) {
	var s, o *seat
	for i, st := range r.seats {
		if !st.bot && st.token != "" && st.token == ev.Token {
			s, o = st, r.seats[1-i]
		}
	}
	expired := func() { r.refuseResume(c, ev.LastSeq) }
	if s == nil || s.conn == nil || (s.phase == phaseDone && !s.detached()) {
		expired()
		return
	}
	if s.conn.ID() == c.ID() {
		return // already this connection's seat (it can't happen: the lobby routes a resume only from a fresh connection)
	}
	old := s.conn
	_, frames, ok := old.Sent(ev.LastSeq)
	if !ok {
		expired()
		return
	}
	if s.stopWatch != nil {
		s.stopWatch()
		s.stopWatch = nil
	}
	old.Close(ws.ErrReplaced) // a socket the server hadn't noticed was dead yet
	if !s.detached() && s.phase == phaseChatting {
		r.relayTyping(s, o, s.typing.message()) // what the old socket was typing is gone with it
		s.typing.reset()
	}
	s.graceEnds = time.Time{}
	if s.phase == phaseDone {
		// Revealed while away: replay it; the round has nothing more for the new connection, so it goes to the lobby.
		s.conn = c            // the report window (D6) follows the new socket
		r.lobby.release(c, r) // and a report from it still reaches this round
		c.Continue(ev.LastSeq, frames)
		return
	}
	s.conn = c
	r.lobby.moved(r, old, c)
	c.SetOwner(r)
	id := c.ID()
	s.stopWatch = context.AfterFunc(c.Context(), func() { r.post(roomMsg{from: id}) })
	if !c.Continue(ev.LastSeq, frames) {
		c.Close(ws.ErrClosed) // dropped again (or a stream it can't continue): its stopWatch detaches the seat
		return
	}
	s.send(r.timerSync(now))
	if s.phase == phaseChatting && o.phase == phaseChatting {
		state := protocol.TypingStop
		if o.typing.shown {
			state = protocol.TypingStart
		}
		s.send(protocol.PartnerTyping{State: state})
	}
}

func (r *Room) start(now time.Time) {
	r.started = true
	r.startedAt = now
	r.endsAt = now.Add(r.lobby.opts.RoundLength)
	r.earliestGuessAt = now.Add(r.lobby.opts.EarliestGuess)
	r.nextSync = now.Add(r.lobby.opts.TimerSync)
	for _, s := range r.seats {
		s.phase = phaseChatting
		token := rand.Text() // a bot seat gets one too, so match_found has the same shape; only human ones resume
		if !s.bot {
			s.token = token
			r.lobby.addTokens(r, token)
		}
		s.send(protocol.MatchFound{
			RoundID:         r.id,
			ServerNow:       now.UnixMilli(),
			EndsAt:          r.endsAt.UnixMilli(),
			EarliestGuessAt: r.earliestGuessAt.UnixMilli(),
			ResumeToken:     token,
		})
	}
}

// repeatHash identifies a message up to case and spacing, so a seat can't flood one line (BE-16).
func repeatHash(text string) uint64 {
	h := fnv.New64a()
	for i, w := range strings.Fields(strings.ToLower(text)) {
		if i > 0 {
			h.Write([]byte{' '})
		}
		h.Write([]byte(w))
	}
	return h.Sum64()
}

// record hands the analytics writer this human seat's outcome (BE-14): counts, times and kinds only, never text or
// anything that identifies the player or links the two seats of a human round.
func (r *Room) record(s *seat) {
	if s.bot || !r.started {
		return
	}
	o := analytics.Outcome{
		Start:          r.startedAt,
		Partner:        analytics.Human,
		Intended:       analytics.Human,
		Wait:           max(0, r.startedAt.Sub(s.queuedAt)),
		EndReason:      s.endReason,
		Duration:       max(0, s.closedAt.Sub(r.startedAt)),
		MessageCount:   s.seen,
		PlayerMessages: s.accepted,
	}
	if r.intended == matchmaker.TargetAI {
		o.Intended = analytics.AI
	}
	if p := r.partnerOf(s); p.bot {
		o.Partner, o.FellBack = analytics.AI, r.fellBack
		opened := r.opener != nil && r.opener.bot
		o.BotOpened = &opened
		if rep, ok := r.bot.(BotReporter); ok {
			st := rep.RoundStats()
			o.ModelID, o.FailoverCount, o.PromptVersion, o.PersonaVibe = st.ModelID, st.FailoverCount, st.PromptVersion, st.PersonaVibe
		}
	}
	if s.guess != nil {
		o.Guess = analytics.Human
		if *s.guess == protocol.GuessAI {
			o.Guess = analytics.AI
		}
	}
	r.lobby.opts.Outcomes.Record(o)
}

func endReasonOf(r protocol.RoundEndReason) analytics.EndReason {
	switch r {
	case protocol.RoundEndEarlyGuess:
		return analytics.EndEarlyGuess
	case protocol.RoundEndPartnerLeft:
		return analytics.EndPartnerLeft
	default:
		return analytics.EndTimeout
	}
}

// ringSize is how many messages a room keeps for a report (plan §5.5: 40 × 512 B).
const ringSize = 40

type ringMsg struct {
	seat *seat
	at   time.Duration // since the round started
	text string
}

// remember keeps an accepted message for a possible report, dropping the oldest past ringSize.
func (r *Room) remember(s *seat, text string, now time.Time) {
	m := ringMsg{seat: s, at: now.Sub(r.startedAt), text: text}
	if len(r.ring) < ringSize {
		r.ring = append(r.ring, m)
		return
	}
	r.ring[r.ringNext] = m
	r.ringNext = (r.ringNext + 1) % ringSize
}

// report handles a report from s about its partner o (D6): the partner's IP hash goes on the block list at once, and
// the conversation, if a store is configured, is queued for encryption. The reporter gets report_ack, also on a
// repeat; a report before the round started or after the window gets report.window_closed.
func (r *Room) report(s, o *seat, ev protocol.Report, now time.Time) {
	if s.bot {
		return
	}
	if !r.started || (s.phase == phaseDone && !now.Before(s.doneAt.Add(ReportWindow))) {
		s.send(protocol.ErrorEvent{Code: protocol.ErrReportWindowClosed})
		return
	}
	if s.reported {
		s.send(protocol.ReportAck{})
		return
	}
	s.reported = true
	rep := moderation.Report{At: now.UTC(), Reason: string(ev.Reason), Partner: string(analytics.Human)}
	if o.bot {
		rep.Partner = string(analytics.AI)
		if br, ok := r.bot.(BotReporter); ok {
			st := br.RoundStats()
			rep.ModelID, rep.PromptVersion, rep.PersonaVibe = st.ModelID, st.PromptVersion, st.PersonaVibe
		}
	} else if o.conn != nil {
		hash := o.conn.IPHash()
		r.lobby.opts.Blocker.Block(hash)
		rep.ReportedIPHash = strconv.FormatUint(hash, 16)
	}
	if r.lobby.opts.Reports != nil {
		n := len(r.ring)
		rep.Messages = make([]moderation.ReportMessage, 0, n)
		for i := range n {
			m := r.ring[(r.ringNext+i)%n]
			from := moderation.FromReported
			if m.seat == s {
				from = moderation.FromReporter
			}
			rep.Messages = append(rep.Messages, moderation.ReportMessage{From: from, AtMs: m.at.Milliseconds(), Text: m.text})
		}
		if !r.lobby.opts.Reports.Submit(rep) {
			r.lobby.opts.Logger.Error("report dropped: the report queue is full")
		}
	}
	s.send(protocol.ReportAck{})
}
