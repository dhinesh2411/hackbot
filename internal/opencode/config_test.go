package opencode

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestModelRef(t *testing.T) {
	native := ResolvedProfile{Name: "gem", Format: "native", Model: "google/gemini-2.5-flash-lite"}
	ref, err := ModelRef(native)
	if err != nil || ref != "google/gemini-2.5-flash-lite" {
		t.Fatalf("native ref = %q %v", ref, err)
	}
	bad := ResolvedProfile{Name: "gem", Format: "native", Model: "no-provider"}
	if _, err := ModelRef(bad); err == nil {
		t.Fatal("native model without provider accepted")
	}
	custom := ResolvedProfile{ID: uuid.MustParse("11111111-2222-3333-4444-555555555555"), Name: "Deep Seek", Format: "openai-compatible", Model: "deepseek-v4.1-flash"}
	ref, err = ModelRef(custom)
	if err != nil || !strings.HasPrefix(ref, "hb_deep_seek_11111111/") {
		t.Fatalf("custom ref = %q %v", ref, err)
	}
}

func TestRenderPermissionsAndRedaction(t *testing.T) {
	planner := ResolvedProfile{ID: uuid.New(), Name: "planner", Format: "native", Model: "google/gemini"}
	worker := ResolvedProfile{
		ID: uuid.New(), Name: "worker", Format: "openai-compatible",
		BaseURL: "http://127.0.0.1:11434/v1", Model: "local", APIKey: "sk-secret-value",
		Extra: map[string]string{"X-Team": "red"},
	}
	raw, err := Render(RenderOptions{Agents: []AgentSpec{
		{Agent: "planner", Profile: planner, Model: "google/gemini", Prompt: "p", Steps: 5},
		{Agent: "worker", Profile: worker, Model: mustRef(t, worker), Prompt: "w", Steps: 10},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "sk-secret-value") {
		t.Fatal("unredacted render should carry the provider key")
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	agents := cfg["agent"].(map[string]any)
	plannerPerm := agents["planner"].(map[string]any)["permission"].(map[string]any)
	workerPerm := agents["worker"].(map[string]any)["permission"].(map[string]any)
	if plannerPerm["*"] != "deny" || plannerPerm["hackbot_submit_intents"] != "allow" {
		t.Fatalf("planner permissions = %v", plannerPerm)
	}
	if plannerPerm["hackbot_http_request"] != nil {
		t.Fatalf("planner can use http_request: %v", plannerPerm)
	}
	if workerPerm["hackbot_http_request"] != "allow" || workerPerm["hackbot_record_finding"] != "allow" || workerPerm["hackbot_list_findings"] != "allow" || workerPerm["hackbot_oob"] != "allow" || workerPerm["hackbot_h1_search"] != "allow" || workerPerm["hackbot_submit_intents"] != nil {
		t.Fatalf("worker permissions = %v", workerPerm)
	}
	providers := cfg["provider"].(map[string]any)
	var found bool
	for _, p := range providers {
		pm := p.(map[string]any)
		if pm["npm"] == "@ai-sdk/openai-compatible" {
			found = true
			if pm["options"].(map[string]any)["apiKey"] != "sk-secret-value" {
				t.Fatalf("provider = %v", pm)
			}
			if pm["headers"].(map[string]any)["X-Team"] != "red" {
				t.Fatalf("headers = %v", pm["headers"])
			}
		}
	}
	if !found {
		t.Fatal("openai-compatible provider missing")
	}

	redacted, err := Render(RenderOptions{Agents: []AgentSpec{
		{Agent: "worker", Profile: worker, Model: mustRef(t, worker), Prompt: "w", Steps: 10},
	}, Redact: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(redacted), "sk-secret-value") || !strings.Contains(string(redacted), `"apiKey": "***"`) {
		t.Fatalf("redaction failed: %s", redacted)
	}
}

func mustRef(t *testing.T, p ResolvedProfile) string {
	t.Helper()
	ref, err := ModelRef(p)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestBuildEnvDoesNotLeakHackbotSecrets(t *testing.T) {
	ws := &Workspace{Root: "/tmp/ws", ConfigDir: "/tmp/ws/config", OutputDir: "/tmp/ws/output", TmpDir: "/tmp/ws/tmp"}
	env := BuildEnv(EnvOptions{
		Workspace: ws, Home: "/home/tester", APIURL: "http://127.0.0.1:8080", APIToken: "jwt",
		TaskID:           uuid.MustParse("11111111-1111-1111-1111-111111111111"),
		SessionID:        uuid.MustParse("22222222-2222-2222-2222-222222222222"),
		IntentNodeID:     func() *uuid.UUID { u := uuid.MustParse("33333333-3333-3333-3333-333333333333"); return &u }(),
		FindingThreshold: "high", ProviderEnv: map[string]string{"GEMINI_API_KEY": "provider-key"},
	})
	joined := strings.Join(env, "\n")
	for _, want := range []string{"XDG_CONFIG_HOME=/tmp/ws/config", "HOME=/home/tester", "HACKBOT_API_TOKEN=jwt", "HACKBOT_INTENT_NODE_ID=33333333", "GEMINI_API_KEY=provider-key"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("env missing %q:\n%s", want, joined)
		}
	}
	for _, leak := range []string{"HACKBOT_JWT_SECRET", "HACKBOT_DATABASE_URL", "HACKBOT_ENCRYPTION_KEY", "HACKBOT_AUTH_PASSWORD"} {
		if strings.Contains(joined, leak) {
			t.Fatalf("env leaked %q", leak)
		}
	}
}

func TestPluginSourceSyntax(t *testing.T) {
	src := PluginSource()
	for _, want := range []string{"codemode: false", "hackbot_http_request", "hackbot_record_finding", "hackbot_submit_intents"} {
		if !strings.Contains(string(src), want) {
			t.Fatalf("plugin missing %q", want)
		}
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	path := filepath.Join(t.TempDir(), "hackbot.mjs")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "--check", path).CombinedOutput()
	if err != nil {
		t.Fatalf("node --check: %v\n%s", err, out)
	}
}
