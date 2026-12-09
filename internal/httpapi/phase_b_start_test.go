package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/cryptoutil"
	"github.com/dhinesh2411/hackbot/internal/opencode"
	"github.com/dhinesh2411/hackbot/internal/orchestrator"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type noopRunner struct{}

func (noopRunner) Run(ctx context.Context, spec opencode.SessionSpec, sink opencode.Sink) (opencode.Result, error) {
	return opencode.Result{}, errors.New("noop runner")
}

func autoPolicy(t *testing.T, e *env, eng string) {
	t.Helper()
	e.expect(http.MethodPut, "/api/engagements/"+eng+"/skill-policy", skillPolicyBody("auto", 2, 2, 2, 40000, []string{"bb-methodology"}, nil), http.StatusOK)
}

func startManager(t *testing.T) *orchestrator.Manager {
	t.Helper()
	cipher, err := cryptoutil.New(bytes.Repeat([]byte{0x22}, 32))
	if err != nil {
		t.Fatal(err)
	}
	token, err := testServer.ServiceToken()
	if err != nil {
		t.Fatal(err)
	}
	return orchestrator.New(testServer.Store(), orchestrator.Config{
		WorkDir: t.TempDir(), APIURL: testBaseURL, SessionTimeout: time.Second,
		PlannerTimeout: time.Second, MaxPlannerRounds: 1, MaxIntentsPerRound: 1,
		FindingThreshold: "high", ApprovalTimeout: time.Minute,
	}, cipher, noopRunner{}, token, testServer.PublishEvent, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestTaskStartAutoSnapshotsSkills(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase-b-start-auto")
	task := makeTask(t, e, eng)
	seedSkill(t, "bb-methodology", "base", "base content", nil, true)
	autoPolicy(t, e, eng)
	mgr := startManager(t)
	if err := mgr.Start(uuid.MustParse(task)); err != nil {
		t.Fatalf("start: %v", err)
	}
	n, err := testServer.Store().CountTaskRoleSkills(context.Background(), uuid.MustParse(task))
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("task start snapshots = %d roles, want 3", n)
	}
}

func TestTaskResumeDoesNotReselect(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase-b-resume-no-reselect")
	task := makeTask(t, e, eng)
	seedSkill(t, "bb-methodology", "base", "base content", nil, true)
	autoPolicy(t, e, eng)
	mgr := startManager(t)
	taskID := uuid.MustParse(task)
	if err := mgr.Start(taskID); err != nil {
		t.Fatalf("start: %v", err)
	}
	before, err := testServer.Store().CountTaskRoleSkills(context.Background(), taskID)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a resume: stop the first run, mark the task paused and start it
	// again. Existing per-role snapshots must be preserved, not replaced.
	waitCtx, waitCancel := context.WithTimeout(context.Background(), 3*time.Second)
	mgr.StopAll(waitCtx)
	waitCancel()
	paused := "paused"
	if _, err := testServer.Store().UpdateTask(context.Background(), taskID, store.TaskUpdate{Status: &paused}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Start(taskID); err != nil {
		t.Fatalf("resume start: %v", err)
	}
	after, err := testServer.Store().CountTaskRoleSkills(context.Background(), taskID)
	if err != nil {
		t.Fatal(err)
	}
	if after != before || before != 3 {
		t.Fatalf("resume changed skills: before=%d after=%d", before, after)
	}
}

func TestTaskStartAutoFillsOnlyEmptyRoles(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase-b-start-manual-role")
	task := makeTask(t, e, eng)
	taskID := uuid.MustParse(task)
	seedSkill(t, "bb-methodology", "base", "base content", nil, true)
	seedSkill(t, "evidence-hygiene", "base", "hygiene content", nil, true)
	manual := seedSkill(t, "manual-worker", "manual", "manual content", nil, true)
	if err := testServer.Store().SetTaskRoleSkills(context.Background(), taskID, "worker", []uuid.UUID{manual}); err != nil {
		t.Fatal(err)
	}
	autoPolicy(t, e, eng)
	mgr := startManager(t)
	if err := mgr.Start(taskID); err != nil {
		t.Fatalf("start: %v", err)
	}
	var workerCount, plannerCount, reporterCount int
	if err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM task_role_skills WHERE task_id=$1 AND role='worker'`, taskID).Scan(&workerCount); err != nil {
		t.Fatal(err)
	}
	if err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM task_role_skills WHERE task_id=$1 AND role='planner'`, taskID).Scan(&plannerCount); err != nil {
		t.Fatal(err)
	}
	if err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM task_role_skills WHERE task_id=$1 AND role='reporter'`, taskID).Scan(&reporterCount); err != nil {
		t.Fatal(err)
	}
	if workerCount != 1 || plannerCount == 0 || reporterCount == 0 {
		t.Fatalf("manual worker should be preserved while other roles fill: worker=%d planner=%d reporter=%d",
			workerCount, plannerCount, reporterCount)
	}
	var workerSkill uuid.UUID
	if err := testPool.QueryRow(context.Background(), `SELECT skill_id FROM task_role_skills WHERE task_id=$1 AND role='worker'`, taskID).Scan(&workerSkill); err != nil {
		t.Fatal(err)
	}
	if workerSkill != manual {
		t.Fatalf("manual worker skill was replaced: got %s want %s", workerSkill, manual)
	}
}
