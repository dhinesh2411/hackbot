package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

// OperatorHealth aggregates profile/session health and task budget burn. It is
// intentionally read-only and safe to poll every few seconds.
func (s *Store) OperatorHealth(ctx context.Context, engagementID *uuid.UUID) (*model.OperatorHealth, error) {
	return retryValue(ctx, func(ctx context.Context) (*model.OperatorHealth, error) {
		out := &model.OperatorHealth{
			GeneratedAt: time.Now().UTC(), DBOK: true,
			Profiles: []model.ProfileHealth{}, Tasks: []model.TaskHealth{},
		}
		profiles, err := s.pool.Query(ctx, `
			SELECT p.id, p.name, p.format, p.model, p.enabled,
			       (SELECT max(s.ended_at) FROM sessions s
			          WHERE s.llm_profile_id = p.id AND s.status = 'completed') AS last_success,
			       (SELECT max(s.ended_at) FROM sessions s
			          WHERE s.llm_profile_id = p.id AND s.status = 'failed') AS last_error_at,
			       COALESCE((SELECT s.error FROM sessions s
			          WHERE s.llm_profile_id = p.id AND s.status = 'failed'
			          ORDER BY s.ended_at DESC NULLS LAST LIMIT 1), '') AS last_error,
			       count(s.*) FILTER (WHERE s.started_at > now() - interval '1 hour') AS recent_calls,
			       count(s.*) FILTER (WHERE s.status = 'failed' AND s.started_at > now() - interval '1 hour') AS recent_fails
			FROM llm_profiles p
			LEFT JOIN sessions s ON s.llm_profile_id = p.id
			GROUP BY p.id
			ORDER BY p.name`)
		if err != nil {
			return nil, mapErr(err)
		}
		for profiles.Next() {
			var p model.ProfileHealth
			if err := profiles.Scan(&p.ID, &p.Name, &p.Format, &p.Model, &p.Enabled,
				&p.LastSuccessAt, &p.LastErrorAt, &p.LastError, &p.RecentCalls, &p.RecentFails); err != nil {
				profiles.Close()
				return nil, mapErr(err)
			}
			if p.RecentCalls > 0 {
				p.ErrorRate = float64(p.RecentFails) / float64(p.RecentCalls)
			}
			out.Profiles = append(out.Profiles, p)
		}
		if err := profiles.Err(); err != nil {
			profiles.Close()
			return nil, mapErr(err)
		}
		profiles.Close()

		var engArg any
		if engagementID != nil {
			engArg = *engagementID
		}
		tasks, err := s.pool.Query(ctx, `
			SELECT t.id, t.goal, t.status, t.error, t.tokens_used, t.budget_tokens,
			       t.turns_used, t.budget_turns, t.updated_at,
			       (SELECT count(*) FROM sessions s
			          WHERE s.task_id = t.id AND s.status IN ('starting','running')) AS active_sessions,
			       (SELECT count(*) FROM approvals a
			          JOIN tool_calls tc ON tc.id = a.tool_call_id
			          JOIN sessions s2 ON s2.id = tc.session_id
			          WHERE s2.task_id = t.id AND a.decision = 'pending') AS pending_approvals,
			       CASE WHEN t.started_at IS NULL OR extract(epoch FROM (now() - t.started_at)) <= 0
			            THEN 0 ELSE (t.tokens_used::double precision) / (extract(epoch FROM (now() - t.started_at)) / 60.0) END AS burn_tokens,
			       CASE WHEN t.started_at IS NULL OR extract(epoch FROM (now() - t.started_at)) <= 0
			            THEN 0 ELSE (t.turns_used::double precision) / (extract(epoch FROM (now() - t.started_at)) / 3600.0) END AS burn_turns
			FROM tasks t
			WHERE ($1::uuid IS NULL OR t.engagement_id = $1)
			ORDER BY t.created_at DESC LIMIT 100`, engArg)
		if err != nil {
			return nil, mapErr(err)
		}
		defer tasks.Close()
		for tasks.Next() {
			var t model.TaskHealth
			if err := tasks.Scan(&t.ID, &t.Goal, &t.Status, &t.Error, &t.TokensUsed, &t.BudgetTokens,
				&t.TurnsUsed, &t.BudgetTurns, &t.UpdatedAt, &t.ActiveSessions, &t.PendingApprovals,
				&t.BurnTokensPerMin, &t.BurnTurnsPerHour); err != nil {
				return nil, mapErr(err)
			}
			out.Tasks = append(out.Tasks, t)
			out.ActiveSessions += t.ActiveSessions
			out.PendingApprovals += t.PendingApprovals
			if t.Status == "running" || t.Status == "planning" || t.Status == "awaiting_approval" {
				out.RunningTasks++
			}
			if t.Status == "stalled" {
				out.StalledTasks++
			}
		}
		return out, mapErr(tasks.Err())
	})
}
