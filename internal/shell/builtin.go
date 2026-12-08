package shell

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// builtin runs one of the session's own commands.
func (m *model) builtin(name string, args []string) tea.Cmd {
	switch name {
	case "exit":
		_, cmd := m.quit()
		return cmd
	case "clear":
		return tea.ClearScreen
	case "keys":
		m.showKeys = true
		return nil
	case "help":
		return tea.Println(m.st.helpText())
	case "history":
		return tea.Println(m.st.historyText(m.history, 20))
	case "context":
		return tea.Println(m.st.contextText(m.ctx, m.state, m.watches))
	case "refresh":
		if m.state.SignedIn == "" {
			m.say("Sign in first: auth login", true)
			return nil
		}
		m.say("Reloading runs, connectors and entities…", false)
		return m.fetch()
	case "use":
		return m.use(args)
	case "unpin":
		kind := "all"
		if len(args) > 0 {
			kind = args[0]
		}
		if kind == "all" {
			m.ctx.Pins = map[string]Item{}
			m.say("Nothing is pinned.", false)
			return nil
		}
		if !isPinKind(kind) {
			m.say("Unpin run, connector, entity or all.", true)
			return nil
		}
		delete(m.ctx.Pins, kind)
		m.say("Unpinned the "+kind+".", false)
		return nil
	case "profile":
		if len(args) == 0 {
			m.say("Profile: "+orDefault(m.state.Profile)+". Switch with /profile <name>.", false)
			return nil
		}
		name := args[0]
		found := false
		for _, p := range m.o.Host.Profiles() {
			found = found || p == name
		}
		if !found {
			m.say(fmt.Sprintf("There is no profile %q. Create one with: init --profile %s", name, name), true)
			return nil
		}
		m.ctx.Profile = name
		m.ctx.Pins = map[string]Item{}
		m.state = m.o.Host.State(name)
		m.comp.ids = map[string][]Item{"profile": profileItems(m.o.Host.Profiles())}
		m.say("Using profile "+name+" for this session. Pins were cleared.", false)
		return m.fetch()
	case "output":
		if len(args) == 0 {
			m.say("Output: "+orDefaultTo(m.ctx.Output, "table")+". Change with /output table|json|yaml|jsonl.", false)
			return nil
		}
		switch args[0] {
		case "table", "json", "yaml", "jsonl":
			m.ctx.Output = args[0]
			if args[0] == "table" {
				m.ctx.Output = ""
			}
			m.say("Commands now print "+args[0]+".", false)
		default:
			m.say("Output is table, json, yaml or jsonl.", true)
		}
		return nil
	case "watch":
		return m.watch(args)
	}
	return nil
}

func isPinKind(k string) bool { return k == "run" || k == "connector" || k == "entity" }

func orDefault(p string) string { return orDefaultTo(p, "default") }

func orDefaultTo(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func (m *model) use(args []string) tea.Cmd {
	if len(args) == 0 {
		return tea.Println(m.st.contextText(m.ctx, m.state, m.watches))
	}
	kind := args[0]
	if !isPinKind(kind) {
		m.say("Pin a run, connector or entity: /use run <id>", true)
		return nil
	}
	if len(args) < 2 {
		m.say("Which "+kind+"? /use "+kind+" <id> (Tab lists them)", true)
		return nil
	}
	id := strings.TrimPrefix(args[1], "@")
	if !validID(id) {
		m.say("That does not look like an id.", true)
		return nil
	}
	it := Item{Value: id, Label: shortID(id)}
	for _, known := range m.comp.ids[kind] {
		if known.Value == id {
			it = known
		}
	}
	m.ctx.Pins[kind] = it
	m.say(fmt.Sprintf("Pinned %s %s. Commands that take a %s use it.", kind, shortID(id), kind), false)
	return nil
}

// validID accepts the ids iCORE uses: no spaces, slashes or control characters.
func validID(id string) bool {
	if id == "" || len(id) > 256 || id == "." || id == ".." {
		return false
	}
	for _, r := range id {
		if r <= ' ' || r == '/' || r == 0x7f {
			return false
		}
	}
	return true
}

func (m *model) watch(args []string) tea.Cmd {
	id := ""
	if len(args) > 0 {
		id = strings.TrimPrefix(args[0], "@")
	} else if pin, ok := m.ctx.Pins["run"]; ok {
		id = pin.Value
	}
	if id == "" {
		if len(m.watches) == 0 {
			m.say("Watch which run? /watch <run-id>, or pin one with /use run <id>.", true)
			return nil
		}
		return tea.Println(m.st.contextText(m.ctx, m.state, m.watches))
	}
	if !validID(id) {
		m.say("That does not look like a run id.", true)
		return nil
	}
	if _, ok := m.watches[id]; ok {
		m.say("Already watching run "+shortID(id)+".", false)
		return nil
	}
	if m.state.SignedIn == "" {
		m.say("Sign in first: auth login", true)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
	m.watches[id] = cancel
	m.say("Watching run "+shortID(id)+". You will hear and see it here when it finishes.", false)
	host, profile, started := m.o.Host, m.ctx.Profile, time.Now()
	return func() tea.Msg {
		defer cancel()
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for {
			c, stop := context.WithTimeout(ctx, 30*time.Second)
			status, done, err := host.RunStatus(c, profile, id)
			stop()
			if err == nil && done {
				return watchDoneMsg{id: id, status: status, took: time.Since(started)}
			}
			select {
			case <-ctx.Done():
				return watchDoneMsg{id: id, status: "", took: time.Since(started)}
			case <-tick.C:
			}
		}
	}
}
