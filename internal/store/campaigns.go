package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

const campaignColumns = `id, name, objective, status, created_by, created_at, updated_at`

func scanCampaign(row Scanner) (model.Campaign, error) {
	var c model.Campaign
	if err := row.Scan(&c.ID, &c.Name, &c.Objective, &c.Status, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return c, mapErr(err)
	}
	return c, nil
}

// CreateCampaign creates a red-team campaign.
func (s *Store) CreateCampaign(ctx context.Context, name, objective, createdBy string) (*model.Campaign, error) {
	row := s.pool.QueryRow(ctx, `INSERT INTO campaigns (name, objective, created_by)
		VALUES ($1,$2,$3) RETURNING `+campaignColumns, name, objective, createdBy)
	c, err := scanCampaign(row)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// ListCampaigns returns campaigns newest-first.
func (s *Store) ListCampaigns(ctx context.Context, limit, offset int) ([]model.Campaign, int64, error) {
	limit, offset = clampPagination(limit, offset)
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM campaigns`).Scan(&total); err != nil {
		return nil, 0, mapErr(err)
	}
	rows, err := s.pool.Query(ctx, `SELECT `+campaignColumns+` FROM campaigns
		ORDER BY created_at DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, mapErr(err)
	}
	defer rows.Close()
	out := []model.Campaign{}
	for rows.Next() {
		c, err := scanCampaign(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, total, mapErr(rows.Err())
}

// GetCampaign loads a campaign.
func (s *Store) GetCampaign(ctx context.Context, id uuid.UUID) (*model.Campaign, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+campaignColumns+` FROM campaigns WHERE id=$1`, id)
	c, err := scanCampaign(row)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// CampaignUpdate is a partial campaign update.
type CampaignUpdate struct {
	Name      *string
	Objective *string
	Status    *string
}

// UpdateCampaign updates a campaign.
func (s *Store) UpdateCampaign(ctx context.Context, id uuid.UUID, u CampaignUpdate) (*model.Campaign, error) {
	row := s.pool.QueryRow(ctx, `
		UPDATE campaigns SET name=COALESCE($2,name), objective=COALESCE($3,objective),
			status=COALESCE($4,status) WHERE id=$1 RETURNING `+campaignColumns,
		id, u.Name, u.Objective, u.Status)
	c, err := scanCampaign(row)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// GetCampaignDetail loads tasks, findings and exploration nodes for the timeline.
func (s *Store) GetCampaignDetail(ctx context.Context, id uuid.UUID) (*model.CampaignDetail, error) {
	c, err := s.GetCampaign(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &model.CampaignDetail{Campaign: *c, Tasks: []model.Task{}, Findings: []model.FindingDetail{}, Nodes: []model.ExplorationNode{}}
	tasks, _, err := s.ListTasks(ctx, TaskFilter{CampaignID: &id, Limit: 500})
	if err != nil {
		return nil, err
	}
	d.Tasks = tasks
	for _, t := range tasks {
		fs, err := s.ListFindingsWithEvidence(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		d.Findings = append(d.Findings, fs...)
		g, err := s.GetGraph(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		for _, n := range g.Nodes {
			// The spec plots findings/facts by technique tag. Intent/finding
			// nodes are always included for chain context; facts only when they
			// carry a technique tag, so untagged noise stays out of the timeline.
			if n.Type == "intent" || n.Type == "finding" || (n.Type == "fact" && hasTechniqueIDs(n.TechniqueIDs)) {
				d.Nodes = append(d.Nodes, n)
			}
		}
	}
	return d, nil
}

// IncidentEvent is one chronological action for the DFIR export.
type IncidentEvent struct {
	Time       time.Time
	TaskID     uuid.UUID
	TaskGoal   string
	Kind       string
	Title      string
	Detail     string
	Techniques string
}

// CampaignIncidentEvents gathers tool calls, findings and approvals for a campaign.
func (s *Store) CampaignIncidentEvents(ctx context.Context, campaignID uuid.UUID) ([]IncidentEvent, error) {
	tasks, _, err := s.ListTasks(ctx, TaskFilter{CampaignID: &campaignID, Limit: 500})
	if err != nil {
		return nil, err
	}
	return s.taskIncidentEvents(ctx, tasks)
}

// TaskIncidentEvents gathers one task's chronological actions.
func (s *Store) TaskIncidentEvents(ctx context.Context, taskID uuid.UUID) ([]IncidentEvent, error) {
	t, err := s.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return s.taskIncidentEvents(ctx, []model.Task{*t})
}

func (s *Store) taskIncidentEvents(ctx context.Context, tasks []model.Task) ([]IncidentEvent, error) {
	var out []IncidentEvent
	for _, t := range tasks {
		calls, _, err := s.ListToolCalls(ctx, ToolCallFilter{TaskID: &t.ID, Limit: 1000})
		if err != nil {
			return nil, err
		}
		for _, tc := range calls {
			ts := tc.CreatedAt
			if tc.StartedAt != nil {
				ts = *tc.StartedAt
			}
			out = append(out, IncidentEvent{Time: ts, TaskID: t.ID, TaskGoal: t.Goal,
				Kind: "tool_call", Title: tc.ToolName,
				Detail: fmt.Sprintf("target=%s status=%s approved=%t error=%s", tc.Target, tc.Status, tc.Approved, tc.Error)})
		}
		fs, err := s.ListFindingsWithEvidence(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		for _, f := range fs {
			out = append(out, IncidentEvent{Time: f.CreatedAt, TaskID: t.ID, TaskGoal: t.Goal,
				Kind: "finding", Title: f.Title,
				Detail:     fmt.Sprintf("severity=%s status=%s detected=%s evidence=%v", f.Severity, f.Status, f.Detected, f.EvidenceID),
				Techniques: string(f.TechniqueIDs)})
		}
		aps, _, err := s.ListApprovals(ctx, ApprovalFilter{TaskID: &t.ID, Limit: 1000})
		if err != nil {
			return nil, err
		}
		for _, a := range aps {
			ts := a.CreatedAt
			if a.DecidedAt != nil {
				ts = *a.DecidedAt
			}
			by := ""
			if a.DecidedBy != nil {
				by = *a.DecidedBy
			}
			out = append(out, IncidentEvent{Time: ts, TaskID: t.ID, TaskGoal: t.Goal,
				Kind: "approval", Title: a.ToolName,
				Detail: fmt.Sprintf("decision=%s by=%s rule=%v reason=%s target=%s", a.Decision, by, a.RuleMatched, a.Reason, a.Target)})
		}
	}
	// sort chronological, stable-ish
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Time.Before(out[j-1].Time); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, nil
}

func hasTechniqueIDs(raw json.RawMessage) bool {
	var ids []string
	if err := json.Unmarshal(raw, &ids); err != nil {
		return false
	}
	return len(ids) > 0
}
