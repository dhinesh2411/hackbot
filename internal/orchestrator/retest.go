package orchestrator

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/opencode"
	"github.com/dhinesh2411/hackbot/internal/store"
)

const retestSystem = `You are the Hackbot retester. Re-run exactly one stored proof against the
current authorized target. Use hackbot_http_request for the replay; it goes through the same scope
and approval gate as any other tool call. Do not invent results. Finish by calling
hackbot_submit_worker_report exactly once with a fact whose claim begins
"retest_verdict: still_reproducible" / "retest_verdict: fixed" / "retest_verdict: cannot_confirm"
and the evidence_id of the replay response, then stop.`

var retestVerdictRE = regexp.MustCompile(`(?i)retest_verdict\s*:\s*(still_reproducible|fixed|cannot_confirm)`)

// RetestFinding starts an asynchronous reporter/retester session and returns the
// running retest row immediately. The finding status is never changed here.
func (m *Manager) RetestFinding(ctx context.Context, findingID uuid.UUID) (*model.FindingRetest, error) {
	finding, err := m.store.GetFinding(ctx, findingID)
	if err != nil {
		return nil, err
	}
	task, err := m.store.GetTask(ctx, finding.TaskID)
	if err != nil {
		return nil, err
	}
	eng, err := m.store.GetEngagement(ctx, task.EngagementID)
	if err != nil {
		return nil, err
	}
	profiles, _, err := m.workerPlan(ctx, task)
	if err != nil || len(profiles) == 0 {
		return nil, fmt.Errorf("no worker profile for retest: %w", err)
	}
	profile := profiles[0]
	pid := profile.Profile.ID
	sess, err := m.store.CreateSession(ctx, store.CreateSessionParams{
		TaskID: task.ID, AgentRole: "reporter", ModelProfile: profile.Model,
		LLMProfileID: &pid, IntentNodeID: finding.NodeID,
	})
	if err != nil {
		return nil, err
	}
	retest, err := m.store.CreateRetest(ctx, finding.ID, &sess.ID)
	if err != nil {
		return nil, err
	}
	var evidence *model.Evidence
	if finding.EvidenceID != nil {
		evidence, _ = m.store.GetEvidence(ctx, *finding.EvidenceID)
	}
	go m.runRetest(context.Background(), retest.ID, task, eng, finding, evidence, sess, profile)
	return retest, nil
}

func (m *Manager) runRetest(ctx context.Context, retestID uuid.UUID, task *model.Task, eng *model.Engagement,
	finding *model.Finding, evidence *model.Evidence, sess *model.Session, profile roleProfile) {
	prompt := buildRetestPrompt(finding, evidence)
	out, runErr := m.runSession(ctx, sessionRequest{
		Task: task, Engagement: eng, Session: sess, Role: opencode.RoleReporter,
		Agent: "worker", Profile: profile, SystemPrompt: retestSystem, Prompt: prompt,
		DoneFile: "worker_report.json", Timeout: m.cfg.SessionTimeout,
		IntentNodeID: finding.NodeID, Steps: 20,
	})
	finalCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	verdict := "cannot_confirm"
	var evidenceID *uuid.UUID
	status := "completed"
	notes := ""
	if runErr != nil {
		status = "failed"
		notes = runErr.Error()
	} else if rep, err := parseWorkerReport(out.File, out.Result.Text); err == nil {
		for _, f := range rep.Facts {
			if mm := retestVerdictRE.FindStringSubmatch(f.Claim); len(mm) == 2 {
				verdict = strings.ToLower(mm[1])
			}
			if f.EvidenceID != "" {
				if id, err := uuid.Parse(f.EvidenceID); err == nil {
					evidenceID = &id
				}
			}
		}
		for _, h := range rep.Hints {
			if mm := retestVerdictRE.FindStringSubmatch(h.Text); len(mm) == 2 {
				verdict = strings.ToLower(mm[1])
			}
		}
	} else {
		notes = "retester produced no parseable report"
	}
	if mm := retestVerdictRE.FindStringSubmatch(out.Result.Text); len(mm) == 2 {
		verdict = strings.ToLower(mm[1])
	}
	if evidenceID == nil && evidence != nil {
		// The retester may not have returned a fresh evidence id; leave nil
		// rather than pretending the old evidence is new.
		_ = evidence
	}
	rt, err := m.store.FinishRetest(finalCtx, retestID, &verdict, evidenceID, notes, status)
	if err != nil {
		m.log.Warn("finish retest", "retest_id", retestID, "err", err)
		return
	}
	// Patch workflow: only a completed retest may self-certify the outcome.
	if cur, err := m.store.GetFinding(finalCtx, finding.ID); err == nil && cur.Status == "retest_requested" {
		next := ""
		switch verdict {
		case "fixed":
			next = "verified_fixed"
		case "still_reproducible":
			next = "reopened"
		}
		if next != "" {
			if _, err := m.store.UpdateFinding(finalCtx, finding.ID, store.FindingUpdate{Status: &next}); err != nil {
				m.log.Warn("apply retest verdict to finding", "finding_id", finding.ID, "err", err)
			}
		}
	}
	m.publish("retest.updated", task.ID, task.EngagementID, rt)
}

func buildRetestPrompt(finding *model.Finding, evidence *model.Evidence) string {
	var b strings.Builder
	fmt.Fprintf(&b, "RETEST FINDING\nTitle: %s\nSeverity: %s\nStatus: %s\n\n", finding.Title, finding.Severity, finding.Status)
	if evidence != nil {
		fmt.Fprintf(&b, "Original request:\n%s\n\nOriginal response:\n%s\n\n",
			fencedJSONText(evidence.Request, 12<<10), fencedJSONText(evidence.Response, 12<<10))
		fmt.Fprintf(&b, "Stored request fields: method=%s url=%s\n\n", evidence.Method, evidence.URL)
	}
	fmt.Fprintf(&b, "Original PoC:\n%s\n\n", fencedJSONText(finding.PoC, 8<<10))
	b.WriteString(`PROCEDURE
1. Call hackbot_http_request with the stored request (method/url/headers/body). The gate may pause for approval; wait for it.
2. Compare the current response with the original. Decide exactly one verdict:
   - still_reproducible (the proof still works),
   - fixed (the issue no longer reproduces),
   - cannot_confirm (the target/behavior is ambiguous or unreachable).
3. Call hackbot_submit_worker_report once:
   {"facts":[{"claim":"retest_verdict: <verdict>","evidence_id":"<new evidence id>"}],
    "hints":[{"text":"short comparison note"}]}
   then stop. Do not change the finding status.`)
	return b.String()
}

func fencedJSONText(raw json.RawMessage, limit int) string {
	if len(raw) == 0 {
		return "(none)"
	}
	s := string(raw)
	if len(s) > limit {
		s = s[:limit] + "\n… truncated …"
	}
	fence := "```"
	for strings.Contains(s, fence) {
		fence += "`"
	}
	return fence + "json\n" + s + "\n" + fence
}
