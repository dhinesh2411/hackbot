package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/arsenal"
	"github.com/dhinesh2411/hackbot/internal/attack"
	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type redTeamRequest struct {
	Name              string          `json:"name"`
	Objective         string          `json:"objective"`
	AdversaryProfile  string          `json:"adversary_profile"`
	RulesOfEngagement string          `json:"rules_of_engagement"`
	AuthorizationRef  string          `json:"authorization_ref"`
	Phases            json.RawMessage `json:"phases"`
	Status            string          `json:"status"`
}

type redTeamPlanRequest struct {
	EngagementID     uuid.UUID `json:"engagement_id"`
	Objective        string    `json:"objective"`
	AdversaryProfile string    `json:"adversary_profile"`
	Template         string    `json:"template"`
}

func normalizeRedTeamPhases(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		return json.RawMessage("[]"), nil
	}
	var phases []model.RedTeamPhase
	if err := json.Unmarshal(raw, &phases); err != nil {
		return nil, fmt.Errorf("phases must be an array of {phase,goal,technique_ids,status}")
	}
	for i := range phases {
		phases[i].Phase = strings.ToLower(strings.TrimSpace(phases[i].Phase))
		if !model.Contains(attack.Stages, phases[i].Phase) {
			return nil, fmt.Errorf("phases[%d].phase must be one of %s", i, strings.Join(attack.Stages, ", "))
		}
		phases[i].Goal = strings.TrimSpace(phases[i].Goal)
		if len(phases[i].Goal) > 2000 {
			return nil, fmt.Errorf("phases[%d].goal too long", i)
		}
		phases[i].Status = strings.ToLower(strings.TrimSpace(phases[i].Status))
		if phases[i].Status == "" {
			phases[i].Status = "planned"
		}
		if !model.Contains(model.RedTeamPhaseStatuses, phases[i].Status) {
			return nil, fmt.Errorf("phases[%d].status must be planned, running, done or skipped", i)
		}
		ids := make([]string, 0, len(phases[i].TechniqueIDs))
		for _, id := range phases[i].TechniqueIDs {
			t, ok := attack.Lookup(id)
			if !ok {
				return nil, fmt.Errorf("phases[%d] unknown ATT&CK technique %q", i, id)
			}
			ids = append(ids, t.ID)
		}
		phases[i].TechniqueIDs = ids
		tools := make([]string, 0, len(phases[i].ToolSlugs))
		seenTools := map[string]bool{}
		for _, slug := range phases[i].ToolSlugs {
			slug = strings.ToLower(strings.TrimSpace(slug))
			if slug == "" || seenTools[slug] {
				continue
			}
			if _, ok := arsenal.Get(slug); !ok {
				return nil, fmt.Errorf("phases[%d] unknown arsenal tool %q", i, slug)
			}
			seenTools[slug] = true
			tools = append(tools, slug)
		}
		phases[i].ToolSlugs = tools
	}
	out, err := json.Marshal(phases)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// redTeamActivationError reports exactly which requirement is missing when a
// human tries to move an activity to approved/active. Full-auto activation
// fills these fields automatically; the manual flow should explain the fix.
func redTeamActivationError(authRef string, phases json.RawMessage) string {
	missing := []string{}
	if strings.TrimSpace(authRef) == "" {
		missing = append(missing, "authorization_ref")
	}
	if strings.TrimSpace(string(phases)) == "" || strings.TrimSpace(string(phases)) == "[]" {
		missing = append(missing, "phases (at least one)")
	}
	if len(missing) == 0 {
		return ""
	}
	return "approved/active activities require " + strings.Join(missing, " and ") +
		"; fill them in the activity form, use 'Draft plan from target', or use full-auto task start to auto-activate"
}

