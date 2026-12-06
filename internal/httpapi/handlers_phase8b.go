package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

var vulnClasses = []string{"IDOR", "BFLA", "SQLi", "XSS", "SSRF", "business_logic", "auth_bypass", "injection_other"}

type endpointImportRequest struct {
	Source  string            `json:"source"`
	Records []json.RawMessage `json:"records"`
}

func normalizeEndpoint(source string, raw json.RawMessage) (store.EndpointImport, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return store.EndpointImport{}, err
	}
	get := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k].(string); ok && v != "" {
				return v
			}
		}
		return ""
	}
	reqObj, _ := m["request"].(map[string]any)
	if reqObj != nil {
		if v, ok := reqObj["method"].(string); ok && v != "" {
			m["method"] = v
		}
		if u, ok := reqObj["url"].(string); ok && u != "" {
			m["url"] = u
		}
	}
	rawURL := get("url", "input", "matched-at", "endpoint")
	method := strings.ToUpper(get("method"))
	if method == "" {
		method = "GET"
	}
	path := rawURL
	if u, err := url.Parse(rawURL); err == nil && u.Path != "" {
		path = u.Path
		if u.RawQuery != "" {
			path += "?" + u.RawQuery
		}
	}
	if path == "" {
		path = get("path", "route", "uri")
	}
	if path == "" {
		return store.EndpointImport{}, errInvalidEndpoint
	}
	params := m["params"]
	pb, _ := json.Marshal(params)
	if len(pb) == 0 || string(pb) == "null" {
		pb = []byte("[]")
	}
	return store.EndpointImport{Method: method, Path: path, Source: source, DetectedTech: get("tech", "detected_tech", "webserver"), Params: pb, AuthRequired: strings.Contains(strings.ToLower(rawURL), "auth")}, nil
}

var errInvalidEndpoint = &endpointErr{"endpoint record has no path"}

type endpointErr struct{ s string }

