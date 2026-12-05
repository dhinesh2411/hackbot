package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/dhinesh2411/hackbot/internal/model"
)

func TestRoleRouteMatrix(t *testing.T) {
	const (
		taskID    = "a2f8dac5-09b3-4f6c-8c51-1bbb1105c7d7"
		findingID = "61461081-d500-4e96-a947-27e98f939c9a"
		engID     = "38457c0a-0000-0000-0000-000000000000"
	)
	cases := []struct {
		name   string
		role   string
		method string
		path   string
		want   bool
	}{
		// admin
		{"admin users", "admin", http.MethodGet, "/api/users", true},
		{"admin rules", "admin", http.MethodPost, "/api/approval-rules", true},

		// offense
		{"offense tasks", "offense", http.MethodGet, "/api/tasks", true},
		{"offense task write", "offense", http.MethodPost, "/api/tasks", true},
		{"offense findings", "offense", http.MethodPost, "/api/findings", true},
		{"offense engagements read", "offense", http.MethodGet, "/api/engagements", true},
		{"offense report", "offense", http.MethodGet, "/api/engagements/" + engID + "/report.md", true},
		{"offense replay", "offense", http.MethodPost, "/api/evidence/" + findingID + "/replay", true},
		{"offense users denied", "offense", http.MethodGet, "/api/users", false},
		{"offense rules denied", "offense", http.MethodPost, "/api/approval-rules", false},
		{"offense audit denied", "offense", http.MethodGet, "/api/audit", false},

		// dfir
		{"dfir tasks read", "dfir", http.MethodGet, "/api/tasks", true},
		{"dfir task notes", "dfir", http.MethodPatch, "/api/tasks/" + taskID, true},
		{"dfir task start denied", "dfir", http.MethodPost, "/api/tasks/" + taskID + "/start", false},
		{"dfir finding notes", "dfir", http.MethodPatch, "/api/findings/" + findingID, true},
		{"dfir finding create denied", "dfir", http.MethodPost, "/api/findings", false},
		{"dfir rules read", "dfir", http.MethodGet, "/api/approval-rules", true},
		{"dfir rules write denied", "dfir", http.MethodPost, "/api/approval-rules", false},
		{"dfir users read", "dfir", http.MethodGet, "/api/users", true},
		{"dfir users write denied", "dfir", http.MethodPatch, "/api/users/" + taskID, false},
		{"dfir audit", "dfir", http.MethodGet, "/api/audit", true},
		{"dfir report", "dfir", http.MethodGet, "/api/engagements/" + engID + "/report.md", true},

		// blue
		{"blue findings read", "blue", http.MethodGet, "/api/findings", true},
		{"blue finding detected", "blue", http.MethodPatch, "/api/findings/" + findingID, true},
		{"blue evidence read", "blue", http.MethodGet, "/api/evidence", true},
		{"blue coverage", "blue", http.MethodGet, "/api/engagements/" + engID + "/coverage-graph", true},
		{"blue tasks denied", "blue", http.MethodGet, "/api/tasks", false},
		{"blue llm denied", "blue", http.MethodGet, "/api/llm-profiles", false},
		{"blue approvals denied", "blue", http.MethodGet, "/api/approvals", false},
		{"blue campaigns denied", "blue", http.MethodGet, "/api/campaigns", false},
		{"blue report denied", "blue", http.MethodGet, "/api/engagements/" + engID + "/report.md", false},

		// patch
		{"patch findings read", "patch", http.MethodGet, "/api/findings", true},
		{"patch finding status", "patch", http.MethodPatch, "/api/findings/" + findingID, true},
		{"patch retest", "patch", http.MethodPost, "/api/findings/" + findingID + "/retest", true},
		{"patch finding create denied", "patch", http.MethodPost, "/api/findings", false},
		{"patch evidence read", "patch", http.MethodGet, "/api/evidence", true},
		{"patch retests read", "patch", http.MethodGet, "/api/retests", true},
		{"patch tasks denied", "patch", http.MethodGet, "/api/tasks", false},
		{"patch approvals denied", "patch", http.MethodGet, "/api/approvals", false},
		{"patch llm denied", "patch", http.MethodGet, "/api/llm-profiles", false},
		{"patch campaigns denied", "patch", http.MethodGet, "/api/campaigns", false},
		{"patch users denied", "patch", http.MethodGet, "/api/users", false},
		{"patch audit denied", "patch", http.MethodGet, "/api/audit", false},

		// public/static
		{"me", "blue", http.MethodGet, "/api/me", true},
		{"attack lookup", "patch", http.MethodGet, "/api/attack/techniques", true},
		{"offense tool defs", "offense", http.MethodGet, "/api/tool-definitions", true},
		{"dfir tool defs", "dfir", http.MethodGet, "/api/tool-definitions", true},
		{"patch tool defs denied", "patch", http.MethodGet, "/api/tool-definitions", false},
		{"offense toolset write", "offense", http.MethodPut, "/api/engagements/" + engID + "/tools", true},
		{"dfir toolset write denied", "dfir", http.MethodPut, "/api/engagements/" + engID + "/tools", false},
		{"dfir mcp read", "dfir", http.MethodGet, "/api/mcp-servers", true},
		{"offense mcp write", "offense", http.MethodPost, "/api/mcp-servers", true},
		{"blue mcp denied", "blue", http.MethodGet, "/api/mcp-servers", false},
		{"scope preview read", "patch", http.MethodGet, "/api/engagements/" + engID + "/scope-preview", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := allowedForRole(tc.role, tc.method, tc.path); got != tc.want {
				t.Fatalf("allowedForRole(%q,%s,%s)=%v want %v", tc.role, tc.method, tc.path, got, tc.want)
			}
		})
	}
}

func TestPatchTransitionAllowed(t *testing.T) {
	cases := []struct {
		from, to string
		want     bool
	}{
		{"unverified", "assigned", true},
		{"verified", "assigned", true},
		{"open", "assigned", true},
		{"assigned", "patched", true},
		{"patched", "patched", true},
		{"reopened", "assigned", false},
		{"patched", "verified_fixed", false},
		{"assigned", "reopened", false},
	}
	for _, tc := range cases {
		if got := patchTransitionAllowed(tc.from, tc.to); got != tc.want {
			t.Errorf("patchTransitionAllowed(%q,%q)=%v want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestBlueSanitizationStripsRawFields(t *testing.T) {
	f := model.Finding{PoC: json.RawMessage(`{"curl":"curl -s https://target/x"}`)}
	sanitizeFinding(&f)
	if string(f.PoC) != "{}" {
		t.Fatalf("finding PoC not stripped: %s", f.PoC)
	}
	ev := model.Evidence{Request: json.RawMessage(`{"body":"secret"}`), Response: json.RawMessage(`{"body":"secret"}`)}
	sanitizeEvidence(&ev)
	if string(ev.Request) != "{}" || string(ev.Response) != "{}" {
		t.Fatalf("evidence not stripped: %s %s", ev.Request, ev.Response)
	}
}
