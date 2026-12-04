package redact

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Personal data in logs. --debug is for diagnosing a request, not for reading the
// data: by default bodies are logged as their shape (keys, types, lengths) with only
// values that carry no personal data kept (ids, status, codes, timestamps, counts),
// email addresses are removed from any text, and query values that hold search text
// or people are masked.

// maxShapeBody bounds the work for one logged body: larger bodies are only measured.
const maxShapeBody = 1 << 20

var emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9\-]+(\.[A-Za-z0-9\-]+)*\.[A-Za-z]{2,}`)

// Personal removes secrets (Text) and email addresses from free text.
func Personal(s string) string {
	return emailPattern.ReplaceAllString(Text(s), "[EMAIL]")
}

// safeValueKeys are normalised keys whose string values are kept in a body shape:
// identifiers, states and codes, never names, addresses or record attributes.
var safeValueKeys = map[string]bool{
	"status": true, "state": true, "level": true, "stage": true, "stages": true, "currentstage": true,
	"stagesrequested": true, "category": true, "decision": true, "finaldecision": true,
	"stewarddecision": true, "reviewstatus": true, "action": true, "module": true, "type": true,
	"kind": true, "code": true, "errorcode": true, "error": true, "message": true, "origin": true,
	"dataorigin": true, "matchsource": true, "mode": true, "method": true, "apiversion": true,
	"platform": true, "appversion": true, "role": true, "sortby": true, "sortdir": true,
	"domain": true, "domains": true, "domaincontext": true, "metric": true, "loadtype": true,
	"sourcetype": true, "connectortype": true, "targettype": true, "health": true,
}

func safeKey(k string) bool {
	n := normaliseKey(k)
	return safeValueKeys[n] || strings.HasSuffix(n, "id") || strings.HasSuffix(n, "ids") ||
		strings.HasSuffix(n, "at") || strings.HasSuffix(n, "time") || strings.HasSuffix(n, "date")
}

// Shape describes a JSON body without its personal data: objects and arrays keep
// their structure, numbers, booleans and null are kept, strings are kept only under
// safe keys (and then with emails and secrets removed); other strings become
// "<string N>". Secret-like keys are "[REDACTED]". A body that is not JSON is
// described by its length.
func Shape(body []byte) string {
	if len(body) > maxShapeBody {
		return fmt.Sprintf("[%d bytes, not shown]", len(body))
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return fmt.Sprintf("[%d bytes, not JSON]", len(body))
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(shape(v, false)); err != nil {
		return "[unprintable]"
	}
	return strings.TrimSpace(b.String())
}

func shape(v any, keep bool) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			if IsSecretKey(k) || LooksMasked(val) {
				out[k] = "[REDACTED]"
				continue
			}
			out[k] = shape(val, safeKey(k))
		}
		return out
	case []any:
		for i := range t {
			t[i] = shape(t[i], keep)
		}
		return t
	case string:
		if keep {
			return Personal(t)
		}
		return fmt.Sprintf("<string %d>", len([]rune(t)))
	}
	return v
}

// personalParams are query parameters whose values are search text or people.
var personalParams = map[string]bool{"search": true, "q": true, "query": true, "user": true, "email": true, "name": true}

// URL removes secrets and personal values from a URL for logging: secret parameters
// (Text), search text and user filters, and email addresses anywhere in it.
func URL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery == "" {
		return Personal(raw)
	}
	q := u.Query()
	for k := range q {
		if personalParams[normaliseKey(k)] {
			q[k] = []string{"[MASKED]"}
		}
	}
	u.RawQuery = q.Encode()
	return Personal(u.String())
}
