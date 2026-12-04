package api

import (
	"fmt"
	"regexp"
	"strings"
)

// BulkOutcome is the result of a bulk decision: the server's preview, and the write
// when one was made (not on a dry run).
type BulkOutcome struct {
	DryRun   bool         `json:"dry_run"`
	Decision string       `json:"decision"`
	Preview  *BulkPreview `json:"preview"`
	Result   *BulkResult  `json:"result,omitempty"`
}

// BulkUndoResult is the result of undoing one bulk decision.
type BulkUndoResult struct {
	RequestID string `json:"request_id"`
	Undone    int    `json:"undone"`
}

// MetricsResult maps a metric name to the rows iCORE computes for it. Row columns are
// defined by iCORE per metric.
type MetricsResult map[string][]map[string]any

// AuditModules and AuditStatuses are the values the audit log filters accept.
var (
	AuditModules  = []string{"auth", "dashboard", "connectors", "pipeline", "match-review", "users", "steward", "system"}
	AuditStatuses = []string{"success", "failure", "warning"}
)

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// Validate checks the filter before it is sent.
func (f AuditFilter) Validate() error {
	for _, d := range []string{f.Since, f.Until} {
		if d != "" && !isoDate.MatchString(d) {
			return fmt.Errorf("dates must be YYYY-MM-DD, got %q", d)
		}
	}
	if f.Module != "" && !contains(AuditModules, f.Module) {
		return fmt.Errorf("unknown module %q (modules: %s)", f.Module, strings.Join(AuditModules, ", "))
	}
	if f.Status != "" && !contains(AuditStatuses, f.Status) {
		return fmt.Errorf("status must be %s", strings.Join(AuditStatuses, ", "))
	}
	return nil
}

// Describe summarises the filter in one line ("run=… category=possible …"), for
// confirmation prompts.
func (f PairFilter) Describe() string {
	var parts []string
	add := func(k, v string) {
		if v != "" {
			parts = append(parts, k+"="+strings.Join(strings.Fields(v), " "))
		}
	}
	add("run", f.RunID)
	add("entity", f.EntityID)
	add("connector", f.ConnectorID)
	add("category", f.Category)
	add("status", f.ReviewStatus)
	add("search", f.Search)
	add("origin", f.Origin)
	add("domain", f.Domain)
	add("sample", f.Sample)
	if f.ConfidenceMin != nil {
		add("min-confidence", fmt.Sprint(*f.ConfidenceMin))
	}
	if f.ConfidenceMax != nil {
		add("max-confidence", fmt.Sprint(*f.ConfidenceMax))
	}
	if len(f.QueueItemIDs) > 0 {
		add("queue-items", fmt.Sprintf("%d ids", len(f.QueueItemIDs)))
	}
	return strings.Join(parts, " ")
}

// ScopeFlags is the filter's scope as icore command-line flags (--run, --entity,
// --connector, --queue-items), for hints that name the command to run.
func (f PairFilter) ScopeFlags() string {
	var parts []string
	if f.RunID != "" {
		parts = append(parts, "--run "+f.RunID)
	}
	if f.EntityID != "" {
		parts = append(parts, "--entity "+f.EntityID)
	}
	if f.ConnectorID != "" {
		parts = append(parts, "--connector "+f.ConnectorID)
	}
	if len(f.QueueItemIDs) > 0 {
		parts = append(parts, "--queue-items "+strings.Join(f.QueueItemIDs, ","))
	}
	return strings.Join(parts, " ")
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
