package agentsetup

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/nirmal-ilink/icore-cli/internal/core/errs"
)

// Client is an MCP client icore can configure.
type Client struct {
	Name, Label, Doc string
	// Installable is true only where the client's vendor documents the configuration
	// location and format, so icore mcp install can edit it reliably.
	Installable bool
}

// Clients are the clients icore knows how to configure.
var Clients = []Client{
	{"claude-code", "Claude Code", "https://code.claude.com/docs/en/mcp", true},
	{"claude-desktop", "Claude Desktop", "https://modelcontextprotocol.io/docs/develop/connect-local-servers", true},
	{"codex", "OpenAI Codex", "https://developers.openai.com/codex/mcp", true},
	{"cursor", "Cursor", "https://cursor.com/docs", false},
	{"vscode", "VS Code (GitHub Copilot)", "https://code.visualstudio.com/docs/copilot/chat/mcp-servers", false},
}

func ClientNames() []string {
	out := make([]string, len(Clients))
	for i, c := range Clients {
		out[i] = c.Name
	}
	return out
}

type Launch struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// StableExecutable prefers the `icore` found on PATH when it is this same binary
// (Homebrew's Cellar path changes on every upgrade; the bin link does not).
func StableExecutable() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	selfReal, err := filepath.EvalSymlinks(self)
	if err != nil {
		selfReal = self
	}
	if onPath, err := exec.LookPath("icore"); err == nil {
		if abs, err := filepath.Abs(onPath); err == nil {
			if real, err := filepath.EvalSymlinks(abs); err == nil && sameFile(real, selfReal) {
				return abs, nil
			}
		}
	}
	return selfReal, nil
}

func sameFile(a, b string) bool {
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

type ClientConfig struct {
	Client  string `json:"client"`
	File    string `json:"file,omitempty"`
	Command string `json:"command,omitempty"`
	Snippet string `json:"snippet"`
	Docs    string `json:"docs"`
}

func ConfigFor(client string, l Launch) (ClientConfig, error) {
	var doc string
	for _, c := range Clients {
		if c.Name == client {
			doc = c.Doc
		}
	}
	if doc == "" {
		return ClientConfig{}, errs.Usagef("unknown client %q (clients: %s)", client, strings.Join(ClientNames(), ", "))
	}
	entry := map[string]any{"command": l.Command, "args": l.Args}
	out := ClientConfig{Client: client, Docs: doc}
	switch client {
	case "claude-code":
		out.Command = ShellJoin(append([]string{"claude", "mcp", "add", "--scope", "user", "--transport", "stdio", l.Name, "--", l.Command}, l.Args...), runtime.GOOS == "windows")
		out.Snippet = out.Command
	case "claude-desktop":
		out.File = ClaudeDesktopConfigPath()
		out.Snippet = jsonSnippet(map[string]any{"mcpServers": map[string]any{l.Name: entry}})
	case "cursor":
		out.File = "~/.cursor/mcp.json (global) or .cursor/mcp.json (project); see Cursor's MCP docs"
		out.Snippet = jsonSnippet(map[string]any{"mcpServers": map[string]any{l.Name: entry}})
	case "vscode":
		out.File = ".mcp.json in the workspace root, or your Copilot MCP configuration"
		out.Snippet = jsonSnippet(map[string]any{"mcpServers": map[string]any{l.Name: map[string]any{"type": "stdio", "command": l.Command, "args": l.Args}}})
	case "codex":
		out.File = CodexConfigPath()
		out.Snippet = codexSnippet(l)
	}
	return out, nil
}

func jsonSnippet(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

func tomlString(s string) string {
	b, _ := json.Marshal(s) // a JSON string is a valid TOML basic string
	return string(b)
}

func codexSnippet(l Launch) string {
	args := make([]string, len(l.Args))
	for i, a := range l.Args {
		args[i] = tomlString(a)
	}
	return fmt.Sprintf("[mcp_servers.%s]\ncommand = %s\nargs = [%s]\n", l.Name, tomlString(l.Command), strings.Join(args, ", "))
}

// ShellJoin quotes words for pasting into a POSIX shell, or into PowerShell (where a
// single quote inside single quotes is doubled).
func ShellJoin(words []string, powershell bool) string {
	out := make([]string, len(words))
	for i, w := range words {
		if w != "" && strings.IndexFunc(w, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:=@", r))
		}) < 0 {
			out[i] = w
			continue
		}
		if powershell {
			out[i] = "'" + strings.ReplaceAll(w, "'", "''") + "'"
		} else {
			out[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
		}
	}
	s := strings.Join(out, " ")
	if powershell && strings.HasPrefix(out[0], "'") {
		s = "& " + s // a quoted command needs the call operator
	}
	return s
}

func ClaudeDesktopConfigPath() string {
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("APPDATA"); d != "" {
			return filepath.Join(d, "Claude", "claude_desktop_config.json")
		}
	case "darwin":
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, "Library", "Application Support", "Claude", "claude_desktop_config.json")
		}
	default:
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, ".config", "Claude", "claude_desktop_config.json")
		}
	}
	return ""
}

func CodexConfigPath() string {
	if d := os.Getenv("CODEX_HOME"); d != "" {
		return filepath.Join(d, "config.toml")
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".codex", "config.toml")
	}
	return ""
}

func CheckServerName(n string) error {
	if n == "" || len(n) > 64 {
		return errs.Usagef("--name must be 1 to 64 characters")
	}
	for i, r := range n {
		alnum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !alnum && (i == 0 || (r != '-' && r != '_')) {
			return errs.Usagef("--name may use letters, digits, '-' and '_', and must start with a letter or digit")
		}
	}
	return nil
}
