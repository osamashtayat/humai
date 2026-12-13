package ws

import (
	"context"
	"errors"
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
	opts   Options
	adm    *admission
	nextID atomic.Uint64
}

// NewHandler fills defaults and returns the handler.
func NewHandler(o Options) *Handler {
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
	return &Handler{opts: o, adm: newAdmission(o.MaxConns, o.MaxConnsPerIP)}
}

// Open is the number of open connections (for /metrics, BE-19).
func (h *Handler) Open() int { return h.adm.open() }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ipHash := h.opts.HashIP(h.opts.ClientIP(r))

	// Admission before the upgrade: a refused client costs one small HTTP response, not a WebSocket.
	switch h.adm.acquire(ipHash) {
	case refusedFull:
		h.refuse(w, http.StatusServiceUnavailable, "server busy")
		return
	case refusedPerIP:
		h.refuse(w, http.StatusTooManyRequests, "too many connections")
		return
	}
	defer h.adm.release(ipHash)

	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: h.opts.AllowedOrigins,
		// permessage-deflate keeps flate state per connection; chat frames are tiny, so it costs memory for nothing.
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		return // Accept already wrote the response (403 for a foreign Origin, 400/426 for a bad upgrade)
	}
	defer c.CloseNow()
	c.SetReadLimit(protocol.MaxFrameBytes) // over it, coder/websocket closes with 1009 (message too big)

	p := newPlayer(r.Context(), h.nextID.Add(1), ipHash, h.opts.SendBuffer, h.opts.Lobby, h.opts.Logger)
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		h.writePump(p, c)
	}()

	h.readPump(p, c)

	p.cancel(ErrClosed) // no-op if a cause is already set
	<-writerDone
	p.currentOwner().Disconnected(p)
	if errors.Is(context.Cause(p.ctx), ErrSlowConsumer) {
		h.opts.Logger.Info("connection closed", "player", p.id, "cause", "slow consumer")
	}
}

func (h *Handler) refuse(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Retry-After", strconv.Itoa(int(h.opts.RetryAfter/time.Second)))
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, msg, code)
}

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