func (e *endpointErr) Error() string { return e.s }
func (s *Server) importEndpoints(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req endpointImportRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !model.Contains([]string{"httpx", "katana", "nuclei", "openapi", "graphql", "js"}, req.Source) {
		writeValidation(w, "source must be httpx, katana, nuclei, openapi, graphql or js")
		return
	}
	if len(req.Records) > 5000 {
		writeValidation(w, "too many records")
		return
	}
	created := 0
	failed := []string{}
	for _, raw := range req.Records {
		in, err := normalizeEndpoint(req.Source, raw)
		if err != nil {
			failed = append(failed, err.Error())
			continue
		}
		if _, err := s.store.UpsertEndpoint(r.Context(), id, in); err == nil {
			created++
		} else {
			failed = append(failed, err.Error())
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"source": req.Source, "accepted": created, "failed": failed})
}
func (s *Server) listEndpoints(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	items, err := s.store.ListEndpoints(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "endpoints")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

type endpointTestRequest struct {
	VulnerabilityClass string     `json:"vulnerability_class"`
	PrincipalID        *uuid.UUID `json:"principal_id"`
	Result             string     `json:"result"`
	EvidenceID         *uuid.UUID `json:"evidence_id"`
}

func (s *Server) createEndpointTest(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	ep, err := s.store.GetEndpoint(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "endpoint")
		return
	}
	var req endpointTestRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !model.Contains(vulnClasses, req.VulnerabilityClass) {
		writeValidation(w, "unknown vulnerability_class")
		return
	}
	if req.Result == "" {
		req.Result = "untested"
	}
	if !model.Contains([]string{"untested", "tested_clean", "tested_vulnerable", "inconclusive"}, req.Result) {
		writeValidation(w, "invalid result")
		return
	}
	t, err := s.store.UpsertEndpointTest(r.Context(), ep.ID, req.VulnerabilityClass, req.PrincipalID, req.Result, req.EvidenceID)
	if err != nil {
		s.storeErr(w, err, "endpoint test")
		return
	}
	writeJSON(w, http.StatusCreated, t)
}
func (s *Server) coverageMatrix(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	eps, err := s.store.ListEndpoints(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "endpoints")
		return
	}
	tests, err := s.store.ListEndpointTests(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "tests")
		return
	}
	prs, err := s.store.ListPrincipals(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "principals")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"endpoints": eps, "tests": tests, "principals": prs, "classes": vulnClasses})
}
func (s *Server) verifyFinding(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	f, err := s.store.GetFinding(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "finding")
		return
	}
	if f.EvidenceID == nil {
		writeValidation(w, "finding has no evidence to verify")
		return
	}
	ev, err := s.store.GetEvidence(r.Context(), *f.EvidenceID)
	if err != nil {
		s.storeErr(w, err, "evidence")
		return
	}
	var sr storedHTTPRequest
	_ = json.Unmarshal(ev.Request, &sr)
	if sr.URL == "" {
		sr.URL = ev.URL
	}
	if sr.Method == "" {
		sr.Method = ev.Method
	}
	if sr.URL == "" {
		writeValidation(w, "evidence has no request URL")
		return
	}

	token, err := s.ServiceToken()
	if err != nil {
		s.storeErr(w, err, "service token")
		return
	}

	// Resolve the recorded principal context once; every reproduction uses it.
	headers := map[string]string{}
	for k, v := range sr.Headers {
		headers[k] = v
	}
	if ev.PrincipalID != nil {
		_, enc, err := s.store.LatestPrincipalSession(r.Context(), *ev.PrincipalID)
		if err != nil {
			writeValidation(w, "finding principal has no captured session")
			return
		}
		stateRaw, err := s.cipher.Decrypt(enc)
		if err != nil {
			s.storeErr(w, err, "decrypt principal")
			return
		}
		var state struct {
			Cookies []struct{ Name, Value string } `json:"cookies"`
			Headers map[string]string              `json:"headers"`
		}
		_ = json.Unmarshal([]byte(stateRaw), &state)
		var cookies []string
		for _, c := range state.Cookies {
			if c.Name != "" {
				cookies = append(cookies, c.Name+"="+c.Value)
			}
		}
		if len(cookies) > 0 {
			headers["Cookie"] = strings.Join(cookies, "; ")
		}
		for k, v := range state.Headers {
			headers[k] = v
		}
	}

	attempts := []map[string]any{}
	consistent := 0
	for i := 0; i < 2; i++ {
		// Every attempt gets its own fresh worker session.
		sess, err := s.store.CreateSession(r.Context(), store.CreateSessionParams{TaskID: f.TaskID, AgentRole: "worker", ModelProfile: "verifier"})
		if err != nil {
			attempts = append(attempts, map[string]any{"attempt": i + 1, "error": "create verifier session: " + err.Error()})
			continue
		}
		_ = s.store.StartSession(r.Context(), sess.ID, "verifier")
		gateBody := map[string]any{"session_id": sess.ID, "tool_name": "hackbot_http_request",
			"input": map[string]any{"method": sr.Method, "url": sr.URL, "headers": headers, "body": rawBodyValue(sr.Body)}}
		status, gateResp, err := s.apiJSON(r.Context(), token, http.MethodPost, fmt.Sprintf("/api/tasks/%s/tool-calls", f.TaskID), gateBody)
		decision := "gate_error"
		toolCallID := any(nil)
		if v, ok := gateResp["tool_call_id"].(string); ok {
			toolCallID = v
		}
		if err != nil {
			attempts = append(attempts, map[string]any{"attempt": i + 1, "session_id": sess.ID, "decision": decision, "error": err.Error()})
			continue
		}
		switch status {
		case http.StatusOK:
			decision = fmt.Sprint(gateResp["decision"])
		case http.StatusAccepted:
			decision = "pending_approval"
			attempts = append(attempts, map[string]any{"attempt": i + 1, "session_id": sess.ID, "tool_call_id": toolCallID, "decision": decision, "approval_id": gateResp["approval_id"]})
			raw, _ := json.Marshal(attempts)
			_ = s.store.SetFindingVerification(r.Context(), id, "unverified", "verification paused: reproduction requires human approval", raw)
			writeJSON(w, http.StatusOK, map[string]any{"finding_id": id, "verification_status": "unverified", "verification_reason": "verification paused: reproduction requires human approval", "attempts": attempts, "threshold": "2-of-2"})
			return
		case http.StatusForbidden:
			decision = "denied"
		default:
			decision = fmt.Sprintf("gate_http_%d", status)
		}
		if status != http.StatusOK {
			attempts = append(attempts, map[string]any{"attempt": i + 1, "session_id": sess.ID, "tool_call_id": toolCallID, "decision": decision})
			continue
		}
		// Gate approved; execute exactly the gated request.
		var rdr io.Reader
		if body := rawBodyValue(sr.Body); body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		httpReq, err := http.NewRequestWithContext(r.Context(), strings.ToUpper(sr.Method), sr.URL, rdr)
		if err != nil {
			attempts = append(attempts, map[string]any{"attempt": i + 1, "session_id": sess.ID, "tool_call_id": toolCallID, "decision": decision, "error": err.Error()})
			continue
		}
		for k, v := range headers {
			if !strings.EqualFold(k, "host") {
				httpReq.Header.Set(k, v)
			}
		}
		start := time.Now()
		resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(httpReq)
		if err != nil {
			attempts = append(attempts, map[string]any{"attempt": i + 1, "session_id": sess.ID, "tool_call_id": toolCallID, "decision": decision, "error": err.Error()})
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		resp.Body.Close()
		h := sha256.Sum256(body)
		sc := resp.StatusCode
		reqPayload, _ := json.Marshal(map[string]any{"method": sr.Method, "url": sr.URL, "headers": headers, "body": rawBodyValue(sr.Body)})
		respPayload, _ := json.Marshal(map[string]any{"status": resp.StatusCode, "body": string(body)})
		verEv, _ := s.store.CreateEvidence(r.Context(), store.CreateEvidenceParams{TaskID: &f.TaskID, PrincipalID: ev.PrincipalID, Request: reqPayload, Response: respPayload, Method: sr.Method, URL: sr.URL, StatusCode: &sc, Source: "tool"})
		attempts = append(attempts, map[string]any{"attempt": i + 1, "session_id": sess.ID, "tool_call_id": toolCallID, "decision": decision, "status": resp.StatusCode, "sha256": hex.EncodeToString(h[:]), "evidence_id": verEv.ID, "latency_ms": time.Since(start).Milliseconds()})
		if i > 0 && attempts[i-1]["status"] == attempts[i]["status"] && attempts[i-1]["sha256"] == attempts[i]["sha256"] {
			consistent = 1
		}
	}
	status := "failed"
	reason := "reproduction did not reach 2-of-2 consistency"
	if consistent == 1 && len(attempts) == 2 {
		status = "eligible"
		reason = "2-of-2 consistent reproductions"
	}
	raw, _ := json.Marshal(attempts)
	_ = s.store.SetFindingVerification(r.Context(), id, status, reason, raw)
	writeJSON(w, http.StatusOK, map[string]any{"finding_id": id, "verification_status": status, "verification_reason": reason, "attempts": attempts, "threshold": "2-of-2"})
}

func fingerprintFor(endpoint, method, path, param, class string) string {
	h := sha256.Sum256([]byte(strings.Join([]string{strings.ToLower(endpoint), strings.ToUpper(method), path, param, class}, "|")))
	return hex.EncodeToString(h[:])
}

var _ = errInvalidEndpoint
var _ = fingerprintFor

func (s *Server) findingContributions(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	items, err := s.store.ListFindingContributions(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "contributions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}
