package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// refreshPrincipalSession merges browser/HTTP cookie rotation into the latest
// encrypted session state. It is service/admin only and never returns state,
// cookies, or credentials.
func (s *Server) refreshPrincipalSession(w http.ResponseWriter, r *http.Request) {
	if roleFrom(r.Context()) != "admin" && userFrom(r.Context()) != "orchestrator" {
		writeErr(w, http.StatusForbidden, "forbidden", "only service/admin may refresh principal session state", nil)
		return
	}
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	p, err := s.store.GetPrincipal(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	ps, enc, err := s.store.LatestPrincipalSession(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "principal session")
		return
	}
	raw, err := s.cipher.Decrypt(enc)
	if err != nil {
		s.storeErr(w, err, "decrypt session")
		return
	}
	var state map[string]any
	if err := json.Unmarshal([]byte(raw), &state); err != nil || state == nil {
		state = map[string]any{}
	}
	var req struct {
		Cookies []map[string]any  `json:"cookies"`
		Headers map[string]string `json:"headers"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.Cookies) > 200 || len(req.Headers) > 100 {
		writeValidation(w, "too many cookies or headers")
		return
	}
	state["cookies"] = mergeStateCookies(state["cookies"], req.Cookies)
	state["headers"] = mergeStateHeaders(state["headers"], req.Headers)
	next, err := json.Marshal(state)
	if err != nil {
		s.storeErr(w, err, "encode session")
		return
	}
	nextEnc, err := s.cipher.Encrypt(string(next))
	if err != nil {
		s.storeErr(w, err, "encrypt session")
		return
	}
	ttl := p.SessionTTLSeconds
	if ttl <= 0 {
		ttl = 3600
	}
	expires := earliestStateCookieExpiry(state["cookies"])
	if expires == nil {
		t := time.Now().Add(time.Duration(ttl) * time.Second)
		expires = &t
	}
	ps, err = s.store.RefreshPrincipalSession(r.Context(), id, nextEnc, expires)
	if err != nil {
		s.storeErr(w, err, "refresh principal session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"session": map[string]any{
			"captured_at": ps.CapturedAt,
			"expires_at":  ps.ExpiresAt,
			"status":      ps.Status,
		},
	})
}

func stateCookieKey(name, domain, path string) string {
	return name + "\x00" + domain + "\x00" + path
}

func stateCookieString(c map[string]any, key string) string {
	v, _ := c[key].(string)
	return v
}

func stateCookieDeleted(c map[string]any, now time.Time) bool {
	for _, k := range []string{"max_age", "maxAge", "Max-Age"} {
		if n, ok := cookieNumber(c[k]); ok && n <= 0 {
			return true
		}
	}
	if exp, ok := cookieExpiry(c, now); ok && !exp.After(now) {
		return true
	}
	return false
}

func cookieNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(n, 64)
		return f, err == nil
	}
	return 0, false
}

func cookieExpiry(c map[string]any, now time.Time) (time.Time, bool) {
	for _, k := range []string{"max_age", "maxAge", "Max-Age"} {
		if n, ok := cookieNumber(c[k]); ok && n > 0 {
			return now.Add(time.Duration(n) * time.Second), true
		}
	}
	if n, ok := cookieNumber(c["expires"]); ok {
		if n <= 0 {
			return time.Time{}, false
		}
		return time.Unix(int64(n), 0), true
	}
	s, _ := c["expires"].(string)
	if strings.TrimSpace(s) == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339, time.RFC3339Nano, http.TimeFormat, time.RFC1123} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func mergeStateCookies(existing any, incoming []map[string]any) []any {
	now := time.Now()
	out := []any{}
	index := map[string]int{}
	if arr, ok := existing.([]any); ok {
		for _, v := range arr {
			c, _ := v.(map[string]any)
			if c == nil || stateCookieString(c, "name") == "" {
				continue
			}
			key := stateCookieKey(stateCookieString(c, "name"), stateCookieString(c, "domain"), stateCookieString(c, "path"))
			index[key] = len(out)
			out = append(out, c)
		}
	}
	for _, raw := range incoming {
		c := map[string]any{}
		for k, v := range raw {
			c[k] = v
		}
		name := stateCookieString(c, "name")
		if name == "" {
			continue
		}
		domain := stateCookieString(c, "domain")
		path := stateCookieString(c, "path")
		if domain == "" || path == "" {
			for _, v := range out {
				old, _ := v.(map[string]any)
				if old != nil && stateCookieString(old, "name") == name &&
					(domain == "" || stateCookieString(old, "domain") == domain) {
					if domain == "" {
						domain = stateCookieString(old, "domain")
					}
					if path == "" {
						path = stateCookieString(old, "path")
					}
					break
				}
			}
		}
		if path == "" {
			path = "/"
		}
		c["domain"] = domain
		c["path"] = path
		key := stateCookieKey(name, domain, path)
		if stateCookieDeleted(c, now) {
			if i, ok := index[key]; ok {
				out = append(out[:i], out[i+1:]...)
				index = map[string]int{}
				for j, v := range out {
					old, _ := v.(map[string]any)
					if old != nil {
						index[stateCookieKey(stateCookieString(old, "name"), stateCookieString(old, "domain"), stateCookieString(old, "path"))] = j
					}
				}
			}
			continue
		}
		if i, ok := index[key]; ok {
			out[i] = c
		} else {
			index[key] = len(out)
			out = append(out, c)
		}
	}
	return out
}

func mergeStateHeaders(existing any, incoming map[string]string) map[string]any {
	out := map[string]any{}
	if cur, ok := existing.(map[string]any); ok {
		for k, v := range cur {
			out[k] = v
		}
	}
	for k, v := range incoming {
		found := false
		for old := range out {
			if strings.EqualFold(old, k) {
				out[old] = v
				found = true
				break
			}
		}
		if !found {
			out[k] = v
		}
	}
	return out
}

func earliestStateCookieExpiry(v any) *time.Time {
	arr, _ := v.([]any)
	var earliest *time.Time
	now := time.Now()
	for _, item := range arr {
		c, _ := item.(map[string]any)
		if c == nil {
			continue
		}
		if exp, ok := cookieExpiry(c, now); ok {
			if earliest == nil || exp.Before(*earliest) {
				cp := exp
				earliest = &cp
			}
		}
	}
	return earliest
}
