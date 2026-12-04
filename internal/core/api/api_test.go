package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nirmal-ilink/icore-cli/internal/core/client"
)

func fake(t *testing.T, h http.HandlerFunc) *API {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := client.New(srv.URL, nil, srv.Client())
	return &API{C: c}
}

func TestConnectorsNeverExposeSecrets(t *testing.T) {
	a := fake(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"connectors":[{"connectionId":"c1","connectionName":"CRM","sourceType":"sqlserver","domain":"healthcare",
		"status":"active","dataOrigin":"real","tags":null,"connectionHealth":{"state":"healthy"},
		"sourceConfiguration":{"server":"crm.example.com","user":"reader","password":"••••••","apiKeyMasked":"••••••"},
		"tblConfiguration":{"dbo":[{"table_name":"providers","load_type":"full","watermark_column":""}]},
		"usedBy":[{"entityId":"e1","entityName":"Provider 360"}]}]}`))
	})
	cs, err := a.Connectors(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := cs[0]
	if _, ok := c.Settings["password"]; ok {
		t.Fatal("password present")
	}
	if _, ok := c.Settings["apiKeyMasked"]; ok {
		t.Fatal("masked value present")
	}
	if c.Settings["server"] != "crm.example.com" || c.Health != "healthy" || len(c.Tables) != 1 || c.Tables[0].Schema != "dbo" || c.UsedBy[0].Name != "Provider 360" {
		t.Fatalf("%+v", c)
	}
	if c.Tags == nil {
		t.Fatal("tags must be [] not null in JSON")
	}
	b, _ := json.Marshal(c)
	if strings.Contains(string(b), "••") {
		t.Fatalf("JSON leaks a masked secret: %s", b)
	}
}

func TestConnectorSpecValidationAndRequest(t *testing.T) {
	good := ConnectorSpec{Type: "sqlserver", Name: "CRM", Domain: "healthcare", Settings: map[string]any{"server": "s", "database": "d", "user": "u"},
		Tables: []Table{{Schema: "dbo", Table: "t"}}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	if good.Tables[0].LoadType != "full" {
		t.Fatal("load_type default not applied")
	}
	body := good.CreateRequest("s3cret")
	form := body["formValues"].(map[string]any)
	if form["password"] != "s3cret" || form["connectorType"] != "sqlserver" || form["connectionName"] != "CRM" {
		t.Fatalf("%v", form)
	}
	if red, _ := json.Marshal(good.RedactedCreateRequest()); strings.Contains(string(red), "s3cret") {
		t.Fatal("redacted request contains the secret")
	}
	bad := []ConnectorSpec{
		{Type: "nosql", Name: "x", Domain: "d", Tables: good.Tables},
		{Type: "sqlserver", Name: "", Domain: "d", Tables: good.Tables},
		{Type: "sqlserver", Name: "x", Domain: "Bad Domain", Tables: good.Tables},
		{Type: "sqlserver", Name: "x", Domain: "d", Settings: map[string]any{"password": "p"}, Tables: good.Tables},
		{Type: "databricks", Name: "x", Domain: "d", Settings: map[string]any{"pat_token": "p"}, Tables: good.Tables},
		{Type: "sqlserver", Name: "x", Domain: "d", Tables: nil},
		{Type: "sqlserver", Name: "x", Domain: "d", Tables: []Table{{Schema: "dbo", Table: "t", LoadType: "incremental"}}},
	}
	for i, s := range bad {
		if err := s.Validate(); err == nil {
			t.Errorf("bad spec %d accepted", i)
		}
	}
}

func TestRunMappingHandlesStringsAndNulls(t *testing.T) {
	a := fake(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"run":{"run_id":"r1","status":"succeeded","current_stage":"survivorship","stages_requested":"[\"ingestion\",\"survivorship\"]",
		"started_at":"2026-12-03T21:45:22.214Z","finished_at":"2026-12-03T21:50:31.422Z","records_in":"120","records_out":null,"job_run_id":987},
		"stages":[{"stage":"ingestion","status":"succeeded","started_at":"2026-12-03T21:45:22Z","finished_at":"2026-12-03T21:46:22Z","records_in":5}],
		"reviewSummary":null}`))
	})
	d, err := a.Run(context.Background(), "r1")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.StagesRequested) != 2 || *d.RecordsIn != 120 || d.RecordsOut != nil || *d.JobRunID != 987 || !d.Terminal() {
		t.Fatalf("%+v", d.Run)
	}
	if d.DurationSeconds == nil || int(*d.DurationSeconds) != 309 {
		t.Fatalf("duration %v", d.DurationSeconds)
	}
	if d.Stages[0].DurationSeconds == nil || *d.Stages[0].DurationSeconds != 60 || d.ReviewSummary != nil {
		t.Fatalf("%+v", d.Stages[0])
	}
}

