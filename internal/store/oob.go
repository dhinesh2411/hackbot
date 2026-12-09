package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

// CreateOOBToken stores a callback token for a task.
func (s *Store) CreateOOBToken(ctx context.Context, taskID uuid.UUID, token, label string, expiresAt *time.Time) (*model.OOBToken, error) {
	return retryValue(ctx, func(ctx context.Context) (*model.OOBToken, error) {
		var t model.OOBToken
		err := s.pool.QueryRow(ctx, `
			INSERT INTO oob_tokens (task_id, token, label, expires_at)
			VALUES ($1,$2,$3,$4)
			RETURNING id, task_id, token, label, expires_at, created_at`,
			taskID, token, label, expiresAt).
			Scan(&t.ID, &t.TaskID, &t.Token, &t.Label, &t.ExpiresAt, &t.CreatedAt)
		if err != nil {
			return nil, mapErr(err)
		}
		return &t, nil
	})
}

// GetOOBTokenByToken looks up a callback token.
func (s *Store) GetOOBTokenByToken(ctx context.Context, token string) (*model.OOBToken, error) {
	var t model.OOBToken
	err := s.pool.QueryRow(ctx, `
		SELECT id, task_id, token, label, expires_at, created_at
		FROM oob_tokens WHERE token = $1`, token).
		Scan(&t.ID, &t.TaskID, &t.Token, &t.Label, &t.ExpiresAt, &t.CreatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	return &t, nil
}

// RecordOOBHit persists one callback.
func (s *Store) RecordOOBHit(ctx context.Context, tokenID uuid.UUID, method, path, query string, headers json.RawMessage, body, remoteAddr string) (*model.OOBHit, error) {
	if len(headers) == 0 {
		headers = json.RawMessage("{}")
	}
	return retryValue(ctx, func(ctx context.Context) (*model.OOBHit, error) {
		var h model.OOBHit
		var raw []byte
		err := s.pool.QueryRow(ctx, `
			INSERT INTO oob_hits (token_id, method, path, query, headers, body, remote_addr)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
			RETURNING id, token_id, method, path, query, headers, body, remote_addr, created_at`,
			tokenID, method, path, query, []byte(headers), body, remoteAddr).
			Scan(&h.ID, &h.TokenID, &h.Method, &h.Path, &h.Query, &raw, &h.Body, &h.RemoteAddr, &h.CreatedAt)
		if err != nil {
			return nil, mapErr(err)
		}
		h.Headers = jsonOrEmpty(raw)
		return &h, nil
	})
}

// ListOOBTokens returns tokens for a task with hit counts.
func (s *Store) ListOOBTokens(ctx context.Context, taskID uuid.UUID) ([]model.OOBToken, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.task_id, t.token, t.label, t.expires_at, t.created_at, count(h.id)
		FROM oob_tokens t
		LEFT JOIN oob_hits h ON h.token_id = t.id
		WHERE t.task_id = $1
		GROUP BY t.id
		ORDER BY t.created_at DESC`, taskID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.OOBToken{}
	for rows.Next() {
		var t model.OOBToken
		if err := rows.Scan(&t.ID, &t.TaskID, &t.Token, &t.Label, &t.ExpiresAt, &t.CreatedAt, &t.Hits); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ListOOBHits returns recent callbacks for a task.
func (s *Store) ListOOBHits(ctx context.Context, taskID uuid.UUID, limit int) ([]model.OOBHit, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT h.id, h.token_id, t.token, h.method, h.path, h.query, h.headers, h.body, h.remote_addr, h.created_at
		FROM oob_hits h
		JOIN oob_tokens t ON t.id = h.token_id
		WHERE t.task_id = $1
		ORDER BY h.created_at DESC
		LIMIT $2`, taskID, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.OOBHit{}
	for rows.Next() {
		var h model.OOBHit
		var raw []byte
		if err := rows.Scan(&h.ID, &h.TokenID, &h.Token, &h.Method, &h.Path, &h.Query, &raw, &h.Body, &h.RemoteAddr, &h.CreatedAt); err != nil {
			return nil, mapErr(err)
		}
		h.Headers = jsonOrEmpty(raw)
		out = append(out, h)
	}
	return out, rows.Err()
}

// GetOOBHitForTask loads one hit and verifies it belongs to the task.
func (s *Store) GetOOBHitForTask(ctx context.Context, taskID, hitID uuid.UUID) (*model.OOBHit, error) {
	var h model.OOBHit
	var raw []byte
	err := s.pool.QueryRow(ctx, `
		SELECT h.id, h.token_id, t.token, h.method, h.path, h.query, h.headers, h.body, h.remote_addr, h.created_at
		FROM oob_hits h
		JOIN oob_tokens t ON t.id = h.token_id
		WHERE h.id = $1 AND t.task_id = $2`, hitID, taskID).
		Scan(&h.ID, &h.TokenID, &h.Token, &h.Method, &h.Path, &h.Query, &raw, &h.Body, &h.RemoteAddr, &h.CreatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	h.Headers = jsonOrEmpty(raw)
	return &h, nil
}
