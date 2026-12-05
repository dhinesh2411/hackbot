package httpapi

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/dhinesh2411/hackbot/internal/model"
)

func severityRank(s string) int {
	switch strings.ToLower(s) {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	default:
		return 0
	}
}

func (s *Server) notifyNewFinding(ctx context.Context, f *model.Finding) {
	if s.notifier == nil || !s.notifier.Enabled() {
		return
	}
	if severityRank(f.Severity) < severityRank(s.cfg.NotifyMinSeverity) {
		return
	}
	s.notifier.Send(ctx, "finding.created", map[string]any{
		"text":       fmt.Sprintf("[Hackbot] %s finding: %s", strings.ToUpper(f.Severity), f.Title),
		"finding_id": f.ID.String(), "severity": f.Severity, "status": f.Status,
	})
}

func (s *Server) notifyCampaignObjective(ctx context.Context, c model.Campaign) {
	if s.notifier == nil || !s.notifier.Enabled() {
		return
	}
	s.notifier.Send(ctx, "campaign.objective_reached", map[string]any{
		"text":        fmt.Sprintf("[Hackbot] campaign objective reached: %s", c.Name),
		"campaign_id": c.ID.String(), "name": c.Name, "objective": c.Objective,
	})
}

// NotifyStaleApprovals is called by the janitor. One webhook call per approval.
func (s *Server) NotifyStaleApprovals(ctx context.Context) {
	if s.notifier == nil || !s.notifier.Enabled() {
		return
	}
	age := s.cfg.NotifyApprovalAge
	if age <= 0 {
		age = 10 * time.Minute
	}
	items, err := s.store.PendingApprovalsForNotify(ctx, time.Now().Add(-age), 50)
	if err != nil {
		s.log.Warn("stale approval notify", "err", err)
		return
	}
	for _, a := range items {
		s.notifier.Send(ctx, "approval.pending", map[string]any{
			"text":        fmt.Sprintf("[Hackbot] approval waiting > %s: %s on %s", age, a.ToolName, a.Target),
			"approval_id": a.ID.String(), "task_id": a.TaskID.String(), "target": a.Target,
		})
	}
}
