package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

func scanEngagement(row Scanner) (model.Engagement, error) {
	var e model.Engagement
	var scope []byte
	if err := row.Scan(&e.ID, &e.Name, &scope, &e.CoverageProfile, &e.CreatedAt, &e.UpdatedAt); err != nil {
		return e, mapErr(err)
	}
	e.ScopeRules = jsonOrEmpty(scope)
	return e, nil
}

// CreateEngagement inserts an engagement.
func (s *Store) CreateEngagement(ctx context.Context, name string, scope json.RawMessage, profile string) (*model.Engagement, error) {
	if profile == "" {
		profile = "standard"
	}
	row := s.pool.QueryRow(ctx, `
		INSERT INTO engagements (name, scope_rules, coverage_profile)
		VALUES ($1, $2, $3)
		RETURNING id, name, scope_rules, coverage_profile, created_at, updated_at`, name, []byte(scope), profile)
	e, err := scanEngagement(row)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// GetEngagement loads one engagement.
func (s *Store) GetEngagement(ctx context.Context, id uuid.UUID) (*model.Engagement, error) {
	return retryValue(ctx, func(ctx context.Context) (*model.Engagement, error) {
		row := s.pool.QueryRow(ctx, `
		SELECT id, name, scope_rules, coverage_profile, created_at, updated_at
		FROM engagements WHERE id = $1`, id)
		e, err := scanEngagement(row)
		if err != nil {
			return nil, err
		}
		return &e, nil
	})
}

// ListEngagements returns a page of engagements and the total count.
func (s *Store) ListEngagements(ctx context.Context, limit, offset int) ([]model.Engagement, int64, error) {
	limit, offset = clampPagination(limit, offset)
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM engagements`).Scan(&total); err != nil {
		return nil, 0, mapErr(err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, scope_rules, coverage_profile, created_at, updated_at
		FROM engagements ORDER BY created_at DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, mapErr(err)
	}
	defer rows.Close()
	out := []model.Engagement{}
	for rows.Next() {
		e, err := scanEngagement(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, e)
	}
	return out, total, mapErr(rows.Err())
}

// UpdateEngagement applies a partial update.
func (s *Store) UpdateEngagement(ctx context.Context, id uuid.UUID, name *string, scope *json.RawMessage, profile *string) (*model.Engagement, error) {
	var scopeBytes []byte
	if scope != nil {
		scopeBytes = []byte(*scope)
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE engagements
		SET name = COALESCE($2, name), scope_rules = COALESCE($3, scope_rules),
		    coverage_profile = COALESCE($4, coverage_profile)
		WHERE id = $1
		RETURNING id, name, scope_rules, coverage_profile, created_at, updated_at`, id, name, scopeBytes, profile)
	e, err := scanEngagement(row)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// DeleteEngagement removes an engagement and everything cascading from it.
func (s *Store) DeleteEngagement(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM engagements WHERE id = $1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
