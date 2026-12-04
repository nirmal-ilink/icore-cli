package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/nirmal-ilink/icore-cli/internal/core/client"
)

// Stages are iCORE's pipeline stages, in order.
var Stages = []string{"ingestion", "cleansing", "profiling", "entity_resolution", "survivorship"}

// Run is the CLI's stable view of a pipeline run.
type Run struct {
	ID              string   `json:"id"`
	Status          string   `json:"status"`
	CurrentStage    string   `json:"current_stage"`
	StagesRequested []string `json:"stages_requested"`
	ConnectorID     string   `json:"connector_id"`
	EntityID        string   `json:"entity_id"`
	EntityName      string   `json:"entity_name"`
	Origin          string   `json:"origin"`
	TriggeredBy     string   `json:"triggered_by"`
	StartedAt       string   `json:"started_at"`
	FinishedAt      string   `json:"finished_at"`
	DurationSeconds *float64 `json:"duration_seconds"`
	RecordsIn       *int64   `json:"records_in"`
	RecordsOut      *int64   `json:"records_out"`
	Error           string   `json:"error"`
	JobRunID        *int64   `json:"job_run_id"`
}

// Terminal reports whether the run has finished.
func (r *Run) Terminal() bool {
	switch r.Status {
	case "succeeded", "failed", "cancelled":
		return true
	}
	return false
}

// StageInfo is one stage of a run.
type StageInfo struct {
	Stage           string   `json:"stage"`
	Status          string   `json:"status"`
	StartedAt       string   `json:"started_at"`
	FinishedAt      string   `json:"finished_at"`
	DurationSeconds *float64 `json:"duration_seconds"`
	RecordsIn       *int64   `json:"records_in"`
	RecordsOut      *int64   `json:"records_out"`
	Error           string   `json:"error"`
}

// RunDetail is a run with its stages.
type RunDetail struct {
	Run
	Stages        []StageInfo     `json:"stages"`
	ReviewSummary json.RawMessage `json:"review_summary"`
}

type rawRun struct {
	RunID            string          `json:"run_id"`
	Status           string          `json:"status"`
	CurrentStage     *string         `json:"current_stage"`
	StagesRequested  json.RawMessage `json:"stages_requested"`
	ConnectionID     *string         `json:"connection_id"`
	EntityID         *string         `json:"entity_id"`
	EntityName       *string         `json:"entity_name"`
	DataOrigin       *string         `json:"data_origin"`
	TriggeredBy      *string         `json:"triggered_by"`
	StartedAt        *string         `json:"started_at"`
	FinishedAt       *string         `json:"finished_at"`
	RecordsIn        json.RawMessage `json:"records_in"`
	RecordsOut       json.RawMessage `json:"records_out"`
	ErrorMessage     *string         `json:"error_message"`
	JobRunID         json.RawMessage `json:"job_run_id"`
	Stage            *string         `json:"stage"`
	SourceMappingIDs json.RawMessage `json:"source_mapping_ids"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// numPtr reads a JSON number that iCORE may send as a number, a string or null.
func numPtr(raw json.RawMessage) *int64 {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if s == "" || s == "null" {
		return nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return &n
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		n := int64(f)
		return &n
	}
	return nil
}

// stringList reads ["a","b"] or a string holding that JSON.
func stringList(raw json.RawMessage) []string {
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return nonNil(list)
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && json.Unmarshal([]byte(s), &list) == nil {
		return nonNil(list)
	}
	return []string{}
}

func duration(start, end string) *float64 {
	if start == "" || end == "" {
		return nil
	}
	s, err1 := time.Parse(time.RFC3339Nano, start)
	e, err2 := time.Parse(time.RFC3339Nano, end)
	if err1 != nil || err2 != nil || e.Before(s) {
		return nil
	}
	d := e.Sub(s).Seconds()
	return &d
}

func (r rawRun) view() Run {
	v := Run{
		ID: r.RunID, Status: r.Status, CurrentStage: str(r.CurrentStage), StagesRequested: stringList(r.StagesRequested),
		ConnectorID: str(r.ConnectionID), EntityID: str(r.EntityID), EntityName: str(r.EntityName), Origin: str(r.DataOrigin),
		TriggeredBy: str(r.TriggeredBy), StartedAt: isoTime(str(r.StartedAt)), FinishedAt: isoTime(str(r.FinishedAt)),
		RecordsIn: numPtr(r.RecordsIn), RecordsOut: numPtr(r.RecordsOut), Error: str(r.ErrorMessage), JobRunID: numPtr(r.JobRunID),
	}
	v.DurationSeconds = duration(v.StartedAt, v.FinishedAt)
	return v
}

// RunFilter narrows `run list`.
type RunFilter struct {
	Status   string
	EntityID string
	Mine     bool
	Origin   string
	Domains  []string
}

// RunsPage lists one page of runs, newest first. pageSize is at most 100.
func (a *API) RunsPage(ctx context.Context, f RunFilter, page, pageSize int) (Page[Run], error) {
	q := url.Values{"page": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(pageSize)}}
	setIf(q, "status", f.Status)
	setIf(q, "entityId", f.EntityID)
	setIf(q, "origin", f.Origin)
	if f.Mine {
		q.Set("mine", "true")
	}
	if len(f.Domains) > 0 {
		q.Set("domains", strings.Join(f.Domains, ","))
	}
	var body struct {
		Runs  []rawRun `json:"runs"`
		Total int      `json:"total"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: "/api/pipeline", Query: q}, &body); err != nil {
		return Page[Run]{}, err
	}
	out := make([]Run, len(body.Runs))
	for i, r := range body.Runs {
		out[i] = r.view()
	}
	return Page[Run]{Items: out, Total: body.Total}, nil
}

