package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"strings"
	"time"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type principalRequest struct {
	Name       string          `json:"name"`
	RoleLabel  string          `json:"role_label"`
	AuthMethod string          `json:"auth_method"`
	LoginMacro json.RawMessage `json:"login_macro"`
}
type principalSessionRequest struct {
	State     json.RawMessage `json:"state"`
	ExpiresAt *time.Time      `json:"expires_at"`
}

func validPrincipal(p principalRequest) error {
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 120 {
		return fmt.Errorf("name must be 1-120 chars")
	}
	if len(p.RoleLabel) > 120 {
		return fmt.Errorf("role_label too long")
	}
	if p.AuthMethod == "" {
		p.AuthMethod = "form"
	}
	if !model.Contains(model.PrincipalAuthMethods, p.AuthMethod) {
		return fmt.Errorf("auth_method must be form, basic, bearer or cookie")
	}
	if len(p.LoginMacro) > 0 {
		var a []map[string]any
		if json.Unmarshal(p.LoginMacro, &a) != nil {
			return fmt.Errorf("login_macro must be an array of steps")
		}
	}
	return nil
}
func (s *Server) listPrincipals(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	items, err := s.store.ListPrincipals(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "principals")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}
func (s *Server) createPrincipal(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req principalRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.AuthMethod = strings.ToLower(strings.TrimSpace(req.AuthMethod))
	if err := validPrincipal(req); err != nil {
		writeValidation(w, err.Error())
		return
	}
	if _, err := s.store.GetEngagement(r.Context(), id); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	p, err := s.store.CreatePrincipal(r.Context(), store.CreatePrincipalParams{EngagementID: id, Name: req.Name, RoleLabel: req.RoleLabel, AuthMethod: req.AuthMethod, LoginMacro: req.LoginMacro})
	if err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	writeJSON(w, http.StatusCreated, p)
}
func (s *Server) updatePrincipal(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req principalRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.AuthMethod = strings.ToLower(strings.TrimSpace(req.AuthMethod))
	if err := validPrincipal(req); err != nil {
		writeValidation(w, err.Error())
		return
	}
	p, err := s.store.UpdatePrincipal(r.Context(), id, store.PrincipalUpdate{Name: &req.Name, RoleLabel: &req.RoleLabel, AuthMethod: &req.AuthMethod, LoginMacro: &req.LoginMacro})
	if err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	writeJSON(w, http.StatusOK, p)
}
func (s *Server) deletePrincipal(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.store.DeletePrincipal(r.Context(), id); err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (s *Server) savePrincipalSession(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetPrincipal(r.Context(), id); err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	var req principalSessionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.State) == 0 || len(req.State) > 2<<20 {
		writeValidation(w, "state must be JSON (<=2 MiB)")
		return
	}
	enc, err := s.cipher.Encrypt(string(req.State))
	if err != nil {
		s.storeErr(w, err, "encrypt session")
		return
	}
	ps, err := s.store.SavePrincipalSession(r.Context(), id, enc, req.ExpiresAt)
	if err != nil {
		s.storeErr(w, err, "principal session")
		return
	}
	writeJSON(w, http.StatusCreated, ps)
}
func (s *Server) getPrincipal(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	p, err := s.store.GetPrincipal(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) getPrincipalSession(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	ps, enc, err := s.store.LatestPrincipalSession(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "principal session")
		return
	}
	state, err := s.cipher.Decrypt(enc)
	if err != nil {
		s.storeErr(w, err, "decrypt session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": ps, "state": json.RawMessage(state)})
}
func (s *Server) testPrincipalLogin(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	p, err := s.store.GetPrincipal(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	if len(p.LoginMacro) == 0 || string(p.LoginMacro) == "[]" {
		writeValidation(w, "principal has no login macro")
		return
	}
	if s.cfg.BrowserURL == "" {
		writeErr(w, http.StatusServiceUnavailable, "browser_unavailable", "browser bridge is not configured", nil)
		return
	}
	var reqBody struct {
		TaskID *uuid.UUID `json:"task_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&reqBody)
	var taskID uuid.UUID
	if reqBody.TaskID != nil {
		taskID = *reqBody.TaskID
	} else {
		tasks, _, err := s.store.ListTasks(r.Context(), store.TaskFilter{EngagementID: &p.EngagementID, Limit: 1})
		if err != nil || len(tasks) == 0 {
			writeValidation(w, "task_id is required for a principal with no existing task")
			return
		}
		taskID = tasks[0].ID
	}
	task, err := s.store.GetTask(r.Context(), taskID)
	if err != nil || task.EngagementID != p.EngagementID {
		writeValidation(w, "task_id must belong to the principal engagement")
		return
	}
	sessions, _ := s.store.ListSessions(r.Context(), taskID)
	var sessionID uuid.UUID
	if len(sessions) > 0 {
		sessionID = sessions[len(sessions)-1].ID
	} else {
		sess, err := s.store.CreateSession(r.Context(), store.CreateSessionParams{TaskID: taskID, AgentRole: "reporter", ModelProfile: "principal-test"})
		if err != nil {
			s.storeErr(w, err, "session")
			return
		}
		sessionID = sess.ID
	}
	token, err := s.ServiceToken()
	if err != nil {
		s.storeErr(w, err, "service token")
		return
	}
	body, _ := json.Marshal(map[string]any{"task_id": taskID, "session_id": sessionID, "action": "login", "steps": p.LoginMacro,
		"scope": map[string]string{"api": s.cfg.APIURL, "token": token}})
	breq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, s.cfg.BrowserURL+"/action", bytes.NewReader(body))
	if err != nil {
		s.storeErr(w, err, "browser request")
		return
	}
	breq.Header.Set("content-type", "application/json")
	if s.cfg.BrowserToken != "" {
		breq.Header.Set("authorization", "Bearer "+s.cfg.BrowserToken)
	}
	res, err := http.DefaultClient.Do(breq)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "browser_failed", err.Error(), nil)
		return
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != 200 || out["ok"] == false {
		writeErr(w, http.StatusBadGateway, "browser_login_failed", fmt.Sprint(out["error"]), out)
		return
	}
	stateRaw, _ := json.Marshal(out["state"])
	enc, err := s.cipher.Encrypt(string(stateRaw))
	if err != nil {
		s.storeErr(w, err, "encrypt session")
		return
	}
	ps, err := s.store.SavePrincipalSession(r.Context(), id, enc, nil)
	if err != nil {
		s.storeErr(w, err, "principal session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "session": ps})
}

func (s *Server) evidencePrincipals(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	taskID, err := s.store.TaskForEvidence(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "evidence task")
		return
	}
	task, err := s.store.GetTask(r.Context(), *taskID)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	items, err := s.store.ListPrincipals(r.Context(), task.EngagementID)
	if err != nil {
		s.storeErr(w, err, "principals")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}
