package utils

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestLogThrottleLogsFirstThenOneSummaryPerInterval(t *testing.T) {
	now := time.Unix(1000, 0)
	th := NewLogThrottle(time.Minute)
	th.now = func() time.Time { return now }

	if ok, n := th.Allow("k"); !ok || n != 0 {
		t.Fatalf("first = %v,%d want true,0", ok, n)
	}
	for i := 0; i < 5; i++ {
		if ok, _ := th.Allow("k"); ok {
			t.Fatal("repeat inside interval was allowed")
		}
	}
	if ok, _ := th.Allow("other"); !ok {
		t.Fatal("a different key must be allowed")
	}
	now = now.Add(61 * time.Second)
	if ok, n := th.Allow("k"); !ok || n != 5 {
		t.Fatalf("after interval = %v,%d want true,5", ok, n)
	}
}

func TestErrorEveryKeepsFirstErrorAndCountsSuppressed(t *testing.T) {
	var buf bytes.Buffer
	l := NewLoggerWithWriter(&buf)
	for i := 0; i < 4; i++ {
		l.ErrorEvery("test-error-every", "Failed to store node report", "error", "database or disk is full")
	}
	if got := strings.Count(buf.String(), "Failed to store node report"); got != 1 {
		t.Fatalf("lines = %d, want 1:\n%s", got, buf.String())
	}
	if !strings.Contains(buf.String(), "disk is full") {
		t.Fatal("first error text was hidden")
	}
}
