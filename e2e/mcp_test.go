//go:build e2e

package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpClient starts the BUILT binary as `icore mcp serve <flags>` over stdio, the way
// an MCP client does, and connects to it. Anything but MCP on its stdout breaks this.
func mcpClient(t *testing.T, flags ...string) *mcp.ClientSession {
	t.Helper()
	bin := os.Getenv("ICORE_E2E_BIN")
	if bin == "" {
		t.Fatal("set ICORE_E2E_BIN to the built icore binary")
	}
	cmd := exec.Command(bin, append([]string{"mcp", "serve"}, flags...)...)
	cmd.Env = append(os.Environ(), "ICORE_NO_UPDATE_NOTIFIER=1")
	cmd.Stderr = testLogWriter{t}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	t.Cleanup(cancel)
	c := mcp.NewClient(&mcp.Implementation{Name: "icore-e2e", Version: "0"}, nil)
	cs, err := c.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connecting to icore mcp serve: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

type testLogWriter struct{ t *testing.T }

func (w testLogWriter) Write(p []byte) (int, error) {
	w.t.Logf("server stderr: %s", strings.TrimSpace(string(p)))
	return len(p), nil
}

// call runs a tool that must succeed and returns its structured result.
func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) map[string]any {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if res.IsError {
		t.Fatalf("%s: tool error: %s", name, text(res))
	}
	b, _ := json.Marshal(res.StructuredContent)
	t.Logf("mcp %s %v -> ok | %s", name, args, evidence(string(b), ""))
	return plain(t, res.StructuredContent).(map[string]any)
}

func text(r *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func plain(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMCPStdioReadTools(t *testing.T) {
	cs := mcpClient(t)
	n := 0
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("read-only server offers %s", tool.Name)
		}
		n++
	}
	if n != 18 {
		t.Errorf("%d tools on a read-only server, want 18", n)
	}

	who := call(t, cs, "icore_whoami", nil)
	var st map[string]any
	ok(t, &st, "auth", "status", "--json")
	if who["email"] != st["email"] || who["role"] != st["role"] || who["write_tools_enabled"] != false {
		t.Errorf("whoami %v vs auth status %v", who, st)
	}

	// Live parity: the MCP result equals the CLI's --json for the same object.
	con := call(t, cs, "icore_get_connector", map[string]any{"connector_id": smokeConnector})
	var cliCon any
	ok(t, &cliCon, "connector", "get", smokeConnector, "--json")
	if !reflect.DeepEqual(con, plain(t, cliCon)) {
		t.Errorf("icore_get_connector differs from connector get --json")
	}
	if con["origin"] != "eval" {
		t.Fatalf("smoke connector origin %v", con["origin"])
	}
	ent := call(t, cs, "icore_get_entity", map[string]any{"entity_id": smokeEntity})
	if !strings.Contains(ent["name"].(string), "mdm_eval") {
		t.Errorf("entity %v", ent["name"])
	}

	runs := call(t, cs, "icore_list_runs", map[string]any{"origin": "eval", "limit": 2})
	items := runs["items"].([]any)
	if len(items) == 0 || runs["total"].(float64) < 1 {
		t.Fatalf("runs: %v", runs)
	}
	runID := items[0].(map[string]any)["id"].(string)
	run := call(t, cs, "icore_get_run", map[string]any{"run_id": runID})
	if run["id"] != runID {
		t.Errorf("get_run returned %v", run["id"])
	}
	call(t, cs, "icore_get_run_logs", map[string]any{"run_id": runID, "limit": 5})

	pairs := call(t, cs, "icore_list_pairs", map[string]any{"origin": "eval", "category": "possible", "limit": 3})
	for _, p := range pairs["items"].([]any) {
		if p.(map[string]any)["origin"] != "eval" {
			t.Fatalf("origin filter leaked %v", p)
		}
	}
	if ps := pairs["items"].([]any); len(ps) > 0 {
		p := ps[0].(map[string]any)
		call(t, cs, "icore_get_pair", map[string]any{"pair_id": p["id"], "run_id": p["run_id"]})
	}
	call(t, cs, "icore_review_stats", map[string]any{"origin": "eval"})
	call(t, cs, "icore_list_golden_records", map[string]any{"entity_id": smokeEntity, "limit": 2})
	call(t, cs, "icore_get_metrics", map[string]any{"metrics": []any{"kpi-records"}})
	call(t, cs, "icore_list_domains", nil)
	call(t, cs, "icore_list_entities", map[string]any{"limit": 5})
	cons := call(t, cs, "icore_list_connectors", map[string]any{"limit": 5})
	if cons["total"].(float64) < 1 {
		t.Errorf("connectors: %v", cons)
	}

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "icore_get_entity", Arguments: map[string]any{"entity_id": "00000000-0000-0000-0000-000000000000"}})
	if err != nil || !res.IsError || !strings.Contains(text(res), `"not_found"`) {
		t.Errorf("missing entity: %v %s", err, text(res))
	}
	// A write tool does not exist on this server.
	if res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "icore_start_run", Arguments: map[string]any{"connector_id": smokeConnector}}); err == nil && !res.IsError {
		t.Fatal("icore_start_run ran on a read-only server")
	}
}

