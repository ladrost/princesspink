// SPDX-License-Identifier: BSD-3-Clause

package logging

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/ladrost/princesspink/libs/config"
)

// TestEntry represents a single structured JSON log record captured by
// [TestRecorder].
type TestEntry struct {
	// Level is the decoded slog severity string (for example, "DEBUG", "INFO",
	// "WARN", or "ERROR").
	Level string

	// Message is the decoded slog message string ("msg").
	Message string

	// Raw holds every top-level JSON key/value pair emitted on the record.
	Raw map[string]any
}

// String returns the string value stored under key in [TestEntry.Raw], or the
// empty string if key is absent or holds a non-string value.
func (e TestEntry) String(key string) string {
	v, ok := e.Raw[key].(string)
	if !ok {
		return ""
	}
	return v
}

// Has reports whether key is present in [TestEntry.Raw].
func (e TestEntry) Has(key string) bool {
	_, ok := e.Raw[key]
	return ok
}

// TestRecorder captures structured JSON log records emitted by a logger
// constructed via [NewTestLogger]. All methods are safe for concurrent use
// under the Go race detector (-race).
type TestRecorder struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	levelVar *slog.LevelVar
}

// Write implements [io.Writer], appending bytes under a mutex so concurrent
// goroutines logging during tests never race.
func (r *TestRecorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}

// String returns the full raw newline-delimited JSON output captured so far.
func (r *TestRecorder) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

// Lines returns all non-empty captured JSON log lines in emission order.
func (r *TestRecorder) Lines() []string {
	raw := strings.TrimSpace(r.String())
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "\n")
	lines := make([]string, 0, len(parts))
	for _, line := range parts {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines
}

// Len returns the number of structured log records captured so far.
func (r *TestRecorder) Len() int {
	return len(r.Lines())
}

// Entries decodes every captured JSON log line into a [TestEntry].
func (r *TestRecorder) Entries() ([]TestEntry, error) {
	lines := r.Lines()
	entries := make([]TestEntry, 0, len(lines))
	for i, line := range lines {
		var raw map[string]any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			return nil, fmt.Errorf("decode captured log line %d: %w", i, err)
		}
		entry := TestEntry{Raw: raw}
		if lvl, ok := raw[slog.LevelKey].(string); ok {
			entry.Level = lvl
		}
		if msg, ok := raw[slog.MessageKey].(string); ok {
			entry.Message = msg
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// MustEntries decodes every captured JSON log line and fails the test
// immediately if any line cannot be decoded.
func (r *TestRecorder) MustEntries(tb testing.TB) []TestEntry {
	tb.Helper()
	entries, err := r.Entries()
	if err != nil {
		tb.Fatalf("logging: decode test entries: %v", err)
	}
	return entries
}

// Reset discards all previously captured log records.
func (r *TestRecorder) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf.Reset()
}

// LevelVar returns the dynamic [slog.LevelVar] backing the test logger so tests
// can raise or lower verbosity at runtime.
func (r *TestRecorder) LevelVar() *slog.LevelVar {
	return r.levelVar
}

// NewTestLogger constructs a race-safe [*slog.Logger] and paired
// [*TestRecorder] wired with the full production [ContextHandler] and mandatory
// [ReplaceAttr] redaction pipeline for unit and deterministic simulation tests
// (ADR-0003).
//
// Captured records stay out of stdout during passing runs. When the test fails,
// a registered cleanup hook dumps captured JSON lines to tb.Log for
// post-failure diagnosis. Default minimum level is [slog.LevelDebug].
func NewTestLogger(tb testing.TB, opts ...Option) (*slog.Logger, *TestRecorder) {
	tb.Helper()

	recorder := &TestRecorder{}
	allOpts := make([]Option, 0, len(opts)+1)
	allOpts = append(allOpts, opts...)
	// Enforce recorder output last so TestRecorder always captures emitted JSON.
	allOpts = append(allOpts, WithOutput(recorder))

	logger, levelVar, err := New(Config{
		Log: config.LogConfig{
			Level:  "DEBUG",
			Format: formatJSON,
		},
		Service: config.ServiceInfo{
			Name:        "test-service",
			Environment: config.EnvironmentLocal,
		},
		Build: config.NewBuildInfo("0.0.0-test", "test", "unknown"),
	}, allOpts...)
	if err != nil {
		tb.Fatalf("logging: NewTestLogger: %v", err)
	}

	recorder.levelVar = levelVar

	tb.Cleanup(func() {
		if tb.Failed() {
			if captured := strings.TrimSpace(recorder.String()); captured != "" {
				tb.Logf("captured structured logs:\n%s", captured)
			}
		}
	})

	return logger, recorder
}
