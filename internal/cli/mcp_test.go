package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nirmal-ilink/icore-cli/internal/mcpserver"
)

func mcpSession(t *testing.T, opts mcpserver.Options) *mcp.ClientSession {
	return mcpSessionWith(t, opts, nil)
}

// humanSays is a client whose user answers every confirmation prompt with yes (or no).
func humanSays(yes bool, asked *[]string) *mcp.ClientOptions {
	return &mcp.ClientOptions{ElicitationHandler: func(_ context.Context, r *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		*asked = append(*asked, r.Params.Message)
		if !yes {
			return &mcp.ElicitResult{Action: "decline"}, nil
		}
		return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"confirm": true}}, nil
	}}
}

func mcpSessionWith(t *testing.T, opts mcpserver.Options, copts *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	app := &App{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard}
	s := newMCPServer(app, opts, io.Discard)
	st, ct := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := s.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	c := mcp.NewClient(&mcp.Implementation{Name: "icore-test", Version: "0"}, copts)
	cs, err := c.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func toolNames(t *testing.T, cs *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	out := map[string]*mcp.Tool{}
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		out[tool.Name] = tool
	}
	return out
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (*mcp.CallToolResult, error) {
	t.Helper()
	return cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
}

func resultText(r *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// normJSON decodes any JSON-able value into plain maps and slices for comparison.
func normJSON(t *testing.T, v any) any {
	t.Helper()
	var b []byte
	switch x := v.(type) {
	case string:
		b = []byte(x)
	case []byte:
		b = x
	default:
		var err error
		if b, err = json.Marshal(v); err != nil {
			t.Fatal(err)
		}
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, b)
	}
	return out
}

func TestMCPToolTiers(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	read := toolNames(t, mcpSession(t, mcpserver.Options{}))
	write := toolNames(t, mcpSession(t, mcpserver.Options{AllowWrite: true}))
	all := toolNames(t, mcpSession(t, mcpserver.Options{AllowDestructive: true}))
	infos := mcpserver.Tools(mcpserver.Options{})
	if len(all) != len(infos) {
		t.Fatalf("destructive server lists %d tools, catalog has %d", len(all), len(infos))
	}
	for _, info := range infos {
		_, inRead := read[info.Name]
		_, inWrite := write[info.Name]
		if inRead != (info.Tier == "read") {
			t.Errorf("%s (%s): offered without --allow-write = %v", info.Name, info.Tier, inRead)
		}
		if inWrite != (info.Tier != "destructive") {
			t.Errorf("%s (%s): offered with --allow-write = %v", info.Name, info.Tier, inWrite)
		}
		tool := all[info.Name]
		a := tool.Annotations
		if a == nil || a.ReadOnlyHint != (info.Tier == "read") || a.DestructiveHint == nil || *a.DestructiveHint != (info.Tier == "destructive") {
			t.Errorf("%s: annotations do not match tier %s: %+v", info.Name, info.Tier, a)
		}
		if a != nil && (a.OpenWorldHint == nil || *a.OpenWorldHint) {
			t.Errorf("%s: openWorldHint should be false", info.Name)
		}
		if tool.OutputSchema == nil {
			t.Errorf("%s: no output schema", info.Name)
		}
		in := normJSON(t, tool.InputSchema).(map[string]any)
		if in["additionalProperties"] != false {
			t.Errorf("%s: input schema allows unknown arguments", info.Name)
		}
		if !strings.HasPrefix(info.Name, "icore_") || len(info.Description) < 20 {
			t.Errorf("%s: name or description too thin", info.Name)
		}
	}
	for _, never := range []string{"icore_create_connector", "icore_delete_connector"} {
		if _, ok := all[never]; ok {
			t.Errorf("%s must not be offered over MCP", never)
		}
	}
	// The safe resolve tool must not accept the master-changing decisions.
	enum := normJSON(t, write["icore_resolve_pair"].InputSchema).(map[string]any)["properties"].(map[string]any)["decision"].(map[string]any)["enum"]
	if !reflect.DeepEqual(enum, []any{"confirmed", "deferred", "skipped"}) {
		t.Errorf("write-tier resolve offers %v", enum)
	}
}

func mcpFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	extra := map[string]string{
		"/api/me": `{"apiVersion":1,"email":"steward@example.com","displayName":"Steward","role":"Steward","pages":["match-review"],"canReviewMatches":true,"flags":{},"platform":"databricks","appVersion":"1.2.3","requestId":"req-me"}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, ok := extra[r.URL.Path]
		if !ok {
			body, ok = fixtures[r.URL.Path]
		}
		if !ok || r.Method != http.MethodGet {
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"Not found"}`)
			return
		}
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestMCPMatchesCLIJSON: every read tool returns the same data as the CLI's --json for
// the same request (lists: the items of the page). The SDK also validates each result
// against the tool's output schema, so a schema mismatch fails here.
func TestMCPMatchesCLIJSON(t *testing.T) {
	srv := mcpFixtureServer(t)
	setupEnv(t, srv.URL)
	cs := mcpSession(t, mcpserver.Options{})
	cases := []struct {
		tool  string
		args  map[string]any
		cli   []string
		field string // compare this field of the tool result
	}{
		{"icore_get_connector", map[string]any{"connector_id": "7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1"}, []string{"connector", "get", "7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1"}, ""},
		{"icore_list_connectors", nil, []string{"connector", "list"}, "items"},
		{"icore_list_runs", nil, []string{"run", "list"}, "items"},
		{"icore_get_run", map[string]any{"run_id": "6c1acd83-60ab-4bd9-93fd-67b3720994a9"}, []string{"run", "get", "6c1acd83-60ab-4bd9-93fd-67b3720994a9"}, ""},
		{"icore_get_run_logs", map[string]any{"run_id": "6c1acd83-60ab-4bd9-93fd-67b3720994a9"}, []string{"run", "logs", "6c1acd83-60ab-4bd9-93fd-67b3720994a9"}, "lines"},
		{"icore_list_entities", nil, []string{"entity", "list"}, "items"},
		{"icore_get_entity", map[string]any{"entity_id": "92237bcf"}, []string{"entity", "get", "92237bcf"}, ""},
		{"icore_list_golden_records", map[string]any{"entity_id": "92237bcf"}, []string{"golden", "list", "--entity", "92237bcf"}, "items"},
		{"icore_get_golden_record", map[string]any{"entity_id": "92237bcf", "record_id": "76d6eafd"}, []string{"golden", "get", "76d6eafd", "--entity", "92237bcf"}, ""},
		{"icore_list_pairs", nil, []string{"pair", "list"}, "items"},
		{"icore_get_pair", map[string]any{"pair_id": "CRM-0061::CRM-0062"}, []string{"pair", "get", "CRM-0061::CRM-0062"}, ""},
		{"icore_get_pair_verdict", map[string]any{"pair_id": "CRM-0061::CRM-0062"}, []string{"pair", "verdict", "CRM-0061::CRM-0062"}, ""},
		{"icore_review_stats", nil, []string{"review", "stats"}, ""},
		{"icore_search_audit", nil, []string{"audit", "list"}, "items"},
		{"icore_list_domains", nil, []string{"domain", "list"}, "domains"},
		{"icore_get_metrics", map[string]any{"metrics": []any{"kpi-records"}}, []string{"metrics", "--metric", "kpi-records"}, ""},
	}
	for _, c := range cases {
		res, err := callTool(t, cs, c.tool, c.args)
		if err != nil {
			t.Errorf("%s: protocol error: %v", c.tool, err)
			continue
		}
		if res.IsError {
			t.Errorf("%s: tool error: %s", c.tool, resultText(res))
			continue
		}
		got := normJSON(t, res.StructuredContent)
		if text := normJSON(t, resultText(res)); !reflect.DeepEqual(text, got) {
			t.Errorf("%s: text content differs from structured content", c.tool)
		}
		if c.field != "" {
			got = got.(map[string]any)[c.field]
		}
		code, out, errOut := runWith(t, "", append(c.cli, "--json")...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", c.cli, code, errOut)
		}
		if want := normJSON(t, out); !reflect.DeepEqual(got, want) {
			t.Errorf("%s differs from icore %s --json\n got: %v\nwant: %v", c.tool, strings.Join(c.cli, " "), got, want)
		}
	}

	res, err := callTool(t, cs, "icore_whoami", nil)
	if err != nil || res.IsError {
		t.Fatalf("whoami: %v %s", err, resultText(res))
	}
	who := normJSON(t, res.StructuredContent).(map[string]any)
	if who["role"] != "Steward" || who["write_tools_enabled"] != false || who["destructive_tools_enabled"] != false || who["app_url"] != srv.URL {
		t.Errorf("whoami: %v", who)
	}
}

