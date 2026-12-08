package cli

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/nirmal-ilink/icore-cli/internal/banner"
	"github.com/nirmal-ilink/icore-cli/internal/buildinfo"
	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
)

// The welcome screen: what bare `icore` shows on a terminal. The iCORE mark and wordmark
// in pixel art, what this is, the profile and sign-in state, where to start, and a tip.
// It reads only local state (config, credential store), so it is instant and offline.
// Anywhere else (a pipe, --json, a script) bare `icore` prints the help as before.

type welcomeInfo struct {
	Version  string
	Profile  string
	App      string // app host, "" when not configured
	SignedIn string // "", "keychain", "file" or "environment"
	Tip      [2]string
	// Shell is set when the screen opens an interactive session: "Start here" then
	// teaches the session's keys, and the line under the box is the session's.
	Shell bool
}

type welcomeStyle struct {
	color bool
	mode  banner.Mode
}

func (s welcomeStyle) paint(code, text string) string {
	if !s.color || text == "" {
		return text
	}
	return code + text + "\033[0m"
}

func (s welcomeStyle) rgb(r, g, b uint8, text string) string {
	if !s.color || text == "" {
		return text
	}
	if s.mode == banner.Color256 {
		return fmt.Sprintf("\033[38;5;%dm%s\033[0m", banner.To256(banner.RGB{R: r, G: g, B: b}), text)
	}
	return fmt.Sprintf("\033[38;2;%d;%d;%dm%s\033[0m", r, g, b, text)
}

func (s welcomeStyle) dim(t string) string    { return s.rgb(138, 143, 152, t) }
func (s welcomeStyle) border(t string) string { return s.rgb(84, 88, 96, t) }
func (s welcomeStyle) accent(t string) string { return s.paint("\033[1m", s.rgb(236, 72, 98, t)) }
func (s welcomeStyle) strong(t string) string { return s.paint("\033[1m", t) }

// status colours the leading dot of a sign-in state: green when signed in.
func (s welcomeStyle) status(t string) string {
	dot, rest, ok := strings.Cut(t, " ")
	if !ok {
		return s.dim(t)
	}
	if dot == "●" {
		return s.rgb(74, 190, 120, dot) + " " + s.dim(rest)
	}
	return s.dim(t)
}

var welcomeTips = [][2]string{
	{"Scripts and agents", "Add --json to any command for output with a stable schema."},
	{"Look before you write", "Every write takes --dry-run and shows the exact request."},
	{"When something is off", "icore doctor checks config, network, clock and sign-in."},
	{"Exit codes mean something", "3 sign-in, 4 not found, 5 conflict. See icore help exit-codes."},
	{"Agents, safely", "icore mcp install claude-code adds read-only iCORE tools."},
	{"Follow a run", "icore run wait <id> exits 0 only if the run succeeded."},
}

// welcomeState gathers what the screen shows from local state only.
func (a *App) welcomeState() welcomeInfo {
	info := welcomeInfo{Version: buildinfo.Version, Tip: welcomeTips[time.Now().YearDay()%len(welcomeTips)]}
	r, _, _, err := a.Config()
	if err != nil {
		return info
	}
	info.Profile = r.ProfileName
	if u, err := url.Parse(r.Profile.AppURL); err == nil && u.Host != "" {
		info.App = u.Hostname()
	}
	if env := auth.EnvFromOS(); env.Token != "" || env.ClientID != "" {
		info.SignedIn = "environment"
		return info
	}
	if info.App == "" {
		return info
	}
	if store, err := auth.OpenStore(func(string) {}); err == nil {
		if _, err := store.Get(r.ProfileName); err == nil {
			info.SignedIn = store.Name()
		}
	}
	return info
}

// renderWelcome lays the screen out for a terminal width columns wide.
func renderWelcome(info welcomeInfo, width int, st welcomeStyle) []string {
	const inner = 72 // the box's inside width at full size
	if width < inner+2 || !st.color {
		return renderWelcomeCompact(info, width, st)
	}
	var lines []string
	pad := func(s string, visible int) string {
		if visible < inner {
			s += strings.Repeat(" ", inner-visible)
		}
		return st.border("│") + s + st.border("│")
	}
	title := " icore " + info.Version + " "
	lines = append(lines, st.border("╭─")+st.dim(title)+st.border(strings.Repeat("─", inner-1-runeLen(title))+"╮"))
	lines = append(lines, pad("", 0))

	// Art: the mark, then the wordmark centred against it.
	mark := banner.Mark().Lines(st.mode)
	word := banner.Wordmark("iCORE", 2).Lines(st.mode)
	markW, wordW := banner.Mark().W, banner.Wordmark("iCORE", 2).W
	off := (len(mark) - len(word)) / 2
	for i, m := range mark {
		s, vis := "   "+m, 3+markW
		if k := i - off; k >= 0 && k < len(word) {
			s += "     " + word[k]
			vis += 5 + wordW
		}
		lines = append(lines, pad(s, vis))
	}
	lines = append(lines, pad("", 0))

	// What it is, and where you are.
	left1, left2 := "Entity resolution, from your terminal.", "Pipelines, match review, golden records."
	right1, right2 := profileLines(info)
	two := func(l, r, ls, rs string) string {
		gap := inner - 6 - runeLen(l) - runeLen(r)
		if gap < 2 {
			gap = 2
		}
		return pad("   "+ls+strings.Repeat(" ", gap)+rs+"   ", 6+runeLen(l)+gap+runeLen(r))
	}
	lines = append(lines, two(left1, right1, st.strong(left1), st.strong(right1)))
	lines = append(lines, two(left2, right2, st.dim(left2), st.status(right2)))
	lines = append(lines, pad("", 0))

	// Where to start, and a tip.
	cmds := startCommands(info)
	const col = 42 // where the right-hand column starts
	tip := wrapText(info.Tip[1], inner-col-3)
	rows := len(cmds)
	if len(tip)+1 > rows {
		rows = len(tip) + 1
	}
	for i := -1; i < rows; i++ {
		var l, ls string
		switch {
		case i == -1:
			l, ls = "Start here", st.accent("Start here")
		case i < len(cmds):
			l = fmt.Sprintf("%-19s %s", cmds[i][0], cmds[i][1])
			ls = fmt.Sprintf("%s %s", padRight(cmds[i][0], 19), st.dim(cmds[i][1]))
		}
		var r, rs string
		switch {
		case i == -1:
			r, rs = "A tip", st.accent("A tip")
		case i == 0:
			r, rs = info.Tip[0], st.strong(info.Tip[0])
		case i-1 < len(tip):
			r, rs = tip[i-1], st.dim(tip[i-1])
		}
		gap := col - 3 - runeLen(l)
		if gap < 2 {
			gap = 2
		}
		lines = append(lines, pad("   "+ls+strings.Repeat(" ", gap)+rs, 3+runeLen(l)+gap+runeLen(r)))
	}
	lines = append(lines, pad("", 0))
	lines = append(lines, st.border("╰"+strings.Repeat("─", inner)+"╯"))
	if info.Shell {
		return lines
	}
	lines = append(lines, "  "+st.strong("icore --help")+st.dim("  every command")+st.dim("   ·   ")+
		st.strong("icore doctor")+st.dim("  check your setup"))
	return lines
}

