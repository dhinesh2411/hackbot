package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/cryptoutil"
	"github.com/dhinesh2411/hackbot/internal/mcpclient"
	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/opencode"
	"github.com/dhinesh2411/hackbot/internal/skills"
	"github.com/dhinesh2411/hackbot/internal/store"
)

var (
	ErrAlreadyRunning = errors.New("task is already running")
	ErrNotRunning     = errors.New("task is not running")
)

// Config controls the orchestrator.
type Config struct {
	WorkDir            string
	OpenCodeBin        string
	APIURL             string
	Home               string
	SessionTimeout     time.Duration
	PlannerTimeout     time.Duration
	MaxPlannerRounds   int
	MaxIntentsPerRound int
	FindingThreshold   string
	ApprovalTimeout    time.Duration
	ProviderEnvNames   []string
	BrowserURL         string
	BrowserToken       string
}

// Publisher emits UI events (implemented by httpapi's broker wrapper).
type Publisher func(typ string, taskID, engagementID uuid.UUID, data any)

type runState struct {
	cancel context.CancelFunc
	done   chan struct{}
	paused bool
}

// Manager runs planner/worker loops for tasks.
type Manager struct {
	store  *store.Store
	cfg    Config
	cipher *cryptoutil.Cipher
	runner opencode.Runner
	token  string
	pub    Publisher
	log    *slog.Logger

	mu   sync.Mutex
	runs map[uuid.UUID]*runState
}

// New builds a Manager.
func New(st *store.Store, cfg Config, cipher *cryptoutil.Cipher, runner opencode.Runner, token string, pub Publisher, log *slog.Logger) *Manager {
	if cfg.WorkDir == "" {
		cfg.WorkDir = fmt.Sprintf("%s/hackbot-workspaces", os.TempDir())
	}
	if cfg.Home == "" {
		cfg.Home, _ = os.UserHomeDir()
	}
	if cfg.SessionTimeout <= 0 {
		cfg.SessionTimeout = 10 * time.Minute
	}
	if cfg.PlannerTimeout <= 0 {
		cfg.PlannerTimeout = 5 * time.Minute
	}
	if cfg.MaxPlannerRounds <= 0 {
		cfg.MaxPlannerRounds = 8
	}
	if cfg.MaxIntentsPerRound <= 0 {
		cfg.MaxIntentsPerRound = 3
	}
	if cfg.FindingThreshold == "" {
		cfg.FindingThreshold = "high"
	}
	if cfg.ApprovalTimeout <= 0 {
		cfg.ApprovalTimeout = 30 * time.Minute
	}
	if log == nil {
		log = slog.Default()
	}
	return &Manager{
		store: st, cfg: cfg, cipher: cipher, runner: runner, token: token,
		pub: pub, log: log, runs: map[uuid.UUID]*runState{},
	}
}

// SetAPIURL updates the callback URL used by the plugin (needed when the
// httptest server URL is only known after construction).
func (m *Manager) SetAPIURL(url string) { m.cfg.APIURL = url }

func (m *Manager) autoSelectSkillsAtStart(ctx context.Context, task *model.Task) error {
	policy, err := m.store.GetSkillPolicy(ctx, task.EngagementID)
	if err != nil {
		return fmt.Errorf("load skill policy: %w", err)
	}
	if policy.Mode != "auto" {
		return nil
	}
	candidates, err := m.store.ListSkillsForSelection(ctx, 5000)
	if err != nil {
		return fmt.Errorf("load skills: %w", err)
	}
	assets, _, err := m.store.ListAssets(ctx, store.AssetFilter{EngagementID: task.EngagementID, Limit: 500})
	if err != nil {
		return fmt.Errorf("load assets for skills: %w", err)
	}
	tags := make([]string, 0, len(assets))
	for _, a := range assets {
		tags = append(tags, strings.ToLower(a.Type))
	}
	if endpoints, e := m.store.ListEndpoints(ctx, task.EngagementID); e == nil {
		for _, ep := range endpoints {
			for _, tech := range strings.FieldsFunc(strings.ToLower(ep.DetectedTech), func(r rune) bool {
				return r == ',' || r == ';' || r == ' ' || r == '|'
			}) {
				if tech != "" {
					tags = append(tags, tech)
				}
			}
		}
	}
	for _, role := range []string{"planner", "worker", "reporter"} {
		has, err := m.store.TaskRoleHasSkills(ctx, task.ID, role)
		if err != nil {
			return fmt.Errorf("check %s skills: %w", role, err)
		}
		if has {
			continue
		}
		selected := skills.Select(skills.SelectionRequest{
			Goal: task.Goal, Role: role, Policy: policy, Tags: tags, Skills: candidates,
		})
		items := make([]store.ScoredSkill, 0, len(selected))
		for _, sel := range selected {
			items = append(items, store.ScoredSkill{SkillID: sel.SkillID, Reason: sel.Reason, Score: sel.Score})
		}
		if err := m.store.SetTaskRoleSkillsScored(ctx, task.ID, role, items); err != nil {
			return fmt.Errorf("snapshot %s skills: %w", role, err)
		}
	}
	return nil
}

