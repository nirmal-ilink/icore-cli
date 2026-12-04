package auth

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/nirmal-ilink/icore-cli/internal/core/paths"
)

// errLocked means another process holds the lock.
var errLocked = errors.New("locked")

// lockProfile serialises token refreshes for one profile across icore processes.
// Refresh tokens can be single use, so two processes refreshing at once could leave
// one of them holding a revoked token. It takes an OS file lock (flock on Unix,
// LockFileEx on Windows), which the OS releases if the process dies: no stale-lock
// guessing, and a lock can only be released by the process that holds it.
func lockProfile(ctx context.Context, profile string) (func(), error) {
	dir, err := paths.StateDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, "refresh-"+profile+".lock")
	if st, err := os.Lstat(p); err == nil && !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file; remove it", p)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- path under icore's state dir; profile names are validated
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		err := lockFile(f)
		if err == nil {
			return func() { _ = unlockFile(f); _ = f.Close() }, nil
		}
		if !errors.Is(err, errLocked) {
			_ = f.Close()
			return nil, fmt.Errorf("locking %s: %w", p, err)
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("another icore process is renewing the sign-in for profile %q; try again", profile)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
