package release

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// InstallMethod says how the running binary was installed, which decides how it upgrades.
type InstallMethod string

const (
	MethodScript   InstallMethod = "script"   // install.sh / install.ps1 / direct download
	MethodHomebrew InstallMethod = "homebrew" // brew install
	MethodNPM      InstallMethod = "npm"      // npm / npx wrapper
)

// DetectInstallMethod infers the install method from the executable's real path.
func DetectInstallMethod(exe string) InstallMethod {
	// Normalise both separators by hand: filepath.ToSlash is a no-op for '\' on Unix.
	p := strings.ReplaceAll(strings.ToLower(exe), `\`, "/")
	switch {
	case strings.Contains(p, "/cellar/") || strings.Contains(p, "/homebrew/") || strings.Contains(p, "/linuxbrew/"):
		return MethodHomebrew
	case strings.Contains(p, "/node_modules/"):
		return MethodNPM
	default:
		return MethodScript
	}
}

// UpgradeHint is the command that upgrades a package-manager install.
func UpgradeHint(m InstallMethod) string {
	switch m {
	case MethodHomebrew:
		return "brew upgrade icore"
	case MethodNPM:
		return "npm install -g " + NPMPackage + "@latest"
	default:
		return "icore upgrade"
	}
}

// Executable returns the resolved path of the running binary.
func Executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

// ReplaceExecutable atomically swaps the binary at exe for newBinary.
//
// The new file is written next to the old one (same filesystem, so the rename is
// atomic) and only renamed over it once fully written and made executable. Windows
// cannot overwrite a running .exe, so there the old file is first renamed to
// <exe>.old, which CleanupOld removes on a later run.
func ReplaceExecutable(exe string, newBinary []byte) error {
	dir := filepath.Dir(exe)
	tmp, err := os.CreateTemp(dir, ".icore-upgrade-*")
	if err != nil {
		return fmt.Errorf("cannot write to %s (%w); reinstall with the install script or run with permission to that folder", dir, err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(newBinary); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Chmod(tmpName, 0o755); err != nil { // #nosec G302 -- an executable must be executable
		cleanup()
		return err
	}
	if runtime.GOOS == "windows" {
		old := exe + ".old"
		_ = os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			cleanup()
			return err
		}
		if err := os.Rename(tmpName, exe); err != nil {
			_ = os.Rename(old, exe) // put the working binary back
			cleanup()
			return err
		}
		return nil
	}
	if err := os.Rename(tmpName, exe); err != nil {
		cleanup()
		return err
	}
	return nil
}

// CleanupOld removes a leftover <exe>.old from a previous Windows upgrade.
func CleanupOld() {
	if runtime.GOOS != "windows" {
		return
	}
	if exe, err := Executable(); err == nil {
		_ = os.Remove(exe + ".old")
	}
}
