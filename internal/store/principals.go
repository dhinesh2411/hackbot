package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const principalColumns = `id, engagement_id, name, role_label, auth_method, login_macro, created_at`

func scanPrincipal(row Scanner) (model.Principal, error) {
	var p model.Principal
	var macro []byte
	if err := row.Scan(&p.ID, &p.EngagementID, &p.Name, &p.RoleLabel, &p.AuthMethod, &macro, &p.CreatedAt); err != nil {
		return p, mapErr(err)
	}
	p.LoginMacro = jsonArrayOrEmpty(macro)
	return p, nil
}

func (s *Store) ListPrincipals(ctx context.Context, engagementID uuid.UUID) ([]model.Principal, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+principalColumns+` FROM principals WHERE engagement_id=$1 ORDER BY name`, engagementID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.Principal{}
	for rows.Next() {
		p, err := scanPrincipal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, mapErr(rows.Err())
}

func (s *Store) GetPrincipal(ctx context.Context, id uuid.UUID) (*model.Principal, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+principalColumns+` FROM principals WHERE id=$1`, id)
	p, err := scanPrincipal(row)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

type CreatePrincipalParams struct {
	EngagementID                uuid.UUID
	Name, RoleLabel, AuthMethod string
	LoginMacro                  json.RawMessage
}

func (s *Store) CreatePrincipal(ctx context.Context, p CreatePrincipalParams) (*model.Principal, error) {
	if len(p.LoginMacro) == 0 {
		p.LoginMacro = json.RawMessage("[]")
	}
	row := s.pool.QueryRow(ctx, `INSERT INTO principals (engagement_id,name,role_label,auth_method,login_macro) VALUES ($1,$2,$3,$4,$5) RETURNING `+principalColumns, p.EngagementID, p.Name, p.RoleLabel, p.AuthMethod, []byte(p.LoginMacro))
	x, err := scanPrincipal(row)
	if err != nil {
		return nil, err
	}
	return &x, nil
}

type PrincipalUpdate struct {
	Name, RoleLabel, AuthMethod *string
	LoginMacro                  *json.RawMessage
}

func (s *Store) UpdatePrincipal(ctx context.Context, id uuid.UUID, u PrincipalUpdate) (*model.Principal, error) {
	var macro []byte
	if u.LoginMacro != nil {
		macro = []byte(*u.LoginMacro)
	}
	row := s.pool.QueryRow(ctx, `UPDATE principals SET name=COALESCE($2,name),role_label=COALESCE($3,role_label),auth_method=COALESCE($4,auth_method),login_macro=COALESCE($5,login_macro) WHERE id=$1 RETURNING `+principalColumns, id, u.Name, u.RoleLabel, u.AuthMethod, macro)
	p, err := scanPrincipal(row)
	if err != nil {
		return nil, err
	}
	return &p, nil
}
func (s *Store) DeletePrincipal(ctx context.Context, id uuid.UUID) error {
	t, e := s.pool.Exec(ctx, `DELETE FROM principals WHERE id=$1`, id)
	if e != nil {
		return mapErr(e)
	}
	if t.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SavePrincipalSession(ctx context.Context, principalID uuid.UUID, encrypted []byte, expires *time.Time) (*model.PrincipalSession, error) {
	row := s.pool.QueryRow(ctx, `INSERT INTO principal_sessions (principal_id,session_state_encrypted,expires_at) VALUES ($1,$2,$3) RETURNING id,principal_id,captured_at,expires_at`, principalID, encrypted, expires)
	var ps model.PrincipalSession
	if err := row.Scan(&ps.ID, &ps.PrincipalID, &ps.CapturedAt, &ps.ExpiresAt); err != nil {
		return nil, mapErr(err)
	}
	return &ps, nil
}
func (s *Store) LatestPrincipalSession(ctx context.Context, principalID uuid.UUID) (*model.PrincipalSession, []byte, error) {
	row := s.pool.QueryRow(ctx, `SELECT id,principal_id,session_state_encrypted,captured_at,expires_at FROM principal_sessions WHERE principal_id=$1 ORDER BY captured_at DESC LIMIT 1`, principalID)
	var ps model.PrincipalSession
	var enc []byte
	if err := row.Scan(&ps.ID, &ps.PrincipalID, &enc, &ps.CapturedAt, &ps.ExpiresAt); err != nil {
		return nil, nil, mapErr(err)
	}
	return &ps, enc, nil
}