// Start launches a task. It is safe to call from an HTTP handler.
func (m *Manager) Start(taskID uuid.UUID) error {
	if m.runner == nil || m.cipher == nil {
		return errors.New("orchestrator is not configured")
	}
	if m.cfg.APIURL == "" {
		return errors.New("orchestrator API URL is not configured")
	}
	task, err := m.store.GetTask(context.Background(), taskID)
	if err != nil {
		return err
	}
	switch task.Status {
	case "queued", "planning", "paused", "failed", "stalled":
	case "running", "awaiting_approval":
		return ErrAlreadyRunning
	default:
		return fmt.Errorf("cannot start task in status %s", task.Status)
	}
	m.mu.Lock()
	if _, ok := m.runs[taskID]; ok {
		m.mu.Unlock()
		return ErrAlreadyRunning
	}
	ctx, cancel := context.WithCancel(context.Background())
	rs := &runState{cancel: cancel, done: make(chan struct{})}
	m.runs[taskID] = rs
	m.mu.Unlock()

	if err := m.autoSelectSkillsAtStart(ctx, task); err != nil {
		m.mu.Lock()
		delete(m.runs, taskID)
		m.mu.Unlock()
		cancel()
		close(rs.done)
		return err
	}

	if err := m.store.MarkTaskStarted(context.Background(), taskID); err != nil {
		m.mu.Lock()
		delete(m.runs, taskID)
		m.mu.Unlock()
		cancel()
		close(rs.done)
		return err
	}
	m.publish("task.updated", taskID, task.EngagementID, map[string]any{"status": "running"})
	go func() {
		defer close(rs.done)
		defer func() {
			m.mu.Lock()
			delete(m.runs, taskID)
			m.mu.Unlock()
		}()
		m.runTask(ctx, taskID)
	}()
	return nil
}

// Pause cancels the current run but records the paused intent so the task ends
// in status "paused" instead of "cancelled". Resume is Start on a paused task.
func (m *Manager) Pause(taskID uuid.UUID) error {
	m.mu.Lock()
	rs, ok := m.runs[taskID]
	if ok {
		rs.paused = true
	}
	m.mu.Unlock()
	if !ok {
		return ErrNotRunning
	}
	rs.cancel()
	return nil
}

// Stop cancels a running task and records a cancelled (not paused) terminal state.
func (m *Manager) Stop(taskID uuid.UUID) error {
	m.mu.Lock()
	rs, ok := m.runs[taskID]
	if ok {
		rs.paused = false
	}
	m.mu.Unlock()
	if !ok {
		return ErrNotRunning
	}
	rs.cancel()
	return nil
}

func (m *Manager) cancelStatus(taskID uuid.UUID) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rs, ok := m.runs[taskID]; ok && rs.paused {
		return "paused"
	}
	return "cancelled"
}

// StopAll cancels every running task and waits for them to finish (or ctx).
func (m *Manager) StopAll(ctx context.Context) {
	m.mu.Lock()
	states := make([]*runState, 0, len(m.runs))
	for _, rs := range m.runs {
		rs.cancel()
		states = append(states, rs)
	}
	m.mu.Unlock()
	for _, rs := range states {
		select {
		case <-rs.done:
		case <-ctx.Done():
			return
		}
	}
}

// IsRunning reports whether a task is currently executing.
func (m *Manager) IsRunning(taskID uuid.UUID) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.runs[taskID]
	return ok
}

func (m *Manager) publish(typ string, taskID, engagementID uuid.UUID, data any) {
	if m.pub != nil {
		m.pub(typ, taskID, engagementID, data)
	}
}