func TestMCPPagingAndErrors(t *testing.T) {
	srv := mcpFixtureServer(t)
	setupEnv(t, srv.URL)
	cs := mcpSession(t, mcpserver.Options{})

	res, err := callTool(t, cs, "icore_list_connectors", map[string]any{"limit": 1})
	if err != nil || res.IsError {
		t.Fatalf("%v %s", err, resultText(res))
	}
	page := normJSON(t, res.StructuredContent).(map[string]any)
	if page["total"] != 1.0 || page["page"] != 1.0 || page["limit"] != 1.0 || page["next_page"] != nil {
		t.Errorf("page: %v", page)
	}

	// iCORE's 404 becomes a tool error carrying the CLI's JSON error object.
	res, err = callTool(t, cs, "icore_get_entity", map[string]any{"entity_id": "missing"})
	if err != nil || !res.IsError {
		t.Fatalf("want a tool error, got %v %v", err, res)
	}
	e := normJSON(t, resultText(res)).(map[string]any)["error"].(map[string]any)
	if e["code"] != "not_found" || e["exit_code"] != 4.0 {
		t.Errorf("error: %v", e)
	}

	// Arguments outside the schema are refused before anything is sent.
	for name, args := range map[string]map[string]any{
		"icore_get_entity":        {"entity_id": "../etc"},
		"icore_list_pairs":        {"category": "everything"},
		"icore_list_runs":         {"limit": 1000},
		"icore_get_pair":          {"pair_id": "no-separator"},
		"icore_search_audit":      {"since": "yesterday"},
		"icore_get_run":           {"run_id": "r1", "extra": true},
		"icore_get_run_logs":      {"run_id": ".."},
		"icore_get_golden_record": {"entity_id": ".", "record_id": "x"},
	} {
		res, err := callTool(t, cs, name, args)
		if err == nil && (res == nil || !res.IsError) {
			t.Errorf("%s %v: accepted", name, args)
		}
	}

	// Tools the server was not started with do not exist.
	if res, err := callTool(t, cs, "icore_start_run", map[string]any{"connector_id": "c1"}); err == nil && !res.IsError {
		t.Error("icore_start_run ran on a read-only server")
	}
}

