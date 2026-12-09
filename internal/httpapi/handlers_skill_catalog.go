package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/skills"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type skillImportRequest struct {
	Dir     string   `json:"dir"`
	DryRun  bool     `json:"dry_run"`
	Include []string `json:"include"`
	Exclude []string `json:"exclude"`
}

func (s *Server) importSkills(w http.ResponseWriter, r *http.Request) {
	var req skillImportRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	res, err := skills.Import(r.Context(), s.store, req.Dir, req.DryRun, req.Include, req.Exclude)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "skill_import_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"imported": res.Imported, "updated": res.Updated, "skipped": res.Skipped, "errors": res.Errors, "dry_run": req.DryRun})
}
func (s *Server) searchSkills(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	f := store.SkillSearch{Q: strings.TrimSpace(q.Get("q")), Tag: q.Get("tag"), Category: q.Get("category"), Limit: limit, Offset: offset}
	if v := q.Get("enabled"); v != "" {
		b := v == "true"
		f.Enabled = &b
	}
	items, total, err := s.store.SearchSkills(r.Context(), f)
	if err != nil {
		s.storeErr(w, err, "skills")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "limit": limit, "offset": offset})
}

type autoSkillRequest struct {
	Role string `json:"role"`
}
type autoSkillResponse struct {
	Skills     []map[string]any `json:"skills"`
	TotalChars int              `json:"total_chars"`
}

func (s *Server) autoSelectSkills(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req autoSkillRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	role := strings.ToLower(strings.TrimSpace(req.Role))
	if role == "" {
		role = "worker"
	}
	if role != "planner" && role != "worker" && role != "reporter" {
		writeValidation(w, "invalid role")
		return
	}
	task, err := s.store.GetTask(r.Context(), taskID)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	eng, err := s.store.GetEngagement(r.Context(), task.EngagementID)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	policy, err := s.store.GetSkillPolicy(r.Context(), eng.ID)
	if err != nil {
		s.storeErr(w, err, "skill policy")
		return
	}
	items, err := s.store.ListSkillsForSelection(r.Context(), 5000)
	if err != nil {
		s.storeErr(w, err, "skills")
		return
	}
	tags := assetTags(r.Context(), s.store, eng.ID)
	selected := skills.Select(skills.SelectionRequest{
		Goal: task.Goal, Role: role, Policy: policy, Tags: tags, Skills: items,
	})
	picked := make([]map[string]any, 0, len(selected))
	scored := make([]store.ScoredSkill, 0, len(selected))
	totalChars := 0
	for _, sel := range selected {
		picked = append(picked, map[string]any{
			"id": sel.SkillID, "name": sel.Name, "reason": sel.Reason,
			"score": sel.Score, "chars": sel.ContentChars,
		})
		scored = append(scored, store.ScoredSkill{SkillID: sel.SkillID, Reason: sel.Reason, Score: sel.Score})
		totalChars += sel.ContentChars
	}
	if err := s.store.SetTaskRoleSkillsScored(r.Context(), taskID, role, scored); err != nil {
		s.storeErr(w, err, "task skills")
		return
	}
	writeJSON(w, http.StatusOK, autoSkillResponse{Skills: picked, TotalChars: totalChars})
}

func assetTags(ctx context.Context, st *store.Store, eng uuid.UUID) []string {
	assets, _, err := st.ListAssets(ctx, store.AssetFilter{EngagementID: eng, Limit: 200})
	if err != nil {
		return nil
	}
	out := []string{}
	for _, a := range assets {
		out = append(out, strings.ToLower(a.Type))
	}
	endpoints, err := st.ListEndpoints(ctx, eng)
	if err == nil {
		for _, ep := range endpoints {
			for _, tech := range strings.FieldsFunc(strings.ToLower(ep.DetectedTech), func(r rune) bool {
				return r == ',' || r == ';' || r == ' ' || r == '|'
			}) {
				if tech != "" {
					out = append(out, tech)
				}
			}
		}
	}
	return out
}
