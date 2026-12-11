package db

import (
	"fmt"
	"regexp"

	"orion/core/internal/utils"

	"gorm.io/gorm/logger"
)

var gormLineNoise = regexp.MustCompile(`[0-9]+`)

// throttledGormWriter drops repeated identical gorm log lines (errors and slow
// queries) so a failing table does not print several lines per request. Lines are
// compared with digits removed (timings, row counts, line numbers), the first one
// is always written, and later ones appear at most once a minute with a suppressed count.
type throttledGormWriter struct {
	next     logger.Writer
	throttle *utils.LogThrottle
}

func (w *throttledGormWriter) Printf(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	ok, n := w.throttle.Allow(gormLineNoise.ReplaceAllString(line, "#"))
	if !ok {
		return
	}
	if n > 0 {
		line += fmt.Sprintf("\n[repeated %d more times in the last minute]", n)
	}
	w.next.Printf("%s", line)
}
