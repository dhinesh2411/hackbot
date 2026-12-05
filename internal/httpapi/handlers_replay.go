package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type replayCreateRequest struct {
	FindingID *uuid.UUID `json:"finding_id"`
}

// replayEvidence re-sends a stored request through the normal gate. It is a
// server-side replay executor, not a bypass: the gate creates the tool call,
// scope-checks it, and a human may have to approve it before execution.
func (s *Server) replayEvidence(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req replayCreateRequest
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &req) {
			return
		}
	}
	ev, err := s.store.GetEvidence(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "evidence")
		return
	}
	taskID, err := s.store.TaskForEvidence(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "unlinked_evidence", "evidence is not linked to a task; capture it from a task or finding first", nil)
		return
	}
	findingID := req.FindingID
	if findingID == nil {
		if fid, err := s.store.FindingForEvidence(r.Context(), id); err == nil {
			findingID = fid
		}
	}
	sessions, err := s.store.ListSessions(r.Context(), *taskID)
	if err != nil {
		s.storeErr(w, err, "sessions")
		return
	}
	var sessionID uuid.UUID
	if len(sessions) > 0 {
		sessionID = sessions[len(sessions)-1].ID
	} else {
		sess, err := s.store.CreateSession(r.Context(), store.CreateSessionParams{
			TaskID: *taskID, AgentRole: "reporter", ModelProfile: "replay",
		})
		if err != nil {
			s.storeErr(w, err, "session")
			return
		}
		sessionID = sess.ID
		_ = s.store.StartSession(r.Context(), sess.ID, "")
	}
	if strings.TrimSpace(s.cfg.APIURL) == "" {
		writeErr(w, http.StatusServiceUnavailable, "replay_unavailable", "HACKBOT_API_URL is not configured", nil)
		return
	}
	replay, err := s.store.CreateReplay(r.Context(), *taskID, id, findingID)
	if err != nil {
		s.storeErr(w, err, "replay")
		return
	}
	go s.runReplay(context.Background(), replay.ID, *taskID, sessionID, ev, findingID)
	writeJSON(w, http.StatusAccepted, map[string]any{"replay_id": replay.ID, "status": replay.Status})
}

func (s *Server) getReplay(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	rp, err := s.store.GetReplay(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "replay")
		return
	}
	writeJSON(w, http.StatusOK, rp)
}

type storedHTTPRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    json.RawMessage   `json:"body"`
}

