package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

var vulnClasses = model.VulnerabilityClasses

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
	host, path := "", ""
	if u, err := url.Parse(rawURL); err == nil && u.Path != "" {
		host = u.Host
		path = u.Path
	}
	if path == "" {
		path = get("path", "route", "uri")
	}
	if path == "" {
		return store.EndpointImport{}, errInvalidEndpoint
	}
	paramSet := []any{}
	if a, ok := m["params"].([]any); ok {
		paramSet = append(paramSet, a...)
	}
	if u, err := url.Parse(rawURL); err == nil {
		for k := range u.Query() {
			paramSet = append(paramSet, k)
		}
	}
	// unique scalar keys
	seen := map[string]bool{}
	uniq := []any{}
	for _, v := range paramSet {
		s := fmt.Sprint(v)
		if s != "" && !seen[s] {
			seen[s] = true
			uniq = append(uniq, v)
		}
	}
	pb, _ := json.Marshal(uniq)
	return store.EndpointImport{Host: host, Method: method, Path: path, Source: source, DetectedTech: get("tech", "detected_tech", "webserver"), Params: pb, AuthRequired: false}, nil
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
	created, failed := s.importEndpointRecords(r.Context(), id, req)
	writeJSON(w, http.StatusOK, map[string]any{"source": req.Source, "accepted": created, "failed": failed})
}

func (s *Server) importEndpointRecords(ctx context.Context, engagementID uuid.UUID, req endpointImportRequest) (int, []string) {
	created := 0
	failed := []string{}
	for _, raw := range req.Records {
		in, err := normalizeEndpoint(req.Source, raw)
		if err != nil {
			failed = append(failed, err.Error())
			continue
		}
		if _, err := s.store.UpsertEndpoint(ctx, engagementID, in); err == nil {
			created++
		} else {
			failed = append(failed, err.Error())
		}
	}
	return created, failed
}

