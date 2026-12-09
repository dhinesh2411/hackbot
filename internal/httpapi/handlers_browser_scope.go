package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/scope"
	"github.com/dhinesh2411/hackbot/internal/store"
)

// browserScopeRequest is the per-request callback from the Playwright bridge.
// The bridge calls it for every http(s) request the browser context makes,
// including redirects and subresources, not just the initial navigate().
type browserScopeRequest struct {
	SessionID    uuid.UUID `json:"session_id"`
	URL          string    `json:"url"`
	Method       string    `json:"method"`
	ResourceType string    `json:"resource_type"`
	Action       string    `json:"action"`
}

type browserScopeResponse struct {
	Allowed    bool      `json:"allowed"`
	Reason     string    `json:"reason"`
	Target     string    `json:"target,omitempty"`
	ToolCallID uuid.UUID `json:"tool_call_id,omitempty"`
	ApprovalID uuid.UUID `json:"approval_id,omitempty"`
}

// browserScopeCheck is the network-level half of browser scope enforcement.
// The bridge calls it before every request and aborts on a false result. A
// denial creates a tool_call + denied approval row and publishes an SSE scope
// violation, so the attempt is visible rather than silently dropped.
func (s *Server) browserScopeCheck(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req browserScopeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	req.Method = strings.ToUpper(strings.TrimSpace(req.Method))
	req.ResourceType = strings.TrimSpace(req.ResourceType)
	req.Action = strings.TrimSpace(req.Action)
	if req.SessionID == uuid.Nil {
		writeValidation(w, "session_id is required")
		return
	}
	isHTTP := strings.HasPrefix(req.URL, "http://") || strings.HasPrefix(req.URL, "https://")
	isWS := strings.EqualFold(req.ResourceType, "websocket") &&
		(strings.HasPrefix(req.URL, "ws://") || strings.HasPrefix(req.URL, "wss://"))
	if req.URL == "" || len(req.URL) > 4096 || (!isHTTP && !isWS) {
		writeValidation(w, "url must be an http(s) URL (or ws(s) for websocket) max 4096 chars")
		return
	}
	if req.Method == "" {
		req.Method = http.MethodGet
	}
	if len(req.Method) > 20 || len(req.ResourceType) > 80 || len(req.Action) > 80 {
		writeValidation(w, "method/resource_type/action too long")
		return
	}
	task, err := s.store.GetTask(r.Context(), taskID)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	eng, err := s.store.GetEngagement(r.Context(), task.EngagementID)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	session, err := s.store.GetSession(r.Context(), req.SessionID)
	if err != nil {
		s.storeErr(w, err, "session")
		return
	}
	if session.TaskID != taskID {
		writeValidation(w, "session does not belong to this task")
		return
	}
	engine, err := scope.Compile(eng.ScopeRules)
	if err != nil {
		s.recordBrowserBlock(r, task, taskID, req, "invalid engagement scope: "+err.Error(), nil)
		writeJSON(w, http.StatusOK, browserScopeResponse{Allowed: false, Reason: "invalid engagement scope", Target: req.URL})
		return
	}
	scopeURL := req.URL
	if isWS {
		// WebSocket handshakes use ws/wss but the engagement policy is
		// expressed in http/https scheme terms.
		if strings.HasPrefix(scopeURL, "wss://") {
			scopeURL = "https://" + strings.TrimPrefix(scopeURL, "wss://")
		} else {
			scopeURL = "http://" + strings.TrimPrefix(scopeURL, "ws://")
		}
	}
	target, perr := scope.Parse(scopeURL)
	if perr != nil {
		s.recordBrowserBlock(r, task, taskID, req, "cannot parse URL: "+perr.Error(), nil)
		writeJSON(w, http.StatusOK, browserScopeResponse{Allowed: false, Reason: "cannot parse URL", Target: req.URL})
		return
	}
	decision := engine.EvaluateAll([]scope.Target{target})
	if !decision.Allowed {
		s.recordBrowserBlock(r, task, taskID, req, decision.Reason, &decision)
		writeJSON(w, http.StatusOK, browserScopeResponse{Allowed: false, Reason: decision.Reason, Target: req.URL})
		return
	}
	writeJSON(w, http.StatusOK, browserScopeResponse{Allowed: true, Reason: decision.Reason, Target: req.URL})
}

func (s *Server) recordBrowserBlock(r *http.Request, task *model.Task, taskID uuid.UUID, req browserScopeRequest, reason string, decision *scope.Decision) {
	input, _ := json.Marshal(map[string]string{
		"url": req.URL, "method": req.Method, "resource_type": req.ResourceType, "action": req.Action,
	})
	rawEvent, _ := json.Marshal(map[string]string{"source": "browser-route"})
	verdict := json.RawMessage("{}")
	if decision != nil {
		verdict, _ = json.Marshal(decision)
	}
	tc, err := s.store.CreateToolCall(r.Context(), store.CreateToolCallParams{
		SessionID: req.SessionID, ToolName: "hackbot_browser_request", Input: input, RawEvent: rawEvent,
		Status: "scope_blocked", Target: req.URL, ScopeVerdict: verdict,
	})
	if err != nil {
		s.log.Error("record browser scope block tool call", "err", err)
		return
	}
	_, _ = s.store.CompleteToolCall(r.Context(), tc.ID, "scope_blocked", nil, reason, nil)
	ap, err := s.store.CreateApproval(r.Context(), store.CreateApprovalParams{
		ToolCallID: tc.ID, Decision: "denied", DecidedBy: strPtr("system"),
		RuleMatched: strPtr("browser_scope_gate"), Reason: reason,
	})
	if err == nil {
		s.publishApproval(r.Context(), "approval.decided", task.EngagementID, taskID, ap.ID)
	}
	s.log.Warn("browser scope violation", "task_id", taskID, "session_id", req.SessionID,
		"tool_call_id", tc.ID, "target", req.URL, "resource_type", req.ResourceType,
		"method", req.Method, "reason", reason)
	s.broker.Publish(Event{Type: "scope_violation", TaskID: &taskID, EngagementID: &task.EngagementID,
		Data: map[string]any{"tool_call_id": tc.ID, "target": req.URL, "method": req.Method,
			"resource_type": req.ResourceType, "reason": reason, "source": "browser-route"}})
}
