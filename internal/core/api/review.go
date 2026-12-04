package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/nirmal-ilink/icore-cli/internal/core/client"
)

// Decisions a steward can record (iCORE's STEWARD_DECISIONS).
var Decisions = []string{"confirmed", "rejected", "merged", "split", "deferred", "skipped"}

// Categories of match pairs.
var Categories = []string{"possible", "auto", "no_match", "all"}

// PairID joins two record ids into iCORE's pair id ("idA::idB", smaller id first).
func PairID(a, b string) string {
	if b < a {
		a, b = b, a
	}
	return a + "::" + b
}

// SplitPairID validates and splits "idA::idB".
func SplitPairID(id string) (string, string, error) {
	parts := strings.Split(id, "::")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("%q is not a pair id (expected <record-a>::<record-b>)", id)
	}
	return parts[0], parts[1], nil
}

// Pair is the CLI's stable view of a match pair.
type Pair struct {
	ID              string   `json:"id"`
	IDA             string   `json:"id_a"`
	IDB             string   `json:"id_b"`
	NameA           string   `json:"name_a"`
	NameB           string   `json:"name_b"`
	Confidence      *float64 `json:"confidence"`
	EntityID        string   `json:"entity_id"`
	EntityName      string   `json:"entity_name"`
	RunID           string   `json:"run_id"`
	QueueItemID     string   `json:"queue_item_id"`
	ConnectorID     string   `json:"connector_id"`
	Origin          string   `json:"origin"`
	MatchSource     string   `json:"match_source"`
	Reason          string   `json:"reason"`
	StewardDecision string   `json:"steward_decision"`
	FinalDecision   string   `json:"final_decision"`
	DecidedBy       string   `json:"decided_by"`
	DecidedAt       string   `json:"decided_at"`
	MatchedAt       string   `json:"matched_at"`
}

type rawPair struct {
	IDA             string   `json:"idA"`
	IDB             string   `json:"idB"`
	LegalNameA      *string  `json:"legalNameA"`
	LegalNameB      *string  `json:"legalNameB"`
	Confidence      *float64 `json:"confidence"`
	EntityID        *string  `json:"entityId"`
	EntityName      *string  `json:"entityName"`
	RunID           *string  `json:"runId"`
	QueueItemID     *string  `json:"queueItemId"`
	ConnectionID    *string  `json:"connectionId"`
	DataOrigin      *string  `json:"dataOrigin"`
	MatchSource     *string  `json:"matchSource"`
	Reason          *string  `json:"reason"`
	StewardDecision *string  `json:"stewardDecision"`
	FinalDecision   *string  `json:"finalDecision"`
	DecidedBy       *string  `json:"decidedBy"`
	DecidedAt       *string  `json:"decidedAt"`
	MatchedAt       *string  `json:"matchedAt"`
}

func (r rawPair) view() Pair {
	return Pair{ID: PairID(r.IDA, r.IDB), IDA: r.IDA, IDB: r.IDB, NameA: str(r.LegalNameA), NameB: str(r.LegalNameB),
		Confidence: r.Confidence, EntityID: str(r.EntityID), EntityName: str(r.EntityName), RunID: str(r.RunID),
		QueueItemID: str(r.QueueItemID), ConnectorID: str(r.ConnectionID), Origin: str(r.DataOrigin), MatchSource: str(r.MatchSource),
		Reason: str(r.Reason), StewardDecision: str(r.StewardDecision), FinalDecision: str(r.FinalDecision),
		DecidedBy: str(r.DecidedBy), DecidedAt: isoTime(str(r.DecidedAt)), MatchedAt: isoTime(str(r.MatchedAt))}
}

// PairFilter narrows pair listings, stats and bulk actions.
type PairFilter struct {
	RunID         string   `json:"runId,omitempty"`
	EntityID      string   `json:"entityId,omitempty"`
	ConnectorID   string   `json:"connectionId,omitempty"`
	Category      string   `json:"category,omitempty"`
	ReviewStatus  string   `json:"reviewStatus,omitempty"`
	ConfidenceMin *float64 `json:"confidenceMin,omitempty"`
	ConfidenceMax *float64 `json:"confidenceMax,omitempty"`
	Search        string   `json:"search,omitempty"`
	Origin        string   `json:"origin,omitempty"`
	Sample        string   `json:"sample,omitempty"`
	QueueItemIDs  []string `json:"queueItemIds,omitempty"`
	// Domain is the single-domain filter the bulk endpoint accepts.
	Domain  string   `json:"domain,omitempty"`
	Domains []string `json:"-"`
	SortBy  string   `json:"-"`
	SortDir string   `json:"-"`
}