func (s *Server) importTaskEndpoints(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	task, err := s.store.GetTask(r.Context(), taskID)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	var req endpointImportRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !model.Contains([]string{"httpx", "katana", "nuclei", "openapi", "graphql", "js"}, req.Source) {
		writeValidation(w, "invalid source")
		return
	}
	if len(req.Records) > 5000 {
		writeValidation(w, "too many records")
		return
	}
	created, failed := s.importEndpointRecords(r.Context(), task.EngagementID, req)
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
	StatusCode         *int       `json:"status_code"`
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
	if req.StatusCode != nil && (*req.StatusCode == 401 || *req.StatusCode == 403) {
		_ = s.store.SetEndpointAuthRequired(r.Context(), ep.ID, true)
	}
	if req.StatusCode != nil && *req.StatusCode == 200 {
		_ = s.store.SetEndpointAuthRequired(r.Context(), ep.ID, false)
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
	eng, err := s.store.GetEngagement(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "engagement")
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
	writeJSON(w, http.StatusOK, map[string]any{"endpoints": eps, "tests": tests, "principals": prs,
		"classes": model.CoverageClasses(eng.CoverageProfile), "coverage_profile": eng.CoverageProfile})
}

// triageCoverage marks clearly non-applicable matrix cells inconclusive so the
// planner and workers focus on tests that can actually apply. It never
// overwrites an existing test and never claims a class is clean.
func (s *Server) triageCoverage(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	eng, err := s.store.GetEngagement(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	res, err := s.triageEngagementCoverage(r.Context(), eng)
	if err != nil {
		s.storeErr(w, err, "coverage triage")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// triageEngagementCoverage marks clearly non-applicable matrix cells
// inconclusive. It never overwrites an existing test and never claims a class
// is clean.
func (s *Server) triageEngagementCoverage(ctx context.Context, eng *model.Engagement) (map[string]any, error) {
	eps, err := s.store.ListEndpoints(ctx, eng.ID)
	if err != nil {
		return nil, err
	}
	prs, err := s.store.ListPrincipals(ctx, eng.ID)
	if err != nil {
		return nil, err
	}
	classes := model.CoverageClasses(eng.CoverageProfile)
	stateful := map[string]bool{
		"file_upload": true, "arbitrary_file_write": true, "command_injection": true,
		"XXE": true, "CSRF": true, "race_condition": true, "mass_assignment": true,
		"business_logic": true,
	}
	paramClasses := map[string]bool{
		"SQLi": true, "XSS": true, "SSRF": true, "path_traversal": true,
		"open_redirect": true, "SSTI": true, "NoSQLi": true, "LDAP_injection": true,
		"command_injection": true, "injection_other": true,
	}
	principals := make([]*uuid.UUID, 0, len(prs)+1)
	for i := range prs {
		principals = append(principals, &prs[i].ID)
	}
	principals = append(principals, nil) // unauthenticated
	rows := []store.TriageTest{}
	for _, ep := range eps {
		method := strings.ToUpper(strings.TrimSpace(ep.Method))
		var params []any
		_ = json.Unmarshal(ep.Params, &params)
		hasParams := len(params) > 0
		for _, class := range classes {
			nonApplicable := false
			switch method {
			case "GET", "HEAD", "OPTIONS":
				if stateful[class] {
					nonApplicable = true
				}
				if !hasParams && paramClasses[class] {
					nonApplicable = true
				}
			}
			if !nonApplicable {
				continue
			}
			for _, pid := range principals {
				rows = append(rows, store.TriageTest{EndpointID: ep.ID, Class: class, PrincipalID: pid})
			}
		}
	}
	inserted, err := s.store.BulkTriageEndpointTests(ctx, rows)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"engagement_id": eng.ID, "coverage_profile": eng.CoverageProfile,
		"classes": classes, "endpoints": len(eps), "principals": len(principals),
		"candidates": len(rows), "inserted": inserted,
		"message": "non-applicable cells marked inconclusive; existing tests preserved",
	}, nil
}

// verifierRequestBody reconstructs the exact body for replay. It supports
// plain strings, base64 binary bodies and multipart form-data with stored file
// bytes. Multipart file content is stored only when it fits the evidence
// budget; missing content is reported instead of silently sending an empty file.
func verifierRequestBody(sr storedHTTPRequest, headers map[string]string) ([]byte, error) {
	if sr.BodyB64 != "" {
		b, err := base64.StdEncoding.DecodeString(sr.BodyB64)
		if err != nil {
			return nil, fmt.Errorf("decode body_b64: %w", err)
		}
		return b, nil
	}
	if sr.Multipart != nil {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for k, v := range sr.Multipart.Fields {
			if err := w.WriteField(k, v); err != nil {
				return nil, err
			}
		}
		for _, f := range sr.Multipart.Files {
			if f.ContentB64 == "" {
				return nil, fmt.Errorf("multipart file %q has no stored content; replay not possible", f.Filename)
			}
			b, err := base64.StdEncoding.DecodeString(f.ContentB64)
			if err != nil {
				return nil, fmt.Errorf("decode multipart file %q: %w", f.Filename, err)
			}
			part, err := w.CreatePart(map[string][]string{
				"Content-Disposition": {fmt.Sprintf(`form-data; name="%s"; filename="%s"`, f.Field, f.Filename)},
				"Content-Type":        {f.ContentType},
			})
			if err != nil {
				return nil, err
			}
			if _, err := part.Write(b); err != nil {
				return nil, err
			}
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		// Replace any recorded Content-Type with the generated boundary.
		for k := range headers {
			if strings.EqualFold(k, "content-type") {
				delete(headers, k)
			}
		}
		headers["Content-Type"] = w.FormDataContentType()
		return buf.Bytes(), nil
	}
	return rawBodyBytes(sr.Body), nil
}

// rawBodyBytes returns the exact request body bytes from stored evidence.
// Strings are sent as-is (not JSON-quoted); structured bodies are JSON encoded.
func rawBodyBytes(raw json.RawMessage) []byte {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []byte(s)
	}
	var v any
	if json.Unmarshal(raw, &v) == nil {
		b, _ := json.Marshal(v)
		return b
	}
	return []byte(raw)
}

type verifyFindingRequest struct {
	Mode        string     `json:"mode"`
	PrincipalID *uuid.UUID `json:"principal_id"`
	Expect      string     `json:"expect"`
}

func (s *Server) verifyFinding(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var vr verifyFindingRequest
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &vr) {
			return
		}
	}
	mode := strings.ToLower(strings.TrimSpace(vr.Mode))
	if mode == "" {
		mode = "normalized"
	}
	if mode != "normalized" && mode != "exact" && mode != "status" {
		writeValidation(w, "mode must be normalized, exact or status")
		return
	}
	expect := strings.ToLower(strings.TrimSpace(vr.Expect))
	if expect == "" {
		expect = "same"
	}
	if expect != "same" && expect != "different" {
		writeValidation(w, "expect must be same or different")
		return
	}
	if expect == "different" && vr.PrincipalID == nil {
		writeValidation(w, "principal_id is required when expect=different")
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
	baseline := requestHeaders(sr.Headers)
	applyPrincipal := func(pid *uuid.UUID) (map[string]string, string, error) {
		h := map[string]string{}
		for k, v := range baseline {
			h[k] = v
		}
		if pid == nil {
			return h, "", nil
		}
		ps, enc, err := s.store.LatestPrincipalSession(r.Context(), *pid)
		if err != nil {
			return nil, "", fmt.Errorf("principal has no captured session: %w", err)
		}
		stateRaw, err := s.cipher.Decrypt(enc)
		if err != nil {
			return nil, "", err
		}
		var state struct {
			Cookies []struct{ Name, Value string } `json:"cookies"`
			Headers map[string]string              `json:"headers"`
		}
		if err := json.Unmarshal([]byte(stateRaw), &state); err != nil {
			return nil, "", err
		}
		var cookies []string
		for _, c := range state.Cookies {
			if c.Name != "" {
				cookies = append(cookies, c.Name+"="+c.Value)
			}
		}
		if len(cookies) > 0 {
			h["Cookie"] = strings.Join(cookies, "; ")
		}
		for k, v := range state.Headers {
			h[k] = v
		}
		return h, ps.ID.String(), nil
	}
	// Default verification uses the finding's recorded principal, same as 8b.
	target := vr.PrincipalID
	if target == nil && ev.PrincipalID != nil {
		target = ev.PrincipalID
	}
	headers, targetSessionLabel, err := applyPrincipal(target)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	origStatus := 0
	if ev.StatusCode != nil {
		origStatus = *ev.StatusCode
	} else {
		var er struct {
			Status int `json:"status"`
		}
		_ = json.Unmarshal(ev.Response, &er)
		origStatus = er.Status
	}
	var origResp struct {
		Status  int               `json:"status"`
		Body    string            `json:"body"`
		Headers map[string]string `json:"headers"`
	}
	_ = json.Unmarshal(ev.Response, &origResp)
	origBody := []byte(origResp.Body)
	origCT := contentTypeOf(origResp.Headers)
	if origCT == "" {
		origCT = contentTypeOf(requestHeaders(sr.Headers))
	}
	origNorm := hashNormalized(origStatus, origBody, origCT)
	origRaw := sha256Hex(origBody)

	token, err := s.ServiceToken()
	if err != nil {
		s.storeErr(w, err, "service token")
		return
	}
	attempts := []map[string]any{}
	okCount := 0
	type sessionState struct {
		id   uuid.UUID
		ok   bool
		done bool
	}
	verifierSessions := []sessionState{}
	defer func() {
		for _, st := range verifierSessions {
			if st.done {
				continue
			}
			status := "failed"
			if st.ok {
				status = "completed"
			}
			_ = s.store.FinishSession(context.Background(), st.id, status, "")
		}
	}()
	for i := 0; i < 2; i++ {
		sess, err := s.store.CreateSession(r.Context(), store.CreateSessionParams{TaskID: f.TaskID, AgentRole: "worker", ModelProfile: "verifier"})
		if err != nil {
			attempts = append(attempts, map[string]any{"attempt": i + 1, "error": "create verifier session: " + err.Error()})
			continue
		}
		ss := sessionState{id: sess.ID}
		verifierSessions = append(verifierSessions, ss)
		_ = s.store.StartSession(r.Context(), sess.ID, "verifier-"+sess.ID.String())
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
			verifierSessions[len(verifierSessions)-1].done = true
			_ = s.store.FinishSession(r.Context(), sess.ID, "failed", err.Error())
			continue
		}
		switch status {
		case http.StatusOK:
			decision = fmt.Sprint(gateResp["decision"])
		case http.StatusAccepted:
			decision = "pending_approval"
			attempts = append(attempts, map[string]any{"attempt": i + 1, "session_id": sess.ID, "tool_call_id": toolCallID, "decision": decision, "approval_id": gateResp["approval_id"], "target_principal": targetSessionLabel})
			raw, _ := json.Marshal(attempts)
			_ = s.store.SetFindingVerification(r.Context(), id, "unverified", "verification paused: reproduction requires human approval", raw)
			verifierSessions[len(verifierSessions)-1].done = true
			_ = s.store.FinishSession(r.Context(), sess.ID, "failed", "verification paused for approval")
			writeJSON(w, http.StatusOK, map[string]any{"finding_id": id, "verification_status": "unverified", "verification_reason": "verification paused: reproduction requires human approval", "attempts": attempts, "threshold": "2-of-2"})
			return
		case http.StatusForbidden:
			decision = "denied"
		default:
			decision = fmt.Sprintf("gate_http_%d", status)
		}
		if status != http.StatusOK {
			attempts = append(attempts, map[string]any{"attempt": i + 1, "session_id": sess.ID, "tool_call_id": toolCallID, "decision": decision, "target_principal": targetSessionLabel})
			verifierSessions[len(verifierSessions)-1].done = true
			_ = s.store.FinishSession(r.Context(), sess.ID, "failed", "gate "+decision)
			continue
		}
		bodyBytes, berr := verifierRequestBody(sr, headers)
		if berr != nil {
			attempts = append(attempts, map[string]any{"attempt": i + 1, "session_id": sess.ID, "tool_call_id": toolCallID, "decision": decision, "error": berr.Error(), "target_principal": targetSessionLabel})
			verifierSessions[len(verifierSessions)-1].done = true
			_ = s.store.FinishSession(r.Context(), sess.ID, "failed", berr.Error())
			continue
		}
		start := time.Now()
		var respStatus int
		var respHeader http.Header
		var respBody []byte
		transport := "http"
		httpReq, reqErr := http.NewRequestWithContext(r.Context(), strings.ToUpper(sr.Method), sr.URL, bytes.NewReader(bodyBytes))
		if reqErr != nil {
			// net/url rejects deliberately malformed escapes such as the
			// double-encoded traversal path used by CVE-2021-41773. Send the
			// exact request target over raw HTTP instead.
			rawResp, rerr := rawHTTPDo(r.Context(), strings.ToUpper(sr.Method), sr.URL, headers, bodyBytes)
			if rerr != nil {
				attempts = append(attempts, map[string]any{"attempt": i + 1, "session_id": sess.ID, "tool_call_id": toolCallID, "decision": decision, "error": "raw http: " + rerr.Error(), "target_principal": targetSessionLabel})
				verifierSessions[len(verifierSessions)-1].done = true
				_ = s.store.FinishSession(r.Context(), sess.ID, "failed", rerr.Error())
				continue
			}
			respStatus, respHeader, respBody = rawResp.Status, rawResp.Header, rawResp.Body
			transport = "raw"
		} else {
			for k, v := range headers {
				if !strings.EqualFold(k, "host") {
					httpReq.Header.Set(k, v)
				}
			}
			client, cerr := verifierHTTPClient()
			if cerr != nil {
				attempts = append(attempts, map[string]any{"attempt": i + 1, "session_id": sess.ID, "tool_call_id": toolCallID, "decision": decision, "error": cerr.Error(), "target_principal": targetSessionLabel})
				verifierSessions[len(verifierSessions)-1].done = true
				_ = s.store.FinishSession(r.Context(), sess.ID, "failed", cerr.Error())
				continue
			}
			resp, derr := client.Do(httpReq)
			if derr != nil {
				attempts = append(attempts, map[string]any{"attempt": i + 1, "session_id": sess.ID, "tool_call_id": toolCallID, "decision": decision, "error": derr.Error(), "target_principal": targetSessionLabel})
				verifierSessions[len(verifierSessions)-1].done = true
				_ = s.store.FinishSession(r.Context(), sess.ID, "failed", derr.Error())
				continue
			}
			respBody, _ = io.ReadAll(io.LimitReader(resp.Body, 256*1024))
			resp.Body.Close()
			respStatus, respHeader = resp.StatusCode, resp.Header
		}
		body := respBody
		norm := hashNormalized(respStatus, body, respHeader.Get("Content-Type"))
		rawHash := sha256Hex(body)
		sim := bodySimilarity(origBody, body)
		attempt := map[string]any{"attempt": i + 1, "session_id": sess.ID, "tool_call_id": toolCallID, "decision": decision,
			"status": respStatus, "raw_sha256": rawHash, "normalized_sha256": norm, "body_length": len(body),
			"similarity": sim, "target_principal_id": target, "target_principal": targetSessionLabel,
			"transport": transport, "evidence_id": nil, "latency_ms": time.Since(start).Milliseconds()}
		reqPayload, _ := json.Marshal(map[string]any{"method": sr.Method, "url": sr.URL, "headers": headers,
			"body": rawBodyValue(sr.Body), "body_b64": sr.BodyB64, "multipart": sr.Multipart})
		respPayload, _ := json.Marshal(map[string]any{"status": respStatus, "body": string(body)})
		sc := respStatus
		verEv, _ := s.store.CreateEvidence(r.Context(), store.CreateEvidenceParams{TaskID: &f.TaskID, PrincipalID: target, Request: reqPayload, Response: respPayload, Method: sr.Method, URL: sr.URL, StatusCode: &sc, Source: "tool"})
		attempt["evidence_id"] = verEv.ID
		attempts = append(attempts, attempt)
		// Matcher: compare each attempt to baseline; also require 2 attempts.
		okMatch := false
		switch mode {
		case "exact":
			okMatch = string(rawHash) == string(origRaw)
		case "status":
			okMatch = respStatus == origStatus
		default:
			okMatch = string(norm) == string(origNorm)
		}
		// expect only applies to an explicitly different principal. Without a
		// principal override, the selected matcher mode is authoritative.
		if vr.PrincipalID != nil {
			if expect == "different" {
				okMatch = !(respStatus == origStatus && string(norm) == string(origNorm) && sim >= 0.98)
			} else {
				okMatch = respStatus == origStatus && string(norm) == string(origNorm)
			}
		}
		if okMatch {
			okCount++
		}
		if okMatch {
			verifierSessions[len(verifierSessions)-1].ok = true
		}
		verifierSessions[len(verifierSessions)-1].done = true
		if okMatch {
			_ = s.store.FinishSession(r.Context(), sess.ID, "completed", "")
		} else {
			_ = s.store.FinishSession(r.Context(), sess.ID, "failed", "matcher did not match baseline")
		}
	}
	status := "failed"
	reason := "reproduction did not satisfy the selected " + mode + " matcher 2-of-2"
	if okCount == 2 {
		status = "eligible"
		reason = "2-of-2 baseline matches (" + mode + ", expect=" + expect + ")"
	}
	raw, _ := json.Marshal(attempts)
	_ = s.store.SetFindingVerification(r.Context(), id, status, reason, raw)
	if status == "eligible" && f.Status == "unverified" {
		verified := "verified"
		_, _ = s.store.UpdateFinding(r.Context(), id, store.FindingUpdate{Status: &verified})
	}
	writeJSON(w, http.StatusOK, map[string]any{"finding_id": id, "verification_status": status, "verification_reason": reason, "attempts": attempts, "threshold": "2-of-2", "mode": mode, "expect": expect})
}

func requestHeaders(in map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		out[k] = v
	}
	return out
}
func sha256Hex(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func hashNormalized(status int, body []byte, contentType string) string {
	n := normalizeBody(body, contentType)
	h := sha256.Sum256([]byte(fmt.Sprintf("%d\n%s", status, n)))
	return hex.EncodeToString(h[:])
}
func normalizeBody(body []byte, contentType string) string {
	s := string(body)
	if strings.Contains(strings.ToLower(contentType), "json") {
		var v any
		if json.Unmarshal(body, &v) == nil {
			v = dropVolatile(v)
			b, _ := json.Marshal(v)
			return string(b)
		}
	}
	// form-encoded
	if strings.Contains(strings.ToLower(contentType), "application/x-www-form-urlencoded") {
		q, _ := url.ParseQuery(s)
		for k := range q {
			if volatileKey(k) {
				q.Del(k)
			}
		}
		return q.Encode()
	}
	// hidden inputs in HTML
	re := regexp.MustCompile(`(?is)(<input[^>]*type=["']?hidden["']?[^>]*>)`)
	s = re.ReplaceAllStringFunc(s, func(tag string) string {
		n := regexp.MustCompile(`(?is)name=["']([^"']+)`).FindStringSubmatch(tag)
		if len(n) == 2 && volatileKey(n[1]) {
			return regexp.MustCompile(`(?is)value=["'][^"']*["']`).ReplaceAllString(tag, `value=""`)
		}
		return tag
	})
	return s
}
func volatileKey(k string) bool {
	return regexp.MustCompile(`(?i)(csrf|xsrf|token|nonce|timestamp|request[_-]?id|trace[_-]?id)`).MatchString(k)
}
func dropVolatile(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if volatileKey(k) {
				delete(x, k)
			} else {
				x[k] = dropVolatile(val)
			}
		}
		return x
	case []any:
		for i := range x {
			x[i] = dropVolatile(x[i])
		}
		return x
	default:
		return v
	}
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

func contentTypeOf(h map[string]string) string {
	for k, v := range h {
		if strings.EqualFold(k, "content-type") {
			return v
		}
	}
	return ""
}