func (s *Server) listRedTeamActivities(w http.ResponseWriter, r *http.Request) {
	engagementID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetEngagement(r.Context(), engagementID); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	items, total, err := s.store.ListRedTeamActivities(r.Context(), engagementID, limit, offset)
	if err != nil {
		s.storeErr(w, err, "red team activities")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (s *Server) createRedTeamActivity(w http.ResponseWriter, r *http.Request) {
	engagementID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetEngagement(r.Context(), engagementID); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	var req redTeamRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 200 {
		writeValidation(w, "name must be 1-200 chars")
		return
	}
	if len(req.Objective) > 20000 || len(req.RulesOfEngagement) > 20000 || len(req.AdversaryProfile) > 5000 || len(req.AuthorizationRef) > 500 {
		writeValidation(w, "objective/roe/adversary/authorization too long")
		return
	}
	req.Status = strings.ToLower(strings.TrimSpace(req.Status))
	if req.Status == "" {
		req.Status = "draft"
	}
	if !model.Contains(model.RedTeamStatuses, req.Status) {
		writeValidation(w, "status must be one of "+strings.Join(model.RedTeamStatuses, ", "))
		return
	}
	phases, err := normalizeRedTeamPhases(req.Phases)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	if req.Status == "approved" || req.Status == "active" {
		if msg := redTeamActivationError(req.AuthorizationRef, phases); msg != "" {
			writeValidation(w, msg)
			return
		}
	}
	a, err := s.store.CreateRedTeamActivity(r.Context(), store.CreateRedTeamParams{
		EngagementID: engagementID, Name: req.Name, Objective: strings.TrimSpace(req.Objective),
		AdversaryProfile:  strings.TrimSpace(req.AdversaryProfile),
		RulesOfEngagement: strings.TrimSpace(req.RulesOfEngagement),
		AuthorizationRef:  strings.TrimSpace(req.AuthorizationRef), Phases: phases,
		Status: req.Status, CreatedBy: userFrom(r.Context()),
	})
	if err != nil {
		s.storeErr(w, err, "red team activity")
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

func (s *Server) getRedTeamActivity(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	a, err := s.store.GetRedTeamActivity(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "red team activity")
		return
	}
	tasks, _, err := s.store.ListTasks(r.Context(), store.TaskFilter{RedTeamActivityID: &id, Limit: 500})
	if err != nil {
		s.storeErr(w, err, "activity tasks")
		return
	}
	writeJSON(w, http.StatusOK, model.RedTeamActivityDetail{RedTeamActivity: *a, Tasks: tasks})
}

func (s *Server) updateRedTeamActivity(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	current, err := s.store.GetRedTeamActivity(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "red team activity")
		return
	}
	var req redTeamRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	var phases *json.RawMessage
	if len(req.Phases) > 0 {
		p, err := normalizeRedTeamPhases(req.Phases)
		if err != nil {
			writeValidation(w, err.Error())
			return
		}
		phases = &p
	}
	if req.Name != "" {
		n := strings.TrimSpace(req.Name)
		if n == "" || len(n) > 200 {
			writeValidation(w, "name must be 1-200 chars")
			return
		}
	}
	if len(req.Objective) > 20000 || len(req.RulesOfEngagement) > 20000 || len(req.AdversaryProfile) > 5000 || len(req.AuthorizationRef) > 500 {
		writeValidation(w, "objective/roe/adversary/authorization too long")
		return
	}
	if req.Status != "" {
		req.Status = strings.ToLower(strings.TrimSpace(req.Status))
		if !model.Contains(model.RedTeamStatuses, req.Status) {
			writeValidation(w, "status must be one of "+strings.Join(model.RedTeamStatuses, ", "))
			return
		}
	}
	authRef := strings.TrimSpace(req.AuthorizationRef)
	nextAuth := current.AuthorizationRef
	if req.AuthorizationRef != "" {
		nextAuth = authRef
	}
	nextPhases := current.Phases
	if phases != nil {
		nextPhases = *phases
	}
	nextStatus := current.Status
	if req.Status != "" {
		nextStatus = req.Status
	}
	if nextStatus == "approved" || nextStatus == "active" {
		if msg := redTeamActivationError(nextAuth, nextPhases); msg != "" {
			writeValidation(w, msg)
			return
		}
	}
	u := store.RedTeamUpdate{Status: nil}
	if req.Name != "" {
		n := strings.TrimSpace(req.Name)
		u.Name = &n
	}
	if req.Objective != "" {
		v := strings.TrimSpace(req.Objective)
		u.Objective = &v
	}
	if req.AdversaryProfile != "" {
		v := strings.TrimSpace(req.AdversaryProfile)
		u.AdversaryProfile = &v
	}
	if req.RulesOfEngagement != "" {
		v := strings.TrimSpace(req.RulesOfEngagement)
		u.RulesOfEngagement = &v
	}
	if req.AuthorizationRef != "" {
		v := authRef
		u.AuthorizationRef = &v
	}
	if phases != nil {
		u.Phases = phases
	}
	if req.Status != "" {
		v := req.Status
		u.Status = &v
	}
	a, err := s.store.UpdateRedTeamActivity(r.Context(), id, u)
	if err != nil {
		s.storeErr(w, err, "red team activity")
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) deleteRedTeamActivity(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.store.DeleteRedTeamActivity(r.Context(), id); err != nil {
		s.storeErr(w, err, "red team activity")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) redTeamReportMarkdown(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	a, err := s.store.GetRedTeamActivity(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "red team activity")
		return
	}
	tasks, _, err := s.store.ListTasks(r.Context(), store.TaskFilter{RedTeamActivityID: &id, Limit: 500})
	if err != nil {
		s.storeErr(w, err, "activity tasks")
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Red-team activity: %s\n\n", a.Name)
	fmt.Fprintf(&b, "- Status: `%s`\n- Engagement: `%s`\n- Authorization: %s\n", a.Status, a.EngagementID, orNone(a.AuthorizationRef))
	if a.Objective != "" {
		fmt.Fprintf(&b, "- Objective: %s\n", a.Objective)
	}
	if a.AdversaryProfile != "" {
		fmt.Fprintf(&b, "- Adversary profile: %s\n", a.AdversaryProfile)
	}
	if a.RulesOfEngagement != "" {
		fmt.Fprintf(&b, "\n## Rules of engagement\n\n%s\n", a.RulesOfEngagement)
	}
	b.WriteString("\n## Phases\n\n")
	var phases []model.RedTeamPhase
	_ = json.Unmarshal(a.Phases, &phases)
	for i, p := range phases {
		fmt.Fprintf(&b, "%d. **%s** (`%s`) — %s\n", i+1, p.Phase, p.Status, p.Goal)
		if len(p.TechniqueIDs) > 0 {
			fmt.Fprintf(&b, "   - ATT&CK: %s\n", strings.Join(p.TechniqueIDs, ", "))
		}
		if len(p.ToolSlugs) > 0 {
			fmt.Fprintf(&b, "   - Tooling: %s\n", strings.Join(p.ToolSlugs, ", "))
		}
	}
	b.WriteString("\n## Tasks and findings\n\n")
	totalFindings := 0
	techniques := map[string]bool{}
	for _, t := range tasks {
		fmt.Fprintf(&b, "### %s\n\n- Status: `%s`\n- Goal: %s\n", t.ID, t.Status, t.Goal)
		findings, ferr := s.store.ListFindingsWithEvidence(r.Context(), t.ID)
		if ferr == nil && len(findings) > 0 {
			totalFindings += len(findings)
			b.WriteString("\n")
			for _, f := range findings {
				fmt.Fprintf(&b, "- **[%s]** %s (`%s`)\n", strings.ToUpper(f.Severity), f.Title, f.Status)
				for _, tid := range jsonStrings(f.TechniqueIDs) {
					techniques[tid] = true
				}
			}
		}
		b.WriteString("\n")
	}
	// Arsenal appendix: resolve every phase tool slug to a name + source.
	var tools []model.RedTeamPhase
	_ = json.Unmarshal(a.Phases, &tools)
	seenTool := map[string]bool{}
	var toolLines []string
	for _, p := range tools {
		for _, slug := range p.ToolSlugs {
			if seenTool[slug] {
				continue
			}
			seenTool[slug] = true
			if item, ok := arsenal.Get(slug); ok {
				toolLines = append(toolLines, fmt.Sprintf("- **%s** (`%s`, %s) — %s", item.Name, item.Slug, item.Adapter, item.URL))
			}
		}
	}
	if len(toolLines) > 0 {
		b.WriteString("\n## Arsenal / tooling referenced\n\n")
		b.WriteString(strings.Join(toolLines, "\n"))
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "\n## Summary\n\n- Tasks: %d\n- Findings: %d\n- ATT&CK techniques observed: %d\n", len(tasks), totalFindings, len(techniques))
	if len(techniques) > 0 {
		ids := make([]string, 0, len(techniques))
		for tid := range techniques {
			ids = append(ids, tid)
		}
		sort.Strings(ids)
		fmt.Fprintf(&b, "- Techniques: %s\n", strings.Join(ids, ", "))
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	if r.URL.Query().Get("download") != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="red-team-%s.md"`, id))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

// redTeamRunbookMarkdown renders an end-to-end operation runbook for an
// activity: scope/ROE, every phase with ATT&CK, the recommended arsenal tools
// (native invocation when available) and the phase checklists. It is a
// planning artifact and never executes a tool.
func (s *Server) redTeamRunbookMarkdown(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	a, err := s.store.GetRedTeamActivity(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "red team activity")
		return
	}
	eng, err := s.store.GetEngagement(r.Context(), a.EngagementID)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	var phases []model.RedTeamPhase
	_ = json.Unmarshal(a.Phases, &phases)

	var b strings.Builder
	fmt.Fprintf(&b, "# Operation runbook: %s\n\n", a.Name)
	fmt.Fprintf(&b, "- Status: `%s`\n- Engagement: %s (`%s`)\n- Authorization: %s\n", a.Status, eng.Name, eng.ID, orNone(a.AuthorizationRef))
	if a.Objective != "" {
		fmt.Fprintf(&b, "- Objective: %s\n", a.Objective)
	}
	if a.AdversaryProfile != "" {
		fmt.Fprintf(&b, "- Adversary profile: %s\n", a.AdversaryProfile)
	}
	fmt.Fprintf(&b, "- Scope: %s\n", scopeSummary(eng.ScopeRules))
	if assets, _, err := s.store.ListAssets(r.Context(), store.AssetFilter{EngagementID: a.EngagementID, Limit: 25}); err == nil && len(assets) > 0 {
		vals := make([]string, 0, len(assets))
		for _, asset := range assets {
			vals = append(vals, asset.Value)
		}
		fmt.Fprintf(&b, "- Known assets: %s\n", strings.Join(vals, ", "))
	}
	if a.RulesOfEngagement != "" {
		fmt.Fprintf(&b, "\n## Rules of engagement\n\n%s\n", a.RulesOfEngagement)
	}

	b.WriteString("\n## Execution gate\n\n")
	b.WriteString("Every tool call still passes the Hackbot scope gate and the task approval mode. ")
	b.WriteString("Human asks for every unruled action; Semi-human auto-approves safe tiers; Full auto never prompts but still denies out-of-scope targets. ")
	b.WriteString("A linked task cannot start until this activity is active (Full auto activates it automatically).\n")

	for i, p := range phases {
		fmt.Fprintf(&b, "\n## Phase %d — %s (`%s`)\n\n", i+1, strings.ReplaceAll(p.Phase, "_", " "), p.Status)
		if p.Goal != "" {
			fmt.Fprintf(&b, "**Goal:** %s\n\n", p.Goal)
		}
		if len(p.TechniqueIDs) > 0 {
			names := make([]string, 0, len(p.TechniqueIDs))
			for _, tid := range p.TechniqueIDs {
				if t, ok := attack.Lookup(tid); ok {
					names = append(names, fmt.Sprintf("%s (%s)", tid, t.Name))
				} else {
					names = append(names, tid)
				}
			}
			fmt.Fprintf(&b, "**ATT&CK:** %s\n\n", strings.Join(names, ", "))
		}
		b.WriteString("### Checklist\n\n")
		b.WriteString(arsenal.PhaseChecklist(p.Phase))
		if len(p.ToolSlugs) > 0 {
			b.WriteString("\n### Recommended tooling\n\n")
			for _, slug := range p.ToolSlugs {
				item, ok := arsenal.Get(slug)
				if !ok {
					fmt.Fprintf(&b, "- `%s`\n", slug)
					continue
				}
				fmt.Fprintf(&b, "- **%s** (`%s`, %s) — %s\n", item.Name, item.Slug, item.Adapter, item.URL)
				if item.Adapter == "native" {
					if def, err := s.store.GetToolDefinitionBySlug(r.Context(), item.ToolSlug); err == nil {
						fmt.Fprintf(&b, "  - Hackbot tool: `%s`; invocation `%s`\n", def.OpenCodeName, string(def.Invocation))
					}
				} else if item.Adapter == "external" {
					b.WriteString("  - External adapter: run in an isolated runner with an explicit per-run approval; import only normalized findings.\n")
				}
			}
		}
	}

	b.WriteString("\n## Evidence and reporting\n\n")
	b.WriteString("1. Record every host/service as an asset/node with `discovered_by` set to the operation.\n")
	b.WriteString("2. Call `hackbot_record_finding` with severity, technique IDs, reproduction and impact.\n")
	b.WriteString("3. Attach minimum-sufficient evidence with SHA-256 hashes and redact secrets, cookies, tokens and PII.\n")
	b.WriteString("4. Mark each phase done/skipped and record the detection outcome for purple-team review.\n")
	b.WriteString("5. Export the activity report (`/api/red-team-activities/{id}/report.md`) with this runbook.\n")

	b.WriteString("\n## Stop conditions\n\n")
	b.WriteString("- Out-of-scope target, unexpected production impact, client detection, or loss of evidence integrity.\n")
	b.WriteString("- Any action that would encrypt, delete, persist, exfiltrate real data or exceed the ROE: stop and escalate.\n")

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	if r.URL.Query().Get("download") != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="runbook-%s.md"`, id))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

func jsonStrings(raw json.RawMessage) []string {
	var out []string
	_ = json.Unmarshal(raw, &out)
	return out
}

// planRedTeamActivity drafts a phase/TTP plan from the engagement target
// context. It never starts anything; the operator reviews and saves it.
func (s *Server) planRedTeamActivity(w http.ResponseWriter, r *http.Request) {
	var req redTeamPlanRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.EngagementID == uuid.Nil {
		writeValidation(w, "engagement_id is required")
		return
	}
	eng, err := s.store.GetEngagement(r.Context(), req.EngagementID)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	req.Objective = strings.TrimSpace(req.Objective)
	req.AdversaryProfile = strings.TrimSpace(req.AdversaryProfile)
	if req.Objective == "" {
		req.Objective = "Authorized red-team objective for " + eng.Name
	}
	assets, _, _ := s.store.ListAssets(r.Context(), store.AssetFilter{EngagementID: req.EngagementID, Limit: 200})
	endpoints, _ := s.store.ListEndpoints(r.Context(), req.EngagementID)
	tech := map[string]bool{}
	for _, ep := range endpoints {
		for _, t := range strings.FieldsFunc(strings.ToLower(ep.DetectedTech), func(r rune) bool {
			return r == ',' || r == ';' || r == ' ' || r == '|'
		}) {
			if t != "" {
				tech[t] = true
			}
		}
	}
	targetBits := []string{fmt.Sprintf("%d assets, %d endpoints", len(assets), len(endpoints))}
	if len(tech) > 0 {
		targetBits = append(targetBits, "technologies: "+strings.Join(keysOf(tech), ", "))
	}
	tmpl, ok := arsenal.GetTemplate(req.Template)
	if !ok {
		tmpl = arsenal.MatchTemplate(req.AdversaryProfile)
	}
	phases := []model.RedTeamPhase{}
	for _, stage := range attack.Stages {
		pt := arsenal.PhaseTemplate{}
		for _, candidate := range tmpl.Phases {
			if candidate.Phase == stage {
				pt = candidate
				break
			}
		}
		ids := []string{}
		for _, id := range pt.Techniques {
			if _, ok := attack.Lookup(id); ok {
				ids = append(ids, id)
			}
		}
		goal := req.Objective + " — " + strings.ReplaceAll(stage, "_", " ")
		if pt.Goal != "" {
			goal = req.Objective + " — " + pt.Goal
		}
		if stage == "recon" && len(tech) > 0 {
			goal += " (fingerprint " + strings.Join(keysOf(tech), ", ") + ")"
		}
		toolSlugs := []string{}
		seen := map[string]bool{}
		addTool := func(slug string) {
			slug = strings.TrimSpace(slug)
			if slug == "" || seen[slug] || len(toolSlugs) >= 6 {
				return
			}
			if _, ok := arsenal.Get(slug); !ok {
				return
			}
			seen[slug] = true
			toolSlugs = append(toolSlugs, slug)
		}
		for _, slug := range pt.ToolSlugs {
			addTool(slug)
		}
		for _, item := range arsenal.Recommend(stage, 12) {
			addTool(item.Slug)
		}
		phases = append(phases, model.RedTeamPhase{
			Phase: stage, Goal: goal, TechniqueIDs: ids, ToolSlugs: toolSlugs, Status: "planned",
		})
	}
	raw, _ := json.Marshal(phases)
	normalized, err := normalizeRedTeamPhases(raw)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "plan_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"phases": normalized,
		"rationale": "Draft plan from engagement target context: " + strings.Join(targetBits, "; ") +
			". Template: " + tmpl.Name + ". Review every phase, ROE and authorization before activation.",
		"engine": "deterministic target-aware planner", "template": tmpl.ID,
	})
}