func (f PairFilter) query() url.Values {
	q := url.Values{}
	setIf(q, "runId", f.RunID)
	setIf(q, "entityId", f.EntityID)
	setIf(q, "connectionId", f.ConnectorID)
	setIf(q, "category", f.Category)
	setIf(q, "reviewStatus", f.ReviewStatus)
	setIf(q, "search", f.Search)
	setIf(q, "origin", f.Origin)
	setIf(q, "sample", f.Sample)
	setIf(q, "sortBy", f.SortBy)
	setIf(q, "sortDir", f.SortDir)
	if f.ConfidenceMin != nil {
		q.Set("confidenceMin", strconv.FormatFloat(*f.ConfidenceMin, 'f', -1, 64))
	}
	if f.ConfidenceMax != nil {
		q.Set("confidenceMax", strconv.FormatFloat(*f.ConfidenceMax, 'f', -1, 64))
	}
	if len(f.Domains) > 0 {
		q.Set("domains", strings.Join(f.Domains, ","))
	}
	return q
}

// PairsPage lists one page of match pairs; pageSize is at most 200.
func (a *API) PairsPage(ctx context.Context, f PairFilter, page, pageSize int) (Page[Pair], error) {
	q := f.query()
	q.Set("page", strconv.Itoa(page))
	q.Set("pageSize", strconv.Itoa(pageSize))
	var body struct {
		Pairs []rawPair `json:"pairs"`
		Total int       `json:"total"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: "/api/match-review", Query: q}, &body); err != nil {
		return Page[Pair]{}, err
	}
	out := make([]Pair, len(body.Pairs))
	for i, r := range body.Pairs {
		out[i] = r.view()
	}
	return Page[Pair]{Items: out, Total: body.Total}, nil
}

// PairDetail is a pair with both records and its decision history.
type PairDetail struct {
	Pair
	Domain          string          `json:"domain"`
	RecordA         json.RawMessage `json:"record_a"`
	RecordB         json.RawMessage `json:"record_b"`
	OtherAttributes json.RawMessage `json:"other_attributes,omitempty"`
	DecisionHistory json.RawMessage `json:"decision_history"`
}

func pairPath(pairID string) string { return "/api/match-review/" + url.PathEscape(pairID) }

// GetPair returns one pair. runID scopes it to a run's queue (optional).
func (a *API) GetPair(ctx context.Context, pairID, runID string) (*PairDetail, error) {
	if _, _, err := SplitPairID(pairID); err != nil {
		return nil, &client.Error{Kind: client.KindValidation, Message: err.Error()}
	}
	q := url.Values{}
	setIf(q, "runId", runID)
	var body struct {
		Pair            rawPair         `json:"pair"`
		Domain          *string         `json:"domain"`
		EntityA         json.RawMessage `json:"entityA"`
		EntityB         json.RawMessage `json:"entityB"`
		OtherAttributes json.RawMessage `json:"otherAttributes"`
		DecisionHistory json.RawMessage `json:"decisionHistory"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: pairPath(pairID), Query: q}, &body); err != nil {
		return nil, err
	}
	d := &PairDetail{Pair: body.Pair.view(), Domain: str(body.Domain), RecordA: body.EntityA, RecordB: body.EntityB,
		OtherAttributes: body.OtherAttributes, DecisionHistory: body.DecisionHistory}
	if len(d.DecisionHistory) == 0 || string(d.DecisionHistory) == "null" {
		d.DecisionHistory = json.RawMessage("[]")
	}
	return d, nil
}

// Verdict is iCORE's AI verdict on a pair.
type Verdict struct {
	PairID          string          `json:"pair_id"`
	RunID           string          `json:"run_id"`
	Status          string          `json:"status"`
	Decision        string          `json:"decision"`
	Confidence      *float64        `json:"confidence"`
	ReasonCode      string          `json:"reason_code"`
	Reason          string          `json:"reason"`
	Model           string          `json:"model"`
	JudgedAt        string          `json:"judged_at"`
	Guard           json.RawMessage `json:"guard,omitempty"`
	NotJudgedReason string          `json:"not_judged_reason,omitempty"`
}

