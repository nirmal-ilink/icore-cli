package shell

import (
	"errors"
	"strings"
	"unicode"
)

// token is one word of a line: its text (quotes removed) and where it sits.
type token struct {
	Text       string
	Start, End int // rune offsets in the line, End exclusive
}

var errUnclosedQuote = errors.New("a quote is not closed")

// split breaks a line into words the way a shell would: spaces separate, "double"
// or 'single' quotes keep spaces, and a backslash escapes the next character outside
// single quotes. It never runs anything: icore commands are started directly.
func split(line string) ([]token, error) {
	runes := []rune(line)
	var out []token
	var b strings.Builder
	start, inWord := 0, false
	var quote rune
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else if r == '\\' && quote == '"' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\') {
				i++
				b.WriteRune(runes[i])
			} else {
				b.WriteRune(r)
			}
		case r == '"' || r == '\'':
			if !inWord {
				start, inWord = i, true
			}
			quote = r
		case r == '\\' && i+1 < len(runes):
			if !inWord {
				start, inWord = i, true
			}
			i++
			b.WriteRune(runes[i])
		case unicode.IsSpace(r):
			if inWord {
				out = append(out, token{Text: b.String(), Start: start, End: i})
				b.Reset()
				inWord = false
			}
		default:
			if !inWord {
				start, inWord = i, true
			}
			b.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, errUnclosedQuote
	}
	if inWord {
		out = append(out, token{Text: b.String(), Start: start, End: len(runes)})
	}
	return out, nil
}

// quote returns s as a word the session's split reads back unchanged.
func quote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"'\\") {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// cursorToken is the word the cursor is in (or right after), and the words before it.
// When the cursor sits after a space, the current word is empty and starts there.
func cursorToken(line string, cursor int) (before []token, cur token) {
	runes := []rune(line)
	if cursor > len(runes) {
		cursor = len(runes)
	}
	head := string(runes[:cursor])
	tokens, err := split(head)
	if err != nil {
		// Inside an open quote: treat everything from the quote on as the current word.
		i := strings.LastIndexAny(head, `"'`)
		tokens, _ = split(head[:i])
		return tokens, token{Text: head[i+1:], Start: len([]rune(head[:i])), End: cursor}
	}
	if len(tokens) == 0 || cursor == 0 || unicode.IsSpace(runes[cursor-1]) {
		return tokens, token{Start: cursor, End: cursor}
	}
	last := tokens[len(tokens)-1]
	// The word may continue past the cursor; completion replaces all of it.
	end := cursor
	for end < len(runes) && !unicode.IsSpace(runes[end]) {
		end++
	}
	last.End = end
	return tokens[:len(tokens)-1], last
}

// normalize strips what people type out of habit: a leading "/" and "icore".
func normalize(words []string) []string {
	if len(words) > 0 && strings.HasPrefix(words[0], "/") {
		words[0] = strings.TrimPrefix(words[0], "/")
		if words[0] == "" {
			words = words[1:]
		}
	}
	if len(words) > 0 && words[0] == "icore" {
		words = words[1:]
	}
	return words
}

// Context is what the session adds to every command unless the command says otherwise.
type Context struct {
	Profile string
	Output  string
	Pins    map[string]Item // kind ("run", "connector", "entity") -> pinned id
}

// plan is a line turned into what will run: the arguments, and the ones the session
// added from its context (shown to the user, so nothing happens behind their back).
type plan struct {
	Args  []string
	Added []string
	Cmd   *Command
}

// buildArgs turns the words of a line into icore's arguments, filling in pinned
// ids, the session's profile and output format where the command takes them and the
// line did not set them.
func buildArgs(cat *catalog, words []string, ctx Context) plan {
	words = normalize(append([]string(nil), words...))
	p := plan{Args: words}
	cmd, n := cat.resolve(words)
	p.Cmd = cmd
	has := func(names ...string) bool {
		for _, w := range words {
			for _, name := range names {
				if w == name || strings.HasPrefix(w, name+"=") {
					return true
				}
			}
		}
		return false
	}
	add := func(args ...string) {
		p.Args = append(p.Args, args...)
		p.Added = append(p.Added, args...)
	}
	if cmd != nil {
		// A pinned id fills the first positional argument that is an id of its kind.
		positionals := 0
		for i := n; i < len(words); i++ {
			if strings.HasPrefix(words[i], "-") {
				if f := cat.flag(cmd, words[i]); f != nil && !f.Bool && !strings.Contains(words[i], "=") {
					i++ // skip the flag's value
				}
				continue
			}
			positionals++
		}
		if positionals == 0 && len(cmd.Args) > 0 {
			if pin, ok := ctx.Pins[valueKind(cmd.Args[0].Name)]; ok && pin.Value != "" {
				rest := append([]string{pin.Value}, p.Args[n:]...)
				p.Args = append(p.Args[:n:n], rest...)
				p.Added = append(p.Added, pin.Value)
			}
		}
		for _, kind := range []string{"run", "connector", "entity"} {
			pin, ok := ctx.Pins[kind]
			if !ok || pin.Value == "" || has("--"+kind) {
				continue
			}
			for _, f := range cmd.Flags {
				if f.Name == kind && !f.Global {
					add("--"+kind, pin.Value)
					break
				}
			}
		}
	}
	if ctx.Profile != "" && !has("--profile", "-p") {
		add("--profile", ctx.Profile)
	}
	if ctx.Output != "" && ctx.Output != "table" && !has("--output", "-o", "--json") {
		add("--output", ctx.Output)
	}
	return p
}
