package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.uber.org/goleak"

	"github.com/osamashtayat/humai/backend/internal/protocol"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

// fakeGame is a tiny stand-in for the game server with short rounds: it pairs players in arrival order, relays chat
// with acks, handles early votes, skips, guesses, the vote window and resume. The real server is exercised by
// running loadgen against it (README); this checks the client's side of the protocol quickly.
type fakeGame struct {
	round, early, vote time.Duration

	mu      sync.Mutex
	waiting *fakeSeat
	tokens  map[string]*fakeSeat
	n       int
	timers  []*time.Timer
	resumes int
}

type fakeSeat struct {
	conn             *websocket.Conn
	seq              uint64
	partner          *fakeSeat
	roundID, token   string
	closed, revealed bool
	inRound, gone    bool
	idx, mine        int
}

func newFakeGame() *fakeGame {
	return &fakeGame{round: 1500 * time.Millisecond, early: 300 * time.Millisecond, vote: 400 * time.Millisecond,
		tokens: map[string]*fakeSeat{}}
}

func (g *fakeGame) stop() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, t := range g.timers {
		t.Stop()
	}
}

// send writes one event; g.mu is held.
func (g *fakeGame) send(s *fakeSeat, ev protocol.ServerEvent) {
	s.seq++
	b, err := protocol.Encode(s.seq, ev)
	if err != nil || s.gone {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = s.conn.Write(ctx, websocket.MessageText, b)
}

func (g *fakeGame) after(d time.Duration, f func()) {
	g.timers = append(g.timers, time.AfterFunc(d, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		f()
	}))
}

// closeChat ends a seat's chat and opens its vote window; g.mu is held.
func (g *fakeGame) closeChat(s *fakeSeat, why protocol.RoundEndReason) {
	if s.closed {
		return
	}
	s.closed = true
	g.send(s, protocol.RoundEnd{Reason: why, VoteEndsAt: time.Now().Add(g.vote).UnixMilli()})
	g.after(g.vote, func() { g.reveal(s, nil) })
}

func (g *fakeGame) reveal(s *fakeSeat, guess *protocol.Guess) {
	if s.revealed || !s.inRound {
		return
	}
	s.revealed, s.inRound = true, false
	delete(g.tokens, s.token)
	g.send(s, protocol.RevealResult{Partner: protocol.PartnerHuman, YourGuess: guess})
}

func (g *fakeGame) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	s := &fakeSeat{conn: conn}
	for {
		_, data, err := conn.Read(r.Context())
		if err != nil {
			g.mu.Lock()
			if g.waiting == s {
				g.waiting = nil
			}
			s.gone = true
			g.mu.Unlock()
			return
		}
		ev, err := protocol.Decode(data)
		if err != nil {
			continue
		}
		g.mu.Lock()
		s = g.handle(s, conn, ev)
		g.mu.Unlock()
	}
}

// handle runs one client event; g.mu is held. It returns the seat the socket now plays (a resume swaps it).
func (g *fakeGame) handle(s *fakeSeat, conn *websocket.Conn, ev protocol.ClientEvent) *fakeSeat {
	switch e := ev.(type) {
	case protocol.FindSession:
		g.send(s, protocol.Searching{})
		if g.waiting == nil || g.waiting.gone {
			g.waiting = s
			return s
		}
		a, b := g.waiting, s
		g.waiting = nil
		g.n++
		id := "r" + strconv.Itoa(g.n)
		now := time.Now()
		for i, seat := range []*fakeSeat{a, b} {
			*seat = fakeSeat{conn: seat.conn, seq: seat.seq, roundID: id, inRound: true, idx: i,
				token: fmt.Sprintf("tok-%s-%d-xxxxxxxxxxxx", id, i)}
			g.tokens[seat.token] = seat
			g.send(seat, protocol.MatchFound{RoundID: id, ServerNow: now.UnixMilli(), EndsAt: now.Add(g.round).UnixMilli(),
				EarliestGuessAt: now.Add(g.early).UnixMilli(), ResumeToken: seat.token})
		}
		a.partner, b.partner = b, a
		g.after(g.round, func() { g.closeChat(a, protocol.RoundEndTimeout); g.closeChat(b, protocol.RoundEndTimeout) })
	case protocol.ChatMessage:
		s.mine++
		id := fmt.Sprintf("m%d-%d", s.idx, s.mine)
		if s.partner != nil && !s.closed && !s.partner.closed {
			g.send(s.partner, protocol.PartnerChatMessage{ID: id, Text: e.Text, At: time.Now().UnixMilli()})
		}
		g.send(s, protocol.MessageAck{ClientMsgID: e.ClientMsgID, ID: id, At: time.Now().UnixMilli()})
	case protocol.RequestVote:
		if s.closed {
			g.send(s, protocol.ErrorEvent{Code: protocol.ErrVoteAlreadyCast})
			return s
		}
		g.closeChat(s, protocol.RoundEndEarlyGuess)
		if s.partner != nil {
			g.send(s.partner, protocol.PartnerDeciding{})
		}
	case protocol.LeaveSession:
		s.closed, s.revealed, s.inRound = true, true, false
		if p := s.partner; p != nil {
			g.closeChat(p, protocol.RoundEndPartnerLeft)
		}
	case protocol.SubmitGuess:
		if !s.closed {
			g.send(s, protocol.ErrorEvent{Code: protocol.ErrVoteTooEarly})
			return s
		}
		g.reveal(s, &e.Guess)
	case protocol.Resume:
		old, ok := g.tokens[e.Token]
		if !ok || e.LastSeq > old.seq {
			s.seq = e.LastSeq
			g.send(s, protocol.ErrorEvent{Code: protocol.ErrSessionExpired})
			return s
		}
		g.resumes++
		old.conn, old.gone = conn, false
		g.send(old, protocol.TimerSync{ServerNow: time.Now().UnixMilli(), EndsAt: time.Now().UnixMilli()})
		return old
	}
	return s
}

