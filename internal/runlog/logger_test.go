package runlog

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
)

func TestLevel(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want slog.Level
	}{
		{"debug", slog.LevelDebug},
		{" DEBUG \t", slog.LevelDebug},
		{"warn", slog.LevelWarn},
		{" WaRn\n", slog.LevelWarn},
		{"warning", slog.LevelWarn},
		{"\tWARNING ", slog.LevelWarn},
		{"error", slog.LevelError},
		{" Error ", slog.LevelError},
		{"info", slog.LevelInfo},
		{" INFO ", slog.LevelInfo},
		{"", slog.LevelInfo},
		{" \t\n", slog.LevelInfo},
		{"unknown", slog.LevelInfo},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			if got := level(tc.raw); got != tc.want {
				t.Errorf("level(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestNewLoggerHonorsEnvironment(t *testing.T) {
	t.Setenv("GG_LOG_LEVEL", " DEBUG ")
	var output bytes.Buffer
	NewLogger(&output).Debug("diagnostic", "runID", "fixture")
	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record["msg"] != "diagnostic" || record["level"] != "DEBUG" || record["runID"] != "fixture" {
		t.Fatalf("unexpected diagnostic: %v", record)
	}
}
