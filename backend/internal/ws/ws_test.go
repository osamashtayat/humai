package ws

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.uber.org/goleak"

	"github.com/osamashtayat/humai/backend/internal/protocol"
	"github.com/osamashtayat/humai/backend/internal/ratelimit"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

// recorder is a test Owner that records what reaches it.
type recorder struct {
	mu           sync.Mutex
	events       []protocol.ClientEvent
	players      []*Player
	connected    chan *Player
	disconnected chan *Player
	onEvent      func(p *Player, ev protocol.ClientEvent)
}

func newRecorder() *recorder {
	return &recorder{connected: make(chan *Player, 16), disconnected: make(chan *Player, 16)}
}

func (r *recorder) HandleEvent(p *Player, ev protocol.ClientEvent) {
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
	if r.onEvent != nil {
		r.onEvent(p, ev)
	}
}

func (r *recorder) Disconnected(p *Player) { r.disconnected <- p }

func (r *recorder) eventCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events)
}

type fixture struct {
	srv    *httptest.Server
	url    string
	owner  *recorder
	hasher ratelimit.IPHasher
	h      *Handler
}

func start(t *testing.T, edit func(*Options)) *fixture {
	t.Helper()
	f := &fixture{owner: newRecorder(), hasher: ratelimit.NewIPHasher()}
	o := Options{
		MaxConns: 10, MaxConnsPerIP: 10,
		ClientIP: ratelimit.NewClientIP(nil).From,
		HashIP:   f.hasher.Hash,
		Lobby:    f.owner,
		Logger:   slog.New(slog.DiscardHandler),
	}
	if edit != nil {
		edit(&o)
	}
	f.h = NewHandler(o)
	f.srv = httptest.NewServer(f.h)
	t.Cleanup(f.srv.Close)
	f.url = "ws" + strings.TrimPrefix(f.srv.URL, "http")
	return f
}

func dial(t *testing.T, url string, header http.Header) *websocket.Conn {
	t.Helper()
	c, resp, err := websocket.Dial(context.Background(), url, &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatalf("dial: %v (resp %v)", err, resp)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c
}

func write(t *testing.T, c *websocket.Conn, frame string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, []byte(frame)); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func read(t *testing.T, c *websocket.Conn) (uint64, protocol.ServerEvent) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, frame, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	seq, ev, err := protocol.DecodeServer(frame)
	if err != nil {
		t.Fatalf("decode %s: %v", frame, err)
	}
	return seq, ev
}

func waitDisconnected(t *testing.T, r *recorder) *Player {
	t.Helper()
	select {
	case p := <-r.disconnected:
		return p
	case <-time.After(3 * time.Second):
		t.Fatal("Disconnected was not called")
		return nil
	}
}

func TestEventsReachTheOwner(t *testing.T) {
	f := start(t, nil)
	f.owner.onEvent = func(p *Player, ev protocol.ClientEvent) {
		if _, ok := ev.(protocol.FindSession); ok {
			p.Send(protocol.Searching{})
		}
	}
	c := dial(t, f.url, nil)
	write(t, c, `{"type":"find_session","ageConfirmed":true}`)
	seq, ev := read(t, c)
	if seq != 1 || ev != (protocol.Searching{}) {
		t.Fatalf("got seq %d %#v, want 1 searching", seq, ev)
	}
	write(t, c, `{"type":"typing","state":"start"}`)
	write(t, c, `{"type":"find_session","ageConfirmed":true}`)
	if seq, _ := read(t, c); seq != 2 {
		t.Fatalf("second event seq = %d, want 2", seq)
	}
	if n := f.owner.eventCount(); n != 3 {
		t.Fatalf("owner got %d events, want 3", n)
	}
}

