package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type findingCreateRequest struct {
	TaskID             uuid.UUID       `json:"task_id"`
	Endpoint           string          `json:"endpoint"`
	Method             string          `json:"method"`
	Path               string          `json:"path"`
	Param              string          `json:"param"`
	VulnerabilityClass string          `json:"vulnerability_class"`
	ToolCallID         *uuid.UUID      `json:"tool_call_id"`
	SessionID          *uuid.UUID      `json:"session_id"`
	NodeID             *uuid.UUID      `json:"node_id"`
	Title              string          `json:"title"`
	Severity           string          `json:"severity"`
	PoC                json.RawMessage `json:"poc"`
	EvidenceID         *uuid.UUID      `json:"evidence_id"`
	Status             string          `json:"status"`
	TechniqueIDs       json.RawMessage `json:"technique_ids"`
	IncidentNotes      string          `json:"incident_notes"`
	Detected           string          `json:"detected"`
	AssignedTo         string          `json:"assigned_to"`
	CVSSVector         string          `json:"cvss_vector"`
	CVSSScore          *float64        `json:"cvss_score"`
	VRT                string          `json:"vrt"`
	CWE                string          `json:"cwe"`
	Remediation        string          `json:"remediation"`
}

type findingUpdateRequest struct {
	Title              *string          `json:"title"`
	Severity           *string          `json:"severity"`
	PoC                *json.RawMessage `json:"poc"`
	EvidenceID         *uuid.UUID       `json:"evidence_id"`
	Status             *string          `json:"status"`
	TechniqueIDs       *json.RawMessage `json:"technique_ids"`
	IncidentNotes      *string          `json:"incident_notes"`
	Detected           *string          `json:"detected"`
	AssignedTo         *string          `json:"assigned_to"`
	CVSSVector         *string          `json:"cvss_vector"`
	CVSSScore          *float64         `json:"cvss_score"`
	VRT                *string          `json:"vrt"`
	CWE                *string          `json:"cwe"`
	Remediation        *string          `json:"remediation"`
	Endpoint           *string          `json:"endpoint"`
	Method             *string          `json:"method"`
	Path               *string          `json:"path"`
	Param              *string          `json:"param"`
	VulnerabilityClass *string          `json:"vulnerability_class"`
}