func TestMCPStdioResolveAndUndoOnEval(t *testing.T) {
	if !enabled("review") {
		t.Skip("set ICORE_E2E_WRITES=review")
	}
	p := pendingPossible(t, 1)[0]
	id, run, qi := p["id"].(string), p["run_id"].(string), p["queue_item_id"].(string)
	cs := mcpClient(t, "--allow-write")

	if res, _ := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "icore_resolve_pair",
		Arguments: map[string]any{"pair_id": id, "decision": "rejected", "run_id": run, "confirm": true}}); res == nil || !res.IsError {
		t.Fatal("the write tier recorded a rejected decision")
	}
	d := call(t, cs, "icore_resolve_pair", map[string]any{"pair_id": id, "decision": "deferred", "run_id": run,
		"queue_item_id": qi, "notes": "icore MCP e2e test; undone immediately"})
	decisionID, _ := d["decision_id"].(string)
	undone := false
	t.Cleanup(func() {
		if !undone && decisionID != "" {
			icore(t, "", "pair", "undo", id, "--decision-id", decisionID, "--run", run, "--queue-item", qi)
		}
	})
	if decisionID == "" || d["decision"] != "deferred" {
		t.Fatalf("resolve: %v", d)
	}
	var after map[string]any
	ok(t, &after, "pair", "get", id, "--run", run, "--json")
	if after["steward_decision"] != "deferred" {
		t.Fatalf("after resolve the pair shows %v", after["steward_decision"])
	}
	call(t, cs, "icore_undo_decision", map[string]any{"pair_id": id, "decision_id": decisionID, "run_id": run, "queue_item_id": qi})
	undone = true
	ok(t, &after, "pair", "get", id, "--run", run, "--json")
	if s := after["steward_decision"]; s != "" && s != nil && s != "pending" {
		t.Fatalf("after undo the pair shows %v", s)
	}
}

func TestMCPStdioConnectorTestOnEval(t *testing.T) {
	if !enabled("connector") && !enabled("review") && !enabled("run") {
		t.Skip("set ICORE_E2E_WRITES")
	}
	cs := mcpClient(t, "--allow-write")
	res := call(t, cs, "icore_test_connector", map[string]any{"connector_id": smokeConnector})
	if res["success"] != true {
		t.Fatalf("connection test: %v", res)
	}
}

