package shell

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain lets the test binary stand in for icore: with SHELL_TEST_CHILD set it
// prints the arguments it was given and exits with the code they ask for.
func TestMain(m *testing.M) {
	if os.Getenv("SHELL_TEST_CHILD") == "1" {
		fmt.Printf("child ran: %s\n", strings.Join(os.Args[1:], " "))
		if strings.Contains(strings.Join(os.Args[1:], " "), "missing") {
			os.Exit(4)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type slowReader struct {
	mu     sync.Mutex
	chunks []string
	i      int
}

// Read hands over one keystroke group at a time, with a pause, like a person typing.
// Bubble Tea may have two readers waiting after it takes the terminal back (a plain
// reader cannot be cancelled), so reads are serialised.
func (r *slowReader) Read(p []byte) (int, error) {
	time.Sleep(900 * time.Millisecond)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.i >= len(r.chunks) {
		return 0, io.EOF
	}
	n := copy(p, r.chunks[r.i])
	r.i++
	return n, nil
}

// TestProgramRunsCommands drives the real Bubble Tea program: type a command, press
// Enter, let it hand the terminal to a child process, then leave with Ctrl-D.
func TestProgramRunsCommands(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	history := filepath.Join(t.TempDir(), "history")
	// After a command, a plain reader that Bubble Tea could not cancel may swallow the
	// next keystroke (a real console read is cancelled, so this is the harness only):
	// a space follows each command, harmless if it does arrive.
	in := &slowReader{chunks: []string{"doctor", "\r", " ", "run get missing", "\r", " ", "/use run abc-123", "\r", "run logs", "\r", " ", "\x04"}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err = Run(ctx, Options{
		Host:        fakeHost{},
		Executable:  exe,
		Env:         append(os.Environ(), "SHELL_TEST_CHILD=1"),
		HistoryPath: history,
		Stdin:       in,
		Stdout:      &out,
		Width:       100,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"child ran: doctor",
		"✓",
		"child ran: run get missing",
		"exit 4 · not found",
		"child ran: run logs abc-123", // the pinned run filled in
	} {
		if !strings.Contains(got, want) {
			t.Errorf("transcript lacks %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "child ran: doctor") > strings.Index(got, "child ran: run get missing") {
		t.Error("commands ran out of order")
	}
	h := loadHistory(history)
	if len(h) != 4 || h[0] != "doctor" || h[1] != "run get missing" || h[3] != "run logs" {
		t.Errorf("history: %q", h)
	}
}
