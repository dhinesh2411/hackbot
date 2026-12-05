package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const profileColumns = `id, name, format, base_url, model, api_key_last4,
	(api_key_encrypted IS NOT NULL) AS has_api_key, extra_headers, enabled, created_at, updated_at`

func scanProfile(row Scanner) (model.LLMProfile, error) {
	var p model.LLMProfile
	var headers []byte
	if err := row.Scan(&p.ID, &p.Name, &p.Format, &p.BaseURL, &p.Model, &p.APIKeyLast4,
		&p.HasAPIKey, &headers, &p.Enabled, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return p, mapErr(err)
	}
	p.ExtraHeaders = jsonOrEmpty(headers)
	return p, nil
}

// CreateProfile inserts an LLM profile (API key already encrypted).
func (s *Store) CreateProfile(ctx context.Context, p model.LLMProfile, encryptedKey []byte) (*model.LLMProfile, error) {
	if len(p.ExtraHeaders) == 0 {
		p.ExtraHeaders = json.RawMessage("{}")
	}
	row := s.pool.QueryRow(ctx, `
		INSERT INTO llm_profiles (name, format, base_url, model, api_key_encrypted, api_key_last4, extra_headers, enabled)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING `+profileColumns,
		p.Name, p.Format, p.BaseURL, p.Model, encryptedKey, p.APIKeyLast4, []byte(p.ExtraHeaders), p.Enabled)
	out, err := scanProfile(row)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListProfiles returns all profiles (never decrypting keys).
func (s *Store) ListProfiles(ctx context.Context) ([]model.LLMProfile, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+profileColumns+` FROM llm_profiles ORDER BY name`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.LLMProfile{}
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, mapErr(rows.Err())
}

// GetProfile loads one profile.
func (s *Store) GetProfile(ctx context.Context, id uuid.UUID) (*model.LLMProfile, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+profileColumns+` FROM llm_profiles WHERE id = $1`, id)
	p, err := scanProfile(row)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// ProfileUpdate is a partial update. Nil fields are left unchanged.
type ProfileUpdate struct {
	Name            *string
	Format          *string
	BaseURL         *string
	Model           *string
	APIKeyEncrypted []byte // nil = keep, empty non-nil = clear
	APIKeyLast4     *string
	ExtraHeaders    *json.RawMessage
	Enabled         *bool
	ClearAPIKey     bool
}

// UpdateProfile applies a partial update.
func (s *Store) UpdateProfile(ctx context.Context, id uuid.UUID, u ProfileUpdate) (*model.LLMProfile, error) {
	var headers []byte
	if u.ExtraHeaders != nil {
		headers = []byte(*u.ExtraHeaders)
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE llm_profiles SET
			name = COALESCE($2, name),
			format = COALESCE($3, format),
			base_url = COALESCE($4, base_url),
			model = COALESCE($5, model),
			api_key_encrypted = CASE WHEN $6 THEN NULL ELSE COALESCE($7, api_key_encrypted) END,
			api_key_last4 = CASE WHEN $6 THEN '' ELSE COALESCE($8, api_key_last4) END,
			extra_headers = COALESCE($9, extra_headers),
			enabled = COALESCE($10, enabled)
		WHERE id = $1
		RETURNING `+profileColumns,
		id, u.Name, u.Format, u.BaseURL, u.Model, u.ClearAPIKey, u.APIKeyEncrypted, u.APIKeyLast4, headers, u.Enabled)
	p, err := scanProfile(row)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// DeleteProfile removes a profile. Tasks referencing it get llm_profile_id=NULL.
func (s *Store) DeleteProfile(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM llm_profiles WHERE id = $1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// GetProfileSecret returns the encrypted key plus the fields needed to call the
// provider's /models endpoint. The caller decrypts.
func (s *Store) GetProfileSecret(ctx context.Context, id uuid.UUID) (encrypted []byte, format, baseURL, modelName string, err error) {
	err = s.pool.QueryRow(ctx,
		`SELECT COALESCE(api_key_encrypted, ''::bytea), format, base_url, model FROM llm_profiles WHERE id = $1`, id).
		Scan(&encrypted, &format, &baseURL, &modelName)
	if err != nil {
		return nil, "", "", "", mapErr(err)
	}
	return encrypted, format, baseURL, modelName, nil
}
