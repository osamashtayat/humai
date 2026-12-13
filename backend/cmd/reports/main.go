// Command reports is the offline reviewer's tool for reported conversations (D6, plan §5.5). It runs on the
// reviewer's machine against a copy of the analytics database; the private key never goes on the server.
//
//	go run ./cmd/reports keygen -out reports.key          # new key pair: keep the file, put the printed key in REPORTS_PUBLIC_KEY
//	go run ./cmd/reports list -db humai.db                # id, created, expires (still encrypted)
//	go run ./cmd/reports show -db humai.db -identity reports.key [-id 3]
//
// Who reviews, how often and what they do about a report is the owner's decision (P-03, docs/moderation.md).
package main

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"filippo.io/age"

	"github.com/osamashtayat/humai/backend/internal/analytics"
	"github.com/osamashtayat/humai/backend/internal/moderation"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "reports:", err)
		os.Exit(1)
	}
}

const usage = "usage: reports keygen -out FILE | list -db FILE | show -db FILE -identity FILE [-id N]"

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbPath := fs.String("db", "", "analytics database (a copy of the server's ANALYTICS_DB)")
	identity := fs.String("identity", "", "file with the age private key")
	keyOut := fs.String("out", "", "where keygen writes the private key")
	id := fs.Int64("id", 0, "show only this report")
	if err := fs.Parse(args[1:]); err != nil {
		return fmt.Errorf("%w\n%s", err, usage)
	}

	switch args[0] {
	case "keygen":
		return keygen(*keyOut, out)
	case "list", "show":
	default:
		return errors.New(usage)
	}
	if *dbPath == "" {
		return errors.New("-db is required")
	}
	if _, err := os.Stat(*dbPath); err != nil {
		return err // never create an empty database by mistake
	}
	db, err := analytics.Open(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := moderation.ListReports(ctx, db.WriteConn())
	if err != nil {
		return err
	}
	if args[0] == "list" {
		fmt.Fprintf(out, "%d reports\n", len(rows))
		for _, r := range rows {
			fmt.Fprintf(out, "%d\tcreated %s\texpires %s\t%d bytes\n", r.ID, r.CreatedAt.Format(time.RFC3339),
				r.ExpiresAt.Format(time.RFC3339), len(r.Ciphertext))
		}
		return nil
	}

	if *identity == "" {
		return errors.New("-identity is required")
	}
	f, err := os.Open(*identity)
	if err != nil {
		return err
	}
	ids, err := age.ParseIdentities(f)
	f.Close()
	if err != nil {
		return fmt.Errorf("%s: %w", *identity, err)
	}
	shown := 0
	for _, r := range rows {
		if *id != 0 && r.ID != *id {
			continue
		}
		rep, err := moderation.Open(r.Ciphertext, ids...)
		if err != nil {
			return fmt.Errorf("report %d: %w", r.ID, err)
		}
		body, err := json.Marshal(struct {
			ID      int64             `json:"id"`
			Expires time.Time         `json:"expires"`
			Report  moderation.Report `json:"report"`
		}{r.ID, r.ExpiresAt, rep}, jsontext.WithIndent("  "))
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%s\n", body)
		shown++
	}
	if *id != 0 && shown == 0 {
		return fmt.Errorf("no report %d (expired or never stored)", *id)
	}
	return nil
}

func keygen(path string, out io.Writer) error {
	if path == "" {
		return errors.New("-out is required: the private key goes to a file, never to the terminal")
	}
	k, err := age.GenerateHybridIdentity()
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "# HUMAI reports key, created %s\n# public key: %s\n%s\n",
		time.Now().UTC().Format(time.RFC3339), k.Recipient(), k)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "private key written to %s (keep it off the server)\nREPORTS_PUBLIC_KEY=%s\n", path, k.Recipient())
	return nil
}
