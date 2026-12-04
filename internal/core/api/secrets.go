package api

import "strings"

// secretKeyWords are normalised (lowercase, no '_' or '-') fragments that mark a key
// as secret. One list serves both directions: refusing secrets in spec files and
// never printing them from server responses.
var secretKeyWords = []string{
	"password", "passwd", "pwd", "secret", "token", "apikey", "accountkey", "accesskey",
	"privatekey", "serviceaccountkey", "sastoken", "sas", "credential", "connectionstring", "signature",
}

func normaliseKey(k string) string {
	k = strings.ToLower(k)
	return strings.NewReplacer("_", "", "-", "", ".", "", " ", "").Replace(k)
}

// IsSecretKey reports whether a setting name looks like it holds a secret.
func IsSecretKey(k string) bool {
	n := normaliseKey(k)
	if n == "sas" || strings.HasSuffix(n, "sas") {
		return true
	}
	for _, w := range secretKeyWords {
		if w == "sas" {
			continue
		}
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

// looksMasked reports whether a value is (partly) a masked secret, such as "••••••".
func looksMasked(v any) bool {
	s, ok := v.(string)
	return ok && strings.Contains(s, "•")
}

// publicSettings copies settings without secret-like keys or masked values, at any depth.
func publicSettings(in map[string]any, secretField string) map[string]any {
	out := map[string]any{}
	for k, v := range in {
		if strings.EqualFold(k, secretField) || IsSecretKey(k) || looksMasked(v) {
			continue
		}
		if m, ok := v.(map[string]any); ok {
			out[k] = publicSettings(m, "")
			continue
		}
		out[k] = v
	}
	return out
}

// findSecretKey returns the first secret-like key in settings, at any depth ("" if none).
func findSecretKey(in map[string]any, prefix string) string {
	for k, v := range in {
		if IsSecretKey(k) {
			return prefix + k
		}
		if m, ok := v.(map[string]any); ok {
			if f := findSecretKey(m, prefix+k+"."); f != "" {
				return f
			}
		}
	}
	return ""
}
