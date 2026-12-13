package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/opencode"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type roleProfile struct {
	Profile opencode.ResolvedProfile
	Model   string
}

type sessionRequest struct {
	Task         *model.Task
	Engagement   *model.Engagement
	Session      *model.Session
	Role         opencode.Role
	Agent        string
	Profile      roleProfile
	SystemPrompt string
	Prompt       string
	DoneFile     string
	Timeout      time.Duration
	IntentNodeID *uuid.UUID
	Steps        int
}

type sessionOutcome struct {
	Result opencode.Result
	File   []byte
}

type managerSink struct {
	m            *Manager
	taskID       uuid.UUID
	engagementID uuid.UUID
	sessionID    uuid.UUID
	role         opencode.Role
	started      bool
	opencodeID   string
}

func (s *managerSink) OnSessionID(id string) {
	if id == "" || s.started {
		return
	}
	s.started = true
	s.opencodeID = id
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.m.store.StartSession(ctx, s.sessionID, id); err != nil {
		s.m.log.Warn("start session row", "session_id", s.sessionID, "err", err)
	}
	s.m.publish("session.started", s.taskID, s.engagementID, map[string]any{
		"session_id": s.sessionID, "agent_role": s.role, "opencode_session_id": id,
	})
}

func (s *managerSink) OnUsage(u opencode.Usage) {
	s.m.publish("session.usage", s.taskID, s.engagementID, map[string]any{
		"session_id": s.sessionID, "tokens": u.TotalTokens(), "turns": u.Turns,
		"estimated": u.Estimated, "cost": u.Cost,
	})
}

func (s *managerSink) OnEvent(ev opencode.Event) {
	data := map[string]any{"session_id": s.sessionID, "type": ev.Type}
	switch ev.Type {
	case "text":
		data["text"] = ev.Text
	case "tool_use":
		data["tool"] = ev.Tool
		data["input"] = ev.Input
		if part, ok := ev.Raw["part"].(map[string]any); ok {
			if state, ok := part["state"].(map[string]any); ok {
				data["status"] = state["status"]
			}
		}
	case "error":
		data["error"] = ev.Error
	}
	s.m.publish("session.event", s.taskID, s.engagementID, data)
}

