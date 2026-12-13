// Package obs may build loggers.
package obs

import (
	"io"
	"log/slog"
)

// New builds a logger.
func New(w io.Writer) *slog.Logger { return slog.New(slog.NewJSONHandler(w, nil)) }