func (s *Server) createFinding(w http.ResponseWriter, r *http.Request) {
	var req findingCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.TaskID == uuid.Nil {
		writeValidation(w, "task_id is required")
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" || len(req.Title) > 500 {
		writeValidation(w, "title is required (1-500 chars)")
		return
	}
	if req.Severity == "" {
		req.Severity = "info"
	}
	if !model.Contains(model.Severities, req.Severity) {
		writeValidation(w, "severity must be one of: "+strings.Join(model.Severities, ", "))
		return
	}
	if req.Status == "" {
		req.Status = "unverified"
	}
	if !model.Contains(model.FindingStatuses, req.Status) {
		writeValidation(w, "status must be one of: "+strings.Join(model.FindingStatuses, ", "))
		return
	}
	if req.Detected == "" {
		req.Detected = "unknown"
	}
	if !model.Contains(model.DetectedStates, req.Detected) {
		writeValidation(w, "detected must be yes, no or unknown")
		return
	}
	if len(req.IncidentNotes) > 20000 || len(req.AssignedTo) > 120 {
		writeValidation(w, "incident_notes/assigned_to too long")
		return
	}
	req.CVSSVector = strings.TrimSpace(req.CVSSVector)
	req.VRT = strings.TrimSpace(req.VRT)
	req.CWE = strings.TrimSpace(req.CWE)
	req.Remediation = strings.TrimSpace(req.Remediation)
	if len(req.CVSSVector) > 200 || len(req.VRT) > 120 || len(req.CWE) > 40 || len(req.Remediation) > 10000 {
		writeValidation(w, "cvss_vector/vrt/cwe/remediation too long")
		return
	}
	if req.CVSSScore != nil && (*req.CVSSScore < 0 || *req.CVSSScore > 10) {
		writeValidation(w, "cvss_score must be 0-10")
		return
	}
	if req.TechniqueIDs != nil {
		if err := validateTechniqueIDs(req.TechniqueIDs); err != nil {
			writeValidation(w, err.Error())
			return
		}
	}
	task, err := s.store.GetTask(r.Context(), req.TaskID)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	fingerprint := ""
	fpEndpoint, fpMethod, fpPath, fpClass := req.Endpoint, req.Method, req.Path, req.VulnerabilityClass
	if req.EvidenceID != nil {
		if ev, err := s.store.GetEvidence(r.Context(), *req.EvidenceID); err == nil {
			var sr storedHTTPRequest
			_ = json.Unmarshal(ev.Request, &sr)
			if sr.URL == "" {
				sr.URL = ev.URL
			}
			if sr.Method == "" {
				sr.Method = ev.Method
			}
			if u, err := url.Parse(sr.URL); err == nil {
				if fpEndpoint == "" {
					fpEndpoint = u.Host
				}
				if fpPath == "" {
					fpPath = u.Path
				}
			}
			if fpMethod == "" {
				fpMethod = sr.Method
			}
		}
	}
	if fpClass == "" {
		fpClass = inferVulnClass(req.Title)
	}
	if canon := canonicalVulnClass(fpClass); canon != "" {
		fpClass = canon
	}
	if fpEndpoint != "" && fpPath != "" && fpClass != "" {
		fingerprint = fingerprintFor(fpEndpoint, fpMethod, fpPath, req.Param, fpClass)
		if existing, err := s.store.FindingsByFingerprint(r.Context(), fingerprint); err == nil && existing != nil {
			_ = s.store.AddFindingContribution(r.Context(), existing.ID, req.ToolCallID, req.SessionID, "duplicate-tool")
			merged, merr := s.store.MergeFindingDuplicate(r.Context(), existing.ID, req.EvidenceID, req.Severity)
			if merr == nil {
				existing = merged
			}
			s.autoCoverageFromFinding(r.Context(), req.TaskID, fpEndpoint, fpMethod, fpPath, fpClass, existing.PrincipalID, req.EvidenceID)
			writeJSON(w, http.StatusOK, existing)
			return
		}
	}
	var principalID *uuid.UUID
	if req.EvidenceID != nil {
		if ev, err := s.store.GetEvidence(r.Context(), *req.EvidenceID); err == nil {
			principalID = ev.PrincipalID
		}
	}
	f, err := s.store.CreateFinding(r.Context(), store.CreateFindingParams{
		TaskID: req.TaskID, NodeID: req.NodeID, Title: req.Title, Severity: req.Severity,
		PoC: req.PoC, EvidenceID: req.EvidenceID, PrincipalID: principalID, Status: req.Status,
		TechniqueIDs: req.TechniqueIDs, IncidentNotes: req.IncidentNotes,
		Detected: req.Detected, AssignedTo: strings.TrimSpace(req.AssignedTo),
		CVSSVector: req.CVSSVector, CVSSScore: req.CVSSScore, VRT: req.VRT, CWE: req.CWE, Remediation: req.Remediation,
		Endpoint: fpEndpoint, Method: fpMethod, Path: fpPath, Param: req.Param, VulnerabilityClass: fpClass,
	})
	if err != nil {
		s.storeErr(w, err, "finding")
		return
	}
	if fingerprint != "" {
		_ = s.store.SetFindingFingerprint(r.Context(), f.ID, fingerprint)
		f.Fingerprint = fingerprint
	}
	f.Endpoint, f.Method, f.Path, f.Param, f.VulnerabilityClass = fpEndpoint, fpMethod, fpPath, req.Param, fpClass
	s.autoCoverageFromFinding(r.Context(), req.TaskID, fpEndpoint, fpMethod, fpPath, fpClass, principalID, req.EvidenceID)
	if fingerprint != "" {
		_ = s.store.AddFindingContribution(r.Context(), f.ID, req.ToolCallID, req.SessionID, "tool")
	}
	// Learning memory: leave a compact lesson for the next scan/task in this engagement.
	memTitle := "Finding: " + f.Title
	if len(memTitle) > 300 {
		memTitle = memTitle[:300]
	}
	memContent := strings.ToUpper(f.Severity) + " — " + f.Title
	if fpEndpoint != "" {
		memContent += " — " + fpEndpoint
		if fpPath != "" {
			memContent += fpPath
		}
	}
	if fpClass != "" {
		memContent += " — " + fpClass
	}
	if f.CVSSScore != nil {
		memContent += fmt.Sprintf(" — CVSS %.1f", *f.CVSSScore)
	}
	_, _ = s.store.AddMemory(r.Context(), store.MemoryParams{
		EngagementID: task.EngagementID, TaskID: &task.ID, FindingID: &f.ID,
		Kind: "finding", Title: memTitle, Content: memContent, CreatedBy: "system",
	})
	s.notifyNewFinding(r.Context(), f)
	writeJSON(w, http.StatusCreated, f)
}

