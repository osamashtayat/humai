package analytics

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// Writer defaults (plan §5.4).
const (
	DefaultBuffer        = 1000
	DefaultBatchSize     = 200
	DefaultFlushInterval = time.Second
	writeTimeout         = 5 * time.Second
)

// WriterOptions tunes a Writer. Zero values take the defaults.
type WriterOptions struct {
	Buffer        int
	BatchSize     int
	FlushInterval time.Duration
	Logger        *slog.Logger
}

// WriterStats are the Writer's counters since start, for /metrics.
type WriterStats struct {
	Written uint64 // rows committed
	Dropped uint64 // outcomes refused because the buffer was full
	Failed  uint64 // rows lost to a failed insert
}

// Writer batches outcomes into round_outcomes on its own goroutine. Record never blocks the room that calls it.
type Writer struct {
	db   *sql.DB
	log  *slog.Logger
	opts WriterOptions

	ch       chan Outcome
	stopOnce sync.Once
	stop     chan struct{}
	done     chan struct{}

	written, dropped, failed atomic.Uint64
}

// NewWriter returns a writer on db's write connection. Start it with Run.
func NewWriter(db *DB, o WriterOptions) *Writer {
	if o.Buffer <= 0 {
		o.Buffer = DefaultBuffer
	}
	if o.BatchSize <= 0 {
		o.BatchSize = DefaultBatchSize
	}
	if o.FlushInterval <= 0 {
		o.FlushInterval = DefaultFlushInterval
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	return &Writer{db: db.w, log: o.Logger, opts: o, ch: make(chan Outcome, o.Buffer),
		stop: make(chan struct{}), done: make(chan struct{})}
}

// Record queues o for writing. It never blocks: with the buffer full the outcome is dropped and counted.
func (w *Writer) Record(o Outcome) {
	select {
	case w.ch <- o:
	default:
		w.dropped.Add(1)
	}
}

// Stats returns the counters.
func (w *Writer) Stats() WriterStats {
	return WriterStats{Written: w.written.Load(), Dropped: w.dropped.Load(), Failed: w.failed.Load()}
}

// Run writes batches every FlushInterval or every BatchSize rows, whichever comes first, until Close. Then it writes
// what is still buffered and returns. Call it once.
func (w *Writer) Run() {
	defer close(w.done)
	tick := time.NewTicker(w.opts.FlushInterval)
	defer tick.Stop()
	batch := make([]Outcome, 0, w.opts.BatchSize)
	for {
		select {
		case o := <-w.ch:
			batch = append(batch, o)
			if len(batch) >= w.opts.BatchSize {
				batch = w.write(batch)
			}
		case <-tick.C:
			batch = w.write(batch)
		case <-w.stop:
			for {
				select {
				case o := <-w.ch:
					batch = append(batch, o)
					if len(batch) >= w.opts.BatchSize {
						batch = w.write(batch)
					}
				default:
					w.write(batch)
					return
				}
			}
		}
	}
}

// Close stops Run after it has written everything recorded so far, waiting up to ctx. It is the shutdown flush hook:
// call it after the rooms have stopped, so nothing records after it.
func (w *Writer) Close(ctx context.Context) error {
	w.stopOnce.Do(func() { close(w.stop) })
	select {
	case <-w.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("analytics: drain: %w", ctx.Err())
	}
}

// write inserts batch in one transaction and returns it emptied for reuse. A failure is logged with the row count
// only (there is nothing else to log) and the rows are counted as failed: analytics never retries into the game.
func (w *Writer) write(batch []Outcome) []Outcome {
	if len(batch) == 0 {
		return batch
	}
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	if err := insert(ctx, w.db, batch); err != nil {
		w.failed.Add(uint64(len(batch)))
		w.log.Warn("analytics write failed", "rows", len(batch), "err", err)
	} else {
		w.written.Add(uint64(len(batch)))
	}
	clear(batch)
	return batch[:0]
}

const insertSQL = `INSERT INTO round_outcomes (created_hour, partner_type, intended_target, fell_back, wait_ms,
	model_id, failover_count, prompt_version, persona_vibe, bot_opened, player_guess, is_correct, end_reason,
	duration_sec, message_count, player_messages) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

func insert(ctx context.Context, db *sql.DB, rows []Outcome) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	stmt, err := tx.PrepareContext(ctx, insertSQL)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, o := range rows {
		if _, err = stmt.ExecContext(ctx, o.args()...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// args are the insert's values; empty strings and nil pointers become NULL.
func (o Outcome) args() []any {
	var guess, correct, botOpened any
	if o.Guess != "" {
		guess, correct = string(o.Guess), boolInt(o.Guess == o.Partner)
	}
	if o.BotOpened != nil {
		botOpened = boolInt(*o.BotOpened)
	}
	return []any{
		o.Start.UTC().Format(HourFormat), string(o.Partner), string(o.Intended), boolInt(o.FellBack),
		o.Wait.Milliseconds(), nullString(o.ModelID), o.FailoverCount, nullString(o.PromptVersion),
		nullString(o.PersonaVibe), botOpened, guess, correct, string(o.EndReason),
		int64(o.Duration.Round(time.Second) / time.Second), o.MessageCount, o.PlayerMessages,
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
