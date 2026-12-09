package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestMetrics(t *testing.T) {
	e := newEnv(t)
	code, body, hdr := e.raw(http.MethodGet, "/api/metrics")
	if code != http.StatusOK {
		t.Fatalf("metrics status = %d", code)
	}
	if !strings.Contains(hdr.Get("Content-Type"), "text/plain") {
		t.Fatalf("metrics content-type = %q", hdr.Get("Content-Type"))
	}
	for _, want := range []string{"hackbot_tasks", "hackbot_findings", "hackbot_build_info", "hackbot_skills"} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics missing %s:\n%s", want, body)
		}
	}
	anon := &env{t: t, base: testBaseURL, http: &http.Client{}}
	if code, _, _ := anon.request(http.MethodGet, "/api/metrics", nil); code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated metrics = %d", code)
	}
}
