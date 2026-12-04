package release

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeVersion(t *testing.T) {
	for in, want := range map[string]string{"1.2.3": "v1.2.3", "v0.1.0": "v0.1.0", "v1.0.0-alpha.1": "v1.0.0-alpha.1"} {
		got, err := NormalizeVersion(in)
		if err != nil || got != want {
			t.Errorf("NormalizeVersion(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "latest", "v1", "1.2.3; rm -rf /", "../v1.2.3"} {
		if _, err := NormalizeVersion(bad); err == nil {
			t.Errorf("NormalizeVersion(%q) accepted a bad version", bad)
		}
	}
}

func TestNewer(t *testing.T) {
	cases := []struct {
		cand, cur string
		want      bool
	}{
		{"v0.2.0", "v0.1.0", true},
		{"v0.1.0", "v0.1.0", false},
		{"v0.1.0", "v0.2.0", false},
		{"v1.0.0", "v1.0.0-alpha.1", true},
		{"v0.2.0", "dev", false}, // dev builds are never nagged
		{"garbage", "v0.1.0", false},
	}
	for _, c := range cases {
		if got := Newer(c.cand, c.cur); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.cand, c.cur, got, c.want)
		}
	}
}

func TestAssetName(t *testing.T) {
	if got := AssetName("v1.2.3", "linux", "arm64"); got != "icore_1.2.3_linux_arm64.tar.gz" {
		t.Errorf("linux asset = %q", got)
	}
	if got := AssetName("v1.2.3", "windows", "amd64"); got != "icore_1.2.3_windows_amd64.zip" {
		t.Errorf("windows asset = %q", got)
	}
}

