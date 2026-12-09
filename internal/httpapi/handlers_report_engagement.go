package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

// chainStep is one readable step in a finding's exploration chain.
type chainStep struct {
	Kind string
	Text string
}

func nodeText(n model.ExplorationNode) string {
	var c map[string]any
	_ = json.Unmarshal(n.Content, &c)
	switch n.Type {
	case "goal":
		return asText(c["goal"])
	case "intent":
		goal := asText(c["goal"])
		if r := asText(c["rationale"]); r != "" {
			return goal + " — " + r
		}
		return goal
	case "fact":
		return asText(c["claim"])
	case "hint":
		return asText(c["text"])
	case "finding":
		return asText(c["title"])
	default:
		return string(n.Content)
	}
}

func asText(v any) string {
	s, _ := v.(string)
	return s
}

// findingChain builds goal → intent → facts/hints → finding for a report.
func findingChain(g *model.Graph, f model.Finding) []chainStep {
	if g == nil {
		return []chainStep{{Kind: "finding", Text: fmt.Sprintf("[%s] %s", strings.ToUpper(f.Severity), f.Title)}}
	}
	nodes := map[uuid.UUID]model.ExplorationNode{}
	for _, n := range g.Nodes {
		nodes[n.ID] = n
	}
	incoming := map[uuid.UUID][]uuid.UUID{}
	for _, e := range g.Edges {
		incoming[e.ToNodeID] = append(incoming[e.ToNodeID], e.FromNodeID)
	}
	var goalID uuid.UUID
	for _, n := range g.Nodes {
		if n.Type == "goal" {
			goalID = n.ID
			break
		}
	}
	var steps []chainStep
	if goalID != uuid.Nil {
		steps = append(steps, chainStep{Kind: "goal", Text: nodeText(nodes[goalID])})
	}
	intentID := uuid.Nil
	added := map[uuid.UUID]bool{}
	if f.NodeID != nil {
		cur := *f.NodeID
		var rev []uuid.UUID
		seen := map[uuid.UUID]bool{}
		for cur != uuid.Nil && !seen[cur] {
			seen[cur] = true
			if n, ok := nodes[cur]; ok && n.Type == "intent" {
				intentID = cur
			}
			rev = append(rev, cur)
			parents := incoming[cur]
			if len(parents) == 0 {
				break
			}
			cur = parents[0]
		}
		for i := len(rev) - 1; i >= 0; i-- {
			n, ok := nodes[rev[i]]
			if !ok || n.Type == "goal" || added[n.ID] {
				continue
			}
			added[n.ID] = true
			steps = append(steps, chainStep{Kind: n.Type, Text: nodeText(n)})
		}
	}
	if intentID != uuid.Nil {
		for _, e := range g.Edges {
			if e.FromNodeID != intentID {
				continue
			}
			if n, ok := nodes[e.ToNodeID]; ok && (n.Type == "fact" || n.Type == "hint") && !added[n.ID] {
				added[n.ID] = true
				steps = append(steps, chainStep{Kind: n.Type, Text: nodeText(n)})
			}
		}
	}
	steps = append(steps, chainStep{Kind: "finding", Text: fmt.Sprintf("[%s] %s", strings.ToUpper(f.Severity), f.Title)})
	return steps
}

type engagementTaskFindings struct {
	Task     model.Task
	Findings []model.FindingDetail
	Graph    *model.Graph
}

