// Package httpapi exposes Hackbot's REST + SSE API and the tool-call gate.
package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dhinesh2411/hackbot/internal/auth"
	"github.com/dhinesh2411/hackbot/internal/config"
	"github.com/dhinesh2411/hackbot/internal/cryptoutil"
	"github.com/dhinesh2411/hackbot/internal/h1brain"
	"github.com/dhinesh2411/hackbot/internal/logbuf"
	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/notify"
	principalsvc "github.com/dhinesh2411/hackbot/internal/principals"
	"github.com/dhinesh2411/hackbot/internal/store"
)

// Version is overridable at build time:
//
//	go build -ldflags "-X github.com/dhinesh2411/hackbot/internal/httpapi.Version=1.2.3"
var Version = "2.3.15"

// TaskRunner is implemented by the orchestrator.
type TaskRunner interface {
	Start(taskID uuid.UUID) error
	Stop(taskID uuid.UUID) error
	Pause(taskID uuid.UUID) error
	PreviewConfig(ctx context.Context, taskID uuid.UUID, role string) (string, json.RawMessage, error)
	ResolvedAgents(ctx context.Context, taskID uuid.UUID) (json.RawMessage, error)
	Helper(ctx context.Context, taskID *uuid.UUID, prompt string) (string, error)
	RetestFinding(ctx context.Context, findingID uuid.UUID) (*model.FindingRetest, error)
}

// Server wires configuration, storage, auth, and routes.
type Server struct {
	cfg            *config.Config
	pool           *pgxpool.Pool
	store          *store.Store
	auth           *auth.Manager
	cipher         *cryptoutil.Cipher
	broker         *Broker
	log            *slog.Logger
	limiter        *loginLimiter
	runner         TaskRunner
	logs           *logbuf.Buffer
	notifier       *notify.Notifier
	principalLogin *principalsvc.Service
	h1             *h1brain.Searcher
	handler        http.Handler
}

// New builds a Server. It fails if auth or encryption cannot be configured.
func New(cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger) (*Server, error) {
	am, err := auth.New(cfg.JWTSecret, cfg.AuthUsername, cfg.AuthPassword, cfg.AuthPasswordHash, cfg.JWTTTL)
	if err != nil {
		return nil, err
	}
	cipher, err := cryptoutil.New(cfg.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("httpapi: encryption key: %w", err)
	}
	if log == nil {
		log = slog.Default()
	}
	if cfg.ServiceTokenTTL <= 0 {
		cfg.ServiceTokenTTL = 24 * time.Hour
	}
	st := store.New(pool)
	if err := st.EnsureUser(context.Background(), cfg.AuthUsername, "admin", string(am.PasswordHash())); err != nil {
		return nil, fmt.Errorf("httpapi: bootstrap admin user: %w", err)
	}
	s := &Server{
		cfg:      cfg,
		pool:     pool,
		store:    st,
		auth:     am,
		cipher:   cipher,
		broker:   NewBroker(),
		log:      log,
		limiter:  newLoginLimiter(10, 5*time.Minute),
		notifier: notify.New(cfg.NotifyWebhookURL, log),
		h1:       h1brain.New(cfg.H1DBPath),
		principalLogin: &principalsvc.Service{
			Store: st, Cipher: cipher,
			BrowserURL: cfg.BrowserURL, BrowserToken: cfg.BrowserToken,
			APIURL: cfg.APIURL,
			HTTP:   &http.Client{Timeout: 30 * time.Second},
		},
	}
	s.principalLogin.APITokenFunc = s.ServiceToken
	s.handler = s.withMiddleware(s.routes())
	return s, nil
}

// Handler returns the fully wrapped HTTP handler.
func (s *Server) Handler() http.Handler { return s.handler }

// Broker exposes the event broker (tests / orchestrator).
func (s *Server) Broker() *Broker { return s.broker }

// SetTaskRunner wires the orchestrator after construction.
func (s *Server) SetTaskRunner(r TaskRunner) { s.runner = r }

// SetLogBuffer wires the in-memory log ring used by /api/logs.
func (s *Server) SetLogBuffer(b *logbuf.Buffer) { s.logs = b }