func TestInvalidFramesAreAnsweredNotFatal(t *testing.T) {
	f := start(t, nil)
	c := dial(t, f.url, nil)

	write(t, c, `{not json`)
	if _, ev := read(t, c); ev != (protocol.ErrorEvent{Code: protocol.ErrProtocolInvalid}) {
		t.Fatalf("malformed JSON: got %#v", ev)
	}
	write(t, c, `{"type":"find_session","ageConfirmed":false}`)
	if _, ev := read(t, c); ev != (protocol.ErrorEvent{Code: protocol.ErrAgeNotConfirmed}) {
		t.Fatalf("age: got %#v", ev)
	}
	write(t, c, `{"type":"chat_message","clientMsgId":"m1","text":"   "}`)
	if _, ev := read(t, c); ev != (protocol.MessageRejected{ClientMsgID: "m1", Code: protocol.ErrProtocolInvalid}) {
		t.Fatalf("blank chat: got %#v", ev)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageBinary, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if _, ev := read(t, c); ev != (protocol.ErrorEvent{Code: protocol.ErrProtocolInvalid}) {
		t.Fatalf("binary frame: got %#v", ev)
	}
	if n := f.owner.eventCount(); n != 0 {
		t.Fatalf("owner got %d events from invalid frames, want 0", n)
	}
}

func TestOversizeFrameClosesTheConnection(t *testing.T) {
	f := start(t, nil)
	c := dial(t, f.url, nil)
	write(t, c, `{"type":"chat_message","clientMsgId":"m1","text":"`+strings.Repeat("a", protocol.MaxFrameBytes)+`"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _, err := c.Read(ctx)
	if got := websocket.CloseStatus(err); got != websocket.StatusMessageTooBig {
		t.Fatalf("close status = %v (%v), want %v", got, err, websocket.StatusMessageTooBig)
	}
	waitDisconnected(t, f.owner)
}

func TestChatTooFast(t *testing.T) {
	now := time.Unix(1000, 0)
	f := start(t, func(o *Options) { o.ChatBurst = 2; o.ChatRate = 1; o.Now = func() time.Time { return now } })
	c := dial(t, f.url, nil)
	for _, id := range []string{"a", "b", "c"} {
		write(t, c, `{"type":"chat_message","clientMsgId":"`+id+`","text":"hi"}`)
	}
	if _, ev := read(t, c); ev != (protocol.MessageRejected{ClientMsgID: "c", Code: protocol.ErrChatTooFast}) {
		t.Fatalf("third message: got %#v", ev)
	}
	if n := f.owner.eventCount(); n != 2 {
		t.Fatalf("owner got %d chat messages, want 2", n)
	}
}

// refused dials a socket that the server refuses in-band and returns the error event and close status.
func refused(t *testing.T, url string) (protocol.ServerEvent, websocket.StatusCode) {
	t.Helper()
	c := dial(t, url, nil)
	_, ev := read(t, c)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _, err := c.Read(ctx)
	return ev, websocket.CloseStatus(err)
}

func TestAdmissionRefusesInBand(t *testing.T) {
	f := start(t, func(o *Options) { o.MaxConns = 1 })
	dial(t, f.url, nil)

	ev, status := refused(t, f.url)
	if ev != (protocol.ErrorEvent{Code: protocol.ErrServerBusy, RetryAfterSec: 15}) || status != websocket.StatusTryAgainLater {
		t.Fatalf("over the cap: %#v, close %v; want server.busy with retryAfterSec 15 and 1013", ev, status)
	}
	if f.h.Open() != 1 {
		t.Fatalf("open = %d, want 1 (a refusal isn't counted)", f.h.Open())
	}
	select {
	case <-f.owner.disconnected:
		t.Fatal("a refused socket reached the owner")
	default:
	}
}

func TestRefusalsPastTheirCapGet503(t *testing.T) {
	f := start(t, func(o *Options) { o.MaxConns = 1 })
	dial(t, f.url, nil)
	f.h.refusing.Store(f.h.refuseCap()) // pretend the refusal budget is in use
	_, resp, err := websocket.Dial(context.Background(), f.url, nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Retry-After") != "15" {
		t.Fatalf("err %v resp %v, want a plain 503 with Retry-After", err, resp)
	}
	f.h.refusing.Store(0)
}

func TestPerIPCap(t *testing.T) {
	f := start(t, func(o *Options) { o.MaxConnsPerIP = 1 })
	c := dial(t, f.url, nil)
	ev, status := refused(t, f.url)
	if ev != (protocol.ErrorEvent{Code: protocol.ErrRateLimited, RetryAfterSec: 15}) || status != websocket.StatusTryAgainLater {
		t.Fatalf("second connection from one IP: %#v, close %v", ev, status)
	}
	c.Close(websocket.StatusNormalClosure, "")
	waitDisconnected(t, f.owner)
	dial(t, f.url, nil) // the slot is free again
}

func TestForeignOriginIsRefused(t *testing.T) {
	f := start(t, nil)
	_, resp, err := websocket.Dial(context.Background(), f.url,
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://evil.example"}}})
	if err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin: err %v resp %v, want 403", err, resp)
	}
	if f.h.Open() != 0 {
		t.Fatalf("refused upgrade still counted: open = %d", f.h.Open())
	}

	f2 := start(t, func(o *Options) { o.AllowedOrigins = []string{"app.humai.example"} })
	dial(t, f2.url, http.Header{"Origin": {"https://app.humai.example"}})
	host := strings.TrimPrefix(f2.srv.URL, "http://")
	dial(t, f2.url, http.Header{"Origin": {"http://" + host}}) // own host is always allowed
}

func TestClientIPFromTrustedProxyOnly(t *testing.T) {
	spoofed := http.Header{"X-Forwarded-For": {"198.51.100.7"}}
	cases := []struct {
		name    string
		trusted []netip.Prefix
		want    string
	}{
		{"untrusted peer: XFF ignored", nil, "127.0.0.1"},
		{"trusted peer: XFF used", []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}, "198.51.100.7"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := start(t, func(o *Options) { o.ClientIP = ratelimit.NewClientIP(tc.trusted).From })
			f.owner.onEvent = func(p *Player, _ protocol.ClientEvent) { p.Send(protocol.Searching{}) }
			c := dial(t, f.url, spoofed)
			write(t, c, `{"type":"cancel_search"}`)
			read(t, c)
			c.Close(websocket.StatusNormalClosure, "")
			got := waitDisconnected(t, f.owner)
			if want := f.hasher.Hash(netip.MustParseAddr(tc.want)); got.IPHash() != want {
				t.Fatalf("ip hash is not the hash of %s", tc.want)
			}
		})
	}
}

func TestCloseCancelsTheContext(t *testing.T) {
	f := start(t, nil)
	c := dial(t, f.url, nil)
	c.Close(websocket.StatusNormalClosure, "bye")
	p := waitDisconnected(t, f.owner)
	select {
	case <-p.Context().Done():
	default:
		t.Fatal("player context not cancelled after close")
	}
	if !errors.Is(context.Cause(p.Context()), ErrClosed) {
		t.Fatalf("cause = %v, want ErrClosed", context.Cause(p.Context()))
	}
	if p.Send(protocol.Searching{}) {
		t.Fatal("Send after close reported success")
	}
	deadline := time.Now().Add(2 * time.Second)
	for f.h.Open() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if f.h.Open() != 0 {
		t.Fatalf("open = %d after close, want 0", f.h.Open())
	}
}

func TestServerSideCloseEndsTheConnection(t *testing.T) {
	f := start(t, nil)
	f.owner.onEvent = func(p *Player, _ protocol.ClientEvent) { p.Close(errors.New("kicked")) }
	c := dial(t, f.url, nil)
	write(t, c, `{"type":"cancel_search"}`)
	waitDisconnected(t, f.owner)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, _, err := c.Read(ctx); err == nil {
		t.Fatal("client still connected after the server closed the player")
	}
}

func TestSilentClientIsDroppedByPing(t *testing.T) {
	f := start(t, func(o *Options) { o.PingInterval = 50 * time.Millisecond; o.PongTimeout = 50 * time.Millisecond })
	dial(t, f.url, nil) // never reads, so it never answers pings
	p := waitDisconnected(t, f.owner)
	if !errors.Is(context.Cause(p.Context()), ErrClosed) {
		t.Fatalf("cause = %v", context.Cause(p.Context()))
	}
}

func TestReadingClientSurvivesPings(t *testing.T) {
	f := start(t, func(o *Options) { o.PingInterval = 20 * time.Millisecond; o.PongTimeout = time.Second })
	c := dial(t, f.url, nil)
	c.CloseRead(context.Background()) // keeps reading (and so answering pings) in the background
	time.Sleep(300 * time.Millisecond)
	select {
	case <-f.owner.disconnected:
		t.Fatal("a client answering pings was dropped")
	default:
	}
}

func TestSlowConsumerIsClosed(t *testing.T) {
	p := newPlayer(context.Background(), 1, 0, 2, newRecorder(), slog.New(slog.DiscardHandler))
	if !p.Send(protocol.Searching{}) || !p.Send(protocol.Searching{}) {
		t.Fatal("sends within the buffer failed")
	}
	if p.Send(protocol.Searching{}) {
		t.Fatal("send over a full buffer succeeded")
	}
	if !errors.Is(context.Cause(p.Context()), ErrSlowConsumer) {
		t.Fatalf("cause = %v, want ErrSlowConsumer", context.Cause(p.Context()))
	}
	// Frames that made it keep consecutive seqs.
	for want := uint64(1); want <= 2; want++ {
		seq, _, err := protocol.DecodeServer(<-p.send)
		if err != nil || seq != want {
			t.Fatalf("seq %d (%v), want %d", seq, err, want)
		}
	}
}

func TestSlowConsumerEndToEnd(t *testing.T) {
	f := start(t, func(o *Options) { o.SendBuffer = 1 })
	var flood sync.Once
	f.owner.onEvent = func(p *Player, _ protocol.ClientEvent) {
		flood.Do(func() {
			for range 10_000 {
				if !p.Send(protocol.PartnerTyping{State: protocol.TypingStart}) {
					return
				}
			}
		})
	}
	c := dial(t, f.url, nil)
	write(t, c, `{"type":"cancel_search"}`) // trigger the flood, then never read
	p := waitDisconnected(t, f.owner)
	if !errors.Is(context.Cause(p.Context()), ErrSlowConsumer) {
		t.Fatalf("cause = %v, want ErrSlowConsumer", context.Cause(p.Context()))
	}
}

func TestOwnerHandOver(t *testing.T) {
	f := start(t, nil)
	room := newRecorder()
	f.owner.onEvent = func(p *Player, _ protocol.ClientEvent) { p.SetOwner(room) }
	c := dial(t, f.url, nil)
	write(t, c, `{"type":"find_session","ageConfirmed":true}`)
	write(t, c, `{"type":"typing","state":"start"}`)
	c.Close(websocket.StatusNormalClosure, "")
	waitDisconnected(t, room)
	if f.owner.eventCount() != 1 || room.eventCount() != 1 {
		t.Fatalf("lobby got %d, room got %d, want 1 and 1", f.owner.eventCount(), room.eventCount())
	}
}

func TestShutdown(t *testing.T) {
	f := start(t, nil)
	c := dial(t, f.url, nil)
	if err := f.h.StopAdmitting(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ev, _ := refused(t, f.url); ev != (protocol.ErrorEvent{Code: protocol.ErrServerBusy, RetryAfterSec: 15}) {
		t.Fatalf("upgrade while stopping: %#v, want server.busy", ev)
	}
	if f.h.Open() != 1 {
		t.Fatal("StopAdmitting closed an open socket")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := f.h.Close(ctx); err != nil {
		t.Fatal(err)
	}
	p := waitDisconnected(t, f.owner)
	if !errors.Is(context.Cause(p.Context()), ErrShuttingDown) {
		t.Fatalf("cause = %v, want ErrShuttingDown", context.Cause(p.Context()))
	}
	if _, _, err := c.Read(ctx); err == nil {
		t.Fatal("client still connected after Close")
	}
}

// A dropped player keeps numbering and keeping frames; a new player continues its stream (resume, BE-06).
func TestReplayRing(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	old := newPlayer(context.Background(), 1, 0, 64, newRecorder(), log)
	for range 3 {
		old.Send(protocol.Searching{})
	}
	old.Close(ErrClosed)
	for range ReplayFrames - 1 {
		if old.Send(protocol.PartnerDeciding{}) {
			t.Fatal("send on a closed player reported queued")
		}
	}
	last, frames, ok := old.Sent(2)
	if !ok || last != ReplayFrames+2 || len(frames) != ReplayFrames || frames[0].Seq != 3 {
		t.Fatalf("Sent(2) = %d, %d frames, %v", last, len(frames), ok)
	}
	if _, _, ok := old.Sent(1); ok {
		t.Fatal("a gap past the ring must not replay")
	}
	if _, _, ok := old.Sent(last + 1); ok {
		t.Fatal("a lastSeq from the future must not replay")
	}
	if _, frames, ok := old.Sent(last); !ok || len(frames) != 0 {
		t.Fatal("nothing missed is an empty replay")
	}

	p := newPlayer(context.Background(), 2, 0, 64, newRecorder(), log)
	_, frames, _ = old.Sent(5)
	if !p.Continue(5, frames) {
		t.Fatal("continue failed")
	}
	p.Send(protocol.Searching{})
	for want := uint64(6); want <= last+1; want++ {
		seq, _, err := protocol.DecodeServer(<-p.send)
		if err != nil || seq != want {
			t.Fatalf("seq %d (%v), want %d", seq, err, want)
		}
	}
	if p.Continue(0, frames) {
		t.Fatal("out-of-order frames must not continue")
	}
	p.Close(ErrClosed)
}
