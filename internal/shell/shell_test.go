package shell

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
)

// fakeHost is a small catalog and fixed ids, no network.
type fakeHost struct{}

func (fakeHost) Catalog() []Command {
	return []Command{
		{Path: "run list", Short: "List pipeline runs", Flags: []Flag{
			{Name: "status", Usage: "active, pending, running, succeeded, failed or cancelled", Enum: ParseEnum("active, pending, running, succeeded, failed or cancelled")},
			{Name: "limit", Usage: "maximum number of items"},
			{Name: "mine", Bool: true},
			{Name: "profile", Shorthand: "p", Global: true},
			{Name: "output", Shorthand: "o", Global: true},
			{Name: "json", Bool: true, Global: true},
		}},
		{Path: "run get", Short: "Show a run", Args: []Arg{{Name: "run-id"}}, Flags: []Flag{{Name: "profile", Global: true}}},
		{Path: "run logs", Short: "Show a run's log lines", Args: []Arg{{Name: "run-id"}}, Flags: []Flag{{Name: "level", Usage: "only INFO, WARN or ERROR", Enum: ParseEnum("only INFO, WARN or ERROR")}}},
		{Path: "pair list", Short: "List match pairs", Flags: []Flag{{Name: "run"}, {Name: "entity"}, {Name: "category", Enum: []string{"possible", "auto"}}}},
		{Path: "doctor", Short: "Check that icore can reach iCORE"},
		{Path: "mcp install", Short: "Add the MCP server to a client", Args: []Arg{{Name: "client", Enum: []string{"claude-code", "codex"}}}},
	}
}
func (fakeHost) Header(int, bool) string { return "" }
func (fakeHost) State(p string) State {
	return State{Profile: p, SignedIn: "keychain", App: "icore.example"}
}
func (fakeHost) Profiles() []string { return []string{"default", "staging"} }
func (fakeHost) Suggestions(context.Context, string) (map[string][]Item, error) {
	return nil, nil
}
func (fakeHost) RunStatus(context.Context, string, string) (string, bool, error) {
	return "succeeded", true, nil
}
func (fakeHost) LatestRun(context.Context, string) (Item, error) { return Item{}, nil }

var runA = "796b1ab4-2f95-48cb-ac00-493216a9600b"

func newTestModel(t *testing.T) *model {
	t.Helper()
	m := newModel(Options{Host: fakeHost{}, Executable: "icore", Stdout: io.Discard, Width: 100,
		HistoryPath: filepath.Join(t.TempDir(), "history")})
	m.comp.ids["run"] = []Item{{Value: runA, Label: "796b1ab4  succeeded", Detail: "HCP · 2h ago"}}
	m.comp.ids["entity"] = []Item{{Value: "92237bcf-8fb9-5212-89f5-3badea5cd258", Label: "HCP Provider"}}
	return m
}

