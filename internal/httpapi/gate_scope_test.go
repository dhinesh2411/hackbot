package httpapi

import (
	"encoding/json"
	"testing"

	"github.com/dhinesh2411/hackbot/internal/toolcall"
)

func TestOpaqueRunCommandRequiresHuman(t *testing.T) {
	cases := []struct {
		name string
		tool string
		cmd  string
		want bool
	}{
		{"script file has no extractable target", "hackbot_run_command", "python3 poc.py", true},
		{"opaque script with dummy arg still has no target", "hackbot_run_command", "python3 poc.py --note hello", true},
		{"interpreter with an in-scope-looking arg is still opaque", "hackbot_run_command", "python3 poc.py http://app.example.com/api", true},
		{"direct script with an in-scope-looking arg is still opaque", "hackbot_run_command", "./poc.sh http://app.example.com/api", true},
		{"empty command is opaque", "hackbot_run_command", "", true},
		{"network argv is not opaque", "hackbot_run_command", "curl http://app.example.com/api", false},
		{"non-shell tool is not opaque", "hackbot_http_request", "python3 poc.py", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(map[string]string{"command": tc.cmd})
			p := toolcall.Parse(tc.tool, raw)
			if got := isOpaqueRunCommand(tc.tool, p); got != tc.want {
				t.Fatalf("isOpaqueRunCommand(%q, %q) = %v, want %v (targets=%v)", tc.tool, tc.cmd, got, tc.want, p.Targets)
			}
		})
	}
}
