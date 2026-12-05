package store

import (
	"context"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

// AddTaskMessage appends a human/agent/system message to a task thread.
func (s *Store) AddTaskMessage(ctx context.Context, taskID uuid.UUID, role, content string) (*model.TaskMessage, error) {
	var m model.TaskMessage
	err := s.pool.QueryRow(ctx, `
		INSERT INTO task_messages (task_id, role, content)
		VALUES ($1,$2,$3)
		RETURNING id, task_id, role, content, created_at`, taskID, role, content).
		Scan(&m.ID, &m.TaskID, &m.Role, &m.Content, &m.CreatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return &m, nil
}

// ListTaskMessages returns a task thread oldest-first.
func (s *Store) ListTaskMessages(ctx context.Context, taskID uuid.UUID, limit int) ([]model.TaskMessage, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, task_id, role, content, created_at
		FROM task_messages WHERE task_id = $1
		ORDER BY created_at ASC LIMIT $2`, taskID, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.TaskMessage{}
	for rows.Next() {
		var m model.TaskMessage
		if err := rows.Scan(&m.ID, &m.TaskID, &m.Role, &m.Content, &m.CreatedAt); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, m)
	}
	return out, mapErr(rows.Err())
}
