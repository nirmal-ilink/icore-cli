package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/nirmal-ilink/icore-cli/internal/agentsetup"
	"github.com/nirmal-ilink/icore-cli/internal/contract"
	"github.com/nirmal-ilink/icore-cli/skills"
)

func testRoot() *cobra.Command {
	return NewRootCmd(&App{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard})
}

func TestSchemaCoversEveryCommand(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	root := testRoot()
	s := buildCLISchema(&App{}, root)
	byPath := map[string]commandSchema{}
	for _, c := range s.Commands {
		byPath[c.Path] = c
	}
	walk(root, func(c *cobra.Command) {
		p := c.CommandPath()
		if c == root || c.Name() == "help" || strings.HasPrefix(p, "icore completion ") || (!c.Runnable() && !c.HasSubCommands()) {
			return
		}
		cs, ok := byPath[p]
		if !ok {
			t.Errorf("%s missing from icore schema", p)
			return
		}
		if c.Runnable() && cs.OutputSchema == nil && noJSONOutput[p] == "" {
			t.Errorf("%s: no output schema", p)
		}
		if c.Runnable() && len(cs.Examples) < 2 {
			t.Errorf("%s: fewer than 2 examples", p)
		}
	})
	if len(s.ExitCodes) != len(codeNames)+1 {
		t.Errorf("exit codes: schema has %d, codeNames %d (+ok)", len(s.ExitCodes), len(codeNames))
	}
	for _, e := range s.ExitCodes {
		if e.Code != 0 && codeNames[e.Code] != e.Name {
			t.Errorf("exit code %d named %q, codeNames says %q", e.Code, e.Name, codeNames[e.Code])
		}
	}
	// Every environment variable in `icore help environment` is in the schema.
	var envTopic string
	for _, h := range s.HelpTopics {
		if h.Name == "environment" {
			envTopic = h.Text
		}
	}
	for _, m := range regexp.MustCompile(`(?m)^  ([A-Z_]+)\s`).FindAllStringSubmatch(envTopic, -1) {
		found := false
		for _, e := range s.Environment {
			found = found || strings.HasPrefix(e.Name, m[1])
		}
		if !found {
			t.Errorf("%s is in help environment but not in icore schema", m[1])
		}
	}
	if len(s.MCPTools) != 25 {
		t.Errorf("%d MCP tools in the schema", len(s.MCPTools))
	}
}

func TestSchemaCommand(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	code, out, errOut := runWith(t, "", "schema", "run", "start")
	if code != 0 {
		t.Fatal(errOut)
	}
	var c commandSchema
	if err := json.Unmarshal([]byte(out), &c); err != nil || c.Path != "icore run start" || c.OutputSchema == nil {
		t.Fatalf("%v %+v", err, c)
	}
	if code, _, _ := runWith(t, "", "schema", "no", "such"); code != ExitNotFound {
		t.Errorf("unknown command: exit %d", code)
	}
	if code, out, _ := runWith(t, "", "schema", "--format", "llms"); code != 0 || !strings.HasPrefix(out, "# icore\n\n> ") {
		t.Errorf("llms: exit %d %q", code, out[:min(40, len(out))])
	}
}

// TestLLMsFilesUpToDate keeps llms.txt and llms-full.txt in step with the command tree.
func TestLLMsFilesUpToDate(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	s := buildCLISchema(&App{}, testRoot())
	checkGolden(t, filepath.Join("..", "..", "llms.txt"), []byte(renderLLMs(s)))
	checkGolden(t, filepath.Join("..", "..", "llms-full.txt"), []byte(renderLLMsFull(s)))
}

// TestReferenceUpToDate keeps docs/reference.md in step with the command tree.
func TestReferenceUpToDate(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	s := buildCLISchema(&App{}, testRoot())
	checkGolden(t, filepath.Join("..", "..", "docs", "reference.md"), []byte(renderReference(s)))
}

func skillFrontmatter(t *testing.T) (map[string]any, string) {
	t.Helper()
	s := strings.ReplaceAll(string(skills.ICORE), "\r\n", "\n")
	if !strings.HasPrefix(s, "---\n") {
		t.Fatal("SKILL.md has no frontmatter")
	}
	end := strings.Index(s[4:], "\n---\n")
	var fm map[string]any
	if err := yaml.Unmarshal([]byte(s[4:4+end]), &fm); err != nil {
		t.Fatal(err)
	}
	return fm, s[4+end+5:]
}

