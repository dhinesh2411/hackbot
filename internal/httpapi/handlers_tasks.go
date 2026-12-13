package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/scope"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type taskCreateRequest struct {
	EngagementID          uuid.UUID            `json:"engagement_id"`
	Goal                  string               `json:"goal"`
	LLMProfileID          *uuid.UUID           `json:"llm_profile_id"`
	BudgetTokens          *int64               `json:"budget_tokens"`
	BudgetTurns           *int                 `json:"budget_turns"`
	MaxWorkers            *int                 `json:"max_workers"`
	WorkerRotationEnabled bool                 `json:"worker_rotation_enabled"`
	WorkerProfiles        []uuid.UUID          `json:"worker_profiles"`
	RoleProfiles          map[string]uuid.UUID `json:"role_profiles"`
	CampaignID            *uuid.UUID           `json:"campaign_id"`
	IncidentNotes         string               `json:"incident_notes"`
	ApprovalMode          string               `json:"approval_mode"`
	RedTeamActivityID     *uuid.UUID           `json:"red_team_activity_id"`
}

type taskUpdateRequest struct {
	Goal                  *string    `json:"goal"`
	Status                *string    `json:"status"`
	BudgetTokens          *int64     `json:"budget_tokens"`
	BudgetTurns           *int       `json:"budget_turns"`
	MaxWorkers            *int       `json:"max_workers"`
	WorkerRotationEnabled *bool      `json:"worker_rotation_enabled"`
	CampaignID            *uuid.UUID `json:"campaign_id"`
	ClearCampaign         bool       `json:"clear_campaign"`
	IncidentNotes         *string    `json:"incident_notes"`
	ApprovalMode          *string    `json:"approval_mode"`
}

var taskTransitions = map[string][]string{
	"queued":            {"planning", "cancelled", "failed"},
	"planning":          {"running", "paused", "failed", "cancelled"},
	"running":           {"paused", "awaiting_approval", "completed", "failed", "cancelled"},
	"paused":            {"running", "cancelled", "failed"},
	"awaiting_approval": {"running", "paused", "failed", "cancelled"},
	"completed":         {},
	"failed":            {},
	"cancelled":         {},
}

func canTransitionTask(from, to string) bool {
	if from == to {
		return true
	}
	for _, allowed := range taskTransitions[from] {
		if allowed == to {
			return true
		}
	}
	return false
}

