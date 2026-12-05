package store

import (
	"context"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const retestColumns = `id, finding_id, session_id, verdict, evidence_id, notes, status, created_at, finished_at`

func scanRetest(row Scanner) (model.FindingRetest, error) {
	var r model.FindingRetest
	if err := row.Scan(&r.ID, &r.FindingID, &r.SessionID, &r.Verdict, &r.EvidenceID,
		&r.Notes, &r.Status, &r.CreatedAt, &r.FinishedAt); err != nil {
		return r, mapErr(err)
	}
	return r, nil
}

// CreateRetest starts a retest record.
func (s *Store) CreateRetest(ctx context.Context, findingID uuid.UUID, sessionID *uuid.UUID) (*model.FindingRetest, error) {
	row := s.pool.QueryRow(ctx, `
		INSERT INTO finding_retests (finding_id, session_id, status)
		VALUES ($1,$2,'running')
		RETURNING `+retestColumns, findingID, sessionID)
	r, err := scanRetest(row)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// FinishRetest records the retester verdict (human still decides the finding status).
func (s *Store) FinishRetest(ctx context.Context, id uuid.UUID, verdict *string, evidenceID *uuid.UUID, notes, status string) (*model.FindingRetest, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE finding_retests
		SET verdict=$2, evidence_id=COALESCE($3,evidence_id), notes=$4, status=$5, finished_at=now()
		WHERE id=$1
		RETURNING `+retestColumns, id, verdict, evidenceID, notes, status)
	r, err := scanRetest(row)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// GetRetest loads one retest.
func (s *Store) GetRetest(ctx context.Context, id uuid.UUID) (*model.FindingRetest, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+retestColumns+` FROM finding_retests WHERE id=$1`, id)
	r, err := scanRetest(row)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ListRetests returns a finding's retests newest-first.
func (s *Store) ListRetests(ctx context.Context, findingID uuid.UUID) ([]model.FindingRetest, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+retestColumns+` FROM finding_retests
		WHERE finding_id=$1 ORDER BY created_at DESC`, findingID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.FindingRetest{}
	for rows.Next() {
		r, err := scanRetest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, mapErr(rows.Err())
}
