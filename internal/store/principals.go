package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const principalColumns = `id, engagement_id, name, role_label, auth_method, login_macro, static_headers_encrypted, token_storage_key, username_encrypted, password_encrypted, totp_secret_encrypted, login_url, login_strategy, success_selector, success_url_contains, failure_selector, auto_login, username_field, password_field, token_json_path, session_ttl_seconds, created_at`

func scanPrincipal(row Scanner) (model.Principal, error) {
	var p model.Principal
	var macro []byte
	var tokenStorageKey *string
	if err := row.Scan(&p.ID, &p.EngagementID, &p.Name, &p.RoleLabel, &p.AuthMethod, &macro, &p.StaticHeadersEncrypted, &tokenStorageKey, &p.UsernameEncrypted, &p.PasswordEncrypted, &p.TOTPSecretEncrypted, &p.LoginURL, &p.LoginStrategy, &p.SuccessSelector, &p.SuccessURLContains, &p.FailureSelector, &p.AutoLogin, &p.UsernameField, &p.PasswordField, &p.TokenJSONPath, &p.SessionTTLSeconds, &p.CreatedAt); err != nil {
		return p, mapErr(err)
	}
	if tokenStorageKey != nil {
		p.TokenStorageKey = *tokenStorageKey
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
	EngagementID                                                                  uuid.UUID
	Name, RoleLabel, AuthMethod                                                   string
	LoginMacro                                                                    json.RawMessage
	StaticHeadersEncrypted                                                        []byte
	TokenStorageKey                                                               string
	UsernameEncrypted, PasswordEncrypted, TOTPSecretEncrypted                     []byte
	LoginURL, LoginStrategy, SuccessSelector, SuccessURLContains, FailureSelector string
	AutoLogin                                                                     bool
	UsernameField, PasswordField, TokenJSONPath                                   string
	SessionTTLSeconds                                                             int
}

func (s *Store) CreatePrincipal(ctx context.Context, p CreatePrincipalParams) (*model.Principal, error) {
	if len(p.LoginMacro) == 0 {
		p.LoginMacro = json.RawMessage("[]")
	}
	row := s.pool.QueryRow(ctx, `INSERT INTO principals (engagement_id,name,role_label,auth_method,login_macro,static_headers_encrypted,token_storage_key,username_encrypted,password_encrypted,totp_secret_encrypted,login_url,login_strategy,success_selector,success_url_contains,failure_selector,auto_login,username_field,password_field,token_json_path,session_ttl_seconds) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20) RETURNING `+principalColumns, p.EngagementID, p.Name, p.RoleLabel, p.AuthMethod, []byte(p.LoginMacro), p.StaticHeadersEncrypted, p.TokenStorageKey, p.UsernameEncrypted, p.PasswordEncrypted, p.TOTPSecretEncrypted, p.LoginURL, p.LoginStrategy, p.SuccessSelector, p.SuccessURLContains, p.FailureSelector, p.AutoLogin, p.UsernameField, p.PasswordField, p.TokenJSONPath, p.SessionTTLSeconds)
	x, err := scanPrincipal(row)
	if err != nil {
		return nil, err
	}
	return &x, nil
}

type PrincipalUpdate struct {
	Name, RoleLabel, AuthMethod                                                   *string
	LoginMacro                                                                    *json.RawMessage
	StaticHeadersEncrypted                                                        []byte
	TokenStorageKey                                                               *string
	UsernameEncrypted, PasswordEncrypted, TOTPSecretEncrypted                     []byte
	LoginURL, LoginStrategy, SuccessSelector, SuccessURLContains, FailureSelector *string
	AutoLogin                                                                     *bool
	UsernameField, PasswordField, TokenJSONPath                                   *string
	SessionTTLSeconds                                                             *int
}

func (s *Store) UpdatePrincipal(ctx context.Context, id uuid.UUID, u PrincipalUpdate) (*model.Principal, error) {
	var macro []byte
	if u.LoginMacro != nil {
		macro = []byte(*u.LoginMacro)
	}
	row := s.pool.QueryRow(ctx, `UPDATE principals SET name=COALESCE($2,name),role_label=COALESCE($3,role_label),auth_method=COALESCE($4,auth_method),login_macro=COALESCE($5,login_macro),static_headers_encrypted=COALESCE($6,static_headers_encrypted),token_storage_key=COALESCE($7,token_storage_key),username_encrypted=COALESCE($8,username_encrypted),password_encrypted=COALESCE($9,password_encrypted),totp_secret_encrypted=COALESCE($10,totp_secret_encrypted),login_url=COALESCE($11,login_url),login_strategy=COALESCE($12,login_strategy),success_selector=COALESCE($13,success_selector),success_url_contains=COALESCE($14,success_url_contains),failure_selector=COALESCE($15,failure_selector),auto_login=COALESCE($16,auto_login),username_field=COALESCE($17,username_field),password_field=COALESCE($18,password_field),token_json_path=COALESCE($19,token_json_path),session_ttl_seconds=COALESCE($20,session_ttl_seconds) WHERE id=$1 RETURNING `+principalColumns, id, u.Name, u.RoleLabel, u.AuthMethod, macro, u.StaticHeadersEncrypted, u.TokenStorageKey, u.UsernameEncrypted, u.PasswordEncrypted, u.TOTPSecretEncrypted, u.LoginURL, u.LoginStrategy, u.SuccessSelector, u.SuccessURLContains, u.FailureSelector, u.AutoLogin, u.UsernameField, u.PasswordField, u.TokenJSONPath, u.SessionTTLSeconds)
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
	return s.SavePrincipalSessionFull(ctx, principalID, encrypted, expires, "active", 1)
}
func (s *Store) SavePrincipalSessionFull(ctx context.Context, principalID uuid.UUID, encrypted []byte, expires *time.Time, status string, loginCount int) (*model.PrincipalSession, error) {
	if status == "" {
		status = "active"
	}
	row := s.pool.QueryRow(ctx, `INSERT INTO principal_sessions (principal_id,session_state_encrypted,expires_at,status,last_used_at,login_count) VALUES ($1,$2,$3,$4,now(),$5) RETURNING id,principal_id,captured_at,expires_at,status,last_used_at,login_count`, principalID, encrypted, expires, status, loginCount)
	var ps model.PrincipalSession
	if err := row.Scan(&ps.ID, &ps.PrincipalID, &ps.CapturedAt, &ps.ExpiresAt, &ps.Status, &ps.LastUsedAt, &ps.LoginCount); err != nil {
		return nil, mapErr(err)
	}
	return &ps, nil
}
func (s *Store) RefreshPrincipalSession(ctx context.Context, principalID uuid.UUID, encrypted []byte, expires *time.Time) (*model.PrincipalSession, error) {
	row := s.pool.QueryRow(ctx, `UPDATE principal_sessions SET session_state_encrypted=$2,expires_at=$3,status='active',last_used_at=now() WHERE id=(SELECT id FROM principal_sessions WHERE principal_id=$1 ORDER BY captured_at DESC LIMIT 1) RETURNING id,principal_id,captured_at,expires_at,status,last_used_at,login_count`, principalID, encrypted, expires)
	var ps model.PrincipalSession
	if err := row.Scan(&ps.ID, &ps.PrincipalID, &ps.CapturedAt, &ps.ExpiresAt, &ps.Status, &ps.LastUsedAt, &ps.LoginCount); err != nil {
		return nil, mapErr(err)
	}
	return &ps, nil
}

func (s *Store) LatestPrincipalSession(ctx context.Context, principalID uuid.UUID) (*model.PrincipalSession, []byte, error) {
	row := s.pool.QueryRow(ctx, `SELECT id,principal_id,session_state_encrypted,captured_at,expires_at,status,last_used_at,login_count FROM principal_sessions WHERE principal_id=$1 ORDER BY captured_at DESC LIMIT 1`, principalID)
	var ps model.PrincipalSession
	var enc []byte
	if err := row.Scan(&ps.ID, &ps.PrincipalID, &enc, &ps.CapturedAt, &ps.ExpiresAt, &ps.Status, &ps.LastUsedAt, &ps.LoginCount); err != nil {
		return nil, nil, mapErr(err)
	}
	return &ps, enc, nil
}
func (s *Store) InsertLoginEvent(ctx context.Context, principalID uuid.UUID, taskID *uuid.UUID, strategy, result, reason string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO principal_login_events (principal_id,task_id,strategy,result,reason) VALUES ($1,$2,$3,$4,$5)`, principalID, taskID, strategy, result, reason)
	return mapErr(err)
}
func (s *Store) ListLoginEvents(ctx context.Context, principalID uuid.UUID, limit int) ([]model.PrincipalLoginEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `SELECT id,principal_id,task_id,strategy,result,reason,created_at FROM principal_login_events WHERE principal_id=$1 ORDER BY created_at DESC, id DESC LIMIT $2`, principalID, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := make([]model.PrincipalLoginEvent, 0, limit)
	for rows.Next() {
		var e model.PrincipalLoginEvent
		if err := rows.Scan(&e.ID, &e.PrincipalID, &e.TaskID, &e.Strategy, &e.Result, &e.Reason, &e.CreatedAt); err != nil {
			return nil, mapErr(err)
		}
		out = append(out, e)
	}
	return out, mapErr(rows.Err())
}

func (s *Store) CountRecentLoginEvents(ctx context.Context, principalID uuid.UUID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM principal_login_events WHERE principal_id=$1 AND result IN ('failed','blocked') AND created_at > now()-interval '5 minutes'`, principalID).Scan(&n)
	return n, mapErr(err)
}