func (s *Server) runReplay(ctx context.Context, replayID, taskID, sessionID uuid.UUID, ev *model.Evidence, findingID *uuid.UUID) {
	fail := func(msg string) {
		_, _ = s.store.UpdateReplay(context.Background(), replayID, store.ReplayUpdate{Status: "failed", SessionID: &sessionID, Error: msg})
		s.broker.Publish(Event{Type: "replay.updated", TaskID: &taskID, Data: map[string]any{"replay_id": replayID, "status": "failed", "error": msg}})
	}
	var sr storedHTTPRequest
	if len(ev.Request) > 0 {
		_ = json.Unmarshal(ev.Request, &sr)
	}
	if sr.Method == "" {
		sr.Method = ev.Method
	}
	if sr.URL == "" {
		sr.URL = ev.URL
	}
	if sr.Method == "" || sr.URL == "" {
		fail("stored evidence has no request method/url")
		return
	}
	// 1) Ask the normal gate.
	token, err := s.ServiceToken()
	if err != nil {
		fail("service token: " + err.Error())
		return
	}
	gateBody := map[string]any{
		"session_id": sessionID,
		"tool_name":  "hackbot_http_request",
		"input": map[string]any{
			"method": sr.Method, "url": sr.URL, "headers": sr.Headers, "body": rawBodyValue(sr.Body),
		},
	}
	status, gateResp, err := s.apiJSON(ctx, token, http.MethodPost, fmt.Sprintf("/api/tasks/%s/tool-calls", taskID), gateBody)
	if err != nil {
		fail("gate: " + err.Error())
		return
	}
	var toolCallID uuid.UUID
	var approvalID uuid.UUID
	if v, ok := gateResp["tool_call_id"].(string); ok {
		toolCallID, _ = uuid.Parse(v)
	}
	switch status {
	case http.StatusOK:
		// auto-approved
	case http.StatusAccepted:
		if v, ok := gateResp["approval_id"].(string); ok {
			approvalID, _ = uuid.Parse(v)
		}
		if approvalID == uuid.Nil {
			fail("gate pending without approval_id")
			return
		}
		_, _ = s.store.UpdateReplay(context.Background(), replayID, store.ReplayUpdate{
			Status: "pending_approval", SessionID: &sessionID, ToolCallID: &toolCallID,
		})
		s.broker.Publish(Event{Type: "replay.updated", TaskID: &taskID, Data: map[string]any{
			"replay_id": replayID, "status": "pending_approval", "approval_id": approvalID,
		}})
		decision, err := s.waitApproval(ctx, token, approvalID)
		if err != nil || decision != "approved" {
			_, _ = s.store.UpdateReplay(context.Background(), replayID, store.ReplayUpdate{
				Status: "denied", SessionID: &sessionID, ToolCallID: &toolCallID,
				Error: "approval " + decision + ": " + errString(err),
			})
			s.broker.Publish(Event{Type: "replay.updated", TaskID: &taskID, Data: map[string]any{
				"replay_id": replayID, "status": "denied",
			}})
			return
		}
	case http.StatusForbidden:
		fail("gate denied: " + errString(err) + " " + fmt.Sprint(gateResp["error"]))
		return
	default:
		fail(fmt.Sprintf("gate returned HTTP %d", status))
		return
	}
	if toolCallID == uuid.Nil {
		fail("gate returned no tool_call_id")
		return
	}
	_, _ = s.store.UpdateReplay(context.Background(), replayID, store.ReplayUpdate{
		Status: "running", SessionID: &sessionID, ToolCallID: &toolCallID,
	})

	// 2) Execute the stored request directly; it already passed the gate.
	reqBody := rawBodyValue(sr.Body)
	var rdr io.Reader
	if reqBody != nil {
		switch v := reqBody.(type) {
		case string:
			rdr = strings.NewReader(v)
		default:
			b, _ := json.Marshal(v)
			rdr = bytes.NewReader(b)
		}
	}
	httpReq, err := http.NewRequestWithContext(ctx, strings.ToUpper(sr.Method), sr.URL, rdr)
	if err != nil {
		fail("build request: " + err.Error())
		return
	}
	for k, v := range sr.Headers {
		switch strings.ToLower(k) {
		case "content-length", "host", "connection", "accept-encoding":
			continue
		}
		httpReq.Header.Set(k, v)
	}
	client := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	start := time.Now()
	resp, err := client.Do(httpReq)
	if err != nil {
		fail("request: " + err.Error())
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	respHeaders := map[string]string{}
	for k, v := range resp.Header {
		respHeaders[k] = strings.Join(v, ", ")
	}
	reqPayload, _ := json.Marshal(map[string]any{
		"method": sr.Method, "url": sr.URL, "headers": sr.Headers, "body": rawBodyValue(sr.Body),
	})
	respPayload, _ := json.Marshal(map[string]any{
		"status": resp.StatusCode, "headers": respHeaders, "body": string(raw),
	})
	statusCode := resp.StatusCode
	newEv, err := s.store.CreateEvidence(ctx, store.CreateEvidenceParams{
		TaskID: &taskID, Request: reqPayload, Response: respPayload,
		Method: sr.Method, URL: sr.URL, StatusCode: &statusCode, Source: "tool",
	})
	if err != nil {
		fail("store replay evidence: " + err.Error())
		return
	}
	out, _ := json.Marshal(map[string]any{
		"status": resp.StatusCode, "headers": respHeaders, "bytes": len(raw),
		"evidence_id": newEv.ID, "latency_ms": time.Since(start).Milliseconds(),
	})
	_, _ = s.store.CompleteToolCall(ctx, toolCallID, "completed", out, "", &newEv.ID)
	rp, err := s.store.UpdateReplay(context.Background(), replayID, store.ReplayUpdate{
		Status: "completed", SessionID: &sessionID, ToolCallID: &toolCallID,
		ResultEvidenceID: &newEv.ID,
	})
	if err == nil {
		s.broker.Publish(Event{Type: "replay.updated", TaskID: &taskID, Data: rp})
	}
}

func rawBodyValue(raw json.RawMessage) any {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var v any
	if json.Unmarshal(raw, &v) == nil {
		return v
	}
	return string(raw)
}

func (s *Server) apiJSON(ctx context.Context, token, method, path string, body any) (int, map[string]any, error) {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.cfg.APIURL, "/")+path, rdr)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out, nil
}

func (s *Server) waitApproval(ctx context.Context, token string, approvalID uuid.UUID) (string, error) {
	deadline := time.Now().Add(s.cfg.ApprovalTimeout)
	if s.cfg.ApprovalTimeout <= 0 {
		deadline = time.Now().Add(30 * time.Minute)
	}
	for time.Now().Before(deadline) {
		status, out, err := s.apiJSON(ctx, token, http.MethodGet, "/api/approvals/"+approvalID.String(), nil)
		if err != nil {
			return "cannot_confirm", err
		}
		if status == http.StatusNotFound {
			return "cannot_confirm", errors.New("approval disappeared")
		}
		if d, _ := out["decision"].(string); d != "" && d != "pending" {
			return d, nil
		}
		select {
		case <-ctx.Done():
			return "cannot_confirm", ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return "expired", errors.New("approval timed out")
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
