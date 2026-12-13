package analytics

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.uber.org/goleak"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

func openTest(t *testing.T) (*DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "analytics.db")
	db, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, path
}

func count(t *testing.T, db *DB) int {
	t.Helper()
	var n int
	if err := db.r.QueryRow("SELECT count(*) FROM round_outcomes").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func sample() Outcome {
	yes := true
	return Outcome{
		Start: time.Date(2026, 12, 13, 22, 41, 7, 0, time.UTC), Partner: AI, Intended: Human, FellBack: true,
		Wait: 7300 * time.Millisecond, ModelID: "haiku-5.5", FailoverCount: 1, PromptVersion: "partner.v2",
		PersonaVibe: "dry", BotOpened: &yes, Guess: Human, EndReason: EndTimeout, Duration: 119600 * time.Millisecond,
		MessageCount: 14, PlayerMessages: 6,
	}
}

func TestMigrateFromEmptyAndReopen(t *testing.T) {
	db, path := openTest(t)
	var v int
	if err := db.r.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 1 {
		t.Fatalf("user_version = %d, %v; want 1", v, err)
	}
	var mode string
	if err := db.r.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v; want wal", mode, err)
	}
	db.Close()
	again, err := Open(context.Background(), path) // nothing left to apply: must not fail on CREATE TABLE
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
}

func TestNewerDatabaseRefused(t *testing.T) {
	db, path := openTest(t)
	if _, err := db.w.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if d, err := Open(context.Background(), path); err == nil {
		d.Close()
		t.Fatal("opened a database from a newer binary")
	}
}

func TestReadPoolIsReadOnly(t *testing.T) {
	db, _ := openTest(t)
	if _, err := db.r.Exec("DELETE FROM round_outcomes"); err == nil {
		t.Fatal("the read pool could write")
	}
}

// TestSchemaHoldsNothingIdentifying: the table may only have the plan §5.4 columns. A new column is a deliberate
// change to this list, reviewed for text, address and id leaks.
func TestSchemaHoldsNothingIdentifying(t *testing.T) {
	db, _ := openTest(t)
	rows, err := db.r.Query("SELECT name, type FROM pragma_table_info('round_outcomes')")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, name)
		for _, bad := range []string{"text", "message", "ip", "addr", "hash", "player_id", "round_id", "session", "token", "conn"} {
			if strings.Contains(name, bad) && name != "message_count" && name != "player_messages" {
				t.Errorf("column %q looks like it could hold %s", name, bad)
			}
		}
	}
	want := []string{"id", "created_hour", "partner_type", "intended_target", "fell_back", "wait_ms", "model_id",
		"failover_count", "prompt_version", "persona_vibe", "bot_opened", "player_guess", "is_correct", "end_reason",
		"duration_sec", "message_count", "player_messages"}
	if !slices.Equal(cols, want) {
		t.Fatalf("columns = %v\nwant      %v", cols, want)
	}
}

func TestRowValues(t *testing.T) {
	db, _ := openTest(t)
	w := NewWriter(db, WriterOptions{})
	go w.Run()
	w.Record(sample())
	human := Outcome{Start: time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600)), Partner: Human,
		Intended: Human, EndReason: EndAbandoned, Duration: 50 * time.Second}
	w.Record(human)
	if err := w.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := db.r.Query(`SELECT created_hour, partner_type, intended_target, fell_back, wait_ms, model_id,
		failover_count, prompt_version, persona_vibe, bot_opened, player_guess, is_correct, end_reason, duration_sec,
		message_count, player_messages FROM round_outcomes ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		vals := make([]sql.NullString, 16)
		ptrs := make([]any, len(vals))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		var s []string
		for _, v := range vals {
			if v.Valid {
				s = append(s, v.String)
			} else {
				s = append(s, "NULL")
			}
		}
		got = append(got, strings.Join(s, " "))
	}
	want := []string{
		"2026-12-13T22 ai human 1 7300 haiku-5.5 1 partner.v2 dry 1 human 0 timeout 120 14 6",
		"2026-01-02T02 human human 0 0 NULL 0 NULL NULL NULL NULL NULL abandoned 50 0 0",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestBatchBySize(t *testing.T) {
	db, _ := openTest(t)
	w := NewWriter(db, WriterOptions{BatchSize: 3, FlushInterval: time.Hour})
	go w.Run()
	defer w.Close(context.Background())
	for range 3 {
		w.Record(sample())
	}
	waitFor(t, func() bool { return w.Stats().Written == 3 })
	if n := count(t, db); n != 3 {
		t.Fatalf("rows = %d, want 3", n)
	}
}

func TestBatchByInterval(t *testing.T) {
	db, _ := openTest(t)
	w := NewWriter(db, WriterOptions{FlushInterval: 20 * time.Millisecond})
	go w.Run()
	defer w.Close(context.Background())
	w.Record(sample())
	waitFor(t, func() bool { return w.Stats().Written == 1 })
}

func TestCloseDrains(t *testing.T) {
	db, _ := openTest(t)
	w := NewWriter(db, WriterOptions{BatchSize: 7, FlushInterval: time.Hour})
	for range 50 { // buffered before Run starts: Close must still write every one
		w.Record(sample())
	}
	go w.Run()
	if err := w.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := w.Stats(); st.Written != 50 || st.Dropped != 0 || st.Failed != 0 {
		t.Fatalf("stats = %+v, want 50 written", st)
	}
	if n := count(t, db); n != 50 {
		t.Fatalf("rows = %d, want 50", n)
	}
	if err := w.Close(context.Background()); err != nil { // twice is fine
		t.Fatal(err)
	}
}

func TestFullBufferDrops(t *testing.T) {
	db, _ := openTest(t)
	w := NewWriter(db, WriterOptions{Buffer: 2}) // not running: nothing drains the buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 5 {
			w.Record(sample())
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Record blocked on a full buffer")
	}
	if st := w.Stats(); st.Dropped != 3 {
		t.Fatalf("dropped = %d, want 3", st.Dropped)
	}
	go w.Run()
	if err := w.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := w.Stats(); st.Written != 2 {
		t.Fatalf("written = %d, want 2", st.Written)
	}
}

func TestFailedInsertCounted(t *testing.T) {
	db, _ := openTest(t)
	w := NewWriter(db, WriterOptions{})
	go w.Run()
	w.Record(Outcome{Partner: "robot", Intended: Human, EndReason: EndTimeout}) // fails the CHECK constraint
	if err := w.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := w.Stats(); st.Failed != 1 || st.Written != 0 {
		t.Fatalf("stats = %+v, want 1 failed", st)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
