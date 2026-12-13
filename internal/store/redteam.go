package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const redTeamColumns = `id, engagement_id, name, objective, adversary_profile,
	rules_of_engagement, authorization_ref, phases, status, created_by, created_at, updated_at`

func scanRedTeam(row Scanner) (model.RedTeamActivity, error) {
	var a model.RedTeamActivity
	var phases []byte
	if err := row.Scan(&a.ID, &a.EngagementID, &a.Name, &a.Objective, &a.AdversaryProfile,
		&a.RulesOfEngagement, &a.AuthorizationRef, &phases, &a.Status, &a.CreatedBy,
		&a.CreatedAt, &a.UpdatedAt); err != nil {
		return a, mapErr(err)
	}
	a.Phases = jsonArrayOrEmpty(phases)
	return a, nil
}

type CreateRedTeamParams struct {
	EngagementID      uuid.UUID
	Name              string
	Objective         string
	AdversaryProfile  string
	RulesOfEngagement string
	AuthorizationRef  string
	Phases            json.RawMessage
	Status            string
	CreatedBy         string
}

func (s *Store) CreateRedTeamActivity(ctx context.Context, p CreateRedTeamParams) (*model.RedTeamActivity, error) {
	if len(p.Phases) == 0 {
		p.Phases = json.RawMessage("[]")
	}
	if p.Status == "" {
		p.Status = "draft"
	}
	row := s.pool.QueryRow(ctx, `INSERT INTO red_team_activities
		(engagement_id,name,objective,adversary_profile,rules_of_engagement,authorization_ref,phases,status,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING `+redTeamColumns,
		p.EngagementID, p.Name, p.Objective, p.AdversaryProfile, p.RulesOfEngagement,
		p.AuthorizationRef, []byte(p.Phases), p.Status, p.CreatedBy)
	a, err := scanRedTeam(row)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) ListRedTeamActivities(ctx context.Context, engagementID uuid.UUID, limit, offset int) ([]model.RedTeamActivity, int64, error) {
	limit, offset = clampPagination(limit, offset)
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM red_team_activities WHERE engagement_id=$1`, engagementID).Scan(&total); err != nil {
		return nil, 0, mapErr(err)
	}
	rows, err := s.pool.Query(ctx, `SELECT `+redTeamColumns+`
		FROM red_team_activities WHERE engagement_id=$1
		ORDER BY created_at DESC LIMIT $2 OFFSET $3`, engagementID, limit, offset)
	if err != nil {
		return nil, 0, mapErr(err)
	}
	defer rows.Close()
	out := []model.RedTeamActivity{}
	for rows.Next() {
		a, err := scanRedTeam(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, a)
	}
	return out, total, mapErr(rows.Err())
}

func (s *Store) GetRedTeamActivity(ctx context.Context, id uuid.UUID) (*model.RedTeamActivity, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+redTeamColumns+` FROM red_team_activities WHERE id=$1`, id)
	a, err := scanRedTeam(row)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

type RedTeamUpdate struct {
	Name              *string
	Objective         *string
	AdversaryProfile  *string
	RulesOfEngagement *string
	AuthorizationRef  *string
	Phases            *json.RawMessage
	Status            *string
}

func (s *Store) UpdateRedTeamActivity(ctx context.Context, id uuid.UUID, u RedTeamUpdate) (*model.RedTeamActivity, error) {
	var phases []byte
	if u.Phases != nil {
		phases = []byte(*u.Phases)
	}
	row := s.pool.QueryRow(ctx, `UPDATE red_team_activities SET
		name=COALESCE($2,name), objective=COALESCE($3,objective),
		adversary_profile=COALESCE($4,adversary_profile),
		rules_of_engagement=COALESCE($5,rules_of_engagement),
		authorization_ref=COALESCE($6,authorization_ref),
		phases=COALESCE($7,phases), status=COALESCE($8,status)
		WHERE id=$1 RETURNING `+redTeamColumns,
		id, u.Name, u.Objective, u.AdversaryProfile, u.RulesOfEngagement,
		u.AuthorizationRef, phases, u.Status)
	a, err := scanRedTeam(row)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) DeleteRedTeamActivity(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM red_team_activities WHERE id=$1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
