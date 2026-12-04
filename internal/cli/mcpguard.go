package cli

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
	"github.com/nirmal-ilink/icore-cli/internal/core/redact"
)

// Guards that do not trust the agent. An agent's arguments (confirm: true,
// expected_count) stop accidents, not a prompt-injected agent, so the MCP server
// also: asks the human through the client before destructive calls, caps how many
// writes it makes, keeps id-addressed calls inside the server's domain scope, and
// cleans and bounds what it returns.

// ---- write budget -----------------------------------------------------------------

const (
	defaultWriteLimit = 30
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
		limit = defaultWriteLimit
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
		return &Error{Code: ExitRetryable, Retryable: true,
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

// callState binds a confirmation to the tool name and its exact (canonical) arguments.
func callState(req *mcp.CallToolRequest) string {
	var args any
	_ = json.Unmarshal(req.Params.Arguments, &args)
	canon, _ := json.Marshal(args)
	m := hmac.New(sha256.New, confirmKey)
	m.Write([]byte(req.Params.Name))
	m.Write([]byte{0})
	m.Write(canon)
	return hex.EncodeToString(m.Sum(nil))
}

// confirmWithHuman asks the person at the MCP client (elicitation) and proceeds only
// on an explicit yes. A client that cannot ask is refused: the agent's own
// confirm: true is not enough for a destructive call.
func confirmWithHuman(ctx context.Context, question, cliEquivalent string) error {
	req, _ := ctx.Value(requestKey{}).(*mcp.CallToolRequest)
	refuse := &Error{Code: ExitUsage,
		Message: "this MCP client cannot ask you to confirm, so icore will not make this change for the agent",
		Hint:    "run it yourself with the CLI: " + cliEquivalent}
	if req == nil || req.Session == nil || req.Params == nil {
		return refuse
	}
	declined := &Error{Code: ExitError, Message: "the user did not confirm; nothing was changed", Hint: "do not retry unless the user asks"}
	answered := func(r *mcp.ElicitResult) error {
		if r != nil && r.Action == "accept" && r.Content["confirm"] == true {
			return nil
		}
		return declined
	}
	params := &mcp.ElicitParams{Mode: "form", Message: auth.Printable(question), RequestedSchema: confirmSchema()}

	// The retry of an input-required round trip carries the answer.
	if resp, ok := req.Params.InputResponses["confirm"]; ok {
		if !hmac.Equal([]byte(req.Params.RequestState), []byte(callState(req))) {
			return &Error{Code: ExitUsage, Message: "the confirmation does not belong to this call; nothing was changed"}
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
		return needInput{&mcp.CallToolResult{InputRequests: mcp.InputRequestMap{"confirm": params}, RequestState: callState(req)}}
	case strings.Contains(err.Error(), "does not support elicitation") || strings.Contains(err.Error(), `does not support "form"`):
		return refuse
	}
	return &Error{Code: ExitError, Message: "asking for confirmation failed: " + err.Error(), Hint: "nothing was changed"}
}

// ---- domain scope -----------------------------------------------------------------

// inScope refuses objects outside the server's --domain scope. With no scope every
// domain is allowed; with a scope, an object whose domain is unknown is refused.
func (h *mcpHost) inScope(what, domain string) error {
	scope := h.domains()
	if len(scope) == 0 {
		return nil
	}
	for _, d := range scope {
		if strings.EqualFold(d, domain) {
			return nil
		}
	}
	return &Error{Code: ExitNotFound,
		Message: fmt.Sprintf("%s is outside this server's domain scope (%s)", what, strings.Join(scope, ", "))}
}

func (h *mcpHost) scoped() bool { return len(h.domains()) > 0 }

func (h *mcpHost) checkConnector(ctx context.Context, a *api.API, id string) (*api.Connector, error) {
	c, err := a.Connector(ctx, id)
	if err != nil {
		return nil, err
	}
	return c, h.inScope("connector "+id, c.Domain)
}

func (h *mcpHost) checkEntity(ctx context.Context, a *api.API, id string) error {
	if !h.scoped() {
		return nil
	}
	e, err := a.Entity(ctx, id)
	if err != nil {
		return err
	}
	return h.inScope("entity "+id, e.Domain)
}

func (h *mcpHost) checkRun(ctx context.Context, a *api.API, id string) (*api.RunDetail, error) {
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

func (h *mcpHost) checkPair(ctx context.Context, a *api.API, pairID, runID string) error {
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
		return v, &Error{Code: ExitUsage,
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