func (s *Server) createTask(w http.ResponseWriter, r *http.Request) {
	var req taskCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.EngagementID == uuid.Nil {
		writeValidation(w, "engagement_id is required")
		return
	}
	req.Goal = strings.TrimSpace(req.Goal)
	if req.Goal == "" || len(req.Goal) > 20000 {
		writeValidation(w, "goal must be 1-20000 chars")
		return
	}
	eng, err := s.store.GetEngagement(r.Context(), req.EngagementID)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	if _, err := scope.Compile(eng.ScopeRules); err != nil {
		writeValidation(w, "engagement scope is empty or invalid; refusing task creation (default deny): "+err.Error())
		return
	}
	mode, ok := model.NormalizeApprovalMode(req.ApprovalMode)
	if !ok {
		writeValidation(w, "approval_mode must be human (manual), semi-human (semi) or full-auto (auto)")
		return
	}
	req.ApprovalMode = mode
	toolIDs, err := s.store.EnabledToolIDsForEngagement(r.Context(), req.EngagementID)
	if err != nil {
		s.storeErr(w, err, "engagement tools")
		return
	}
	if req.CampaignID != nil {
		if _, err := s.store.GetCampaign(r.Context(), *req.CampaignID); err != nil {
			s.storeErr(w, err, "campaign")
			return
		}
	}
	if req.RedTeamActivityID != nil {
		if *req.RedTeamActivityID == uuid.Nil {
			req.RedTeamActivityID = nil
		} else {
			act, err := s.store.GetRedTeamActivity(r.Context(), *req.RedTeamActivityID)
			if err != nil {
				s.storeErr(w, err, "red team activity")
				return
			}
			if act.EngagementID != req.EngagementID {
				writeValidation(w, "red_team_activity_id does not belong to the task engagement")
				return
			}
			if act.Status == "archived" {
				writeValidation(w, "red team activity is archived")
				return
			}
		}
	}
	if len(req.IncidentNotes) > 20000 {
		writeValidation(w, "incident_notes must be <= 20000 chars")
		return
	}
	if req.BudgetTokens != nil && *req.BudgetTokens < 0 {
		writeValidation(w, "budget_tokens must be >= 0")
		return
	}
	if req.BudgetTokens != nil && s.cfg.MaxTaskBudgetTokens > 0 && *req.BudgetTokens > s.cfg.MaxTaskBudgetTokens {
		writeValidation(w, fmt.Sprintf("budget_tokens exceeds hard ceiling %d", s.cfg.MaxTaskBudgetTokens))
		return
	}
	if req.BudgetTurns != nil && *req.BudgetTurns < 0 {
		writeValidation(w, "budget_turns must be >= 0")
		return
	}
	if req.BudgetTurns != nil && s.cfg.MaxTaskBudgetTurns > 0 && *req.BudgetTurns > s.cfg.MaxTaskBudgetTurns {
		writeValidation(w, fmt.Sprintf("budget_turns exceeds hard ceiling %d", s.cfg.MaxTaskBudgetTurns))
		return
	}
	if req.MaxWorkers != nil && (*req.MaxWorkers < 1 || *req.MaxWorkers > 32) {
		writeValidation(w, "max_workers must be 1-32")
		return
	}
	for role := range req.RoleProfiles {
		if !model.Contains(model.AgentRoles, role) {
			writeValidation(w, "role_profiles: unknown role "+role)
			return
		}
	}
	// Validate every referenced profile exists and is enabled.
	if req.LLMProfileID != nil {
		if err := s.requireEnabledProfile(r, *req.LLMProfileID); err != nil {
			return
		}
	}
	for _, pid := range req.RoleProfiles {
		if err := s.requireEnabledProfile(r, pid); err != nil {
			return
		}
	}
	workerProfiles := make([]uuid.UUID, 0, len(req.WorkerProfiles))
	wpSeen := map[uuid.UUID]bool{}
	for _, pid := range req.WorkerProfiles {
		if pid == uuid.Nil || wpSeen[pid] {
			continue
		}
		if err := s.requireEnabledProfile(r, pid); err != nil {
			return
		}
		wpSeen[pid] = true
		workerProfiles = append(workerProfiles, pid)
	}
	if len(workerProfiles) > 8 {
		writeValidation(w, "at most 8 worker profiles")
		return
	}
	if req.LLMProfileID == nil {
		if pid, ok := req.RoleProfiles["planner"]; ok {
			req.LLMProfileID = &pid
		}
	}

	// Omitted budget fields use the server default. An explicit 0 means
	// unlimited (the orchestrator only enforces positive budgets).
	budgetTokens := s.cfg.DefaultTaskBudgetTokens
	if budgetTokens <= 0 {
		budgetTokens = 4000000
	}
	if req.BudgetTokens != nil {
		budgetTokens = *req.BudgetTokens
	}
	budgetTurns := s.cfg.DefaultTaskBudgetTurns
	if budgetTurns <= 0 {
		budgetTurns = 1000
	}
	if req.BudgetTurns != nil {
		budgetTurns = *req.BudgetTurns
	}
	maxWorkers := 1
	if req.MaxWorkers != nil {
		maxWorkers = *req.MaxWorkers
	}
	t, err := s.store.CreateTask(r.Context(), store.CreateTaskParams{
		EngagementID:          req.EngagementID,
		Goal:                  req.Goal,
		LLMProfileID:          req.LLMProfileID,
		BudgetTokens:          budgetTokens,
		BudgetTurns:           budgetTurns,
		MaxWorkers:            maxWorkers,
		WorkerRotationEnabled: req.WorkerRotationEnabled,
		WorkerProfiles:        workerProfiles,
		RoleProfiles:          req.RoleProfiles,
		CampaignID:            req.CampaignID,
		RedTeamActivityID:     req.RedTeamActivityID,
		IncidentNotes:         req.IncidentNotes,
		ApprovalMode:          req.ApprovalMode,
		ToolIDs:               store.MarshalToolIDs(toolIDs),
	})
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	detail, err := s.store.GetTaskDetail(r.Context(), t.ID)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	s.populateTaskCoverage(r.Context(), detail)
	writeJSON(w, http.StatusCreated, detail)
}

func (s *Server) requireEnabledProfile(r *http.Request, id uuid.UUID) error {
	p, err := s.store.GetProfile(r.Context(), id)
	if err != nil {
		return err
	}
	if !p.Enabled {
		return errBadValue("llm profile " + p.Name + " is disabled")
	}
	return nil
}

