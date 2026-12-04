//go:build !windows

package cli

import "os"

// enableVirtualTerminal: Unix terminals understand ANSI already.
func enableVirtualTerminal(*os.File) bool { return true }

func restoreConsoleModes() {}