// fakeMetrics serves a fixed /metrics page.
func fakeMetrics(body string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }))
}

func testConfig(url, metrics string) config {
	c, _ := preset("custom")
	c.url, c.metricsURL = url, metrics
	c.n, c.ramp, c.hold, c.settle = 8, 100*time.Millisecond, 4*time.Second, 2*time.Second
	c.spoofIPs, c.seed, c.memLimit, c.maxP99 = true, 1, 1<<30, 100*time.Millisecond
	c.progress, c.scrapeEvery = time.Second, 200*time.Millisecond
	c.beh = defaultBehaviour()
	c.beh.pace = 0.02
	c.beh.reconnect = 0.5
	return c
}

func startGame(t *testing.T) (*fakeGame, string) {
	t.Helper()
	g := newFakeGame()
	srv := httptest.NewServer(g)
	t.Cleanup(func() { g.stop(); srv.Close() })
	return g, "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
}

// Clients play whole rounds: they chat (relay latency is measured), vote, see the reveal and play again, and the
// server checks pass against a /metrics page that stays at its baseline.
func TestPlaysRounds(t *testing.T) {
	_, url := startGame(t)
	m := fakeMetrics("# HELP go_goroutines x\ngo_goroutines 10\nhumai_connections_open 0\ngo_memory_total_bytes 1e6\n")
	defer m.Close()
	rep, err := run(t.Context(), testConfig(url, m.URL), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Pass {
		t.Fatalf("checks failed: %+v", rep.Checks)
	}
	if rep.HumanRounds < 8 || rep.Relay.N == 0 || rep.Sent == 0 || rep.Guesses == 0 {
		t.Fatalf("report %+v", rep)
	}
	if rep.Server == nil || rep.Server.GoroutinesBefore != 10 {
		t.Fatalf("server %+v", rep.Server)
	}
}

// A reconnect storm drops every socket at once; clients in a round resume with their token and lastSeq.
func TestStormResumes(t *testing.T) {
	g, url := startGame(t)
	g.round = 3 * time.Second // every pair is mid-chat at the drop
	cfg := testConfig(url, "")
	cfg.dropAt, cfg.dropShare = time.Second, 1
	cfg.beh.reconnect, cfg.beh.earlyVote, cfg.beh.leaveEarly = 0, 0, 0
	rep, err := run(t.Context(), cfg, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	resumes := g.resumes
	g.mu.Unlock()
	if rep.Drops != int64(cfg.n) || rep.ResumesOK != int64(cfg.n) || resumes != cfg.n || rep.ResumesExpired != 0 {
		t.Fatalf("drops %d, resumed %d (server saw %d), expired %d", rep.Drops, rep.ResumesOK, resumes, rep.ResumesExpired)
	}
	if !rep.Pass {
		t.Fatalf("checks failed: %+v", rep.Checks)
	}
}

// Refusals are counted and fail the run: a server that is full answers server.busy and closes.
func TestBusyFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		b, _ := protocol.Encode(1, protocol.ErrorEvent{Code: protocol.ErrServerBusy, RetryAfterSec: 1})
		_ = c.Write(r.Context(), websocket.MessageText, b)
		c.Close(websocket.StatusTryAgainLater, "")
	}))
	defer srv.Close()
	cfg := testConfig("ws"+strings.TrimPrefix(srv.URL, "http"), "")
	cfg.n, cfg.hold = 2, 500*time.Millisecond
	rep, err := run(t.Context(), cfg, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Pass || rep.Errors["server.busy"] == 0 {
		t.Fatalf("pass %v, errors %v", rep.Pass, rep.Errors)
	}
}

