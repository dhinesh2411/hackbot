package opencode

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

// EnvOptions describes the child environment.
type EnvOptions struct {
	Workspace        *Workspace
	Home             string // real HOME (for opencode's own provider auth)
	APIURL           string
	APIToken         string
	TaskID           uuid.UUID
	SessionID        uuid.UUID
	IntentNodeID     *uuid.UUID
	FindingThreshold string
	ApprovalTimeout  time.Duration
	ProviderEnv      map[string]string // host provider env names to pass through
	AgentRole        string
	ToolsJSON        string
	BrowserURL       string
	BrowserToken     string
	DisableHTTPShell bool
}

// BuildEnv constructs a minimal child environment. Hackbot's own secrets
// (JWT secret, encryption key, DB URL, admin password) are never included.
func BuildEnv(o EnvOptions) []string {
	w := o.Workspace
	home := o.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	env := map[string]string{
		"PATH":                               os.Getenv("PATH"),
		"HOME":                               home,
		"XDG_CONFIG_HOME":                    w.ConfigDir,
		"TMPDIR":                             w.TmpDir,
		"PWD":                                w.Root,
		"HACKBOT_API_URL":                    strings.TrimRight(o.APIURL, "/"),
		"HACKBOT_API_TOKEN":                  o.APIToken,
		"HACKBOT_TASK_ID":                    o.TaskID.String(),
		"HACKBOT_SESSION_ID":                 o.SessionID.String(),
		"HACKBOT_OUTPUT_DIR":                 w.OutputDir,
		"HACKBOT_WORKSPACE":                  w.Root,
		"HACKBOT_FINDING_EVIDENCE_THRESHOLD": o.FindingThreshold,
	}
	for _, k := range []string{"LANG", "LC_ALL", "TERM", "TZ"} {
		if v := os.Getenv(k); v != "" {
			env[k] = v
		}
	}
	if o.IntentNodeID != nil {
		env["HACKBOT_INTENT_NODE_ID"] = o.IntentNodeID.String()
	}
	if o.ApprovalTimeout > 0 {
		env["HACKBOT_APPROVAL_TIMEOUT_MS"] = fmt.Sprintf("%d", o.ApprovalTimeout.Milliseconds())
	}
	if o.AgentRole != "" {
		env["HACKBOT_AGENT_ROLE"] = o.AgentRole
	}
	if o.ToolsJSON != "" {
		env["HACKBOT_TOOLS_JSON"] = o.ToolsJSON
	}
	if o.BrowserURL != "" {
		env["HACKBOT_BROWSER_URL"] = strings.TrimRight(o.BrowserURL, "/")
	}
	if o.BrowserToken != "" {
		env["HACKBOT_BROWSER_TOKEN"] = o.BrowserToken
	}
	if o.DisableHTTPShell {
		env["HACKBOT_DISABLE_HTTP_SHELL"] = "1"
	}
	for k, v := range o.ProviderEnv {
		env[k] = v
	}
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	return out
}

// DefaultProviderEnvNames are passed through from the host for native profiles
// that rely on opencode's built-in provider environment auth.
func DefaultProviderEnvNames() []string {
	return []string{
		"GEMINI_API_KEY",
		"GOOGLE_GENERATIVE_AI_API_KEY",
		"GOOGLE_API_KEY",
		"ANTHROPIC_API_KEY",
		"OPENAI_API_KEY",
		"OPENROUTER_API_KEY",
		"OPENCODE_API_KEY",
		"OPENCODE_CONSOLE_TOKEN",
	}
}

// CollectProviderEnv reads the allowlisted provider env from the host.
func CollectProviderEnv(names []string) map[string]string {
	out := map[string]string{}
	for _, n := range names {
		if v := os.Getenv(n); v != "" {
			out[n] = v
		}
	}
	return out
}