// PairVerdict returns the stored AI verdict (read-only; it does not call a model).
func (a *API) PairVerdict(ctx context.Context, pairID, runID string) (*Verdict, error) {
	q := url.Values{}
	setIf(q, "runId", runID)
	var body struct {
		PairID          string  `json:"pairId"`
		RunID           *string `json:"runId"`
		Status          string  `json:"status"`
		NotJudgedReason *string `json:"notJudgedReason"`
		Verdict         *struct {
			Decision   *string         `json:"decision"`
			Confidence *float64        `json:"confidence"`
			ReasonCode *string         `json:"reasonCode"`
			Reason     *string         `json:"reason"`
			Model      *string         `json:"model"`
			JudgedAt   *string         `json:"judgedAt"`
			Guard      json.RawMessage `json:"guard"`
		} `json:"verdict"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: pairPath(pairID) + "/ai-verdict", Query: q}, &body); err != nil {
		return nil, err
	}
	v := &Verdict{PairID: body.PairID, RunID: str(body.RunID), Status: body.Status, NotJudgedReason: str(body.NotJudgedReason)}
	if body.Verdict != nil {
		v.Decision, v.Confidence, v.ReasonCode, v.Reason = str(body.Verdict.Decision), body.Verdict.Confidence, str(body.Verdict.ReasonCode), str(body.Verdict.Reason)
		v.Model, v.JudgedAt = str(body.Verdict.Model), isoTime(str(body.Verdict.JudgedAt))
		if len(body.Verdict.Guard) > 0 && string(body.Verdict.Guard) != "null" {
			v.Guard = body.Verdict.Guard
		}
	}
	return v, nil
}

// ResolveRequest records a steward decision on a pair.
type ResolveRequest struct {
	Decision    string `json:"decision"`
	Notes       string `json:"notes,omitempty"`
	RunID       string `json:"runId,omitempty"`
	QueueItemID string `json:"queueItemId,omitempty"`
}

// Decision is the result of resolve or undo.
type Decision struct {
	PairID               string `json:"pair_id"`
	Decision             string `json:"decision"`
	DecisionID           string `json:"decision_id"`
	SupersededDecisionID string `json:"superseded_decision_id,omitempty"`
	UndoneDecisionID     string `json:"undone_decision_id,omitempty"`
	RestoredDecision     string `json:"restored_decision,omitempty"`
	RunID                string `json:"run_id"`
	QueueItemID          string `json:"queue_item_id"`
}

// ResolvePair appends a decision. Not retried: each call appends a new decision row.
func (a *API) ResolvePair(ctx context.Context, pairID string, r ResolveRequest) (*Decision, error) {
	var body struct {
		PairID               string  `json:"pairId"`
		Decision             string  `json:"decision"`
		RunID                *string `json:"runId"`
		QueueItemID          *string `json:"queueItemId"`
		DecisionID           string  `json:"decisionId"`
		SupersededDecisionID *string `json:"supersededDecisionId"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodPost, Path: pairPath(pairID) + "/resolve", Body: r}, &body); err != nil {
		return nil, err
	}
	return &Decision{PairID: body.PairID, Decision: body.Decision, DecisionID: body.DecisionID,
		SupersededDecisionID: str(body.SupersededDecisionID), RunID: str(body.RunID), QueueItemID: str(body.QueueItemID)}, nil
}