func (s *Server) engagementReportMarkdown(w http.ResponseWriter, r *http.Request) {
	engID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	eng, err := s.store.GetEngagement(r.Context(), engID)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	totalAssets, testedAssets, err := s.store.AssetCoverageSummary(r.Context(), engID)
	if err != nil {
		s.storeErr(w, err, "coverage")
		return
	}
	tasks, _, err := s.store.ListTasks(r.Context(), store.TaskFilter{EngagementID: &engID, Limit: 500})
	if err != nil {
		s.storeErr(w, err, "tasks")
		return
	}
	var all []engagementTaskFindings
	counts := map[string]int{}
	for _, t := range tasks {
		fs, err := s.store.ListFindingsWithEvidence(r.Context(), t.ID)
		if err != nil {
			s.storeErr(w, err, "findings")
			return
		}
		g, err := s.store.GetGraph(r.Context(), t.ID)
		if err != nil {
			s.storeErr(w, err, "graph")
			return
		}
		for _, f := range fs {
			counts[f.Severity]++
		}
		all = append(all, engagementTaskFindings{Task: t, Findings: fs, Graph: g})
	}
	totalFindings := 0
	for _, n := range counts {
		totalFindings += n
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Hackbot Engagement Report — %s\n\n", eng.Name)
	fmt.Fprintf(&b, "- Engagement ID: `%s`\n", eng.ID)
	fmt.Fprintf(&b, "- Generated: %s\n", time.Now().UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "- Tasks: %d\n", len(tasks))
	fmt.Fprintf(&b, "- Assets: %d total, %d tested\n", totalAssets, testedAssets)
	fmt.Fprintf(&b, "- Findings: %d\n\n", totalFindings)

	b.WriteString("## Scope\n\n")
	b.WriteString(fencedJSON(eng.ScopeRules, 16<<10))
	b.WriteString("\n\n## Findings by severity\n\n")
	b.WriteString("| Severity | Count |\n|---|---|\n")
	for _, sev := range []string{"critical", "high", "medium", "low", "info"} {
		fmt.Fprintf(&b, "| %s | %d |\n", sev, counts[sev])
	}
	b.WriteString("\n")

	for _, sev := range []string{"critical", "high", "medium", "low", "info"} {
		type item struct {
			task model.Task
			f    model.FindingDetail
		}
		var group []item
		for _, tf := range all {
			for _, f := range tf.Findings {
				if f.Severity == sev {
					group = append(group, item{tf.Task, f})
				}
			}
		}
		if len(group) == 0 {
			continue
		}
		fmt.Fprintf(&b, "## %s\n\n", strings.ToUpper(sev))
		for i, it := range group {
			f, t := it.f, it.task
			var graph *model.Graph
			for _, tf := range all {
				if tf.Task.ID == t.ID {
					graph = tf.Graph
					break
				}
			}
			fmt.Fprintf(&b, "### %d. %s\n\n", i+1, f.Title)
			fmt.Fprintf(&b, "- Status: `%s`\n- Task: %s (`%s`)\n- Finding ID: `%s`\n", f.Status, t.Goal, t.ID, f.ID)
			s.appendFindingContext(&b, f)
			if f.Evidence != nil {
				fmt.Fprintf(&b, "- Evidence: `%s %s`", f.Evidence.Method, redactURLString(f.Evidence.URL))
				if f.Evidence.SHA256 != "" {
					fmt.Fprintf(&b, " — sha256 `%s`", f.Evidence.SHA256)
				}
				b.WriteString("\n")
			}
			b.WriteString("\n**Exploration chain**\n\n")
			for j, st := range findingChain(graph, f.Finding) {
				fmt.Fprintf(&b, "%d. `%s` — %s\n", j+1, st.Kind, strings.ReplaceAll(st.Text, "\n", " "))
			}
			b.WriteString("\n")
			if poc := fencedJSON(redactJSON(f.PoC), 24<<10); poc != "" {
				b.WriteString("**PoC**\n\n")
				b.WriteString(poc)
				b.WriteString("\n\n")
			}
			if f.Evidence != nil {
				b.WriteString("**Evidence request**\n\n")
				b.WriteString(orNone(fencedJSON(redactJSON(f.Evidence.Request), 24<<10)))
				b.WriteString("\n\n**Evidence response**\n\n")
				b.WriteString(orNone(fencedJSON(redactJSON(f.Evidence.Response), 24<<10)))
				b.WriteString("\n\n")
			}
		}
	}
	fmt.Fprintf(&b, "---\n\n_Generated by Hackbot %s._\n", Version)

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="hackbot-engagement-%s.md"`, engID))
	}
	_, _ = w.Write([]byte(b.String()))
}