// TestSkillFollowsAgentSkillsSpec checks the agentskills.io rules for SKILL.md.
func TestSkillFollowsAgentSkillsSpec(t *testing.T) {
	fm, body := skillFrontmatter(t)
	name, _ := fm["name"].(string)
	if !regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`).MatchString(name) || len(name) > 64 || name != "icore" {
		t.Errorf("name %q", name)
	}
	if d, _ := fm["description"].(string); d == "" || len(d) > 1024 {
		t.Errorf("description length %d", len(d))
	}
	if c, _ := fm["compatibility"].(string); len(c) > 500 {
		t.Errorf("compatibility length %d", len(c))
	}
	if m, ok := fm["metadata"].(map[string]any); !ok || m["source"] != "icore-cli" {
		t.Errorf("metadata %v", fm["metadata"])
	}
	for k := range fm {
		if !oneOf(k, "name", "description", "license", "compatibility", "metadata", "allowed-tools") {
			t.Errorf("unknown frontmatter field %q", k)
		}
	}
	if n := strings.Count(body, "\n"); n > 500 {
		t.Errorf("SKILL.md body is %d lines; the spec asks for under 500", n)
	}
	if !agentsetup.IsOurSkill(skills.ICORE) {
		t.Error("isOurSkill does not recognise the shipped skill")
	}
	if agentsetup.IsOurSkill([]byte("---\nname: icore\n---\nsource: icore-cli\n")) {
		t.Error("isOurSkill matched a foreign file")
	}
}

// TestSkillCommandsAreReal: every icore command line the skill teaches parses against
// the real command tree, flags included.
func TestSkillCommandsAreReal(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	_, body := skillFrontmatter(t)
	var lines []string
	inCode := false
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "```") {
			inCode = !inCode
			continue
		}
		if inCode && strings.HasPrefix(l, "icore ") {
			lines = append(lines, l)
		}
	}
	for _, m := range regexp.MustCompile("`(icore [^`]+)`").FindAllStringSubmatch(body, -1) {
		lines = append(lines, m[1])
	}
	if len(lines) < 20 {
		t.Fatalf("found only %d command lines", len(lines))
	}
	placeholder := regexp.MustCompile(`<[^>]+>`)
	for _, l := range lines {
		if i := strings.Index(l, " #"); i >= 0 {
			l = l[:i]
		}
		l = placeholder.ReplaceAllString(l, "x")
		var args []string
		for _, f := range strings.Fields(l)[1:] {
			if f != "..." {
				args = append(args, f)
			}
		}
		root := testRoot()
		root.InitDefaultHelpCmd()
		cmd, rest, err := root.Find(args)
		if err != nil || !cmd.Runnable() || cmd == root {
			t.Errorf("%q: not a command (%v)", l, err)
			continue
		}
		if err := cmd.ParseFlags(rest); err != nil {
			t.Errorf("%q: %v", l, err)
		}
	}
}

func TestSkillInstall(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	if code, _, errOut := runWith(t, "", "skill", "install", "--json"); code != ExitUsage || !strings.Contains(errOut, "no agent folders") {
		t.Errorf("no agents: exit %d %s", code, errOut)
	}
	os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
	code, out, errOut := runWith(t, "", "skill", "install", "--json")
	if code != 0 {
		t.Fatal(errOut)
	}
	var res skillInstallResult
	json.Unmarshal([]byte(out), &res)
	claudePath := filepath.Join(home, ".claude", "skills", "icore", "SKILL.md")
	if len(res.Installed) != 1 || res.Installed[0].Path != claudePath || !res.Installed[0].Changed {
		t.Fatalf("%+v", res)
	}
	if b, _ := os.ReadFile(claudePath); string(b) != string(skills.ICORE) {
		t.Error("installed file differs")
	}
	if _, out, _ := runWith(t, "", "skill", "install", "--json"); !strings.Contains(out, `"changed": false`) {
		t.Errorf("second install: %s", out)
	}

	agentsPath := filepath.Join(home, ".agents", "skills", "icore", "SKILL.md")
	os.MkdirAll(filepath.Dir(agentsPath), 0o755)
	os.WriteFile(agentsPath, []byte("my own notes\n"), 0o644)
	if code, _, _ := runWith(t, "", "skill", "install", "--target", "agents", "--json"); code != ExitConflict {
		t.Errorf("foreign SKILL.md: exit %d", code)
	}
	if code, _, _ := runWith(t, "", "skill", "install", "--target", "agents", "--dry-run", "--force", "--json"); code != 0 {
		t.Errorf("dry run: exit %d", code)
	}
	if b, _ := os.ReadFile(agentsPath); string(b) != "my own notes\n" {
		t.Error("dry run wrote the file")
	}
	if code, _, _ := runWith(t, "", "skill", "install", "--target", "agents", "--force", "--json"); code != 0 {
		t.Errorf("--force: exit %d", code)
	}
	if code, _, _ := runWith(t, "", "skill", "install", "--target", "everywhere"); code != ExitUsage {
		t.Errorf("unknown target: exit %d", code)
	}
	if runtime.GOOS != "windows" {
		os.Remove(claudePath)
		os.Symlink(filepath.Join(home, "elsewhere"), claudePath)
		if code, _, _ := runWith(t, "", "skill", "install", "--target", "claude", "--force"); code == 0 {
			t.Error("wrote through a symlink")
		}
	}
}

// TestDeprecationMechanisms backs docs/versioning.md: a deprecated JSON field is
// marked in its schema, and deprecated commands and flags warn on stderr only.
func TestDeprecationMechanisms(t *testing.T) {
	type out struct {
		New string `json:"new_field"`
		Old string `json:"old_field" deprecated:"use new_field"`
	}
	props := contract.Schema(out{})["properties"].(map[string]any)
	old := props["old_field"].(map[string]any)
	if old["deprecated"] != true || old["description"] != "Deprecated: use new_field" || props["new_field"].(map[string]any)["deprecated"] != nil {
		t.Errorf("schema: %v", props)
	}

	// Commands and flags: icore's own annotations, warned about on stderr only, so
	// --json output stays clean.
	var stdout, stderr bytes.Buffer
	app := &App{Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr}
	root := NewRootCmd(app)
	ver, _, _ := root.Find([]string{"version"})
	deprecateCommand(ver, "use icore schema")
	deprecateFlag(root.PersistentFlags(), "quiet", "use -o json")
	root.SetArgs([]string{"version", "--json", "--quiet"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &v); err != nil {
		t.Errorf("stdout is not clean JSON: %v %q", err, stdout.String())
	}
	if !strings.Contains(stderr.String(), `"icore version" is deprecated and will be removed: use icore schema`) ||
		!strings.Contains(stderr.String(), "--quiet is deprecated and will be removed: use -o json") {
		t.Errorf("stderr %q", stderr.String())
	}
}
