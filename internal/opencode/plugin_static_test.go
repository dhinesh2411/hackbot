package opencode_test

import (
	"os"
	"strings"
	"testing"
)

func TestPluginToolsWorkerOnlyAndGated(t *testing.T) {
	b, err := os.ReadFile("../opencode/plugin/hackbot.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, bad := range []string{"hackbot_jwt", "hackbot_vuln_probe", "hackbot_default_creds"} {
		if strings.Contains(s, bad) {
			t.Fatalf("removed tool still present: %s", bad)
		}
	}
	startRun := strings.Index(s, "async function runCommand")
	endRun := strings.Index(s, "async function runRegistryTool")
	if startRun >= 0 && endRun > startRun && strings.Contains(s[startRun:endRun], "spec.name") {
		t.Fatal("runCommand references spec.name")
	}
	if !strings.Contains(s, `String(spec.name || "").replace(/^hackbot_tool_/, "").toLowerCase()`) {
		t.Fatal("registry source normalization missing")
	}
	worker := strings.Index(s, `if (AGENT_ROLE === "worker")`)
	if worker < 0 {
		t.Fatal("worker block missing")
	}
	for _, name := range []string{"hackbot_list_findings", "hackbot_oob", "hackbot_h1_search", "hackbot_endpoint_import", "hackbot_verify_finding"} {
		i := strings.Index(s, `name: "`+name+`"`)
		if i < 0 || i < worker {
			t.Fatalf("%s not inside worker block", name)
		}
		seg := s[i : i+6000]
		if !strings.Contains(seg, "gate(") || !strings.Contains(seg, "finish(") {
			t.Fatalf("%s lacks gate/finish", name)
		}
	}
}

func TestPluginHasNoUngatedToolHandlers(t *testing.T) {
	b, err := os.ReadFile("../opencode/plugin/hackbot.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for {
		i := strings.Index(s, "editor.add({")
		if i < 0 {
			break
		}
		end := i + 3500
		if end > len(s) {
			end = len(s)
		}
		seg := s[i:end]
		if strings.Contains(seg, "execute:") && !strings.Contains(seg, "gate(") {
			allowed := []string{"execute: httpRequest", "execute: runCommand", "execute: browserTool", "execute: recordFinding", "execute: runRegistryTool", "execute: hackbotLogin", "execute: hackbotAs", "execute: submitIntents", "execute: submitWorkerReport", "execute: redTeamArsenal", "execute: redTeamPlaybook"}
			ok := false
			for _, a := range allowed {
				if strings.Contains(seg, a) {
					ok = true
					break
				}
			}
			if !ok {
				n := 120
				if len(seg) < n {
					n = len(seg)
				}
				t.Fatalf("ungated editor.add near: %s", seg[:n])
			}
		}
		s = s[i+len("editor.add({"):]
	}
}

func TestBearerPrincipalStorageTokenAndAutoIngestSource(t *testing.T) {
	b, err := os.ReadFile("../opencode/plugin/hackbot.js")
	if err != nil {
		t.Fatal(err)
	}
	h, err := os.ReadFile("../opencode/plugin/session_helpers.mjs")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b) + string(h)
	for _, needle := range []string{
		`principal.token_storage_key`, `Authorization = "Bearer "`,
		`merged.set(String(k).toLowerCase()`} {
		if !strings.Contains(s, needle) {
			t.Fatalf("missing plugin auth behavior: %s", needle)
		}
	}
	for _, needle := range []string{
		`.replace(/^hackbot_tool_/, "")`,
		`/api/tasks/` + `" + TASK_ID + "/endpoints/import`,
	} {
		if !strings.Contains(string(b), needle) {
			t.Fatalf("missing plugin ingest behavior: %s", needle)
		}
	}
}

func TestHTTPRequestPrincipalAndRetrySchema(t *testing.T) {
	b, err := os.ReadFile("../opencode/plugin/hackbot.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, needle := range []string{
		`principal_id: { type: "string" }`,
		`retry_on_auth: { type: "boolean" }`,
	} {
		if !strings.Contains(s, needle) {
			t.Fatalf("missing http_request schema field: %s", needle)
		}
	}
	start := strings.Index(s, "async function httpRequest")
	end := strings.Index(s, "function safeEnv")
	if start < 0 || end <= start {
		t.Fatal("httpRequest function not found")
	}
	body := s[start:end]
	if !strings.Contains(body, "principal_id: ctx.principalID") {
		t.Fatal("httpRequest does not use resolved principal_id")
	}
	if strings.Contains(body, "principal_id: activePrincipalID") {
		t.Fatal("httpRequest evidence still uses activePrincipalID")
	}
}

func TestBrowserPerPrincipalSchemaAndEvidence(t *testing.T) {
	b, err := os.ReadFile("../opencode/plugin/hackbot.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `principal_id: { type: "string" }`) {
		t.Fatal("hackbot_browser schema missing principal_id")
	}
	start := strings.Index(s, "async function browserTool")
	end := strings.Index(s, "async function fetchPrincipal")
	if start < 0 || end <= start {
		t.Fatal("browserTool function not found")
	}
	body := s[start:end]
	if !strings.Contains(body, "captureBrowserNetwork(out.network, pid)") {
		t.Fatal("browser network evidence does not use resolved principal")
	}
	if strings.Contains(body, "principal_id: activePrincipalID") {
		t.Fatal("browser evidence still uses activePrincipalID")
	}
	if !strings.Contains(s, `principal_id: input.principal_id || ""`) {
		t.Fatal("bridgeCall does not send principal_id")
	}
}