func (m *Manager) runTask(ctx context.Context, taskID uuid.UUID) {
	task, err := m.store.GetTask(ctx, taskID)
	if err != nil {
		m.log.Error("load task", "task_id", taskID, "err", err)
		return
	}
	eng, err := m.store.GetEngagement(ctx, task.EngagementID)
	if err != nil {
		m.finishTask(ctx, task, "failed")
		return
	}
	gs, err := loadGraphState(ctx, m.store, task)
	if err != nil {
		m.log.Error("load graph", "task_id", taskID, "err", err)
		m.finishTask(ctx, task, "failed")
		return
	}
	if err := ensureGoalNode(ctx, m.store, task, gs); err != nil {
		m.log.Error("ensure goal node", "task_id", taskID, "err", err)
		m.finishTask(ctx, task, "failed")
		return
	}
	plannerProfiles, err := m.roleChain(ctx, task, "planner")
	if err != nil || len(plannerProfiles) == 0 {
		reason := "no available LLM profile for planner"
		if err != nil {
			if strings.HasPrefix(err.Error(), "no available LLM profile") {
				reason = err.Error()
			} else {
				reason += ": " + err.Error()
			}
		}
		m.log.Error("resolve planner profiles", "task_id", taskID, "err", err)
		m.finishTaskWithError(ctx, task, "stalled", truncate(reason, 2000))
		return
	}

	round := 0
	for {
		if ctx.Err() != nil {
			m.finishTask(ctx, task, m.cancelStatus(taskID))
			return
		}
		if !m.canAffordPlanner(ctx, taskID) {
			appendHint(ctx, m.store, task, gs, "budget exhausted before the next planner round")
			break
		}
		round++
		if round > m.cfg.MaxPlannerRounds {
			appendHint(ctx, m.store, task, gs, fmt.Sprintf("planner round limit (%d) reached", m.cfg.MaxPlannerRounds))
			break
		}

		steering := m.operatorSteering(ctx, task.ID)
		covTotal, covTested, _ := m.store.AssetCoverageSummary(ctx, task.EngagementID)
		covPct := 0.0
		if covTotal > 0 {
			covPct = float64(covTested) / float64(covTotal) * 100
		}
		matrix, matrixErr := m.store.CoverageMatrixSummary(ctx, task.EngagementID, 25)
		if matrixErr != nil {
			m.log.Warn("coverage matrix for planner", "task_id", taskID, "err", matrixErr)
		}
		memories, memErr := m.store.ListMemories(ctx, task.EngagementID, 20)
		if memErr != nil {
			m.log.Warn("learning memory for planner", "task_id", taskID, "err", memErr)
		}
		prompt := plannerInstruction(round, task.Goal, string(eng.ScopeRules),
			summarizeAssets(assetViews(gs.Assets)), summarizeFacts(gs.Facts),
			summarizeIntents(gs.Intents), m.cfg.MaxIntentsPerRound, steering,
			fmt.Sprintf("%d/%d tested (%.0f%%); untested=%d", covTested, covTotal, covPct, covTotal-covTested),
			coverageMatrixBlock(matrix), summarizeMemories(memories))
		var plannerSess *model.Session
		var out sessionOutcome
		var lastPlannerErr error
		budgetStop := false
		for _, plannerProfile := range plannerProfiles {
			if ctx.Err() != nil {
				m.finishTask(ctx, task, m.cancelStatus(taskID))
				return
			}
			pid := plannerProfile.Profile.ID
			sess, createErr := m.store.CreateSession(ctx, store.CreateSessionParams{
				TaskID: task.ID, AgentRole: "planner", ModelProfile: plannerProfile.Model,
				LLMProfileID: &pid,
			})
			if createErr != nil {
				lastPlannerErr = fmt.Errorf("create planner session: %w", createErr)
				m.log.Warn("create planner session with profile", "task_id", taskID,
					"profile", plannerProfile.Profile.Name, "err", createErr)
				continue
			}
			tryOut, runErr := m.runSession(ctx, sessionRequest{
				Task: task, Engagement: eng, Session: sess, Role: opencode.RolePlanner,
				Agent: "planner", Profile: plannerProfile, SystemPrompt: plannerSystem, Prompt: prompt,
				DoneFile: "intents.json", Timeout: m.cfg.PlannerTimeout, Steps: 20,
			})
			if runErr == nil {
				plannerSess = sess
				out = tryOut
				break
			}
			lastPlannerErr = runErr
			if ctx.Err() != nil {
				m.finishTask(ctx, task, m.cancelStatus(taskID))
				return
			}
			if errors.Is(runErr, opencode.ErrBudgetExceeded) {
				appendHint(ctx, m.store, task, gs, "planner session exceeded the task budget")
				budgetStop = true
				break
			}
			m.log.Warn("planner profile failed", "task_id", taskID,
				"profile", plannerProfile.Profile.Name, "err", runErr)
		}
		if budgetStop {
			break
		}
		if plannerSess == nil {
			reason := failureReason(lastPlannerErr, "planner")
			m.log.Error("all planner profiles exhausted", "task_id", taskID, "reason", reason)
			m.finishTaskWithError(ctx, task, "stalled", truncate(reason, 2000))
			return
		}
		intents, err := parseIntents(out.File, out.Result.Text)
		if err != nil {
			m.log.Warn("planner produced no parseable intents", "task_id", taskID, "err", err)
			appendHint(ctx, m.store, task, gs, "planner produced no parseable intents")
			break
		}

		newIntents := make([]intentDoc, 0, len(intents))
		for _, in := range intents {
			in.Goal = trim(in.Goal, 500)
			in.Rationale = trim(in.Rationale, 1000)
			if in.Goal == "" {
				continue
			}
			in.AssetIDs = filterAssetIDs(in.AssetIDs, gs.AssetByID)
			h := intentHash(in.Goal, in.AssetIDs)
			if gs.IntentHashes[h] {
				continue
			}
			gs.IntentHashes[h] = true
			newIntents = append(newIntents, in)
			if len(newIntents) >= m.cfg.MaxIntentsPerRound {
				break
			}
		}
		if len(newIntents) == 0 {
			m.publish("planner.intents", task.ID, task.EngagementID, map[string]any{
				"round": round, "count": 0, "message": "no new intents; stopping",
			})
			break
		}

		type job struct {
			nodeID uuid.UUID
			intent intentDoc
		}
		jobs := make([]job, 0, len(newIntents))
		for _, in := range newIntents {
			nodeID, err := createIntentNode(ctx, m.store, task, gs, in, round)
			if err != nil {
				m.log.Warn("create intent node", "task_id", taskID, "err", err)
				continue
			}
			gs.Intents = append(gs.Intents, intentView{Goal: in.Goal, AssetIDs: in.AssetIDs})
			jobs = append(jobs, job{nodeID: nodeID, intent: in})
		}
		m.publish("planner.intents", task.ID, task.EngagementID, map[string]any{
			"round": round, "count": len(jobs), "intents": jobs,
		})
		if len(jobs) == 0 {
			break
		}

		profiles, rotation, err := m.workerChain(ctx, task)
		if err != nil || len(profiles) == 0 {
			reason := "no available LLM profile for worker"
			if err != nil {
				if strings.HasPrefix(err.Error(), "no available LLM profile") {
					reason = err.Error()
				} else {
					reason += ": " + err.Error()
				}
			}
			m.log.Error("resolve worker profiles", "task_id", taskID, "err", err)
			m.finishTaskWithError(ctx, task, "stalled", truncate(reason, 2000))
			return
		}
		maxWorkers := task.MaxWorkers
		if maxWorkers < 1 {
			maxWorkers = 1
		}
		sem := make(chan struct{}, maxWorkers)
		var wg sync.WaitGroup
		var successes, failures int32
		var lastErrMu sync.Mutex
		lastWorkerErr := ""
		for idx, j := range jobs {
			if ctx.Err() != nil {
				break
			}
			if !m.canAffordWorker(ctx, taskID) {
				appendHint(ctx, m.store, task, gs, "remaining budget is below the average worker cost")
				break
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(j job, idx int) {
				defer wg.Done()
				defer func() { <-sem }()
				local := copyGraphState(gs)
				order := profiles
				if rotation && len(profiles) > 1 {
					start := idx % len(profiles)
					order = append(append([]roleProfile{}, profiles[start:]...), profiles[:start]...)
				}
				var jobErr error
				for _, p := range order {
					if ctx.Err() != nil {
						return
					}
					if err := m.runWorker(ctx, task, eng, local, plannerSess.ID, j.nodeID, j.intent, p); err == nil {
						atomic.AddInt32(&successes, 1)
						return
					} else {
						jobErr = err
						m.log.Warn("worker profile failed", "task_id", task.ID,
							"profile", p.Profile.Name, "err", err)
					}
				}
				atomic.AddInt32(&failures, 1)
				if jobErr != nil {
					lastErrMu.Lock()
					lastWorkerErr = jobErr.Error()
					lastErrMu.Unlock()
				}
			}(j, idx)
		}
		wg.Wait()
		if ctx.Err() != nil {
			m.finishTask(ctx, task, m.cancelStatus(taskID))
			return
		}
		if len(jobs) > 0 && atomic.LoadInt32(&successes) == 0 && atomic.LoadInt32(&failures) >= int32(len(jobs)) {
			lastErrMu.Lock()
			last := lastWorkerErr
			lastErrMu.Unlock()
			var lastErr error
			if last != "" {
				lastErr = errors.New(last)
			}
			reason := failureReason(lastErr, "worker")
			m.log.Error("all worker profiles exhausted", "task_id", taskID, "reason", reason)
			m.finishTaskWithError(ctx, task, "stalled", truncate(reason, 2000))
			return
		}

		if g2, err := loadGraphState(ctx, m.store, task); err == nil {
			gs = g2
		}
	}

	m.finishTask(ctx, task, "completed")
}

func (m *Manager) runWorker(ctx context.Context, task *model.Task, eng *model.Engagement, gs *graphState, parentSession, intentNodeID uuid.UUID, in intentDoc, profile roleProfile) error {
	pid := profile.Profile.ID
	sess, err := m.store.CreateSession(ctx, store.CreateSessionParams{
		TaskID: task.ID, AgentRole: "worker", ModelProfile: profile.Model,
		LLMProfileID: &pid, ParentSessionID: &parentSession, IntentNodeID: &intentNodeID,
	})
	if err != nil {
		m.log.Warn("create worker session", "task_id", task.ID, "err", err)
		return err
	}
	prompt := workerInstruction(task.Goal, in.Goal, intentNodeID.String(),
		summarizeAssets(assetViews(gs.Assets)), summarizeFacts(gs.Facts),
		task.BudgetTokens, task.BudgetTurns)
	out, runErr := m.runSession(ctx, sessionRequest{
		Task: task, Engagement: eng, Session: sess, Role: opencode.RoleWorker,
		Agent: "worker", Profile: profile, SystemPrompt: workerSystem, Prompt: prompt,
		DoneFile: "worker_report.json", Timeout: m.cfg.SessionTimeout,
		IntentNodeID: &intentNodeID, Steps: 40,
	})
	if runErr != nil {
		if ctx.Err() == nil {
			m.log.Warn("worker session failed", "task_id", task.ID, "intent", in.Goal, "err", runErr)
		}
		return runErr
	}
	rep, err := parseWorkerReport(out.File, out.Result.Text)
	if err != nil {
		m.log.Warn("worker report unparseable", "task_id", task.ID, "err", err)
		return err
	}
	facts, hints, assets, err := writeWorkerReport(ctx, m.store, task, gs, intentNodeID, sess.ID, rep)
	if err != nil {
		m.log.Warn("write worker report", "task_id", task.ID, "err", err)
		return err
	}
	m.publish("worker.report", task.ID, task.EngagementID, map[string]any{
		"session_id": sess.ID, "intent": in.Goal, "facts": facts, "hints": hints, "assets": assets,
	})
	return nil
}

// roleChain builds the ordered fallback chain for a role: the explicit role
// profile, then the task's ordered worker list, then the task default. Invalid
// or disabled profiles are skipped (with a log) so one bad entry does not make
// the whole task unusable; if nothing resolves, the caller stalls with a reason.
func (m *Manager) roleChain(ctx context.Context, task *model.Task, role string) ([]roleProfile, error) {
	out := make([]roleProfile, 0, 3)
	seen := map[uuid.UUID]bool{}
	var errs []string
	add := func(pid uuid.UUID) {
		if pid == uuid.Nil || seen[pid] {
			return
		}
		rp, err := m.resolveProfileID(ctx, pid)
		if err != nil {
			errs = append(errs, err.Error())
			m.log.Warn("profile unavailable while building chain", "task_id", task.ID,
				"role", role, "profile_id", pid, "err", err)
			return
		}
		seen[pid] = true
		out = append(out, rp)
	}
	if pid, err := m.store.TaskRoleProfile(ctx, task.ID, role); err == nil && pid != nil {
		add(*pid)
	}
	// The task default is the planner/reporter default; the ordered worker list
	// is a fallback, not the preferred planner model.
	if task.LLMProfileID != nil {
		add(*task.LLMProfileID)
	}
	if cfg, err := m.store.GetTaskLLMConfig(ctx, task.ID); err == nil {
		for _, p := range cfg.WorkerProfiles {
			add(p.ProfileID)
		}
	}
	if len(out) == 0 {
		detail := strings.Join(errs, "; ")
		if detail == "" {
			detail = "no profile configured"
		}
		return nil, fmt.Errorf("no available LLM profile for %s: %s", role, detail)
	}
	return out, nil
}

// workerChain returns the worker profiles. A fixed task_profiles.worker wins
// (chain of one, no rotation); otherwise the ordered task list is used; otherwise
// the task/default profile. Rotation starts a different profile per intent but
// the worker still fails over through the rest of the chain on session error.
func (m *Manager) workerChain(ctx context.Context, task *model.Task) ([]roleProfile, bool, error) {
	if pid, err := m.store.TaskRoleProfile(ctx, task.ID, "worker"); err == nil && pid != nil {
		rp, resolveErr := m.resolveProfileID(ctx, *pid)
		if resolveErr == nil {
			return []roleProfile{rp}, false, nil
		}
		m.log.Warn("fixed worker profile unavailable; falling back to ordered list",
			"task_id", task.ID, "err", resolveErr)
	}
	cfg, err := m.store.GetTaskLLMConfig(ctx, task.ID)
	if err == nil && len(cfg.WorkerProfiles) > 0 {
		out := make([]roleProfile, 0, len(cfg.WorkerProfiles))
		seen := map[uuid.UUID]bool{}
		var errs []string
		for _, p := range cfg.WorkerProfiles {
			if p.ProfileID == uuid.Nil || seen[p.ProfileID] {
				continue
			}
			rp, resolveErr := m.resolveProfileID(ctx, p.ProfileID)
			if resolveErr != nil {
				errs = append(errs, resolveErr.Error())
				m.log.Warn("worker profile unavailable", "task_id", task.ID,
					"profile_id", p.ProfileID, "err", resolveErr)
				continue
			}
			seen[p.ProfileID] = true
			out = append(out, rp)
		}
		if len(out) > 0 {
			return out, cfg.WorkerRotationEnabled && len(out) > 1, nil
		}
		if len(errs) > 0 {
			return nil, false, fmt.Errorf("no available LLM profile for worker: %s", strings.Join(errs, "; "))
		}
	}
	rp, err := m.resolveRoleProfile(ctx, task, "worker")
	if err != nil {
		return nil, false, err
	}
	return []roleProfile{rp}, false, nil
}

// workerPlan retains the old internal call site for retests.
func (m *Manager) workerPlan(ctx context.Context, task *model.Task) ([]roleProfile, bool, error) {
	return m.workerChain(ctx, task)
}

// failureReason turns the last session error into an operator-facing terminal
// reason. Rate-limit/auth/model/timeout errors are reported as no available
// LLM profile; other failures still produce a clear stalled reason.
func failureReason(err error, role string) string {
	if err == nil {
		return "no available LLM profile for " + role
	}
	msg := strings.TrimSpace(err.Error())
	low := strings.ToLower(msg)
	for _, needle := range []string{
		"429", "rate limit", "ratelimit", "quota", "too many requests",
		"401", "403", "unauthorized", "forbidden", "invalid api key",
		"model not found", "no providers", "provider error", "overloaded",
		"timed out", "timeout", "deadline exceeded", "context deadline",
	} {
		if strings.Contains(low, needle) {
			return "no available LLM profile for " + role + ": " + truncate(msg, 1800)
		}
	}
	return "all " + role + " sessions failed: " + truncate(msg, 1800)
}

func (m *Manager) finishTask(ctx context.Context, task *model.Task, status string) {
	m.finishTaskWithError(ctx, task, status, "")
}

// finishTaskWithError stores a terminal status plus the operator-facing reason.
// The reason is surfaced on the task page and in /api/operator/health.
func (m *Manager) finishTaskWithError(ctx context.Context, task *model.Task, status, reason string) {
	finalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	if err := m.store.FinishTaskWithError(finalCtx, task.ID, status, reason); err != nil {
		m.log.Error("finish task", "task_id", task.ID, "status", status, "err", err)
	}
	m.publish("task.updated", task.ID, task.EngagementID, map[string]any{
		"status": status, "error": reason,
	})
	m.log.Info("task finished", "task_id", task.ID, "status", status, "reason", reason)
}

func (m *Manager) canAffordPlanner(ctx context.Context, taskID uuid.UUID) bool {
	return m.canAfford(ctx, taskID, 20000, 5)
}

func (m *Manager) canAffordWorker(ctx context.Context, taskID uuid.UUID) bool {
	avgTokens, avgTurns, count, err := m.store.AverageWorkerUsage(ctx, taskID)
	if err != nil || count == 0 {
		avgTokens, avgTurns = 50000, 10
	}
	if avgTokens < 1 {
		avgTokens = 1
	}
	if avgTurns < 1 {
		avgTurns = 1
	}
	return m.canAfford(ctx, taskID, int64(avgTokens), int(avgTurns))
}

func (m *Manager) canAfford(ctx context.Context, taskID uuid.UUID, needTokens int64, needTurns int) bool {
	task, err := m.store.GetTask(ctx, taskID)
	if err != nil {
		return false
	}
	if task.BudgetTokens == 0 && task.BudgetTurns == 0 {
		return true
	}
	if task.BudgetTokens > 0 && task.BudgetTokens-task.TokensUsed < needTokens {
		return false
	}
	if task.BudgetTurns > 0 && task.BudgetTurns-task.TurnsUsed < needTurns {
		return false
	}
	return true
}

func (m *Manager) withinSessionBudget(ctx context.Context, taskID uuid.UUID, u opencode.Usage) bool {
	task, err := m.store.GetTask(ctx, taskID)
	if err != nil {
		return true
	}
	if task.BudgetTokens > 0 && task.TokensUsed+u.TotalTokens() > task.BudgetTokens {
		return false
	}
	if task.BudgetTurns > 0 && task.TurnsUsed+u.Turns > task.BudgetTurns {
		return false
	}
	return true
}

// PreviewConfig renders the redacted opencode config for a task/role.
func (m *Manager) PreviewConfig(ctx context.Context, taskID uuid.UUID, role string) (string, json.RawMessage, error) {
	task, err := m.store.GetTask(ctx, taskID)
	if err != nil {
		return "", nil, err
	}
	planner, err := m.resolveRoleProfile(ctx, task, "planner")
	if err != nil {
		return "", nil, err
	}
	worker, err := m.resolveRoleProfile(ctx, task, "worker")
	if err != nil {
		worker = planner
	}
	reporter, err := m.resolveRoleProfile(ctx, task, "reporter")
	if err != nil {
		reporter = planner
	}
	if role == "" {
		role = "planner"
	}
	switch role {
	case "planner", "worker", "reporter":
	default:
		return "", nil, fmt.Errorf("unknown role %q", role)
	}
	agents := []opencode.AgentSpec{
		{Agent: "planner", Profile: planner.Profile, Model: planner.Model, Prompt: plannerSystem, Steps: 20},
		{Agent: "worker", Profile: worker.Profile, Model: worker.Model, Prompt: workerSystem, Steps: 40},
		{Agent: "reporter", Profile: reporter.Profile, Model: reporter.Model, Prompt: reporterSystem, Steps: 10},
	}
	// Preview the requested role's MCP servers only, so a worker-only custom
	// server does not appear in planner/reporter previews.
	mcpServers, _ := m.store.ListMCPServersForRole(ctx, role)
	mcpSpecs := mcpSpecs(mcpServers)
	toolDefs, _ := m.store.ListToolDefinitionsByIDs(ctx, store.ParseToolIDs(task.ToolIDs))
	toolSpecs := make([]opencode.ToolSpec, 0, len(toolDefs))
	for _, td := range toolDefs {
		toolSpecs = append(toolSpecs, opencode.ToolSpec{Name: td.OpenCodeName, Description: td.Name, RiskTier: td.RiskTier, Invocation: td.Invocation, RequiresNetwork: td.RequiresNetwork})
	}
	agents[0].AllowExternal = mcpAllowedForRole(mcpServers, "planner")
	agents[1].AllowExternal = len(toolSpecs) > 0 || mcpAllowedForRole(mcpServers, "worker")
	agents[2].AllowExternal = mcpAllowedForRole(mcpServers, "reporter")
	raw, err := opencode.Render(opencode.RenderOptions{Agents: agents, MCP: mcpSpecs, Redact: true})
	if err != nil {
		return "", nil, err
	}
	selected := planner.Model
	switch role {
	case "worker":
		selected = worker.Model
	case "reporter":
		selected = reporter.Model
	case "", "planner":
	default:
		return "", nil, fmt.Errorf("unknown role %q", role)
	}
	return selected, raw, nil
}

func toolsJSON(role opencode.Role, specs []opencode.ToolSpec) string {
	if role != opencode.RoleWorker || len(specs) == 0 {
		return ""
	}
	b, _ := json.Marshal(specs)
	return string(b)
}

func mcpSpecs(servers []model.MCPServerConfig) []opencode.MCPServerSpec {
	out := make([]opencode.MCPServerSpec, 0, len(servers))
	for _, m := range servers {
		if !m.Enabled {
			continue
		}
		var c mcpclient.Connection
		_ = json.Unmarshal(m.Connection, &c)
		spec := opencode.MCPServerSpec{Name: m.Name, Type: "local", Command: c.Command, Environment: c.Environment, CWD: c.CWD, URL: c.URL, Headers: c.Headers}
		if m.Transport == "http" || m.Transport == "sse" {
			spec.Type = "remote"
		}
		out = append(out, spec)
	}
	return out
}

func mcpAllowedForRole(servers []model.MCPServerConfig, role string) bool {
	for _, m := range servers {
		if !m.Enabled {
			continue
		}
		var roles []string
		_ = json.Unmarshal(m.AllowedAgentRoles, &roles)
		for _, r := range roles {
			if r == role {
				return true
			}
		}
	}
	return false
}

func (m *Manager) operatorSteering(ctx context.Context, taskID uuid.UUID) string {
	msgs, err := m.store.ListTaskMessages(ctx, taskID, 200)
	if err != nil {
		return "(none)"
	}
	humans := []string{}
	for _, msg := range msgs {
		if msg.Role == "human" {
			humans = append(humans, msg.Content)
		}
	}
	if len(humans) == 0 {
		return "(none)"
	}
	if len(humans) > 5 {
		humans = humans[len(humans)-5:]
	}
	return strings.Join(humans, "\n---\n")
}

func copyGraphState(gs *graphState) *graphState {
	cp := &graphState{
		GoalNodeID: gs.GoalNodeID, GoalNodeFound: gs.GoalNodeFound,
		Assets:    append([]model.Asset{}, gs.Assets...),
		AssetByID: map[string]model.Asset{},
		Facts:     append([]factView{}, gs.Facts...),
	}
	for k, v := range gs.AssetByID {
		cp.AssetByID[k] = v
	}
	return cp
}

func assetViews(assets []model.Asset) []assetView {
	out := make([]assetView, 0, len(assets))
	for _, a := range assets {
		out = append(out, assetView{ID: a.ID.String(), Type: a.Type, Value: a.Value})
	}
	return out
}

func trim(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// ResolvedAgents returns the profiles the runner would actually use for each
// fixed role at session start. The UI uses this instead of a stale task snapshot.
func (m *Manager) ResolvedAgents(ctx context.Context, taskID uuid.UUID) (json.RawMessage, error) {
	task, err := m.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, role := range []string{"planner", "worker", "reporter"} {
		rp, err := m.resolveRoleProfile(ctx, task, role)
		if err != nil {
			// Mirror the worker fallback: if a role cannot resolve, use planner.
			if p, perr := m.resolveRoleProfile(ctx, task, "planner"); perr == nil {
				rp = p
			} else {
				out[role] = map[string]any{"error": err.Error()}
				continue
			}
		}
		out[role] = map[string]any{
			"profile_id": rp.Profile.ID, "name": rp.Profile.Name,
			"format": rp.Profile.Format, "model": rp.Model,
		}
	}
	return json.Marshal(out)
}

// Helper runs a strictly tool-less opencode session for the read/draft helper.
// The agent has no tools or MCP servers; the caller supplies a role-scoped
// context snapshot. This is not an execution path.
func (m *Manager) Helper(ctx context.Context, taskID *uuid.UUID, prompt string) (string, error) {
	var pid uuid.UUID
	if taskID != nil {
		task, err := m.store.GetTask(ctx, *taskID)
		if err != nil {
			return "", err
		}
		if task.LLMProfileID != nil {
			pid = *task.LLMProfileID
		}
	}
	if pid == uuid.Nil {
		profiles, err := m.store.ListProfiles(ctx)
		if err != nil {
			return "", err
		}
		for _, p := range profiles {
			if p.Enabled {
				pid = p.ID
				break
			}
		}
	}
	if pid == uuid.Nil {
		return "", fmt.Errorf("no enabled llm profile for helper")
	}
	rp, err := m.resolveProfileID(ctx, pid)
	if err != nil {
		return "", err
	}
	cfg, err := opencode.Render(opencode.RenderOptions{Agents: []opencode.AgentSpec{{
		Agent: "helper", Profile: rp.Profile, Model: rp.Model, Steps: 1,
		Prompt: "You are the Hackbot helper. You have NO tools and may not execute, save or change anything. Answer only from the supplied context. For draft requests return a fenced JSON object matching the requested shape, or say plainly if an existing server/capability was not supplied. Be concise.",
	}}})
	if err != nil {
		return "", err
	}
	tid, sid := uuid.New(), uuid.New()
	ws, err := opencode.PrepareWorkspace(m.cfg.WorkDir, tid, sid, cfg, nil)
	if err != nil {
		return "", err
	}
	defer ws.Cleanup()
	env := opencode.BuildEnv(opencode.EnvOptions{Workspace: ws, Home: m.cfg.Home, TaskID: tid, SessionID: sid,
		AgentRole: "helper", FindingThreshold: m.cfg.FindingThreshold, ApprovalTimeout: m.cfg.ApprovalTimeout,
		ProviderEnv: opencode.CollectProviderEnv(append(opencode.DefaultProviderEnvNames(), m.cfg.ProviderEnvNames...))})
	res, err := m.runner.Run(ctx, opencode.SessionSpec{
		TaskID: tid, SessionID: sid, Role: opencode.RoleReporter, Agent: "helper", Model: rp.Model,
		Workspace: ws.Root, Prompt: prompt, Env: env, Timeout: 2 * time.Minute,
	}, opencode.NopSink{})
	if err != nil {
		return "", err
	}
	return res.Text, nil
}
