package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/arsenal"
	"github.com/dhinesh2411/hackbot/internal/scope"
	"github.com/dhinesh2411/hackbot/internal/store"
)

// listRedTeamArsenal returns the bundled red-team operations catalog with
// facets. It is reference data; nothing here executes a tool.
func (s *Server) listRedTeamArsenal(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset, ok := pagination(w, r)
	if !ok {
		return
	}
	native := q.Get("native") == "1" || strings.EqualFold(q.Get("native"), "true")
	items, total := arsenal.Filtered(arsenal.Filter{
		Query:      q.Get("q"),
		Category:   q.Get("category"),
		Phase:      q.Get("phase"),
		Kind:       q.Get("kind"),
		Adapter:    q.Get("adapter"),
		NativeOnly: native,
		Limit:      limit,
		Offset:     offset,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "total": total, "limit": limit, "offset": offset,
		"facets": arsenal.FacetsFor(), "source": arsenal.Source(),
	})
}

func (s *Server) getRedTeamArsenalItem(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	item, ok := arsenal.Get(slug)
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "arsenal item not found", nil)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) redTeamArsenalPlaybook(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	item, ok := arsenal.Get(slug)
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "arsenal item not found", nil)
		return
	}
	ctx := arsenal.PlaybookContext{}
	q := r.URL.Query()
	engagementID := strings.TrimSpace(q.Get("engagement_id"))
	activityID := strings.TrimSpace(q.Get("activity_id"))
	if raw := strings.TrimSpace(q.Get("task_id")); raw != "" {
		taskID, err := uuid.Parse(raw)
		if err != nil {
			writeValidation(w, "task_id must be a UUID")
			return
		}
		task, err := s.store.GetTask(r.Context(), taskID)
		if err != nil {
			s.storeErr(w, err, "task")
			return
		}
		if engagementID == "" {
			engagementID = task.EngagementID.String()
		}
		if activityID == "" && task.RedTeamActivityID != nil {
			activityID = task.RedTeamActivityID.String()
		}
	}
	if raw := engagementID; raw != "" {
		engID, err := uuid.Parse(raw)
		if err != nil {
			writeValidation(w, "engagement_id must be a UUID")
			return
		}
		eng, err := s.store.GetEngagement(r.Context(), engID)
		if err != nil {
			s.storeErr(w, err, "engagement")
			return
		}
		ctx.EngagementName = eng.Name
		ctx.Scope = scopeSummary(eng.ScopeRules)
		if assets, _, err := s.store.ListAssets(r.Context(), store.AssetFilter{EngagementID: engID, Limit: 20}); err == nil {
			for _, a := range assets {
				ctx.Assets = append(ctx.Assets, a.Value)
			}
		}
		if endpoints, err := s.store.ListEndpoints(r.Context(), engID); err == nil {
			tech := map[string]bool{}
			for i, ep := range endpoints {
				if i < 20 {
					ctx.Endpoints = append(ctx.Endpoints, strings.TrimSpace(ep.Method+" "+ep.Host+ep.Path))
				}
				for _, t := range strings.FieldsFunc(strings.ToLower(ep.DetectedTech), func(r rune) bool {
					return r == ',' || r == ';' || r == ' ' || r == '|'
				}) {
					if t != "" {
						tech[t] = true
					}
				}
			}
			keys := make([]string, 0, len(tech))
			for t := range tech {
				keys = append(keys, t)
			}
			sort.Strings(keys)
			ctx.Technologies = keys
		}
	}
	if raw := activityID; raw != "" {
		actID, err := uuid.Parse(raw)
		if err != nil {
			writeValidation(w, "activity_id must be a UUID")
			return
		}
		act, err := s.store.GetRedTeamActivity(r.Context(), actID)
		if err != nil {
			s.storeErr(w, err, "red team activity")
			return
		}
		ctx.ActivityName = act.Name
		ctx.Objective = act.Objective
		ctx.AuthorizationRef = act.AuthorizationRef
		ctx.RulesOfEngagement = act.RulesOfEngagement
		if ctx.EngagementName == "" {
			ctx.EngagementName = act.EngagementID.String()
		}
	}
	if item.ToolSlug != "" {
		if def, err := s.store.GetToolDefinitionBySlug(r.Context(), item.ToolSlug); err == nil {
			ctx.ToolName = def.Name
			ctx.Invocation = string(def.Invocation)
		}
	}
	body := arsenal.Playbook(item, ctx)
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	if q.Get("download") != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="playbook-%s.md"`, item.Slug))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func scopeSummary(raw json.RawMessage) string {
	var rules scope.Rules
	if err := json.Unmarshal(raw, &rules); err != nil {
		return ""
	}
	var b []string
	if len(rules.AllowedDomains) > 0 {
		b = append(b, "domains="+strings.Join(rules.AllowedDomains, ","))
	}
	if len(rules.AllowedCIDRs) > 0 {
		b = append(b, "cidrs="+strings.Join(rules.AllowedCIDRs, ","))
	}
	if len(rules.AllowedPorts) > 0 {
		ports := make([]string, 0, len(rules.AllowedPorts))
		for _, p := range rules.AllowedPorts {
			ports = append(ports, fmt.Sprintf("%d", p))
		}
		b = append(b, "ports="+strings.Join(ports, ","))
	}
	if len(rules.AllowedSchemes) > 0 {
		b = append(b, "schemes="+strings.Join(rules.AllowedSchemes, ","))
	}
	if len(rules.AllowedPathPrefixes) > 0 {
		b = append(b, "paths="+strings.Join(rules.AllowedPathPrefixes, ","))
	}
	if len(rules.DeniedDomains) > 0 {
		b = append(b, "deny_domains="+strings.Join(rules.DeniedDomains, ","))
	}
	if len(rules.DeniedCIDRs) > 0 {
		b = append(b, "deny_cidrs="+strings.Join(rules.DeniedCIDRs, ","))
	}
	if len(b) == 0 {
		return "no include rules (default deny)"
	}
	return strings.Join(b, "; ")
}

// listRedTeamTemplates returns the built-in adversary-emulation templates.
func (s *Server) listRedTeamTemplates(w http.ResponseWriter, r *http.Request) {
	templates := arsenal.Templates()
	writeJSON(w, http.StatusOK, map[string]any{"items": templates, "total": len(templates)})
}

// enableArsenalTool adds a native arsenal entry's registry tool to the
// engagement toolset. External/reference entries are not executable and are
// rejected rather than silently ignored.
func (s *Server) enableArsenalTool(w http.ResponseWriter, r *http.Request) {
	engID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetEngagement(r.Context(), engID); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	slug := strings.TrimSpace(r.PathValue("slug"))
	item, ok := arsenal.Get(slug)
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "arsenal item not found", nil)
		return
	}
	if item.Adapter != "native" || item.ToolSlug == "" {
		writeValidation(w, "arsenal item is not a native executable tool; wrap it as an adapter instead")
		return
	}
	def, err := s.store.GetToolDefinitionBySlug(r.Context(), item.ToolSlug)
	if err != nil {
		s.storeErr(w, err, "tool definition")
		return
	}
	if def.Tier > 2 {
		writeValidation(w, "this tool is registry tier 3 (registered only); wrap it as an external adapter instead of enabling it")
		return
	}
	tools, err := s.store.ListEngagementTools(r.Context(), engID)
	if err != nil {
		s.storeErr(w, err, "engagement tools")
		return
	}
	ids := make([]uuid.UUID, 0, len(tools)+1)
	seen := map[uuid.UUID]bool{}
	for _, t := range tools {
		if t.Enabled {
			ids = append(ids, t.ID)
			seen[t.ID] = true
		}
	}
	if !seen[def.ID] {
		ids = append(ids, def.ID)
	}
	if err := s.store.SetEngagementTools(r.Context(), engID, ids); err != nil {
		s.storeErr(w, err, "engagement tools")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"item": item, "tool": def, "enabled": len(ids),
		"message": "tool enabled for this engagement; new tasks will snapshot it",
	})
}
