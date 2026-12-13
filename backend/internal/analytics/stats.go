package analytics

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/osamashtayat/humai/backend/internal/protocol"
)

// Stats defaults (plan §5.4).
const (
	DefaultStatsTTL = 30 * time.Second
	statsTimeout    = 5 * time.Second
)

// StatsOptions tunes Stats. Zero values take the defaults.
type StatsOptions struct {
	TTL    time.Duration
	Logger *slog.Logger
	Now    func() time.Time // tests
}

// Stats answers GET /api/stats from the read pool, cached in RAM for TTL. However many requests arrive while the
// cache is stale, one query runs (single flight); the others wait for it or keep the last answer.
type Stats struct {
	r    *sql.DB // nil: analytics is off, every count is 0
	ttl  time.Duration
	log  *slog.Logger
	now  func() time.Time
	runs atomic.Int64 // refreshes started, for tests

	mu       sync.Mutex
	cur      protocol.StatsResponse
	at       time.Time
	have     bool
	err      error
	inflight chan struct{} // closed when the running refresh ends; nil when none runs
}

// NewStats reads from db's read pool. db may be nil (ANALYTICS_DB=off): the answer is then always empty.
func NewStats(db *DB, o StatsOptions) *Stats {
	if o.TTL <= 0 {
		o.TTL = DefaultStatsTTL
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	s := &Stats{ttl: o.TTL, log: o.Logger, now: o.Now}
	if db != nil {
		s.r = db.r
	}
	return s
}

// Get returns the cached stats, refreshing them first when they are older than the TTL. If ctx ends while a refresh
// runs, the last answer is returned if there is one.
func (s *Stats) Get(ctx context.Context) (protocol.StatsResponse, error) {
	s.mu.Lock()
	if s.fresh() {
		r := s.cur
		s.mu.Unlock()
		return r, nil
	}
	ch := s.startRefresh()
	s.mu.Unlock()
	select {
	case <-ch:
	case <-ctx.Done():
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.have {
		return s.cur, nil
	}
	if s.err != nil {
		return protocol.StatsResponse{}, s.err
	}
	return protocol.StatsResponse{}, ctx.Err()
}

// GlobalAccuracy is the overall accuracy for reveal_result, nil before there is data. It never waits: a stale cache
// starts a refresh in the background and the old value is returned.
func (s *Stats) GlobalAccuracy() *float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.fresh() {
		s.startRefresh()
	}
	return s.cur.Accuracy.Rate
}

// fresh: the caller holds mu.
func (s *Stats) fresh() bool { return s.have && s.now().Sub(s.at) < s.ttl }

// startRefresh starts a refresh unless one is running and returns its done channel. The caller holds mu. The query
// runs under its own timeout, so a client that gives up doesn't cancel it for everyone else.
func (s *Stats) startRefresh() chan struct{} {
	if s.inflight != nil {
		return s.inflight
	}
	ch := make(chan struct{})
	s.inflight = ch
	s.runs.Add(1)
	go func() {
		defer close(ch)
		ctx, cancel := context.WithTimeout(context.Background(), statsTimeout)
		defer cancel()
		at := s.now()
		r, err := s.query(ctx)
		r.UpdatedAt = at.UnixMilli()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.inflight = nil
		if err != nil {
			s.err = err
			s.log.Warn("stats query failed", "err", err)
			return
		}
		s.cur, s.at, s.have, s.err = r, at, true, nil
	}()
	return ch
}

// Wait blocks until no refresh is running, so a shutdown or a test leaves no goroutine behind.
func (s *Stats) Wait() {
	s.mu.Lock()
	ch := s.inflight
	s.mu.Unlock()
	if ch != nil {
		<-ch
	}
}

func (s *Stats) query(ctx context.Context) (protocol.StatsResponse, error) {
	var out protocol.StatsResponse
	if s.r == nil {
		return out, nil
	}
	// Accuracy counts only rounds with a vote (D12); aiShare counts every round (D1).
	rows, err := s.r.QueryContext(ctx, `SELECT partner_type, count(*), count(player_guess), coalesce(sum(is_correct), 0)
		FROM round_outcomes GROUP BY partner_type`)
	if err != nil {
		return out, fmt.Errorf("stats: %w", err)
	}
	var all, ai, voted, correct int
	for rows.Next() {
		var kind string
		var n, v, c int
		if err := rows.Scan(&kind, &n, &v, &c); err != nil {
			rows.Close()
			return out, fmt.Errorf("stats: %w", err)
		}
		all, voted, correct = all+n, voted+v, correct+c
		switch Kind(kind) {
		case AI:
			ai = n
			out.AccuracyByPartner.AI = rate(c, v)
		case Human:
			out.AccuracyByPartner.Human = rate(c, v)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, fmt.Errorf("stats: %w", err)
	}
	rows.Close()
	out.Accuracy = rate(correct, voted)
	out.AIShare = rate(ai, all)

	// Fooled rate per model and prompt: AI rounds with a vote where the player said human, only where n >= 50.
	rows, err = s.r.QueryContext(ctx, `SELECT model_id, coalesce(prompt_version, ''), count(*),
		sum(player_guess = 'human') FROM round_outcomes
		WHERE partner_type = 'ai' AND player_guess IS NOT NULL AND model_id IS NOT NULL
		GROUP BY model_id, prompt_version HAVING count(*) >= ? ORDER BY count(*) DESC, model_id, prompt_version`,
		protocol.MinModelStatsN)
	if err != nil {
		return out, fmt.Errorf("stats: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var m protocol.ModelStats
		var fooled int
		if err := rows.Scan(&m.Model, &m.PromptVersion, &m.N, &fooled); err != nil {
			return out, fmt.Errorf("stats: %w", err)
		}
		m.FooledRate = float64(fooled) / float64(m.N)
		out.Models = append(out.Models, m)
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("stats: %w", err)
	}
	return out, nil
}

func rate(k, n int) protocol.Rate {
	if n == 0 {
		return protocol.Rate{}
	}
	r := float64(k) / float64(n)
	return protocol.Rate{Rate: &r, N: n}
}

// ServeHTTP is GET /api/stats.
func (s *Stats) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	res, err := s.Get(r.Context())
	if err != nil {
		http.Error(w, "stats unavailable", http.StatusServiceUnavailable)
		return
	}
	body, err := protocol.EncodeStats(res)
	if err != nil {
		http.Error(w, "stats unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=30")
	_, _ = w.Write(body)
}
