package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/nirmal-ilink/icore-cli/internal/core/client"
)

// Metrics are the dashboard metrics iCORE computes (real data only).
var Metrics = []string{"kpi-records", "kpi-gold", "sources", "match-status", "activity", "resolution", "origin-summary"}

// Metric returns the rows of one dashboard metric, as iCORE reports them.
func (a *API) Metric(ctx context.Context, name string, domains []string) ([]map[string]any, error) {
	q := url.Values{"metric": {name}}
	if len(domains) > 0 {
		q.Set("domains", strings.Join(domains, ","))
	}
	var body struct {
		Rows []map[string]any `json:"rows"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: "/api/dashboard/metrics", Query: q}, &body); err != nil {
		return nil, err
	}
	if body.Rows == nil {
		body.Rows = []map[string]any{}
	}
	return body.Rows, nil
}

// AuditEvent is one audit log entry.
type AuditEvent struct {
	ID         string          `json:"id"`
	Time       string          `json:"time"`
	User       string          `json:"user"`
	Action     string          `json:"action"`
	Module     string          `json:"module"`
	Status     string          `json:"status"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	Metadata   json.RawMessage `json:"metadata,omitempty"`
}

// AuditFilter narrows the audit log. Dates are YYYY-MM-DD.
type AuditFilter struct {
	Since  string
	Until  string
	Module string
	User   string
	Status string
}

func (f AuditFilter) query() url.Values {
	q := url.Values{}
	setIf(q, "startDate", f.Since)
	setIf(q, "endDate", f.Until)
	setIf(q, "module", f.Module)
	setIf(q, "user", f.User)
	setIf(q, "status", f.Status)
	return q
}

// AuditPage lists one page of audit events, newest first; pageSize is at most 200.
func (a *API) AuditPage(ctx context.Context, f AuditFilter, page, pageSize int) (Page[AuditEvent], error) {
	q := f.query()
	q.Set("page", strconv.Itoa(page))
	q.Set("pageSize", strconv.Itoa(pageSize))
	var body struct {
		Events []struct {
			EventID    string          `json:"eventId"`
			OccurredAt *string         `json:"occurredAt"`
			UserEmail  *string         `json:"userEmail"`
			Action     *string         `json:"action"`
			Module     *string         `json:"module"`
			Status     *string         `json:"status"`
			TargetType *string         `json:"targetType"`
			TargetID   *string         `json:"targetId"`
			Metadata   json.RawMessage `json:"metadata"`
		} `json:"events"`
		Total int `json:"total"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: "/api/audit", Query: q}, &body); err != nil {
		return Page[AuditEvent]{}, err
	}
	out := make([]AuditEvent, 0, len(body.Events))
	for _, e := range body.Events {
		m := e.Metadata
		if string(m) == "null" {
			m = nil
		}
		out = append(out, AuditEvent{ID: e.EventID, Time: isoTime(str(e.OccurredAt)), User: str(e.UserEmail), Action: str(e.Action),
			Module: str(e.Module), Status: str(e.Status), TargetType: str(e.TargetType), TargetID: str(e.TargetID), Metadata: m})
	}
	return Page[AuditEvent]{Items: out, Total: body.Total}, nil
}

// AuditCSV returns iCORE's CSV export of the audit log (up to 50,000 rows).
func (a *API) AuditCSV(ctx context.Context, f AuditFilter) ([]byte, error) {
	q := f.query()
	q.Set("format", "csv")
	res, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: "/api/audit", Query: q}, nil)
	if err != nil {
		return nil, err
	}
	return res.Body, nil
}
