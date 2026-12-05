package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type nodeUpdateRequest struct {
	TechniqueIDs  *json.RawMessage `json:"technique_ids"`
	IncidentNotes *string          `json:"incident_notes"`
	Detected      *string          `json:"detected"`
}

func (s *Server) updateNode(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req nodeUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.TechniqueIDs == nil && req.IncidentNotes == nil && req.Detected == nil {
		writeValidation(w, "provide at least one node field")
		return
	}
	role := roleFrom(r.Context())
	if role == "dfir" && req.TechniqueIDs != nil || role == "dfir" && req.Detected != nil {
		writeErr(w, http.StatusForbidden, "forbidden", "dfir may only edit incident_notes", nil)
		return
	}
	if role == "blue" && (req.TechniqueIDs != nil || req.IncidentNotes != nil) {
		writeErr(w, http.StatusForbidden, "forbidden", "blue may only set detected", nil)
		return
	}
	if req.Detected != nil && !model.Contains(model.DetectedStates, *req.Detected) {
		writeValidation(w, "detected must be yes, no or unknown")
		return
	}
	if req.IncidentNotes != nil && len(*req.IncidentNotes) > 20000 {
		writeValidation(w, "incident_notes must be <= 20000 chars")
		return
	}
	if req.TechniqueIDs != nil {
		if err := validateTechniqueIDs(*req.TechniqueIDs); err != nil {
			writeValidation(w, err.Error())
			return
		}
	}
	if _, err := s.store.GetNode(r.Context(), id); err != nil {
		s.storeErr(w, err, "node")
		return
	}
	n, err := s.store.UpdateNode(r.Context(), id, store.NodeUpdate{
		TechniqueIDs: req.TechniqueIDs, IncidentNotes: req.IncidentNotes, Detected: req.Detected,
	})
	if err != nil {
		s.storeErr(w, err, "node")
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func validateTechniqueIDs(raw json.RawMessage) error {
	var ids []string
	if err := json.Unmarshal(raw, &ids); err != nil {
		return fmt.Errorf("technique_ids must be a JSON array of strings")
	}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || len(id) > 32 {
			return fmt.Errorf("technique_ids contains an invalid id")
		}
	}
	return nil
}
