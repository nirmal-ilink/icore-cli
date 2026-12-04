package agentsetup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
	"github.com/nirmal-ilink/icore-cli/internal/core/errs"
)

type InstallResult struct {
	Client  string   `json:"client"`
	Name    string   `json:"name"`
	File    string   `json:"file,omitempty"`
	Backup  string   `json:"backup,omitempty"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Changed bool     `json:"changed"`
	DryRun  bool     `json:"dry_run"`
}

func InstallClaudeCode(ctx context.Context, l Launch, dryRun, force bool, res *InstallResult) error {
	claude, err := exec.LookPath("claude")
	if err != nil {
		return &errs.Error{Code: errs.General, Message: "the claude command was not found on PATH", Hint: "install Claude Code, or print the command with: icore mcp config claude-code"}
	}
	// Run claude from the home folder, so a project's .mcp.json in the current
	// directory plays no part.
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	run := func(args ...string) ([]byte, error) {
		// #nosec G204 -- claude comes from PATH; arguments are fixed words, a checked
		// name, this executable's path and icore's own flags; no shell is involved.
		c := exec.CommandContext(ctx, claude, args...)
		c.Dir = home
		return c.CombinedOutput()
	}
	// `claude mcp get` only reads (it also health-checks the server it finds).
	var old *Launch
	if out, err := run("mcp", "get", l.Name); err == nil {
		cur := parseClaudeGet(string(out))
		if cur != nil && cur.Command == l.Command && strings.Join(cur.Args, " ") == strings.Join(l.Args, " ") {
			return nil // already configured the same way
		}
		if !strings.Contains(string(out), "Scope: User") {
			return &errs.Error{Code: errs.Conflict, Message: fmt.Sprintf("Claude Code has a project or local MCP server named %q", l.Name), Hint: "pass --name to add icore under another name"}
		}
		if !force {
			return &errs.Error{Code: errs.Conflict, Message: fmt.Sprintf("Claude Code already has an MCP server named %q", l.Name), Hint: "pass --force to replace it, or --name to add another"}
		}
		old = cur
		if dryRun {
			res.Changed = true
			return nil
		}
		if out, err := run("mcp", "remove", "--scope", "user", l.Name); err != nil {
			return &errs.Error{Code: errs.General, Message: "claude mcp remove failed: " + auth.Printable(strings.TrimSpace(string(out)))}
		}
	}
	if dryRun {
		res.Changed = true
		return nil
	}
	add := func(x Launch) ([]byte, error) {
		return run(append([]string{"mcp", "add", "--scope", "user", "--transport", "stdio", x.Name, "--", x.Command}, x.Args...)...)
	}
	if out, err := add(l); err != nil {
		msg := "claude mcp add failed: " + auth.Printable(strings.TrimSpace(string(out)))
		if old != nil {
			old.Name = l.Name
			if _, rerr := add(*old); rerr != nil {
				msg += fmt.Sprintf("; restoring the previous %q entry also failed: re-add it with claude mcp add", l.Name)
			} else {
				msg += fmt.Sprintf("; the previous %q entry was restored", l.Name)
			}
		}
		return &errs.Error{Code: errs.General, Message: msg}
	}
	res.Changed = true
	return nil
}

// parseClaudeGet reads the Command and Args lines of `claude mcp get` output.
func parseClaudeGet(out string) *Launch {
	var l Launch
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(t, "Command: "); ok {
			l.Command = v
		}
		if v, ok := strings.CutPrefix(t, "Args: "); ok {
			l.Args = strings.Fields(v)
		}
	}
	if l.Command == "" {
		return nil
	}
	return &l
}

// InstallJSON sets {"mcpServers": {name: {command, args}}} in a JSON file. The
// rest of the file keeps its key order and exact values (numbers are not re-parsed).
func InstallJSON(path string, l Launch, dryRun, force bool, res *InstallResult) error {
	if path == "" {
		return &errs.Error{Code: errs.General, Message: "cannot find the client's configuration directory"}
	}
	old, err := readConfigFile(path)
	if err != nil {
		return err
	}
	invalid := func(why string) error {
		return &errs.Error{Code: errs.General, Message: fmt.Sprintf("%s: %s; icore will not change it", path, why), Hint: "fix the file, or add the snippet from: icore mcp config"}
	}
	doc := orderedObject{}
	if t := strings.TrimSpace(string(old)); t != "" && t != "null" {
		if doc, err = parseOrderedObject([]byte(t)); err != nil {
			return invalid("not a JSON object (" + err.Error() + ")")
		}
	}
	servers := orderedObject{}
	if raw, ok := doc.get("mcpServers"); ok && strings.TrimSpace(string(raw)) != "null" {
		if servers, err = parseOrderedObject(raw); err != nil {
			return invalid("mcpServers is not an object")
		}
	}
	entry, _ := json.Marshal(map[string]any{"command": l.Command, "args": l.Args})
	if cur, ok := servers.get(l.Name); ok {
		if jsonSame(cur, entry) {
			return nil
		}
		if !force {
			return &errs.Error{Code: errs.Conflict, Message: fmt.Sprintf("%s already has an MCP server named %q", path, l.Name), Hint: "pass --force to replace it, or --name to add another"}
		}
	}
	res.Changed = true
	if dryRun {
		return nil
	}
	servers.set(l.Name, entry)
	doc.set("mcpServers", servers.marshal())
	var out bytes.Buffer
	if err := json.Indent(&out, doc.marshal(), "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	return replaceConfigFile(path, old, out.Bytes(), res)
}

// orderedObject is a JSON object whose members keep their order and raw values.
type orderedObject []struct {
	key string
	val json.RawMessage
}

func parseOrderedObject(b []byte) (orderedObject, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("expected an object")
	}
	var o orderedObject
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, _ := kt.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		o = append(o, struct {
			key string
			val json.RawMessage
		}{k, v})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data after the object")
	}
	return o, nil
}

func (o orderedObject) get(k string) (json.RawMessage, bool) {
	for _, m := range o {
		if m.key == k {
			return m.val, true
		}
	}
	return nil, false
}

func (o *orderedObject) set(k string, v json.RawMessage) {
	for i := range *o {
		if (*o)[i].key == k {
			(*o)[i].val = v
			return
		}
	}
	*o = append(*o, struct {
		key string
		val json.RawMessage
	}{k, v})
}

func (o orderedObject) marshal() json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(m.key)
		b.Write(k)
		b.WriteByte(':')
		b.Write(m.val)
	}
	b.WriteByte('}')
	return b.Bytes()
}

func jsonSame(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

// InstallCodex appends an [mcp_servers.<name>] table to Codex's config.toml. The rest
// of the file is kept byte for byte. The file is parsed first: an existing entry in
// any TOML form is found, and a file that does not parse is left alone.
func InstallCodex(path string, l Launch, dryRun, force bool, res *InstallResult) error {
	if path == "" {
		return &errs.Error{Code: errs.General, Message: "cannot find the Codex configuration directory"}
	}
	old, err := readConfigFile(path)
	if err != nil {
		return err
	}
	var doc map[string]any
	if _, err := toml.Decode(string(old), &doc); err != nil {
		return &errs.Error{Code: errs.General, Message: fmt.Sprintf("%s is not valid TOML (%v); icore will not change it", path, err), Hint: "fix it, or add the table from: icore mcp config codex"}
	}
	if servers, ok := doc["mcp_servers"].(map[string]any); ok {
		if cur, ok := servers[l.Name]; ok {
			if m, ok := cur.(map[string]any); ok && m["command"] == l.Command && fmt.Sprint(m["args"]) == fmt.Sprint(toAnySlice(l.Args)) {
				return nil
			}
			return &errs.Error{Code: errs.Conflict, Message: fmt.Sprintf("%s already has mcp_servers.%s", path, l.Name),
				Hint: "edit it by hand (icore mcp config codex prints the table), or pass --name to add another"}
		}
	} else if _, ok := doc["mcp_servers"]; ok {
		return &errs.Error{Code: errs.General, Message: fmt.Sprintf("%s: mcp_servers is not a table; icore will not change it", path)}
	}
	_ = force // an existing TOML entry is never rewritten in place
	res.Changed = true
	if dryRun {
		return nil
	}
	text := string(old)
	var b strings.Builder
	b.WriteString(text)
	if text != "" && !strings.HasSuffix(text, "\n") {
		b.WriteString("\n")
	}
	if text != "" {
		b.WriteString("\n")
	}
	b.WriteString(codexSnippet(l))
	var check map[string]any
	if _, err := toml.Decode(b.String(), &check); err != nil {
		return &errs.Error{Code: errs.General, Message: fmt.Sprintf("adding the table would make %s invalid (%v); nothing was changed", path, err)}
	}
	return replaceConfigFile(path, old, []byte(b.String()), res)
}

func toAnySlice(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

const (
	maxClientConfig = 4 << 20
	KeepBackups     = 5
)

func readConfigFile(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, &errs.Error{Code: errs.General, Message: fmt.Sprintf("%s is not a regular file (a link?); icore will not change it", path)}
	}
	if fi.Size() > maxClientConfig {
		return nil, &errs.Error{Code: errs.General, Message: fmt.Sprintf("%s is larger than 4 MiB; icore will not change it", path)}
	}
	return os.ReadFile(path) // #nosec G304 -- the client's documented config file, checked above to be a regular file
}

// replaceConfigFile backs up the old file (if any, with its permissions) and writes
// the new one atomically, keeping the old file's permissions. Only the newest
// KeepBackups backups icore made are kept: they can hold other servers' secrets.
func replaceConfigFile(path string, old, data []byte, res *InstallResult) error {
	mode := os.FileMode(0o600)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
		base := path + ".bak-" + time.Now().UTC().Format("20060102T150405Z")
		backup := base
		for i := 1; ; i++ {
			if _, err := os.Lstat(backup); errors.Is(err, os.ErrNotExist) {
				break
			}
			if i > 100 {
				return fmt.Errorf("backing up %s: too many backups at this time", path)
			}
			backup = fmt.Sprintf("%s-%d", base, i)
		}
		if err := writeAtomic(backup, old, mode, false); err != nil {
			return fmt.Errorf("backing up %s: %w", path, err)
		}
		res.Backup = backup
		pruneBackups(path)
	} else if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeAtomic(path, data, mode, true)
}

func pruneBackups(path string) {
	matches, err := filepath.Glob(path + ".bak-*")
	if err != nil || len(matches) <= KeepBackups {
		return
	}
	sort.Strings(matches) // timestamps sort in time order
	for _, m := range matches[:len(matches)-KeepBackups] {
		if fi, err := os.Lstat(m); err == nil && fi.Mode().IsRegular() {
			_ = os.Remove(m)
		}
	}
}
