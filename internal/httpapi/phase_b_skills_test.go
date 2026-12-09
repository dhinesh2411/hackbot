package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/store"
)

func seedSkill(t *testing.T, name, desc, content string, tags []string, enabled bool) uuid.UUID {
	t.Helper()
	s, err := testServer.Store().UpsertImportedSkill(context.Background(), store.SkillImportParams{
		Name: name, Description: desc, Source: "imported", Content: content,
		Tags: tags, ContentChars: len(content), Enabled: enabled,
	})
	if err != nil {
		t.Fatalf("seed skill %s: %v", name, err)
	}
	return s.ID
}

func TestListSkillsMetadataNoContent(t *testing.T) {
	e := newEnv(t)
	prefix := "meta-" + uuid.NewString()[:8]
	id := seedSkill(t, prefix+"-alpha", "alpha description", "SECRET_CONTENT_ALPHA", []string{"web"}, true)
	out := e.expect(http.MethodGet, "/api/skills?q="+prefix, nil, http.StatusOK)
	items := items(out)
	if len(items) != 1 {
		t.Fatalf("items: %#v", out)
	}
	item := obj(items[0])
	if str(item["id"]) != id.String() || item["content"] != nil || item["files"] != nil {
		t.Fatalf("metadata item: %#v", item)
	}
	raw := string(mustJSON(t, out))
	if strings.Contains(raw, "SECRET_CONTENT_ALPHA") || strings.Contains(raw, `"content"`) || strings.Contains(raw, `"files"`) {
		t.Fatalf("metadata list leaked content: %s", raw)
	}
	full := e.expect(http.MethodGet, "/api/skills/"+id.String(), nil, http.StatusOK)
	if str(full["content"]) != "SECRET_CONTENT_ALPHA" {
		t.Fatalf("full skill content missing: %#v", full)
	}
}

func TestListSkillsMetadataPagination(t *testing.T) {
	e := newEnv(t)
	prefix := "page-" + uuid.NewString()[:8]
	for i, name := range []string{"a", "b", "c"} {
		seedSkill(t, prefix+"-"+name, "description "+name, strings.Repeat("x", i+1), nil, true)
	}
	first := e.expect(http.MethodGet, "/api/skills?q="+prefix+"&limit=2&offset=0", nil, http.StatusOK)
	if len(items(first)) != 2 || num(first["total"]) != 3 || num(first["limit"]) != 2 {
		t.Fatalf("first page: %#v", first)
	}
	second := e.expect(http.MethodGet, "/api/skills?q="+prefix+"&limit=2&offset=2", nil, http.StatusOK)
	if len(items(second)) != 1 || num(second["offset"]) != 2 {
		t.Fatalf("second page: %#v", second)
	}
}

func TestGetSkillFullContent(t *testing.T) {
	e := newEnv(t)
	name := "full-" + uuid.NewString()[:8]
	id := seedSkill(t, name, "full description", "# Full\nbody", []string{"tag"}, true)
	out := e.expect(http.MethodGet, "/api/skills/"+id.String(), nil, http.StatusOK)
	if str(out["content"]) != "# Full\nbody" || str(out["name"]) != name {
		t.Fatalf("full skill: %#v", out)
	}
}

func TestSkillSearchByQAndTag(t *testing.T) {
	e := newEnv(t)
	prefix := "search-" + uuid.NewString()[:8]
	seedSkill(t, prefix+"-alpha", "alpha matching", "alpha", []string{"redteam"}, true)
	seedSkill(t, prefix+"-beta", "beta matching", "beta", []string{"web"}, true)
	out := e.expect(http.MethodGet, "/api/skills/search?q="+prefix+"-alpha&tag=redteam", nil, http.StatusOK)
	if len(items(out)) != 1 || str(obj(items(out)[0])["name"]) != prefix+"-alpha" {
		t.Fatalf("search result: %#v", out)
	}
}

func skillPolicyBody(mode string, worker, planner, reporter, chars int, include, exclude []string) map[string]any {
	return map[string]any{"mode": mode, "max_worker": worker, "max_planner": planner,
		"max_reporter": reporter, "max_chars": chars, "include": include, "exclude": exclude}
}

func TestSkillPolicyCaps(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase-b-policy-caps")
	task := makeTask(t, e, eng)
	seedSkill(t, "bb-methodology", "base", strings.Repeat("b", 100), nil, true)
	seedSkill(t, "evidence-hygiene", "base", strings.Repeat("e", 100), nil, true)
	e.expect(http.MethodPut, "/api/engagements/"+eng+"/skill-policy", skillPolicyBody("auto", 1, 1, 1, 5000, []string{"bb-methodology", "evidence-hygiene"}, nil), http.StatusOK)
	out := e.expect(http.MethodPost, "/api/tasks/"+task+"/skills/auto", map[string]any{"role": "worker"}, http.StatusOK)
	skills := obj(out)["skills"].([]any)
	if len(skills) > 1 {
		t.Fatalf("max_worker cap ignored: %#v", out)
	}
	if num(out["total_chars"]) > 5000 {
		t.Fatalf("max_chars cap ignored: %#v", out)
	}
}

func TestAutoSelectStoresReasonScore(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase-b-auto-reason")
	task := makeTask(t, e, eng)
	seedSkill(t, "bb-methodology", "base", "base content", nil, true)
	e.expect(http.MethodPut, "/api/engagements/"+eng+"/skill-policy", skillPolicyBody("auto", 2, 2, 2, 40000, []string{"bb-methodology"}, nil), http.StatusOK)
	e.expect(http.MethodPost, "/api/tasks/"+task+"/skills/auto", map[string]any{"role": "worker"}, http.StatusOK)
	rows, err := testPool.Query(context.Background(), `SELECT reason, score FROM task_role_skills WHERE task_id=$1 AND role='worker'`, mustUUID(t, task))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var reason string
		var score float64
		if err := rows.Scan(&reason, &score); err != nil {
			t.Fatal(err)
		}
		if reason != "" && score > 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("auto-selected task skills lack reason/score")
	}
}

func TestSkillPolicyGlobInclude(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase-b-policy-glob")
	task := makeTask(t, e, eng)
	seedSkill(t, "hunt-xss", "xss", "xss content", []string{"xss"}, true)
	seedSkill(t, "hunt-sqli", "sqli", "sqli content", []string{"sqli"}, true)
	seedSkill(t, "unrelated", "other", "other content", nil, true)
	e.expect(http.MethodPut, "/api/engagements/"+eng+"/skill-policy", skillPolicyBody("auto", 2, 2, 2, 40000, []string{"hunt-*"}, nil), http.StatusOK)
	out := e.expect(http.MethodPost, "/api/tasks/"+task+"/skills/auto", map[string]any{"role": "worker"}, http.StatusOK)
	for _, raw := range out["skills"].([]any) {
		name := str(obj(raw)["name"])
		if name == "unrelated" {
			t.Fatalf("glob include selected unrelated skill: %#v", out)
		}
	}
}
