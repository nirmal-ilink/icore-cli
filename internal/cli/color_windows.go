//go:build windows

package cli

import (
	"os"
	"sync"

	"golang.org/x/sys/windows"
)

var (
	vtMu       sync.Mutex
	vtState    = map[uintptr]bool{}
	vtOriginal = map[windows.Handle]uint32{}
)

// restoreConsoleModes puts back console modes icore changed, so ANSI processing does
// not stay on for programs that run after icore in the same console.
func restoreConsoleModes() {
	vtMu.Lock()
	defer vtMu.Unlock()
	for h, mode := range vtOriginal {
		_ = windows.SetConsoleMode(h, mode)
	}
	vtOriginal = map[windows.Handle]uint32{}
}

// enableVirtualTerminal turns on ANSI processing for a Windows console handle. It
// reports false (no colour) if the console does not support it.
func enableVirtualTerminal(f *os.File) bool {
	vtMu.Lock()
	defer vtMu.Unlock()
	h := f.Fd()
	if ok, seen := vtState[h]; seen {
		return ok
	}
	var mode uint32
	handle := windows.Handle(h)
	ok := false
	if windows.GetConsoleMode(handle, &mode) == nil {
		if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
			ok = true
		} else if windows.SetConsoleMode(handle, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil {
			vtOriginal[handle] = mode
			ok = true
		}
	}
	vtState[h] = ok
	return ok
}
