package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

// CreateEvidenceParams describes a captured request/response pair.
type CreateEvidenceParams struct {
	TaskID      *uuid.UUID
	PrincipalID *uuid.UUID
	Request     json.RawMessage
	Response    json.RawMessage
	Method      string
	URL         string
	StatusCode  *int
	Source      string
}

// CreateEvidence stores a raw HTTP exchange. The hash covers the *stored* jsonb
// text (not the client's whitespace), so it can be re-verified from the DB:
//
//	sha256(convert_to(request::text,'UTF8') || decode('00','hex') || convert_to(response::text,'UTF8'))
//
// The insert + hash update run in one transaction.
func (s *Store) CreateEvidence(ctx context.Context, p CreateEvidenceParams) (*model.Evidence, error) {
	return retryValue(ctx, func(ctx context.Context) (*model.Evidence, error) {
		return s.createEvidenceOnce(ctx, p)
	})
}

func (s *Store) createEvidenceOnce(ctx context.Context, p CreateEvidenceParams) (*model.Evidence, error) {
	if len(p.Request) == 0 {
		p.Request = json.RawMessage("{}")
	}
	if len(p.Response) == 0 {
		p.Response = json.RawMessage("{}")
	}
	if p.Source == "" {
		p.Source = "tool"
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var id uuid.UUID
	var requestText, responseText string
	if err := tx.QueryRow(ctx, `
		INSERT INTO evidence (task_id, principal_id, request, response, method, url, status_code, source)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id, request::text, response::text`,
		p.TaskID, p.PrincipalID, []byte(p.Request), []byte(p.Response), p.Method, p.URL, p.StatusCode, p.Source).
		Scan(&id, &requestText, &responseText); err != nil {
		return nil, mapErr(err)
	}
	h := sha256.New()
	h.Write([]byte(requestText))
	h.Write([]byte{0})
	h.Write([]byte(responseText))
	sum := hex.EncodeToString(h.Sum(nil))
	size := int64(len(requestText) + len(responseText))

	var e model.Evidence
	var req, resp []byte
	if err := tx.QueryRow(ctx, `
		UPDATE evidence SET sha256 = $2, size_bytes = $3 WHERE id = $1
		RETURNING id, task_id, principal_id, request, response, method, url, status_code, sha256, size_bytes, source, captured_at, annotations`,
		id, sum, size).
		Scan(&e.ID, &e.TaskID, &e.PrincipalID, &req, &resp, &e.Method, &e.URL, &e.StatusCode, &e.SHA256, &e.SizeBytes, &e.Source, &e.CapturedAt, &e.Annotations); err != nil {
		return nil, mapErr(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapErr(err)
	}
	e.Request = jsonOrEmpty(req)
	e.Response = jsonOrEmpty(resp)
	e.Annotations = jsonArrayOrEmpty(e.Annotations)
	return &e, nil
}

// GetEvidence loads one evidence record.
func (s *Store) GetEvidence(ctx context.Context, id uuid.UUID) (*model.Evidence, error) {
	var e model.Evidence
	var req, resp []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, task_id, principal_id, request, response, method, url, status_code, sha256, size_bytes, source, captured_at, annotations
		FROM evidence WHERE id = $1`, id).
		Scan(&e.ID, &e.TaskID, &e.PrincipalID, &req, &resp, &e.Method, &e.URL, &e.StatusCode, &e.SHA256, &e.SizeBytes, &e.Source, &e.CapturedAt, &e.Annotations)
	if err != nil {
		return nil, mapErr(err)
	}
	e.Request = jsonOrEmpty(req)
	e.Response = jsonOrEmpty(resp)
	e.Annotations = jsonArrayOrEmpty(e.Annotations)
	return &e, nil
}

// UpdateEvidenceAnnotations stores normalized screenshot annotations.
func (s *Store) UpdateEvidenceAnnotations(ctx context.Context, id uuid.UUID, raw json.RawMessage) (*model.Evidence, error) {
	var e model.Evidence
	var req, resp, ann []byte
	err := s.pool.QueryRow(ctx, `
		UPDATE evidence SET annotations=$2 WHERE id=$1
		RETURNING id, task_id, principal_id, request, response, method, url, status_code, sha256, size_bytes, source, captured_at, annotations`,
		id, []byte(raw)).
		Scan(&e.ID, &e.TaskID, &e.PrincipalID, &req, &resp, &e.Method, &e.URL, &e.StatusCode, &e.SHA256, &e.SizeBytes, &e.Source, &e.CapturedAt, &ann)
	if err != nil {
		return nil, mapErr(err)
	}
	e.Request = jsonOrEmpty(req)
	e.Response = jsonOrEmpty(resp)
	e.Annotations = jsonArrayOrEmpty(ann)
	return &e, nil
}

// EvidenceFilter selects a page of captured traffic.
type EvidenceFilter struct {
	TaskID       *uuid.UUID
	EngagementID *uuid.UUID
	Method       string
	Query        string
	Limit        int
	Offset       int
}

// ListEvidence returns captured evidence newest-first, with task scope.
func (s *Store) ListEvidence(ctx context.Context, f EvidenceFilter) ([]model.Evidence, int64, error) {
	limit, offset := clampPagination(f.Limit, f.Offset)
	where := []string{"true"}
	args := []any{}
	if f.TaskID != nil {
		args = append(args, *f.TaskID)
		where = append(where, fmt.Sprintf("COALESCE(e.task_id, link.task_id) = $%d", len(args)))
	}
	if f.EngagementID != nil {
		args = append(args, *f.EngagementID)
		where = append(where, fmt.Sprintf("t.engagement_id = $%d", len(args)))
	}
	if f.Method != "" {
		args = append(args, f.Method)
		where = append(where, fmt.Sprintf("upper(e.method) = upper($%d)", len(args)))
	}
	if f.Query != "" {
		args = append(args, "%"+f.Query+"%")
		where = append(where, fmt.Sprintf("e.url ILIKE $%d", len(args)))
	}
	whereSQL := joinWhere(where)

	const linkJoin = `
		LEFT JOIN LATERAL (
			SELECT task_id FROM (
				SELECT ss.task_id FROM tool_calls tc JOIN sessions ss ON ss.id = tc.session_id
				WHERE tc.evidence_id = e.id
				UNION ALL
				SELECT f.task_id FROM findings f WHERE f.evidence_id = e.id
			) linked LIMIT 1
		) link ON true`

	var total int64
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM evidence e `+linkJoin+` LEFT JOIN tasks t ON t.id = COALESCE(e.task_id, link.task_id) WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, mapErr(err)
	}
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT e.id, COALESCE(e.task_id, link.task_id), e.request, e.response, e.method, e.url, e.status_code,
		       e.sha256, e.size_bytes, e.source, e.captured_at, e.annotations
		FROM evidence e `+linkJoin+` LEFT JOIN tasks t ON t.id = COALESCE(e.task_id, link.task_id)
		WHERE %s ORDER BY e.captured_at DESC LIMIT $%d OFFSET $%d`,
		whereSQL, len(args)+1, len(args)+2), listArgs...)
	if err != nil {
		return nil, 0, mapErr(err)
	}
	defer rows.Close()
	out := []model.Evidence{}
	for rows.Next() {
		var e model.Evidence
		var req, resp []byte
		if err := rows.Scan(&e.ID, &e.TaskID, &req, &resp, &e.Method, &e.URL, &e.StatusCode,
			&e.SHA256, &e.SizeBytes, &e.Source, &e.CapturedAt, &e.Annotations); err != nil {
			return nil, 0, mapErr(err)
		}
		e.Request = jsonOrEmpty(req)
		e.Response = jsonOrEmpty(resp)
		e.Annotations = jsonArrayOrEmpty(e.Annotations)
		out = append(out, e)
	}
	return out, total, mapErr(rows.Err())
}
