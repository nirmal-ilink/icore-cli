package shell

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// Messages the session sends itself.
type (
	idsMsg struct {
		ids map[string][]Item
		err error
	}
	execDoneMsg struct {
		run *childRun
	}
	watchDoneMsg struct {
		id, status string
		took       time.Duration
	}
	latestRunMsg struct{ item Item }
)

// model is the session's state.
type model struct {
	o    Options
	cat  *catalog
	comp *completer
	in   textinput.Model
	st   styles

	width int

	menu     menu
	menuOpen bool
	sel      int
	histMode bool // the menu lists history (Ctrl-R)

	history []string
	histPos int // -1 when not browsing history
	draft   string

	ctx   Context
	state State

	running   bool
	quitting  bool
	quitArmed time.Time
	showKeys  bool
	notice    string
	noticeBad bool

	fetching bool
	watches  map[string]context.CancelFunc
}

func newModel(o Options) *model {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = `Type a command, or "/" for the list`
	in.Focus()
	in.CharLimit = 4000
	cat := newCatalog(o.Host.Catalog())
	history := loadHistory(o.HistoryPath)
	m := &model{
		o:       o,
		cat:     cat,
		comp:    &completer{cat: cat, ids: map[string][]Item{}, history: history},
		in:      in,
		st:      newStyles(o),
		width:   o.Width,
		history: history,
		histPos: -1,
		ctx:     Context{Profile: o.Profile, Pins: map[string]Item{}},
		watches: map[string]context.CancelFunc{},
	}
	m.state = o.Host.State(o.Profile)
	m.comp.ids["profile"] = profileItems(o.Host.Profiles())
	m.resize(o.Width)
	return m
}

func profileItems(names []string) []Item {
	items := make([]Item, len(names))
	for i, n := range names {
		items[i] = Item{Value: n, Label: n}
	}
	return items
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(textinput.Blink, m.fetch())
}

// fetch reloads the id suggestions in the background, when signed in.
func (m *model) fetch() tea.Cmd {
	if m.state.SignedIn == "" || m.fetching {
		return nil
	}
	m.fetching = true
	host, profile := m.o.Host, m.ctx.Profile
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		ids, err := host.Suggestions(ctx, profile)
		return idsMsg{ids: ids, err: err}
	}
}

func (m *model) resize(width int) {
	if width < 20 {
		width = 80
	}
	m.width = width
	m.in.Width = width - 8
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width)
		return m, nil

	case idsMsg:
		m.fetching = false
		if msg.err == nil {
			for k, v := range msg.ids {
				m.comp.ids[k] = cleanItems(v)
			}
			if m.menuOpen && !m.histMode {
				m.refreshMenu(false)
			}
		}
		return m, nil

	case execDoneMsg:
		return m, m.finished(msg.run)

	case latestRunMsg:
		if msg.item.Value != "" && validID(msg.item.Value) {
			m.ctx.Pins["run"] = cleanItems([]Item{msg.item})[0]
			m.say(fmt.Sprintf("Pinned run %s. Commands that take a run use it; /unpin run to stop.", shortID(msg.item.Value)), false)
		}
		return m, nil

	case watchDoneMsg:
		delete(m.watches, msg.id)
		line := m.st.watchLine(msg.id, msg.status, msg.took)
		return m, tea.Println(line + "\a")

	case tea.KeyMsg:
		return m.key(msg)
	}
	var cmd tea.Cmd
	m.in, cmd = m.in.Update(msg)
	return m, cmd
}

