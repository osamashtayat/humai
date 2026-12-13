package analytics

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"slices"
	"strconv"
	"strings"

	_ "modernc.org/sqlite" // the pure-Go driver, registered as "sqlite" (plan §5.4: no CGO)
)

//go:embed migrations/*.sql
var migrations embed.FS

// readConns bounds the read pool (stats queries). Reads never wait for the writer in WAL mode.
const readConns = 4

// DB is the analytics database: one write connection and a separate read pool (plan §5.4).
type DB struct {
	w *sql.DB
	r *sql.DB
}

// Open opens (creating if needed) the SQLite file at path in WAL mode and applies every migration it hasn't seen.
func Open(ctx context.Context, path string) (*DB, error) {
	if path == "" {
		return nil, errors.New("analytics: empty database path")
	}
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() +
		"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)"
	w, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("analytics: open %s: %w", path, err)
	}
	w.SetMaxOpenConns(1) // the one writer: SQLite takes one write at a time anyway, and this keeps it in Go's queue
	w.SetMaxIdleConns(1)
	w.SetConnMaxLifetime(0)
	if err := migrate(ctx, w); err != nil {
		w.Close()
		return nil, fmt.Errorf("analytics: %s: %w", path, err)
	}
	r, err := sql.Open("sqlite", dsn+"&_pragma=query_only(1)")
	if err != nil {
		w.Close()
		return nil, fmt.Errorf("analytics: open %s for reading: %w", path, err)
	}
	r.SetMaxOpenConns(readConns)
	r.SetMaxIdleConns(readConns)
	if err := r.PingContext(ctx); err != nil {
		w.Close()
		r.Close()
		return nil, fmt.Errorf("analytics: open %s for reading: %w", path, err)
	}
	return &DB{w: w, r: r}, nil
}

// WriteConn is the single write connection, for the reports table (BE-18), which lives in the same file and must
// share its one writer. Nothing else should write through it.
func (d *DB) WriteConn() *sql.DB { return d.w }

// Close closes both pools. Close the Writer first, so its last batch is written.
func (d *DB) Close() error {
	return errors.Join(d.w.Close(), d.r.Close())
}

// migrate applies migrations/NNNN_name.sql in order, each in its own transaction that also sets PRAGMA user_version
// to NNNN, so a crash mid-way leaves the database at the last whole step.
func migrate(ctx context.Context, db *sql.DB) error {
	steps, err := migrationSteps()
	if err != nil {
		return err
	}
	var have int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&have); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}
	if last := steps[len(steps)-1].version; have > last {
		return fmt.Errorf("database is at version %d, newer than this binary's %d", have, last)
	}
	for _, s := range steps {
		if s.version <= have {
			continue
		}
		if err := applyStep(ctx, db, s); err != nil {
			return fmt.Errorf("migration %s: %w", s.name, err)
		}
	}
	return nil
}

type step struct {
	version int
	name    string
	sql     string
}

func migrationSteps() ([]step, error) {
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		return nil, err
	}
	var steps []step
	for _, e := range entries {
		num, _, ok := strings.Cut(e.Name(), "_")
		v, err := strconv.Atoi(num)
		if !ok || err != nil || v < 1 {
			return nil, fmt.Errorf("migration %s: name must start with a number and _", e.Name())
		}
		body, err := migrations.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, err
		}
		steps = append(steps, step{version: v, name: e.Name(), sql: string(body)})
	}
	slices.SortFunc(steps, func(a, b step) int { return a.version - b.version })
	for i, s := range steps {
		if s.version != i+1 {
			return nil, fmt.Errorf("migration %s: versions must run 1, 2, 3… without gaps", s.name)
		}
	}
	if len(steps) == 0 {
		return nil, errors.New("no migrations")
	}
	return steps, nil
}

func applyStep(ctx context.Context, db *sql.DB, s step) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, s.sql); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "PRAGMA user_version = "+strconv.Itoa(s.version)); err != nil {
		return err
	}
	return tx.Commit()
}