func (m *Manager) runSession(ctx context.Context, req sessionRequest) (sessionOutcome, error) {
	var out sessionOutcome
	finalized := false
	var setupErr error
	defer func() {
		if finalized {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		msg := "session setup failed"
		if setupErr != nil {
			msg = setupErr.Error()
		}
		_ = m.store.FinishSession(ctx, req.Session.ID, "failed", truncate(msg, 2000))
	}()
	toolDefs, err := m.store.ListToolDefinitionsByIDs(ctx, store.ParseToolIDs(req.Task.ToolIDs))
	if err != nil {
		setupErr = fmt.Errorf("load task tools: %w", err)
		return out, setupErr
	}
	taskAgent, _ := m.store.GetTaskAgent(ctx, req.Task.ID, string(req.Role))
	if taskAgent != nil {
		if ids := store.ParseToolIDs(taskAgent.ToolIDs); len(ids) > 0 {
			allowed := make(map[uuid.UUID]bool, len(ids))
			for _, id := range ids {
				allowed[id] = true
			}
			filtered := toolDefs[:0]
			for _, td := range toolDefs {
				if allowed[td.ID] {
					filtered = append(filtered, td)
				}
			}
			toolDefs = filtered
		}
	}
	toolSpecs := make([]opencode.ToolSpec, 0, len(toolDefs))
	for _, td := range toolDefs {
		if td.OpenCodeName == "" {
			continue
		}
		toolSpecs = append(toolSpecs, opencode.ToolSpec{
			Name: td.OpenCodeName, Description: td.Name + " (" + td.Category + ", " + td.RiskTier + ")",
			RiskTier: td.RiskTier, Invocation: td.Invocation, RequiresNetwork: td.RequiresNetwork,
		})
	}
	mcpServers, err := m.store.ListMCPServersForRole(ctx, string(req.Role))
	if err != nil {
		setupErr = fmt.Errorf("load MCP servers: %w", err)
		return out, setupErr
	}
	mcpSpecs := mcpSpecs(mcpServers)
	allowExternal := len(mcpSpecs) > 0 || (req.Role == opencode.RoleWorker && len(toolSpecs) > 0)
	skills, err := m.store.SkillsForTaskRole(ctx, req.Task.ID, string(req.Role))
	if err != nil {
		setupErr = fmt.Errorf("load task skills: %w", err)
		return out, setupErr
	}
	if taskAgent != nil {
		seen := make(map[uuid.UUID]bool, len(skills))
		for _, sk := range skills {
			seen[sk.ID] = true
		}
		for _, sid := range store.ParseToolIDs(taskAgent.SkillIDs) {
			if seen[sid] {
				continue
			}
			sk, err := m.store.GetSkill(ctx, sid)
			if err == nil && sk.Enabled {
				skills = append(skills, *sk)
				seen[sid] = true
			}
		}
	}
	systemPrompt := req.SystemPrompt
	if taskAgent != nil && strings.TrimSpace(taskAgent.SystemPrompt) != "" {
		systemPrompt += "\n\n## Custom agent: " + taskAgent.Name + "\n" + taskAgent.SystemPrompt
	}
	if req.Task.RedTeamActivityID != nil {
		if act, aerr := m.store.GetRedTeamActivity(ctx, *req.Task.RedTeamActivityID); aerr == nil {
			systemPrompt += "\n\n## Red-team activity: " + act.Name +
				"\nStatus: " + act.Status + "\nObjective: " + act.Objective
			if act.AdversaryProfile != "" {
				systemPrompt += "\nAdversary profile: " + act.AdversaryProfile
			}
			if act.RulesOfEngagement != "" {
				systemPrompt += "\nRules of engagement: " + act.RulesOfEngagement
			}
			if len(act.Phases) > 0 && string(act.Phases) != "[]" {
				systemPrompt += "\nPhase plan (JSON): " + string(act.Phases)
			}
			systemPrompt += "\nStay inside the scope and ROE above. Tag findings and graph nodes with the ATT&CK technique IDs from the phase you are executing; do not claim a technique without evidence."
			systemPrompt += "\nThe phase plan can include arsenal tool slugs. Use hackbot_redteam_arsenal to look up an entry and hackbot_redteam_playbook for its authorized runbook. A native slug is executable only when its registry tool is enabled in this task's toolset; external slugs require an isolated adapter and must never be installed at runtime."
		}
	}
	skillFiles := make([]opencode.SkillFile, 0, len(skills))
	skillDebug := make([]map[string]any, 0, len(skills))
	for _, sk := range skills {
		systemPrompt += "\n\n## Attached skill: " + sk.Name + "\n" + sk.Description + "\n" + sk.Content
		files := []opencode.SkillFile{}
		var rawFiles []struct {
			Name    string `json:"name"`
			Content string `json:"content"`
		}
		_ = json.Unmarshal(sk.Files, &rawFiles)
		for _, f := range rawFiles {
			files = append(files, opencode.SkillFile{Name: f.Name, Content: f.Content})
		}
		skillFiles = append(skillFiles, opencode.SkillFile{Name: sk.Name, Description: sk.Description, Content: sk.Content, Files: files})
		skillDebug = append(skillDebug, map[string]any{"id": sk.ID, "name": sk.Name, "source": sk.Source})
	}
	agentName := ""
	if taskAgent != nil {
		agentName = taskAgent.Name
	}
	m.log.Info("session registry", "task_id", req.Task.ID, "role", string(req.Role),
		"tools", len(toolSpecs), "mcp", len(mcpSpecs), "skills", len(skills), "agent", agentName,
		"browser_env", m.cfg.BrowserURL != "")
	cfgBytes, err := opencode.Render(opencode.RenderOptions{
		Agents: []opencode.AgentSpec{{
			Agent:         req.Agent,
			Profile:       req.Profile.Profile,
			Model:         req.Profile.Model,
			Prompt:        systemPrompt,
			Steps:         req.Steps,
			AllowExternal: allowExternal,
			AllowSkills:   len(skills) > 0,
		}},
		MCP: mcpSpecs,
	})
	if err != nil {
		setupErr = fmt.Errorf("render opencode config: %w", err)
		return out, setupErr
	}
	ws, err := opencode.PrepareWorkspace(m.cfg.WorkDir, req.Task.ID, req.Session.ID, cfgBytes, opencode.PluginSource())
	if err != nil {
		setupErr = fmt.Errorf("prepare workspace: %w", err)
		return out, setupErr
	}
	if err := ws.WriteSkills(skillFiles); err != nil {
		setupErr = fmt.Errorf("write skills: %w", err)
		return out, setupErr
	}
	// Exact snapshot for the task/session debug view.
	debugTools := []map[string]any{}
	for _, td := range toolDefs {
		debugTools = append(debugTools, map[string]any{"name": td.OpenCodeName, "source": "registry", "risk": td.RiskTier})
	}
	if req.Role == opencode.RoleWorker {
		debugTools = append(debugTools, map[string]any{"name": "hackbot_record_finding", "source": "core", "risk": "internal"})
		debugTools = append(debugTools, map[string]any{"name": "hackbot_submit_worker_report", "source": "core", "risk": "internal"})
		if !(len(mcpSpecs) == 0 && len(toolSpecs) == 1 && toolSpecs[0].Name == "hackbot_browser") {
			debugTools = append(debugTools, map[string]any{"name": "hackbot_http_request", "source": "core", "risk": "gate"})
			debugTools = append(debugTools, map[string]any{"name": "hackbot_run_command", "source": "core", "risk": "gate"})
		}
	}
	if req.Role == opencode.RolePlanner {
		debugTools = append(debugTools, map[string]any{"name": "hackbot_submit_intents", "source": "core", "risk": "internal"})
	}
	for _, mcp := range mcpSpecs {
		debugTools = append(debugTools, map[string]any{"name": "mcp:" + mcp.Name, "source": "mcp", "risk": "needs_approval"})
	}
	debugToolsJSON, _ := json.Marshal(debugTools)
	skillsJSON, _ := json.Marshal(skillDebug)
	if err := m.store.SaveSessionDebug(ctx, model.SessionDebug{
		SessionID: req.Session.ID, SystemPrompt: systemPrompt, UserPrompt: req.Prompt,
		Tools: debugToolsJSON, Skills: skillsJSON, Model: req.Profile.Model,
	}); err != nil {
		m.log.Warn("save session debug", "session_id", req.Session.ID, "err", err)
	}
	defer func() {
		if err := ws.Cleanup(); err != nil {
			m.log.Warn("cleanup workspace", "path", ws.Root, "err", err)
		}
	}()

	env := opencode.BuildEnv(opencode.EnvOptions{
		Workspace:        ws,
		Home:             m.cfg.Home,
		APIURL:           m.cfg.APIURL,
		APIToken:         m.token,
		TaskID:           req.Task.ID,
		SessionID:        req.Session.ID,
		IntentNodeID:     req.IntentNodeID,
		FindingThreshold: m.cfg.FindingThreshold,
		ApprovalTimeout:  m.cfg.ApprovalTimeout,
		ProviderEnv: opencode.CollectProviderEnv(append(
			opencode.DefaultProviderEnvNames(), m.cfg.ProviderEnvNames...)),
		AgentRole:        string(req.Role),
		ToolsJSON:        toolsJSON(req.Role, toolSpecs),
		BrowserURL:       m.cfg.BrowserURL,
		BrowserToken:     m.cfg.BrowserToken,
		DisableHTTPShell: req.Role == opencode.RoleWorker && len(mcpSpecs) == 0 && len(toolSpecs) == 1 && toolSpecs[0].Name == "hackbot_browser",
	})
	donePath := filepath.Join(ws.OutputDir, req.DoneFile)
	spec := opencode.SessionSpec{
		TaskID:     req.Task.ID,
		SessionID:  req.Session.ID,
		Role:       req.Role,
		Agent:      req.Agent,
		Model:      req.Profile.Model,
		Workspace:  ws.Root,
		Prompt:     req.Prompt,
		Env:        env,
		Timeout:    req.Timeout,
		DoneFiles:  []string{donePath},
		HTTPAPIURL: m.cfg.APIURL,
		Budget: func(u opencode.Usage) bool {
			return m.withinSessionBudget(ctx, req.Task.ID, u)
		},
	}
	sink := &managerSink{
		m: m, taskID: req.Task.ID, engagementID: req.Task.EngagementID,
		sessionID: req.Session.ID, role: req.Role,
	}
	heartbeatDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-heartbeatDone:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.publish("session.heartbeat", req.Task.ID, req.Task.EngagementID, map[string]any{
					"session_id": req.Session.ID, "agent_role": req.Role,
					"model": req.Profile.Model, "at": time.Now().UTC(),
				})
			}
		}
	}()
	defer close(heartbeatDone)
	res, runErr := m.runner.Run(ctx, spec, sink)

	// Read the structured output before the workspace is removed.
	if b, err := os.ReadFile(donePath); err == nil {
		out.File = b
	}
	if !sink.started && res.OpenCodeSessionID != "" {
		sink.OnSessionID(res.OpenCodeSessionID)
	}

	finalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	status := "completed"
	errMsg := ""
	if runErr != nil {
		status = "failed"
		errMsg = runErr.Error()
		if errors.Is(runErr, context.Canceled) || errors.Is(runErr, context.DeadlineExceeded) {
			status = "cancelled"
		}
		if errors.Is(runErr, opencode.ErrBudgetExceeded) {
			status = "failed"
		}
	}
	if err := m.store.FinishSession(finalCtx, req.Session.ID, status, truncate(errMsg, 2000)); err != nil {
		m.log.Warn("finish session row", "session_id", req.Session.ID, "err", err)
	}
	finalized = true
	if err := m.store.RecordUsage(finalCtx, req.Task.ID, req.Session.ID, res.Usage.TotalTokens(), res.Usage.Turns); err != nil {
		m.log.Warn("record usage", "session_id", req.Session.ID, "err", err)
	}
	if txt := strings.TrimSpace(res.Text); txt != "" {
		if len(txt) > 50000 {
			txt = txt[:50000] + "\n… truncated …"
		}
		if _, err := m.store.AddTaskMessage(finalCtx, req.Task.ID, "agent", txt); err != nil {
			m.log.Warn("store agent message", "task_id", req.Task.ID, "err", err)
		}
	}
	m.publish("session.completed", req.Task.ID, req.Task.EngagementID, map[string]any{
		"session_id": req.Session.ID, "agent_role": req.Role, "status": status,
		"error": truncate(errMsg, 2000), "tokens": res.Usage.TotalTokens(), "turns": res.Usage.Turns,
	})
	out.Result = res
	if runErr != nil {
		return out, runErr
	}
	return out, nil
}