func (s *Server) listFindings(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	engagementID, err := queryUUID(r, "engagement_id")
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	taskID, err := queryUUID(r, "task_id")
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	status, err := queryOneOf(r, "status", model.FindingStatuses...)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	severity, err := queryOneOf(r, "severity", model.Severities...)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	items, total, err := s.store.ListFindings(r.Context(), store.FindingFilter{
		EngagementID: engagementID, TaskID: taskID, Status: status, Severity: severity,
		AssignedTo: strings.TrimSpace(r.URL.Query().Get("assigned_to")),
		Query:      strings.TrimSpace(r.URL.Query().Get("q")), Limit: limit, Offset: offset,
	})
	if err != nil {
		s.storeErr(w, err, "findings")
		return
	}
	if wantsSanitized(r, roleFrom(r.Context())) {
		for i := range items {
			sanitizeFinding(&items[i])
		}
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (s *Server) getFinding(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	d, err := s.store.GetFindingDetail(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "finding")
		return
	}
	if wantsSanitized(r, roleFrom(r.Context())) {
		sanitizeFindingDetail(d)
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) updateFinding(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req findingUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Title == nil && req.Severity == nil && req.PoC == nil && req.EvidenceID == nil &&
		req.Status == nil && req.TechniqueIDs == nil && req.IncidentNotes == nil &&
		req.Detected == nil && req.AssignedTo == nil && req.CVSSVector == nil &&
		req.CVSSScore == nil && req.VRT == nil && req.CWE == nil && req.Remediation == nil &&
		req.Endpoint == nil && req.Method == nil && req.Path == nil && req.Param == nil && req.VulnerabilityClass == nil {
		writeValidation(w, "provide at least one field")
		return
	}
	role := roleFrom(r.Context())
	if role == "dfir" {
		if req.Title != nil || req.Severity != nil || req.PoC != nil || req.EvidenceID != nil ||
			req.Status != nil || req.TechniqueIDs != nil || req.Detected != nil || req.AssignedTo != nil ||
			req.CVSSVector != nil || req.CVSSScore != nil || req.VRT != nil || req.CWE != nil || req.Remediation != nil ||
			req.Endpoint != nil || req.Method != nil || req.Path != nil || req.Param != nil || req.VulnerabilityClass != nil {
			writeErr(w, http.StatusForbidden, "forbidden", "dfir may only edit incident_notes", nil)
			return
		}
	}
	if role == "blue" {
		if req.Title != nil || req.Severity != nil || req.PoC != nil || req.EvidenceID != nil ||
			req.Status != nil || req.TechniqueIDs != nil || req.IncidentNotes != nil || req.AssignedTo != nil ||
			req.CVSSVector != nil || req.CVSSScore != nil || req.VRT != nil || req.CWE != nil || req.Remediation != nil ||
			req.Endpoint != nil || req.Method != nil || req.Path != nil || req.Param != nil || req.VulnerabilityClass != nil {
			writeErr(w, http.StatusForbidden, "forbidden", "blue may only set detected", nil)
			return
		}
	}
	if role == "patch" {
		if req.Title != nil || req.Severity != nil || req.PoC != nil || req.EvidenceID != nil ||
			req.TechniqueIDs != nil || req.IncidentNotes != nil || req.Detected != nil ||
			req.CVSSVector != nil || req.CVSSScore != nil || req.VRT != nil || req.CWE != nil || req.Remediation != nil ||
			req.Endpoint != nil || req.Method != nil || req.Path != nil || req.Param != nil || req.VulnerabilityClass != nil {
			writeErr(w, http.StatusForbidden, "forbidden", "patch may only edit status and assigned_to", nil)
			return
		}
	}
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" || len(t) > 500 {
			writeValidation(w, "title must be 1-500 chars")
			return
		}
		req.Title = &t
	}
	if req.Severity != nil && !model.Contains(model.Severities, *req.Severity) {
		writeValidation(w, "severity must be one of: "+strings.Join(model.Severities, ", "))
		return
	}
	if req.Status != nil {
		if !model.Contains(model.FindingStatuses, *req.Status) {
			writeValidation(w, "status must be one of: "+strings.Join(model.FindingStatuses, ", "))
			return
		}
		if role == "patch" {
			if *req.Status == "verified_fixed" || *req.Status == "reopened" {
				writeErr(w, http.StatusForbidden, "forbidden", "only a retest result can set verified_fixed or reopened", nil)
				return
			}
			current, err := s.store.GetFinding(r.Context(), id)
			if err != nil {
				s.storeErr(w, err, "finding")
				return
			}
			if !patchTransitionAllowed(current.Status, *req.Status) {
				writeErr(w, http.StatusConflict, "invalid_transition",
					"patch cannot move finding from "+current.Status+" to "+*req.Status, nil)
				return
			}
		}
	}
	if req.Detected != nil && !model.Contains(model.DetectedStates, *req.Detected) {
		writeValidation(w, "detected must be yes, no or unknown")
		return
	}
	if req.IncidentNotes != nil && len(*req.IncidentNotes) > 20000 {
		writeValidation(w, "incident_notes must be <= 20000 chars")
		return
	}
	if req.AssignedTo != nil {
		a := strings.TrimSpace(*req.AssignedTo)
		if len(a) > 120 {
			writeValidation(w, "assigned_to must be <= 120 chars")
			return
		}
		req.AssignedTo = &a
	}
	if req.TechniqueIDs != nil {
		if err := validateTechniqueIDs(*req.TechniqueIDs); err != nil {
			writeValidation(w, err.Error())
			return
		}
	}
	trimString := func(p *string, max int, name string) bool {
		if p == nil {
			return true
		}
		v := strings.TrimSpace(*p)
		if len(v) > max {
			writeValidation(w, name+" too long")
			return false
		}
		*p = v
		return true
	}
	if !trimString(req.CVSSVector, 200, "cvss_vector") || !trimString(req.VRT, 120, "vrt") ||
		!trimString(req.CWE, 40, "cwe") || !trimString(req.Remediation, 10000, "remediation") ||
		!trimString(req.Endpoint, 300, "endpoint") || !trimString(req.Method, 20, "method") ||
		!trimString(req.Path, 2000, "path") || !trimString(req.Param, 200, "param") ||
		!trimString(req.VulnerabilityClass, 60, "vulnerability_class") {
		return
	}
	if req.CVSSScore != nil && (*req.CVSSScore < 0 || *req.CVSSScore > 10) {
		writeValidation(w, "cvss_score must be 0-10")
		return
	}
	f, err := s.store.UpdateFinding(r.Context(), id, store.FindingUpdate{
		Title: req.Title, Severity: req.Severity, PoC: req.PoC,
		EvidenceID: req.EvidenceID, Status: req.Status, TechniqueIDs: req.TechniqueIDs,
		IncidentNotes: req.IncidentNotes, Detected: req.Detected, AssignedTo: req.AssignedTo,
		CVSSVector: req.CVSSVector, CVSSScore: req.CVSSScore, VRT: req.VRT, CWE: req.CWE, Remediation: req.Remediation,
		Endpoint: req.Endpoint, Method: req.Method, Path: req.Path, Param: req.Param, VulnerabilityClass: req.VulnerabilityClass,
	})
	if err != nil {
		s.storeErr(w, err, "finding")
		return
	}
	if f.Endpoint != "" && f.Path != "" && f.VulnerabilityClass != "" {
		s.autoCoverageFromFinding(r.Context(), f.TaskID, f.Endpoint, f.Method, f.Path, f.VulnerabilityClass, f.PrincipalID, f.EvidenceID)
	}
	writeJSON(w, http.StatusOK, f)
}

