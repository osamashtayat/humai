// Command tool may read the environment and exit, but not build its own logger.
package main

import (
	"log/slog"
	"os"
)

func main() {
	_ = os.Getenv("X")
	_ = slog.New(slog.NewTextHandler(os.Stderr, nil))
	os.Exit(other())
}
