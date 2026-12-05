package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// migrationLockKey is an arbitrary constant advisory-lock key. All Hackbot
// instances share it, so only one applies migrations at a time.
const migrationLockKey int64 = 0x6861636b626f7401 // "hackbot\x01"

// MigrationResult describes what a Migrate call did.
type MigrationResult struct {
	Applied []string
	Skipped []string
}

// Migrate applies every *.sql file in fsys in lexical order exactly once.
// Each file runs in its own transaction; the version+checksum are recorded in
// schema_migrations. A checksum mismatch aborts (never edit an applied file).
func Migrate(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS, log *slog.Logger) (MigrationResult, error) {
	var res MigrationResult

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return res, err
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrationLockKey); err != nil {
		return res, fmt.Errorf("migrate: acquire lock: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, migrationLockKey)
	}()

	if _, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    text PRIMARY KEY,
			checksum   text NOT NULL,
			applied_at timestamptz NOT NULL DEFAULT now()
		)`); err != nil {
		return res, fmt.Errorf("migrate: ensure schema_migrations: %w", err)
	}

	applied := map[string]string{}
	rows, err := conn.Query(ctx, `SELECT version, checksum FROM schema_migrations`)
	if err != nil {
		return res, fmt.Errorf("migrate: read versions: %w", err)
	}
	for rows.Next() {
		var version, checksum string
		if err := rows.Scan(&version, &checksum); err != nil {
			rows.Close()
			return res, err
		}
		applied[version] = checksum
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}

	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return res, fmt.Errorf("migrate: read dir: %w", err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	for _, name := range files {
		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			return res, fmt.Errorf("migrate: read %s: %w", name, err)
		}
		sum := sha256.Sum256(body)
		checksum := hex.EncodeToString(sum[:])

		if prev, ok := applied[name]; ok {
			if prev != checksum {
				return res, fmt.Errorf("migrate: %s was modified after being applied (checksum %s != %s)", name, prev, checksum)
			}
			res.Skipped = append(res.Skipped, name)
			continue
		}

		tx, err := conn.Begin(ctx)
		if err != nil {
			return res, fmt.Errorf("migrate: begin %s: %w", name, err)
		}
		// Use the simple query protocol: migration files contain multiple
		// statements, which pgx's extended protocol rejects.
		if mrr := tx.Conn().PgConn().Exec(ctx, string(body)); mrr != nil {
			if _, err := mrr.ReadAll(); err != nil {
				_ = tx.Rollback(ctx)
				return res, fmt.Errorf("migrate: apply %s: %w", name, err)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)`, name, checksum); err != nil {
			_ = tx.Rollback(ctx)
			return res, fmt.Errorf("migrate: record %s: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return res, fmt.Errorf("migrate: commit %s: %w", name, err)
		}
		res.Applied = append(res.Applied, name)
		if log != nil {
			log.Info("migration applied", "version", name)
		}
	}
	return res, nil
}

// ErrNoMigrations is returned when the embedded FS is empty.
var ErrNoMigrations = errors.New("migrate: no .sql files found")
