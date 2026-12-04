//go:build !windows

package cli

import "os"

// removeBinary deletes the running binary; Unix allows unlinking a running file.
func removeBinary(exe string) ([]string, error) {
	if err := os.Remove(exe); err != nil {
		return nil, err
	}
	return []string{exe}, nil
}
