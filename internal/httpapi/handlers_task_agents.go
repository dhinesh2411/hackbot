package httpapi

import (
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

type taskAgentRequest struct {
	Role              string     `json:"role"`
	AgentDefinitionID *uuid.UUID `json:"agent_definition_id"`
}

func (s *Server) listTaskAgents(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	items, err := s.store.ListTaskAgents(r.Context(), taskID)
	if err != nil {
		s.storeErr(w, err, "task agents")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) setTaskAgent(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	var req taskAgentRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Role = strings.ToLower(strings.TrimSpace(req.Role))
	if !model.Contains(model.AgentBaseRoles, req.Role) {
		writeValidation(w, "role must be planner, worker or reporter")
		return
	}
	if req.AgentDefinitionID == nil || *req.AgentDefinitionID == uuid.Nil {
		if err := s.store.DeleteTaskAgent(r.Context(), taskID, req.Role); err != nil {
			s.storeErr(w, err, "task agent")
			return
		}
		s.listTaskAgents(w, r)
		return
	}
	agent, err := s.store.GetAgentDefinition(r.Context(), *req.AgentDefinitionID)
	if err != nil {
		s.storeErr(w, err, "agent definition")
		return
	}
	if agent.BaseRole != req.Role {
		writeValidation(w, "agent base_role "+agent.BaseRole+" cannot be attached to "+req.Role)
		return
	}
	if err := s.store.SetTaskAgent(r.Context(), taskID, req.Role, agent.ID); err != nil {
		s.storeErr(w, err, "task agent")
		return
	}
	s.listTaskAgents(w, r)
}
