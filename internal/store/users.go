package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const userColumns = `id, username, role, enabled, created_at, updated_at`

func scanUser(row Scanner) (model.User, error) {
	var u model.User
	if err := row.Scan(&u.ID, &u.Username, &u.Role, &u.Enabled, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return u, mapErr(err)
	}
	return u, nil
}

// EnsureUser creates the bootstrap admin or updates its role/hash.
func (s *Store) EnsureUser(ctx context.Context, username, role, passwordHash string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO users (username, password_hash, role, enabled)
		VALUES ($1,$2,$3,true)
		ON CONFLICT (username) DO UPDATE
		SET password_hash = EXCLUDED.password_hash, role = EXCLUDED.role, enabled = true`,
		username, passwordHash, role)
	return mapErr(err)
}

// AuthenticateUser checks a users row and returns the user on success.
func (s *Store) AuthenticateUser(ctx context.Context, username, password string) (*model.User, error) {
	var u model.User
	var hash string
	err := s.pool.QueryRow(ctx, `SELECT id, username, role, enabled, password_hash, created_at, updated_at
		FROM users WHERE username=$1`, username).
		Scan(&u.ID, &u.Username, &u.Role, &u.Enabled, &hash, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		return nil, mapErr(err)
	}
	if !u.Enabled || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return nil, errors.New("invalid credentials")
	}
	return &u, nil
}

// ListUsers returns all users for the admin page.
func (s *Store) ListUsers(ctx context.Context) ([]model.User, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+userColumns+` FROM users ORDER BY username`)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, mapErr(rows.Err())
}

// CreateUser creates a role user with a bcrypt hash.
func (s *Store) CreateUser(ctx context.Context, username, role, passwordHash string) (*model.User, error) {
	row := s.pool.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, enabled)
		VALUES ($1,$2,$3,true) RETURNING `+userColumns, username, passwordHash, role)
	u, err := scanUser(row)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// UserUpdate is a partial user update.
type UserUpdate struct {
	Role     *string
	Enabled  *bool
	Password string // empty = unchanged
}

// UpdateUser updates role/enabled/password.
func (s *Store) UpdateUser(ctx context.Context, id uuid.UUID, u UserUpdate) (*model.User, error) {
	var hash any
	if u.Password != "" {
		h, err := bcrypt.GenerateFromPassword([]byte(u.Password), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		hash = string(h)
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE users SET
			role = COALESCE($2, role),
			enabled = COALESCE($3, enabled),
			password_hash = COALESCE($4, password_hash)
		WHERE id=$1 RETURNING `+userColumns, id, u.Role, u.Enabled, hash)
	user, err := scanUser(row)
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// DeleteUser removes a user (admin only; the bootstrap admin can be recreated).
func (s *Store) DeleteUser(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, id)
	if err != nil {
		return mapErr(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// HashPassword is a helper for user creation.
func HashPassword(password string) (string, error) {
	if len(password) < 8 {
		return "", fmt.Errorf("password must be at least 8 characters")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(h), err
}

// CountEnabledAdmins protects against removing the last admin.
func (s *Store) CountEnabledAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE role='admin' AND enabled=true`).Scan(&n)
	return n, mapErr(err)
}

// GetUser loads one user.
func (s *Store) GetUser(ctx context.Context, id uuid.UUID) (*model.User, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id=$1`, id)
	u, err := scanUser(row)
	if err != nil {
		return nil, err
	}
	return &u, nil
}
