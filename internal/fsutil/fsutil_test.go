package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f")
	if err := WriteAtomic(p, []byte("1"), 0o600, false); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(p, []byte("2"), 0o600, false); !errors.Is(err, ErrExists) {
		t.Errorf("overwrite without permission: %v", err)
	}
	if err := WriteAtomic(p, []byte("3"), 0o600, true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "3" {
		t.Errorf("content %q", b)
	}
	if err := WriteAtomic(dir, []byte("x"), 0o600, true); !errors.Is(err, ErrNotRegular) {
		t.Errorf("a folder was replaced: %v", err)
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "link")
		_ = os.Symlink(p, link)
		if err := WriteAtomic(link, []byte("x"), 0o600, true); !errors.Is(err, ErrNotRegular) {
			t.Errorf("wrote through a link: %v", err)
		}
		if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", st.Mode().Perm())
		}
	}
	if m, _ := filepath.Glob(filepath.Join(dir, ".icore-tmp-*")); len(m) != 0 {
		t.Errorf("temp files left: %v", m)
	}
}