// renderWelcomeCompact is the text-only screen for narrow terminals and no colour.
func renderWelcomeCompact(info welcomeInfo, width int, st welcomeStyle) []string {
	r1, r2 := profileLines(info)
	lines := []string{
		st.accent("iCORE") + st.dim("  icore "+info.Version),
		st.strong("Entity resolution, from your terminal."),
		"",
		r1 + "  " + st.status(r2),
		"",
		st.accent("Start here"),
	}
	for _, c := range startCommands(info) {
		lines = append(lines, "  "+padRight(c[0], 20)+" "+st.dim(c[1]))
	}
	lines = append(lines, "", st.dim("icore --help for every command"))
	return lines
}

func profileLines(info welcomeInfo) (string, string) {
	if info.Profile == "" {
		return "no profile yet", "run icore init"
	}
	first := "profile " + info.Profile
	switch {
	case info.App == "" && info.SignedIn != "environment":
		return first, "○ not connected"
	case info.SignedIn == "":
		return first, "○ not signed in"
	case info.SignedIn == "environment":
		return first, "● signed in · env"
	default:
		return first, "● signed in · " + info.SignedIn
	}
}

func startCommands(info welcomeInfo) [][2]string {
	if info.Shell {
		if info.App == "" && info.SignedIn != "environment" {
			return [][2]string{{"init", "connect and sign in"}, {"/", "every command"}, {"?", "every shortcut"}}
		}
		if info.SignedIn == "" {
			return [][2]string{{"auth login", "sign in"}, {"/", "every command"}, {"?", "every shortcut"}}
		}
		return [][2]string{{"/", "every command"}, {"Tab", "complete anything"}, {"@", "mention an id"}}
	}
	switch {
	case info.App == "" && info.SignedIn != "environment":
		return [][2]string{{"icore init", "connect and sign in"}, {"icore doctor", "check your setup"}, {"icore --help", "every command"}}
	case info.SignedIn == "":
		return [][2]string{{"icore auth login", "sign in"}, {"icore doctor", "check your setup"}, {"icore --help", "every command"}}
	default:
		return [][2]string{{"icore run list", "recent runs"}, {"icore review stats", "what needs review"}, {"icore mcp install", "add to an agent"}}
	}
}

func wrapText(s string, width int) []string {
	var out []string
	line := ""
	for _, w := range strings.Fields(s) {
		if line != "" && runeLen(line)+1+runeLen(w) > width {
			out = append(out, line)
			line = w
			continue
		}
		if line != "" {
			line += " "
		}
		line += w
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

func padRight(s string, n int) string {
	if k := runeLen(s); k < n {
		return s + strings.Repeat(" ", n-k)
	}
	return s
}

// colorMode picks truecolor where the terminal says it has it (COLORTERM, Windows
// Terminal, VS Code and the other modern terminals), 256 colours elsewhere.
func colorMode() banner.Mode {
	ct := strings.ToLower(os.Getenv("COLORTERM"))
	switch {
	case ct == "truecolor" || ct == "24bit",
		os.Getenv("WT_SESSION") != "",
		os.Getenv("TERM_PROGRAM") == "vscode", os.Getenv("TERM_PROGRAM") == "iTerm.app",
		os.Getenv("TERM_PROGRAM") == "WezTerm", os.Getenv("TERM_PROGRAM") == "ghostty":
		return banner.TrueColor
	}
	return banner.Color256
}

// showWelcome prints the welcome screen to w.
func (a *App) showWelcome(w io.Writer) {
	width := 80
	if f, ok := w.(*os.File); ok {
		if cols, _, err := term.GetSize(int(f.Fd())); err == nil && cols > 0 {
			width = cols
		}
	}
	st := welcomeStyle{color: a.colorOn(w), mode: colorMode()}
	for _, l := range renderWelcome(a.welcomeState(), width, st) {
		fmt.Fprintln(w, l)
	}
}
