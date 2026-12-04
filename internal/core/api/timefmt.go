package api

import (
	"strings"
	"time"
)

// timeLayouts are the timestamp forms iCORE and Delta produce.
var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
}

// isoTime turns any timestamp iCORE returns into ISO-8601 UTC with millisecond
// precision ("2026-12-04T15:38:14.624Z"). Values without a zone are UTC (Delta
// stores UTC). Empty stays empty; anything unparseable is returned unchanged
// rather than guessed at.
func isoTime(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, l := range timeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC().Format("2006-01-02T15:04:05.000Z")
		}
	}
	return s
}
