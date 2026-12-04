//go:build e2e

// End-to-end tests: they run the BUILT icore binary against a live iCORE app.
//
//	go build -o icore ./cmd/icore
//	ICORE_E2E_BIN=$PWD/icore go test -tags e2e -v ./e2e/ -run . -timeout 60m
//
// They use the caller's normal configuration (profile, sign-in or ICORE_CLIENT_*).
// Writes touch eval data only and are undone or cleaned up by the test itself.
// Opt-in groups: ICORE_E2E_WRITES=review,run,connector,fullrun
package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/nirmal-ilink/icore-cli/internal/core/redact"
)

// Eval fixtures in the iCORE workspace (data_origin = eval).
const (
	smokeConnector = "7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1" // ER Smoke Test (mdm_eval)
	smokeEntity    = "92237bcf-8fb9-5212-89f5-3badea5cd258" // ER Benchmark - Smoke (mdm_eval)
)

type result struct {
	code   int
	stdout string
	stderr string
}

func icore(t *testing.T, stdin string, args ...string) result {
	t.Helper()
	bin := os.Getenv("ICORE_E2E_BIN")
	if bin == "" {
		t.Fatal("set ICORE_E2E_BIN to the built icore binary")
	}
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), "ICORE_NO_UPDATE_NOTIFIER=1")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	cmd.Stdin = strings.NewReader(stdin)
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("running icore: %v", err)
	}
	t.Logf("$ icore %s  -> exit %d | %s", strings.Join(args, " "), code, evidence(out.String(), errb.String()))
	return result{code, out.String(), errb.String()}
}

// ok runs a command that must succeed and decodes its JSON stdout into v (if not nil).
func ok(t *testing.T, v any, args ...string) result {
	t.Helper()
	r := icore(t, "", args...)
	if r.code != 0 {
		t.Fatalf("icore %v: exit %d\nstdout: %s\nstderr: %s", args, r.code, r.stdout, r.stderr)
	}
	if v != nil {
		if err := json.Unmarshal([]byte(r.stdout), v); err != nil {
			t.Fatalf("icore %v: stdout is not the expected JSON: %v\n%s", args, err, r.stdout)
		}
	}
	return r
}

func enabled(group string) bool {
	for _, g := range strings.Split(os.Getenv("ICORE_E2E_WRITES"), ",") {
		if strings.TrimSpace(g) == group {
			return true
		}
	}
	return false
}

func TestIdentity(t *testing.T) {
	var st map[string]any
	ok(t, &st, "auth", "status", "--json")
	if st["role"] == "" || st["email"] == "" {
		t.Fatalf("status: %v", st)
	}
	r := icore(t, "", "doctor", "--json")
	var rep struct {
		OK     bool `json:"ok"`
		Checks []struct{ Name, Status string }
	}
	if err := json.Unmarshal([]byte(r.stdout), &rep); err != nil {
		t.Fatal(err)
	}
	for _, c := range rep.Checks {
		if c.Status == "fail" {
			t.Fatalf("doctor check %s failed", c.Name)
		}
	}
}