func typeText(m *model, s string) {
	for _, r := range s {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func press(m *model, k tea.KeyType) tea.Cmd {
	_, cmd := m.Update(tea.KeyMsg{Type: k})
	return cmd
}

func TestSplit(t *testing.T) {
	cases := map[string][]string{
		`run list --status failed`:           {"run", "list", "--status", "failed"},
		`pair resolve a --notes "two words"`: {"pair", "resolve", "a", "--notes", "two words"},
		`x 'single "kept"'`:                  {"x", `single "kept"`},
		`a\ b c`:                             {"a b", "c"},
		`  spaced   out  `:                   {"spaced", "out"},
		`--notes "say \"hi\""`:               {"--notes", `say "hi"`},
	}
	for line, want := range cases {
		toks, err := split(line)
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		var got []string
		for _, tk := range toks {
			got = append(got, tk.Text)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %q want %q", line, got, want)
		}
		// quote(split) round-trips.
		var joined []string
		for _, w := range want {
			joined = append(joined, quote(w))
		}
		again, _ := split(strings.Join(joined, " "))
		if len(again) != len(want) {
			t.Errorf("%q does not round-trip", line)
		}
	}
	if _, err := split(`run "open`); err == nil {
		t.Error("an open quote is an error")
	}
}

func TestParseEnum(t *testing.T) {
	cases := map[string][]string{
		"possible, auto, no_match or all":                                  {"possible", "auto", "no_match", "all"},
		"output format: table, json, yaml or jsonl (env ICORE_OUTPUT)":     {"table", "json", "yaml", "jsonl"},
		"only INFO, WARN or ERROR":                                         {"INFO", "WARN", "ERROR"},
		"asc or desc":                                                      {"asc", "desc"},
		"confirmed, rejected, merged, split, deferred, skipped (required)": {"confirmed", "rejected", "merged", "split", "deferred", "skipped"},
		"where to install: claude, agents (default: every agent found)":    {"claude", "agents"},
		"sort field (e.g. confidence, matchedAt)":                          nil,
		"maximum number of items to return":                                nil,
		"spot_check or audit draws only":                                   nil,
	}
	for usage, want := range cases {
		if got := ParseEnum(usage); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %q want %q", usage, got, want)
		}
	}
}

func TestBuildArgsFillsPinsVisibly(t *testing.T) {
	cat := newCatalog(fakeHost{}.Catalog())
	ctx := Context{Profile: "staging", Output: "json", Pins: map[string]Item{"run": {Value: runA}, "entity": {Value: "e1"}}}

	p := buildArgs(cat, []string{"/run", "logs"}, ctx)
	if want := []string{"run", "logs", runA, "--profile", "staging", "--output", "json"}; !reflect.DeepEqual(p.Args, want) {
		t.Errorf("positional pin: %q", p.Args)
	}
	if want := []string{runA, "--profile", "staging", "--output", "json"}; !reflect.DeepEqual(p.Added, want) {
		t.Errorf("added: %q", p.Added)
	}

	p = buildArgs(cat, []string{"icore", "pair", "list", "--category", "possible"}, ctx)
	if !contains(p.Args, "--run") || !contains(p.Args, "--entity") {
		t.Errorf("flag pins: %q", p.Args)
	}

	// What the line says always wins over the session.
	p = buildArgs(cat, []string{"run", "logs", "other", "-p", "prod", "--json"}, ctx)
	if want := []string{"run", "logs", "other", "-p", "prod", "--json"}; !reflect.DeepEqual(p.Args, want) {
		t.Errorf("explicit values were overridden: %q", p.Args)
	}
	p = buildArgs(cat, []string{"pair", "list", "--run=x"}, ctx)
	if strings.Count(strings.Join(p.Args, " "), "--run") != 1 {
		t.Errorf("--run=x got a second --run: %q", p.Args)
	}
}

func TestCompletion(t *testing.T) {
	m := newTestModel(t)
	c := m.comp
	labels := func(mm menu) []string {
		var out []string
		for _, it := range mm.Items {
			out = append(out, it.Value)
		}
		return out
	}

	if got := labels(c.complete("/", 1)); len(got) < len(builtins)+5 || got[0] != "/help" {
		t.Errorf("slash lists the session's and icore's commands: %q", got)
	}
	if got := labels(c.complete("/run l", 6)); !reflect.DeepEqual(got, []string{"list", "logs"}) {
		t.Errorf("/run l -> %q", got)
	}
	if got := labels(c.complete("run ", 4)); !reflect.DeepEqual(got, []string{"get", "list", "logs"}) {
		t.Errorf("run <next word> -> %q", got)
	}
	if got := labels(c.complete("run list --status ", 18)); len(got) != 6 || got[0] != "active" {
		t.Errorf("enum values -> %q", got)
	}
	if got := labels(c.complete("run list --st", 13)); len(got) == 0 || got[0] != "--status" {
		t.Errorf("flags -> %q", got)
	}
	if got := labels(c.complete("run logs ", 9)); !reflect.DeepEqual(got, []string{runA}) {
		t.Errorf("<run-id> -> %q", got)
	}
	if got := labels(c.complete("run logs 796", 12)); !reflect.DeepEqual(got, []string{runA}) {
		t.Errorf("id prefix -> %q", got)
	}
	if got := labels(c.complete("pair list --entity @hcp", 23)); len(got) == 0 || !strings.HasPrefix(got[0], "92237bcf") {
		t.Errorf("@ mention -> %q", got)
	}
	if got := labels(c.complete("mcp install ", 12)); !reflect.DeepEqual(got, []string{"claude-code", "codex"}) {
		t.Errorf("client enum -> %q", got)
	}
	if got := labels(c.complete("/use ", 5)); !reflect.DeepEqual(got, []string{"run", "connector", "entity"}) {
		t.Errorf("/use kinds -> %q", got)
	}
	if got := labels(c.complete("/profile st", 11)); !reflect.DeepEqual(got, []string{"staging"}) {
		t.Errorf("/profile -> %q", got)
	}
}

func TestKeys(t *testing.T) {
	m := newTestModel(t)

	// "/" opens the menu, typing filters it, Tab takes the choice and shows what is next.
	typeText(m, "/run")
	if !m.menuOpen || m.menu.Items[0].Value != "/run get" {
		t.Fatalf("menu after /run: open=%v %v", m.menuOpen, m.menu.Items)
	}
	press(m, tea.KeyDown)
	press(m, tea.KeyTab)
	if got := m.in.Value(); got != "/run list " {
		t.Fatalf("after Tab: %q", got)
	}

	// Enter on a menu choice that needs nothing more runs it straight away.
	m.setLine("")
	typeText(m, "/doc")
	if cmd := press(m, tea.KeyEnter); cmd == nil || !m.running {
		t.Fatalf("Enter on /doctor did not run it (running=%v)", m.running)
	}
	m.Update(execDoneMsg{run: &childRun{plan: plan{}}})
	if m.running || m.in.Value() != "" {
		t.Fatalf("after the command: running=%v line=%q", m.running, m.in.Value())
	}

	// ↑ brings it back; ↓ returns to what was being typed.
	typeText(m, "draft")
	press(m, tea.KeyUp)
	if m.in.Value() != "/doctor" {
		t.Errorf("↑ -> %q", m.in.Value())
	}
	press(m, tea.KeyDown)
	if m.in.Value() != "draft" {
		t.Errorf("↓ -> %q", m.in.Value())
	}

	// → takes the greyed-out rest of the top suggestion.
	m.setLine("")
	typeText(m, "run li")
	if g := m.ghost(); g != "st" {
		t.Errorf("ghost: %q", g)
	}
	press(m, tea.KeyRight)
	if m.in.Value() != "run list" {
		t.Errorf("→ -> %q", m.in.Value())
	}

	// Ctrl-C: close the menu, then clear the line, then ask, then leave.
	m.setLine("")
	typeText(m, "/")
	press(m, tea.KeyCtrlC)
	if m.menuOpen {
		t.Error("Ctrl-C did not close the menu")
	}
	press(m, tea.KeyCtrlC)
	if m.in.Value() != "" {
		t.Error("Ctrl-C did not clear the line")
	}
	press(m, tea.KeyCtrlC)
	if m.quitting || m.notice == "" {
		t.Error("first Ctrl-C at an empty prompt must only warn")
	}
	if press(m, tea.KeyCtrlC); !m.quitting {
		t.Error("second Ctrl-C did not leave")
	}
}

func TestSessionCommands(t *testing.T) {
	m := newTestModel(t)
	run := func(line string) {
		m.setLine(line)
		m.execute()
	}
	run("/use run " + runA)
	if m.ctx.Pins["run"].Value != runA {
		t.Fatal("/use run did not pin")
	}
	run(`/use run "has space"`)
	run("/use run ../x")
	if m.ctx.Pins["run"].Value != runA || !m.noticeBad {
		t.Error("a bad id must be refused")
	}
	run("/output json")
	if m.ctx.Output != "json" {
		t.Error("/output")
	}
	run("/profile nope")
	if m.ctx.Profile != "" || !m.noticeBad {
		t.Error("/profile accepted an unknown profile")
	}
	run("/profile staging")
	if m.ctx.Profile != "staging" || len(m.ctx.Pins) != 0 {
		t.Error("/profile must switch and clear pins")
	}
	run("not-a-command here")
	if m.running || !m.noticeBad {
		t.Error("an unknown command must be caught before running anything")
	}
	run("icore")
	if m.running {
		t.Error("icore inside the session must not start another session")
	}
	m.Update(watchDoneMsg{id: runA, status: "succeeded"})
	run("/exit")
	if !m.quitting {
		t.Error("/exit")
	}
}

func TestHistoryNeverKeepsSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h")
	for _, line := range []string{"run list", "config set client_secret abc", "auth login --with-token", "x dapi0123456789abcdef", "pair list"} {
		if err := appendHistory(path, line); err != nil {
			t.Fatal(err)
		}
	}
	if got := loadHistory(path); !reflect.DeepEqual(got, []string{"run list", "pair list"}) {
		t.Errorf("history: %q", got)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
			t.Errorf("history file mode %v", fi.Mode().Perm())
		}
	}
}

