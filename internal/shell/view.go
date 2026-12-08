package shell

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// styles holds the session's look: iCORE red for what you act on, quiet greys for
// everything around it, green for done, and nothing at all when colour is off.
type styles struct {
	color  bool
	r      *lipgloss.Renderer
	brand  lipgloss.Style
	strong lipgloss.Style
	dim    lipgloss.Style
	faint  lipgloss.Style
	ok     lipgloss.Style
	bad    lipgloss.Style
	border lipgloss.Color
	sel    lipgloss.Style
}

func newStyles(o Options) styles {
	r := lipgloss.NewRenderer(o.Stdout)
	if !o.Color {
		r.SetColorProfile(termenv.Ascii)
	}
	s := styles{color: o.Color, r: r, border: lipgloss.Color("#545860")}
	s.brand = r.NewStyle().Foreground(lipgloss.Color("#EC4862")).Bold(true)
	s.strong = r.NewStyle().Bold(true)
	s.dim = r.NewStyle().Foreground(lipgloss.Color("#8A8F98"))
	s.faint = r.NewStyle().Foreground(lipgloss.Color("#5C6068"))
	s.ok = r.NewStyle().Foreground(lipgloss.Color("#4ABE78"))
	s.bad = r.NewStyle().Foreground(lipgloss.Color("#F0706E"))
	s.sel = r.NewStyle().Foreground(lipgloss.Color("#EC4862")).Bold(true)
	return s
}

const menuRows = 8

func (m *model) View() string {
	if m.running || m.quitting {
		return ""
	}
	w := m.width
	var b strings.Builder

	if m.notice != "" {
		style := m.st.dim
		if m.noticeBad {
			style = m.st.bad
		}
		b.WriteString("  " + style.Render(truncate(m.notice, w-4)) + "\n")
	}

	// The prompt.
	line := m.st.brand.Render("❯") + " " + m.in.View()
	if ghost := m.ghost(); ghost != "" {
		line += m.st.faint.Render(ghost)
	}
	box := m.st.r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.st.border).
		Padding(0, 1).
		Width(w - 2)
	b.WriteString(box.Render(line) + "\n")

	switch {
	case m.menuOpen:
		b.WriteString(m.menuView(w))
	case m.showKeys:
		b.WriteString(m.st.keysView(w))
	}
	b.WriteString(m.statusView(w))
	return b.String()
}

func (m *model) menuView(w int) string {
	items := m.menu.Items
	start := 0
	if m.sel >= menuRows {
		start = m.sel - menuRows + 1
	}
	end := min(len(items), start+menuRows)
	labelW := 0
	for _, it := range items[start:end] {
		labelW = max(labelW, lipgloss.Width(it.Label))
	}
	labelW = min(labelW, max(14, w/2-4))
	var b strings.Builder
	for i := start; i < end; i++ {
		it := items[i]
		label := truncate(it.Label, labelW)
		pad := strings.Repeat(" ", labelW-lipgloss.Width(label))
		detail := truncate(it.Detail, w-labelW-9)
		if i == m.sel {
			b.WriteString("  " + m.st.sel.Render("› "+label) + pad + "  " + m.st.dim.Render(detail) + "\n")
		} else {
			b.WriteString("    " + label + pad + "  " + m.st.faint.Render(detail) + "\n")
		}
	}
	hint := m.menu.Title
	if more := len(items) - end; more > 0 {
		hint += fmt.Sprintf(" · %d more", more)
	}
	if m.histMode {
		hint += " · Enter runs it · Esc closes"
	} else {
		hint += " · ↑↓ choose · Tab insert · Enter run · Esc close"
	}
	b.WriteString("  " + m.st.faint.Render(truncate(hint, w-4)) + "\n")
	return b.String()
}

