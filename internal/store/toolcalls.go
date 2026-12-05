package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const toolCallColumns = `id, session_id, tool_name, input, output, raw_event, approved, status, target,
	scope_verdict, evidence_id, error, started_at, finished_at, created_at`

func scanToolCall(row Scanner) (model.ToolCall, error) {
	var t model.ToolCall
	var input, output, rawEvent, verdict []byte
	if err := row.Scan(&t.ID, &t.SessionID, &t.ToolName, &input, &output, &rawEvent, &t.Approved, &t.Status,
		&t.Target, &verdict, &t.EvidenceID, &t.Error, &t.StartedAt, &t.FinishedAt, &t.CreatedAt); err != nil {
		return t, mapErr(err)
	}
	t.Input = jsonOrEmpty(input)
	if len(output) > 0 {
		t.Output = json.RawMessage(output)
	}
	if len(rawEvent) > 0 {
		t.RawEvent = json.RawMessage(rawEvent)
	}
	if len(verdict) > 0 {
		t.ScopeVerdict = json.RawMessage(verdict)
	}
	return t, nil
}

// CreateToolCallParams describes an intercepted tool call.
type CreateToolCallParams struct {
	SessionID    uuid.UUID
	ToolName     string
	Input        json.RawMessage
	RawEvent     json.RawMessage
	Status       string
	Target       string
	ScopeVerdict json.RawMessage
	Approved     bool
}

// CreateToolCall inserts a tool-call audit row.
func (s *Store) CreateToolCall(ctx context.Context, p CreateToolCallParams) (*model.ToolCall, error) {
	if len(p.Input) == 0 {
		p.Input = json.RawMessage("{}")
	}
	var raw []byte
	if len(p.RawEvent) > 0 {
		raw = []byte(p.RawEvent)
	}
	return retryValue(ctx, func(ctx context.Context) (*model.ToolCall, error) {
		row := s.pool.QueryRow(ctx, `
			INSERT INTO tool_calls (session_id, tool_name, input, raw_event, status, target, scope_verdict, approved)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			RETURNING `+toolCallColumns,
			p.SessionID, p.ToolName, []byte(p.Input), raw, p.Status, p.Target, []byte(p.ScopeVerdict), p.Approved)
		t, err := scanToolCall(row)
		if err != nil {
			return nil, err
		}
		return &t, nil
	})
}

// GetToolCall loads a tool call.
func (s *Store) GetToolCall(ctx context.Context, id uuid.UUID) (*model.ToolCall, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+toolCallColumns+` FROM tool_calls WHERE id = $1`, id)
	t, err := scanToolCall(row)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// GetToolCallDetail loads a tool call plus its approval history.
func (s *Store) GetToolCallDetail(ctx context.Context, id uuid.UUID) (*model.ToolCallDetail, error) {
	t, err := s.GetToolCall(ctx, id)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, tool_call_id, rule_matched, decided_by, decided_by_user, decision, reason, expires_at, decided_at, created_at
		FROM approvals WHERE tool_call_id = $1 ORDER BY created_at`, id)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	d := &model.ToolCallDetail{ToolCall: *t, Approvals: []model.Approval{}}
	for rows.Next() {
		var a model.Approval
		if err := rows.Scan(&a.ID, &a.ToolCallID, &a.RuleMatched, &a.DecidedBy, &a.DecidedByUser, &a.Decision,
			&a.Reason, &a.ExpiresAt, &a.DecidedAt, &a.CreatedAt); err != nil {
			return nil, mapErr(err)
		}
		d.Approvals = append(d.Approvals, a)
	}
	return d, mapErr(rows.Err())
}

// ToolCallFilter selects a page of tool calls.
type ToolCallFilter struct {
	TaskID    *uuid.UUID
	SessionID *uuid.UUID
	Status    string
	Limit     int
	Offset    int
}

// ListToolCalls returns tool calls newest-first.
func (s *Store) ListToolCalls(ctx context.Context, f ToolCallFilter) ([]model.ToolCall, int64, error) {
	limit, offset := clampPagination(f.Limit, f.Offset)
	where := []string{"true"}
	args := []any{}
	if f.TaskID != nil {
		args = append(args, *f.TaskID)
		where = append(where, fmt.Sprintf("s.task_id = $%d", len(args)))
	}
	if f.SessionID != nil {
		args = append(args, *f.SessionID)
		where = append(where, fmt.Sprintf("tc.session_id = $%d", len(args)))
	}
	if f.Status != "" {
		args = append(args, f.Status)
		where = append(where, fmt.Sprintf("tc.status = $%d", len(args)))
	}
	whereSQL := joinWhere(where)

	var total int64
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM tool_calls tc JOIN sessions s ON s.id = tc.session_id WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, mapErr(err)
	}
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT tc.id, tc.session_id, tc.tool_name, tc.input, tc.output, tc.raw_event, tc.approved, tc.status,
		       tc.target, tc.scope_verdict, tc.evidence_id, tc.error, tc.started_at, tc.finished_at, tc.created_at
		FROM tool_calls tc JOIN sessions s ON s.id = tc.session_id
		WHERE %s ORDER BY tc.created_at DESC LIMIT $%d OFFSET $%d`,
		whereSQL, len(args)+1, len(args)+2), listArgs...)
	if err != nil {
		return nil, 0, mapErr(err)
	}
	defer rows.Close()
	out := []model.ToolCall{}
	for rows.Next() {
		t, err := scanToolCall(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	return out, total, mapErr(rows.Err())
}

// CompleteToolCall records a worker's execution result and evidence link.
func (s *Store) CompleteToolCall(ctx context.Context, id uuid.UUID, status string, output json.RawMessage, errMsg string, evidenceID *uuid.UUID) (*model.ToolCall, error) {
	var out []byte
	if len(output) > 0 {
		out = []byte(output)
	}
	return retryValue(ctx, func(ctx context.Context) (*model.ToolCall, error) {
		row := s.pool.QueryRow(ctx, `
			UPDATE tool_calls SET
				status = $2,
				output = COALESCE($3, output),
				error = $4,
				evidence_id = COALESCE($5, evidence_id),
				started_at = CASE WHEN $2 = 'running' AND started_at IS NULL THEN now() ELSE started_at END,
				finished_at = CASE WHEN $2 IN ('completed','failed') THEN now() ELSE finished_at END
			WHERE id = $1
			RETURNING `+toolCallColumns, id, status, out, errMsg, evidenceID)
		t, err := scanToolCall(row)
		if err != nil {
			return nil, err
		}
		return &t, nil
	})
}
