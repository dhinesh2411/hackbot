package store

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

// CreateSessionParams describes an agent session.
type CreateSessionParams struct {
	TaskID            uuid.UUID
	AgentRole         string
	ModelProfile      string
	LLMProfileID      *uuid.UUID
	ParentSessionID   *uuid.UUID
	IntentNodeID      *uuid.UUID
	OpencodeSessionID *string
}

const sessionColumns = `id, task_id, agent_role, model_profile, llm_profile_id, parent_session_id,
	intent_node_id, opencode_session_id, status, error, started_at, ended_at`

func scanSession(row Scanner) (model.Session, error) {
	var s model.Session
	if err := row.Scan(&s.ID, &s.TaskID, &s.AgentRole, &s.ModelProfile, &s.LLMProfileID, &s.ParentSessionID,
		&s.IntentNodeID, &s.OpencodeSessionID, &s.Status, &s.Error, &s.StartedAt, &s.EndedAt); err != nil {
		return s, mapErr(err)
	}
	return s, nil
}

// CreateSession inserts a session, validating parent + intent node ownership.
func (s *Store) CreateSession(ctx context.Context, p CreateSessionParams) (*model.Session, error) {
	return retryValue(ctx, func(ctx context.Context) (*model.Session, error) {
		row := s.pool.QueryRow(ctx, `
			INSERT INTO sessions (task_id, agent_role, model_profile, llm_profile_id, parent_session_id, intent_node_id, opencode_session_id, status)
			SELECT $1, $2, $3, $4, $5, $6, $7, 'starting'
			WHERE ($5::uuid IS NULL OR EXISTS (SELECT 1 FROM sessions WHERE id = $5 AND task_id = $1))
			  AND ($6::uuid IS NULL OR EXISTS (SELECT 1 FROM exploration_nodes WHERE id = $6 AND task_id = $1))
			RETURNING `+sessionColumns,
			p.TaskID, p.AgentRole, p.ModelProfile, p.LLMProfileID, p.ParentSessionID, p.IntentNodeID, p.OpencodeSessionID)
		out, err := scanSession(row)
		if err != nil {
			if err == ErrNotFound {
				return nil, fmt.Errorf("%w: parent session or intent node does not belong to task", ErrInvalid)
			}
			return nil, err
		}
		return &out, nil
	})
}

// ListSessions returns a task's sessions oldest-first.
func (s *Store) ListSessions(ctx context.Context, taskID uuid.UUID) ([]model.Session, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+sessionColumns+` FROM sessions WHERE task_id = $1 ORDER BY started_at`, taskID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.Session{}
	for rows.Next() {
		sess, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, mapErr(rows.Err())
}

// GetSession loads one session.
func (s *Store) GetSession(ctx context.Context, id uuid.UUID) (*model.Session, error) {
	return retryValue(ctx, func(ctx context.Context) (*model.Session, error) {
		row := s.pool.QueryRow(ctx, `SELECT `+sessionColumns+` FROM sessions WHERE id = $1`, id)
		sess, err := scanSession(row)
		if err != nil {
			return nil, err
		}
		return &sess, nil
	})
}

// SessionUpdate is a partial update.
type SessionUpdate struct {
	Status            *string
	ModelProfile      *string
	OpencodeSessionID *string
	Error             *string
	EndedAt           *time.Time
}

// UpdateSession applies a partial update.
func (s *Store) UpdateSession(ctx context.Context, id uuid.UUID, u SessionUpdate) (*model.Session, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE sessions SET
			status = COALESCE($2, status),
			model_profile = COALESCE($3, model_profile),
			opencode_session_id = COALESCE($4, opencode_session_id),
			error = COALESCE($5, error),
			ended_at = COALESCE($6, ended_at)
		WHERE id = $1
		RETURNING `+sessionColumns,
		id, u.Status, u.ModelProfile, u.OpencodeSessionID, u.Error, u.EndedAt)
	sess, err := scanSession(row)
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

// StartSession marks a session running and records opencode's session id.
func (s *Store) StartSession(ctx context.Context, id uuid.UUID, opencodeSessionID string) error {
	_, err := retryValue(ctx, func(ctx context.Context) (struct{}, error) {
		_, err := s.pool.Exec(ctx, `
			UPDATE sessions
			SET status = 'running', opencode_session_id = NULLIF($2, ''), started_at = now()
			WHERE id = $1`, id, opencodeSessionID)
		return struct{}{}, mapErr(err)
	})
	return err
}

// FinishSession marks a session terminal with an error message.
func (s *Store) FinishSession(ctx context.Context, id uuid.UUID, status, errMsg string) error {
	_, err := retryValue(ctx, func(ctx context.Context) (struct{}, error) {
		_, err := s.pool.Exec(ctx, `
			UPDATE sessions SET status = $2, error = $3, ended_at = now() WHERE id = $1`, id, status, errMsg)
		return struct{}{}, mapErr(err)
	})
	return err
}
