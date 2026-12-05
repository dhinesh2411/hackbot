package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const skillColumns = `id, name, description, source, content, files, created_at, updated_at`

func scanSkill(row Scanner) (model.Skill, error) {
	var s model.Skill
	var files []byte
	if err := row.Scan(&s.ID, &s.Name, &s.Description, &s.Source, &s.Content, &files, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return s, mapErr(err)
	}
	s.Files = jsonArrayOrEmpty(files)
	return s, nil
}

// ListSkills returns all registered skills.
func (s *Store) ListSkills(ctx context.Context) ([]model.Skill, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+skillColumns+` FROM skills ORDER BY source, name`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.Skill{}
	for rows.Next() {
		it, err := scanSkill(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, mapErr(rows.Err())
}

// GetSkill loads one skill.
func (s *Store) GetSkill(ctx context.Context, id uuid.UUID) (*model.Skill, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+skillColumns+` FROM skills WHERE id=$1`, id)
	it, err := scanSkill(row)
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// CreateSkillParams is a skill create/import payload.
type CreateSkillParams struct {
	Name        string
	Description string
	Source      string
	Content     string
	Files       json.RawMessage
}

// CreateSkill inserts a skill.
func (s *Store) CreateSkill(ctx context.Context, p CreateSkillParams) (*model.Skill, error) {
	if len(p.Files) == 0 {
		p.Files = json.RawMessage("[]")
	}
	row := s.pool.QueryRow(ctx, `INSERT INTO skills (name, description, source, content, files)
		VALUES ($1,$2,$3,$4,$5) RETURNING `+skillColumns,
		p.Name, p.Description, p.Source, p.Content, []byte(p.Files))
	it, err := scanSkill(row)
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// SkillUpdate is a partial skill update.
type SkillUpdate struct {
	Name        *string
	Description *string
	Source      *string
	Content     *string
	Files       *json.RawMessage
}

// UpdateSkill updates a skill.
func (s *Store) UpdateSkill(ctx context.Context, id uuid.UUID, u SkillUpdate) (*model.Skill, error) {
	var files []byte
	if u.Files != nil {
		files = []byte(*u.Files)
	}
	row := s.pool.QueryRow(ctx, `UPDATE skills SET
		name=COALESCE($2,name), description=COALESCE($3,description), source=COALESCE($4,source),
		content=COALESCE($5,content), files=COALESCE($6,files)
		WHERE id=$1 RETURNING `+skillColumns,
		id, u.Name, u.Description, u.Source, u.Content, files)
	it, err := scanSkill(row)
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// DeleteSkill removes a skill.
func (s *Store) DeleteSkill(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM skills WHERE id=$1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SkillsForTaskRole returns the skills attached to a task role.
func (s *Store) SkillsForTaskRole(ctx context.Context, taskID uuid.UUID, role string) ([]model.Skill, error) {
	rows, err := s.pool.Query(ctx, `SELECT s.id, s.name, s.description, s.source, s.content, s.files, s.created_at, s.updated_at
		FROM skills s JOIN task_role_skills t ON t.skill_id=s.id
		WHERE t.task_id=$1 AND t.role=$2 ORDER BY s.name`, taskID, role)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.Skill{}
	for rows.Next() {
		it, err := scanSkill(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, mapErr(rows.Err())
}

// SetTaskRoleSkills replaces the skill set for a task role.
func (s *Store) SetTaskRoleSkills(ctx context.Context, taskID uuid.UUID, role string, skillIDs []uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return mapErr(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM task_role_skills WHERE task_id=$1 AND role=$2`, taskID, role); err != nil {
		return mapErr(err)
	}
	for _, sid := range skillIDs {
		if _, err := tx.Exec(ctx, `INSERT INTO task_role_skills (task_id, role, skill_id) VALUES ($1,$2,$3)`, taskID, role, sid); err != nil {
			return mapErr(err)
		}
	}
	return mapErr(tx.Commit(ctx))
}
