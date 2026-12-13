package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const agentDefinitionColumns = `id, name, base_role, system_prompt, tool_ids, skill_ids,
	llm_profile_id, created_by, created_at, updated_at`

func scanAgentDefinition(row Scanner) (model.AgentDefinition, error) {
	var a model.AgentDefinition
	var tools, skills []byte
	if err := row.Scan(&a.ID, &a.Name, &a.BaseRole, &a.SystemPrompt, &tools, &skills,
		&a.LLMProfileID, &a.CreatedBy, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return a, mapErr(err)
	}
	a.ToolIDs = jsonArrayOrEmpty(tools)
	a.SkillIDs = jsonArrayOrEmpty(skills)
	return a, nil
}

// ListAgentDefinitions returns saved custom agents.
func (s *Store) ListAgentDefinitions(ctx context.Context) ([]model.AgentDefinition, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+agentDefinitionColumns+` FROM agent_definitions ORDER BY name`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.AgentDefinition{}
	for rows.Next() {
		a, err := scanAgentDefinition(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, mapErr(rows.Err())
}

func (s *Store) GetAgentDefinition(ctx context.Context, id uuid.UUID) (*model.AgentDefinition, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+agentDefinitionColumns+` FROM agent_definitions WHERE id=$1`, id)
	a, err := scanAgentDefinition(row)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

type CreateAgentDefinitionParams struct {
	Name         string
	BaseRole     string
	SystemPrompt string
	ToolIDs      json.RawMessage
	SkillIDs     json.RawMessage
	LLMProfileID *uuid.UUID
	CreatedBy    string
}

func (s *Store) CreateAgentDefinition(ctx context.Context, p CreateAgentDefinitionParams) (*model.AgentDefinition, error) {
	if len(p.ToolIDs) == 0 {
		p.ToolIDs = json.RawMessage("[]")
	}
	if len(p.SkillIDs) == 0 {
		p.SkillIDs = json.RawMessage("[]")
	}
	row := s.pool.QueryRow(ctx, `INSERT INTO agent_definitions
		(name, base_role, system_prompt, tool_ids, skill_ids, llm_profile_id, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+agentDefinitionColumns,
		p.Name, p.BaseRole, p.SystemPrompt, []byte(p.ToolIDs), []byte(p.SkillIDs), p.LLMProfileID, p.CreatedBy)
	a, err := scanAgentDefinition(row)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

type AgentDefinitionUpdate struct {
	Name         *string
	BaseRole     *string
	SystemPrompt *string
	ToolIDs      *json.RawMessage
	SkillIDs     *json.RawMessage
	LLMProfileID *uuid.UUID
}

func (s *Store) UpdateAgentDefinition(ctx context.Context, id uuid.UUID, u AgentDefinitionUpdate) (*model.AgentDefinition, error) {
	var tools, skills []byte
	if u.ToolIDs != nil {
		tools = []byte(*u.ToolIDs)
	}
	if u.SkillIDs != nil {
		skills = []byte(*u.SkillIDs)
	}
	row := s.pool.QueryRow(ctx, `UPDATE agent_definitions SET
		name=COALESCE($2,name), base_role=COALESCE($3,base_role), system_prompt=COALESCE($4,system_prompt),
		tool_ids=COALESCE($5,tool_ids), skill_ids=COALESCE($6,skill_ids), llm_profile_id=COALESCE($7,llm_profile_id)
		WHERE id=$1 RETURNING `+agentDefinitionColumns,
		id, u.Name, u.BaseRole, u.SystemPrompt, tools, skills, u.LLMProfileID)
	a, err := scanAgentDefinition(row)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) DeleteAgentDefinition(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM agent_definitions WHERE id=$1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

const sessionDebugColumns = `session_id, system_prompt, user_prompt, tools, skills, model, created_at`

// SaveSessionDebug upserts the exact prompt/tool/skill snapshot.
func (s *Store) SaveSessionDebug(ctx context.Context, d model.SessionDebug) error {
	tools, skills := d.Tools, d.Skills
	if len(tools) == 0 {
		tools = json.RawMessage("[]")
	}
	if len(skills) == 0 {
		skills = json.RawMessage("[]")
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO session_debug
		(session_id, system_prompt, user_prompt, tools, skills, model)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (session_id) DO UPDATE SET system_prompt=EXCLUDED.system_prompt,
			user_prompt=EXCLUDED.user_prompt, tools=EXCLUDED.tools, skills=EXCLUDED.skills,
			model=EXCLUDED.model, created_at=now()`,
		d.SessionID, d.SystemPrompt, d.UserPrompt, []byte(tools), []byte(skills), d.Model)
	return mapErr(err)
}

// GetSessionDebug returns one session's snapshot.
func (s *Store) GetSessionDebug(ctx context.Context, sessionID uuid.UUID) (*model.SessionDebug, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+sessionDebugColumns+` FROM session_debug WHERE session_id=$1`, sessionID)
	var d model.SessionDebug
	var tools, skills []byte
	if err := row.Scan(&d.SessionID, &d.SystemPrompt, &d.UserPrompt, &tools, &skills, &d.Model, &d.CreatedAt); err != nil {
		return nil, mapErr(err)
	}
	d.Tools = jsonArrayOrEmpty(tools)
	d.Skills = jsonArrayOrEmpty(skills)
	return &d, nil
}

// LatestSessionDebug returns the newest debug row for a task role.
func (s *Store) LatestSessionDebug(ctx context.Context, taskID uuid.UUID, role string) (*model.SessionDebug, error) {
	row := s.pool.QueryRow(ctx, `SELECT d.session_id, d.system_prompt, d.user_prompt, d.tools, d.skills, d.model, d.created_at
		FROM session_debug d JOIN sessions s ON s.id=d.session_id
		WHERE s.task_id=$1 AND s.agent_role=$2 ORDER BY d.created_at DESC LIMIT 1`, taskID, role)
	var d model.SessionDebug
	var tools, skills []byte
	if err := row.Scan(&d.SessionID, &d.SystemPrompt, &d.UserPrompt, &tools, &skills, &d.Model, &d.CreatedAt); err != nil {
		return nil, mapErr(err)
	}
	d.Tools = jsonArrayOrEmpty(tools)
	d.Skills = jsonArrayOrEmpty(skills)
	return &d, nil
}

var _ = json.Marshal

// SetTaskAgent attaches a custom agent definition to one task role.
func (s *Store) SetTaskAgent(ctx context.Context, taskID uuid.UUID, role string, definitionID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO task_agents (task_id, role, agent_definition_id)
		VALUES ($1,$2,$3)
		ON CONFLICT (task_id, role) DO UPDATE
		SET agent_definition_id=EXCLUDED.agent_definition_id, created_at=now()`,
		taskID, role, definitionID)
	return mapErr(err)
}

// DeleteTaskAgent removes the custom agent attached to a task role.
func (s *Store) DeleteTaskAgent(ctx context.Context, taskID uuid.UUID, role string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM task_agents WHERE task_id=$1 AND role=$2`, taskID, role)
	return mapErr(err)
}

