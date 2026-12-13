package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/osamashtayat/humai/backend/internal/config"
	"github.com/osamashtayat/humai/backend/internal/protocol"
)

func startRun(t *testing.T, env map[string]string) string {
	t.Helper()
	if _, ok := env[config.KeyAnalyticsDB]; !ok { // never write humai.db into the package directory
		env[config.KeyAnalyticsDB] = filepath.Join(t.TempDir(), "analytics.db")
	}
	logR, logW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx, func(k string) string { return env[k] }, logW); logW.Close() }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("run: %v", err)
		}
	})
	addr := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(logR)
		for sc.Scan() {
			var line struct{ Msg, Addr string }
			if json.Unmarshal(sc.Bytes(), &line) == nil && line.Msg == "server starting" {
				addr <- line.Addr
			}
		}
	}()
	select {
	case a := <-addr:
		return "ws://" + a + "/ws"
	case <-time.After(10 * time.Second):
		t.Fatal("server didn't start")
		return ""
	}
}

// TestPlayerAgainstFakeBot: with AI_PROVIDER=fake a lone player who wanted a human falls back to the fake bot after
// the 5–10 s fallback and gets a playable round (BE-07). The rest of the round (votes, reveal) is in the session tests.
func TestPlayerAgainstFakeBot(t *testing.T) {
	url := startRun(t, map[string]string{
		config.KeyHTTPAddr: "127.0.0.1:0", config.KeyMetricsAddr: "off", config.KeyAITargetShare: "0",
	})
	p := dial(t, url, "")
	p.send(t, protocol.FindSession{AgeConfirmed: true})
	p.expect(t, "searching")
	p.expect(t, "match_found")
	p.send(t, protocol.ChatMessage{ClientMsgID: "p1", Text: "hey who are you"})
	p.expect(t, "message_ack")
	if m := p.expect(t, "chat_message").(protocol.PartnerChatMessage); m.Text == "" {
		t.Fatal("empty bot message")
	}
	p.c.Close(websocket.StatusNormalClosure, "")
}

// TestTwoClientsPlayARound runs the real server and two WebSocket clients from different addresses: they are paired,
// chat both ways, one drops and resumes on a new socket without losing a message (BE-06), then closes its tab for good,
// and the other gets partner_left after the grace, votes and sees the reveal (BE-05).
func TestTwoClientsPlayARound(t *testing.T) {
	url := startRun(t, map[string]string{
		config.KeyHTTPAddr:       "127.0.0.1:0",
		config.KeyMetricsAddr:    "off",
		config.KeyAITargetShare:  "0", // only human pairs
		config.KeyTrustedProxies: "127.0.0.1",
	})

	a := dial(t, url, "203.0.113.1")
	b := dial(t, url, "198.51.100.7")
	a.send(t, protocol.FindSession{AgeConfirmed: true})
	b.send(t, protocol.FindSession{AgeConfirmed: true})
	a.expect(t, "searching")
	b.expect(t, "searching")
	ma := a.expect(t, "match_found").(protocol.MatchFound)
	mb := b.expect(t, "match_found").(protocol.MatchFound)
	if ma.RoundID != mb.RoundID {
		t.Fatalf("different rounds: %q %q", ma.RoundID, mb.RoundID)
	}

	a.send(t, protocol.ChatMessage{ClientMsgID: "a1", Text: "hey"})
	a.expect(t, "message_ack")
	if m := b.expect(t, "chat_message").(protocol.PartnerChatMessage); m.Text != "hey" {
		t.Fatalf("b got %+v", m)
	}
	b.send(t, protocol.ChatMessage{ClientMsgID: "b1", Text: "hi there"})
	b.expect(t, "message_ack")
	if m := a.expect(t, "chat_message").(protocol.PartnerChatMessage); m.Text != "hi there" {
		t.Fatalf("a got %+v", m)
	}

	a.c.Close(websocket.StatusNormalClosure, "app switched")
	b.send(t, protocol.ChatMessage{ClientMsgID: "b2", Text: "you there?"})
	b.expect(t, "message_ack")
	a2 := dial(t, url, "203.0.113.1")
	a2.send(t, protocol.Resume{Token: ma.ResumeToken, LastSeq: a.seq})
	if m := a2.expect(t, "chat_message").(protocol.PartnerChatMessage); m.Text != "you there?" || a2.seq != a.seq+1 {
		t.Fatalf("replayed %+v at seq %d after %d", m, a2.seq, a.seq)
	}
	a2.send(t, protocol.ChatMessage{ClientMsgID: "a2", Text: "back"})
	a2.expect(t, "message_ack")
	if m := b.expect(t, "chat_message").(protocol.PartnerChatMessage); m.Text != "back" {
		t.Fatalf("b got %+v", m)
	}

	a2.c.Close(websocket.StatusNormalClosure, "tab closed")
	if e := b.expect(t, "round_end").(protocol.RoundEnd); e.Reason != protocol.RoundEndPartnerLeft {
		t.Fatalf("round_end %+v", e)
	}
	b.send(t, protocol.SubmitGuess{Guess: protocol.GuessHuman})
	r := b.expect(t, "reveal_result").(protocol.RevealResult)
	if r.Partner != protocol.PartnerHuman || r.Correct == nil || !*r.Correct {
		t.Fatalf("reveal %+v", r)
	}
	b.c.Close(websocket.StatusNormalClosure, "")
}

