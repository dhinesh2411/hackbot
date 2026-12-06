package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const replayColumns = `id, task_id, evidence_id, finding_id, session_id, tool_call_id, status,
	result_evidence_id, target_principal_id, diff, error, created_at, finished_at`

func scanReplay(row Scanner) (model.Replay, error) {
	var r model.Replay
	if err := row.Scan(&r.ID, &r.TaskID, &r.EvidenceID, &r.FindingID, &r.SessionID, &r.ToolCallID,
		&r.Status, &r.ResultEvidenceID, &r.TargetPrincipalID, &r.Diff, &r.Error, &r.CreatedAt, &r.FinishedAt); err != nil {
		return r, mapErr(err)
	}
	return r, nil
}

// CreateReplay starts a replay record.
func (s *Store) CreateReplay(ctx context.Context, taskID, evidenceID uuid.UUID, findingID *uuid.UUID, targetPrincipal *uuid.UUID) (*model.Replay, error) {
	row := s.pool.QueryRow(ctx, `
		INSERT INTO replays (task_id, evidence_id, finding_id, status, target_principal_id)
		VALUES ($1,$2,$3,'running',$4)
		RETURNING `+replayColumns, taskID, evidenceID, findingID, targetPrincipal)
	r, err := scanReplay(row)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ReplayUpdate is a partial replay update.
type ReplayUpdate struct {
	Status           string
	SessionID        *uuid.UUID
	ToolCallID       *uuid.UUID
	ResultEvidenceID *uuid.UUID
	Diff             json.RawMessage
	Error            string
}

// UpdateReplay applies the replay progress.
func (s *Store) UpdateReplay(ctx context.Context, id uuid.UUID, u ReplayUpdate) (*model.Replay, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE replays SET
			status=$2,
			session_id=COALESCE($3,session_id),
			tool_call_id=COALESCE($4,tool_call_id),
			result_evidence_id=COALESCE($5,result_evidence_id),
			diff=COALESCE($6,diff),
			error=$7,
			finished_at=CASE WHEN $2 IN ('completed','denied','failed') THEN now() ELSE finished_at END
		WHERE id=$1
		RETURNING `+replayColumns, id, u.Status, u.SessionID, u.ToolCallID, u.ResultEvidenceID, []byte(u.Diff), u.Error)
	r, err := scanReplay(row)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// GetReplay loads one replay.
func (s *Store) GetReplay(ctx context.Context, id uuid.UUID) (*model.Replay, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+replayColumns+` FROM replays WHERE id=$1`, id)
	r, err := scanReplay(row)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// TaskForEvidence finds the task a piece of evidence belongs to (explicit
// evidence.task_id, then a tool call, then a finding).
func (s *Store) TaskForEvidence(ctx context.Context, evidenceID uuid.UUID) (*uuid.UUID, error) {
	var taskID uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT task_id FROM evidence WHERE id=$1 AND task_id IS NOT NULL`, evidenceID).Scan(&taskID)
	if err == nil {
		return &taskID, nil
	}
	err = s.pool.QueryRow(ctx, `
		SELECT ss.task_id FROM tool_calls tc JOIN sessions ss ON ss.id=tc.session_id
		WHERE tc.evidence_id=$1 LIMIT 1`, evidenceID).Scan(&taskID)
	if err == nil {
		return &taskID, nil
	}
	err = s.pool.QueryRow(ctx, `SELECT task_id FROM findings WHERE evidence_id=$1 LIMIT 1`, evidenceID).Scan(&taskID)
	if err == nil {
		return &taskID, nil
	}
	return nil, ErrNotFound
}

// FindingForEvidence returns the first finding linked to evidence.
func (s *Store) FindingForEvidence(ctx context.Context, evidenceID uuid.UUID) (*uuid.UUID, error) {
	var id uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM findings WHERE evidence_id=$1 LIMIT 1`, evidenceID).Scan(&id); err != nil {
		return nil, mapErr(err)
	}
	return &id, nil
}
