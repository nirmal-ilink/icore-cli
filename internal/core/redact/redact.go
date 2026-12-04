// Package redact decides what counts as a secret and removes it from anything icore
// prints or logs: connector settings, debug logs of requests and responses.
package redact

import (
	"encoding/json"
	"regexp"
	"strings"
)

// secretKeyWords are normalised (lowercase, no '_', '-', '.' or spaces) fragments that
// mark a key as secret.
var secretKeyWords = []string{
	"password", "passwd", "pwd", "secret", "token", "apikey", "accountkey", "accesskey",
	"privatekey", "serviceaccountkey", "sastoken", "credential", "connectionstring", "signature",
	"authorization", "cookie",
}

func normaliseKey(k string) string {
	return strings.NewReplacer("_", "", "-", "", ".", "", " ", "").Replace(strings.ToLower(k))
}

// IsSecretKey reports whether a field or header name looks like it holds a secret.
func IsSecretKey(k string) bool {
	n := normaliseKey(k)
	if n == "sas" || strings.HasSuffix(n, "sas") {
		return true
	}
	for _, w := range secretKeyWords {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

// LooksMasked reports whether a value is (partly) a masked secret, such as "••••••".
func LooksMasked(v any) bool {
	s, ok := v.(string)
	return ok && strings.Contains(s, "•")
}

// PublicMap copies m without secret-like keys or masked values, at any depth.
// extraSecret names one more key to drop (a connector type's secret field).
func PublicMap(m map[string]any, extraSecret string) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		if (extraSecret != "" && strings.EqualFold(k, extraSecret)) || IsSecretKey(k) || LooksMasked(v) {
			continue
		}
		if sub, ok := v.(map[string]any); ok {
			out[k] = PublicMap(sub, "")
			continue
		}
		out[k] = v
	}
	return out
}

// FindSecretKey returns the dotted path of the first secret-like key ("" if none).
func FindSecretKey(m map[string]any, prefix string) string {
	for k, v := range m {
		if IsSecretKey(k) {
			return prefix + k
		}
		if sub, ok := v.(map[string]any); ok {
			if f := FindSecretKey(sub, prefix+k+"."); f != "" {
				return f
			}
		}
	}
	return ""
}

// Token-shaped strings: JWTs, Databricks PATs, OAuth codes in URLs, bearer values.
var tokenPatterns = []*regexp.Regexp{
	regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`),
	regexp.MustCompile(`dapi[0-9a-f]{20,}(-\d+)?`),
	regexp.MustCompile(`(?i)(bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`),
}

// queryParam matches name=value pairs in URLs, form bodies and free text (after a
// separator, whitespace, comma or parenthesis).
var queryParam = regexp.MustCompile(`([?&;#\s,(]|^)([A-Za-z0-9_.\-]+)=([^&;#\s"',)]*)`)

// secretParamNames are query/form names that carry secrets but are not caught by IsSecretKey.
var secretParamNames = map[string]bool{"code": true, "sig": true, "idtoken": true, "xamzsignature": true, "xamzcredential": true, "codeverifier": true}

// Text removes token-shaped strings and the values of secret-looking query or form
// parameters (code, sig, anything IsSecretKey matches) from free text.
func Text(s string) string {
	s = queryParam.ReplaceAllStringFunc(s, func(m string) string {
		sub := queryParam.FindStringSubmatch(m)
		if IsSecretKey(sub[2]) || secretParamNames[normaliseKey(sub[2])] {
			return sub[1] + sub[2] + "=[REDACTED]"
		}
		return m
	})
	for _, re := range tokenPatterns {
		s = re.ReplaceAllString(s, "[REDACTED]")
	}
	return urlUserinfo.ReplaceAllString(s, "${1}[REDACTED]@")
}

// urlUserinfo matches credentials embedded in a URL (scheme://user:password@host),
// such as a JDBC or database connection string in a log line.
var urlUserinfo = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.\-]*://)[^/\s:@]+:[^/\s@]+@`)

// JSON returns body with the values of secret-like keys replaced, at any depth, and
// token-shaped strings removed. Non-JSON bodies only get the token scrub.
func JSON(body []byte) string {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return Text(string(body))
	}
	b, err := json.Marshal(scrub(v))
	if err != nil {
		return "[unprintable]"
	}
	return Text(string(b))
}

func scrub(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		// {"name":"password","value":"x"} / {"key":"api_key","value":"x"}: the secret
		// is named by a sibling field.
		namedSecret := false
		for _, nk := range []string{"name", "key", "field", "parameter"} {
			if n, ok := t[nk].(string); ok && IsSecretKey(n) {
				namedSecret = true
			}
		}
		for k, val := range t {
			if IsSecretKey(k) || LooksMasked(val) || (namedSecret && (k == "value" || k == "data")) {
				out[k] = "[REDACTED]"
				continue
			}
			out[k] = scrub(val)
		}
		return out
	case string:
		// JSON carried inside a string ("config": "{\"password\": ...}").
		if s := strings.TrimSpace(t); strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") {
			var inner any
			if json.Unmarshal([]byte(s), &inner) == nil {
				if b, err := json.Marshal(scrub(inner)); err == nil {
					return string(b)
				}
			}
		}
		return t
	case []any:
		for i := range t {
			t[i] = scrub(t[i])
		}
		return t
	}
	return v
}