func TestViewFitsTheTerminal(t *testing.T) {
	m := newTestModel(t)
	for _, w := range []int{40, 80, 140} {
		m.resize(w)
		for _, line := range []string{"", "/", "run list --status ", "?"} {
			m.setLine("")
			m.showKeys = false
			if line == "?" {
				press(m, tea.KeyRunes)
				m.showKeys = true
			} else {
				typeText(m, line)
			}
			for _, l := range strings.Split(m.View(), "\n") {
				if lw := visibleWidth(l); lw > w {
					t.Errorf("width %d, line %q is %d wide", w, line, lw)
				}
			}
		}
	}
}

func visibleWidth(s string) int {
	var b strings.Builder
	esc := false
	for _, r := range s {
		switch {
		case r == 0x1b:
			esc = true
		case esc && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'):
			esc = false
		case !esc:
			b.WriteRune(r)
		}
	}
	return len([]rune(b.String()))
}

// TestDataFromICOREIsDrawnSafely: a name carrying escape sequences or bidi overrides
// can't reach the terminal, and an id that is not a plain id is dropped.
func TestDataFromICOREIsDrawnSafely(t *testing.T) {
	m := newTestModel(t)
	m.Update(idsMsg{ids: map[string][]Item{"connector": {
		{Value: "c1", Label: "CRM\x1b[2J\x1b]0;owned\x07", Detail: "sql\u202eevil\u009b31m\xff"},
		{Value: "bad id\x1b[A", Label: "x"},
	}}})
	got := m.comp.ids["connector"]
	if len(got) != 1 {
		t.Fatalf("items: %q", got)
	}
	for _, s := range []string{got[0].Label, got[0].Detail} {
		if strings.ContainsAny(s, "\x1b\x07\u202e\u009b") || !utf8.ValidString(s) {
			t.Errorf("control characters survived: %q", s)
		}
	}
}
