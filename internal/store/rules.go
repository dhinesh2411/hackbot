package store

import (
	"context"
	"encoding/json"
	"path"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const ruleColumns = `id, name, priority, match_type, pattern, pattern_jsonb, tool_pattern,
	effect, auto_decision, engagement_id, created_by, enabled, created_at`

func scanRule(row Scanner) (model.ApprovalRule, error) {
	var r model.ApprovalRule
	var patternJSON []byte
	if err := row.Scan(&r.ID, &r.Name, &r.Priority, &r.MatchType, &r.Pattern, &patternJSON,
		&r.ToolPattern, &r.Effect, &r.AutoDecision, &r.EngagementID, &r.CreatedBy,
		&r.Enabled, &r.CreatedAt); err != nil {
		return r, mapErr(err)
	}
	r.PatternJSON = jsonOrEmpty(patternJSON)
	return r, nil
}

// ListRulesForEngagement returns enabled global rules plus the engagement's own.
func (s *Store) ListRulesForEngagement(ctx context.Context, engagementID uuid.UUID) ([]model.ApprovalRule, error) {
	return retryValue(ctx, func(ctx context.Context) ([]model.ApprovalRule, error) {
		rows, err := s.pool.Query(ctx, `
		SELECT `+ruleColumns+` FROM approval_rules
		WHERE enabled AND (engagement_id IS NULL OR engagement_id = $1)
		ORDER BY priority ASC, created_at ASC`, engagementID)
		if err != nil {
			return nil, mapErr(err)
		}
		defer rows.Close()
		out := []model.ApprovalRule{}
		for rows.Next() {
			r, err := scanRule(rows)
			if err != nil {
				return nil, err
			}
			out = append(out, r)
		}
		return out, mapErr(rows.Err())
	})
}

// ListAllRules returns every rule, optionally scoped to an engagement.
func (s *Store) ListAllRules(ctx context.Context, engagementID *uuid.UUID) ([]model.ApprovalRule, error) {
	var (
		rowsRows interface {
			Next() bool
			Scan(dest ...any) error
			Close()
			Err() error
		}
		err error
	)
	if engagementID == nil {
		rowsRows, err = s.pool.Query(ctx, `SELECT `+ruleColumns+` FROM approval_rules ORDER BY priority, created_at`)
	} else {
		rowsRows, err = s.pool.Query(ctx, `
			SELECT `+ruleColumns+` FROM approval_rules
			WHERE engagement_id IS NULL OR engagement_id = $1
			ORDER BY priority, created_at`, *engagementID)
	}
	if err != nil {
		return nil, mapErr(err)
	}
	defer rowsRows.Close()
	out := []model.ApprovalRule{}
	for rowsRows.Next() {
		r, err := scanRule(rowsRows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, mapErr(rowsRows.Err())
}

// GetRule loads one rule.
func (s *Store) GetRule(ctx context.Context, id uuid.UUID) (*model.ApprovalRule, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+ruleColumns+` FROM approval_rules WHERE id = $1`, id)
	r, err := scanRule(row)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// CreateRule inserts an approval rule.
func (s *Store) CreateRule(ctx context.Context, r model.ApprovalRule) (*model.ApprovalRule, error) {
	if len(r.PatternJSON) == 0 {
		r.PatternJSON = json.RawMessage(`""`)
	}
	if r.CreatedBy == "" {
		r.CreatedBy = "system"
	}
	row := s.pool.QueryRow(ctx, `
		INSERT INTO approval_rules
			(name, priority, match_type, pattern, pattern_jsonb, tool_pattern, effect, auto_decision, engagement_id, created_by, enabled)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		RETURNING `+ruleColumns,
		r.Name, r.Priority, r.MatchType, r.Pattern, []byte(r.PatternJSON), r.ToolPattern,
		r.Effect, r.AutoDecision, r.EngagementID, r.CreatedBy, r.Enabled)
	out, err := scanRule(row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// RuleUpdate is a partial update.
type RuleUpdate struct {
	Name              *string
	Priority          *int
	MatchType         *string
	Pattern           *string
	PatternJSON       *json.RawMessage
	ToolPattern       *string
	Effect            *string
	AutoDecision      *string
	ClearAutoDecision bool
	EngagementID      *uuid.UUID
	ClearEngagement   bool
	Enabled           *bool
}

// UpdateRule applies a partial update.
func (s *Store) UpdateRule(ctx context.Context, id uuid.UUID, u RuleUpdate) (*model.ApprovalRule, error) {
	var patternJSON []byte
	if u.PatternJSON != nil {
		patternJSON = []byte(*u.PatternJSON)
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE approval_rules SET
			name = COALESCE($2, name),
			priority = COALESCE($3, priority),
			match_type = COALESCE($4, match_type),
			pattern = COALESCE($5, pattern),
			pattern_jsonb = COALESCE($6, pattern_jsonb),
			tool_pattern = COALESCE($7, tool_pattern),
			effect = COALESCE($8, effect),
			auto_decision = CASE WHEN $9 THEN NULL ELSE COALESCE($10, auto_decision) END,
			engagement_id = CASE WHEN $13 THEN NULL ELSE COALESCE($11, engagement_id) END,
			enabled = COALESCE($12, enabled)
		WHERE id = $1
		RETURNING `+ruleColumns,
		id, u.Name, u.Priority, u.MatchType, u.Pattern, patternJSON, u.ToolPattern,
		u.Effect, u.ClearAutoDecision, u.AutoDecision, u.EngagementID, u.Enabled, u.ClearEngagement)
	out, err := scanRule(row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteRule removes a rule.
func (s *Store) DeleteRule(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM approval_rules WHERE id = $1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// MatchGlob validates a tool_pattern glob (path.Match syntax).
func MatchGlob(pattern string) (bool, error) {
	return path.Match(pattern, "probe")
}
