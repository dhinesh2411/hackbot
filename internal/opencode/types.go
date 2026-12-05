// Package opencode is Hackbot's driver for headless opencode sessions.
//
// Hackbot never calls a model provider directly. It renders provider + agent
// configuration from llm_profiles, starts `opencode run` in an isolated HOME,
// and materializes a plugin that registers native gated tools. The plugin is
// the enforcement point: every network/filesystem action calls the Hackbot gate
// before executing.
package opencode

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// ErrBudgetExceeded is returned when the per-session budget callback stops a run.
var ErrBudgetExceeded = errors.New("opencode: session budget exceeded")

// Role mirrors sessions.agent_role.
type Role string

const (
	RolePlanner  Role = "planner"
	RoleWorker   Role = "worker"
	RoleReporter Role = "reporter"
)

// Usage is cumulative session usage parsed from opencode's step_finish events.
type Usage struct {
	InputTokens     int64   `json:"input_tokens"`
	OutputTokens    int64   `json:"output_tokens"`
	ReasoningTokens int64   `json:"reasoning_tokens"`
	Turns           int     `json:"turns"`
	Cost            float64 `json:"cost"`
	Estimated       bool    `json:"estimated"`
}

// TotalTokens is the budget-relevant token count.
func (u Usage) TotalTokens() int64 {
	return u.InputTokens + u.OutputTokens + u.ReasoningTokens
}

// Event is a normalized opencode stream event for SSE/DB consumers.
type Event struct {
	Type      string         `json:"type"`
	SessionID string         `json:"session_id,omitempty"`
	Tool      string         `json:"tool,omitempty"`
	Input     any            `json:"input,omitempty"`
	Output    any            `json:"output,omitempty"`
	Text      string         `json:"text,omitempty"`
	Error     string         `json:"error,omitempty"`
	Raw       map[string]any `json:"raw,omitempty"`
	At        time.Time      `json:"at"`
}

// Sink receives stream events. Implementations must be fast/non-blocking.
type Sink interface {
	OnEvent(Event)
	OnUsage(Usage)
	OnSessionID(string)
}

// SessionSpec is one opencode invocation.
type SessionSpec struct {
	TaskID     uuid.UUID
	SessionID  uuid.UUID
	Role       Role
	Agent      string // --agent value (planner/worker/reporter)
	Model      string // resolved provider/model
	Workspace  string
	Prompt     string
	Env        []string
	Timeout    time.Duration
	DoneFiles  []string // session is considered complete once all exist
	Budget     func(Usage) bool
	HTTPAPIURL string // for diagnostics only
}

// Result is the outcome of one session.
type Result struct {
	OpenCodeSessionID string
	Text              string
	Usage             Usage
	ExitCode          int
	Done              bool // a DoneFile appeared
	Stderr            string
	Err               error
}

// Runner executes a session. CLI is the production implementation; tests can
// substitute scripted runners.
type Runner interface {
	Run(ctx context.Context, spec SessionSpec, sink Sink) (Result, error)
}

// NopSink ignores events.
type NopSink struct{}

func (NopSink) OnEvent(Event)      {}
func (NopSink) OnUsage(Usage)      {}
func (NopSink) OnSessionID(string) {}
