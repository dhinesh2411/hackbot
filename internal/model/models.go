// Package model contains API/domain types shared by the store and HTTP layers.
package model

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ── enums (mirrored by CHECK constraints in db/migrations) ───────────────────

var (
	AssetTypes      = []string{"domain", "subdomain", "ip", "service", "endpoint"}
	NodeTypes       = []string{"goal", "intent", "fact", "finding", "hint"}
	EdgeKinds       = []string{"spawns", "derived_from", "yields", "proves"}
	Severities      = []string{"info", "low", "medium", "high", "critical"}
	FindingStatuses = []string{"unverified", "verified", "fixed", "wont_fix",
		"open", "assigned", "patched", "retest_requested", "verified_fixed", "reopened"}
	TaskStatuses         = []string{"queued", "planning", "running", "paused", "awaiting_approval", "completed", "failed", "cancelled", "stalled"}
	AgentRoles           = []string{"planner", "worker", "reporter"}
	UserRoles            = []string{"offense", "dfir", "blue", "patch", "admin"}
	CampaignStatuses     = []string{"active", "objective_reached", "closed"}
	DetectedStates       = []string{"yes", "no", "unknown"}
	SessionStatuses      = []string{"starting", "running", "completed", "failed", "cancelled"}
	ToolStatuses         = []string{"pending_approval", "approved", "denied", "running", "completed", "failed", "scope_blocked"}
	Decisions            = []string{"pending", "approved", "denied", "expired"}
	DecidedBys           = []string{"human", "rule", "system"}
	ProfileFormats       = []string{"anthropic", "openai", "openai-compatible", "native"}
	RuleMatchTypes       = []string{"string", "regex", "argv_prefix"}
	RuleEffects          = []string{"auto_approve", "require_approval", "deny"}
	MessageRoles         = []string{"human", "agent", "system"}
	ToolCategories       = []string{"recon", "web_probe", "fuzzing", "vuln_scan", "injection", "js_analysis", "tls", "misc"}
	RiskTiers            = []string{"safe", "needs_approval", "destructive"}
	ToolKinds            = []string{"local_binary", "mcp_server"}
	ApprovalModes        = []string{"manual", "semi", "auto"}
	MCPTransports        = []string{"stdio", "http", "sse"}
	MCPAgentRoles        = []string{"planner", "worker", "reporter"}
	SkillSources         = []string{"builtin", "imported", "ai-generated"}
	AgentBaseRoles       = []string{"planner", "worker", "reporter"}
	PrincipalAuthMethods = []string{"form", "basic", "bearer", "cookie"}
	RedTeamStatuses      = []string{"draft", "approved", "active", "paused", "complete", "archived"}
	CoverageProfiles     = []string{"quick", "standard", "deep"}

	// VulnerabilityClasses is the shared Coverage Matrix class set. The HTTP
	// layer accepts aliases and canonicalizes them into one of these values;
	// the store uses the same list to compute matrix totals.
	VulnerabilityClasses = []string{
		"IDOR", "BFLA", "SQLi", "XSS", "SSRF", "business_logic", "auth_bypass", "injection_other",
		"path_traversal", "arbitrary_file_write", "file_upload", "command_injection",
		"information_disclosure", "XXE", "CSRF", "open_redirect", "SSTI", "NoSQLi",
		"LDAP_injection", "race_condition",
	}
	RedTeamPhaseStatuses = []string{"planned", "running", "done", "skipped"}
)

// Contains reports whether v is one of allowed.
func Contains(allowed []string, v string) bool {
	for _, a := range allowed {
		if a == v {
			return true
		}
	}
	return false
}

// CoverageClasses returns the matrix class set for a profile. Evidence and
// findings may use any canonical class; the profile only controls how many
// cells the matrix counts and displays.
func CoverageClasses(profile string) []string {
	switch strings.ToLower(strings.TrimSpace(profile)) {
	case "quick":
		return []string{"IDOR", "BFLA", "SQLi", "XSS", "SSRF", "auth_bypass"}
	case "deep":
		return append([]string{}, VulnerabilityClasses...)
	default: // standard
		return []string{
			"IDOR", "BFLA", "SQLi", "XSS", "SSRF", "business_logic", "auth_bypass",
			"path_traversal", "arbitrary_file_write", "file_upload", "command_injection",
			"information_disclosure",
		}
	}
}