func (m *model) statusView(w int) string {
	var left []string
	if m.state.SignedIn != "" {
		left = append(left, m.st.ok.Render("●")+" "+m.st.dim.Render(orDefault(m.state.Profile)))
	} else {
		left = append(left, m.st.faint.Render("○")+" "+m.st.dim.Render(orDefault(m.state.Profile)+" · not signed in"))
	}
	if m.state.App != "" {
		left = append(left, m.st.faint.Render(m.state.App))
	}
	var right []string
	for _, kind := range []string{"run", "connector", "entity"} {
		if pin, ok := m.ctx.Pins[kind]; ok {
			right = append(right, m.st.dim.Render(kind+" ")+m.st.strong.Render(shortID(pin.Value)))
		}
	}
	if m.ctx.Output != "" {
		right = append(right, m.st.dim.Render("-o "+m.ctx.Output))
	}
	if n := len(m.watches); n > 0 {
		right = append(right, m.st.dim.Render(fmt.Sprintf("watching %d", n)))
	}
	if len(right) == 0 && m.in.Value() == "" && !m.menuOpen && !m.showKeys {
		right = append(right, m.st.faint.Render("/ commands · ? shortcuts"))
	}
	l := "  " + strings.Join(left, m.st.faint.Render(" · "))
	r := strings.Join(right, m.st.faint.Render(" · ")) + "  "
	gap := w - lipgloss.Width(l) - lipgloss.Width(r)
	if gap < 2 {
		// Too narrow for both: the context wins, it changes what commands do.
		if lipgloss.Width(r) < w {
			return strings.Repeat(" ", max(0, w-lipgloss.Width(r))) + r
		}
		return l
	}
	return l + strings.Repeat(" ", gap) + r
}

var shortcuts = [][2]string{
	{"/", "every command, filtered as you type"},
	{"Tab", "complete a command, flag, value or id"},
	{"@", "mention a run, connector or entity"},
	{"→", "take the greyed-out suggestion"},
	{"↑ ↓", "earlier commands (or move in the menu)"},
	{"Ctrl-R", "search everything you ran"},
	{"Esc", "close the menu, then clear the line"},
	{"Ctrl-L", "clear the screen"},
	{"Ctrl-C", "stop a command; twice to leave"},
	{"Ctrl-D", "leave (at an empty prompt)"},
}

func (s styles) keysView(w int) string {
	var b strings.Builder
	half := (len(shortcuts) + 1) / 2
	colW := (w - 4) / 2
	for i := 0; i < half; i++ {
		row := "  " + s.cell(shortcuts[i], colW)
		if j := i + half; j < len(shortcuts) && w >= 90 {
			row += s.cell(shortcuts[j], colW)
		}
		b.WriteString(row + "\n")
	}
	if w < 90 {
		for i := half; i < len(shortcuts); i++ {
			b.WriteString("  " + s.cell(shortcuts[i], colW) + "\n")
		}
	}
	b.WriteString("  " + s.faint.Render(truncate("Session commands: /use /unpin /watch /profile /output /context /history /refresh /clear /exit", w-4)) + "\n")
	return b.String()
}

func (s styles) cell(sc [2]string, w int) string {
	key := fmt.Sprintf("%-8s", sc[0])
	text := truncate(sc[1], w-10)
	return s.strong.Render(key) + " " + s.dim.Render(text) + strings.Repeat(" ", max(0, w-9-lipgloss.Width(text)))
}

// echo is the command line as it goes into the transcript, with what the session
// added from its context in grey so nothing happens behind your back.
func (s styles) echo(p plan) string {
	typed := p.Args[:len(p.Args)-len(p.Added)]
	parts := []string{s.brand.Render("❯") + " " + s.strong.Render("icore "+joinArgs(typed))}
	if len(p.Added) > 0 {
		parts = append(parts, s.dim.Render(joinArgs(p.Added)))
	}
	return strings.Join(parts, " ")
}

func joinArgs(args []string) string {
	q := make([]string, len(args))
	for i, a := range args {
		q[i] = quote(a)
	}
	return strings.Join(q, " ")
}

