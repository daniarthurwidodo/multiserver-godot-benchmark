package applog

import (
	"bytes"
	"strings"
	"testing"
)

func TestLimiterDropsAfterLimitAndReportsCount(t *testing.T) {
	var output bytes.Buffer
	if err := Setup("test", "info", &output); err != nil {
		t.Fatal(err)
	}
	var limiter Limiter
	const attempts = maxLogsPerWindow + 3
	for range attempts {
		limiter.Warn("rejected", "reason", "bad version")
	}
	if lines := strings.Count(output.String(), "\n"); lines != maxLogsPerWindow {
		t.Fatalf("got %d lines, want %d", lines, maxLogsPerWindow)
	}
	limiter.windowStart = limiter.windowStart.Add(-2 * logWindow)
	limiter.Warn("rejected", "reason", "bad version")
	last := output.String()[strings.LastIndex(strings.TrimSpace(output.String()), "\n"):]
	if !strings.Contains(last, `"suppressed_since_last_log":3`) || !strings.Contains(last, `"service":"test"`) {
		t.Fatalf("last line lacks suppressed count or service: %s", last)
	}
}

func TestSetupRejectsBadLevel(t *testing.T) {
	if err := Setup("test", "loud", &bytes.Buffer{}); err == nil {
		t.Fatal("want an error for an unknown level")
	}
}