func TestRelayTrackerEitherOrder(t *testing.T) {
	st := newStats()
	tr := newRelayTracker(st)
	t0 := time.Now()
	tr.sent("r/1", t0)
	tr.recv("r/1", t0.Add(3*time.Millisecond)) // usual order on the server: relay, then ack
	tr.recv("r/2", t0.Add(5*time.Millisecond))
	tr.sent("r/2", t0)
	tr.sent("r/3", t0) // to a bot: never received
	tr.forget([]string{"r/3"})
	_, _, lat := st.snapshot()
	if lat.N != 2 || lat.Max != 5*time.Millisecond || tr.pending() != 0 {
		t.Fatalf("latency %+v, pending %d", lat, tr.pending())
	}
}

func TestSummarize(t *testing.T) {
	var s []time.Duration
	for i := 100; i >= 1; i-- {
		s = append(s, time.Duration(i)*time.Millisecond)
	}
	l := summarize(s)
	if l.N != 100 || l.P50 != 51*time.Millisecond || l.P99 != 100*time.Millisecond || l.Max != 100*time.Millisecond {
		t.Fatalf("%+v", l)
	}
	if summarize(nil) != (latency{}) {
		t.Fatal("empty")
	}
}

func TestParseMetrics(t *testing.T) {
	m, err := parseMetrics(strings.NewReader(`# HELP humai_llm_breaker_open 1 while open.
# TYPE humai_llm_breaker_open gauge
humai_llm_breaker_open{model="a"} 1
humai_llm_breaker_open{model="b"} 0
humai_llm_calls_total{model="a"} 4
humai_llm_calls_total{model="b"} 6
go_goroutines 12
go_memory_total_bytes 1.5e+07
`))
	if err != nil {
		t.Fatal(err)
	}
	if m["go_goroutines"] != 12 || m.sum("humai_llm_calls_total") != 10 || len(m.with("humai_llm_breaker_open")) != 2 ||
		m[`humai_llm_breaker_open{model="a"}`] != 1 || m["go_memory_total_bytes"] != 1.5e7 {
		t.Fatalf("%v", m)
	}
	if _, err := parseMetrics(strings.NewReader("broken\n")); err == nil {
		t.Fatal("want an error for a line without a value")
	}
}

// The failing scenario passes only if the named model's breaker opened and failover kept AI rounds going.
func TestFailingChecks(t *testing.T) {
	cfg := config{scenario: "failing", failingModel: "a", memLimit: 1 << 30, maxP99: time.Second}
	first := series{"go_goroutines": 10, `humai_llm_failovers_total{model="a"}`: 0}
	last := series{"go_goroutines": 10, `humai_llm_failovers_total{model="a"}`: 7}
	for _, tc := range []struct {
		name    string
		breaker float64
		ai      int64
		want    bool
	}{{"opened", 1, 3, true}, {"never opened", 0, 3, false}, {"no AI rounds", 1, 0, false}} {
		t.Run(tc.name, func(t *testing.T) {
			sc := &scraper{}
			sc.note(first)
			sc.note(series{`humai_llm_breaker_open{model="a"}`: tc.breaker})
			sc.note(last)
			rep := &report{AIRounds: tc.ai, HumanRounds: 1, Relay: latencyMS{N: 1, P99: 1}}
			rep.Server = serverReport(sc, cfg)
			rep.evaluate(cfg)
			if rep.Pass != tc.want {
				t.Fatalf("pass %v, checks %+v", rep.Pass, rep.Checks)
			}
		})
	}
}

func TestFlags(t *testing.T) {
	c, err := parseFlags([]string{"-scenario", "ramp"}, io.Discard)
	if err != nil || c.n != 12_000 || c.ramp != time.Minute || c.dropAt != 0 {
		t.Fatalf("ramp: %+v %v", c, err)
	}
	c, err = parseFlags([]string{"-scenario", "storm", "-n", "50", "-hold", "2m"}, io.Discard)
	if err != nil || c.n != 50 || c.hold != 2*time.Minute || c.dropAt != 3*time.Minute || c.dropShare != 0.3 {
		t.Fatalf("storm: %+v %v", c, err)
	}
	for _, bad := range [][]string{
		{"-scenario", "nope"}, {"-scenario", "failing"}, {"-n", "0"}, {"-url", "http://x"}, {"-drop-share", "2"},
		{"-pace", "0"}, {"extra"},
	} {
		if _, err := parseFlags(bad, io.Discard); err == nil {
			t.Errorf("%v: want an error", bad)
		}
	}
}

func TestSyntheticIPs(t *testing.T) {
	seen := map[string]bool{}
	for _, id := range []int{0, 1, 255, 256, 65535, 65536, 11_999} {
		ip := syntheticIP(id)
		a, err := netip.ParseAddr(ip)
		if err != nil || !netip.MustParsePrefix("10.0.0.0/8").Contains(a) || seen[ip] || ip == "10.0.0.0" {
			t.Fatalf("id %d → %q (%v)", id, ip, err)
		}
		seen[ip] = true
	}
}