func (m *model) key(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.running {
		return m, nil
	}
	if k.Type != tea.KeyCtrlC {
		m.quitArmed = time.Time{}
	}
	switch k.Type {
	case tea.KeyCtrlC:
		switch {
		case m.menuOpen:
			m.closeMenu()
		case m.in.Value() != "":
			m.setLine("")
		case !m.quitArmed.IsZero() && time.Since(m.quitArmed) < 2*time.Second:
			return m.quit()
		default:
			m.quitArmed = time.Now()
			m.say("Press Ctrl-C again to leave", false)
		}
		return m, nil
	case tea.KeyCtrlD:
		if m.in.Value() == "" {
			return m.quit()
		}
	case tea.KeyEsc:
		switch {
		case m.showKeys:
			m.showKeys = false
		case m.menuOpen:
			m.closeMenu()
		case m.notice != "":
			m.notice = ""
		default:
			m.setLine("")
		}
		return m, nil
	case tea.KeyUp, tea.KeyCtrlP:
		if m.menuOpen {
			m.move(-1)
		} else {
			m.browse(-1)
		}
		return m, nil
	case tea.KeyDown, tea.KeyCtrlN:
		if m.menuOpen {
			m.move(1)
		} else {
			m.browse(1)
		}
		return m, nil
	case tea.KeyShiftTab:
		if m.menuOpen {
			m.move(-1)
		}
		return m, nil
	case tea.KeyTab:
		if m.menuOpen && len(m.menu.Items) > 0 {
			m.accept(m.menu.Items[m.sel])
			return m, nil
		}
		m.refreshMenu(true)
		if len(m.menu.Items) == 1 {
			m.accept(m.menu.Items[0])
		}
		return m, nil
	case tea.KeyCtrlR:
		m.histMode = true
		m.menu = menu{Items: historyItems(m.history, m.in.Value()), From: 0, To: len([]rune(m.in.Value())), Title: "History"}
		m.menuOpen, m.sel = true, 0
		return m, nil
	case tea.KeyCtrlL:
		return m, tea.ClearScreen
	case tea.KeyRight, tea.KeyEnd:
		if ghost := m.ghost(); ghost != "" && m.in.Position() == len([]rune(m.in.Value())) {
			m.setLine(m.in.Value() + ghost)
			m.refreshMenu(false)
			return m, nil
		}
	case tea.KeyEnter:
		return m.enter()
	case tea.KeyRunes:
		if k.String() == "?" && m.in.Value() == "" {
			m.showKeys = !m.showKeys
			return m, nil
		}
	}
	before := m.in.Value()
	var cmd tea.Cmd
	m.in, cmd = m.in.Update(k)
	if m.in.Value() != before {
		m.notice = ""
		m.histPos = -1
		if m.histMode {
			m.menu = menu{Items: historyItems(m.history, m.in.Value()), From: 0, To: len([]rune(m.in.Value())), Title: "History"}
			m.sel = 0
		} else {
			m.refreshMenu(false)
		}
	}
	return m, cmd
}

func (m *model) enter() (tea.Model, tea.Cmd) {
	if m.menuOpen && len(m.menu.Items) > 0 {
		it := m.menu.Items[m.sel]
		if m.histMode {
			m.setLine(it.Value)
			m.closeMenu()
			return m.execute()
		}
		_, cur := cursorToken(m.in.Value(), m.in.Position())
		if it.Value != cur.Text {
			m.accept(it)
			if !m.ready() {
				return m, nil
			}
		}
	}
	return m.execute()
}

// ready reports whether the line names something complete enough to run on Enter
// right after picking it from the menu (a command that needs no more arguments).
func (m *model) ready() bool {
	tokens, err := split(m.in.Value())
	if err != nil || len(tokens) == 0 {
		return false
	}
	first := tokens[0].Text
	if strings.HasPrefix(first, "/") {
		if b := findBuiltin(first[1:]); b != nil {
			return len(tokens) > 1 || b.Args == "" || strings.HasPrefix(b.Args, "[")
		}
	}
	words := make([]string, len(tokens))
	for i, t := range tokens {
		words[i] = t.Text
	}
	norm := normalize(words)
	cmd, n := m.cat.resolve(norm)
	if cmd == nil || n != len(norm) {
		return false
	}
	if len(cmd.Args) == 0 {
		return true
	}
	_, pinned := m.ctx.Pins[valueKind(cmd.Args[0].Name)]
	return pinned && len(cmd.Args) == 1
}

// accept puts a menu item into the line in place of the word being completed.
func (m *model) accept(it Item) {
	runes := []rune(m.in.Value())
	from, to := m.menu.From, m.menu.To
	if from > len(runes) {
		from = len(runes)
	}
	if to > len(runes) {
		to = len(runes)
	}
	if m.histMode {
		m.setLine(it.Value)
		m.closeMenu()
		return
	}
	insert := quote(it.Value)
	if strings.HasPrefix(it.Value, "/") {
		insert = it.Value
	}
	rest := string(runes[to:])
	if !strings.HasPrefix(rest, " ") {
		insert += " "
	}
	line := string(runes[:from]) + insert + rest
	m.in.SetValue(line)
	m.in.SetCursor(from + len([]rune(insert)))
	m.histPos = -1
	m.refreshMenu(false)
}

func (m *model) refreshMenu(explicit bool) {
	m.histMode = false
	mm := m.comp.complete(m.in.Value(), m.in.Position())
	_, cur := cursorToken(m.in.Value(), m.in.Position())
	if len(mm.Items) == 1 && mm.Items[0].Value == cur.Text && !explicit {
		mm.Items = nil
	}
	m.menu = mm
	m.sel = 0
	m.menuOpen = len(mm.Items) > 0 && (mm.Auto || explicit)
}

func (m *model) closeMenu() {
	m.menuOpen, m.histMode, m.sel = false, false, 0
}

func (m *model) move(d int) {
	n := len(m.menu.Items)
	if n == 0 {
		return
	}
	m.sel = (m.sel + d + n) % n
}

// browse walks the history with ↑ and ↓, keeping what you had typed as the newest entry.
func (m *model) browse(d int) {
	if len(m.history) == 0 {
		return
	}
	if m.histPos == -1 {
		if d > 0 {
			return
		}
		m.draft = m.in.Value()
		m.histPos = len(m.history)
	}
	m.histPos += d
	switch {
	case m.histPos < 0:
		m.histPos = 0
	case m.histPos >= len(m.history):
		m.histPos = -1
		m.setLine(m.draft)
		return
	}
	m.in.SetValue(m.history[m.histPos])
	m.in.CursorEnd()
}

