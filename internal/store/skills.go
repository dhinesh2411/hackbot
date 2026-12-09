package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const skillColumns = `id, name, description, source, content, files, tags, category, license, version, content_chars, content_sha256, enabled, source_path, pack, created_at, updated_at`

const skillMetadataColumns = `id, name, description, source, tags, category, license, version, content_chars, enabled, source_path, pack, created_at, updated_at`

func scanSkillMetadata(row Scanner) (model.SkillMetadata, error) {
	var x model.SkillMetadata
	if err := row.Scan(&x.ID, &x.Name, &x.Description, &x.Source, &x.Tags, &x.Category, &x.License, &x.Version, &x.ContentChars, &x.Enabled, &x.SourcePath, &x.Pack, &x.CreatedAt, &x.UpdatedAt); err != nil {
		return x, mapErr(err)
	}
	return x, nil
}

// ListSkillsMetadata returns metadata only (never content/files), with the
// interactive filters and total count used by GET /api/skills.
func (s *Store) ListSkillsMetadata(ctx context.Context, limit, offset int, q, tag string, enabled *bool) ([]model.SkillMetadata, int64, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	where := []string{"1=1"}
	args := []any{}
	if q != "" {
		like := "%" + q + "%"
		args = append(args, like, like, q)
		where = append(where, fmt.Sprintf("(name ILIKE $%d OR description ILIKE $%d OR $%d = ANY(tags))", len(args)-2, len(args)-1, len(args)))
	}
	if tag != "" {
		args = append(args, tag)
		where = append(where, fmt.Sprintf("$%d = ANY(tags)", len(args)))
	}
	if enabled != nil {
		args = append(args, *enabled)
		where = append(where, fmt.Sprintf("enabled=$%d", len(args)))
	}
	var total int64
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM skills WHERE "+strings.Join(where, " AND "), args...).Scan(&total); err != nil {
		return nil, 0, mapErr(err)
	}
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf("SELECT %s FROM skills WHERE %s ORDER BY name LIMIT $%d OFFSET $%d", skillMetadataColumns, strings.Join(where, " AND "), len(args)+1, len(args)+2), listArgs...)
	if err != nil {
		return nil, 0, mapErr(err)
	}
	defer rows.Close()
	out := []model.SkillMetadata{}
	for rows.Next() {
		x, err := scanSkillMetadata(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, x)
	}
	return out, total, mapErr(rows.Err())
}