func TestMCPNotSignedIn(t *testing.T) {
	t.Setenv("ICORE_CONFIG_DIR", t.TempDir())
	t.Setenv("ICORE_STATE_DIR", t.TempDir())
	t.Setenv("ICORE_APP_URL", "https://icore-1.azure.databricksapps.com")
	t.Setenv("ICORE_HOST", "https://adb-1.1.azuredatabricks.net")
	t.Setenv("ICORE_CREDENTIAL_STORE", "file")
	t.Setenv("ICORE_TOKEN", "")
	cs := mcpSession(t, mcpserver.Options{})
	res, err := callTool(t, cs, "icore_whoami", nil)
	if err != nil || !res.IsError {
		t.Fatalf("want a tool error: %v", err)
	}
	e := normJSON(t, resultText(res)).(map[string]any)["error"].(map[string]any)
	if e["code"] != "auth" || !strings.Contains(e["hint"].(string), "icore auth login") {
		t.Errorf("error: %v", e)
	}
}

// writeRecorder fakes iCORE's write endpoints and records what was sent.
type writeRecorder struct {
	mu        sync.Mutex
	calls     []string
	lastNotes string
	userAgent string
}

func (w *writeRecorder) add(s string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, s)
}

func (w *writeRecorder) list() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string{}, w.calls...)
}

