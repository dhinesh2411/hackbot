package store

import (
	"context"
	"encoding/json"

	"github.com/dhinesh2411/hackbot/internal/model"
)

// InsertAudit records one authenticated mutating request.
func (s *Store) InsertAudit(ctx context.Context, actor, role, method, path string, status int, resourceType, resourceID, remote string, detail json.RawMessage) error {
	if len(detail) == 0 {
		detail = json.RawMessage("{}")
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO audit_log (actor, role, method, path, status, resource_type, resource_id, remote, detail)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		actor, role, method, path, status, resourceType, resourceID, remote, []byte(detail))
	return mapErr(err)
}

// ListAudit returns recent audit rows.
func (s *Store) ListAudit(ctx context.Context, limit, offset int) ([]model.AuditLog, int64, error) {
	limit, offset = clampPagination(limit, offset)
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log`).Scan(&total); err != nil {
		return nil, 0, mapErr(err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, actor, role, method, path, status, resource_type, resource_id, remote, detail, created_at
		FROM audit_log ORDER BY created_at DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, mapErr(err)
	}
	defer rows.Close()
	out := []model.AuditLog{}
	for rows.Next() {
		var a model.AuditLog
		var detail []byte
		if err := rows.Scan(&a.ID, &a.Actor, &a.Role, &a.Method, &a.Path, &a.Status,
			&a.ResourceType, &a.ResourceID, &a.Remote, &detail, &a.CreatedAt); err != nil {
			return nil, 0, mapErr(err)
		}
		a.Detail = jsonOrEmpty(detail)
		out = append(out, a)
	}
	return out, total, mapErr(rows.Err())
}
