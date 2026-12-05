package store

import (
	"context"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

// RecordUsage upserts one session's usage and recomputes the task totals.
// Idempotent: re-recording a session replaces its row instead of adding.
func (s *Store) RecordUsage(ctx context.Context, taskID, sessionID uuid.UUID, tokens int64, turns int) error {
	_, err := retryValue(ctx, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, s.recordUsageOnce(ctx, taskID, sessionID, tokens, turns)
	})
	return err
}

func (s *Store) recordUsageOnce(ctx context.Context, taskID, sessionID uuid.UUID, tokens int64, turns int) error {
	if tokens < 0 {
		tokens = 0
	}
	if turns < 0 {
		turns = 0
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return mapErr(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if _, err := tx.Exec(ctx, `
		INSERT INTO llm_usage (task_id, session_id, tokens, turns)
		SELECT $1, $2, $3, $4
		WHERE EXISTS (SELECT 1 FROM sessions WHERE id = $2 AND task_id = $1)
		ON CONFLICT (session_id) DO UPDATE
			SET tokens = EXCLUDED.tokens, turns = EXCLUDED.turns`,
		taskID, sessionID, tokens, turns); err != nil {
		return mapErr(err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE tasks SET
			tokens_used = (SELECT COALESCE(sum(tokens),0) FROM llm_usage WHERE task_id = $1),
			turns_used  = (SELECT COALESCE(sum(turns),0)  FROM llm_usage WHERE task_id = $1)
		WHERE id = $1`, taskID); err != nil {
		return mapErr(err)
	}
	return mapErr(tx.Commit(ctx))
}

// ListUsage returns per-session usage for a task.
func (s *Store) ListUsage(ctx context.Context, taskID uuid.UUID) ([]model.LLMUsage, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, task_id, session_id, tokens, turns, created_at
		FROM llm_usage WHERE task_id = $1 ORDER BY created_at`, taskID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.LLMUsage{}
	for rows.Next() {
		var u model.LLMUsage
		if err := rows.Scan(&u.ID, &u.TaskID, &u.SessionID, &u.Tokens, &u.Turns, &u.CreatedAt); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, u)
	}
	return out, mapErr(rows.Err())
}

// SumUsage returns task-wide usage totals.
func (s *Store) SumUsage(ctx context.Context, taskID uuid.UUID) (tokens int64, turns int64, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT COALESCE(sum(tokens),0), COALESCE(sum(turns),0)
		FROM llm_usage WHERE task_id = $1`, taskID).Scan(&tokens, &turns)
	return tokens, turns, mapErr(err)
}

// AverageWorkerUsage returns the mean tokens/turns of finished-in-any-state
// worker sessions that actually reported usage, plus the sample count.
func (s *Store) AverageWorkerUsage(ctx context.Context, taskID uuid.UUID) (avgTokens, avgTurns float64, count int64, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT COALESCE(avg(u.tokens),0), COALESCE(avg(u.turns),0), count(*)
		FROM llm_usage u
		JOIN sessions ss ON ss.id = u.session_id
		WHERE u.task_id = $1 AND ss.agent_role = 'worker'`, taskID).
		Scan(&avgTokens, &avgTurns, &count)
	return avgTokens, avgTurns, count, mapErr(err)
}
