package httpapi

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
)

// reportSensitiveExact covers short keys that must match exactly to avoid
// over-redacting ordinary fields such as "author".
var reportSensitiveExact = map[string]struct{}{
	"auth": {}, "jwt": {}, "bearer": {},
}

// reportSensitiveSubstrings covers header/body variants: session_token,
// x-access-token, otp_code, saml_assertion, password_confirmation, etc.
var reportSensitiveSubstrings = []string{
	"authorization", "proxyauthorization", "cookie", "setcookie",
	"password", "passwd", "pwd", "secret", "token", "apikey", "session",
	"csrf", "xsrf", "otp", "totp", "mfa", "privatekey", "saml", "jwt", "bearer",
}

var redactBareTokenRE = regexp.MustCompile(`^[A-Za-z0-9_\-\.]{24,}$`)

func redactNormalizeKey(k string) string {
	k = strings.ToLower(strings.TrimSpace(k))
	k = strings.ReplaceAll(k, "-", "")
	k = strings.ReplaceAll(k, "_", "")
	return k
}

func redactSensitiveKey(k string) bool {
	n := redactNormalizeKey(k)
	if _, ok := reportSensitiveExact[n]; ok {
		return true
	}
	for _, s := range reportSensitiveSubstrings {
		if strings.Contains(n, s) {
			return true
		}
	}
	return false
}

// redactJSON recursively redacts credential-bearing JSON values. It is applied
// only to report copies; stored evidence and its SHA256 are never mutated.
func redactJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" || string(raw) == "{}" || string(raw) == "[]" {
		return raw
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return json.RawMessage(`"[REDACTED]"`)
	}
	out, err := json.Marshal(redactValue(v))
	if err != nil {
		return json.RawMessage(`"[REDACTED]"`)
	}
	return out
}

func redactValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			switch {
			case redactSensitiveKey(k):
				out[k] = "[REDACTED]"
			case strings.EqualFold(k, "headers"):
				out[k] = redactHeaders(val)
			case strings.EqualFold(k, "body"):
				out[k] = redactBody(val)
			case strings.EqualFold(k, "url"):
				if s, ok := val.(string); ok {
					out[k] = redactURLString(s)
				} else {
					out[k] = redactValue(val)
				}
			default:
				out[k] = redactValue(val)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = redactValue(val)
		}
		return out
	case string:
		return redactEmbeddedString(x)
	default:
		return v
	}
}

func redactHeaders(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return redactValue(v)
	}
	out := make(map[string]any, len(m))
	for k, val := range m {
		if redactSensitiveKey(k) {
			out[k] = "[REDACTED]"
		} else {
			out[k] = val
		}
	}
	return out
}

func redactBody(v any) any {
	if s, ok := v.(string); ok {
		return redactEmbeddedString(s)
	}
	return redactValue(v)
}

func redactEmbeddedString(s string) string {
	trimmed := strings.TrimSpace(s)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "bearer ") || strings.HasPrefix(lower, "basic ") {
		return "[REDACTED]"
	}
	if redactBareTokenRE.MatchString(trimmed) {
		return "[REDACTED]"
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") ||
		strings.HasPrefix(trimmed, "ws://") || strings.HasPrefix(trimmed, "wss://") {
		return redactURLString(trimmed)
	}
	if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Valid([]byte(trimmed)) {
		var v any
		if json.Unmarshal([]byte(trimmed), &v) == nil {
			if b, err := json.Marshal(redactValue(v)); err == nil {
				return string(b)
			}
		}
	}
	return redactFormLikeString(s)
}

func redactURLString(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.RawQuery == "" {
		return s
	}
	q := u.Query()
	for k := range q {
		if redactSensitiveKey(k) {
			q.Set(k, "[REDACTED]")
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func redactFormLikeString(s string) string {
	// Form bodies and query-like strings; QueryUnescape/Encode preserves safe
	// fields while replacing values for sensitive keys.
	if !strings.Contains(s, "=") {
		return s
	}
	vals, err := url.ParseQuery(s)
	if err != nil || len(vals) == 0 {
		return s
	}
	changed := false
	for k := range vals {
		if redactSensitiveKey(k) {
			vals.Set(k, "[REDACTED]")
			changed = true
		}
	}
	if !changed {
		return s
	}
	return vals.Encode()
}