func (m *model) setLine(s string) {
	m.in.SetValue(s)
	m.in.CursorEnd()
	if s == "" {
		m.closeMenu()
	}
}

// ghost is the rest of the top menu item, shown dimmed after the cursor; → takes it.
func (m *model) ghost() string {
	if !m.menuOpen || m.histMode || len(m.menu.Items) == 0 || m.in.Position() != len([]rune(m.in.Value())) {
		return ""
	}
	_, cur := cursorToken(m.in.Value(), m.in.Position())
	v := m.menu.Items[m.sel].Value
	if cur.Text == "" || !strings.HasPrefix(strings.ToLower(v), strings.ToLower(cur.Text)) {
		return ""
	}
	return v[len(cur.Text):]
}

func (m *model) say(text string, bad bool) {
	m.notice, m.noticeBad = text, bad
}

func (m *model) quit() (tea.Model, tea.Cmd) {
	m.quitting = true
	for _, cancel := range m.watches {
		cancel()
	}
	return m, tea.Quit
}

// execute runs the line: a session command, or icore in a child process.
func (m *model) execute() (tea.Model, tea.Cmd) {
	line := strings.TrimSpace(m.in.Value())
	m.closeMenu()
	m.showKeys = false
	if line == "" {
		return m, nil
	}
	tokens, err := split(line)
	if err != nil {
		m.say("That line has "+err.Error()+".", true)
		return m, nil
	}
	m.remember(line)
	m.setLine("")
	words := make([]string, len(tokens))
	for i, t := range tokens {
		words[i] = t.Text
	}
	first := words[0]
	if name, ok := strings.CutPrefix(first, "/"); ok {
		if b := findBuiltin(name); b != nil {
			return m, m.builtin(b.Name, words[1:])
		}
	} else if first == "exit" || first == "quit" || first == "clear" {
		return m, m.builtin(first, nil)
	}
	p := buildArgs(m.cat, words, m.ctx)
	if len(p.Args) == len(p.Added) {
		m.say(`You are in the icore session already. Type "/" to see the commands.`, false)
		return m, nil
	}
	if p.Cmd == nil && len(words) > 0 && !strings.HasPrefix(normalize(words)[0], "-") && !m.knownWord(normalize(words)[0]) {
		m.say(fmt.Sprintf("%q is not an icore command. Type \"/\" to see them.", normalize(words)[0]), true)
		return m, nil
	}
	run := &childRun{
		exe:   m.o.Executable,
		env:   m.o.Env,
		plan:  p,
		echo:  m.st.echo(p),
		names: exitNames,
		st:    m.st,
	}
	m.running = true
	m.notice = ""
	return m, tea.Exec(run, func(error) tea.Msg { return execDoneMsg{run: run} })
}

// knownWord is true for the first word of any icore command (groups included) and the
// words cobra understands itself.
func (m *model) knownWord(w string) bool {
	for _, x := range m.cat.words[""] {
		if x == w {
			return true
		}
	}
	return w == "help" || w == "completion"
}

func (m *model) remember(line string) {
	if n := len(m.history); n > 0 && m.history[n-1] == line {
		return
	}
	if !keepInHistory(line) {
		return
	}
	m.history = append(m.history, line)
	m.comp.history = m.history
	_ = appendHistory(m.o.HistoryPath, line)
}

// finished runs after a child process: refresh what may have changed.
func (m *model) finished(run *childRun) tea.Cmd {
	m.running = false
	m.in.Focus()
	before := m.state.SignedIn
	m.state = m.o.Host.State(m.ctx.Profile)
	var cmds []tea.Cmd
	path := ""
	if run.plan.Cmd != nil {
		path = run.plan.Cmd.Path
	}
	if m.state.SignedIn != before || changesIDs[path] {
		cmds = append(cmds, m.fetch())
	}
	if path == "run start" && run.code == 0 && !contains(run.plan.Args, "--wait") && !contains(run.plan.Args, "--dry-run") {
		host, profile := m.o.Host, m.ctx.Profile
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			it, err := host.LatestRun(ctx, profile)
			if err != nil {
				return nil
			}
			return latestRunMsg{item: it}
		})
	}
	return tea.Batch(append(cmds, textinput.Blink)...)
}

// changesIDs lists commands after which the id suggestions are reloaded.
var changesIDs = map[string]bool{
	"run start": true, "run cancel": true, "run wait": true,
	"connector create": true, "connector delete": true,
	"init": true, "auth login": true, "auth logout": true,
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func shortID(id string) string {
	if len(id) > 8 && strings.Count(id, "-") >= 4 {
		return id[:8]
	}
	return id
}
