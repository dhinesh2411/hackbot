package opencode

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type captureSink struct {
	mu     sync.Mutex
	ids    []string
	events []Event
	usage  []Usage
}

func (s *captureSink) OnEvent(e Event) { s.mu.Lock(); s.events = append(s.events, e); s.mu.Unlock() }
func (s *captureSink) OnUsage(u Usage) { s.mu.Lock(); s.usage = append(s.usage, u); s.mu.Unlock() }
func (s *captureSink) OnSessionID(id string) {
	s.mu.Lock()
	s.ids = append(s.ids, id)
	s.mu.Unlock()
}

func TestCLIRunnerParsesEvents(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-opencode")
	script := `#!/bin/sh
cat <<'JSON'
{"type":"step_start","sessionID":"ses_test","part":{"type":"step-start"}}
{"type":"text","sessionID":"ses_test","part":{"text":"hello from driver"}}
{"type":"tool_use","sessionID":"ses_test","part":{"tool":"hackbot_http_request","state":{"status":"completed","input":{"url":"http://x"},"output":"ok"}}}
{"type":"step_finish","sessionID":"ses_test","part":{"cost":0.001,"tokens":{"input":10,"output":2,"reasoning":1}}}
JSON
exit 0
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	sink := &captureSink{}
	runner := NewCLIRunner(bin, nil)
	ws := t.TempDir()
	res, err := runner.Run(context.Background(), SessionSpec{
		Agent: "worker", Model: "fake/model", Workspace: ws,
		Prompt: "test", Timeout: 5 * time.Second,
	}, sink)
	if err != nil {
		t.Fatal(err)
	}
	if res.OpenCodeSessionID != "ses_test" {
		t.Fatalf("session id = %q", res.OpenCodeSessionID)
	}
	if res.Text != "hello from driver" {
		t.Fatalf("text = %q", res.Text)
	}
	if res.Usage.InputTokens != 10 || res.Usage.OutputTokens != 2 || res.Usage.ReasoningTokens != 1 || res.Usage.Turns != 1 {
		t.Fatalf("usage = %+v", res.Usage)
	}
	if len(sink.ids) != 1 || sink.ids[0] != "ses_test" {
		t.Fatalf("ids = %v", sink.ids)
	}
	var sawText, sawTool bool
	for _, e := range sink.events {
		if e.Type == "text" && e.Text == "hello from driver" {
			sawText = true
		}
		if e.Type == "tool_use" && e.Tool == "hackbot_http_request" {
			sawTool = true
		}
	}
	if !sawText || !sawTool {
		t.Fatalf("events = %+v", sink.events)
	}
}

func TestCLIRunnerTimeoutKillsSession(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "slow-opencode")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := NewCLIRunner(bin, nil).Run(context.Background(), SessionSpec{
		Agent: "worker", Workspace: t.TempDir(), Prompt: "hang", Timeout: 300 * time.Millisecond,
	}, &captureSink{})
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Fatalf("timeout took too long: %s", elapsed)
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("error = %v", err)
	}
}

func TestPluginUsesManualRedirects(t *testing.T) {
	src := PluginSource()
	if !strings.Contains(string(src), `redirect: "manual"`) {
		t.Fatal("HTTP tool must not follow redirects (scope bypass)")
	}
}
