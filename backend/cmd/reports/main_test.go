package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/osamashtayat/humai/backend/internal/analytics"
	"github.com/osamashtayat/humai/backend/internal/moderation"
)

// TestKeygenStoreShow: a key from keygen encrypts a report the server stores, and show decrypts it.
func TestKeygenStoreShow(t *testing.T) {
	dir := t.TempDir()
	keyFile, dbFile := filepath.Join(dir, "reports.key"), filepath.Join(dir, "humai.db")
	var out bytes.Buffer
	if err := run(context.Background(), []string{"keygen", "-out", keyFile}, &out); err != nil {
		t.Fatal(err)
	}
	pub := strings.TrimPrefix(out.String()[strings.Index(out.String(), "REPORTS_PUBLIC_KEY="):], "REPORTS_PUBLIC_KEY=")
	pub = strings.TrimSpace(pub)
	if fi, err := os.Stat(keyFile); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", fi, err)
	}
	if err := run(context.Background(), []string{"keygen", "-out", keyFile}, &out); err == nil {
		t.Fatal("keygen overwrote a key")
	}

	db, err := analytics.Open(context.Background(), dbFile)
	if err != nil {
		t.Fatal(err)
	}
	s, err := moderation.NewReportStore(db.WriteConn(), moderation.ReportStoreOptions{Recipient: pub})
	if err != nil {
		t.Fatal(err)
	}
	go s.Run()
	s.Submit(moderation.Report{At: time.Now(), Reason: "hate", Partner: "human",
		Messages: []moderation.ReportMessage{{From: moderation.FromReported, AtMs: 10, Text: "the reported line"}}})
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	db.Close()

	out.Reset()
	if err := run(context.Background(), []string{"list", "-db", dbFile}, &out); err != nil ||
		!strings.HasPrefix(out.String(), "1 reports\n1\t") || strings.Contains(out.String(), "reported line") {
		t.Fatalf("list: %v\n%s", err, out.String())
	}
	out.Reset()
	if err := run(context.Background(), []string{"show", "-db", dbFile, "-identity", keyFile, "-id", "1"}, &out); err != nil ||
		!strings.Contains(out.String(), `"text": "the reported line"`) || !strings.Contains(out.String(), `"reason": "hate"`) {
		t.Fatalf("show: %v\n%s", err, out.String())
	}
	if err := run(context.Background(), []string{"show", "-db", dbFile, "-identity", keyFile, "-id", "9"}, &out); err == nil {
		t.Fatal("show of a missing report succeeded")
	}
	if err := run(context.Background(), []string{"list", "-db", filepath.Join(dir, "missing.db")}, &out); err == nil {
		t.Fatal("list created a database")
	}
}
