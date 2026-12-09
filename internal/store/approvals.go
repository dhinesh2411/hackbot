package store

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

// CreateApprovalParams describes a decision row.
type CreateApprovalParams struct {
	ToolCallID    uuid.UUID
	RuleMatched   *string
	DecidedBy     *string
	DecidedByUser *string
	Decision      string
	Reason        string
	ExpiresAt     *time.Time
}

const approvalColumns = `id, tool_call_id, rule_matched, decided_by, decided_by_user, decision, reason,
	expires_at, decided_at, created_at`

func scanApproval(row Scanner) (model.Approval, error) {
	var a model.Approval
	if err := row.Scan(&a.ID, &a.ToolCallID, &a.RuleMatched, &a.DecidedBy, &a.DecidedByUser,
		&a.Decision, &a.Reason, &a.ExpiresAt, &a.DecidedAt, &a.CreatedAt); err != nil {
		return a, mapErr(err)
	}
	return a, nil
}

// CreateApproval inserts an approval row (pending or already decided by rule).
func (s *Store) CreateApproval(ctx context.Context, p CreateApprovalParams) (*model.Approval, error) {
	if p.Decision == "" {
		p.Decision = "pending"
	}
	var decidedAt *time.Time
	if p.Decision != "pending" {
		now := time.Now()
		decidedAt = &now
	}
	return retryValue(ctx, func(ctx context.Context) (*model.Approval, error) {
		row := s.pool.QueryRow(ctx, `
			INSERT INTO approvals (tool_call_id, rule_matched, decided_by, decided_by_user, decision, reason, expires_at, decided_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			RETURNING `+approvalColumns,
			p.ToolCallID, p.RuleMatched, p.DecidedBy, p.DecidedByUser, p.Decision, p.Reason, p.ExpiresAt, decidedAt)
		a, err := scanApproval(row)
		if err != nil {
			return nil, err
		}
		return &a, nil
	})
}

const approvalJoin = `
	FROM approvals a
	JOIN tool_calls tc ON tc.id = a.tool_call_id
	JOIN sessions s ON s.id = tc.session_id
	JOIN tasks t ON t.id = s.task_id
	JOIN engagements e ON e.id = t.engagement_id`

const approvalSelectColumns = `a.id, a.tool_call_id, a.rule_matched, a.decided_by, a.decided_by_user,
	a.decision, a.reason, a.expires_at, a.decided_at, a.created_at,
	tc.tool_name, tc.input, tc.target, tc.status,
	t.id, t.goal, e.id, e.name, s.id, s.agent_role`

func scanApprovalItem(row Scanner) (model.ApprovalQueueItem, error) {
	var it model.ApprovalQueueItem
	var input []byte
	if err := row.Scan(&it.ID, &it.ToolCallID, &it.RuleMatched, &it.DecidedBy, &it.DecidedByUser,
		&it.Decision, &it.Reason, &it.ExpiresAt, &it.DecidedAt, &it.CreatedAt,
		&it.ToolName, &input, &it.Target, &it.ToolCallStatus,
		&it.TaskID, &it.TaskGoal, &it.EngagementID, &it.EngagementName, &it.SessionID, &it.AgentRole); err != nil {
		return it, mapErr(err)
	}
	it.ToolInput = jsonOrEmpty(input)
	return it, nil
}

// GetApproval loads one approval with tool-call/task context.
func (s *Store) GetApproval(ctx context.Context, id uuid.UUID) (*model.ApprovalQueueItem, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+approvalSelectColumns+approvalJoin+` WHERE a.id = $1`, id)
	it, err := scanApprovalItem(row)
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// ApprovalFilter selects a page of approvals.
type ApprovalFilter struct {
	Status       string // decision value; empty = all
	EngagementID *uuid.UUID
	TaskID       *uuid.UUID
	Limit        int
	Offset       int
}

// ListApprovals returns approvals newest-first.
func (s *Store) ListApprovals(ctx context.Context, f ApprovalFilter) ([]model.ApprovalQueueItem, int64, error) {
	limit, offset := clampPagination(f.Limit, f.Offset)
	where := []string{"true"}
	args := []any{}
	if f.Status != "" {
		args = append(args, f.Status)
		where = append(where, fmt.Sprintf("a.decision = $%d", len(args)))
	}
	if f.EngagementID != nil {
		args = append(args, *f.EngagementID)
		where = append(where, fmt.Sprintf("e.id = $%d", len(args)))
	}
	if f.TaskID != nil {
		args = append(args, *f.TaskID)
		where = append(where, fmt.Sprintf("t.id = $%d", len(args)))
	}
	whereSQL := joinWhere(where)

	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) `+approvalJoin+` WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, mapErr(err)
	}
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`SELECT %s %s WHERE %s
		ORDER BY a.created_at DESC LIMIT $%d OFFSET $%d`,
		approvalSelectColumns, approvalJoin, whereSQL, len(args)+1, len(args)+2), listArgs...)
	if err != nil {
		return nil, 0, mapErr(err)
	}
	defer rows.Close()
	out := []model.ApprovalQueueItem{}
	for rows.Next() {
		it, err := scanApprovalItem(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, it)
	}
	return out, total, mapErr(rows.Err())
}

