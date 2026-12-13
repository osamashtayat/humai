package ws

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/osamashtayat/humai/backend/internal/protocol"
	"github.com/osamashtayat/humai/backend/internal/ratelimit"
)

// Defaults for Options fields left zero.
const (
	DefaultSendBuffer   = 64
	DefaultPingInterval = 10 * time.Second
	DefaultPongTimeout  = 5 * time.Second
	DefaultWriteTimeout = 5 * time.Second
	DefaultRetryAfter   = 15 * time.Second
	// A person typing fast sends a few bubbles in a row; a sustained 2 per second is already more than a human.
	DefaultChatBurst = 6
	DefaultChatRate  = 2.0
)

// Options configures a Handler. MaxConns, MaxConnsPerIP, ClientIP, HashIP and Lobby are required.
type Options struct {
	MaxConns       int
	MaxConnsPerIP  int
	AllowedOrigins []string // extra Origin host patterns; the request's own host is always allowed

	ClientIP func(*http.Request) netip.Addr // ratelimit.ClientIP.From
	HashIP   func(netip.Addr) uint64        // ratelimit.IPHasher.Hash
	Lobby    Owner                          // first owner of every player
	Logger   *slog.Logger

	SendBuffer   int
	PingInterval time.Duration
	PongTimeout  time.Duration
	WriteTimeout time.Duration
	RetryAfter   time.Duration
	ChatRate     float64 // chat messages per second, refilled
	ChatBurst    int
	Now          func() time.Time
}

// Handler serves /ws.
type Handler struct {
	opts     Options
	refusing atomic.Int64 // sockets open only to say "busy"; bounded by refuseCap
	adm      *admission
	nextID   atomic.Uint64
	stopping atomic.Bool
	base     context.Context // cancelled by Close; every player's context follows it
	closeAll context.CancelFunc
}

// NewHandler fills defaults and returns the handler. It panics on a missing required option: that is a wiring bug.
func NewHandler(o Options) *Handler {
	if o.MaxConns < 1 || o.MaxConnsPerIP < 1 || o.ClientIP == nil || o.HashIP == nil || o.Lobby == nil {
		panic("ws: NewHandler needs MaxConns, MaxConnsPerIP, ClientIP, HashIP and Lobby")
	}
	if o.SendBuffer <= 0 {
		o.SendBuffer = DefaultSendBuffer
	}
	if o.PingInterval <= 0 {
		o.PingInterval = DefaultPingInterval
	}
	if o.PongTimeout <= 0 {
		o.PongTimeout = DefaultPongTimeout
	}
	if o.WriteTimeout <= 0 {
		o.WriteTimeout = DefaultWriteTimeout
	}
	if o.RetryAfter <= 0 {
		o.RetryAfter = DefaultRetryAfter
	}
	if o.ChatRate <= 0 {
		o.ChatRate = DefaultChatRate
	}
	if o.ChatBurst <= 0 {
		o.ChatBurst = DefaultChatBurst
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	base, closeAll := context.WithCancel(context.Background())
	return &Handler{opts: o, adm: newAdmission(o.MaxConns, o.MaxConnsPerIP), base: base, closeAll: closeAll}
}

// StopAdmitting refuses new connections (in-band server.busy) from now on; open sockets stay so running rounds can finish and
// dropped players can still resume. main registers it as a shutdown hook.
func (h *Handler) StopAdmitting(context.Context) error {
	h.stopping.Store(true)
	return nil
}

// Close ends every open connection (cause ErrShuttingDown) and waits, until ctx ends, for them to be gone.
// http.Server.Shutdown doesn't touch hijacked connections, so main registers this after the rooms have drained.
func (h *Handler) Close(ctx context.Context) error {
	h.stopping.Store(true)
	h.closeAll()
	for h.Open() > 0 {
		select {
		case <-ctx.Done():
			return fmt.Errorf("ws: %d connections still open: %w", h.Open(), ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	return nil
}

// Open is the number of open connections (for /metrics, BE-19).
func (h *Handler) Open() int { return h.adm.open() }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.stopping.Load() {
		h.refuse(w, r, protocol.ErrServerBusy)
		return
	}
	ipHash := h.opts.HashIP(h.opts.ClientIP(r))

	// Admission comes first. A refused client still gets a WebSocket, because a browser can't read the status or
	// headers of a refused upgrade (issue #18): it is upgraded, told why in-band, and closed at once.
	switch h.adm.acquire(ipHash) {
	case refusedFull:
		h.refuse(w, r, protocol.ErrServerBusy)
		return
	case refusedPerIP:
		h.refuse(w, r, protocol.ErrRateLimited)
		return
	}
	defer h.adm.release(ipHash)

	c, err := h.accept(w, r)
	if err != nil {
		return // Accept already wrote the response (403 for a foreign Origin, 400/426 for a bad upgrade)
	}
	defer c.CloseNow()
	c.SetReadLimit(protocol.MaxFrameBytes) // over it, coder/websocket closes with 1009 (message too big)

	p := newPlayer(r.Context(), h.nextID.Add(1), ipHash, h.opts.SendBuffer, h.opts.Lobby, h.opts.Logger)
	stop := context.AfterFunc(h.base, func() { p.cancel(ErrShuttingDown) })
	defer stop()
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		h.writePump(p, c)
	}()

	h.readPump(p, c)

	p.cancel(ErrClosed) // no-op if a cause is already set
	<-writerDone
	if errors.Is(context.Cause(p.ctx), ErrShuttingDown) {
		c.Close(websocket.StatusGoingAway, "server restarting")
	}
	p.currentOwner().Disconnected(p)
	if errors.Is(context.Cause(p.ctx), ErrSlowConsumer) {
		h.opts.Logger.Info("connection closed", "player", p.id, "cause", "slow consumer")
	}
}

func (h *Handler) accept(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	return websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: h.opts.AllowedOrigins,
		// permessage-deflate keeps flate state per connection; chat frames are tiny, so it costs memory for nothing.
		CompressionMode: websocket.CompressionDisabled,
	})
}

