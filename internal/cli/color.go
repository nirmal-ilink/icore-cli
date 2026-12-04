package cli

import (
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

const (
	ansiReset  = "\033[0m"
	ansiRed    = "\033[31m"
	ansiGreen  = "\033[32m"
	ansiYellow = "\033[33m"
	ansiDim    = "\033[2m"
	ansiBold   = "\033[1m"
)

// colorOn reports whether w should get ANSI colour: a terminal, colour not turned off
// (--no-color, NO_COLOR, TERM=dumb), and on Windows a console that accepts ANSI.
func (a *App) colorOn(w io.Writer) bool {
	if a.NoColor || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok || !isTerminal(f) {
		return false
	}
	return enableVirtualTerminal(f)
}

func paint(on bool, code, s string) string {
	if !on || s == "" {
		return s
	}
	return code + s + ansiReset
}

// statusColumn names the columns whose values are statuses; data columns are never coloured.
var statusColumn = map[string]bool{"STATUS": true, "HEALTH": true, "DECISION": true, "REVIEW": true, "ACTIVE": true}

// statusColor picks a colour for a cell whose whole value is a known status word.
func statusColor(v string) string {
	switch strings.ToLower(v) {
	case "succeeded", "success", "active", "healthy", "ok", "confirmed", "true", "merged":
		return ansiGreen
	case "failed", "failure", "error", "fail", "unhealthy", "rejected":
		return ansiRed
	case "running", "pending", "warn", "warning", "deferred", "starting", "cancelled", "testing", "split":
		return ansiYellow
	}
	return ""
}

// renderTable aligns columns on visible width (colour codes do not count) and colours
// status cells when on is set.
func renderTable(w io.Writer, header []string, rows [][]string, on bool) {
	widths := make([]int, len(header))
	measure := func(r []string) {
		for i, c := range r {
			if i < len(widths) && utf8.RuneCountInString(c) > widths[i] {
				widths[i] = utf8.RuneCountInString(c)
			}
		}
	}
	measure(header)
	for _, r := range rows {
		measure(r)
	}
	line := func(r []string, isHeader bool) {
		var b strings.Builder
		for i, c := range r {
			cell := c
			switch {
			case isHeader:
				cell = paint(on, ansiBold, c)
			case on && statusColumn[strings.ToUpper(header[i])]:
				if col := statusColor(c); col != "" {
					cell = paint(true, col, c)
				}
			}
			b.WriteString(cell)
			if i < len(r)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-utf8.RuneCountInString(c)+2))
			}
		}
		_, _ = io.WriteString(w, strings.TrimRight(b.String(), " ")+"\n")
	}
	line(header, true)
	for _, r := range rows {
		line(r, false)
	}
}