// SetBrowserBridge updates the browser bridge endpoint/token. It exists so
// tests and host-side deployments can attach a bridge without rebuilding the
// server; the login service uses the same values.
func (s *Server) SetBrowserBridge(url, token string) {
	s.cfg.BrowserURL = url
	s.cfg.BrowserToken = token
	if s.principalLogin != nil {
		s.principalLogin.BrowserURL = url
		s.principalLogin.BrowserToken = token
		if s.principalLogin.APIURL == "" {
			s.principalLogin.APIURL = s.cfg.APIURL
		}
	}
}

// ServiceToken issues the token used by the opencode plugin to call back.
func (s *Server) ServiceToken() (string, error) {
	tok, _, err := s.auth.IssueWithTTL("orchestrator", s.cfg.ServiceTokenTTL)
	return tok, err
}

// PublishEvent is the orchestrator's publisher adapter.
func (s *Server) PublishEvent(typ string, taskID, engagementID uuid.UUID, data any) {
	s.broker.Publish(Event{Type: typ, TaskID: &taskID, EngagementID: &engagementID, Data: data})
}

// Store exposes the store (tests / future opencode bridge).
func (s *Server) Store() *store.Store { return s.store }

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	// auth / system
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("GET /api/healthz", s.health)
	mux.HandleFunc("GET /api/version", s.versionInfo)
	mux.HandleFunc("GET /api/logs", s.listLogs)
	mux.HandleFunc("GET /api/logs/stream", s.streamLogs)
	mux.HandleFunc("GET /api/operator/health", s.operatorHealth)
	mux.HandleFunc("GET /api/attack/techniques", s.listAttackTechniques)
	mux.HandleFunc("GET /api/h1/search", s.h1Search)
	mux.HandleFunc("GET /api/metrics", s.metrics)
	mux.HandleFunc("GET /api/tool-definitions", s.listToolDefinitions)
	mux.HandleFunc("GET /api/skills", s.listSkills)
	mux.HandleFunc("GET /api/skills/search", s.searchSkills)
	mux.HandleFunc("GET /api/skills/{id}", s.getSkill)
	mux.HandleFunc("POST /api/skills/import", s.importSkills)
	mux.HandleFunc("POST /api/tasks/{id}/skills/auto", s.autoSelectSkills)
	mux.HandleFunc("POST /api/skills", s.createSkill)
	mux.HandleFunc("PATCH /api/skills/{id}", s.updateSkill)
	mux.HandleFunc("DELETE /api/skills/{id}", s.deleteSkill)
	mux.HandleFunc("GET /api/agent-definitions", s.listAgentDefinitions)
	mux.HandleFunc("POST /api/agent-definitions", s.createAgentDefinition)
	mux.HandleFunc("PATCH /api/agent-definitions/{id}", s.updateAgentDefinition)
	mux.HandleFunc("DELETE /api/agent-definitions/{id}", s.deleteAgentDefinition)
	mux.HandleFunc("POST /api/helper", s.helper)
	mux.HandleFunc("GET /api/mcp-servers", s.listMCPServers)
	mux.HandleFunc("POST /api/mcp-servers", s.createMCPServer)
	mux.HandleFunc("POST /api/mcp-servers/test", s.testMCPServerConfig)
	mux.HandleFunc("PATCH /api/mcp-servers/{id}", s.updateMCPServer)
	mux.HandleFunc("DELETE /api/mcp-servers/{id}", s.deleteMCPServer)
	mux.HandleFunc("POST /api/mcp-servers/{id}/test", s.testMCPServerSaved)
	mux.HandleFunc("GET /api/audit", s.listAudit)
	mux.HandleFunc("GET /api/users", s.listUsers)
	mux.HandleFunc("POST /api/users", s.createUser)
	mux.HandleFunc("PATCH /api/users/{id}", s.updateUser)
	mux.HandleFunc("DELETE /api/users/{id}", s.deleteUser)
	mux.HandleFunc("GET /api/campaigns", s.listCampaigns)
	mux.HandleFunc("POST /api/campaigns", s.createCampaign)
	mux.HandleFunc("GET /api/campaigns/{id}", s.getCampaign)
	mux.HandleFunc("PATCH /api/campaigns/{id}", s.updateCampaign)
	mux.HandleFunc("GET /api/campaigns/{id}/incident-timeline.md", s.campaignIncidentTimeline)
	mux.HandleFunc("GET /api/engagements/{id}/memories", s.listMemories)
	mux.HandleFunc("POST /api/engagements/{id}/memories", s.createMemory)
	mux.HandleFunc("GET /api/engagements/{id}/red-team-activities", s.listRedTeamActivities)
	mux.HandleFunc("POST /api/engagements/{id}/red-team-activities", s.createRedTeamActivity)
	mux.HandleFunc("GET /api/red-team/arsenal", s.listRedTeamArsenal)
	mux.HandleFunc("GET /api/red-team/arsenal/{slug}", s.getRedTeamArsenalItem)
	mux.HandleFunc("GET /api/red-team/arsenal/{slug}/playbook.md", s.redTeamArsenalPlaybook)
	mux.HandleFunc("GET /api/red-team/templates", s.listRedTeamTemplates)
	mux.HandleFunc("POST /api/engagements/{id}/arsenal/{slug}/enable", s.enableArsenalTool)
	mux.HandleFunc("POST /api/red-team-activities/plan", s.planRedTeamActivity)
	mux.HandleFunc("GET /api/red-team-activities/{id}", s.getRedTeamActivity)
	mux.HandleFunc("PATCH /api/red-team-activities/{id}", s.updateRedTeamActivity)
	mux.HandleFunc("DELETE /api/red-team-activities/{id}", s.deleteRedTeamActivity)
	mux.HandleFunc("GET /api/red-team-activities/{id}/report.md", s.redTeamReportMarkdown)
	mux.HandleFunc("GET /api/red-team-activities/{id}/runbook.md", s.redTeamRunbookMarkdown)
	mux.HandleFunc("GET /api/tasks/{id}/incident-timeline.md", s.taskIncidentTimeline)
	mux.HandleFunc("PATCH /api/nodes/{id}", s.updateNode)
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	// Public out-of-band callbacks: the token is the capability. Any method and
	// any sub-path is captured (e.g. /oob/<token>/exfil?x=1). Methods are
	// registered explicitly because the SPA catch-all is "GET /".
	for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		mux.HandleFunc(method+" /oob/{token}", s.oobCallback)
		mux.HandleFunc(method+" /oob/{token}/{rest...}", s.oobCallback)
	}

	// engagements
	mux.HandleFunc("GET /api/engagements", s.listEngagements)
	mux.HandleFunc("POST /api/engagements", s.createEngagement)
	mux.HandleFunc("GET /api/engagements/{id}", s.getEngagement)
	mux.HandleFunc("PATCH /api/engagements/{id}", s.updateEngagement)
	mux.HandleFunc("DELETE /api/engagements/{id}", s.deleteEngagement)
	mux.HandleFunc("GET /api/engagements/{id}/endpoints", s.listEndpoints)
	mux.HandleFunc("POST /api/engagements/{id}/endpoints/import", s.importEndpoints)
	mux.HandleFunc("GET /api/engagements/{id}/coverage-matrix", s.coverageMatrix)
	mux.HandleFunc("POST /api/engagements/{id}/coverage/triage", s.triageCoverage)
	mux.HandleFunc("POST /api/endpoints/{id}/tests", s.createEndpointTest)
	mux.HandleFunc("POST /api/findings/{id}/verify", s.verifyFinding)
	mux.HandleFunc("GET /api/findings/{id}/contributions", s.findingContributions)
	mux.HandleFunc("GET /api/engagements/{id}/skill-policy", s.getSkillPolicy)
	mux.HandleFunc("PUT /api/engagements/{id}/skill-policy", s.putSkillPolicy)
	mux.HandleFunc("GET /api/engagements/{id}/principals", s.listPrincipals)
	mux.HandleFunc("POST /api/engagements/{id}/principals", s.createPrincipal)
	mux.HandleFunc("GET /api/principals/{id}", s.getPrincipal)
	mux.HandleFunc("PATCH /api/principals/{id}", s.updatePrincipal)
	mux.HandleFunc("DELETE /api/principals/{id}", s.deletePrincipal)
	mux.HandleFunc("GET /api/principals/{id}/session", s.getPrincipalSession)
	mux.HandleFunc("POST /api/principals/{id}/session", s.savePrincipalSession)
	mux.HandleFunc("POST /api/principals/{id}/session/refresh", s.refreshPrincipalSession)
	mux.HandleFunc("POST /api/principals/{id}/login", s.loginPrincipal)
	mux.HandleFunc("GET /api/principals/{id}/login-events", s.listPrincipalLoginEvents)
	mux.HandleFunc("POST /api/principals/{id}/test-login", s.testPrincipalLogin)
	mux.HandleFunc("GET /api/engagements/{id}/assets", s.listAssets)
	mux.HandleFunc("GET /api/engagements/{id}/tools", s.listEngagementTools)
	mux.HandleFunc("PUT /api/engagements/{id}/tools", s.setEngagementTools)
	mux.HandleFunc("GET /api/engagements/{id}/scope-preview", s.scopePreview)
	mux.HandleFunc("POST /api/engagements/{id}/assets", s.createAsset)
	mux.HandleFunc("POST /api/engagements/{id}/scope-check", s.scopeCheck)
	mux.HandleFunc("GET /api/engagements/{id}/coverage", s.coverage)
	mux.HandleFunc("GET /api/engagements/{id}/coverage-graph", s.coverageGraph)
	mux.HandleFunc("GET /api/engagements/{id}/report.md", s.engagementReportMarkdown)
	mux.HandleFunc("GET /api/engagements/{id}/report.html", s.engagementReportHTML)

	// assets
	mux.HandleFunc("GET /api/assets/{id}", s.getAsset)
	mux.HandleFunc("PATCH /api/assets/{id}", s.updateAsset)
	mux.HandleFunc("DELETE /api/assets/{id}", s.deleteAsset)

	// tasks
	mux.HandleFunc("GET /api/tasks", s.listTasks)
	mux.HandleFunc("POST /api/tasks", s.createTask)
	mux.HandleFunc("GET /api/tasks/{id}", s.getTask)
	mux.HandleFunc("PATCH /api/tasks/{id}", s.updateTask)
	mux.HandleFunc("GET /api/tasks/{id}/graph", s.getGraph)
	mux.HandleFunc("POST /api/tasks/{id}/nodes", s.createNode)
	mux.HandleFunc("POST /api/tasks/{id}/edges", s.createEdge)
	mux.HandleFunc("POST /api/tasks/{id}/anchors", s.createAnchor)
	mux.HandleFunc("GET /api/tasks/{id}/sessions", s.listSessions)
	mux.HandleFunc("POST /api/tasks/{id}/sessions", s.createSession)
	mux.HandleFunc("GET /api/tasks/{id}/tool-calls", s.listToolCalls)
	mux.HandleFunc("POST /api/tasks/{id}/endpoints/import", s.importTaskEndpoints)
	mux.HandleFunc("POST /api/tasks/{id}/tool-calls", s.gateToolCall)
	mux.HandleFunc("POST /api/tasks/{id}/browser-scope", s.browserScopeCheck)
	mux.HandleFunc("GET /api/tasks/{id}/approvals", s.listTaskApprovals)
	mux.HandleFunc("GET /api/tasks/{id}/agents", s.listTaskAgents)
	mux.HandleFunc("PUT /api/tasks/{id}/agents", s.setTaskAgent)
	mux.HandleFunc("GET /api/tasks/{id}/skills", s.taskSkills)
	mux.HandleFunc("PUT /api/tasks/{id}/skills", s.taskSkills)
	mux.HandleFunc("GET /api/tasks/{id}/session-debug", s.sessionDebug)
	mux.HandleFunc("GET /api/tasks/{id}/agents/resolved", s.resolvedAgents)
	mux.HandleFunc("GET /api/tasks/{id}/messages", s.listMessages)
	mux.HandleFunc("POST /api/tasks/{id}/messages", s.createMessage)
	mux.HandleFunc("GET /api/tasks/{id}/events", s.streamTaskEvents)
	mux.HandleFunc("GET /api/tasks/{id}/report.md", s.reportMarkdown)
	mux.HandleFunc("GET /api/tasks/{id}/report.html", s.reportHTML)
	mux.HandleFunc("GET /api/tasks/{id}/report.pdf", s.reportPDF)
	mux.HandleFunc("GET /api/tasks/{id}/report.sarif", s.reportSARIF)
	mux.HandleFunc("POST /api/tasks/{id}/oob", s.createOOBToken)
	mux.HandleFunc("GET /api/tasks/{id}/oob", s.listOOB)
	mux.HandleFunc("POST /api/tasks/{id}/oob/hits/{hitID}/evidence", s.captureOOBEvidence)
	mux.HandleFunc("POST /api/tasks/{id}/start", s.startTask)
	mux.HandleFunc("POST /api/tasks/{id}/stop", s.stopTask)
	mux.HandleFunc("POST /api/tasks/{id}/pause", s.pauseTask)
	mux.HandleFunc("POST /api/tasks/{id}/resume", s.startTask)
	mux.HandleFunc("GET /api/tasks/{id}/usage", s.taskUsage)
	mux.HandleFunc("GET /api/tasks/{id}/opencode-config", s.taskOpenCodeConfig)
	mux.HandleFunc("GET /api/tasks/{id}/llm", s.getTaskLLM)
	mux.HandleFunc("PUT /api/tasks/{id}/llm", s.putTaskLLM)
	mux.HandleFunc("GET /ui/tasks/{id}", s.legacyTaskRedirect)

	// sessions
	mux.HandleFunc("GET /api/sessions/{id}", s.getSession)
	mux.HandleFunc("PATCH /api/sessions/{id}", s.updateSession)
	mux.HandleFunc("GET /api/sessions/{id}/tool-calls", s.listSessionToolCalls)

	// tool calls
	mux.HandleFunc("GET /api/tool-calls/{id}", s.getToolCall)
	mux.HandleFunc("PATCH /api/tool-calls/{id}", s.updateToolCallResult)

	// approvals
	mux.HandleFunc("GET /api/approvals", s.listApprovals)
	mux.HandleFunc("GET /api/approvals/stream", s.streamApprovalEvents)
	mux.HandleFunc("GET /api/approvals/{id}", s.getApproval)
	mux.HandleFunc("POST /api/approvals/{id}/decide", s.decideApproval)
	mux.HandleFunc("POST /api/approvals/{id}/decision", s.decideApproval)

	// findings
	mux.HandleFunc("GET /api/findings", s.listFindings)
	mux.HandleFunc("POST /api/findings", s.createFinding)
	mux.HandleFunc("POST /api/findings/bulk-status", s.bulkFindingStatus)
	mux.HandleFunc("GET /api/findings/{id}", s.getFinding)
	mux.HandleFunc("GET /api/findings/{id}/report.html", s.findingReportHTML)
	mux.HandleFunc("GET /api/findings/{id}/poc", s.findingPoC)
	mux.HandleFunc("POST /api/findings/{id}/retest", s.retestFinding)
	mux.HandleFunc("GET /api/findings/{id}/retests", s.listFindingRetests)
	mux.HandleFunc("GET /api/retests/{id}", s.getRetest)
	mux.HandleFunc("PATCH /api/findings/{id}", s.updateFinding)
	mux.HandleFunc("DELETE /api/findings/{id}", s.deleteFinding)

	// evidence
	mux.HandleFunc("POST /api/evidence", s.createEvidence)
	mux.HandleFunc("PATCH /api/evidence/{id}/annotations", s.updateEvidenceAnnotations)
	mux.HandleFunc("GET /api/evidence", s.listEvidence)
	mux.HandleFunc("GET /api/evidence/{id}", s.getEvidence)
	mux.HandleFunc("POST /api/evidence/{id}/replay", s.replayEvidence)
	mux.HandleFunc("GET /api/evidence/{id}/principals", s.evidencePrincipals)
	mux.HandleFunc("GET /api/replays/{id}", s.getReplay)

	// llm profiles
	mux.HandleFunc("GET /api/llm-profiles", s.listProfiles)
	mux.HandleFunc("POST /api/llm-profiles", s.createProfile)
	mux.HandleFunc("GET /api/llm-profiles/{id}", s.getProfile)
	mux.HandleFunc("PATCH /api/llm-profiles/{id}", s.updateProfile)
	mux.HandleFunc("DELETE /api/llm-profiles/{id}", s.deleteProfile)
	mux.HandleFunc("POST /api/llm-profiles/{id}/fetch-models", s.fetchProfileModels)
	mux.HandleFunc("POST /api/llm-profiles/{id}/test", s.testProfile)

	// approval rules
	mux.HandleFunc("GET /api/approval-rules", s.listRules)
	mux.HandleFunc("POST /api/approval-rules", s.createRule)
	mux.HandleFunc("POST /api/approval-rules/test", s.testRules)
	mux.HandleFunc("GET /api/approval-rules/{id}", s.getRule)
	mux.HandleFunc("PATCH /api/approval-rules/{id}", s.updateRule)
	mux.HandleFunc("DELETE /api/approval-rules/{id}", s.deleteRule)

	mux.HandleFunc("GET /ui", s.uiRedirect)
	mux.HandleFunc("GET /", s.spa)
	return mux
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	writeErr(w, http.StatusNotFound, "not_found", "route not found", map[string]string{
		"method": r.Method, "path": r.URL.Path,
	})
}
