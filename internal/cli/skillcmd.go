package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/skills"
)

// Agent skill targets: folders that agents documented as loading personal skills from.
var skillTargets = []struct {
	name, label, home, dir, doc string
}{
	// https://code.claude.com/docs/en/skills: ~/.claude/skills/<skill-name>/SKILL.md
	{"claude", "Claude Code", ".claude", filepath.Join(".claude", "skills"), "https://code.claude.com/docs/en/skills"},
	// OpenAI Codex loads user skills from $HOME/.agents/skills (agentskills.io layout).
	{"agents", "Codex and other agents that read ~/.agents/skills", ".codex", filepath.Join(".agents", "skills"), "https://developers.openai.com/codex/skills"},
}

func skillTargetNames() []string {
	out := make([]string, len(skillTargets))
	for i, t := range skillTargets {
		out[i] = t.name
	}
	return out
}

func newSkillCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Install the icore Agent Skill for AI coding agents",
		Long: `icore ships an Agent Skill (agentskills.io format) that teaches coding agents
to use icore safely: --json everywhere, exit codes, and asking before writes.`,
		Example: "  icore skill install\n  icore skill show",
	}
	cmd.AddCommand(newSkillInstallCmd(app), newSkillShowCmd(app))
	return cmd
}

type skillShowResult struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

func newSkillShowCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:     "show",
		Short:   "Print the icore SKILL.md",
		Example: "  icore skill show\n  icore skill show > SKILL.md",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return app.print(skillShowResult{Name: "icore", Content: string(skills.ICORE)}, func(w io.Writer) {
				_, _ = w.Write(skills.ICORE)
			})
		},
	}
}

type skillInstallResult struct {
	Installed []skillInstalled `json:"installed"`
	DryRun    bool             `json:"dry_run"`
}

type skillInstalled struct {
	Target  string `json:"target"`
	Path    string `json:"path"`
	Changed bool   `json:"changed"`
}

// isOurSkill reports whether an existing SKILL.md was written by icore (so an upgrade
// may replace it without --force).
func isOurSkill(b []byte) bool {
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	if !strings.HasPrefix(s, "---\n") {
		return false
	}
	end := strings.Index(s[4:], "\n---")
	if end < 0 {
		return false
	}
	head := s[:4+end+1]
	return strings.Contains(head, "\nname: icore\n") && strings.Contains(head, "\n  source: icore-cli\n")
}

func newSkillInstallCmd(app *App) *cobra.Command {
	var targets []string
	var dryRun, force bool
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Copy the icore skill into your agents' skill folders",
		Long: `Copy the icore SKILL.md into the personal skill folder of each agent found:

  claude   ~/.claude/skills/icore/SKILL.md   (when ~/.claude exists)
  agents   ~/.agents/skills/icore/SKILL.md   (when ~/.codex or ~/.agents exists;
           read by Codex and other agents that follow agentskills.io)

--target picks folders explicitly. A SKILL.md that icore did not write is
replaced only with --force. Run it again after icore upgrade to refresh the skill.`,
		Example: "  icore skill install\n  icore skill install --target claude --dry-run",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			for _, t := range targets {
				if !oneOf(t, skillTargetNames()...) {
					return Usagef("unknown --target %q (targets: %s)", t, strings.Join(skillTargetNames(), ", "))
				}
			}
			if len(targets) == 0 {
				for _, t := range skillTargets {
					if dirExists(filepath.Join(home, t.home)) || dirExists(filepath.Join(home, filepath.Dir(t.dir))) {
						targets = append(targets, t.name)
					}
				}
				if len(targets) == 0 {
					return &Error{Code: ExitUsage, Message: "no agent folders found (~/.claude, ~/.codex or ~/.agents)",
						Hint: "pick one with --target " + strings.Join(skillTargetNames(), " or --target ")}
				}
			}
			res := skillInstallResult{Installed: []skillInstalled{}, DryRun: dryRun}
			for _, t := range skillTargets {
				if !oneOf(t.name, targets...) {
					continue
				}
				path := filepath.Join(home, t.dir, "icore", "SKILL.md")
				changed, err := installSkill(path, dryRun, force)
				if err != nil {
					return err
				}
				res.Installed = append(res.Installed, skillInstalled{Target: t.name, Path: path, Changed: changed})
			}
			return app.print(res, func(w io.Writer) {
				for _, s := range res.Installed {
					switch {
					case dryRun && s.Changed:
						fmt.Fprintf(w, "Would write %s\n", s.Path)
					case !s.Changed:
						fmt.Fprintf(w, "Up to date: %s\n", s.Path)
					default:
						fmt.Fprintf(w, "Installed %s\n", s.Path)
					}
				}
			})
		},
	}
	cmd.Flags().StringSliceVar(&targets, "target", nil, "where to install: "+strings.Join(skillTargetNames(), ", ")+" (default: every agent found)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be written")
	cmd.Flags().BoolVar(&force, "force", false, "replace a SKILL.md that icore did not write")
	return cmd
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func installSkill(path string, dryRun, force bool) (bool, error) {
	fi, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return false, err
	case !fi.Mode().IsRegular():
		return false, &Error{Code: ExitError, Message: fmt.Sprintf("%s is not a regular file (a link?); icore will not change it", path)}
	default:
		old, err := os.ReadFile(path) // #nosec G304 -- the fixed SKILL.md path under the home folder, a regular file
		if err != nil {
			return false, err
		}
		if bytes.Equal(old, skills.ICORE) {
			return false, nil
		}
		if !isOurSkill(old) && !force {
			return false, &Error{Code: ExitConflict, Message: fmt.Sprintf("%s exists and was not written by icore", path), Hint: "pass --force to replace it"}
		}
	}
	if dryRun {
		return true, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return false, err
	}
	return true, writeFileAtomicMode(path, skills.ICORE, 0o644, true)
}