// Run returns a run with its stages. iCORE syncs the run's status from Databricks on this call.
func (a *API) Run(ctx context.Context, id string) (*RunDetail, error) {
	var body struct {
		Run           rawRun          `json:"run"`
		Stages        []rawRun        `json:"stages"`
		ReviewSummary json.RawMessage `json:"reviewSummary"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: "/api/pipeline/" + url.PathEscape(id)}, &body); err != nil {
		return nil, err
	}
	d := &RunDetail{Run: body.Run.view(), Stages: []StageInfo{}, ReviewSummary: body.ReviewSummary}
	if len(d.ReviewSummary) == 0 || string(d.ReviewSummary) == "null" {
		d.ReviewSummary = nil
	}
	for _, s := range body.Stages {
		st := StageInfo{Stage: str(s.Stage), Status: s.Status, StartedAt: isoTime(str(s.StartedAt)), FinishedAt: isoTime(str(s.FinishedAt)),
			RecordsIn: numPtr(s.RecordsIn), RecordsOut: numPtr(s.RecordsOut), Error: str(s.ErrorMessage)}
		st.DurationSeconds = duration(st.StartedAt, st.FinishedAt)
		d.Stages = append(d.Stages, st)
	}
	return d, nil
}

// StartRunRequest starts a pipeline run.
type StartRunRequest struct {
	ConnectorID      string   `json:"connectionId"`
	EntityID         string   `json:"entityId,omitempty"`
	SourceMappingIDs []string `json:"sourceMappingIds,omitempty"`
	Stages           []string `json:"stages,omitempty"`
	RunName          string   `json:"runName,omitempty"`
}

// StartedRun is the result of starting a run.
type StartedRun struct {
	RunID    string `json:"run_id"`
	JobRunID *int64 `json:"job_run_id"`
}

// StartRun submits a run. Not retried: iCORE has no idempotency key, and a repeat after
// a lost response would hit "a run is already active" or start a second run.
func (a *API) StartRun(ctx context.Context, r StartRunRequest) (*StartedRun, error) {
	var body struct {
		RunID    string          `json:"runId"`
		JobRunID json.RawMessage `json:"jobRunId"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodPost, Path: "/api/pipeline", Body: r}, &body); err != nil {
		return nil, err
	}
	return &StartedRun{RunID: body.RunID, JobRunID: numPtr(body.JobRunID)}, nil
}

// CancelResult is the result of cancelling a run.
type CancelResult struct {
	RunID           string `json:"run_id"`
	Cancelled       bool   `json:"cancelled"`
	AlreadyFinished bool   `json:"already_finished"`
}

// CancelRun cancels a run. Repeating it is harmless.
func (a *API) CancelRun(ctx context.Context, id string) (*CancelResult, error) {
	var body struct {
		Success         bool `json:"success"`
		AlreadyTerminal bool `json:"alreadyTerminal"`
	}
	req := client.Request{Method: http.MethodPost, Path: "/api/pipeline/" + url.PathEscape(id), Body: map[string]string{"action": "cancel"}, Idempotent: true}
	if _, err := a.C.Do(ctx, req, &body); err != nil {
		return nil, err
	}
	return &CancelResult{RunID: id, Cancelled: body.Success && !body.AlreadyTerminal, AlreadyFinished: body.AlreadyTerminal}, nil
}

// LogLine is one pipeline log entry.
type LogLine struct {
	rawTime string
	Time    string          `json:"time"`
	Level   string          `json:"level"`
	Stage   string          `json:"stage"`
	Message string          `json:"message"`
	Details json.RawMessage `json:"details,omitempty"`
}

// LogFilter narrows `run logs`.
type LogFilter struct {
	Stage string
	Level string
	Limit int // newest N, at most 500
}

// RunLogs returns the newest log lines of a run, oldest first.
func (a *API) RunLogs(ctx context.Context, id string, f LogFilter) ([]LogLine, int, error) {
	q := url.Values{}
	setIf(q, "stage", f.Stage)
	setIf(q, "level", f.Level)
	if f.Limit > 0 {
		q.Set("limit", strconv.Itoa(f.Limit))
	}
	var body struct {
		Logs []struct {
			LoggedAt *string         `json:"logged_at"`
			Level    *string         `json:"level"`
			Stage    *string         `json:"stage"`
			Message  *string         `json:"message"`
			Details  json.RawMessage `json:"details"`
		} `json:"logs"`
		Total int `json:"total"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: "/api/pipeline/" + url.PathEscape(id) + "/logs", Query: q}, &body); err != nil {
		return nil, 0, err
	}
	out := make([]LogLine, 0, len(body.Logs))
	for _, l := range body.Logs {
		d := l.Details
		if string(d) == "null" || string(d) == `""` {
			d = nil
		}
		out = append(out, LogLine{rawTime: str(l.LoggedAt), Time: isoTime(str(l.LoggedAt)), Level: str(l.Level), Stage: str(l.Stage), Message: str(l.Message), Details: d})
	}
	return out, body.Total, nil
}

func setIf(q url.Values, k, v string) {
	if v != "" {
		q.Set(k, v)
	}
}

// RawTime is the timestamp exactly as iCORE sent it (full precision), for de-duplication.
func (l LogLine) RawTime() string { return l.rawTime }