func (m *Manager) resolveRoleProfile(ctx context.Context, task *model.Task, role string) (roleProfile, error) {
	var pid *uuid.UUID
	if p, err := m.store.TaskRoleProfile(ctx, task.ID, role); err == nil && p != nil {
		pid = p
	}
	if pid == nil {
		pid = task.LLMProfileID
	}
	if pid == nil {
		return roleProfile{}, fmt.Errorf("task has no llm_profile for role %s", role)
	}
	return m.resolveProfileID(ctx, *pid)
}

func (m *Manager) resolveProfileID(ctx context.Context, pid uuid.UUID) (roleProfile, error) {
	p, err := m.store.GetProfile(ctx, pid)
	if err != nil {
		return roleProfile{}, fmt.Errorf("load profile %s: %w", pid, err)
	}
	if !p.Enabled {
		return roleProfile{}, fmt.Errorf("profile %q is disabled", p.Name)
	}
	enc, format, baseURL, modelName, err := m.store.GetProfileSecret(ctx, pid)
	if err != nil {
		return roleProfile{}, err
	}
	key := ""
	if len(enc) > 0 {
		key, err = m.cipher.Decrypt(enc)
		if err != nil {
			return roleProfile{}, fmt.Errorf("decrypt profile %q: %w", p.Name, err)
		}
	}
	extra := map[string]string{}
	if len(p.ExtraHeaders) > 0 {
		_ = json.Unmarshal(p.ExtraHeaders, &extra)
	}
	rp := opencode.ResolvedProfile{
		ID: p.ID, Name: p.Name, Format: format, BaseURL: baseURL,
		Model: modelName, APIKey: key, Extra: extra,
	}
	ref, err := opencode.ModelRef(rp)
	if err != nil {
		return roleProfile{}, err
	}
	return roleProfile{Profile: rp, Model: ref}, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