// TestMCPHTTPLoopback starts the streamable HTTP transport on a free loopback port
// and checks the bearer token is required.
func TestMCPHTTPLoopback(t *testing.T) {
	bin := os.Getenv("ICORE_E2E_BIN")
	if bin == "" {
		t.Fatal("set ICORE_E2E_BIN")
	}
	if r := icore(t, "", "mcp", "serve", "--http", "0.0.0.0:8765"); r.code != 2 {
		t.Fatalf("a non-loopback address: exit %d", r.code)
	}
	cmd := exec.Command(bin, "mcp", "serve", "--http", "127.0.0.1:0")
	cmd.Env = append(os.Environ(), "ICORE_NO_UPDATE_NOTIFIER=1", "ICORE_MCP_TOKEN=")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	sc := bufio.NewScanner(stderr)
	var url, token string
	for (url == "" || token == "") && sc.Scan() {
		line := sc.Text()
		if rest, ok := strings.CutPrefix(line, "icore MCP server on "); ok {
			url = rest
		}
		if rest, ok := strings.CutPrefix(line, "Bearer token: in "); ok {
			file, _, _ := strings.Cut(rest, " (")
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("token file: %v", err)
			}
			token = strings.TrimSpace(string(b))
		}
	}
	go io.Copy(io.Discard, stderr)
	if !strings.HasPrefix(url, "http://127.0.0.1:") || len(token) != 64 {
		t.Fatalf("startup lines: url %q, token length %d", url, len(token))
	}

	// No token: refused.
	if r, err := http.Post(url, "application/json", strings.NewReader(`{}`)); err != nil || r.StatusCode != 401 {
		t.Fatalf("no token: %v %v", err, r)
	}
	c := mcp.NewClient(&mcp.Implementation{Name: "icore-e2e", Version: "0"}, nil)
	hc := &http.Client{Transport: bearer(token)}
	cs, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: url, HTTPClient: hc}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	who := call(t, cs, "icore_whoami", nil)
	if who["email"] == "" {
		t.Fatalf("whoami over HTTP: %v", who)
	}
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// TestMCPStdioDestructiveNeedsHuman: with --allow-destructive and confirm: true, a
// client that cannot ask its user still cannot cancel a run. A finished eval run is
// used, so nothing could change even if the guard failed.
func TestMCPStdioDestructiveNeedsHuman(t *testing.T) {
	var runs []map[string]any
	ok(t, &runs, "run", "list", "--origin", "eval", "--status", "succeeded", "--limit", "1", "--json")
	if len(runs) == 0 {
		t.Skip("no finished eval run")
	}
	id := runs[0]["id"].(string)
	cs := mcpClient(t, "--allow-destructive")
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "icore_cancel_run", Arguments: map[string]any{"run_id": id, "confirm": true}})
	if err == nil && !res.IsError {
		t.Fatal("a destructive call went through without the user's confirmation")
	}
	t.Logf("refused as expected: %v %s", err, func() string {
		if res != nil {
			return text(res)
		}
		return ""
	}())
	var after map[string]any
	ok(t, &after, "run", "get", id, "--json")
	if after["status"] != "succeeded" {
		t.Fatalf("run status is now %v", after["status"])
	}
}

