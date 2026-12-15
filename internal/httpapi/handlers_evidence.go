package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/store"
)

type evidenceCoverage struct {
	VulnerabilityClass string `json:"vulnerability_class"`
	Result             string `json:"result"`
}

type evidenceCreateRequest struct {
	TaskID      *uuid.UUID        `json:"task_id"`
	PrincipalID *uuid.UUID        `json:"principal_id"`
	Request     json.RawMessage   `json:"request"`
	Response    json.RawMessage   `json:"response"`
	Method      string            `json:"method"`
	URL         string            `json:"url"`
	StatusCode  *int              `json:"status_code"`
	Source      string            `json:"source"`
	Coverage    *evidenceCoverage `json:"coverage"`
}

func (s *Server) createEvidence(w http.ResponseWriter, r *http.Request) {
	var req evidenceCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.Method) > 20 {
		writeValidation(w, "method must be <= 20 chars")
		return
	}
	if len(req.URL) > 4096 {
		writeValidation(w, "url must be <= 4096 chars")
		return
	}
	if req.StatusCode != nil && (*req.StatusCode < 100 || *req.StatusCode > 599) {
		writeValidation(w, "status_code must be 100-599")
		return
	}
	if req.Source == "" {
		req.Source = "manual"
	}
	if req.Source != "tool" && req.Source != "proxy" && req.Source != "manual" && req.Source != "browser" && req.Source != "oob" {
		writeValidation(w, "source must be tool, proxy, manual, browser or oob")
		return
	}
	if req.Coverage != nil {
		if canonicalVulnClass(req.Coverage.VulnerabilityClass) == "" {
			writeValidation(w, "coverage.vulnerability_class must be a known class")
			return
		}
		switch strings.ToLower(strings.TrimSpace(req.Coverage.Result)) {
		case "tested_clean", "tested_vulnerable", "inconclusive", "tested_inconclusive":
		default:
			writeValidation(w, "coverage.result must be tested_clean, tested_vulnerable or inconclusive")
			return
		}
	}
	if req.TaskID != nil {
		task, err := s.store.GetTask(r.Context(), *req.TaskID)
		if err != nil {
			s.storeErr(w, err, "task")
			return
		}
		if req.PrincipalID != nil {
			p, err := s.store.GetPrincipal(r.Context(), *req.PrincipalID)
			if err != nil || p.EngagementID != task.EngagementID {
				writeValidation(w, "principal does not belong to the task engagement")
				return
			}
		}
	}
	e, err := s.store.CreateEvidence(r.Context(), store.CreateEvidenceParams{
		TaskID: req.TaskID, PrincipalID: req.PrincipalID, Request: req.Request, Response: req.Response, Method: req.Method,
		URL: req.URL, StatusCode: req.StatusCode, Source: req.Source,
	})
	if err != nil {
		s.storeErr(w, err, "evidence")
		return
	}
	s.autoCoverageFromEvidence(r.Context(), e, req.Coverage)
	writeJSON(w, http.StatusCreated, e)
}

func (s *Server) getEvidence(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	e, err := s.store.GetEvidence(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "evidence")
		return
	}
	if wantsSanitized(r, roleFrom(r.Context())) {
		sanitizeEvidence(e)
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) listEvidence(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	taskID, err := queryUUID(r, "task_id")
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	engagementID, err := queryUUID(r, "engagement_id")
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	items, total, err := s.store.ListEvidence(r.Context(), store.EvidenceFilter{
		TaskID: taskID, EngagementID: engagementID, Method: r.URL.Query().Get("method"),
		Query: r.URL.Query().Get("q"), Limit: limit, Offset: offset,
	})
	if err != nil {
		s.storeErr(w, err, "evidence")
		return
	}
	if wantsSanitized(r, roleFrom(r.Context())) {
		for i := range items {
			sanitizeEvidence(&items[i])
		}
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

type evidenceAnnotation struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Label string  `json:"label"`
	Color string  `json:"color"`
}

type evidenceAnnotationsRequest struct {
	Annotations []evidenceAnnotation `json:"annotations"`
}

func (s *Server) updateEvidenceAnnotations(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req evidenceAnnotationsRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.Annotations) > 100 {
		writeValidation(w, "annotations must be <= 100")
		return
	}
	clean := make([]evidenceAnnotation, 0, len(req.Annotations))
	for i, a := range req.Annotations {
		if a.X < 0 || a.X > 1 || a.Y < 0 || a.Y > 1 || a.W <= 0 || a.H <= 0 || a.X+a.W > 1.001 || a.Y+a.H > 1.001 {
			writeValidation(w, "annotations["+fmt.Sprint(i)+"] must use normalized 0-1 coordinates inside the image")
			return
		}
		if len(a.Label) > 200 {
			writeValidation(w, "annotations["+fmt.Sprint(i)+"].label must be <= 200 chars")
			return
		}
		if a.Color == "" {
			a.Color = "red"
		}
		switch a.Color {
		case "red", "amber", "cyan", "green", "blue":
		default:
			writeValidation(w, "annotations["+fmt.Sprint(i)+"].color must be red, amber, cyan, green or blue")
			return
		}
		clean = append(clean, a)
	}
	raw, _ := json.Marshal(clean)
	ev, err := s.store.UpdateEvidenceAnnotations(r.Context(), id, raw)
	if err != nil {
		s.storeErr(w, err, "evidence")
		return
	}
	writeJSON(w, http.StatusOK, ev)
}
