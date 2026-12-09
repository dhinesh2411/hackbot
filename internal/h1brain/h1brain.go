// Package h1brain reads the optional local HackerOne disclosed-report database
// (~/h1-brain/data/h1.db) for duplicate pre-checks. It never writes to it.
package h1brain

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// ErrUnavailable means the h1.db file is not mounted or not readable.
var ErrUnavailable = errors.New("h1.db is not available")

// Report is one disclosed report match.
type Report struct {
	ID       int64  `json:"id"`
	Program  string `json:"program"`
	Title    string `json:"title"`
	Severity string `json:"severity"`
	Weakness string `json:"weakness"`
	Snippet  string `json:"snippet"`
	URL      string `json:"url"`
}

// Searcher opens the read-only SQLite database on demand.
type Searcher struct {
	path string
}

func New(path string) *Searcher { return &Searcher{path: strings.TrimSpace(path)} }

func (s *Searcher) Enabled() bool { return s != nil && s.path != "" }

func (s *Searcher) open() (*sql.DB, error) {
	if !s.Enabled() {
		return nil, ErrUnavailable
	}
	if _, err := os.Stat(s.path); err != nil {
		return nil, ErrUnavailable
	}
	dsn := "file:" + s.path + "?mode=ro&_pragma=busy_timeout(2000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(time.Minute)
	return db, nil
}

func terms(query string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, f := range strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		if len(f) < 2 || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
		if len(out) == 8 {
			break
		}
	}
	return out
}

const reportSelect = `SELECT r.id, COALESCE(r.program,''), COALESCE(r.title,''), COALESCE(r.severity,''),
	COALESCE(r.weakness,''), substr(COALESCE(r.body,''),1,400), COALESCE(r.url,'') FROM reports r`

func (s *Searcher) Search(ctx context.Context, query string, limit int) ([]Report, error) {
	if limit <= 0 || limit > 20 {
		limit = 5
	}
	words := terms(query)
	if len(words) == 0 {
		return []Report{}, nil
	}
	db, err := s.open()
	if err != nil {
		return nil, err
	}
	defer db.Close()

	// FTS5 OR query; terms are alphanumeric only, so no operator injection.
	fts := strings.Join(words, " OR ")
	rows, err := db.QueryContext(ctx, reportSelect+`
		WHERE r.id IN (SELECT rowid FROM reports_fts WHERE reports_fts MATCH ?)
		LIMIT ?`, fts, limit)
	if err != nil {
		return s.searchLike(ctx, db, words, limit)
	}
	defer rows.Close()
	out, err := scanReports(rows)
	if err != nil {
		return nil, err
	}
	if len(out) > 0 {
		return out, nil
	}
	return out, nil
}

func (s *Searcher) searchLike(ctx context.Context, db *sql.DB, words []string, limit int) ([]Report, error) {
	where := make([]string, 0, len(words))
	args := make([]any, 0, len(words)+1)
	for _, w := range words {
		where = append(where, "(lower(r.title) LIKE ? OR lower(r.weakness) LIKE ? OR lower(r.program) LIKE ?)")
		p := "%" + w + "%"
		args = append(args, p, p, p)
	}
	args = append(args, limit)
	rows, err := db.QueryContext(ctx, reportSelect+" WHERE "+strings.Join(where, " OR ")+" LIMIT ?", args...)
	if err != nil {
		return nil, fmt.Errorf("h1 search: %w", err)
	}
	defer rows.Close()
	return scanReports(rows)
}

func scanReports(rows *sql.Rows) ([]Report, error) {
	out := []Report{}
	for rows.Next() {
		var r Report
		if err := rows.Scan(&r.ID, &r.Program, &r.Title, &r.Severity, &r.Weakness, &r.Snippet, &r.URL); err != nil {
			return nil, err
		}
		r.Snippet = strings.Join(strings.Fields(r.Snippet), " ")
		out = append(out, r)
	}
	return out, rows.Err()
}