// GetTaskAgent returns the custom agent attached to a task role, if any.
func (s *Store) GetTaskAgent(ctx context.Context, taskID uuid.UUID, role string) (*model.AgentDefinition, error) {
	row := s.pool.QueryRow(ctx, `SELECT a.id, a.name, a.base_role, a.system_prompt, a.tool_ids, a.skill_ids,
		a.llm_profile_id, a.created_by, a.created_at, a.updated_at
		FROM task_agents t JOIN agent_definitions a ON a.id=t.agent_definition_id
		WHERE t.task_id=$1 AND t.role=$2`, taskID, role)
	a, err := scanAgentDefinition(row)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// ListTaskAgents returns all role→agent attachments for a task.
func (s *Store) ListTaskAgents(ctx context.Context, taskID uuid.UUID) (map[string]model.AgentDefinition, error) {
	rows, err := s.pool.Query(ctx, `SELECT t.role, a.id, a.name, a.base_role, a.system_prompt, a.tool_ids, a.skill_ids,
		a.llm_profile_id, a.created_by, a.created_at, a.updated_at
		FROM task_agents t JOIN agent_definitions a ON a.id=t.agent_definition_id
		WHERE t.task_id=$1`, taskID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := map[string]model.AgentDefinition{}
	for rows.Next() {
		var role string
		var a model.AgentDefinition
		var tools, skills []byte
		if err := rows.Scan(&role, &a.ID, &a.Name, &a.BaseRole, &a.SystemPrompt, &tools, &skills,
			&a.LLMProfileID, &a.CreatedBy, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, mapErr(err)
		}
		a.ToolIDs = jsonArrayOrEmpty(tools)
		a.SkillIDs = jsonArrayOrEmpty(skills)
		out[role] = a
	}
	return out, mapErr(rows.Err())
}
