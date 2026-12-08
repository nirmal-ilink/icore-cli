package cli

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nirmal-ilink/icore-cli/internal/banner"
)

var sgrPattern = regexp.MustCompile("\x1b" + `\[[0-9;]*m`)

func visible(s string) int { return utf8.RuneCountInString(sgrPattern.ReplaceAllString(s, "")) }

// TestWelcomeLayout: in every state, with every tip and both colour modes, each line of
// the box is exactly the box's width, and the screen fits an 80-column terminal.
func TestWelcomeLayout(t *testing.T) {
	states := []welcomeInfo{
		{Version: "0.6.1"},
		{Version: "0.6.1", Profile: "default"},
		{Version: "0.6.1", Profile: "default", App: "icore-1.0.azure.databricksapps.com"},
		{Version: "0.6.1", Profile: "default", App: "icore-1.0.azure.databricksapps.com", SignedIn: "keychain"},
		{Version: "0.6.1", Profile: "production-emea", App: "x", SignedIn: "environment"},
		{Version: "0.10.12-rc.3", Profile: "p", App: "x", SignedIn: "file"},
	}
	// The same screens as the session's header, whose "Start here" teaches its keys.
	for _, st := range append([]welcomeInfo(nil), states...) {
		st.Shell = true
		states = append(states, st)
	}
	for _, mode := range []banner.Mode{banner.TrueColor, banner.Color256} {
		for _, st := range states {
			for _, tip := range welcomeTips {
				st.Tip = tip
				lines := renderWelcome(st, 80, welcomeStyle{color: true, mode: mode})
				box := lines
				if !st.Shell {
					box = lines[:len(lines)-1] // the last line is the hint under the box
				}
				for i, l := range box {
					if w := visible(l); w != 74 {
						t.Fatalf("%+v line %d is %d wide, want 74:\n%s", st, i, w, sgrPattern.ReplaceAllString(l, ""))
					}
				}
				if w := visible(lines[len(lines)-1]); w > 80 {
					t.Errorf("hint line is %d wide", w)
				}
				if len(lines) > 30 {
					t.Errorf("%d lines tall", len(lines))
				}
			}
		}
	}
}

// TestWelcomeFallbacks: a narrow terminal or no colour gets the text-only screen, with no
// escape codes when colour is off and nothing wider than the terminal.
func TestWelcomeFallbacks(t *testing.T) {
	info := welcomeInfo{Version: "0.6.1", Profile: "default", App: "x", SignedIn: "keychain", Tip: welcomeTips[0]}
	plain := renderWelcome(info, 120, welcomeStyle{color: false})
	joined := strings.Join(plain, "\n")
	if strings.Contains(joined, "\x1b") || strings.ContainsAny(joined, "\u2580\u2584\u2588\u2502") {
		t.Errorf("colour off still draws art or escapes:\n%s", joined)
	}
	for _, want := range []string{"iCORE", "icore 0.6.1", "profile default", "signed in", "icore run list", "icore --help"} {
		if !strings.Contains(joined, want) {
			t.Errorf("text-only screen lacks %q", want)
		}
	}
	narrow := renderWelcome(info, 60, welcomeStyle{color: true, mode: banner.TrueColor})
	for _, l := range narrow {
		if visible(l) > 60 {
			t.Errorf("line wider than a 60-column terminal: %q", l)
		}
	}
}

// TestBareIcoreOutsideATerminalPrintsHelp: scripts and pipes see the help, never art.
func TestBareIcoreOutsideATerminalPrintsHelp(t *testing.T) {
	code, out, _ := run(t)
	if code != 0 || !strings.Contains(out, "Usage:") || strings.Contains(out, "\u2580") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestMarkAndWordmark(t *testing.T) {
	m := banner.Mark()
	if m.W != 18 || len(m.Lines(banner.TrueColor)) != 11 {
		t.Errorf("mark %dx%d", m.W, m.H)
	}
	w := banner.Wordmark("iCORE", 2)
	if lines := w.Lines(banner.Color256); len(lines) != 6 || !strings.Contains(lines[0], "38;5;") {
		t.Errorf("wordmark: %d lines", len(lines))
	}
}
