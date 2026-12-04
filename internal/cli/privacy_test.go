package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditCSVFormulasAreNeutralised(t *testing.T) {
	in := "\xef\xbb\xbfid,user,note\ne1,\"=HYPERLINK(\"\"http://x\"\")\",+1\ne2,@SUM(A1),-cmd\ne3,ok,\"multi\nline\"\n"
	out, err := neutraliseCSV([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{`'=HYPERLINK`, `'+1`, `'@SUM(A1)`, `'-cmd`, "\"multi\nline\""} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	if !strings.HasPrefix(s, "\xef\xbb\xbf") {
		t.Error("BOM dropped")
	}
	if n, _ := csvRows(out); n != 3 {
		t.Errorf("rows: %d", n)
	}
}

func TestJSONOutputEscapesC1Controls(t *testing.T) {
	var b bytes.Buffer
	app := &App{Stdout: &b, JSON: true}
	name := "evil" + string(rune(0x9b)) + "31m red " + string(rune(0x85))
	if err := app.print(map[string]string{"name": name}, nil); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(b.String(), 0x9b) || strings.ContainsRune(b.String(), 0x85) {
		t.Fatalf("raw C1 control in output: %q", b.String())
	}
	var back map[string]string
	if err := json.Unmarshal(b.Bytes(), &back); err != nil || back["name"] != name {
		t.Errorf("escaped JSON does not round-trip: %v %q", err, back["name"])
	}
}

// TestProjectProfileIsAnnounced: a .icore.toml that picks a profile is named on
// stderr, so a cloned repository cannot quietly switch you to another profile.
func TestProjectProfileIsAnnounced(t *testing.T) {
	srv := fixtureServer(t)
	setupEnv(t, srv.URL)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".icore.toml"), []byte("profile = \"default\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(wd) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runWith(t, "", "domain", "list", "--json")
	if code != 0 || !strings.Contains(errOut, `Using profile "default" from `) {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}
