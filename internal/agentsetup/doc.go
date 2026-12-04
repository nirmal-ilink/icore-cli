// Package agentsetup connects AI agents to icore: it writes the MCP server into the
// configuration of the clients whose configuration format and location their vendors
// document (Claude Code, Claude Desktop, Codex), prints snippets for the others, and
// installs the icore Agent Skill.
//
// It edits files that belong to other programs, so it is conservative: it keeps every
// other entry and the file's formatting where it can, backs the file up first (keeping
// the newest KeepBackups), never writes through a link, refuses a file it cannot parse,
// and replaces an existing icore entry only when asked to.
//
//	clients.go  the supported clients, launch command, snippets, config file paths
//	install.go  editing each client's configuration
//	skill.go    installing SKILL.md into agents' skill folders
package agentsetup

import (
	"errors"
	"os"

	"github.com/nirmal-ilink/icore-cli/internal/core/errs"
	"github.com/nirmal-ilink/icore-cli/internal/fsutil"
)

// writeAtomic writes through fsutil, with refusals worded for the command line.
func writeAtomic(path string, data []byte, mode os.FileMode, overwrite bool) error {
	err := fsutil.WriteAtomic(path, data, mode, overwrite)
	switch {
	case errors.Is(err, fsutil.ErrExists):
		return errs.Usagef("%s already exists; pass --force to overwrite it", path)
	case errors.Is(err, fsutil.ErrNotRegular):
		return errs.Usagef("%s is not a regular file; refusing to overwrite it", path)
	}
	return err
}