func TestCollectPagesAndLimits(t *testing.T) {
	const total = 230
	var calls atomic.Int32
	a := fake(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		size, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
		if size > 100 {
			t.Errorf("pageSize %d above the server maximum", size)
		}
		var runs []string
		for i := (page - 1) * size; i < min(page*size, total); i++ {
			runs = append(runs, `{"run_id":"r`+strconv.Itoa(i)+`","status":"succeeded"}`)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"runs":[`+strings.Join(runs, ",")+`],"total":230}`)
	})
	fetch := func(ctx context.Context, page, size int) (Page[Run], error) {
		return a.RunsPage(ctx, RunFilter{}, page, size)
	}
	all, tot, err := Collect(context.Background(), 100, 1, 0, fetch)
	if err != nil || len(all) != total || tot != total || all[229].ID != "r229" || calls.Load() != 3 {
		t.Fatalf("all: %d items, total %d, calls %d, err %v", len(all), tot, calls.Load(), err)
	}
	calls.Store(0)
	some, _, _ := Collect(context.Background(), 100, 1, 150, fetch)
	if len(some) != 150 || some[149].ID != "r149" || calls.Load() != 2 {
		t.Fatalf("limit 150: %d items, %d calls", len(some), calls.Load())
	}
	calls.Store(0)
	few, _, _ := Collect(context.Background(), 100, 1, 5, fetch)
	if len(few) != 5 || calls.Load() != 1 {
		t.Fatalf("limit 5: %d items, %d calls", len(few), calls.Load())
	}
}

func TestPairIDs(t *testing.T) {
	if PairID("B", "A") != "A::B" {
		t.Fatal("PairID must order ids")
	}
	for _, bad := range []string{"A", "A::", "::B", "A::B::C"} {
		if _, _, err := SplitPairID(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPathsAreEscaped(t *testing.T) {
	var got string
	a := fake(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"run":{"run_id":"x","status":"running"},"stages":[]}`)
	})
	if _, err := a.Run(context.Background(), "../connectors?x=1"); err != nil {
		t.Fatal(err)
	}
	if got != "/api/pipeline/..%2Fconnectors%3Fx=1" {
		t.Fatalf("escaped path %q", got)
	}
}

func TestBulkSendsExpectedCountAndConflicts(t *testing.T) {
	var sawExpected float64
	a := fake(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		switch body["action"] {
		case "preview":
			io.WriteString(w, `{"matched":2,"alreadyDecided":0,"maxItems":10000}`)
		case "apply":
			sawExpected = body["expectedCount"].(float64)
			w.WriteHeader(409)
			io.WriteString(w, `{"error":"The filtered set changed: it now has 3 pair(s), not 2. Preview again."}`)
		}
	})
	f := PairFilter{RunID: "r1", QueueItemIDs: []string{"q1", "q2"}}
	p, err := a.BulkPreview(context.Background(), f)
	if err != nil || p.Matched != 2 {
		t.Fatal(err)
	}
	_, err = a.BulkApply(context.Background(), f, "deferred", "", p.Matched)
	var ce *client.Error
	if !errors.As(err, &ce) || ce.Kind != client.KindConflict || sawExpected != 2 {
		t.Fatalf("apply: %v expected=%v", err, sawExpected)
	}
}
