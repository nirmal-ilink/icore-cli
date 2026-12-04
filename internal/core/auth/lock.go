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

// staleLock is how old a lock file must be before it is treated as abandoned
// (a process that crashed mid-refresh).
const staleLock = 60 * time.Second

// lockProfile serialises token refreshes for one profile across icore processes.
// Refresh tokens can be single use, so two processes refreshing at once could leave
// one of them holding a revoked token. The lock is a file created with O_EXCL.
func lockProfile(ctx context.Context, profile string) (func(), error) {
	dir, err := paths.StateDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, "refresh-"+profile+".lock")
	deadline := time.Now().Add(20 * time.Second)
	for {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- path under icore's state dir; profile names are validated
		if err == nil {
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			_ = f.Close()
			return func() { _ = os.Remove(p) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) > staleLock {
			_ = os.Remove(p)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("another icore process is renewing the sign-in for profile %q; try again (or delete %s if no icore is running)", profile, p)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