// NormalizeApprovalMode maps the human-facing names (human, semi-human,
// full-auto) and common aliases onto the three canonical stored modes. It also
// returns false for an unknown mode so handlers can reject it.
func NormalizeApprovalMode(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "semi", "semi-human", "semi_human", "semi-auto", "semi_auto", "semi automatic", "semi-automatic":
		return "semi", true
	case "manual", "human", "human-in-the-loop", "hitl":
		return "manual", true
	case "auto", "full-auto", "full_auto", "automatic", "fully-automatic", "autonomous", "no-approval":
		return "auto", true
	default:
		return "", false
	}
}

// ── entities ─────────────────────────────────────────────────────────────────

type Engagement struct {
	ID              uuid.UUID       `json:"id"`
	Name            string          `json:"name"`
	ScopeRules      json.RawMessage `json:"scope_rules"`
	CoverageProfile string          `json:"coverage_profile"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

type Asset struct {
	ID           uuid.UUID  `json:"id"`
	EngagementID uuid.UUID  `json:"engagement_id"`
	Type         string     `json:"type"`
	Value        string     `json:"value"`
	ParentID     *uuid.UUID `json:"parent_id"`
	DiscoveredBy string     `json:"discovered_by"`
	CreatedAt    time.Time  `json:"created_at"`
}

// AssetWithCoverage is the UI-facing asset row (see asset_coverage view).
type AssetWithCoverage struct {
	Asset
	Tested         bool       `json:"tested"`
	FindingsCount  int64      `json:"findings_count"`
	LastActivityAt *time.Time `json:"last_activity_at"`
}

type LLMProfile struct {
	ID           uuid.UUID       `json:"id"`
	Name         string          `json:"name"`
	Format       string          `json:"format"`
	BaseURL      string          `json:"base_url"`
	Model        string          `json:"model"`
	APIKeyLast4  string          `json:"api_key_last4"`
	HasAPIKey    bool            `json:"has_api_key"`
	ExtraHeaders json.RawMessage `json:"extra_headers"`
	Enabled      bool            `json:"enabled"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

type Task struct {
	ID                    uuid.UUID       `json:"id"`
	EngagementID          uuid.UUID       `json:"engagement_id"`
	Goal                  string          `json:"goal"`
	Status                string          `json:"status"`
	LLMProfileID          *uuid.UUID      `json:"llm_profile_id"`
	BudgetTokens          int64           `json:"budget_tokens"`
	BudgetTurns           int             `json:"budget_turns"`
	TokensUsed            int64           `json:"tokens_used"`
	TurnsUsed             int             `json:"turns_used"`
	MaxWorkers            int             `json:"max_workers"`
	WorkerRotationEnabled bool            `json:"worker_rotation_enabled"`
	CampaignID            *uuid.UUID      `json:"campaign_id"`
	RedTeamActivityID     *uuid.UUID      `json:"red_team_activity_id"`
	IncidentNotes         string          `json:"incident_notes"`
	ApprovalMode          string          `json:"approval_mode"`
	ToolIDs               json.RawMessage `json:"tool_ids"`
	Error                 string          `json:"error"`
	StartedAt             *time.Time      `json:"started_at"`
	FinishedAt            *time.Time      `json:"finished_at"`
	CreatedAt             time.Time       `json:"created_at"`
	UpdatedAt             time.Time       `json:"updated_at"`
}

// TaskDetail adds the pieces the task-detail UI needs in one call.
type TaskDetail struct {
	Task
	RoleProfiles     map[string]uuid.UUID `json:"role_profiles"`
	FindingsCount    int64                `json:"findings_count"`
	PendingApprovals int64                `json:"pending_approvals"`
	SessionCount     int64                `json:"session_count"`
	CoverageTotal    int64                `json:"coverage_total"`
	CoverageTested   int64                `json:"coverage_tested"`
	CoveragePercent  float64              `json:"coverage_percent"`
	MatrixTotal      int                  `json:"matrix_total"`
	MatrixTested     int                  `json:"matrix_tested"`
	MatrixPercent    float64              `json:"matrix_percent"`
}

// Principal is an engagement-scoped identity used for authenticated testing.
type Principal struct {
	ID                     uuid.UUID       `json:"id"`
	EngagementID           uuid.UUID       `json:"engagement_id"`
	Name                   string          `json:"name"`
	RoleLabel              string          `json:"role_label"`
	AuthMethod             string          `json:"auth_method"`
	LoginMacro             json.RawMessage `json:"login_macro"`
	TokenStorageKey        string          `json:"token_storage_key"`
	HeaderNames            []string        `json:"header_names"`
	LoginMacroSteps        int             `json:"login_macro_steps"`
	StaticHeadersEncrypted []byte          `json:"-"`
	UsernameEncrypted      []byte          `json:"-"`
	PasswordEncrypted      []byte          `json:"-"`
	TOTPSecretEncrypted    []byte          `json:"-"`
	LoginURL               string          `json:"login_url"`
	LoginStrategy          string          `json:"login_strategy"`
	SuccessSelector        string          `json:"success_selector"`
	SuccessURLContains     string          `json:"success_url_contains"`
	FailureSelector        string          `json:"failure_selector"`
	AutoLogin              bool            `json:"auto_login"`
	UsernameField          string          `json:"username_field"`
	PasswordField          string          `json:"password_field"`
	TokenJSONPath          string          `json:"token_json_path"`
	SessionTTLSeconds      int             `json:"session_ttl_seconds"`
	HasUsername            bool            `json:"has_username"`
	HasPassword            bool            `json:"has_password"`
	HasTOTP                bool            `json:"has_totp"`
	CreatedAt              time.Time       `json:"created_at"`
}

// PrincipalSession is encrypted at rest; the decrypted state is only returned
// through the service/API layer, never stored in plaintext.
type PrincipalSession struct {
	ID          uuid.UUID  `json:"id"`
	PrincipalID uuid.UUID  `json:"principal_id"`
	CapturedAt  time.Time  `json:"captured_at"`
	ExpiresAt   *time.Time `json:"expires_at"`
	Status      string     `json:"status"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	LoginCount  int        `json:"login_count"`
}

// PrincipalLoginEvent is metadata about one login attempt. It deliberately
// has no credential, cookie, CSRF, or session-state fields.
type PrincipalLoginEvent struct {
	ID          uuid.UUID  `json:"-"`
	PrincipalID uuid.UUID  `json:"-"`
	TaskID      *uuid.UUID `json:"task_id"`
	Strategy    string     `json:"strategy"`
	Result      string     `json:"result"`
	Reason      string     `json:"reason"`
	CreatedAt   time.Time  `json:"created_at"`
}

// SkillMetadata is the list/search projection: it deliberately has no
// content or files.
type SkillMetadata struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	Description  string    `json:"description"`
	Source       string    `json:"source"`
	Tags         []string  `json:"tags"`
	Category     string    `json:"category"`
	License      string    `json:"license"`
	Version      string    `json:"version"`
	ContentChars int       `json:"content_chars"`
	Enabled      bool      `json:"enabled"`
	SourcePath   string    `json:"source_path"`
	Pack         string    `json:"pack"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Skill is a reusable instruction bundle. Files are optional supporting files.
type Skill struct {
	ID           uuid.UUID       `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Source       string          `json:"source"`
	Content      string          `json:"content,omitempty"`
	Files        json.RawMessage `json:"files,omitempty"`
	Tags         []string        `json:"tags"`
	Category     string          `json:"category"`
	License      string          `json:"license"`
	Version      string          `json:"version"`
	ContentChars int             `json:"content_chars"`
	ContentSHA   string          `json:"content_sha256"`
	Enabled      bool            `json:"enabled"`
	SourcePath   string          `json:"source_path,omitempty"`
	Pack         string          `json:"pack"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// SkillPolicy controls automatic skill selection for an engagement.
type SkillPolicy struct {
	ID           uuid.UUID `json:"id,omitempty"`
	EngagementID uuid.UUID `json:"engagement_id"`
	Mode         string    `json:"mode"`
	MaxWorker    int       `json:"max_worker"`
	MaxPlanner   int       `json:"max_planner"`
	MaxReporter  int       `json:"max_reporter"`
	MaxChars     int       `json:"max_chars"`
	Include      []string  `json:"include"`
	Exclude      []string  `json:"exclude"`
}

// AgentDefinition is a named custom agent configuration (draft-then-save).
type AgentDefinition struct {
	ID           uuid.UUID       `json:"id"`
	Name         string          `json:"name"`
	BaseRole     string          `json:"base_role"`
	SystemPrompt string          `json:"system_prompt"`
	ToolIDs      json.RawMessage `json:"tool_ids"`
	SkillIDs     json.RawMessage `json:"skill_ids"`
	LLMProfileID *uuid.UUID      `json:"llm_profile_id"`
	CreatedBy    string          `json:"created_by"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// SessionDebug is the exact prompt/tool/skill snapshot for one session.
type SessionDebug struct {
	SessionID    uuid.UUID       `json:"session_id"`
	SystemPrompt string          `json:"system_prompt"`
	UserPrompt   string          `json:"user_prompt"`
	Tools        json.RawMessage `json:"tools"`
	Skills       json.RawMessage `json:"skills"`
	Model        string          `json:"model"`
	CreatedAt    time.Time       `json:"created_at"`
}

type ExplorationNode struct {
	ID            uuid.UUID       `json:"id"`
	TaskID        uuid.UUID       `json:"task_id"`
	Type          string          `json:"type"`
	Content       json.RawMessage `json:"content"`
	TechniqueIDs  json.RawMessage `json:"technique_ids"`
	IncidentNotes string          `json:"incident_notes"`
	Detected      string          `json:"detected"`
	CreatedAt     time.Time       `json:"created_at"`
}

type ExplorationEdge struct {
	FromNodeID uuid.UUID `json:"from_node_id"`
	ToNodeID   uuid.UUID `json:"to_node_id"`
	Kind       string    `json:"kind"`
	CreatedAt  time.Time `json:"created_at"`
}

type Anchor struct {
	NodeID    uuid.UUID `json:"node_id"`
	AssetID   uuid.UUID `json:"asset_id"`
	CreatedAt time.Time `json:"created_at"`
}

type Graph struct {
	Nodes   []ExplorationNode `json:"nodes"`
	Edges   []ExplorationEdge `json:"edges"`
	Anchors []Anchor          `json:"anchors"`
}

type Evidence struct {
	ID          uuid.UUID       `json:"id"`
	TaskID      *uuid.UUID      `json:"task_id"`
	PrincipalID *uuid.UUID      `json:"principal_id"`
	Request     json.RawMessage `json:"request"`
	Response    json.RawMessage `json:"response"`
	Method      string          `json:"method"`
	URL         string          `json:"url"`
	StatusCode  *int            `json:"status_code"`
	SHA256      string          `json:"sha256"`
	SizeBytes   int64           `json:"size_bytes"`
	Source      string          `json:"source"`
	Annotations json.RawMessage `json:"annotations"`
	CapturedAt  time.Time       `json:"captured_at"`
}

// OOBToken is a per-task out-of-band callback token.
type OOBToken struct {
	ID        uuid.UUID  `json:"id"`
	TaskID    uuid.UUID  `json:"task_id"`
	Token     string     `json:"token,omitempty"`
	URL       string     `json:"url,omitempty"`
	Label     string     `json:"label"`
	Hits      int64      `json:"hits"`
	ExpiresAt *time.Time `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
}

// OOBHit is one callback received for an OOBToken.
type OOBHit struct {
	ID         uuid.UUID       `json:"id"`
	TokenID    uuid.UUID       `json:"token_id"`
	Token      string          `json:"token,omitempty"`
	Method     string          `json:"method"`
	Path       string          `json:"path"`
	Query      string          `json:"query"`
	Headers    json.RawMessage `json:"headers"`
	Body       string          `json:"body"`
	RemoteAddr string          `json:"remote_addr"`
	CreatedAt  time.Time       `json:"created_at"`
}

type Finding struct {
	ID                 uuid.UUID       `json:"id"`
	TaskID             uuid.UUID       `json:"task_id"`
	NodeID             *uuid.UUID      `json:"node_id"`
	Title              string          `json:"title"`
	Severity           string          `json:"severity"`
	PoC                json.RawMessage `json:"poc"`
	EvidenceID         *uuid.UUID      `json:"evidence_id"`
	PrincipalID        *uuid.UUID      `json:"principal_id"`
	Fingerprint        string          `json:"fingerprint,omitempty"`
	VerificationStatus string          `json:"verification_status,omitempty"`
	VerificationReason string          `json:"verification_reason,omitempty"`
	Endpoint           string          `json:"endpoint,omitempty"`
	Method             string          `json:"method,omitempty"`
	Path               string          `json:"path,omitempty"`
	Param              string          `json:"param,omitempty"`
	VulnerabilityClass string          `json:"vulnerability_class,omitempty"`
	CVSSVector         string          `json:"cvss_vector,omitempty"`
	CVSSScore          *float64        `json:"cvss_score,omitempty"`
	VRT                string          `json:"vrt,omitempty"`
	CWE                string          `json:"cwe,omitempty"`
	Remediation        string          `json:"remediation,omitempty"`
	Status             string          `json:"status"`
	TechniqueIDs       json.RawMessage `json:"technique_ids"`
	IncidentNotes      string          `json:"incident_notes"`
	Detected           string          `json:"detected"`
	AssignedTo         string          `json:"assigned_to"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

// FindingDetail optionally inlines evidence for the detail drawer / report.
type FindingDetail struct {
	Finding
	Evidence *Evidence `json:"evidence,omitempty"`
}

type Session struct {
	ID                uuid.UUID  `json:"id"`
	TaskID            uuid.UUID  `json:"task_id"`
	AgentRole         string     `json:"agent_role"`
	ModelProfile      string     `json:"model_profile"`
	LLMProfileID      *uuid.UUID `json:"llm_profile_id"`
	ParentSessionID   *uuid.UUID `json:"parent_session_id"`
	IntentNodeID      *uuid.UUID `json:"intent_node_id"`
	OpencodeSessionID *string    `json:"opencode_session_id"`
	Status            string     `json:"status"`
	Error             string     `json:"error"`
	StartedAt         time.Time  `json:"started_at"`
	EndedAt           *time.Time `json:"ended_at"`
}

type ToolCall struct {
	ID           uuid.UUID       `json:"id"`
	SessionID    uuid.UUID       `json:"session_id"`
	ToolName     string          `json:"tool_name"`
	Input        json.RawMessage `json:"input"`
	Output       json.RawMessage `json:"output,omitempty"`
	RawEvent     json.RawMessage `json:"raw_event,omitempty"`
	Approved     bool            `json:"approved"`
	Status       string          `json:"status"`
	Target       string          `json:"target"`
	ScopeVerdict json.RawMessage `json:"scope_verdict,omitempty"`
	EvidenceID   *uuid.UUID      `json:"evidence_id"`
	Error        string          `json:"error"`
	StartedAt    *time.Time      `json:"started_at"`
	FinishedAt   *time.Time      `json:"finished_at"`
	CreatedAt    time.Time       `json:"created_at"`
}

// ToolCallDetail includes approval + task context for the drill-down UI.
type ToolCallDetail struct {
	ToolCall
	Approvals []Approval `json:"approvals"`
}

type Approval struct {
	ID            uuid.UUID  `json:"id"`
	ToolCallID    uuid.UUID  `json:"tool_call_id"`
	RuleMatched   *string    `json:"rule_matched"`
	DecidedBy     *string    `json:"decided_by"`
	Decision      string     `json:"decision"`
	Reason        string     `json:"reason"`
	DecidedByUser *string    `json:"decided_by_user"`
	ExpiresAt     *time.Time `json:"expires_at"`
	DecidedAt     *time.Time `json:"decided_at"`
	CreatedAt     time.Time  `json:"created_at"`
}

// ApprovalQueueItem is the approvals-queue row: approval + tool call + task +
// session + engagement names, so the UI needs no N+1 queries.
type ApprovalQueueItem struct {
	Approval
	ToolName       string          `json:"tool_name"`
	ToolInput      json.RawMessage `json:"tool_input"`
	Target         string          `json:"target"`
	ToolCallStatus string          `json:"tool_call_status"`
	TaskID         uuid.UUID       `json:"task_id"`
	TaskGoal       string          `json:"task_goal"`
	EngagementID   uuid.UUID       `json:"engagement_id"`
	EngagementName string          `json:"engagement_name"`
	SessionID      uuid.UUID       `json:"session_id"`
	AgentRole      string          `json:"agent_role"`
}

type ApprovalRule struct {
	ID           uuid.UUID       `json:"id"`
	Name         string          `json:"name"`
	Priority     int             `json:"priority"`
	MatchType    string          `json:"match_type"`
	Pattern      string          `json:"pattern"`
	PatternJSON  json.RawMessage `json:"pattern_jsonb"`
	ToolPattern  string          `json:"tool_pattern"`
	Effect       string          `json:"effect"`
	AutoDecision *string         `json:"auto_decision"`
	EngagementID *uuid.UUID      `json:"engagement_id"`
	CreatedBy    string          `json:"created_by"`
	Enabled      bool            `json:"enabled"`
	CreatedAt    time.Time       `json:"created_at"`
}

type TaskMessage struct {
	ID        uuid.UUID `json:"id"`
	TaskID    uuid.UUID `json:"task_id"`
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

// LLMUsage is one session's token/turn accounting.
type LLMUsage struct {
	ID        uuid.UUID `json:"id"`
	TaskID    uuid.UUID `json:"task_id"`
	SessionID uuid.UUID `json:"session_id"`
	Tokens    int64     `json:"tokens"`
	Turns     int       `json:"turns"`
	CreatedAt time.Time `json:"created_at"`
}

// UsageSummary is the task usage endpoint payload.
type UsageSummary struct {
	Items  []LLMUsage `json:"items"`
	Totals struct {
		Tokens int64 `json:"tokens"`
		Turns  int64 `json:"turns"`
	} `json:"totals"`
}

// TaskLLMProfile is the UI-facing view of one role/order slot.
type TaskLLMProfile struct {
	ProfileID uuid.UUID `json:"profile_id"`
	Name      string    `json:"name"`
	Format    string    `json:"format"`
	BaseURL   string    `json:"base_url"`
	Model     string    `json:"model"`
	Enabled   bool      `json:"enabled"`
}

// TaskLLMConfig is the task-level multi-LLM editor payload.
type TaskLLMConfig struct {
	TaskID                uuid.UUID        `json:"task_id"`
	Planner               *TaskLLMProfile  `json:"planner"`
	Worker                *TaskLLMProfile  `json:"worker"` // fixed override
	Reporter              *TaskLLMProfile  `json:"reporter"`
	WorkerProfiles        []TaskLLMProfile `json:"worker_profiles"`
	WorkerRotationEnabled bool             `json:"worker_rotation_enabled"`
}

// FindingRetest is one reporter/retester session result.
type FindingRetest struct {
	ID         uuid.UUID  `json:"id"`
	FindingID  uuid.UUID  `json:"finding_id"`
	SessionID  *uuid.UUID `json:"session_id"`
	Verdict    *string    `json:"verdict"`
	EvidenceID *uuid.UUID `json:"evidence_id"`
	Notes      string     `json:"notes"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// EngagementMemory is a learned note from a finding, retest or operator.
type EngagementMemory struct {
	ID           uuid.UUID       `json:"id"`
	EngagementID uuid.UUID       `json:"engagement_id"`
	TaskID       *uuid.UUID      `json:"task_id"`
	FindingID    *uuid.UUID      `json:"finding_id"`
	Kind         string          `json:"kind"`
	Title        string          `json:"title"`
	Content      string          `json:"content"`
	Tags         json.RawMessage `json:"tags"`
	CreatedBy    string          `json:"created_by"`
	CreatedAt    time.Time       `json:"created_at"`
}

// Replay is a stored-evidence replay through the normal gate.
type Replay struct {
	ID                uuid.UUID       `json:"id"`
	TargetPrincipalID *uuid.UUID      `json:"target_principal_id,omitempty"`
	TaskID            uuid.UUID       `json:"task_id"`
	EvidenceID        uuid.UUID       `json:"evidence_id"`
	FindingID         *uuid.UUID      `json:"finding_id"`
	SessionID         *uuid.UUID      `json:"session_id"`
	ToolCallID        *uuid.UUID      `json:"tool_call_id"`
	Status            string          `json:"status"`
	ResultEvidenceID  *uuid.UUID      `json:"result_evidence_id"`
	Diff              json.RawMessage `json:"diff,omitempty"`
	Error             string          `json:"error"`
	CreatedAt         time.Time       `json:"created_at"`
	FinishedAt        *time.Time      `json:"finished_at"`
}

// CoverageAnchor is one graph node anchored to an asset.
type CoverageAnchor struct {
	AssetID  uuid.UUID       `json:"asset_id"`
	NodeID   uuid.UUID       `json:"node_id"`
	NodeType string          `json:"node_type"`
	Content  json.RawMessage `json:"content"`
	TaskID   uuid.UUID       `json:"task_id"`
	TaskGoal string          `json:"task_goal"`
}

// CoverageGraph is the engagement-wide assets/exploration view.
type CoverageGraph struct {
	Assets   []AssetWithCoverage `json:"assets"`
	Anchors  []CoverageAnchor    `json:"anchors"`
	Findings []Finding           `json:"findings"`
}

// OperatorHealth is the single-pane view for the offensive team (not judges).
type OperatorHealth struct {
	GeneratedAt      time.Time       `json:"generated_at"`
	DBOK             bool            `json:"db_ok"`
	Profiles         []ProfileHealth `json:"profiles"`
	Tasks            []TaskHealth    `json:"tasks"`
	ActiveSessions   int64           `json:"active_sessions"`
	PendingApprovals int64           `json:"pending_approvals"`
	RunningTasks     int64           `json:"running_tasks"`
	StalledTasks     int64           `json:"stalled_tasks"`
}

type ProfileHealth struct {
	ID            uuid.UUID  `json:"id"`
	Name          string     `json:"name"`
	Format        string     `json:"format"`
	Model         string     `json:"model"`
	Enabled       bool       `json:"enabled"`
	LastSuccessAt *time.Time `json:"last_success_at"`
	LastErrorAt   *time.Time `json:"last_error_at"`
	LastError     string     `json:"last_error"`
	RecentCalls   int64      `json:"recent_calls"`
	RecentFails   int64      `json:"recent_fails"`
	ErrorRate     float64    `json:"error_rate"`
}

type TaskHealth struct {
	ID               uuid.UUID `json:"id"`
	Goal             string    `json:"goal"`
	Status           string    `json:"status"`
	Error            string    `json:"error"`
	TokensUsed       int64     `json:"tokens_used"`
	BudgetTokens     int64     `json:"budget_tokens"`
	TurnsUsed        int       `json:"turns_used"`
	BudgetTurns      int       `json:"budget_turns"`
	BurnTokensPerMin float64   `json:"burn_tokens_per_min"`
	BurnTurnsPerHour float64   `json:"burn_turns_per_hour"`
	ActiveSessions   int64     `json:"active_sessions"`
	PendingApprovals int64     `json:"pending_approvals"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// User is an authenticated operator with a role.
type User struct {
	ID        uuid.UUID `json:"id"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Campaign groups tasks under a multi-task red-team objective.
type Campaign struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Objective string    `json:"objective"`
	Status    string    `json:"status"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CampaignDetail is the campaign timeline payload.
type CampaignDetail struct {
	Campaign
	Tasks    []Task            `json:"tasks"`
	Findings []FindingDetail   `json:"findings"`
	Nodes    []ExplorationNode `json:"nodes"`
}

// RedTeamPhase is one phase of a red-team activity plan.
type RedTeamPhase struct {
	Phase        string   `json:"phase"`
	Goal         string   `json:"goal"`
	TechniqueIDs []string `json:"technique_ids"`
	ToolSlugs    []string `json:"tool_slugs,omitempty"`
	Status       string   `json:"status"`
}

// RedTeamActivity is an engagement-scoped authorized adversary-emulation plan.
type RedTeamActivity struct {
	ID                uuid.UUID       `json:"id"`
	EngagementID      uuid.UUID       `json:"engagement_id"`
	Name              string          `json:"name"`
	Objective         string          `json:"objective"`
	AdversaryProfile  string          `json:"adversary_profile"`
	RulesOfEngagement string          `json:"rules_of_engagement"`
	AuthorizationRef  string          `json:"authorization_ref"`
	Phases            json.RawMessage `json:"phases"`
	Status            string          `json:"status"`
	CreatedBy         string          `json:"created_by"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

// RedTeamActivityDetail adds linked tasks for the activity page/report.
type RedTeamActivityDetail struct {
	RedTeamActivity
	Tasks []Task `json:"tasks"`
}

// AuditLog is one role-restricted write record.
type AuditLog struct {
	ID           uuid.UUID       `json:"id"`
	Actor        string          `json:"actor"`
	Role         string          `json:"role"`
	Method       string          `json:"method"`
	Path         string          `json:"path"`
	Status       int             `json:"status"`
	ResourceType string          `json:"resource_type"`
	ResourceID   string          `json:"resource_id"`
	Remote       string          `json:"remote"`
	Detail       json.RawMessage `json:"detail"`
	CreatedAt    time.Time       `json:"created_at"`
}

// ToolDefinition is one registry tool that can be exposed to a worker.
type ToolDefinition struct {
	ID              uuid.UUID       `json:"id"`
	Name            string          `json:"name"`
	Slug            string          `json:"slug"`
	OpenCodeName    string          `json:"opencode_name"`
	Category        string          `json:"category"`
	Tier            int             `json:"tier"`
	BinaryOrMCP     string          `json:"binary_or_mcp"`
	Invocation      json.RawMessage `json:"invocation"`
	RequiresNetwork bool            `json:"requires_network"`
	DefaultEnabled  bool            `json:"default_enabled"`
	RiskTier        string          `json:"risk_tier"`
	Note            string          `json:"note"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// EngagementTool is a definition plus the engagement's effective toggle.
type EngagementTool struct {
	ToolDefinition
	Enabled bool `json:"enabled"`
}

// MCPServerConfig is a custom MCP server exposed to selected opencode agents.
type MCPServerConfig struct {
	ID                uuid.UUID       `json:"id"`
	Name              string          `json:"name"`
	Transport         string          `json:"transport"`
	Connection        json.RawMessage `json:"connection"`
	Enabled           bool            `json:"enabled"`
	AllowedAgentRoles json.RawMessage `json:"allowed_agent_roles"`
	RiskTier          string          `json:"risk_tier"`
	Note              string          `json:"note"`
	CreatedAt         time.Time       `json:"created_at"`
	UpdatedAt         time.Time       `json:"updated_at"`
}
