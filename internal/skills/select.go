package skills

import (
	"path"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
)

// SelectionRequest is the pure input for role skill selection.
type SelectionRequest struct {
	Goal   string
	Role   string
	Policy model.SkillPolicy
	Tags   []string
	Skills []model.Skill
}

// Selection is one selected skill and the reason/score persisted with it.
type Selection struct {
	SkillID      uuid.UUID
	Name         string
	Reason       string
	Score        float64
	ContentChars int
}

func SelectionKeywordList() []string {
	return []string{"xss", "sqli", "sql injection", "ssrf", "idor", "bola", "bfla", "graphql", "jwt", "oauth", "upload", "race", "cache", "cloud", "android", "ios", "llm", "mcp", "recon", "subdomain", "auth", "csrf", "xxe", "lfi", "rce", "ssti"}
}

func policyMatches(sk model.Skill, values []string) bool {
	if len(values) == 0 {
		return false
	}
	name := strings.ToLower(sk.Name)
	category := strings.ToLower(sk.Category)
	tags := make([]string, 0, len(sk.Tags))
	for _, t := range sk.Tags {
		tags = append(tags, strings.ToLower(t))
	}
	for _, raw := range values {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "" {
			continue
		}
		if name == v || category == v || strings.Contains(name, v) {
			return true
		}
		if ok, _ := path.Match(v, name); ok {
			return true
		}
		if ok, _ := path.Match(v, category); ok {
			return true
		}
		for _, t := range tags {
			if t == v || strings.Contains(t, v) {
				return true
			}
			if ok, _ := path.Match(v, t); ok {
				return true
			}
		}
	}
	return false
}

func roleCap(policy model.SkillPolicy, role string) int {
	var n int
	switch role {
	case "planner":
		n = policy.MaxPlanner
	case "reporter":
		n = policy.MaxReporter
	default:
		n = policy.MaxWorker
	}
	if n <= 0 {
		switch role {
		case "planner", "reporter":
			n = 2
		default:
			n = 6
		}
	}
	return n
}

// Select applies the engagement policy and deterministic scoring. It is shared
// by the auto-select API and task-start orchestration.
func Select(req SelectionRequest) []Selection {
	if req.Policy.Mode == "off" {
		return nil
	}
	if req.Policy.Mode == "" {
		req.Policy.Mode = "manual"
	}
	maxChars := req.Policy.MaxChars
	if maxChars <= 0 {
		maxChars = 40000
	}
	goal := strings.ToLower(req.Goal)
	role := strings.ToLower(req.Role)
	base := map[string]float64{
		"bb-methodology": 1000, "evidence-hygiene": 900,
		"report-writing": 800, "redteam-report-template": 800,
	}
	type scored struct {
		sk    model.Skill
		score float64
	}
	scores := make([]scored, 0, len(req.Skills))
	for _, sk := range req.Skills {
		if policyMatches(sk, req.Policy.Exclude) {
			continue
		}
		if len(req.Policy.Include) > 0 && !policyMatches(sk, req.Policy.Include) {
			continue
		}
		name := strings.ToLower(sk.Name)
		score := base[name]
		for _, kw := range SelectionKeywordList() {
			if strings.Contains(goal, kw) &&
				(strings.Contains(name, kw) || strings.Contains(strings.ToLower(sk.Description), kw)) {
				score += 10
			}
		}
		for _, tag := range sk.Tags {
			for _, assetTag := range req.Tags {
				if strings.EqualFold(tag, assetTag) {
					score += 3
				}
			}
		}
		if name == "bb-methodology" ||
			(role == "worker" && name == "evidence-hygiene") ||
			(role == "reporter" && strings.Contains(name, "report")) {
			score += 100
		}
		if score > 0 {
			scores = append(scores, scored{sk: sk, score: score})
		}
	}
	sort.SliceStable(scores, func(i, j int) bool {
		if scores[i].score == scores[j].score {
			return scores[i].sk.Name < scores[j].sk.Name
		}
		return scores[i].score > scores[j].score
	})
	out := []Selection{}
	totalChars := 0
	for _, item := range scores {
		if len(out) >= roleCap(req.Policy, role) {
			break
		}
		if item.sk.ContentChars > 0 && totalChars+item.sk.ContentChars > maxChars {
			continue
		}
		out = append(out, Selection{
			SkillID: item.sk.ID, Name: item.sk.Name,
			Reason: "auto: policy/goal/tags/category", Score: item.score,
			ContentChars: item.sk.ContentChars,
		})
		totalChars += item.sk.ContentChars
	}
	return out
}