type client struct {
	c   *websocket.Conn
	seq uint64 // of the last frame read
}

func dial(t *testing.T, url, ip string) *client {
	t.Helper()
	h := http.Header{}
	if ip != "" {
		h.Set("X-Forwarded-For", ip)
	}
	c, resp, err := websocket.Dial(context.Background(), url, &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Body != nil {
		resp.Body.Close()
	}
	t.Cleanup(func() { c.CloseNow() })
	return &client{c: c}
}

func (cl *client) send(t *testing.T, ev protocol.ClientEvent) {
	t.Helper()
	frame, err := protocol.EncodeClient(ev)
	if err != nil {
		t.Fatal(err)
	}
	if err := cl.c.Write(context.Background(), websocket.MessageText, frame); err != nil {
		t.Fatal(err)
	}
}

// expect reads the next event, skipping typing and timer frames, and checks its type.
func (cl *client) expect(t *testing.T, typ string) protocol.ServerEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	for {
		_, frame, err := cl.c.Read(ctx)
		if err != nil {
			t.Fatalf("waiting for %s: %v", typ, err)
		}
		seq, ev, err := protocol.DecodeServer(frame)
		if err != nil {
			t.Fatalf("decode %s: %v", frame, err)
		}
		cl.seq = seq
		if strings.HasPrefix(ev.EventType(), "partner_typing") || ev.EventType() == "timer_sync" {
			continue
		}
		if ev.EventType() != typ {
			t.Fatalf("got %s, want %s", ev.EventType(), typ)
		}
		return ev
	}
}

// TestStatsEndpoint: GET /api/stats answers JSON from the analytics database (BE-15), empty on a fresh one.
func TestStatsEndpoint(t *testing.T) {
	url := startRun(t, map[string]string{config.KeyHTTPAddr: "127.0.0.1:0", config.KeyMetricsAddr: "off"})
	resp, err := http.Get("http://" + strings.TrimSuffix(strings.TrimPrefix(url, "ws://"), "/ws") + "/api/stats")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body protocol.StatsResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || resp.StatusCode != 200 {
		t.Fatalf("GET /api/stats = %d, %v", resp.StatusCode, err)
	}
	if body.Accuracy.N != 0 || body.UpdatedAt == 0 {
		t.Fatalf("stats %+v", body)
	}
	http.DefaultClient.CloseIdleConnections()
}
