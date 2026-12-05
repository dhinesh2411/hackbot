package store

import (
	"context"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

func scanLLMProfileEntry(row Scanner) (model.TaskLLMProfile, error) {
	var p model.TaskLLMProfile
	err := row.Scan(&p.ProfileID, &p.Name, &p.Format, &p.BaseURL, &p.Model, &p.Enabled)
	return p, mapErr(err)
}

// GetTaskLLMConfig returns the role assignments + ordered worker profile list.
func (s *Store) GetTaskLLMConfig(ctx context.Context, taskID uuid.UUID) (*model.TaskLLMConfig, error) {
	task, err := s.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	out := &model.TaskLLMConfig{TaskID: taskID, WorkerRotationEnabled: task.WorkerRotationEnabled, WorkerProfiles: []model.TaskLLMProfile{}}

	defaultEntry := (*model.TaskLLMProfile)(nil)
	if task.LLMProfileID != nil {
		row := s.pool.QueryRow(ctx, `
			SELECT id, name, format, base_url, model, enabled FROM llm_profiles WHERE id = $1`, *task.LLMProfileID)
		if p, err := scanLLMProfileEntry(row); err == nil {
			defaultEntry = &p
		}
	}

	rows, err := s.pool.Query(ctx, `
		SELECT tp.agent_role, p.id, p.name, p.format, p.base_url, p.model, p.enabled
		FROM task_profiles tp JOIN llm_profiles p ON p.id = tp.llm_profile_id
		WHERE tp.task_id = $1`, taskID)
	if err != nil {
		return nil, mapErr(err)
	}
	for rows.Next() {
		var role string
		var p model.TaskLLMProfile
		if err := rows.Scan(&role, &p.ProfileID, &p.Name, &p.Format, &p.BaseURL, &p.Model, &p.Enabled); err != nil {
			rows.Close()
			return nil, mapErr(err)
		}
		switch role {
		case "planner":
			out.Planner = &p
		case "worker":
			out.Worker = &p
		case "reporter":
			out.Reporter = &p
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, mapErr(err)
	}
	if out.Planner == nil {
		out.Planner = defaultEntry
	}

	rows, err = s.pool.Query(ctx, `
		SELECT p.id, p.name, p.format, p.base_url, p.model, p.enabled
		FROM task_llm_profiles tp JOIN llm_profiles p ON p.id = tp.llm_profile_id
		WHERE tp.task_id = $1 ORDER BY tp.position`, taskID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		var p model.TaskLLMProfile
		if err := rows.Scan(&p.ProfileID, &p.Name, &p.Format, &p.BaseURL, &p.Model, &p.Enabled); err != nil {
			return nil, mapErr(err)
		}
		out.WorkerProfiles = append(out.WorkerProfiles, p)
	}
	return out, mapErr(rows.Err())
}

// TaskLLMSet is a full replacement of the task's LLM assignments.
type TaskLLMSet struct {
	Planner               *uuid.UUID
	Worker                *uuid.UUID
	Reporter              *uuid.UUID
	WorkerProfiles        []uuid.UUID
	WorkerRotationEnabled bool
}

// SetTaskLLMConfig replaces role assignments + the ordered worker list atomically.
func (s *Store) SetTaskLLMConfig(ctx context.Context, taskID uuid.UUID, in TaskLLMSet) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return mapErr(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE id=$1)`, taskID).Scan(&exists); err != nil {
		return mapErr(err)
	}
	if !exists {
		return ErrNotFound
	}
	roles := map[string]*uuid.UUID{"planner": in.Planner, "worker": in.Worker, "reporter": in.Reporter}
	for role, pid := range roles {
		if pid == nil {
			if _, err := tx.Exec(ctx, `DELETE FROM task_profiles WHERE task_id=$1 AND agent_role=$2`, taskID, role); err != nil {
				return mapErr(err)
			}
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO task_profiles (task_id, agent_role, llm_profile_id)
			VALUES ($1,$2,$3)
			ON CONFLICT (task_id, agent_role) DO UPDATE SET llm_profile_id = EXCLUDED.llm_profile_id`,
			taskID, role, *pid); err != nil {
			return mapErr(err)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM task_llm_profiles WHERE task_id=$1`, taskID); err != nil {
		return mapErr(err)
	}
	for i, pid := range in.WorkerProfiles {
		if _, err := tx.Exec(ctx, `
			INSERT INTO task_llm_profiles (task_id, position, llm_profile_id)
			VALUES ($1,$2,$3)`, taskID, i, pid); err != nil {
			return mapErr(err)
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE tasks SET worker_rotation_enabled=$2, updated_at=now() WHERE id=$1`,
		taskID, in.WorkerRotationEnabled); err != nil {
		return mapErr(err)
	}
	return mapErr(tx.Commit(ctx))
}
