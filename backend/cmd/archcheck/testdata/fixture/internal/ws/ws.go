// Package ws breaks most rules on purpose.
package ws

import (
	"errors"
	"log"
	"log/slog"
	"os"

	"example.com/fx/internal/matchmaker"
)

// ErrClosed is a sentinel error, which is allowed.
var ErrClosed = errors.New("closed")

var _ = matchmaker.Name

var count int

func init() { count++ }

// Run breaks env-access, process-exit and logger.
func Run() {
	if os.Getenv("X") == "" {
		log.Fatal("no X")
	}
	slog.Info("hello")
	_ = slog.New(slog.DiscardHandler)
}
