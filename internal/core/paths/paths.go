// Package paths resolves where icore keeps its config and state files.
//
//	config: $XDG_CONFIG_HOME/icore, else ~/.config/icore      (Windows: %APPDATA%\icore)
//	state:  $XDG_STATE_HOME/icore,  else ~/.local/state/icore (Windows: %LOCALAPPDATA%\icore)
//
// ICORE_CONFIG_DIR and ICORE_STATE_DIR override both, which tests rely on.
package paths

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// ConfigDir returns the directory that holds config.toml.
func ConfigDir() (string, error) {
	if d := os.Getenv("ICORE_CONFIG_DIR"); d != "" {
		return d, nil
	}
	if runtime.GOOS == "windows" {
		if d := os.Getenv("APPDATA"); d != "" {
			return filepath.Join(d, "icore"), nil
		}
		return "", errors.New("APPDATA is not set")
	}
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "icore"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "icore"), nil
}

// StateDir returns the directory for caches and bookkeeping (update checks, token fallback file).
func StateDir() (string, error) {
	if d := os.Getenv("ICORE_STATE_DIR"); d != "" {
		return d, nil
	}
	if runtime.GOOS == "windows" {
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "icore"), nil
		}
		return "", errors.New("LOCALAPPDATA is not set")
	}
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "icore"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "icore"), nil
}
