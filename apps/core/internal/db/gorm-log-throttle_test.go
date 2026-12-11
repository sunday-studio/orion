package db

import (
	"strings"
	"testing"
	"time"

	"orion/core/internal/utils"
)

func TestThrottledGormWriterCollapsesRepeatedErrors(t *testing.T) {
	out := &captureWriter{}
	w := &throttledGormWriter{next: out, throttle: utils.NewLogThrottle(time.Minute)}
	for i := 1; i <= 10; i++ {
		w.Printf("%s\n[%.3fms] [rows:%v] %s", "/x/report.go:168 database or disk is full", float64(i), 0, "INSERT INTO node_reports")
	}
	w.Printf("%s", "a different error")
	if len(out.lines) != 2 {
		t.Fatalf("lines written = %d, want 2: %v", len(out.lines), out.lines)
	}
	if !strings.Contains(out.lines[0], "disk is full") {
		t.Fatalf("first error hidden: %v", out.lines[0])
	}
}