// DecideApproval records a human decision and unblocks/denies the tool call.
func (s *Store) DecideApproval(ctx context.Context, id uuid.UUID, decision, reason, decidedByUser string) (*model.ApprovalQueueItem, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var current string
	var toolCallID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT decision, tool_call_id FROM approvals WHERE id = $1 FOR UPDATE`, id).
		Scan(&current, &toolCallID); err != nil {
		return nil, mapErr(err)
	}
	if current != "pending" {
		return nil, fmt.Errorf("%w: approval already %s", ErrConflict, current)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE approvals SET decision = $2, decided_by = 'human', decided_by_user = NULLIF($3,''),
			reason = $4, decided_at = now()
		WHERE id = $1`, id, decision, decidedByUser, reason); err != nil {
		return nil, mapErr(err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE tool_calls SET approved = $2,
			status = CASE WHEN $2 THEN 'approved' ELSE 'denied' END,
			error = CASE WHEN $2 THEN error ELSE $3 END
		WHERE id = $1`, toolCallID, decision == "approved", reason); err != nil {
		return nil, mapErr(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, mapErr(err)
	}
	return s.GetApproval(ctx, id)
}

// ExpiredApproval identifies an approval the janitor expired.
type ExpiredApproval struct {
	ID         uuid.UUID
	ToolCallID uuid.UUID
}

// ExpireApprovals marks overdue pending approvals as expired and denies the
// corresponding tool calls. Safe to run concurrently (single UPDATE).
func (s *Store) ExpireApprovals(ctx context.Context) ([]ExpiredApproval, error) {
	rows, err := s.pool.Query(ctx, `
		WITH expired AS (
			UPDATE approvals
			SET decision = 'expired', decided_by = 'system',
			    reason = 'approval timed out', decided_at = now()
			WHERE decision = 'pending' AND expires_at IS NOT NULL AND expires_at < now()
			RETURNING id, tool_call_id
		), denied AS (
			UPDATE tool_calls tc
			SET status = 'denied', error = 'approval timed out'
			FROM expired e
			WHERE tc.id = e.tool_call_id AND NOT tc.approved
			RETURNING tc.id
		)
		SELECT id, tool_call_id FROM expired`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []ExpiredApproval{}
	for rows.Next() {
		var e ExpiredApproval
		if err := rows.Scan(&e.ID, &e.ToolCallID); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, e)
	}
	return out, mapErr(rows.Err())
}

// PendingApprovalForCall returns the latest pending approval for a tool call.
func (s *Store) PendingApprovalForCall(ctx context.Context, toolCallID uuid.UUID) (*model.Approval, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT `+approvalColumns+` FROM approvals
		WHERE tool_call_id = $1 AND decision = 'pending'
		ORDER BY created_at DESC LIMIT 1`, toolCallID)
	a, err := scanApproval(row)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// PendingApprovalsForNotify atomically claims pending approvals older than the
// cutoff and returns their queue context for one webhook notification each.
func (s *Store) PendingApprovalsForNotify(ctx context.Context, cutoff time.Time, limit int) ([]model.ApprovalQueueItem, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		WITH picked AS (
			SELECT id FROM approvals
			WHERE decision='pending' AND notified_at IS NULL AND created_at < $1
			ORDER BY created_at LIMIT $2 FOR UPDATE SKIP LOCKED
		), upd AS (
			UPDATE approvals SET notified_at=now()
			WHERE id IN (SELECT id FROM picked) RETURNING id
		)
		SELECT `+approvalSelectColumns+`
		FROM approvals a
		JOIN tool_calls tc ON tc.id=a.tool_call_id
		JOIN sessions s ON s.id=tc.session_id
		JOIN tasks t ON t.id=s.task_id
		JOIN engagements e ON e.id=t.engagement_id
		JOIN upd ON upd.id=a.id`, cutoff, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.ApprovalQueueItem{}
	for rows.Next() {
		it, err := scanApprovalItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, mapErr(rows.Err())
}

// CancelPendingApprovalsForTask closes approvals left pending after a task is
// cancelled, so the operator does not see stale manual approvals from stopped runs.
func (s *Store) CancelPendingApprovalsForTask(ctx context.Context, taskID uuid.UUID) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE approvals a SET decision='denied', decided_at=now(), decided_by='system',
			reason='task cancelled before approval'
		WHERE a.decision='pending' AND a.tool_call_id IN (
			SELECT tc.id FROM tool_calls tc JOIN sessions ss ON ss.id=tc.session_id WHERE ss.task_id=$1
		)`, taskID)
	if err != nil {
		return 0, mapErr(err)
	}
	return tag.RowsAffected(), nil
}
