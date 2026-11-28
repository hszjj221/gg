package runlog

import (
	"io"
	"log/slog"
	"os"
	"strings"
)

// NewLogger writes process diagnostics as JSON at GG_LOG_LEVEL.
func NewLogger(output io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: level(os.Getenv("GG_LOG_LEVEL"))}))
}

func level(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
