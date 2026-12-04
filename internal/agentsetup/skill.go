package agentsetup

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nirmal-ilink/icore-cli/internal/core/errs"
)

// SkillTarget is a folder an agent documents as loading personal skills from.
type SkillTarget struct {
	Name, Label string
	Home        string // the agent's folder under the home folder; its presence means the agent is installed
	Dir         string // the skills folder under the home folder
	Doc         string
}

// SkillTargets are the agent skill folders icore installs into.
var SkillTargets = []SkillTarget{
	// https://code.claude.com/docs/en/skills: ~/.claude/skills/<skill-name>/SKILL.md
	{"claude", "Claude Code", ".claude", filepath.Join(".claude", "skills"), "https://code.claude.com/docs/en/skills"},
	// OpenAI Codex loads user skills from $HOME/.agents/skills (agentskills.io layout).
	{"agents", "Codex and other agents that read ~/.agents/skills", ".codex", filepath.Join(".agents", "skills"), "https://developers.openai.com/codex/skills"},
}

func SkillTargetNames() []string {
	out := make([]string, len(SkillTargets))
	for i, t := range SkillTargets {
		out[i] = t.Name
	}
	return out
}

// IsOurSkill reports whether an existing SKILL.md was written by icore (so an upgrade
// may replace it without --force).
func IsOurSkill(b []byte) bool {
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

func DirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func InstallSkill(path string, content []byte, dryRun, force bool) (bool, error) {
	fi, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return false, err
	case !fi.Mode().IsRegular():
		return false, &errs.Error{Code: errs.General, Message: fmt.Sprintf("%s is not a regular file (a link?); icore will not change it", path)}
	default:
		old, err := os.ReadFile(path) // #nosec G304 -- the fixed SKILL.md path under the home folder, a regular file
		if err != nil {
			return false, err
		}
		if bytes.Equal(old, content) {
			return false, nil
		}
		if !IsOurSkill(old) && !force {
			return false, &errs.Error{Code: errs.Conflict, Message: fmt.Sprintf("%s exists and was not written by icore", path), Hint: "pass --force to replace it"}
		}
	}
	if dryRun {
		return true, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return false, err
	}
	return true, writeAtomic(path, content, 0o644, true)
}