func (s *Server) listTasks(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	engagementID, err := queryUUID(r, "engagement_id")
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	status, err := queryOneOf(r, "status", model.TaskStatuses...)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	activityID, err := queryUUID(r, "activity_id")
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	items, total, err := s.store.ListTasks(r.Context(), store.TaskFilter{
		EngagementID: engagementID, RedTeamActivityID: activityID, Status: status, Limit: limit, Offset: offset,
	})
	if err != nil {
		s.storeErr(w, err, "tasks")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (s *Server) getTask(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	d, err := s.store.GetTaskDetail(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	s.populateTaskCoverage(r.Context(), d)
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) updateTask(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req taskUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Goal == nil && req.Status == nil && req.BudgetTokens == nil && req.BudgetTurns == nil &&
		req.MaxWorkers == nil && req.WorkerRotationEnabled == nil && req.CampaignID == nil &&
		!req.ClearCampaign && req.IncidentNotes == nil && req.ApprovalMode == nil {
		writeValidation(w, "provide at least one editable task field")
		return
	}
	role := roleFrom(r.Context())
	if role == "dfir" {
		if req.Goal != nil || req.Status != nil || req.BudgetTokens != nil || req.BudgetTurns != nil ||
			req.MaxWorkers != nil || req.WorkerRotationEnabled != nil || req.CampaignID != nil ||
			req.ClearCampaign || req.ApprovalMode != nil {
			writeErr(w, http.StatusForbidden, "forbidden", "dfir may only edit incident_notes", nil)
			return
		}
	}
	current, err := s.store.GetTask(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	if req.Goal != nil {
		g := strings.TrimSpace(*req.Goal)
		if g == "" || len(g) > 20000 {
			writeValidation(w, "goal must be 1-20000 chars")
			return
		}
		req.Goal = &g
	}
	if req.Status != nil {
		if !model.Contains(model.TaskStatuses, *req.Status) {
			writeValidation(w, "status must be one of: "+strings.Join(model.TaskStatuses, ", "))
			return
		}
		if !canTransitionTask(current.Status, *req.Status) {
			writeErr(w, http.StatusConflict, "invalid_transition",
				"cannot move task from "+current.Status+" to "+*req.Status, nil)
			return
		}
	}
	if req.BudgetTokens != nil && *req.BudgetTokens < 0 {
		writeValidation(w, "budget_tokens must be >= 0")
		return
	}
	if req.BudgetTokens != nil && s.cfg.MaxTaskBudgetTokens > 0 && *req.BudgetTokens > s.cfg.MaxTaskBudgetTokens {
		writeValidation(w, fmt.Sprintf("budget_tokens exceeds hard ceiling %d", s.cfg.MaxTaskBudgetTokens))
		return
	}
	if req.BudgetTurns != nil && *req.BudgetTurns < 0 {
		writeValidation(w, "budget_turns must be >= 0")
		return
	}
	if req.BudgetTurns != nil && s.cfg.MaxTaskBudgetTurns > 0 && *req.BudgetTurns > s.cfg.MaxTaskBudgetTurns {
		writeValidation(w, fmt.Sprintf("budget_turns exceeds hard ceiling %d", s.cfg.MaxTaskBudgetTurns))
		return
	}
	if req.MaxWorkers != nil && (*req.MaxWorkers < 1 || *req.MaxWorkers > 32) {
		writeValidation(w, "max_workers must be 1-32")
		return
	}
	if req.CampaignID != nil {
		if _, err := s.store.GetCampaign(r.Context(), *req.CampaignID); err != nil {
			s.storeErr(w, err, "campaign")
			return
		}
	}
	if req.IncidentNotes != nil && len(*req.IncidentNotes) > 20000 {
		writeValidation(w, "incident_notes must be <= 20000 chars")
		return
	}
	if req.ApprovalMode != nil {
		mode, ok := model.NormalizeApprovalMode(*req.ApprovalMode)
		if !ok {
			writeValidation(w, "approval_mode must be human (manual), semi-human (semi) or full-auto (auto)")
			return
		}
		*req.ApprovalMode = mode
	}
	t, err := s.store.UpdateTask(r.Context(), id, store.TaskUpdate{
		Goal: req.Goal, Status: req.Status, BudgetTokens: req.BudgetTokens, BudgetTurns: req.BudgetTurns,
		MaxWorkers: req.MaxWorkers, WorkerRotationEnabled: req.WorkerRotationEnabled,
		CampaignID: req.CampaignID, ClearCampaign: req.ClearCampaign, IncidentNotes: req.IncidentNotes,
		ApprovalMode: req.ApprovalMode,
	})
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	if req.Status != nil && *req.Status == "cancelled" {
		_, _ = s.store.CancelPendingApprovalsForTask(r.Context(), id)
	}
	writeJSON(w, http.StatusOK, t)
}

// ── exploration graph ───────────────────────────────────────────────────────

type nodeCreateRequest struct {
	Type    string          `json:"type"`
	Content json.RawMessage `json:"content"`
}

func (s *Server) createNode(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	var req nodeCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !model.Contains(model.NodeTypes, req.Type) {
		writeValidation(w, "type must be one of: "+strings.Join(model.NodeTypes, ", "))
		return
	}
	n, err := s.store.CreateNode(r.Context(), taskID, req.Type, req.Content)
	if err != nil {
		s.storeErr(w, err, "node")
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

func (s *Server) getGraph(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	g, err := s.store.GetGraph(r.Context(), taskID)
	if err != nil {
		s.storeErr(w, err, "graph")
		return
	}
	writeJSON(w, http.StatusOK, g)
}

type edgeCreateRequest struct {
	FromNodeID uuid.UUID `json:"from_node_id"`
	ToNodeID   uuid.UUID `json:"to_node_id"`
	Kind       string    `json:"kind"`
}

func (s *Server) createEdge(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req edgeCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.FromNodeID == uuid.Nil || req.ToNodeID == uuid.Nil {
		writeValidation(w, "from_node_id and to_node_id are required")
		return
	}
	if req.FromNodeID == req.ToNodeID {
		writeValidation(w, "self edges are not allowed")
		return
	}
	if !model.Contains(model.EdgeKinds, req.Kind) {
		writeValidation(w, "kind must be one of: "+strings.Join(model.EdgeKinds, ", "))
		return
	}
	if err := s.store.CreateEdge(r.Context(), taskID, req.FromNodeID, req.ToNodeID, req.Kind); err != nil {
		s.storeErr(w, err, "edge")
		return
	}
	w.WriteHeader(http.StatusCreated)
}

type anchorCreateRequest struct {
	NodeID  uuid.UUID `json:"node_id"`
	AssetID uuid.UUID `json:"asset_id"`
}

func (s *Server) createAnchor(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req anchorCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.NodeID == uuid.Nil || req.AssetID == uuid.Nil {
		writeValidation(w, "node_id and asset_id are required")
		return
	}
	if err := s.store.CreateAnchor(r.Context(), taskID, req.NodeID, req.AssetID); err != nil {
		s.storeErr(w, err, "anchor")
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// ── sessions ────────────────────────────────────────────────────────────────

type sessionCreateRequest struct {
	AgentRole         string     `json:"agent_role"`
	ModelProfile      string     `json:"model_profile"`
	ParentSessionID   *uuid.UUID `json:"parent_session_id"`
	OpencodeSessionID *string    `json:"opencode_session_id"`
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	var req sessionCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if !model.Contains(model.AgentRoles, req.AgentRole) {
		writeValidation(w, "agent_role must be one of: "+strings.Join(model.AgentRoles, ", "))
		return
	}
	sess, err := s.store.CreateSession(r.Context(), store.CreateSessionParams{
		TaskID: taskID, AgentRole: req.AgentRole, ModelProfile: req.ModelProfile,
		ParentSessionID: req.ParentSessionID, OpencodeSessionID: req.OpencodeSessionID,
	})
	if err != nil {
		s.storeErr(w, err, "session")
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	items, err := s.store.ListSessions(r.Context(), taskID)
	if err != nil {
		s.storeErr(w, err, "sessions")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: int64(len(items)), Limit: len(items), Offset: 0})
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	sess, err := s.store.GetSession(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "session")
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

type sessionUpdateRequest struct {
	Status            *string `json:"status"`
	ModelProfile      *string `json:"model_profile"`
	OpencodeSessionID *string `json:"opencode_session_id"`
}

func (s *Server) updateSession(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req sessionUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Status == nil && req.ModelProfile == nil && req.OpencodeSessionID == nil {
		writeValidation(w, "provide status, model_profile and/or opencode_session_id")
		return
	}
	if req.Status != nil && !model.Contains(model.SessionStatuses, *req.Status) {
		writeValidation(w, "status must be one of: "+strings.Join(model.SessionStatuses, ", "))
		return
	}
	sess, err := s.store.UpdateSession(r.Context(), id, store.SessionUpdate{
		Status: req.Status, ModelProfile: req.ModelProfile, OpencodeSessionID: req.OpencodeSessionID,
	})
	if err != nil {
		s.storeErr(w, err, "session")
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

// populateTaskCoverage adds the engagement coverage ratio to a task detail.
// It is intentionally read from the existing coverage view, not a timer.
func (s *Server) populateTaskCoverage(ctx context.Context, d *model.TaskDetail) {
	if d == nil {
		return
	}
	total, tested, err := s.store.AssetCoverageSummary(ctx, d.EngagementID)
	if err != nil {
		return
	}
	d.CoverageTotal = total
	d.CoverageTested = tested
	if total > 0 {
		d.CoveragePercent = float64(tested) / float64(total) * 100
	}
	matrix, err := s.store.CoverageMatrixSummary(ctx, d.EngagementID, 1)
	if err == nil {
		d.MatrixTotal = matrix.Total
		d.MatrixTested = matrix.Tested
		if matrix.Total > 0 {
			d.MatrixPercent = float64(matrix.Tested) / float64(matrix.Total) * 100
		}
	}
}