// refuse upgrades, sends `error{code, retryAfterSec}` and closes with 1013 (try again later), so the client can
// show the busy screen with its countdown. These sockets live for one write; refuseCap bounds how many exist at
// once, and past it the server answers a plain 503 to protect itself (the client then sees a failed connect).
func (h *Handler) refuse(w http.ResponseWriter, r *http.Request, code protocol.ErrorCode) {
	retry := int(h.opts.RetryAfter / time.Second)
	if h.refusing.Add(1) > h.refuseCap() {
		h.refusing.Add(-1)
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "server busy", http.StatusServiceUnavailable)
		return
	}
	defer h.refusing.Add(-1)

	c, err := h.accept(w, r)
	if err != nil {
		return
	}
	defer c.CloseNow()
	frame, err := protocol.Encode(1, protocol.ErrorEvent{Code: code, RetryAfterSec: retry})
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.opts.WriteTimeout)
	defer cancel()
	if c.Write(ctx, websocket.MessageText, frame) == nil {
		c.Close(websocket.StatusTryAgainLater, string(code))
	}
}

// refuseCap is how many refusal sockets may be open at once: a tenth of the user cap, at least 100.
func (h *Handler) refuseCap() int64 { return int64(max(h.opts.MaxConns/10, 100)) }

// readPump runs on the handler goroutine until the socket fails or the player's context ends.
func (h *Handler) readPump(p *Player, c *websocket.Conn) {
	chat := ratelimit.NewBucket(h.opts.ChatRate, h.opts.ChatBurst)
	for {
		typ, frame, err := c.Read(p.ctx)
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			p.Send(protocol.ErrorEvent{Code: protocol.ErrProtocolInvalid})
			continue
		}
		ev, err := protocol.Decode(frame)
		if err != nil {
			reject(p, err)
			continue
		}
		if m, ok := ev.(protocol.ChatMessage); ok && !chat.Allow(h.opts.Now()) {
			p.Send(protocol.MessageRejected{ClientMsgID: m.ClientMsgID, Code: protocol.ErrChatTooFast})
			continue
		}
		p.currentOwner().HandleEvent(p, ev)
	}
}

// reject answers a frame Decode refused: message_rejected when it was a chat message with an id, error otherwise.
func reject(p *Player, err error) {
	var pe *protocol.Error
	if !errors.As(err, &pe) {
		p.Send(protocol.ErrorEvent{Code: protocol.ErrProtocolInvalid})
		return
	}
	if pe.ClientMsgID != "" {
		p.Send(protocol.MessageRejected{ClientMsgID: pe.ClientMsgID, Code: pe.Code})
		return
	}
	p.Send(protocol.ErrorEvent{Code: pe.Code})
}

// writePump is the only writer on c. It ends, cancelling the player, when a write or ping fails.
func (h *Handler) writePump(p *Player, c *websocket.Conn) {
	ping := time.NewTicker(h.opts.PingInterval)
	defer ping.Stop()
	for {
		select {
		case <-p.ctx.Done():
			return
		case frame := <-p.send:
			ctx, cancel := context.WithTimeout(p.ctx, h.opts.WriteTimeout)
			err := c.Write(ctx, websocket.MessageText, frame)
			cancel()
			if err != nil {
				p.cancel(ErrClosed)
				return
			}
		case <-ping.C:
			// Ping waits for the pong, which the read pump receives. No pong in time = a silent drop.
			ctx, cancel := context.WithTimeout(p.ctx, h.opts.PongTimeout)
			err := c.Ping(ctx)
			cancel()
			if err != nil {
				p.cancel(ErrClosed)
				return
			}
		}
	}
}
