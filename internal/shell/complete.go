package shell

import (
	"sort"
	"strings"
	"unicode"
)

// builtin is a command of the session itself, not of icore.
type builtin struct {
	Name  string // without the slash
	Args  string // usage after the name
	Short string
}

var builtins = []builtin{
	{"help", "", "How the session works"},
	{"keys", "", "Keyboard shortcuts"},
	{"use", "run|connector|entity <id>", "Pin an id; commands that take it get it"},
	{"unpin", "[run|connector|entity]", "Unpin one kind, or everything"},
	{"context", "", "Profile, output format and pinned ids"},
	{"profile", "<name>", "Switch profile for this session"},
	{"output", "table|json|yaml|jsonl", "Output format for this session"},
	{"watch", "[<run-id>]", "Tell me when a run finishes"},
	{"history", "", "Your recent commands"},
	{"refresh", "", "Reload run, connector and entity suggestions"},
	{"clear", "", "Clear the screen"},
	{"exit", "", "Leave the session (also Ctrl-D)"},
}

func findBuiltin(name string) *builtin {
	for i := range builtins {
		if builtins[i].Name == name {
			return &builtins[i]
		}
	}
	if name == "quit" {
		return findBuiltin("exit")
	}
	return nil
}

// menu is what completion offers: items that replace [From, To) of the line.
type menu struct {
	Items    []Item
	From, To int
	// Title names what is listed ("Commands", "Runs", ...).
	Title string
	// Auto is true when the menu may open on its own while typing.
	Auto bool
}

// completer knows everything completion draws on.
type completer struct {
	cat     *catalog
	ids     map[string][]Item
	history []string
}

// complete works out what to offer for the text before the cursor.
func (c *completer) complete(line string, cursor int) menu {
	before, cur := cursorToken(line, cursor)
	words := make([]string, len(before))
	for i, t := range before {
		words[i] = t.Text
	}
	m := menu{From: cur.Start, To: cur.End}

	// @ mentions an id anywhere in the line.
	if strings.HasPrefix(cur.Text, "@") {
		m.Items = c.mentions(cur.Text[1:])
		m.Title, m.Auto = "Mention an id", true
		return m
	}

	slash := len(before) == 0 && strings.HasPrefix(cur.Text, "/") ||
		len(before) > 0 && strings.HasPrefix(before[0].Text, "/")

	// The first word after a slash: session commands and every icore command.
	if len(before) == 0 {
		text := strings.TrimPrefix(cur.Text, "/")
		if slash {
			m.Items = c.slashItems(text)
			m.Title, m.Auto = "Commands", true
			return m
		}
		if text == "" {
			return m
		}
		m.Items = rank(text, wordItems(c.cat.words[""], c.cat, ""))
		m.Title, m.Auto = "Commands", true
		return m
	}

	// Arguments of a session command.
	if slash {
		if b := findBuiltin(strings.TrimPrefix(before[0].Text, "/")); b != nil {
			m.Items, m.Title = c.builtinArgs(b.Name, words[1:], cur.Text)
			m.Auto = true
			return m
		}
	}

	norm := normalize(append([]string(nil), words...))
	cmd, n := c.cat.resolve(norm)

	// Still choosing the command: the next word of a path.
	if cmd == nil || (n == len(norm) && len(c.cat.words[cmd.Path]) > 0 && !strings.HasPrefix(cur.Text, "-")) {
		prefix := strings.Join(norm, " ")
		if next := c.cat.words[prefix]; len(next) > 0 {
			m.Items = rank(cur.Text, wordItems(next, c.cat, prefix))
			m.Title, m.Auto = "Commands", true
		}
		if cmd == nil || len(m.Items) > 0 {
			return m
		}
	}

	// The value of the flag just before the cursor.
	if len(norm) > n {
		if f := c.cat.flag(cmd, norm[len(norm)-1]); f != nil && !f.Bool && !strings.Contains(norm[len(norm)-1], "=") {
			m.Items, m.Title = c.values(f.Name, f.Enum, cur.Text)
			m.Auto = true
			return m
		}
	}

	// A flag.
	if strings.HasPrefix(cur.Text, "-") {
		m.Items = rank(strings.TrimLeft(cur.Text, "-"), flagItems(cmd, norm[n:]))
		m.Title, m.Auto = "Flags", true
		return m
	}

	// A positional argument.
	positionals := 0
	for i := n; i < len(norm); i++ {
		if strings.HasPrefix(norm[i], "-") {
			if f := c.cat.flag(cmd, norm[i]); f != nil && !f.Bool && !strings.Contains(norm[i], "=") {
				i++
			}
			continue
		}
		positionals++
	}
	if positionals < len(cmd.Args) {
		arg := cmd.Args[positionals]
		m.Items, m.Title = c.values(arg.Name, arg.Enum, cur.Text)
		m.Auto = true
		return m
	}
	// Nothing positional left: offer the flags on Tab.
	if cur.Text == "" {
		m.Items = flagItems(cmd, norm[n:])
		m.Title = "Flags"
	}
	return m
}

func (c *completer) slashItems(text string) []Item {
	var items []Item
	for _, b := range builtins {
		items = append(items, Item{Value: "/" + b.Name, Label: "/" + b.Name, Detail: b.Short})
	}
	for _, cmd := range c.cat.commands {
		items = append(items, Item{Value: "/" + cmd.Path, Label: "/" + cmd.Path, Detail: cmd.Short})
	}
	return rank(text, items)
}