// footer closes a command in the transcript: how it ended and how long it took.
func (s styles) footer(code int, took time.Duration, names map[int]string) string {
	t := formatDuration(took)
	if code == 0 {
		return "  " + s.ok.Render("✓") + " " + s.faint.Render(t)
	}
	what := names[code]
	if what == "" {
		what = "error"
	}
	return "  " + s.bad.Render("✗") + " " + s.dim.Render(fmt.Sprintf("exit %d · %s · %s", code, what, t))
}

func (s styles) watchLine(id, status string, took time.Duration) string {
	mark := s.ok.Render("●")
	switch status {
	case "succeeded":
	case "":
		return "  " + s.faint.Render("○") + " " + s.dim.Render("Stopped watching run "+shortID(id)+".")
	default:
		mark = s.bad.Render("●")
	}
	return "  " + mark + " " + s.strong.Render("Run "+shortID(id)+" "+status) + s.dim.Render(" · watched for "+formatDuration(took)+" · run get "+shortID(id))
}

func (s styles) helpText() string {
	lines := []string{
		"",
		s.strong.Render("  The icore session"),
		s.dim.Render("  Type any icore command, with or without a leading / or icore. It runs exactly as it"),
		s.dim.Render("  would on its own: your tables, colours, confirmations and Ctrl-C all behave the same."),
		"",
		"  " + s.strong.Render("/use run <id>") + s.dim.Render("   pin a run; commands that take a run (logs, wait, pair list…) get it"),
		"  " + s.strong.Render("/watch") + s.dim.Render("          tell me when the pinned run finishes, while I carry on"),
		"  " + s.strong.Render("@") + s.dim.Render("               mention any run, connector or entity by name or id"),
		"  " + s.strong.Render("/profile, /output") + s.dim.Render("  switch profile or output format for the session"),
		"",
		s.dim.Render("  Press ? at an empty prompt for every shortcut."),
		"",
	}
	return strings.Join(lines, "\n")
}

func (s styles) historyText(history []string, n int) string {
	if len(history) == 0 {
		return s.dim.Render("  No history yet.")
	}
	start := max(0, len(history)-n)
	var b strings.Builder
	for i := start; i < len(history); i++ {
		fmt.Fprintf(&b, "  %s  %s\n", s.faint.Render(fmt.Sprintf("%4d", i+1)), history[i])
	}
	b.WriteString(s.faint.Render("  Ctrl-R searches all of it."))
	return b.String()
}

func (s styles) contextText(ctx Context, st State, watches map[string]context.CancelFunc) string {
	row := func(k, v string) string { return "  " + s.dim.Render(fmt.Sprintf("%-10s", k)) + v }
	signed := s.faint.Render("not signed in")
	if st.SignedIn != "" {
		signed = s.ok.Render("●") + " signed in · " + st.SignedIn
	}
	lines := []string{"", row("profile", orDefault(st.Profile)+"  "+signed)}
	if st.App != "" {
		lines = append(lines, row("app", st.App))
	}
	lines = append(lines, row("output", orDefaultTo(ctx.Output, "table")))
	kinds := []string{"run", "connector", "entity"}
	for _, k := range kinds {
		v := s.faint.Render("–")
		if pin, ok := ctx.Pins[k]; ok {
			v = pin.Value
			if pin.Detail != "" {
				v += s.dim.Render("  " + pin.Detail)
			}
		}
		lines = append(lines, row(k, v))
	}
	if len(watches) > 0 {
		ids := make([]string, 0, len(watches))
		for id := range watches {
			ids = append(ids, shortID(id))
		}
		sort.Strings(ids)
		lines = append(lines, row("watching", strings.Join(ids, ", ")))
	}
	return strings.Join(append(lines, ""), "\n")
}

func formatDuration(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Hour:
		return fmt.Sprintf("%dm %ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
}

// truncate cuts plain text to w display columns, ending with an ellipsis.
func truncate(s string, w int) string {
	if w <= 1 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+1 > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}
