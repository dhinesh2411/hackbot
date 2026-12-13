// Package config loads Hackbot's environment configuration.
//
// Security posture: secrets are mandatory unless HACKBOT_DEV_MODE=true, in
// which case ephemeral values are generated and reported as warnings. A
// production boot never silently falls back to a well-known secret.
package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config is the fully resolved runtime configuration.
type Config struct {
	Addr             string
	DatabaseURL      string
	MigrateOnStart   bool
	AuthUsername     string
	AuthPassword     string
	AuthPasswordHash string
	JWTSecret        []byte
	JWTTTL           time.Duration
	EncryptionKey    []byte
	CORSOrigins      []string
	ApprovalTimeout  time.Duration
	DevMode          bool

	// Agent runner
	OpenCodeBin             string
	WorkDir                 string
	APIURL                  string
	OOBBaseURL              string
	H1DBPath                string
	SessionTimeout          time.Duration
	PlannerTimeout          time.Duration
	MaxPlannerRounds        int
	MaxTaskBudgetTokens     int64
	MaxTaskBudgetTurns      int
	DefaultTaskBudgetTokens int64
	DefaultTaskBudgetTurns  int
	MaxIntentsPerRound      int
	FindingThreshold        string
	OpenCodeEnvPassthrough  []string
	ServiceTokenTTL         time.Duration
	NotifyWebhookURL        string
	NotifyMinSeverity       string
	NotifyApprovalAge       time.Duration
	BrowserURL              string
	BrowserToken            string

	// Warnings are non-fatal issues to log at boot (e.g. ephemeral keys).
	Warnings []string
}