// humanAtClient stands in for the person at the MCP client: it records every
// confirmation prompt and answers yes. Used only for the eval writes the E2E suite
// is approved to make.
func mcpClientWithHuman(t *testing.T, prompts *[]string, flags ...string) *mcp.ClientSession {
	t.Helper()
	bin := os.Getenv("ICORE_E2E_BIN")
	cmd := exec.Command(bin, append([]string{"mcp", "serve"}, flags...)...)
	cmd.Env = append(os.Environ(), "ICORE_NO_UPDATE_NOTIFIER=1")
	cmd.Stderr = testLogWriter{t}
	c := mcp.NewClient(&mcp.Implementation{Name: "icore-e2e", Version: "0"}, &mcp.ClientOptions{
		ElicitationHandler: func(_ context.Context, r *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			*prompts = append(*prompts, r.Params.Message)
			t.Logf("confirmation prompt: %s", r.Params.Message)
			return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"confirm": true}}, nil
		}})
	cs, err := c.Connect(context.Background(), &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// TestMCPEveryToolLive calls the tools the other MCP tests do not, so that every one
// of the 25 tools has run against live iCORE: golden record, verdict, bulk preview,
// audit search, and (with approval for eval writes) start/cancel run and bulk
// decision/undo through the human-confirmation path.
func TestMCPEveryToolLive(t *testing.T) {
	cs := mcpClient(t)
	golden := call(t, cs, "icore_list_golden_records", map[string]any{"entity_id": smokeEntity, "limit": 1})
	if items := golden["items"].([]any); len(items) > 0 {
		g := items[0].(map[string]any)
		rec := call(t, cs, "icore_get_golden_record", map[string]any{"entity_id": smokeEntity, "record_id": g["id"]})
		if rec["id"] != g["id"] {
			t.Errorf("golden record %v", rec["id"])
		}
	}
	pairs := call(t, cs, "icore_list_pairs", map[string]any{"origin": "eval", "category": "possible", "limit": 1})
	if items := pairs["items"].([]any); len(items) > 0 {
		p := items[0].(map[string]any)
		call(t, cs, "icore_get_pair_verdict", map[string]any{"pair_id": p["id"], "run_id": p["run_id"]})
		prev := call(t, cs, "icore_preview_bulk_decision", map[string]any{"run_id": p["run_id"], "category": "possible", "status": "pending"})
		if prev["expected_count"] == nil {
			t.Errorf("preview: %v", prev)
		}
	}
	audit := call(t, cs, "icore_search_audit", map[string]any{"module": "pipeline", "limit": 3})
	if audit["items"] == nil {
		t.Errorf("audit: %v", audit)
	}

	var prompts []string
	if enabled("review") {
		ps := pendingPossible(t, 2)
		run := ps[0]["run_id"].(string)
		qis := []any{ps[0]["queue_item_id"], ps[1]["queue_item_id"]}
		d := mcpClientWithHuman(t, &prompts, "--allow-destructive")
		prev := call(t, d, "icore_preview_bulk_decision", map[string]any{"run_id": run, "queue_item_ids": qis})
		if prev["expected_count"] != float64(2) {
			t.Fatalf("preview: %v", prev)
		}
		res := call(t, d, "icore_bulk_decision", map[string]any{"run_id": run, "queue_item_ids": qis, "decision": "deferred",
			"notes": "icore MCP e2e test; undone immediately", "expected_count": 2, "confirm": true})
		reqID := res["result"].(map[string]any)["request_id"].(string)
		undone := false
		t.Cleanup(func() {
			if !undone {
				icore(t, "", "review", "bulk-undo", reqID, "--run", run, "--yes")
			}
		})
		u := call(t, d, "icore_bulk_undo", map[string]any{"request_id": reqID, "run_id": run, "queue_item_ids": qis, "confirm": true})
		undone = true
		if u["undone"] != float64(2) {
			t.Fatalf("bulk undo: %v", u)
		}
		for _, p := range ps {
			var after map[string]any
			ok(t, &after, "pair", "get", p["id"].(string), "--run", run, "--json")
			if !strings.Contains(fmt.Sprint(after["decision_history"]), "[via icore mcp]") {
				t.Errorf("the decision history does not mark the agent's notes: %v", after["decision_history"])
			}
		}
	}
	if enabled("run") {
		requireEvalSmoke(t)
		d := mcpClientWithHuman(t, &prompts, "--allow-destructive")
		res, err := d.CallTool(context.Background(), &mcp.CallToolParams{Name: "icore_start_run", Arguments: map[string]any{
			"connector_id": smokeConnector, "entity_id": smokeEntity, "run_name": "icore MCP e2e start+cancel"}})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError && strings.Contains(text(res), `"conflict"`) {
			t.Skip("a run is already active on the smoke entity; not interfering with it")
		}
		if res.IsError {
			t.Fatalf("start: %s", text(res))
		}
		started := plain(t, res.StructuredContent).(map[string]any)
		b, _ := json.Marshal(started)
		t.Logf("mcp icore_start_run map[connector_id:%s entity_id:%s] -> ok | %s", smokeConnector, smokeEntity, evidence(string(b), ""))
		id := started["run_id"].(string)
		t.Cleanup(func() { icore(t, "", "run", "cancel", id, "--yes") })
		c := call(t, d, "icore_cancel_run", map[string]any{"run_id": id, "confirm": true})
		if c["cancelled"] != true && c["already_finished"] != true {
			t.Fatalf("cancel: %v", c)
		}
		r := icore(t, "", "run", "wait", id, "--timeout", "10m", "--json")
		var st map[string]any
		_ = json.Unmarshal([]byte(r.stdout), &st)
		if st["status"] != "cancelled" {
			t.Fatalf("after cancel the run is %v", st["status"])
		}
	}
	if enabled("review") && enabled("run") && len(prompts) != 3 {
		t.Errorf("the user was asked %d times, want 3 (bulk decision, bulk undo, cancel): %q", len(prompts), prompts)
	}
}
