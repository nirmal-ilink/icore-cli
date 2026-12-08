package shell

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The history file: one command per line, newest last, readable only by you. Lines
// that look like they carry a secret are never written, and the file is cut back to
// the newest maxHistory lines when it grows past twice that.
const maxHistory = 1000

var secretLike = regexp.MustCompile(`(?i)(secret|token|password|passwd|bearer|api[_-]?key|dapi[0-9a-f]{8})`)

// keepInHistory reports whether a line may be stored.
func keepInHistory(line string) bool {
	line = strings.TrimSpace(line)
	return line != "" && len(line) <= 2000 && !secretLike.MatchString(line) && !strings.ContainsAny(line, "\r\n\x00")
}

// loadHistory reads the history file; a missing or unreadable file is an empty history.
func loadHistory(path string) []string {
	if path == "" {
		return nil
	}
	f, err := os.Open(path) // #nosec G304 -- the session's own file in icore's state directory
	if err != nil {
		return nil
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 4096), 64*1024)
	for sc.Scan() {
		if line := sc.Text(); keepInHistory(line) {
			lines = append(lines, line)
		}
	}
	if len(lines) > 2*maxHistory {
		lines = lines[len(lines)-maxHistory:]
		_ = rewriteHistory(path, lines)
	}
	return lines
}

// appendHistory adds one line to the file, creating it owner-only.
func appendHistory(path, line string) error {
	if path == "" || !keepInHistory(line) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) // #nosec G304 -- see loadHistory
	if err != nil {
		return err
	}
	_, err = f.WriteString(strings.TrimSpace(line) + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func rewriteHistory(path string, lines []string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
