package moderation

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"filippo.io/age"
)

// Report defaults (D6, plan §5.5).
const (
	DefaultRetention  = 14 * 24 * time.Hour
	DefaultPurgeEvery = time.Hour // the plan asks for daily; hourly keeps rows at most an hour past 14 days
	reportBuffer      = 64
	reportTimeout     = 5 * time.Second
	reportVersion     = 1
)

// Report is one reported conversation (D6). It carries player text, which is the one exception to "never stored":
// it goes from the room to ReportStore, is encrypted to a key whose private half is not on the server, and is never
// logged. Keep it out of every log line, error and metric.
type Report struct {
	Version        int             `json:"version"`
	At             time.Time       `json:"at"` // when the report arrived
	Reason         string          `json:"reason"`
	Partner        string          `json:"partner"`                  // who was reported: human or ai
	ModelID        string          `json:"modelId,omitempty"`        // AI rounds
	PromptVersion  string          `json:"promptVersion,omitempty"`  // AI rounds
	PersonaVibe    string          `json:"personaVibe,omitempty"`    // AI rounds
	ReportedIPHash string          `json:"reportedIpHash,omitempty"` // human rounds: the salted hash on the block list
	Messages       []ReportMessage `json:"messages"`
}

// ReportMessage is one chat line of a reported round, timed from the round start.
type ReportMessage struct {
	From string `json:"from"` // reporter or reported
	AtMs int64  `json:"atMs"`
	Text string `json:"text"`
}

// Sides of a ReportMessage.
const (
	FromReporter = "reporter"
	FromReported = "reported"
)

// ReportStoreOptions configures a ReportStore. Recipient is required.
type ReportStoreOptions struct {
	Recipient  string // the age public key (age1… or age1pq…); the private key stays with the reviewer
	Retention  time.Duration
	PurgeEvery time.Duration
	Logger     *slog.Logger
	Now        func() time.Time
}

// ReportStoreStats are counters since start, for /metrics.
type ReportStoreStats struct {
	Stored, Dropped, Failed, Purged uint64
}

// ReportStore encrypts and stores reports on its own goroutine, and deletes them after Retention. Submit never blocks
// the room that calls it.
type ReportStore struct {
	db        *sql.DB
	recipient []age.Recipient
	opts      ReportStoreOptions

	ch       chan Report
	stopOnce sync.Once
	stop     chan struct{}
	done     chan struct{}

	stored, dropped, failed, purged atomic.Uint64
}

// ParseRecipient checks an age public key, so a bad REPORTS_PUBLIC_KEY fails at startup.
func ParseRecipient(key string) ([]age.Recipient, error) {
	rs, err := age.ParseRecipients(strings.NewReader(key))
	if err != nil {
		return nil, fmt.Errorf("not an age public key: %w", err)
	}
	if len(rs) != 1 {
		return nil, errors.New("want exactly one age public key")
	}
	return rs, nil
}

// NewReportStore writes to db, the analytics database's write connection (analytics.DB.WriteConn). Start it with Run.
func NewReportStore(db *sql.DB, o ReportStoreOptions) (*ReportStore, error) {
	rs, err := ParseRecipient(o.Recipient)
	if err != nil {
		return nil, err
	}
	if o.Retention <= 0 {
		o.Retention = DefaultRetention
	}
	if o.PurgeEvery <= 0 {
		o.PurgeEvery = DefaultPurgeEvery
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &ReportStore{db: db, recipient: rs, opts: o, ch: make(chan Report, reportBuffer),
		stop: make(chan struct{}), done: make(chan struct{})}, nil
}

// Submit queues r for encryption and storage. It never blocks; with the queue full the report is dropped and counted.
func (s *ReportStore) Submit(r Report) bool {
	select {
	case s.ch <- r:
		return true
	default:
		s.dropped.Add(1)
		return false
	}
}

// Stats returns the counters.
func (s *ReportStore) Stats() ReportStoreStats {
	return ReportStoreStats{Stored: s.stored.Load(), Dropped: s.dropped.Load(), Failed: s.failed.Load(),
		Purged: s.purged.Load()}
}

// Run stores reports and purges expired ones (at start, then every PurgeEvery) until Close, then stores what is still
// queued and returns. Call it once.
func (s *ReportStore) Run() {
	defer close(s.done)
	s.purge()
	tick := time.NewTicker(s.opts.PurgeEvery)
	defer tick.Stop()
	for {
		select {
		case r := <-s.ch:
			s.store(r)
		case <-tick.C:
			s.purge()
		case <-s.stop:
			for {
				select {
				case r := <-s.ch:
					s.store(r)
				default:
					return
				}
			}
		}
	}
}

// Close stops Run after it has stored everything submitted so far, waiting up to ctx.
func (s *ReportStore) Close(ctx context.Context) error {
	s.stopOnce.Do(func() { close(s.stop) })
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("reports: drain: %w", ctx.Err())
	}
}

func (s *ReportStore) store(r Report) {
	ctx, cancel := context.WithTimeout(context.Background(), reportTimeout)
	defer cancel()
	ct, err := Seal(r, s.recipient...)
	if err == nil {
		now := s.opts.Now()
		_, err = s.db.ExecContext(ctx, `INSERT INTO reports (created_at, expires_at, ciphertext) VALUES (?, ?, ?)`,
			now.Unix(), now.Add(s.opts.Retention).Unix(), ct)
	}
	if err != nil {
		s.failed.Add(1)
		// The error comes from age or SQLite (values are bound, never formatted in), so it holds no report content.
		s.opts.Logger.Error("report not stored", "err", err)
		return
	}
	s.stored.Add(1)
}

func (s *ReportStore) purge() {
	ctx, cancel := context.WithTimeout(context.Background(), reportTimeout)
	defer cancel()
	n, err := Purge(ctx, s.db, s.opts.Now())
	if err != nil {
		s.opts.Logger.Warn("report purge failed", "err", err)
		return
	}
	s.purged.Add(uint64(n))
}

// Purge deletes every report that expired before now.
func Purge(ctx context.Context, db *sql.DB, now time.Time) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM reports WHERE expires_at <= ?`, now.Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Seal serializes r and encrypts it to the recipients.
func Seal(r Report, to ...age.Recipient) ([]byte, error) {
	r.Version = reportVersion
	plain, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	w, err := age.Encrypt(&out, to...)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(plain); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	clear(plain)
	return out.Bytes(), nil
}

// Open decrypts a stored report with the reviewer's identity (cmd/reports).
func Open(ciphertext []byte, ids ...age.Identity) (Report, error) {
	var r Report
	rd, err := age.Decrypt(bytes.NewReader(ciphertext), ids...)
	if err != nil {
		return r, err
	}
	plain, err := io.ReadAll(rd)
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(plain, &r)
}

// StoredReport is one row of the reports table, still encrypted.
type StoredReport struct {
	ID                   int64
	CreatedAt, ExpiresAt time.Time
	Ciphertext           []byte
}

// ListReports returns the stored reports, oldest first (cmd/reports).
func ListReports(ctx context.Context, db *sql.DB) ([]StoredReport, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, created_at, expires_at, ciphertext FROM reports ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StoredReport
	for rows.Next() {
		var r StoredReport
		var c, e int64
		if err := rows.Scan(&r.ID, &c, &e, &r.Ciphertext); err != nil {
			return nil, err
		}
		r.CreatedAt, r.ExpiresAt = time.Unix(c, 0).UTC(), time.Unix(e, 0).UTC()
		out = append(out, r)
	}
	return out, rows.Err()
}