func writeServer(t *testing.T) (*httptest.Server, *writeRecorder) {
	t.Helper()
	rec := &writeRecorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/pipeline":
			rec.add("start " + body["connectionId"].(string))
			io.WriteString(w, `{"runId":"r9","jobRunId":42}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/pipeline/r1":
			rec.add("cancel r1")
			io.WriteString(w, `{"success":true,"alreadyTerminal":false}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/pipeline/r1":
			io.WriteString(w, `{"run":{"run_id":"r1","status":"running","connection_id":"c1","entity_name":"Smoke"},"stages":[]}`)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/resolve"):
			rec.mu.Lock()
			rec.lastNotes, _ = body["notes"].(string)
			rec.userAgent = r.Header.Get("User-Agent")
			rec.mu.Unlock()
			rec.add("resolve " + body["decision"].(string))
			io.WriteString(w, `{"pairId":"a::b","decision":"`+body["decision"].(string)+`","runId":"r1","queueItemId":null,"decisionId":"d1","supersededDecisionId":null}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/review-queue/bulk":
			rec.add("bulk " + body["action"].(string))
			switch body["action"] {
			case "preview":
				io.WriteString(w, `{"matched":3,"alreadyDecided":1,"maxItems":5000}`)
			case "apply":
				if body["expectedCount"] != 3.0 {
					w.WriteHeader(409)
					io.WriteString(w, `{"error":"count changed"}`)
					return
				}
				io.WriteString(w, `{"written":3,"superseded":1,"decision":"rejected","requestId":"q1"}`)
			}
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"error":"Not found"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

func TestMCPWriteGuards(t *testing.T) {
	srv, rec := writeServer(t)
	setupEnv(t, srv.URL)

	w := mcpSession(t, mcpserver.Options{AllowWrite: true})
	if res, err := callTool(t, w, "icore_start_run", map[string]any{"connector_id": "c1", "stages": []any{"ingestion"}}); err != nil || res.IsError {
		t.Fatalf("start: %v %s", err, resultText(res))
	}
	if res, _ := callTool(t, w, "icore_start_run", map[string]any{"connector_id": "c1", "stages": []any{"publish"}}); res == nil || !res.IsError {
		t.Error("unknown stage accepted")
	}
	if res, err := callTool(t, w, "icore_resolve_pair", map[string]any{"pair_id": "a::b", "decision": "confirmed"}); err != nil || res.IsError {
		t.Fatalf("resolve: %v %s", err, resultText(res))
	}
	if res, _ := callTool(t, w, "icore_resolve_pair", map[string]any{"pair_id": "a::b", "decision": "rejected", "confirm": true}); res == nil || !res.IsError {
		t.Error("write tier recorded a rejected decision")
	}

	rec.mu.Lock()
	if rec.lastNotes != "[via icore mcp]" || !strings.HasSuffix(rec.userAgent, " (mcp)") {
		t.Errorf("agent calls are not marked: notes %q, user agent %q", rec.lastNotes, rec.userAgent)
	}
	rec.mu.Unlock()

	// A client that cannot ask its user gets no destructive call, confirm: true or not;
	// a user who says no stops it too. Neither reaches iCORE.
	var asked []string
	for name, copts := range map[string]*mcp.ClientOptions{"no prompt": nil, "user says no": humanSays(false, &asked)} {
		nd := mcpSessionWith(t, mcpserver.Options{AllowDestructive: true}, copts)
		for _, call := range []struct {
			tool string
			args map[string]any
		}{
			{"icore_resolve_pair", map[string]any{"pair_id": "a::b", "decision": "merged", "confirm": true}},
			{"icore_cancel_run", map[string]any{"run_id": "r1", "confirm": true}},
			{"icore_bulk_decision", map[string]any{"run_id": "r1", "category": "possible", "decision": "rejected", "expected_count": 3, "confirm": true}},
			{"icore_bulk_undo", map[string]any{"request_id": "q1", "run_id": "r1", "confirm": true}},
		} {
			if res, err := callTool(t, nd, call.tool, call.args); err == nil && !res.IsError {
				t.Errorf("%s: %s went through", name, call.tool)
			}
		}
	}
	if len(asked) != 4 {
		t.Errorf("the declining user was asked %d times, want 4", len(asked))
	}

	asked = nil
	d := mcpSessionWith(t, mcpserver.Options{AllowDestructive: true}, humanSays(true, &asked))
	if res, _ := callTool(t, d, "icore_resolve_pair", map[string]any{"pair_id": "a::b", "decision": "merged"}); res == nil || !res.IsError || !strings.Contains(resultText(res), "confirm: true") {
		t.Errorf("merged without confirm: %v", resultText(res))
	}
	if res, err := callTool(t, d, "icore_resolve_pair", map[string]any{"pair_id": "a::b", "decision": "merged", "confirm": true}); err != nil || res.IsError {
		t.Fatalf("merged with confirm: %v %s", err, resultText(res))
	}
	for _, args := range []map[string]any{{"run_id": "r1"}, {"run_id": "r1", "confirm": false}} {
		if res, _ := callTool(t, d, "icore_cancel_run", args); res == nil || !res.IsError {
			t.Errorf("cancel %v accepted", args)
		}
	}
	if res, err := callTool(t, d, "icore_cancel_run", map[string]any{"run_id": "r1", "confirm": true}); err != nil || res.IsError {
		t.Fatalf("cancel: %v %s", err, resultText(res))
	}
	// Bulk: no scope, then a stale count (preview only, no apply), then the real thing.
	if res, _ := callTool(t, d, "icore_bulk_decision", map[string]any{"category": "possible", "decision": "rejected", "expected_count": 3, "confirm": true}); res == nil || !res.IsError {
		t.Error("bulk without a scope accepted")
	}
	res, _ := callTool(t, d, "icore_bulk_decision", map[string]any{"run_id": "r1", "category": "possible", "decision": "rejected", "expected_count": 2, "confirm": true})
	if res == nil || !res.IsError || !strings.Contains(resultText(res), `"conflict"`) {
		t.Errorf("stale count: %s", resultText(res))
	}
	if res, err := callTool(t, d, "icore_bulk_decision", map[string]any{"run_id": "r1", "category": "possible", "decision": "rejected", "expected_count": 3, "confirm": true}); err != nil || res.IsError {
		t.Fatalf("bulk: %v %s", err, resultText(res))
	}

	// Bulk calls preview (a read) before asking and again after the answer, so the
	// count is re-checked once the user has answered. Refused calls never apply.
	want := []string{"start c1", "resolve confirmed", "bulk preview", "bulk preview", "bulk preview",
		"resolve merged", "cancel r1", "bulk preview", "bulk preview", "bulk preview", "bulk apply"}
	if got := rec.list(); !reflect.DeepEqual(got, want) {
		t.Errorf("iCORE saw %v\nwant %v", got, want)
	}
	if len(asked) != 3 || !strings.Contains(asked[2], `"rejected" on 3 match pairs`) {
		t.Errorf("the user was asked: %q", asked)
	}
}

func TestMCPWriteLimit(t *testing.T) {
	srv, rec := writeServer(t)
	setupEnv(t, srv.URL)
	w := mcpSession(t, mcpserver.Options{AllowWrite: true, WriteLimit: 2})
	for i := 0; i < 3; i++ {
		res, err := callTool(t, w, "icore_resolve_pair", map[string]any{"pair_id": "a::b", "decision": "skipped"})
		if err != nil {
			t.Fatal(err)
		}
		if i < 2 && res.IsError {
			t.Fatalf("call %d: %s", i, resultText(res))
		}
		if i == 2 && (!res.IsError || !strings.Contains(resultText(res), `"retryable"`)) {
			t.Errorf("third write: %s", resultText(res))
		}
	}
	if n := len(rec.list()); n != 2 {
		t.Errorf("iCORE saw %d writes", n)
	}
}

func TestMCPDomainScope(t *testing.T) {
	srv := mcpFixtureServer(t)
	setupEnv(t, srv.URL)
	t.Setenv("ICORE_DOMAINS", "banking") // the fixtures are healthcare
	cs := mcpSession(t, mcpserver.Options{})
	for tool, args := range map[string]map[string]any{
		"icore_get_connector":       {"connector_id": "7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1"},
		"icore_get_entity":          {"entity_id": "92237bcf"},
		"icore_list_golden_records": {"entity_id": "92237bcf"},
		"icore_get_golden_record":   {"entity_id": "92237bcf", "record_id": "76d6eafd"},
		"icore_get_pair":            {"pair_id": "CRM-0061::CRM-0062"},
		"icore_get_pair_verdict":    {"pair_id": "CRM-0061::CRM-0062"},
		"icore_get_run":             {"run_id": "6c1acd83-60ab-4bd9-93fd-67b3720994a9"},
	} {
		res, err := callTool(t, cs, tool, args)
		// The run's connector is not in the fixtures: refused as not found, which is
		// also what an unknown domain gets.
		if tool == "icore_get_run" && err == nil && res.IsError && strings.Contains(resultText(res), `"not_found"`) {
			continue
		}
		if err != nil || !res.IsError || !strings.Contains(resultText(res), "outside this server's domain scope") {
			t.Errorf("%s: %v %s", tool, err, resultText(res))
		}
	}
	t.Setenv("ICORE_DOMAINS", "healthcare")
	cs = mcpSession(t, mcpserver.Options{})
	if res, err := callTool(t, cs, "icore_get_entity", map[string]any{"entity_id": "92237bcf"}); err != nil || res.IsError {
		t.Errorf("in scope: %v %s", err, resultText(res))
	}
}

func TestMCPHTTPServesEndToEnd(t *testing.T) {
	srv := mcpFixtureServer(t)
	setupEnv(t, srv.URL)
	app := &App{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard}
	s := newMCPServer(app, mcpserver.Options{}, io.Discard)
	h := mcpserver.HTTPGuard("test-token-0123456789abcdef0123456789", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil))
	hs := httptest.NewServer(h)
	t.Cleanup(hs.Close)

	hc := &http.Client{Transport: headerRT{"Authorization": "Bearer test-token-0123456789abcdef0123456789"}}
	c := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil)
	cs, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: hs.URL + "/mcp", HTTPClient: hc}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "icore_list_domains"})
	if err != nil || res.IsError {
		t.Fatalf("%v %s", err, resultText(res))
	}
	if _, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: hs.URL + "/mcp"}, nil); err == nil {
		t.Error("connected without the token")
	}
}

type headerRT map[string]string

func (h headerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h {
		r.Header.Set(k, v)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func TestMCPToolsJSONListsEveryTool(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	code, out, errOut := runWith(t, "", "mcp", "tools", "--json")
	if code != 0 {
		t.Fatal(errOut)
	}
	var infos []mcpserver.ToolInfo
	if err := json.Unmarshal([]byte(out), &infos); err != nil {
		t.Fatal(err)
	}
	names := []string{}
	enabled := 0
	for _, i := range infos {
		names = append(names, i.Name)
		if i.Enabled {
			enabled++
		}
	}
	if !sort.SliceIsSorted(infos, func(a, b int) bool { return tierOrder[infos[a].Tier] < tierOrder[infos[b].Tier] }) || enabled != 18 || len(infos) != 25 {
		t.Errorf("%d tools, %d enabled: %v", len(infos), enabled, names)
	}
}

func TestMCPLaunchPinsProfile(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	code, out, errOut := runWith(t, "", "mcp", "config", "codex", "--json")
	if code != 0 || !strings.Contains(out, `--profile`) || !strings.Contains(out, `default`) {
		t.Errorf("exit %d %s %s", code, out, errOut)
	}
	if code, _, _ := runWith(t, "", "mcp", "serve", "--write-limit", "0"); code != ExitUsage {
		t.Errorf("--write-limit 0: exit %d", code)
	}
}

// TestMCPConfirmOnLegacyProtocol: before protocol 2026-07-28 the server asks inside
// the call (elicitation/create) instead of returning an input-required result.
func TestMCPConfirmOnLegacyProtocol(t *testing.T) {
	srv, rec := writeServer(t)
	setupEnv(t, srv.URL)
	var asked []string
	legacy := mcpserver.Options{AllowDestructive: true, ProtocolVersions: []string{"2025-11-25"}}
	d := mcpSessionWith(t, legacy, humanSays(true, &asked))
	if res, err := callTool(t, d, "icore_cancel_run", map[string]any{"run_id": "r1", "confirm": true}); err != nil || res.IsError {
		t.Fatalf("cancel: %v %s", err, resultText(res))
	}
	no := mcpSessionWith(t, legacy, humanSays(false, &asked))
	if res, err := callTool(t, no, "icore_cancel_run", map[string]any{"run_id": "r1", "confirm": true}); err != nil || !res.IsError {
		t.Fatalf("declined cancel: %v", err)
	}
	none := mcpSessionWith(t, legacy, nil)
	if res, err := callTool(t, none, "icore_cancel_run", map[string]any{"run_id": "r1", "confirm": true}); err != nil || !res.IsError || !strings.Contains(resultText(res), "cannot ask you") {
		t.Fatalf("no prompt: %v %s", err, resultText(res))
	}
	if len(asked) != 2 || !reflect.DeepEqual(rec.list(), []string{"cancel r1"}) {
		t.Errorf("asked %q, iCORE saw %v", asked, rec.list())
	}
}

func TestMCPScopedServerHidesOtherDomains(t *testing.T) {
	srv := mcpFixtureServer(t)
	setupEnv(t, srv.URL)
	t.Setenv("ICORE_DOMAINS", "banking")
	cs := mcpSession(t, mcpserver.Options{})
	if res, err := callTool(t, cs, "icore_search_audit", nil); err != nil || !res.IsError {
		t.Error("a domain-scoped server returned the whole audit log")
	}
	res, err := callTool(t, cs, "icore_list_domains", nil)
	if err != nil || res.IsError {
		t.Fatalf("%v %s", err, resultText(res))
	}
	if d := normJSON(t, res.StructuredContent).(map[string]any)["domains"].([]any); len(d) != 0 {
		t.Errorf("healthcare listed on a banking server: %v", d)
	}
}

func TestMCPWhoamiReportsConfirmPrompt(t *testing.T) {
	srv := mcpFixtureServer(t)
	setupEnv(t, srv.URL)
	var asked []string
	for _, c := range []struct {
		copts *mcp.ClientOptions
		want  bool
	}{{nil, false}, {humanSays(true, &asked), true}} {
		cs := mcpSessionWith(t, mcpserver.Options{}, c.copts)
		res, err := callTool(t, cs, "icore_whoami", nil)
		if err != nil || res.IsError {
			t.Fatalf("%v %s", err, resultText(res))
		}
		if got := normJSON(t, res.StructuredContent).(map[string]any)["client_can_confirm"]; got != c.want {
			t.Errorf("client_can_confirm = %v, want %v", got, c.want)
		}
	}
}

func TestMCPLogsClientAndConfirmCapability(t *testing.T) {
	setupEnv(t, "https://app.invalid")
	var log strings.Builder
	app := &App{Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard}
	s := newMCPServer(app, mcpserver.Options{}, &log)
	st, ct := mcp.NewInMemoryTransports()
	if _, err := s.Connect(context.Background(), st, nil); err != nil {
		t.Fatal(err)
	}
	var asked []string
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "probe-client", Version: "9.9"}, humanSays(true, &asked)).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = cs.Close()
	if !strings.Contains(log.String(), "probe-client 9.9 connected") || !strings.Contains(log.String(), "confirmation prompt: yes") {
		t.Errorf("log: %q", log.String())
	}
}

var tierOrder = map[string]int{"read": 0, "write": 1, "destructive": 2}
