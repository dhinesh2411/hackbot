// Package auth implements the single shared login and its JWT tokens.
package auth

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const issuer = "hackbot"

// Claims are the JWT claims Hackbot issues.
type Claims struct {
	User string `json:"usr"`
	Role string `json:"role,omitempty"`
	jwt.RegisteredClaims
}

// Manager validates credentials and signs/verifies tokens.
type Manager struct {
	secret       []byte
	username     string
	passwordHash []byte
	dummyHash    []byte
	ttl          time.Duration
}

// New builds a Manager. If passwordHash is empty, password is hashed with
// bcrypt at boot so both paths behave identically at login time.
func New(secret []byte, username, password, passwordHash string, ttl time.Duration) (*Manager, error) {
	if len(secret) < 32 {
		return nil, errors.New("auth: JWT secret must be at least 32 bytes")
	}
	if ttl <= 0 {
		return nil, errors.New("auth: TTL must be positive")
	}
	var hash []byte
	if passwordHash != "" {
		if _, err := bcrypt.Cost([]byte(passwordHash)); err != nil {
			return nil, fmt.Errorf("auth: invalid bcrypt hash: %w", err)
		}
		hash = []byte(passwordHash)
	} else {
		if password == "" {
			return nil, errors.New("auth: password or bcrypt hash required")
		}
		h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		hash = h
	}
	dummy, err := bcrypt.GenerateFromPassword([]byte("hackbot-timing-equalizer"), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return &Manager{
		secret:       secret,
		username:     username,
		passwordHash: hash,
		dummyHash:    dummy,
		ttl:          ttl,
	}, nil
}

// TTL is the access-token lifetime.
func (m *Manager) TTL() time.Duration { return m.ttl }

// Authenticate performs a constant-time username check and always runs bcrypt,
// so unknown-user and wrong-password requests have similar timing.
func (m *Manager) Authenticate(username, password string) bool {
	userOK := subtle.ConstantTimeCompare([]byte(username), []byte(m.username)) == 1
	hash := m.passwordHash
	if !userOK {
		hash = m.dummyHash
	}
	passOK := bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil
	return userOK && passOK
}

// Issue signs an admin token using the configured TTL (legacy callers/tests).
func (m *Manager) Issue(user string) (string, time.Time, error) {
	return m.IssueWithRole(user, "admin", m.ttl)
}

// IssueWithRole signs a token with the operator's role.
func (m *Manager) IssueWithRole(user, role string, ttl time.Duration) (string, time.Time, error) {
	now := time.Now()
	exp := now.Add(ttl)
	claims := &Claims{
		User: user,
		Role: role,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Subject:   user,
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now.Add(-30 * time.Second)),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, err
	}
	return signed, exp, nil
}

// PasswordHash exposes the configured bootstrap password hash for the admin
// user row. The caller must not return it.
func (m *Manager) PasswordHash() []byte {
	out := make([]byte, len(m.passwordHash))
	copy(out, m.passwordHash)
	return out
}

// IssueWithTTL signs an admin service token with an explicit lifetime.
func (m *Manager) IssueWithTTL(user string, ttl time.Duration) (string, time.Time, error) {
	return m.IssueWithRole(user, "admin", ttl)
}

// Parse verifies a token and returns its claims.
func (m *Manager) Parse(token string) (*Claims, error) {
	claims := &Claims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		return m.secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(30*time.Second))
	if err != nil {
		return nil, err
	}
	if !parsed.Valid {
		return nil, errors.New("auth: invalid token")
	}
	return claims, nil
}
