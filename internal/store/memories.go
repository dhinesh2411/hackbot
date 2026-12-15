package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

type MemoryParams struct {
	EngagementID uuid.UUID
	TaskID       *uuid.UUID
	FindingID    *uuid.UUID
	Kind         string
	Title        string
	Content      string
	Tags         json.RawMessage
	CreatedBy    string
}

func memoryDedupeKey(kind string, findingID *uuid.UUID, title, content string) string {
	fid := ""
	if findingID != nil {
		fid = findingID.String()
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{kind, fid, title, content}, "|")))
	return hex.EncodeToString(sum[:])
}

// AddMemory stores a learned note, deduplicating identical content.
func (s *Store) AddMemory(ctx context.Context, p MemoryParams) (*model.EngagementMemory, error) {
	if p.Kind == "" {
		p.Kind = "note"
	}
	p.Title = strings.TrimSpace(p.Title)
	p.Content = strings.TrimSpace(p.Content)
	if p.Title == "" {
		p.Title = "Learning"
	}
	if len(p.Title) > 300 {
		p.Title = p.Title[:300]
	}
	if len(p.Content) > 20000 {
		p.Content = p.Content[:20000]
	}
	if len(p.Tags) == 0 {
		p.Tags = json.RawMessage("[]")
	}
	key := memoryDedupeKey(p.Kind, p.FindingID, p.Title, p.Content)
	row := s.pool.QueryRow(ctx, `
		INSERT INTO engagement_memories
			(engagement_id, task_id, finding_id, kind, title, content, tags, dedupe_key, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (dedupe_key) DO UPDATE SET content=EXCLUDED.content
		RETURNING id, engagement_id, task_id, finding_id, kind, title, content, tags, created_by, created_at`,
		p.EngagementID, p.TaskID, p.FindingID, p.Kind, p.Title, p.Content, []byte(p.Tags), key, p.CreatedBy)
	var m model.EngagementMemory
	var tags []byte
	if err := row.Scan(&m.ID, &m.EngagementID, &m.TaskID, &m.FindingID, &m.Kind, &m.Title, &m.Content, &tags, &m.CreatedBy, &m.CreatedAt); err != nil {
		return nil, mapErr(err)
	}
	m.Tags = jsonArrayOrEmpty(tags)
	return &m, nil
}

// ListMemories returns recent engagement memories newest-first.
func (s *Store) ListMemories(ctx context.Context, engagementID uuid.UUID, limit int) ([]model.EngagementMemory, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, engagement_id, task_id, finding_id, kind, title, content, tags, created_by, created_at
		FROM engagement_memories WHERE engagement_id=$1
		ORDER BY created_at DESC LIMIT $2`, engagementID, limit)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	out := []model.EngagementMemory{}
	for rows.Next() {
		var m model.EngagementMemory
		var tags []byte
		if err := rows.Scan(&m.ID, &m.EngagementID, &m.TaskID, &m.FindingID, &m.Kind, &m.Title, &m.Content, &tags, &m.CreatedBy, &m.CreatedAt); err != nil {
			return nil, err
		}
		m.Tags = jsonArrayOrEmpty(tags)
		out = append(out, m)
	}
	return out, mapErr(rows.Err())
}