func (c *completer) builtinArgs(name string, args []string, text string) ([]Item, string) {
	switch name {
	case "use", "unpin":
		if len(args) == 0 {
			var items []Item
			for _, k := range []string{"run", "connector", "entity"} {
				items = append(items, Item{Value: k, Label: k, Detail: "pin a " + k})
			}
			if name == "unpin" {
				items = append(items, Item{Value: "all", Label: "all", Detail: "unpin everything"})
			}
			return rank(text, items), "Kind"
		}
		if name == "use" && len(args) == 1 {
			return c.values(args[0], nil, text)
		}
	case "profile":
		if len(args) == 0 {
			return c.values("profile", nil, text)
		}
	case "output":
		if len(args) == 0 {
			return rank(text, plainItems([]string{"table", "json", "yaml", "jsonl"})), "Format"
		}
	case "watch":
		if len(args) == 0 {
			return c.values("run", nil, text)
		}
	}
	return nil, ""
}

// values offers what a flag or argument takes: fixed values, or real ids.
func (c *completer) values(name string, enum []string, text string) ([]Item, string) {
	if len(enum) > 0 {
		return rank(text, plainItems(enum)), "Values"
	}
	kind := valueKind(name)
	if kind == "" {
		return nil, ""
	}
	return rank(text, c.ids[kind]), titles[kind]
}

var titles = map[string]string{"run": "Recent runs", "connector": "Connectors", "entity": "Entities", "profile": "Profiles"}

func (c *completer) mentions(text string) []Item {
	var items []Item
	for _, kind := range []string{"run", "connector", "entity"} {
		for _, it := range c.ids[kind] {
			it.Detail = kind + " · " + it.Detail
			items = append(items, it)
		}
	}
	return rank(text, items)
}

func wordItems(words []string, cat *catalog, prefix string) []Item {
	items := make([]Item, 0, len(words))
	for _, w := range words {
		path := strings.TrimSpace(prefix + " " + w)
		detail := ""
		if cmd, ok := cat.byPath[path]; ok {
			detail = cmd.Short
		} else {
			detail = groupDetail(cat, path)
		}
		items = append(items, Item{Value: w, Label: w, Detail: detail})
	}
	return items
}

// groupDetail describes a command group by the commands under it.
func groupDetail(cat *catalog, path string) string {
	next := cat.words[path]
	if len(next) > 4 {
		next = append(next[:4:4], "…")
	}
	return strings.Join(next, ", ")
}

func flagItems(cmd *Command, used []string) []Item {
	seen := map[string]bool{}
	for _, w := range used {
		seen[strings.SplitN(w, "=", 2)[0]] = true
	}
	var own, global []Item
	for _, f := range cmd.Flags {
		if seen["--"+f.Name] || (f.Shorthand != "" && seen["-"+f.Shorthand]) {
			continue
		}
		label := "--" + f.Name
		if f.Shorthand != "" {
			label += ", -" + f.Shorthand
		}
		it := Item{Value: "--" + f.Name, Label: label, Detail: f.Usage}
		if f.Global {
			global = append(global, it)
		} else {
			own = append(own, it)
		}
	}
	return append(own, global...)
}

func plainItems(values []string) []Item {
	items := make([]Item, len(values))
	for i, v := range values {
		items[i] = Item{Value: v, Label: v}
	}
	return items
}

// rank keeps the items that match text and orders them: prefix matches first, then
// matches at a word start, then any in-order match of the letters. An empty text
// keeps everything in its order.
func rank(text string, items []Item) []Item {
	text = strings.ToLower(text)
	if text == "" {
		return items
	}
	type scored struct {
		item  Item
		score int
		index int
	}
	var out []scored
	for i, it := range items {
		s := score(text, strings.ToLower(strings.TrimPrefix(it.Label, "/")), strings.ToLower(it.Value+" "+it.Detail))
		if s > 0 {
			out = append(out, scored{it, s, i})
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].score != out[b].score {
			return out[a].score > out[b].score
		}
		return out[a].index < out[b].index
	})
	items = make([]Item, len(out))
	for i, s := range out {
		items[i] = s.item
	}
	return items
}

func score(text, label, rest string) int {
	switch {
	case strings.HasPrefix(label, text):
		return 4
	case wordStart(label, text):
		return 3
	case strings.Contains(label, text):
		return 2
	case strings.Contains(rest, text) || subsequence(label, text):
		return 1
	}
	return 0
}

func wordStart(s, text string) bool {
	r := []rune(s)
	for i := 1; i < len(r); i++ {
		if !unicode.IsLetter(r[i-1]) && strings.HasPrefix(string(r[i:]), text) {
			return true
		}
	}
	return false
}

// subsequence reports whether the letters of text appear in s in order (2 or more).
func subsequence(s, text string) bool {
	want := []rune(text)
	i := 0
	for _, r := range s {
		if i < len(want) && r == want[i] {
			i++
		}
	}
	return i == len(want) && len(want) > 1
}

// historyItems is the history, newest first, filtered by text (Ctrl-R).
func historyItems(history []string, text string) []Item {
	var items []Item
	seen := map[string]bool{}
	for i := len(history) - 1; i >= 0; i-- {
		h := history[i]
		if seen[h] {
			continue
		}
		seen[h] = true
		items = append(items, Item{Value: h, Label: h})
	}
	if text == "" {
		return items
	}
	var out []Item
	lower := strings.ToLower(text)
	for _, it := range items {
		if strings.Contains(strings.ToLower(it.Value), lower) {
			out = append(out, it)
		}
	}
	return out
}