type bulkStatusRequest struct {
	IDs    []string `json:"ids"`
	Status string   `json:"status"`
}

func (s *Server) bulkFindingStatus(w http.ResponseWriter, r *http.Request) {
	var req bulkStatusRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !model.Contains(model.FindingStatuses, req.Status) {
		writeValidation(w, "status must be one of: "+strings.Join(model.FindingStatuses, ", "))
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > 500 {
		writeValidation(w, "ids must contain 1-500 UUIDs")
		return
	}
	for _, raw := range req.IDs {
		if _, err := uuid.Parse(raw); err != nil {
			writeValidation(w, "invalid finding id: "+raw)
			return
		}
	}
	items, err := s.store.BulkUpdateFindingStatus(r.Context(), req.IDs, req.Status)
	if err != nil {
		s.storeErr(w, err, "findings")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": len(items), "items": items})
}

func (s *Server) deleteFinding(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.store.DeleteFinding(r.Context(), id); err != nil {
		s.storeErr(w, err, "finding")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func patchTransitionAllowed(from, to string) bool {
	if from == to {
		return true
	}
	switch from {
	case "unverified", "verified", "open":
		return to == "assigned"
	case "assigned":
		return to == "patched"
	}
	return false
}

func inferVulnClass(title string) string {
	t := strings.ToLower(title)
	// Only high-confidence labels; otherwise leave fingerprint empty.
	switch {
	case strings.Contains(t, "idor") || strings.Contains(t, "bola") || strings.Contains(t, "object-level authorization"):
		return "IDOR"
	case strings.Contains(t, "bfla") || strings.Contains(t, "function-level authorization"):
		return "BFLA"
	case strings.Contains(t, "sql injection") || strings.Contains(t, "sqli"):
		return "SQLi"
	case strings.Contains(t, "cross-site scripting") || strings.Contains(t, " xss"):
		return "XSS"
	case strings.Contains(t, "server-side request forgery") || strings.Contains(t, "ssrf"):
		return "SSRF"
	case strings.Contains(t, "graphql introspection"):
		return "auth_bypass"
	}
	return ""
}
