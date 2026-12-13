package moderation

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"go.uber.org/goleak"

	"github.com/osamashtayat/humai/backend/internal/analytics"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

const secret = "my address is 12 secret lane"

func keys(t *testing.T) (*age.HybridIdentity, string) {
	t.Helper()
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id, id.Recipient().String()
}

func sampleReport() Report {
	return Report{At: time.Unix(1_800_000_000, 0).UTC(), Reason: "harassment", Partner: "human",
		ReportedIPHash: "00000000000000ff", Messages: []ReportMessage{
			{From: FromReported, AtMs: 1200, Text: secret},
			{From: FromReporter, AtMs: 4000, Text: "stop"},
		}}
}

func openDB(t *testing.T) *analytics.DB {
	t.Helper()
	db, err := analytics.Open(context.Background(), filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestSealOpenRoundTrip(t *testing.T) {
	id, pub := keys(t)
	to, err := ParseRecipient(pub)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := Seal(sampleReport(), to...)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, []byte("secret")) {
		t.Fatal("ciphertext contains the plain text")
	}
	got, err := Open(ct, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 1 || got.Messages[0].Text != secret || got.ReportedIPHash != "00000000000000ff" {
		t.Fatalf("report %+v", got)
	}
	other, _ := age.GenerateHybridIdentity()
	if _, err := Open(ct, other); err == nil {
		t.Fatal("another key opened the report")
	}
}

func TestParseRecipientRejectsJunk(t *testing.T) {
	for _, k := range []string{"", "age1nope", "AGE-SECRET-KEY-1ABC"} {
		if _, err := ParseRecipient(k); err == nil {
			t.Errorf("%q accepted", k)
		}
	}
	x, _ := age.GenerateX25519Identity() // the plan's X25519 keys work too
	if _, err := ParseRecipient(x.Recipient().String()); err != nil {
		t.Fatal(err)
	}
}

func TestStoreAndPurge(t *testing.T) {
	id, pub := keys(t)
	db := openDB(t)
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s, err := NewReportStore(db.WriteConn(), ReportStoreOptions{Recipient: pub, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	go s.Run()
	s.Submit(sampleReport())
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := ListReports(context.Background(), db.WriteConn())
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %d, %v", len(rows), err)
	}
	if !rows[0].ExpiresAt.Equal(now.Add(14 * 24 * time.Hour)) {
		t.Fatalf("expires %v", rows[0].ExpiresAt)
	}
	if r, err := Open(rows[0].Ciphertext, id); err != nil || r.Messages[0].Text != secret {
		t.Fatalf("open: %+v %v", r, err)
	}

	n, err := Purge(context.Background(), db.WriteConn(), now.Add(14*24*time.Hour-time.Second))
	if err != nil || n != 0 {
		t.Fatalf("purge before 14 days: %d %v", n, err)
	}
	n, err = Purge(context.Background(), db.WriteConn(), now.Add(14*24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("purge at 14 days: %d %v", n, err)
	}
}

func TestStorePurgesOnStart(t *testing.T) {
	_, pub := keys(t)
	db := openDB(t)
	if _, err := db.WriteConn().Exec(`INSERT INTO reports (created_at, expires_at, ciphertext) VALUES (1, 2, x'00')`); err != nil {
		t.Fatal(err)
	}
	s, _ := NewReportStore(db.WriteConn(), ReportStoreOptions{Recipient: pub})
	go s.Run()
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := s.Stats(); st.Purged != 1 {
		t.Fatalf("stats %+v", st)
	}
}

// TestLogsHoldNoText: a failing store logs, but never the conversation.
func TestLogsHoldNoText(t *testing.T) {
	_, pub := keys(t)
	db := openDB(t)
	var logs bytes.Buffer
	s, _ := NewReportStore(db.WriteConn(), ReportStoreOptions{Recipient: pub,
		Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
	db.Close() // every write fails from here
	go s.Run()
	s.Submit(sampleReport())
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := s.Stats(); st.Failed != 1 {
		t.Fatalf("stats %+v", st)
	}
	if !strings.Contains(logs.String(), "report not stored") || strings.Contains(logs.String(), "secret") ||
		strings.Contains(logs.String(), "stop") {
		t.Fatalf("logs: %s", logs.String())
	}
}

func TestSubmitNeverBlocks(t *testing.T) {
	_, pub := keys(t)
	s, _ := NewReportStore(openDB(t).WriteConn(), ReportStoreOptions{Recipient: pub}) // not running
	for range reportBuffer {
		if !s.Submit(Report{}) {
			t.Fatal("dropped below the buffer size")
		}
	}
	if s.Submit(Report{}) || s.Stats().Dropped != 1 {
		t.Fatal("a full queue must drop")
	}
}
