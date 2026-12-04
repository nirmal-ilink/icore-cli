//go:build windows

package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

// removeBinary removes the install folder's PATH entry (added by install.ps1) and
// deletes the running .exe. Windows cannot delete a running executable, so the
// delete runs in a detached cmd.exe after this process exits.
func removeBinary(exe string) ([]string, error) {
	dir := filepath.Dir(exe)
	var removed []string
	if removeFromUserPath(dir) {
		removed = append(removed, "PATH entry "+dir)
	}
	if strings.ContainsAny(exe, `"%^`) {
		return removed, fmt.Errorf("cannot schedule deletion of %s automatically; delete it by hand", exe)
	}
	script := fmt.Sprintf(`ping -n 3 127.0.0.1 >nul & del /f /q "%s" "%s.old"`, exe, exe)
	if installDirIsOurs(dir) {
		script += fmt.Sprintf(` & rmdir "%s"`, dir)
	}
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:       `/d /c ` + script,
		HideWindow:    true,
		CreationFlags: 0x00000008 | 0x00000200, // DETACHED_PROCESS | CREATE_NEW_PROCESS_GROUP
	}
	if err := cmd.Start(); err != nil {
		return removed, fmt.Errorf("scheduling deletion of %s: %w", exe, err)
	}
	_ = cmd.Process.Release()
	return append(removed, exe), nil
}

// removeFromUserPath drops dir from the per-user PATH. It reports whether it changed it.
func removeFromUserPath(dir string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	cur, valType, err := k.GetStringValue("Path")
	if err != nil {
		return false
	}
	var kept []string
	changed := false
	for _, p := range strings.Split(cur, ";") {
		if p != "" && strings.EqualFold(filepath.Clean(os.ExpandEnv(p)), filepath.Clean(dir)) {
			changed = true
			continue
		}
		if p != "" {
			kept = append(kept, p)
		}
	}
	if !changed {
		return false
	}
	joined := strings.Join(kept, ";")
	if valType == registry.EXPAND_SZ {
		err = k.SetExpandStringValue("Path", joined)
	} else {
		err = k.SetStringValue("Path", joined)
	}
	return err == nil
}

// installDirIsOurs reports whether dir holds nothing but icore files, so it is safe to delete.
func installDirIsOurs(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		switch filepath.Base(e.Name()) {
		case "icore", "icore.exe", "icore.exe.old":
		default:
			return false
		}
	}
	return true
}