func TestReadCommands(t *testing.T) {
	var cons []map[string]any
	ok(t, &cons, "connector", "list", "--origin", "eval", "--json")
	if len(cons) == 0 {
		t.Fatal("no eval connectors")
	}
	for _, c := range cons {
		if s, okk := c["settings"].(map[string]any); okk {
			for k, v := range s {
				if strings.Contains(fmt.Sprint(v), "•") || redact.IsSecretKey(k) {
					t.Fatalf("connector %v exposes a secret-like setting %s", c["id"], k)
				}
			}
		}
	}
	var con map[string]any
	ok(t, &con, "connector", "get", smokeConnector, "--json")
	if con["id"] != smokeConnector || con["origin"] != "eval" {
		t.Fatalf("connector get: %v", con)
	}
	if r := icore(t, "", "connector", "get", "00000000-0000-0000-0000-000000000000"); r.code != 4 {
		t.Fatalf("missing connector: exit %d, want 4", r.code)
	}

	var runs []map[string]any
	ok(t, &runs, "run", "list", "--origin", "eval", "--limit", "3", "--json")
	if len(runs) != 3 {
		t.Fatalf("run list --limit 3 returned %d", len(runs))
	}
	// Paging: page 2 of size 2 differs from page 1.
	var p1, p2 []map[string]any
	ok(t, &p1, "run", "list", "--limit", "2", "--page", "1", "--json")
	ok(t, &p2, "run", "list", "--limit", "2", "--page", "2", "--json")
	if p1[0]["id"] == p2[0]["id"] {
		t.Fatal("page 2 repeats page 1")
	}
	// More than one server page (max 100) when asked for 150.
	var many []map[string]any
	ok(t, &many, "run", "list", "--limit", "150", "--json")
	if len(many) != 150 {
		t.Fatalf("--limit 150 returned %d", len(many))
	}
	rid := runs[0]["id"].(string)
	var run map[string]any
	ok(t, &run, "run", "get", rid, "--json")
	if run["id"] != rid {
		t.Fatalf("run get: %v", run)
	}
	var logs []map[string]any
	ok(t, &logs, "run", "logs", rid, "--json")
	ids := ok(t, nil, "run", "list", "--limit", "2", "-q")
	if n := len(strings.Fields(ids.stdout)); n != 2 {
		t.Fatalf("-q printed %d ids", n)
	}

	var ents []map[string]any
	ok(t, &ents, "entity", "list", "--json")
	var ent map[string]any
	ok(t, &ent, "entity", "get", smokeEntity, "--json")
	if attrs, _ := ent["attributes"].([]any); len(attrs) == 0 {
		t.Fatal("entity has no attributes")
	}
	var gold []map[string]any
	ok(t, &gold, "golden", "list", "--entity", smokeEntity, "--limit", "2", "--json")
	if len(gold) > 0 {
		gid := gold[0]["id"].(string)
		var g map[string]any
		ok(t, &g, "golden", "get", gid, "--entity", smokeEntity, "--json")
		var ev map[string]any
		ok(t, &ev, "golden", "evidence", gid, "--entity", smokeEntity, "--json")
		if ev["goldenRecordId"] != gid {
			t.Fatalf("evidence for %s: %v", gid, ev["goldenRecordId"])
		}
	}

	var pairs []map[string]any
	ok(t, &pairs, "pair", "list", "--origin", "eval", "--category", "possible", "--limit", "2", "--json")
	if len(pairs) == 0 {
		t.Fatal("no eval pairs")
	}
	pid, prun := pairs[0]["id"].(string), pairs[0]["run_id"].(string)
	var pd map[string]any
	ok(t, &pd, "pair", "get", pid, "--run", prun, "--json")
	var v map[string]any
	ok(t, &v, "pair", "verdict", pid, "--run", prun, "--json")
	var stats map[string]any
	ok(t, &stats, "review", "stats", "--run", prun, "--json")
	var prev map[string]any
	ok(t, &prev, "review", "bulk", "--run", prun, "--category", "possible", "--decision", "rejected", "--dry-run", "--json")
	if prev["dry_run"] != true || prev["result"] != nil {
		t.Fatalf("bulk dry run wrote something: %v", prev)
	}

	var metrics map[string]any
	ok(t, &metrics, "metrics", "--json")
	for _, m := range []string{"kpi-records", "kpi-gold", "match-status", "origin-summary"} {
		if _, found := metrics[m]; !found {
			t.Fatalf("metrics missing %s", m)
		}
	}
	var audit []map[string]any
	ok(t, &audit, "audit", "list", "--limit", "3", "--json")
	exp := ok(t, nil, "audit", "export", "--since", time.Now().AddDate(0, 0, -7).Format("2006-01-02"), "--file", "-")
	if !strings.Contains(exp.stdout, "Time (UTC)") {
		t.Fatal("audit export has no CSV header")
	}
	var doms []map[string]any
	ok(t, &doms, "domain", "list", "--json")
}