func TestExpectedChecksum(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	body := []byte(sum + "  icore_1.0.0_linux_amd64.tar.gz\n" + strings.Repeat("cd", 32) + " *icore_1.0.0_windows_amd64.zip\n")
	if got, err := ExpectedChecksum(body, "icore_1.0.0_linux_amd64.tar.gz"); err != nil || got != sum {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := ExpectedChecksum(body, "icore_1.0.0_windows_amd64.zip"); err != nil {
		t.Fatalf("binary-mode line not parsed: %v", err)
	}
	if _, err := ExpectedChecksum(body, "missing.tar.gz"); err == nil {
		t.Fatal("missing entry accepted")
	}
	if _, err := ExpectedChecksum([]byte("zz  a.tar.gz\n"), "a.tar.gz"); err == nil {
		t.Fatal("malformed checksum accepted")
	}
}

func tarGz(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct {
		n string
		b []byte
	}{{"README.md", []byte("readme")}, {name, content}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.n, Mode: 0o755, Size: int64(len(f.b)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(f.b); err != nil {
			t.Fatal(err)
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func zipOf(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(content)
	zw.Close()
	return buf.Bytes()
}

func TestExtractBinary(t *testing.T) {
	got, err := ExtractBinary(tarGz(t, "icore", []byte("ELF")), "icore_1.0.0_linux_amd64.tar.gz")
	if err != nil || string(got) != "ELF" {
		t.Fatalf("tar: %q %v", got, err)
	}
	got, err = ExtractBinary(zipOf(t, "icore.exe", []byte("MZ")), "icore_1.0.0_windows_amd64.zip")
	if err != nil || string(got) != "MZ" {
		t.Fatalf("zip: %q %v", got, err)
	}
	if _, err := ExtractBinary(tarGz(t, "other", []byte("x")), "a.tar.gz"); err == nil {
		t.Fatal("archive without icore accepted")
	}
}

// fakeReleases serves the GitHub Releases layout for one version.
func fakeReleases(t *testing.T, version string, assets map[string][]byte, sums map[string]string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/tag/"+version, http.StatusFound)
	})
	mux.HandleFunc("/download/"+version+"/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		for name, sum := range sums {
			fmt.Fprintf(w, "%s  %s\n", sum, name)
		}
	})
	mux.HandleFunc("/download/"+version+"/checksums.txt.sigstore.json", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"fake":"bundle"}`))
	})
	for name, body := range assets {
		b := body
		mux.HandleFunc("/download/"+version+"/"+name, func(w http.ResponseWriter, r *http.Request) { w.Write(b) })
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func sha(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func TestLatestAndDownload(t *testing.T) {
	archive := tarGz(t, "icore", []byte("new-binary"))
	asset := AssetName("v0.2.0", "linux", "amd64")
	srv := fakeReleases(t, "v0.2.0", map[string][]byte{asset: archive}, map[string]string{asset: sha(archive)})
	c := &Client{Base: srv.URL, HTTP: srv.Client(), UserAgent: "test", Verify: acceptAll}

	latest, err := c.Latest(context.Background())
	if err != nil || latest != "v0.2.0" {
		t.Fatalf("Latest = %q, %v", latest, err)
	}
	got, name, err := c.Download(context.Background(), "v0.2.0", "linux", "amd64")
	if err != nil || name != asset || !bytes.Equal(got, archive) {
		t.Fatalf("Download = %d bytes, %q, %v", len(got), name, err)
	}
}

func TestDownloadRejectsTamperedArchive(t *testing.T) {
	archive := tarGz(t, "icore", []byte("evil"))
	asset := AssetName("v0.2.0", "linux", "amd64")
	srv := fakeReleases(t, "v0.2.0", map[string][]byte{asset: archive}, map[string]string{asset: strings.Repeat("0", 64)})
	c := &Client{Base: srv.URL, HTTP: srv.Client(), UserAgent: "test", Verify: acceptAll}
	got, _, err := c.Download(context.Background(), "v0.2.0", "linux", "amd64")
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") || got != nil {
		t.Fatalf("tampered archive: got %d bytes, err %v", len(got), err)
	}
}

// acceptAll stands in for Sigstore in tests of the download path; the real verifier
// is exercised by TestSigstoreVerifierAgainstPublishedRelease.
func acceptAll(_, _ []byte) error { return nil }

func TestDownloadRefusesBadSignature(t *testing.T) {
	archive := tarGz(t, "icore", []byte("bin"))
	asset := AssetName("v0.2.0", "linux", "amd64")
	srv := fakeReleases(t, "v0.2.0", map[string][]byte{asset: archive}, map[string]string{asset: sha(archive)})
	c := &Client{Base: srv.URL, HTTP: srv.Client(), UserAgent: "test", Verify: func(_, _ []byte) error { return fmt.Errorf("bad signature") }}
	if got, _, err := c.Download(context.Background(), "v0.2.0", "linux", "amd64"); err == nil || got != nil || !strings.Contains(err.Error(), "bad signature") {
		t.Fatalf("bad signature accepted: %v", err)
	}
	c.Verify = nil
	if _, _, err := c.Download(context.Background(), "v0.2.0", "linux", "amd64"); err == nil {
		t.Fatal("download without a verifier accepted")
	}
}

func TestBaseRequiresHTTPS(t *testing.T) {
	t.Setenv("ICORE_RELEASES_URL", "http://mirror.example.com")
	if _, err := Base(); err == nil {
		t.Fatal("plain http mirror accepted")
	}
	t.Setenv("ICORE_RELEASES_URL", "http://127.0.0.1:8765")
	if _, err := Base(); err != nil {
		t.Fatalf("loopback mirror refused: %v", err)
	}
}

func TestLatestWithoutReleases(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	c := &Client{Base: srv.URL, HTTP: srv.Client(), UserAgent: "test", Verify: acceptAll}
	if _, err := c.Latest(context.Background()); err == nil {
		t.Fatal("expected an error when no release exists")
	}
}

func TestReplaceExecutable(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "icore")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceExecutable(exe, []byte("new")); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(exe)
	if string(b) != "new" {
		t.Fatalf("content = %q", b)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".icore-upgrade-") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

func TestDetectInstallMethod(t *testing.T) {
	cases := map[string]InstallMethod{
		"/opt/homebrew/Cellar/icore/0.1.0/bin/icore":                     MethodHomebrew,
		"/home/linuxbrew/.linuxbrew/Cellar/icore/0.1.0/bin/icore":        MethodHomebrew,
		`C:\Users\a\AppData\Roaming\npm\node_modules\@x\icore\icore.exe`: MethodNPM,
		"/home/a/.local/bin/icore":                                       MethodScript,
	}
	for p, want := range cases {
		if got := DetectInstallMethod(p); got != want {
			t.Errorf("%s: got %s want %s", p, got, want)
		}
	}
}

func TestNoticeDisabledInCI(t *testing.T) {
	t.Setenv("ICORE_NO_UPDATE_NOTIFIER", "")
	for _, k := range ciEnvVars {
		t.Setenv(k, "")
	}
	if NoticeDisabled() {
		t.Fatal("disabled with no CI variables set")
	}
	t.Setenv("GITHUB_ACTIONS", "true")
	if !NoticeDisabled() {
		t.Fatal("not disabled in GitHub Actions")
	}
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("ICORE_NO_UPDATE_NOTIFIER", "1")
	if !NoticeDisabled() {
		t.Fatal("ICORE_NO_UPDATE_NOTIFIER=1 ignored")
	}
}

func TestNotifierUsesFreshCacheWithoutNetwork(t *testing.T) {
	t.Setenv("ICORE_NO_UPDATE_NOTIFIER", "")
	for _, k := range ciEnvVars {
		t.Setenv(k, "")
	}
	dir := t.TempDir()
	n := &Notifier{statePath: filepath.Join(dir, "update-check.json")}
	n.write(checkState{CheckedAt: nowUTC(), Latest: "v9.9.9"})
	// A client pointing nowhere proves the cached answer is used without a request.
	c := &Client{Base: "http://127.0.0.1:1", HTTP: http.DefaultClient, UserAgent: "test", Verify: acceptAll}
	got := StartNotifier(dir, "v0.1.0", c).Result()
	if got != "v9.9.9" {
		t.Fatalf("Result = %q", got)
	}
	if StartNotifier(dir, "dev", c) != nil {
		t.Fatal("dev builds must not get a notifier")
	}
}

func TestDownloaderRefusesPlainHTTPRedirectsAndOversizeEntries(t *testing.T) {
	mk := func(u string) *http.Request { r, _ := http.NewRequest("GET", u, nil); return r }
	if httpsRedirectsOnly(mk("http://evil.example/x"), nil) == nil {
		t.Error("redirect to http accepted")
	}
	if httpsRedirectsOnly(mk("https://objects.githubusercontent.com/x"), nil) != nil {
		t.Error("https redirect refused")
	}
	if httpsRedirectsOnly(mk("http://127.0.0.1:9/x"), nil) != nil {
		t.Error("loopback test mirror refused")
	}
	if _, err := readAllMax(strings.NewReader("12345"), 4); err == nil {
		t.Error("oversize entry truncated instead of refused")
	}
	if b, err := readAllMax(strings.NewReader("1234"), 4); err != nil || string(b) != "1234" {
		t.Errorf("exact size: %v %q", err, b)
	}
}

func TestTelemetryOffStopsTheReleaseCheck(t *testing.T) {
	for _, k := range ciEnvVars {
		t.Setenv(k, "")
	}
	t.Setenv("ICORE_NO_UPDATE_NOTIFIER", "")
	for v, off := range map[string]bool{"0": true, "false": true, "OFF": true, "no": true, "1": false, "": false} {
		t.Setenv("ICORE_TELEMETRY", v)
		if TelemetryOff() != off || NoticeDisabled() != off {
			t.Errorf("ICORE_TELEMETRY=%q: off=%v notice disabled=%v", v, TelemetryOff(), NoticeDisabled())
		}
	}
}
