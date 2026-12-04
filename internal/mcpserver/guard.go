package mcpserver

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/nirmal-ilink/icore-cli/internal/core/api"
	"github.com/nirmal-ilink/icore-cli/internal/core/auth"
	"github.com/nirmal-ilink/icore-cli/internal/core/errs"
	"github.com/nirmal-ilink/icore-cli/internal/core/redact"
)

// Guards that do not trust the agent. An agent's arguments (confirm: true,
// expected_count) stop accidents, not a prompt-injected agent, so the MCP server
// also: asks the human through the client before destructive calls, caps how many
// writes it makes, keeps id-addressed calls inside the server's domain scope, and
// cleans and bounds what it returns.

// ---- write budget -----------------------------------------------------------------

const (
	DefaultWriteLimit = 30
	writeWindow       = 10 * time.Minute
)

// writeBudget allows at most limit write or destructive calls per rolling window.
type writeBudget struct {
	mu    sync.Mutex
	limit int
	calls []time.Time
}

func (b *writeBudget) take(now time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	limit := b.limit
	if limit == 0 {
		limit = DefaultWriteLimit
	}
	keep := b.calls[:0]
	for _, t := range b.calls {
		if now.Sub(t) < writeWindow {
			keep = append(keep, t)
		}
	}
	b.calls = keep
	if len(b.calls) >= limit {
		wait := writeWindow - now.Sub(b.calls[0])
		return &errs.Error{Code: errs.Retryable, Retryable: true,
			Message: fmt.Sprintf("write limit reached: %d write calls in %s", limit, writeWindow),
			Hint:    fmt.Sprintf("ask the user; the next write is allowed in %s (the server's --write-limit sets this)", wait.Round(time.Second))}
	}
	b.calls = append(b.calls, now)
	return nil
}

// refund gives back the most recent call (one that only asked for confirmation).
func (b *writeBudget) refund() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n := len(b.calls); n > 0 {
		b.calls = b.calls[:n-1]
	}
}

// ---- human confirmation -------------------------------------------------------------

type requestKey struct{}

// confirmSchema asks one yes/no question in the client's confirmation form.
func confirmSchema() *jsonschema.Schema {
	return &jsonschema.Schema{Type: "object", Required: []string{"confirm"},
		Properties: map[string]*jsonschema.Schema{
			"confirm": {Type: "boolean", Title: "Proceed", Description: "Tick to let the agent do this."},
		}}
}

// needInput carries an input-required result (protocol 2026-07-28 and later): the
// client asks its user, then calls the tool again with the answer.
type needInput struct{ res *mcp.CallToolResult }

func (needInput) Error() string { return "waiting for the user's confirmation" }

// confirmKey signs confirmation round trips, so an answer only counts for the exact
// call it was asked about.
var confirmKey = func() []byte {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic(err)
	}
	return k
}()

// confirmTTL is how long the user's answer to a confirmation prompt stays usable.
const confirmTTL = 5 * time.Minute

// usedStates holds request states already spent: an answer counts once.
var usedStates sync.Map

// callDigest binds a confirmation to the tool name and its exact (canonical) arguments.
func callDigest(req *mcp.CallToolRequest, nonce string, expiry int64) string {
	var args any
	_ = json.Unmarshal(req.Params.Arguments, &args)
	canon, _ := json.Marshal(args)
	m := hmac.New(sha256.New, confirmKey)
	fmt.Fprintf(m, "%s|%s|%d|", req.Params.Name, nonce, expiry)
	m.Write(canon)
	return hex.EncodeToString(m.Sum(nil))
}

// newCallState is "<nonce>.<expiry unix>.<hmac>": unique per prompt, short-lived and
// tied to the call.
func newCallState(req *mcp.CallToolRequest, now time.Time) string {
	n := make([]byte, 16)
	_, _ = rand.Read(n)
	nonce := hex.EncodeToString(n)
	exp := now.Add(confirmTTL).Unix()
	return fmt.Sprintf("%s.%d.%s", nonce, exp, callDigest(req, nonce, exp))
}

// spendCallState accepts a state once, for the same call, before it expires.
func spendCallState(req *mcp.CallToolRequest, state string, now time.Time) error {
	parts := strings.Split(state, ".")
	bad := &errs.Error{Code: errs.Usage, Message: "the confirmation does not belong to this call; nothing was changed"}
	if len(parts) != 3 {
		return bad
	}
	var exp int64
	if _, err := fmt.Sscan(parts[1], &exp); err != nil {
		return bad
	}
	if !hmac.Equal([]byte(parts[2]), []byte(callDigest(req, parts[0], exp))) {
		return bad
	}
	if now.Unix() > exp {
		return &errs.Error{Code: errs.Usage, Message: "the confirmation expired; nothing was changed", Hint: "call the tool again to ask the user again"}
	}
	if _, used := usedStates.LoadOrStore(parts[0], exp); used {
		return &errs.Error{Code: errs.Usage, Message: "this confirmation was already used; nothing was changed", Hint: "call the tool again to ask the user again"}
	}
	return nil
}

