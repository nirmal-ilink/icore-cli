package auth

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestRefreshLockIsExclusiveAcrossProcesses: a second process cannot take the lock
// while the first holds it, and gets it as soon as the first releases it.
func TestRefreshLockIsExclusiveAcrossProcesses(t *testing.T) {
	if os.Getenv("ICORE_LOCK_CHILD") == "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		if _, err := lockProfile(ctx, "p"); err == nil {
			os.Stdout.WriteString("GOT\n")
		} else {
			os.Stdout.WriteString("BLOCKED\n")
		}
		return
	}
	t.Setenv("ICORE_STATE_DIR", t.TempDir())
	child := func() string {
		cmd := exec.Command(os.Args[0], "-test.run=^TestRefreshLockIsExclusiveAcrossProcesses$")
		cmd.Env = append(os.Environ(), "ICORE_LOCK_CHILD=1")
		out, _ := cmd.Output()
		return string(out)
	}
	unlock, err := lockProfile(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	if got := child(); !strings.Contains(got, "BLOCKED") {
		t.Fatalf("second process while locked: %q", got)
	}
	unlock()
	if got := child(); !strings.Contains(got, "GOT") {
		t.Fatalf("second process after unlock: %q", got)
	}
}