func scanSkill(row Scanner) (model.Skill, error) {
	var s model.Skill
	var files []byte
	if err := row.Scan(&s.ID, &s.Name, &s.Description, &s.Source, &s.Content, &files, &s.Tags, &s.Category, &s.License, &s.Version, &s.ContentChars, &s.ContentSHA, &s.Enabled, &s.SourcePath, &s.Pack, &s.CreatedAt, &s.UpdatedAt); err != nil {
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
	Enabled     *bool
}

// UpdateSkill updates a skill.
func (s *Store) UpdateSkill(ctx context.Context, id uuid.UUID, u SkillUpdate) (*model.Skill, error) {
	var files []byte
	if u.Files != nil {
		files = []byte(*u.Files)
	}
	row := s.pool.QueryRow(ctx, `UPDATE skills SET
		name=COALESCE($2,name), description=COALESCE($3,description), source=COALESCE($4,source),
		content=COALESCE($5,content), files=COALESCE($6,files), enabled=COALESCE($7,enabled)
		WHERE id=$1 RETURNING `+skillColumns,
		id, u.Name, u.Description, u.Source, u.Content, files, u.Enabled)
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
	rows, err := s.pool.Query(ctx, `SELECT `+skillColumns+`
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

type SkillImportParams struct {
	Name, Description, Source, Content, Category, License, Version, SourcePath, Pack string
	Tags                                                                             []string
	Files                                                                            json.RawMessage
	ContentChars                                                                     int
	ContentSHA                                                                       string
	Enabled                                                                          bool
}

func (s *Store) UpsertImportedSkill(ctx context.Context, p SkillImportParams) (*model.Skill, error) {
	if len(p.Files) == 0 {
		p.Files = json.RawMessage("[]")
	}
	if len(p.Tags) == 0 {
		p.Tags = []string{}
	}
	row := s.pool.QueryRow(ctx, `INSERT INTO skills (name,description,source,content,files,tags,category,license,version,content_chars,content_sha256,enabled,source_path,pack) VALUES ($1,$2,'imported',$3,$4,COALESCE($5::text[],'{}'::text[]),$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT (name) DO UPDATE SET description=EXCLUDED.description,content=EXCLUDED.content,files=EXCLUDED.files,tags=EXCLUDED.tags,category=EXCLUDED.category,license=EXCLUDED.license,version=EXCLUDED.version,content_chars=EXCLUDED.content_chars,content_sha256=EXCLUDED.content_sha256,enabled=EXCLUDED.enabled,source_path=EXCLUDED.source_path,pack=EXCLUDED.pack,updated_at=now() RETURNING `+skillColumns, p.Name, p.Description, p.Content, []byte(p.Files), p.Tags, p.Category, p.License, p.Version, p.ContentChars, p.ContentSHA, p.Enabled, p.SourcePath, p.Pack)
	x, e := scanSkill(row)
	if e != nil {
		return nil, e
	}
	return &x, nil
}

type SkillSearch struct {
	Q, Tag, Category string
	Enabled          *bool
	Limit, Offset    int
}

func (s *Store) SearchSkills(ctx context.Context, f SkillSearch) ([]model.Skill, int64, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	where := []string{"1=1"}
	args := []any{}
	if f.Q != "" {
		like := "%" + f.Q + "%"
		args = append(args, like, like, f.Q)
		where = append(where, fmt.Sprintf("(name ILIKE $%d OR description ILIKE $%d OR $%d = ANY(tags))", len(args)-2, len(args)-1, len(args)))
	}
	if f.Tag != "" {
		args = append(args, f.Tag)
		where = append(where, fmt.Sprintf("$%d = ANY(tags)", len(args)))
	}
	if f.Category != "" {
		args = append(args, f.Category)
		where = append(where, fmt.Sprintf("category=$%d", len(args)))
	}
	if f.Enabled != nil {
		args = append(args, *f.Enabled)
		where = append(where, fmt.Sprintf("enabled=$%d", len(args)))
	}
	var total int64
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM skills WHERE "+strings.Join(where, " AND "), args...).Scan(&total); err != nil {
		return nil, 0, mapErr(err)
	}
	listArgs := append(append([]any{}, args...), f.Limit, f.Offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf("SELECT id,name,description,source,'{}'::jsonb,tags,category,license,version,content_chars,content_sha256,enabled,source_path,pack,created_at,updated_at FROM skills WHERE %s ORDER BY name LIMIT $%d OFFSET $%d", strings.Join(where, " AND "), len(args)+1, len(args)+2), listArgs...)
	if err != nil {
		return nil, 0, mapErr(err)
	}
	defer rows.Close()
	out := []model.Skill{}
	for rows.Next() {
		var x model.Skill
		var files []byte
		if e := rows.Scan(&x.ID, &x.Name, &x.Description, &x.Source, &files, &x.Tags, &x.Category, &x.License, &x.Version, &x.ContentChars, &x.ContentSHA, &x.Enabled, &x.SourcePath, &x.Pack, &x.CreatedAt, &x.UpdatedAt); e != nil {
			return nil, 0, e
		}
		out = append(out, x)
	}
	return out, total, mapErr(rows.Err())
}

type ScoredSkill struct {
	SkillID uuid.UUID
	Reason  string
	Score   float64
}

func (s *Store) SetTaskRoleSkillsScored(ctx context.Context, taskID uuid.UUID, role string, items []ScoredSkill) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return mapErr(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM task_role_skills WHERE task_id=$1 AND role=$2`, taskID, role); err != nil {
		return mapErr(err)
	}
	for _, item := range items {
		if _, err := tx.Exec(ctx, `INSERT INTO task_role_skills (task_id, role, skill_id, reason, score) VALUES ($1,$2,$3,$4,$5)`, taskID, role, item.SkillID, item.Reason, item.Score); err != nil {
			return mapErr(err)
		}
	}
	return mapErr(tx.Commit(ctx))
}

// DefaultSkillPolicy is used when an engagement has not saved a policy.
func DefaultSkillPolicy(engagementID uuid.UUID) model.SkillPolicy {
	return model.SkillPolicy{
		EngagementID: engagementID, Mode: "manual",
		MaxWorker: 6, MaxPlanner: 2, MaxReporter: 2, MaxChars: 40000,
		Include: []string{}, Exclude: []string{},
	}
}

func (s *Store) GetSkillPolicy(ctx context.Context, engagementID uuid.UUID) (model.SkillPolicy, error) {
	row := s.pool.QueryRow(ctx, `SELECT id,engagement_id,mode,max_worker,max_planner,max_reporter,max_chars,include,exclude FROM skill_policies WHERE engagement_id=$1 ORDER BY id LIMIT 1`, engagementID)
	var p model.SkillPolicy
	if err := row.Scan(&p.ID, &p.EngagementID, &p.Mode, &p.MaxWorker, &p.MaxPlanner, &p.MaxReporter, &p.MaxChars, &p.Include, &p.Exclude); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, pgx.ErrNoRows) {
			return DefaultSkillPolicy(engagementID), nil
		}
		return model.SkillPolicy{}, mapErr(err)
	}
	if p.Include == nil {
		p.Include = []string{}
	}
	if p.Exclude == nil {
		p.Exclude = []string{}
	}
	return p, nil
}