// confirmWithHuman asks the person at the MCP client (elicitation) and proceeds only
// on an explicit yes. A client that cannot ask is refused: the agent's own
// confirm: true is not enough for a destructive call.
func confirmWithHuman(ctx context.Context, question, cliEquivalent string) error {
	req, _ := ctx.Value(requestKey{}).(*mcp.CallToolRequest)
	refuse := &errs.Error{Code: errs.Usage,
		Message: "this MCP client cannot ask you to confirm, so icore will not make this change for the agent",
		Hint:    "run it yourself with the CLI: " + cliEquivalent}
	if req == nil || req.Session == nil || req.Params == nil {
		return refuse
	}
	declined := &errs.Error{Code: errs.General, Message: "the user did not confirm; nothing was changed", Hint: "do not retry unless the user asks"}
	answered := func(r *mcp.ElicitResult) error {
		if r != nil && r.Action == "accept" && r.Content["confirm"] == true {
			return nil
		}
		return declined
	}
	params := &mcp.ElicitParams{Mode: "form", Message: auth.Printable(question), RequestedSchema: confirmSchema()}

	// The retry of an input-required round trip carries the answer.
	if resp, ok := req.Params.InputResponses["confirm"]; ok {
		if err := spendCallState(req, req.Params.RequestState, time.Now()); err != nil {
			return err
		}
		r, _ := resp.(*mcp.ElicitResult)
		return answered(r)
	}
	// Protocols before 2026-07-28: ask now, inside this call.
	r, err := req.Session.Elicit(ctx, params)
	switch {
	case err == nil:
		return answered(r)
	case strings.Contains(err.Error(), "multi round-trip") || strings.Contains(err.Error(), "cannot be sent while serving a request"):
		return needInput{&mcp.CallToolResult{InputRequests: mcp.InputRequestMap{"confirm": params}, RequestState: newCallState(req, time.Now())}}
	case strings.Contains(err.Error(), "does not support elicitation") || strings.Contains(err.Error(), `does not support "form"`):
		return refuse
	}
	return &errs.Error{Code: errs.General, Message: "asking for confirmation failed: " + err.Error(), Hint: "nothing was changed"}
}

// ---- domain scope -----------------------------------------------------------------

// inScope refuses objects outside the server's --domain scope. With no scope every
// domain is allowed; with a scope, an object whose domain is unknown is refused.
func (h *toolHost) inScope(what, domain string) error {
	scope := h.domains()
	if len(scope) == 0 {
		return nil
	}
	for _, d := range scope {
		if strings.EqualFold(d, domain) {
			return nil
		}
	}
	return &errs.Error{Code: errs.NotFound,
		Message: fmt.Sprintf("%s is outside this server's domain scope (%s)", what, strings.Join(scope, ", "))}
}

func (h *toolHost) scoped() bool { return len(h.domains()) > 0 }

func (h *toolHost) checkConnector(ctx context.Context, a *api.API, id string) (*api.Connector, error) {
	c, err := a.Connector(ctx, id)
	if err != nil {
		return nil, err
	}
	return c, h.inScope("connector "+id, c.Domain)
}

func (h *toolHost) checkEntity(ctx context.Context, a *api.API, id string) error {
	if !h.scoped() {
		return nil
	}
	e, err := a.Entity(ctx, id)
	if err != nil {
		return err
	}
	return h.inScope("entity "+id, e.Domain)
}

func (h *toolHost) checkRun(ctx context.Context, a *api.API, id string) (*api.RunDetail, error) {
	r, err := a.Run(ctx, id)
	if err != nil || !h.scoped() {
		return r, err
	}
	switch {
	case r.ConnectorID != "":
		_, err = h.checkConnector(ctx, a, r.ConnectorID)
	case r.EntityID != "":
		err = h.checkEntity(ctx, a, r.EntityID)
	default:
		err = h.inScope("run "+id, "")
	}
	return r, err
}

func (h *toolHost) checkPair(ctx context.Context, a *api.API, pairID, runID string) error {
	if !h.scoped() {
		return nil
	}
	p, err := a.GetPair(ctx, pairID, runID)
	if err != nil {
		return err
	}
	return h.inScope("pair "+pairID, p.Domain)
}

// ---- results ------------------------------------------------------------------------

// maxToolResult bounds one tool result (it is sent twice: structured and as text).
const maxToolResult = 512 << 10

// cleanResult removes invisible and control characters (which can hide instructions
// from a reviewer) and token-shaped strings from every string in v, and refuses
// results too large for an agent's context.
func cleanResult[T any](v T) (T, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return v, err
	}
	var generic any
	if err := json.Unmarshal(b, &generic); err != nil {
		return v, err
	}
	b, err = json.Marshal(cleanValue(generic))
	if err != nil {
		return v, err
	}
	if len(b) > maxToolResult {
		return v, &errs.Error{Code: errs.Usage,
			Message: fmt.Sprintf("the result is %d KiB, over the %d KiB limit for one tool call", len(b)>>10, maxToolResult>>10),
			Hint:    "narrow the request: a lower limit, more filters, or fewer metrics"}
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		return v, err
	}
	return out, nil
}

func cleanValue(v any) any {
	switch t := v.(type) {
	case string:
		return redact.Text(auth.Printable(t))
	case []any:
		for i := range t {
			t[i] = cleanValue(t[i])
		}
		return t
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[auth.Printable(k)] = cleanValue(val)
		}
		return out
	}
	return v
}

// viaMCP marks notes written by an agent, so stewards can tell them apart.
func viaMCP(notes string) string {
	if notes == "" {
		return "[via icore mcp]"
	}
	return "[via icore mcp] " + notes
}

// clientCanConfirm reports whether the connected client declared the elicitation
// capability (a confirmation prompt it can show the user).
func clientCanConfirm(ctx context.Context) bool {
	req, _ := ctx.Value(requestKey{}).(*mcp.CallToolRequest)
	if req == nil || req.Session == nil {
		return false
	}
	ip := req.Session.InitializeParams()
	return ip != nil && ip.Capabilities != nil && ip.Capabilities.Elicitation != nil
}
