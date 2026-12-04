package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/agentsetup"
	"github.com/nirmal-ilink/icore-cli/skills"
)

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
				if !oneOf(t, agentsetup.SkillTargetNames()...) {
					return Usagef("unknown --target %q (targets: %s)", t, strings.Join(agentsetup.SkillTargetNames(), ", "))
				}
			}
			if len(targets) == 0 {
				for _, t := range agentsetup.SkillTargets {
					if agentsetup.DirExists(filepath.Join(home, t.Home)) || agentsetup.DirExists(filepath.Join(home, filepath.Dir(t.Dir))) {
						targets = append(targets, t.Name)
					}
				}
				if len(targets) == 0 {
					return &Error{Code: ExitUsage, Message: "no agent folders found (~/.claude, ~/.codex or ~/.agents)",
						Hint: "pick one with --target " + strings.Join(agentsetup.SkillTargetNames(), " or --target ")}
				}
			}
			res := skillInstallResult{Installed: []skillInstalled{}, DryRun: dryRun}
			for _, t := range agentsetup.SkillTargets {
				if !oneOf(t.Name, targets...) {
					continue
				}
				path := filepath.Join(home, t.Dir, "icore", "SKILL.md")
				changed, err := agentsetup.InstallSkill(path, skills.ICORE, dryRun, force)
				if err != nil {
					return err
				}
				res.Installed = append(res.Installed, skillInstalled{Target: t.Name, Path: path, Changed: changed})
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
	cmd.Flags().StringSliceVar(&targets, "target", nil, "where to install: "+strings.Join(agentsetup.SkillTargetNames(), ", ")+" (default: every agent found)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be written")
	cmd.Flags().BoolVar(&force, "force", false, "replace a SKILL.md that icore did not write")
	return cmd
}