func TestConnectorTestOnEvalConnector(t *testing.T) {
	if !enabled("connector") && !enabled("review") && !enabled("run") {
		t.Skip("set ICORE_E2E_WRITES")
	}
	var res map[string]any
	ok(t, &res, "connector", "test", smokeConnector, "--json")
	if res["success"] != true {
		t.Fatalf("connection test: %v", res)
	}
}

// sweepE2EConnectors deletes connectors this suite created (name prefix and tag), if any survived.
func sweepE2EConnectors(t *testing.T) {
	t.Helper()
	var cons []map[string]any
	ok(t, &cons, "connector", "list", "--json")
	for _, c := range cons {
		name, _ := c["name"].(string)
		tags := fmt.Sprint(c["tags"])
		if strings.HasPrefix(name, "icore-cli e2e ") && strings.Contains(tags, "icore-cli-e2e") {
			icore(t, "", "connector", "delete", c["id"].(string), "--yes")
		}
	}
}

func TestConnectorCreateTestDelete(t *testing.T) {
	if !enabled("connector") {
		t.Skip("set ICORE_E2E_WRITES=connector")
	}
	sweepE2EConnectors(t)
	t.Cleanup(func() { sweepE2EConnectors(t) })
	name := "icore-cli e2e " + time.Now().UTC().Format("20060102T150405")
	spec := fmt.Sprintf(`{"type":"databricks","name":%q,"domain":"healthcare","description":"TEMPORARY: icore CLI end-to-end test, deleted by the test",
"tags":["icore-cli-e2e"],"settings":{"host":"adb-7405615067070380.0.azuredatabricks.net","httpPath":"/sql/1.0/warehouses/793366e87c788ab4","catalog":"unity_catalog2"},
"tables":[{"schema":"mdm_eval","table":"er_smoke_source","load_type":"full"}]}`, name)
	f := t.TempDir() + "/spec.json"
	if err := os.WriteFile(f, []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ICORE_E2E_DUMMY_SECRET", "icore-cli-e2e-not-a-real-token")
	var created map[string]string
	ok(t, &created, "connector", "create", "-f", f, "--secret-env", "ICORE_E2E_DUMMY_SECRET", "--json")
	id := created["id"]
	if id == "" {
		t.Fatalf("create: %v", created)
	}
	deleted := false
	t.Cleanup(func() {
		if !deleted {
			icore(t, "", "connector", "delete", id, "--yes")
		}
	})
	var got map[string]any
	ok(t, &got, "connector", "get", id, "--json")
	if got["name"] != name || got["type"] != "databricks" {
		t.Fatalf("get after create: %v", got)
	}
	if s, _ := got["settings"].(map[string]any); s["token"] != nil {
		t.Fatal("token visible after create")
	}
	var tr map[string]any
	ok(t, &tr, "connector", "test", id, "--json")
	if tr["success"] != true {
		t.Fatalf("test of the new connector: %v", tr)
	}
	ok(t, nil, "connector", "delete", id, "--yes", "--json")
	deleted = true
	if r := icore(t, "", "connector", "get", id); r.code != 4 {
		t.Fatalf("after delete: exit %d, want 4", r.code)
	}
}

// pendingPossible returns pending possible-match pairs of an eval run.
func pendingPossible(t *testing.T, n int) []map[string]any {
	t.Helper()
	var pairs []map[string]any
	ok(t, &pairs, "pair", "list", "--origin", "eval", "--category", "possible", "--status", "pending", "--limit", "50", "--json")
	byRun := map[string][]map[string]any{}
	for _, p := range pairs {
		if p["origin"] != "eval" {
			t.Fatalf("refusing to write: pair %v has origin %v, not eval", p["id"], p["origin"])
		}
		byRun[p["run_id"].(string)] = append(byRun[p["run_id"].(string)], p)
	}
	for _, ps := range byRun {
		if len(ps) >= n {
			return ps[:n]
		}
	}
	t.Skipf("no eval run with %d pending possible pairs", n)
	return nil
}

func TestPairResolveAndUndo(t *testing.T) {
	if !enabled("review") {
		t.Skip("set ICORE_E2E_WRITES=review")
	}
	p := pendingPossible(t, 1)[0]
	id, run, qi := p["id"].(string), p["run_id"].(string), p["queue_item_id"].(string)
	var d map[string]any
	ok(t, &d, "pair", "resolve", id, "--decision", "deferred", "--run", run, "--queue-item", qi, "--notes", "icore CLI e2e test; undone immediately", "--json")
	decisionID, _ := d["decision_id"].(string)
	if decisionID == "" || d["decision"] != "deferred" {
		t.Fatalf("resolve: %v", d)
	}
	undone := false
	t.Cleanup(func() {
		if !undone {
			icore(t, "", "pair", "undo", id, "--decision-id", decisionID, "--run", run, "--queue-item", qi)
		}
	})
	var after map[string]any
	ok(t, &after, "pair", "get", id, "--run", run, "--json")
	if after["steward_decision"] != "deferred" {
		t.Fatalf("after resolve the pair shows %v", after["steward_decision"])
	}
	var u map[string]any
	ok(t, &u, "pair", "undo", id, "--decision-id", decisionID, "--run", run, "--queue-item", qi, "--json")
	undone = true
	ok(t, &after, "pair", "get", id, "--run", run, "--json")
	if s := after["steward_decision"]; s != "" && s != nil && s != "pending" {
		t.Fatalf("after undo the pair shows %v", s)
	}
	// Undoing again is a conflict, not a silent success.
	if r := icore(t, "", "pair", "undo", id, "--decision-id", decisionID, "--run", run, "--queue-item", qi); r.code != 5 && r.code != 4 {
		t.Fatalf("second undo: exit %d, want 5 (conflict)", r.code)
	}
}

func TestReviewBulkApplyAndUndo(t *testing.T) {
	if !enabled("review") {
		t.Skip("set ICORE_E2E_WRITES=review")
	}
	ps := pendingPossible(t, 2)
	run := ps[0]["run_id"].(string)
	qis := ps[0]["queue_item_id"].(string) + "," + ps[1]["queue_item_id"].(string)
	var prev map[string]any
	ok(t, &prev, "review", "bulk", "--run", run, "--queue-items", qis, "--decision", "deferred", "--dry-run", "--json")
	if m := prev["preview"].(map[string]any)["matched"]; m != float64(2) {
		t.Fatalf("preview matched %v, want 2", m)
	}
	if r := icore(t, "", "review", "bulk", "--run", run, "--queue-items", qis, "--decision", "deferred"); r.code != 2 {
		t.Fatalf("bulk without --yes and no terminal: exit %d, want 2", r.code)
	}
	var res map[string]any
	ok(t, &res, "review", "bulk", "--run", run, "--queue-items", qis, "--decision", "deferred", "--notes", "icore CLI e2e test; undone immediately", "--yes", "--json")
	result := res["result"].(map[string]any)
	reqID := result["request_id"].(string)
	if result["written"] != float64(2) {
		t.Fatalf("bulk wrote %v", result["written"])
	}
	undone := false
	t.Cleanup(func() {
		if !undone {
			icore(t, "", "review", "bulk-undo", reqID, "--run", run, "--queue-items", qis, "--yes")
		}
	})
	var u map[string]any
	ok(t, &u, "review", "bulk-undo", reqID, "--run", run, "--queue-items", qis, "--yes", "--json")
	undone = true
	if u["undone"] != float64(2) {
		t.Fatalf("bulk-undo undid %v", u["undone"])
	}
	for _, p := range ps {
		var after map[string]any
		ok(t, &after, "pair", "get", p["id"].(string), "--run", run, "--json")
		if s := after["steward_decision"]; s != "" && s != nil && s != "pending" {
			t.Fatalf("after bulk-undo %s shows %v", p["id"], s)
		}
	}
}

// requireEvalSmoke refuses to start runs unless the fixtures are the eval smoke data.
func requireEvalSmoke(t *testing.T) {
	t.Helper()
	var ent, con map[string]any
	ok(t, &ent, "entity", "get", smokeEntity, "--json")
	ok(t, &con, "connector", "get", smokeConnector, "--json")
	if !strings.Contains(ent["name"].(string), "mdm_eval") || con["origin"] != "eval" {
		t.Fatalf("refusing: %s / %s are not the eval smoke fixtures", smokeEntity, smokeConnector)
	}
}

func TestRunStartAndCancel(t *testing.T) {
	if !enabled("run") {
		t.Skip("set ICORE_E2E_WRITES=run")
	}
	requireEvalSmoke(t)
	var started map[string]any
	r := icore(t, "", "run", "start", "--connector", smokeConnector, "--entity", smokeEntity, "--name", "icore-cli e2e start+cancel", "--json")
	if r.code == 5 {
		t.Skip("a run is already active on the smoke entity; not interfering with it")
	}
	if r.code != 0 {
		t.Fatalf("run start: exit %d %s %s", r.code, r.stdout, r.stderr)
	}
	if err := json.Unmarshal([]byte(r.stdout), &started); err != nil || started["run_id"] == nil {
		t.Fatalf("run start output %q: %v", r.stdout, err)
	}
	id := started["run_id"].(string)
	t.Cleanup(func() { icore(t, "", "run", "cancel", id, "--yes") })
	// A second start on the same entity must be refused with a conflict (exit 5).
	if r := icore(t, "", "run", "start", "--connector", smokeConnector, "--entity", smokeEntity, "--json"); r.code != 5 {
		var second map[string]any
		if json.Unmarshal([]byte(r.stdout), &second) == nil && second["run_id"] != nil {
			icore(t, "", "run", "cancel", second["run_id"].(string), "--yes")
		}
		t.Fatalf("second start: exit %d, want 5", r.code)
	}
	var c map[string]any
	ok(t, &c, "run", "cancel", id, "--yes", "--json")
	r = icore(t, "", "run", "wait", id, "--timeout", "10m", "--json")
	var d map[string]any
	_ = json.Unmarshal([]byte(r.stdout), &d)
	if d["status"] != "cancelled" || r.code != 1 {
		t.Fatalf("after cancel: status %v exit %d (want cancelled, exit 1)", d["status"], r.code)
	}
}

func TestRunFullSmokeWithWait(t *testing.T) {
	if !enabled("fullrun") {
		t.Skip("set ICORE_E2E_WRITES=fullrun")
	}
	requireEvalSmoke(t)
	r := icore(t, "", "run", "start", "--connector", smokeConnector, "--entity", smokeEntity, "--name", "icore-cli e2e full run", "--wait", "--timeout", "40m", "--json")
	var d map[string]any
	_ = json.Unmarshal([]byte(r.stdout), &d)
	if r.code != 0 || d["status"] != "succeeded" {
		t.Fatalf("full run: exit %d status %v\n%s", r.code, d["status"], r.stderr)
	}
	stages, _ := d["stages"].([]any)
	if len(stages) == 0 {
		t.Fatal("no stages reported")
	}
	var logs []map[string]any
	ok(t, &logs, "run", "logs", d["id"].(string), "--json")
	if len(logs) == 0 {
		t.Fatal("no logs for a finished run")
	}
}

// evidence is a short, redacted excerpt of a command's output for the verification
// report: the first non-empty line of stdout (or stderr), tokens and secrets removed.
func evidence(stdout, stderr string) string {
	text := stdout
	if strings.TrimSpace(text) == "" {
		text = stderr
	}
	var parts []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" && l != "{" && l != "[" {
			parts = append(parts, l)
		}
		if len(strings.Join(parts, " ")) > 110 {
			break
		}
	}
	line := redact.Personal(strings.Join(parts, " "))
	if strings.Contains(line, "access_token") {
		line = `"access_token": [REDACTED]`
	}
	if len(line) > 120 {
		line = line[:120] + "..."
	}
	return line
}
