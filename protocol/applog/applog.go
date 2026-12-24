// Package applog sets up logging for all Go programs of the benchmark.
// Logs are JSON lines so that a person, a script or an AI agent can read them with the same tool.
package applog

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	maxLogsPerWindow = 5
	logWindow        = time.Second
	FileMode         = 0o644
)

// Setup makes a JSON logger the default logger. Every line has the field "service".
// Extra writers (for example a log file in a run folder) get the same lines.
func Setup(service, level string, out io.Writer) error {
	var parsedLevel slog.Level
	if err := parsedLevel.UnmarshalText([]byte(level)); err != nil {
		return fmt.Errorf("log level %q: %w", level, err)
	}
	handler := slog.NewJSONHandler(out, &slog.HandlerOptions{Level: parsedLevel})
	slog.SetDefault(slog.New(handler).With("service", service))
	return nil
}

// Tail returns the last lines of a log file. It never fails: a read error is part of the text.
func Tail(path string, lineCount int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("(cannot read %s: %v)", path, err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	return strings.Join(lines[max(0, len(lines)-lineCount):], "\n")
}

// Limiter lets a hot path log a repeated problem without slowing down or filling the disk.
// It passes maxLogsPerWindow lines each second. The next line that passes tells how many it dropped.
type Limiter struct {
	mutex       sync.Mutex
	windowStart time.Time
	used        int
	suppressed  int
}

// Warn logs at WARN level when the limit allows it.
func (limiter *Limiter) Warn(message string, attrs ...any) {
	suppressed, allowed := limiter.take()
	if !allowed {
		return
	}
	if suppressed > 0 {
		attrs = append(attrs, "suppressed_since_last_log", suppressed)
	}
	slog.Warn(message, attrs...)
}

func (limiter *Limiter) take() (int, bool) {
	limiter.mutex.Lock()
	defer limiter.mutex.Unlock()
	now := time.Now()
	if now.Sub(limiter.windowStart) >= logWindow {
		limiter.windowStart, limiter.used = now, 0
	}
	if limiter.used >= maxLogsPerWindow {
		limiter.suppressed++
		return 0, false
	}
	limiter.used++
	suppressed := limiter.suppressed
	limiter.suppressed = 0
	return suppressed, true
}
