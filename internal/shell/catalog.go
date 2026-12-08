package shell

import (
	"context"
	"regexp"
	"sort"
	"strings"
)

// Command is one runnable icore command as the session knows it.
type Command struct {
	Path  string // "run list"
	Short string
	Args  []Arg
	Flags []Flag
}

// Arg is a positional argument, from the command's usage line ("<run-id>").
type Arg struct {
	Name string   // "run-id"
	Enum []string // fixed values, if any (mcp install <client>)
}

// Flag is one flag a command takes, its own or global.
type Flag struct {
	Name      string
	Shorthand string
	Usage     string
	Bool      bool
	Enum      []string // fixed values parsed from the usage text
	Global    bool
}

// Item is one entry of the menu: what it inserts, how it reads, and a quiet detail.
type Item struct {
	Value  string
	Label  string
	Detail string
}

// State is what the status line shows, read from local state only (no network).
type State struct {
	Profile  string
	App      string // app host
	SignedIn string // "", "keychain", "file" or "environment"
	Version  string
}

// Host is what the session needs from the rest of icore.
type Host interface {
	// Catalog lists every runnable command.
	Catalog() []Command
	// Header is printed once when the session starts (the welcome screen).
	Header(width int, color bool) string
	// State is the profile and sign-in for the status line; profile "" means the default.
	State(profile string) State
	// Profiles lists the configured profile names.
	Profiles() []string
	// Suggestions returns real ids by kind ("run", "connector", "entity"), newest first.
	Suggestions(ctx context.Context, profile string) (map[string][]Item, error)
	// RunStatus reports a run's status and whether it has finished.
	RunStatus(ctx context.Context, profile, id string) (status string, done bool, err error)
	// LatestRun is the newest run the signed-in user started ("" if none).
	LatestRun(ctx context.Context, profile string) (Item, error)
}

// kinds of ids the session can suggest, by flag or argument name.
var idKinds = map[string]string{
	"run": "run", "run-id": "run",
	"connector": "connector", "connector-id": "connector",
	"entity": "entity", "entity-id": "entity",
	"profile": "profile",
}

// valueKind is the id kind a flag or argument takes, or "".
func valueKind(name string) string { return idKinds[name] }

var enumPattern = regexp.MustCompile(`^(?:only )?([A-Za-z_][\w-]*(?:, [A-Za-z_][\w-]*)*)(?:,? or ([A-Za-z_][\w-]*))?$`)

// ParseEnum reads the fixed values a flag takes from its usage text, such as
// "possible, auto, no_match or all" or "output format: table, json, yaml or jsonl".
// It returns nil when the usage does not list values.
func ParseEnum(usage string) []string {
	u := usage
	if i := strings.IndexAny(u, "(;"); i >= 0 {
		u = u[:i]
	}
	if i := strings.LastIndex(u, ": "); i >= 0 {
		u = u[i+2:]
	}
	u = strings.TrimSpace(u)
	m := enumPattern.FindStringSubmatch(u)
	if m == nil {
		return nil
	}
	values := strings.Split(m[1], ", ")
	if m[2] != "" {
		values = append(values, m[2])
	}
	if len(values) < 2 {
		return nil
	}
	return values
}

// catalog indexes the commands for lookups by path.
type catalog struct {
	commands []Command
	byPath   map[string]*Command
	words    map[string][]string // path prefix ("" or "run") -> next words
}

func newCatalog(commands []Command) *catalog {
	commands = append([]Command(nil), commands...)
	sort.SliceStable(commands, func(i, j int) bool { return commands[i].Path < commands[j].Path })
	c := &catalog{commands: commands, byPath: map[string]*Command{}, words: map[string][]string{}}
	seen := map[string]bool{}
	for i := range commands {
		cmd := &c.commands[i]
		c.byPath[cmd.Path] = cmd
		parts := strings.Fields(cmd.Path)
		for depth := range parts {
			prefix := strings.Join(parts[:depth], " ")
			key := prefix + "\x00" + parts[depth]
			if !seen[key] {
				seen[key] = true
				c.words[prefix] = append(c.words[prefix], parts[depth])
			}
		}
	}
	for k := range c.words {
		sort.Strings(c.words[k])
	}
	return c
}

// resolve finds the longest command path at the start of words. It returns the
// command (nil if none) and how many words the path used.
func (c *catalog) resolve(words []string) (*Command, int) {
	for n := len(words); n > 0; n-- {
		if cmd, ok := c.byPath[strings.Join(words[:n], " ")]; ok {
			return cmd, n
		}
	}
	return nil, 0
}

// flag finds a flag of cmd (or a global one) by "--name" or "-x".
func (c *catalog) flag(cmd *Command, token string) *Flag {
	if cmd == nil {
		return nil
	}
	name := strings.SplitN(token, "=", 2)[0]
	for i := range cmd.Flags {
		f := &cmd.Flags[i]
		if name == "--"+f.Name || (f.Shorthand != "" && name == "-"+f.Shorthand) {
			return f
		}
	}
	return nil
}

// clean makes text from iCORE safe to draw: control characters (escape sequences
// included), C1 controls and bidirectional overrides become spaces, so a name in the
// data can never move the cursor, recolour the terminal or reorder what you read.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
			return ' '
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f, r == 0x061c:
			return ' '
		}
		return r
	}, s)
}

// cleanItems applies clean to everything an item shows, and drops items whose value
// is not a plain id (values go into command lines and are shown in the status line).
func cleanItems(items []Item) []Item {
	out := make([]Item, 0, len(items))
	for _, it := range items {
		if !validID(it.Value) {
			continue
		}
		out = append(out, Item{Value: it.Value, Label: clean(it.Label), Detail: clean(it.Detail)})
	}
	return out
}
