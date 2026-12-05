package store

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

func scanAsset(row Scanner) (model.Asset, error) {
	var a model.Asset
	if err := row.Scan(&a.ID, &a.EngagementID, &a.Type, &a.Value, &a.ParentID, &a.DiscoveredBy, &a.CreatedAt); err != nil {
		return a, mapErr(err)
	}
	return a, nil
}

// CreateAsset inserts an asset. parent_id must belong to the same engagement.
func (s *Store) CreateAsset(ctx context.Context, a model.Asset) (*model.Asset, error) {
	if a.ParentID != nil {
		var exists bool
		if err := s.pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM assets WHERE id = $1 AND engagement_id = $2)`,
			*a.ParentID, a.EngagementID).Scan(&exists); err != nil {
			return nil, mapErr(err)
		}
		if !exists {
			return nil, fmt.Errorf("%w: parent asset does not belong to engagement", ErrInvalid)
		}
	}
	if a.DiscoveredBy == "" {
		a.DiscoveredBy = "manual"
	}
	row := s.pool.QueryRow(ctx, `
		INSERT INTO assets (engagement_id, type, value, parent_id, discovered_by)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, engagement_id, type, value, parent_id, discovered_by, created_at`,
		a.EngagementID, a.Type, a.Value, a.ParentID, a.DiscoveredBy)
	out, err := scanAsset(row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// AssetFilter selects a page of assets.
type AssetFilter struct {
	EngagementID uuid.UUID
	Type         string
	Query        string
	Coverage     string // "", "tested", "untested"
	Limit        int
	Offset       int
}

func (f AssetFilter) where() (string, []any) {
	where := []string{"a.engagement_id = $1"}
	args := []any{f.EngagementID}
	if f.Type != "" {
		args = append(args, f.Type)
		where = append(where, fmt.Sprintf("a.type = $%d", len(args)))
	}
	if f.Query != "" {
		args = append(args, "%"+f.Query+"%")
		where = append(where, fmt.Sprintf("a.value ILIKE $%d", len(args)))
	}
	switch f.Coverage {
	case "tested":
		where = append(where, "COALESCE(c.tested, false)")
	case "untested":
		where = append(where, "NOT COALESCE(c.tested, false)")
	}
	return joinWhere(where), args
}

// ListAssets returns assets joined with the coverage view.
func (s *Store) ListAssets(ctx context.Context, f AssetFilter) ([]model.AssetWithCoverage, int64, error) {
	limit, offset := clampPagination(f.Limit, f.Offset)
	whereSQL, args := f.where()

	var total int64
	countSQL := `SELECT count(*) FROM assets a LEFT JOIN asset_coverage c ON c.asset_id = a.id WHERE ` + whereSQL
	if err := s.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, mapErr(err)
	}

	listArgs := append(append([]any{}, args...), limit, offset)
	query := fmt.Sprintf(`
		SELECT a.id, a.engagement_id, a.type, a.value, a.parent_id, a.discovered_by, a.created_at,
		       COALESCE(c.tested, false), COALESCE(c.findings_count, 0), c.last_activity_at
		FROM assets a LEFT JOIN asset_coverage c ON c.asset_id = a.id
		WHERE %s
		ORDER BY a.created_at DESC, a.value
		LIMIT $%d OFFSET $%d`, whereSQL, len(args)+1, len(args)+2)

	rows, err := s.pool.Query(ctx, query, listArgs...)
	if err != nil {
		return nil, 0, mapErr(err)
	}
	defer rows.Close()
	out := []model.AssetWithCoverage{}
	for rows.Next() {
		var a model.AssetWithCoverage
		if err := rows.Scan(&a.ID, &a.EngagementID, &a.Type, &a.Value, &a.ParentID, &a.DiscoveredBy, &a.CreatedAt,
			&a.Tested, &a.FindingsCount, &a.LastActivityAt); err != nil {
			return nil, 0, mapErr(err)
		}
		out = append(out, a)
	}
	return out, total, mapErr(rows.Err())
}

// GetAsset loads one asset with coverage.
func (s *Store) GetAsset(ctx context.Context, id uuid.UUID) (*model.AssetWithCoverage, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT a.id, a.engagement_id, a.type, a.value, a.parent_id, a.discovered_by, a.created_at,
		       COALESCE(c.tested, false), COALESCE(c.findings_count, 0), c.last_activity_at
		FROM assets a LEFT JOIN asset_coverage c ON c.asset_id = a.id
		WHERE a.id = $1`, id)
	var a model.AssetWithCoverage
	if err := row.Scan(&a.ID, &a.EngagementID, &a.Type, &a.Value, &a.ParentID, &a.DiscoveredBy, &a.CreatedAt,
		&a.Tested, &a.FindingsCount, &a.LastActivityAt); err != nil {
		return nil, mapErr(err)
	}
	return &a, nil
}

// UpdateAsset applies a partial update.
func (s *Store) UpdateAsset(ctx context.Context, id uuid.UUID, value, discoveredBy *string) (*model.Asset, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE assets SET value = COALESCE($2, value), discovered_by = COALESCE($3, discovered_by)
		WHERE id = $1
		RETURNING id, engagement_id, type, value, parent_id, discovered_by, created_at`, id, value, discoveredBy)
	a, err := scanAsset(row)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// DeleteAsset removes an asset.
func (s *Store) DeleteAsset(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM assets WHERE id = $1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// AssetCoverageSummary returns total/tested asset counts for an engagement.
func (s *Store) AssetCoverageSummary(ctx context.Context, engagementID uuid.UUID) (total, tested int64, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE COALESCE(c.tested, false))
		FROM assets a LEFT JOIN asset_coverage c ON c.asset_id = a.id
		WHERE a.engagement_id = $1`, engagementID).Scan(&total, &tested)
	return total, tested, mapErr(err)
}

func joinWhere(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += " AND "
		}
		out += "(" + p + ")"
	}
	return out
}

// EnsureAsset inserts an asset or returns the existing row for the same
// (engagement, type, value). Used by the orchestrator for worker-discovered
// assets.
func (s *Store) EnsureAsset(ctx context.Context, a model.Asset) (*model.Asset, error) {
	if a.ParentID != nil {
		var exists bool
		if err := s.pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM assets WHERE id = $1 AND engagement_id = $2)`,
			*a.ParentID, a.EngagementID).Scan(&exists); err != nil {
			return nil, mapErr(err)
		}
		if !exists {
			return nil, fmt.Errorf("%w: parent asset does not belong to engagement", ErrInvalid)
		}
	}
	if a.DiscoveredBy == "" {
		a.DiscoveredBy = "agent"
	}
	row := s.pool.QueryRow(ctx, `
		INSERT INTO assets (engagement_id, type, value, parent_id, discovered_by)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (engagement_id, type, value)
		DO UPDATE SET value = EXCLUDED.value
		RETURNING id, engagement_id, type, value, parent_id, discovered_by, created_at`,
		a.EngagementID, a.Type, a.Value, a.ParentID, a.DiscoveredBy)
	out, err := scanAsset(row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListAllAssets returns every asset in an engagement (no pagination), for
// prompt context and asset-id validation in the orchestrator.
func (s *Store) ListAllAssets(ctx context.Context, engagementID uuid.UUID) ([]model.Asset, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, engagement_id, type, value, parent_id, discovered_by, created_at
		FROM assets WHERE engagement_id = $1 ORDER BY created_at`, engagementID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.Asset{}
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, mapErr(rows.Err())
}
