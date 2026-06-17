// Package logger provides a tiny wrapper around slog so every service logs
// structured JSON the same way (queryable in Loki/ELK).
package logger

import (
	"log/slog"
	"os"
)

// New returns a JSON structured logger tagged with the service name.
func New(service string) *slog.Logger {
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})
	return slog.New(h).With("service", service)
}
