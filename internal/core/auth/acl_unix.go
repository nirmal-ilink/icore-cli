//go:build !windows

package auth

import "os"

// restrictToOwner makes a file readable and writable by its owner only.
func restrictToOwner(path string) error { return os.Chmod(path, 0o600) }