// UndoDecision reverts the caller's latest decision on a pair (appends a restore row).
func (a *API) UndoDecision(ctx context.Context, pairID, decisionID, runID, queueItemID string) (*Decision, error) {
	req := map[string]string{"decisionId": decisionID}
	if runID != "" {
		req["runId"] = runID
	}
	if queueItemID != "" {
		req["queueItemId"] = queueItemID
	}
	var body struct {
		PairID           string  `json:"pairId"`
		RunID            *string `json:"runId"`
		QueueItemID      *string `json:"queueItemId"`
		UndoneDecisionID string  `json:"undoneDecisionId"`
		UndoneDecision   string  `json:"undoneDecision"`
		RestoredDecision *string `json:"restoredDecision"`
		DecisionID       string  `json:"decisionId"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodPost, Path: pairPath(pairID) + "/undo", Body: req}, &body); err != nil {
		return nil, err
	}
	return &Decision{PairID: pairID, Decision: body.UndoneDecision, DecisionID: body.DecisionID, UndoneDecisionID: body.UndoneDecisionID,
		RestoredDecision: str(body.RestoredDecision), RunID: str(body.RunID), QueueItemID: str(body.QueueItemID)}, nil
}

// ReviewStats summarises the review queue.
type ReviewStats struct {
	TotalPairs         int64                       `json:"total_pairs"`
	ReviewedPairs      int64                       `json:"reviewed_pairs"`
	ByCategory         map[string]int64            `json:"by_category"`
	ByDecision         map[string]int64            `json:"by_decision"`
	ByCategoryDecision map[string]map[string]int64 `json:"by_category_decision"`
}

// ReviewStats returns queue counts for a scope.
func (a *API) ReviewStats(ctx context.Context, f PairFilter) (*ReviewStats, error) {
	var body struct {
		TotalPairs         int64                       `json:"totalPairs"`
		ReviewedPairs      int64                       `json:"reviewedPairs"`
		ByCategory         map[string]int64            `json:"byCategory"`
		ByDecision         map[string]int64            `json:"byDecision"`
		ByCategoryDecision map[string]map[string]int64 `json:"byCategoryDecision"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: "/api/review-queue/stats", Query: f.query()}, &body); err != nil {
		return nil, err
	}
	nested := map[string]map[string]int64{}
	for k, v := range body.ByCategoryDecision {
		nested[snakeKey(k)] = snakeKeys(v)
	}
	return &ReviewStats{TotalPairs: body.TotalPairs, ReviewedPairs: body.ReviewedPairs, ByCategory: snakeKeys(body.ByCategory),
		ByDecision: snakeKeys(body.ByDecision), ByCategoryDecision: nested}, nil
}

// snakeKeys names categories and decisions the way the CLI's flags do ("noMatch"
// from iCORE becomes "no_match"), so a value from the output can be passed back.
func snakeKeys(m map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(m))
	for k, v := range m {
		out[snakeKey(k)] += v
	}
	return out
}

func snakeKey(k string) string {
	var b strings.Builder
	for i, r := range k {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// BulkPreview is the server's dry run of a bulk decision.
type BulkPreview struct {
	Matched        int `json:"matched"`
	AlreadyDecided int `json:"already_decided"`
	MaxItems       int `json:"max_items"`
}

// BulkPreview counts the pairs a bulk decision would touch. It writes nothing.
func (a *API) BulkPreview(ctx context.Context, f PairFilter) (*BulkPreview, error) {
	var body struct {
		Matched        int `json:"matched"`
		AlreadyDecided int `json:"alreadyDecided"`
		MaxItems       int `json:"maxItems"`
	}
	req := client.Request{Method: http.MethodPost, Path: "/api/review-queue/bulk", Body: map[string]any{"action": "preview", "filters": f}, Idempotent: true}
	if _, err := a.C.Do(ctx, req, &body); err != nil {
		return nil, err
	}
	return &BulkPreview{Matched: body.Matched, AlreadyDecided: body.AlreadyDecided, MaxItems: body.MaxItems}, nil
}

// BulkResult is the outcome of a bulk apply.
type BulkResult struct {
	Written    int    `json:"written"`
	Superseded int    `json:"superseded"`
	Decision   string `json:"decision"`
	RequestID  string `json:"request_id"`
}

// BulkApply writes a decision to every pair in the filter. expected must be the
// preview's count: iCORE refuses (409) if the set changed in between. Not retried.
func (a *API) BulkApply(ctx context.Context, f PairFilter, decision, notes string, expected int) (*BulkResult, error) {
	b := map[string]any{"action": "apply", "filters": f, "decision": decision, "expectedCount": expected}
	if notes != "" {
		b["notes"] = notes
	}
	var body struct {
		Written    int    `json:"written"`
		Superseded int    `json:"superseded"`
		Decision   string `json:"decision"`
		RequestID  string `json:"requestId"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodPost, Path: "/api/review-queue/bulk", Body: b}, &body); err != nil {
		return nil, err
	}
	return &BulkResult{Written: body.Written, Superseded: body.Superseded, Decision: body.Decision, RequestID: body.RequestID}, nil
}

// BulkUndo reverts the decisions of one bulk apply that are still the latest.
func (a *API) BulkUndo(ctx context.Context, f PairFilter, requestID string) (int, error) {
	var body struct {
		Undone int `json:"undone"`
	}
	req := client.Request{Method: http.MethodPost, Path: "/api/review-queue/bulk", Body: map[string]any{"action": "undo", "filters": f, "undoOf": requestID}, Idempotent: true}
	if _, err := a.C.Do(ctx, req, &body); err != nil {
		return 0, err
	}
	return body.Undone, nil
}