// Load reads configuration from the environment.
func Load() (*Config, error) {
	cfg := &Config{
		Addr:             env("HACKBOT_ADDR", "127.0.0.1:8080"),
		DatabaseURL:      strings.TrimSpace(os.Getenv("HACKBOT_DATABASE_URL")),
		MigrateOnStart:   envBool("HACKBOT_MIGRATE", true),
		AuthUsername:     env("HACKBOT_AUTH_USERNAME", "admin"),
		AuthPassword:     os.Getenv("HACKBOT_AUTH_PASSWORD"),
		AuthPasswordHash: strings.TrimSpace(os.Getenv("HACKBOT_AUTH_PASSWORD_HASH")),
		DevMode:          envBool("HACKBOT_DEV_MODE", false),
	}

	if cfg.DatabaseURL == "" {
		return nil, errors.New("HACKBOT_DATABASE_URL is required")
	}
	if cfg.AuthUsername == "" {
		return nil, errors.New("HACKBOT_AUTH_USERNAME must not be empty")
	}
	if cfg.AuthPassword == "" && cfg.AuthPasswordHash == "" {
		return nil, errors.New("set HACKBOT_AUTH_PASSWORD or HACKBOT_AUTH_PASSWORD_HASH")
	}

	var err error
	if cfg.JWTTTL, err = time.ParseDuration(env("HACKBOT_JWT_TTL", "12h")); err != nil {
		return nil, fmt.Errorf("HACKBOT_JWT_TTL: %w", err)
	}
	if cfg.JWTTTL < time.Minute {
		return nil, errors.New("HACKBOT_JWT_TTL must be at least 1m")
	}
	if cfg.ApprovalTimeout, err = time.ParseDuration(env("HACKBOT_APPROVAL_TIMEOUT", "30m")); err != nil {
		return nil, fmt.Errorf("HACKBOT_APPROVAL_TIMEOUT: %w", err)
	}

	// ── agent runner ─────────────────────────────────────────────────────────
	cfg.OpenCodeBin = env("HACKBOT_OPENCODE_BIN", "opencode")
	cfg.WorkDir = env("HACKBOT_WORKDIR", filepath.Join(os.TempDir(), "hackbot-workspaces"))
	if cfg.SessionTimeout, err = time.ParseDuration(env("HACKBOT_SESSION_TIMEOUT", "2h")); err != nil {
		return nil, fmt.Errorf("HACKBOT_SESSION_TIMEOUT: %w", err)
	}
	if cfg.PlannerTimeout, err = time.ParseDuration(env("HACKBOT_PLANNER_TIMEOUT", "1h")); err != nil {
		return nil, fmt.Errorf("HACKBOT_PLANNER_TIMEOUT: %w", err)
	}
	if cfg.ServiceTokenTTL, err = time.ParseDuration(env("HACKBOT_SERVICE_TOKEN_TTL", "24h")); err != nil {
		return nil, fmt.Errorf("HACKBOT_SERVICE_TOKEN_TTL: %w", err)
	}
	cfg.MaxPlannerRounds = envInt("HACKBOT_MAX_PLANNER_ROUNDS", 200)
	cfg.MaxTaskBudgetTokens = int64(envInt("HACKBOT_MAX_TASK_BUDGET_TOKENS", 20000000))
	cfg.MaxTaskBudgetTurns = envInt("HACKBOT_MAX_TASK_BUDGET_TURNS", 5000)
	cfg.DefaultTaskBudgetTokens = int64(envInt("HACKBOT_DEFAULT_TASK_BUDGET_TOKENS", 4000000))
	cfg.DefaultTaskBudgetTurns = envInt("HACKBOT_DEFAULT_TASK_BUDGET_TURNS", 1000)
	cfg.MaxIntentsPerRound = envInt("HACKBOT_MAX_INTENTS_PER_ROUND", 12)
	cfg.BrowserURL = strings.TrimSpace(os.Getenv("HACKBOT_BROWSER_URL"))
	cfg.BrowserToken = strings.TrimSpace(os.Getenv("HACKBOT_BROWSER_TOKEN"))
	cfg.NotifyWebhookURL = strings.TrimSpace(os.Getenv("HACKBOT_NOTIFY_WEBHOOK_URL"))
	cfg.NotifyMinSeverity = strings.ToLower(env("HACKBOT_NOTIFY_MIN_SEVERITY", "high"))
	if !oneOf(cfg.NotifyMinSeverity, []string{"low", "medium", "high", "critical"}) {
		return nil, errors.New("HACKBOT_NOTIFY_MIN_SEVERITY must be low|medium|high|critical")
	}
	if cfg.NotifyApprovalAge, err = time.ParseDuration(env("HACKBOT_NOTIFY_APPROVAL_AGE", "10m")); err != nil {
		return nil, fmt.Errorf("HACKBOT_NOTIFY_APPROVAL_AGE: %w", err)
	}
	cfg.FindingThreshold = strings.ToLower(env("HACKBOT_FINDING_EVIDENCE_THRESHOLD", "high"))
	if !oneOf(cfg.FindingThreshold, []string{"low", "medium", "high", "critical"}) {
		return nil, errors.New("HACKBOT_FINDING_EVIDENCE_THRESHOLD must be low|medium|high|critical")
	}
	cfg.OpenCodeEnvPassthrough = splitCSV(os.Getenv("HACKBOT_OPENCODE_ENV_PASSTHROUGH"))

	// API URL used by the opencode plugin to call back. Derive it from the
	// listen address when not set explicitly.
	cfg.APIURL = strings.TrimRight(strings.TrimSpace(os.Getenv("HACKBOT_API_URL")), "/")
	if cfg.APIURL == "" {
		host, port, err := net.SplitHostPort(cfg.Addr)
		if err == nil && port != "" {
			if host == "" || host == "0.0.0.0" || host == "::" {
				host = "127.0.0.1"
			}
			cfg.APIURL = "http://" + net.JoinHostPort(host, port)
		} else {
			cfg.APIURL = "http://127.0.0.1:8080"
		}
	}

	cfg.OOBBaseURL = strings.TrimRight(strings.TrimSpace(os.Getenv("HACKBOT_OOB_BASE_URL")), "/")
	cfg.H1DBPath = strings.TrimSpace(os.Getenv("HACKBOT_H1_DB"))

	if cfg.CORSOrigins = splitCSV(os.Getenv("HACKBOT_CORS_ORIGINS")); len(cfg.CORSOrigins) == 0 {
		cfg.CORSOrigins = []string{"http://localhost:3000", "http://127.0.0.1:3000"}
	}

	// JWT secret.
	if raw := strings.TrimSpace(os.Getenv("HACKBOT_JWT_SECRET")); len(raw) >= 32 {
		cfg.JWTSecret = []byte(raw)
	} else if cfg.DevMode {
		cfg.JWTSecret = randomBytes(48)
		cfg.Warnings = append(cfg.Warnings, "HACKBOT_JWT_SECRET missing/too short: generated an ephemeral dev secret (tokens invalid after restart)")
	} else {
		return nil, errors.New("HACKBOT_JWT_SECRET must be at least 32 characters (or set HACKBOT_DEV_MODE=true)")
	}

	// API-key encryption key.
	if raw := strings.TrimSpace(os.Getenv("HACKBOT_ENCRYPTION_KEY")); raw != "" {
		key, err := parseKey(raw)
		if err != nil {
			return nil, fmt.Errorf("HACKBOT_ENCRYPTION_KEY: %w", err)
		}
		cfg.EncryptionKey = key
	} else if cfg.DevMode {
		cfg.EncryptionKey = randomBytes(32)
		cfg.Warnings = append(cfg.Warnings, "HACKBOT_ENCRYPTION_KEY missing: generated an ephemeral dev key (stored LLM API keys become unreadable after restart)")
	} else {
		return nil, errors.New("HACKBOT_ENCRYPTION_KEY is required (32-byte base64 or hex; or set HACKBOT_DEV_MODE=true)")
	}

	return cfg, nil
}

// LogWarnings emits boot warnings at warn level.
func (c *Config) LogWarnings(log *slog.Logger) {
	for _, w := range c.Warnings {
		log.Warn(w)
	}
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func envInt(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return def
	}
	return n
}

func oneOf(v string, allowed []string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, strings.TrimRight(p, "/"))
		}
	}
	return out
}

func parseKey(raw string) ([]byte, error) {
	if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := hex.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	return nil, errors.New("must decode to exactly 32 bytes (AES-256) as base64 or hex")
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return b
}