func (s *Store) UpsertSkillPolicy(ctx context.Context, p model.SkillPolicy) (model.SkillPolicy, error) {
	row := s.pool.QueryRow(ctx, `UPDATE skill_policies SET mode=$2,max_worker=$3,max_planner=$4,max_reporter=$5,max_chars=$6,include=COALESCE($7::text[],'{}'::text[]),exclude=COALESCE($8::text[],'{}'::text[]) WHERE engagement_id=$1 RETURNING id,engagement_id,mode,max_worker,max_planner,max_reporter,max_chars,include,exclude`, p.EngagementID, p.Mode, p.MaxWorker, p.MaxPlanner, p.MaxReporter, p.MaxChars, p.Include, p.Exclude)
	var out model.SkillPolicy
	if err := row.Scan(&out.ID, &out.EngagementID, &out.Mode, &out.MaxWorker, &out.MaxPlanner, &out.MaxReporter, &out.MaxChars, &out.Include, &out.Exclude); err == nil {
		return out, nil
	} else if !errors.Is(err, ErrNotFound) && !errors.Is(err, pgx.ErrNoRows) {
		return model.SkillPolicy{}, mapErr(err)
	}
	row = s.pool.QueryRow(ctx, `INSERT INTO skill_policies (engagement_id,mode,max_worker,max_planner,max_reporter,max_chars,include,exclude) VALUES ($1,$2,$3,$4,$5,$6,COALESCE($7::text[],'{}'::text[]),COALESCE($8::text[],'{}'::text[])) RETURNING id,engagement_id,mode,max_worker,max_planner,max_reporter,max_chars,include,exclude`, p.EngagementID, p.Mode, p.MaxWorker, p.MaxPlanner, p.MaxReporter, p.MaxChars, p.Include, p.Exclude)
	if err := row.Scan(&out.ID, &out.EngagementID, &out.Mode, &out.MaxWorker, &out.MaxPlanner, &out.MaxReporter, &out.MaxChars, &out.Include, &out.Exclude); err != nil {
		return model.SkillPolicy{}, mapErr(err)
	}
	return out, nil
}

func (s *Store) CountTaskRoleSkills(ctx context.Context, taskID uuid.UUID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM task_role_skills WHERE task_id=$1`, taskID).Scan(&n)
	return n, mapErr(err)
}

func (s *Store) TaskHasAnySkills(ctx context.Context, taskID uuid.UUID) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM task_role_skills WHERE task_id=$1)`, taskID).Scan(&exists)
	return exists, mapErr(err)
}

// TaskRoleHasSkills reports whether a task role already has an explicit skill
// selection. Auto-selection fills only empty roles so a manual planner/worker
// attachment cannot suppress auto-selection for the other roles.
func (s *Store) TaskRoleHasSkills(ctx context.Context, taskID uuid.UUID, role string) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM task_role_skills WHERE task_id=$1 AND role=$2)`, taskID, role).Scan(&exists)
	return exists, mapErr(err)
}

// ListSkillsForSelection returns enabled skill metadata up to 5000 rows for
// auto-selection. It must not use the interactive 200-row search cap.
func (s *Store) ListSkillsForSelection(ctx context.Context, limit int) ([]model.Skill, error) {
	if limit <= 0 || limit > 5000 {
		limit = 5000
	}
	rows, err := s.pool.Query(ctx, `SELECT id,name,description,source,'{}'::jsonb,tags,category,license,version,content_chars,content_sha256,enabled,source_path,pack,created_at,updated_at FROM skills WHERE enabled=true ORDER BY name LIMIT $1`, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.Skill{}
	for rows.Next() {
		var x model.Skill
		var files []byte
		if err := rows.Scan(&x.ID, &x.Name, &x.Description, &x.Source, &files, &x.Tags, &x.Category, &x.License, &x.Version, &x.ContentChars, &x.ContentSHA, &x.Enabled, &x.SourcePath, &x.Pack, &x.CreatedAt, &x.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, mapErr(rows.Err())
}
