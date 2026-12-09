package httpapi_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dhinesh2411/hackbot/db"
	"github.com/dhinesh2411/hackbot/internal/config"
	"github.com/dhinesh2411/hackbot/internal/database"
	"github.com/dhinesh2411/hackbot/internal/httpapi"
)

var (
	testPool   *pgxpool.Pool
	testServer *httpapi.Server
	testPG     *embeddedpostgres.EmbeddedPostgres
)

func TestMain(m *testing.M) {
	if os.Getenv("HACKBOT_SKIP_DB_TESTS") == "1" {
		fmt.Println("HACKBOT_SKIP_DB_TESTS=1: skipping database-backed tests")
		os.Exit(0)
	}
	dsn := os.Getenv("HACKBOT_TEST_DATABASE_URL")
	cleanup := func() {}
	if dsn == "" {
		var err error
		dsn, cleanup, err = startEmbedded()
		if err != nil {
			fmt.Fprintln(os.Stderr, "embedded postgres:", err)
			os.Exit(1)
		}
	}
	ctx := context.Background()
	pool, err := database.Open(ctx, dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if _, err := database.Migrate(ctx, pool, db.Migrations(), logger); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
	cfg := &config.Config{
		AuthUsername:    "admin",
		AuthPassword:    "test-password-123",
		JWTSecret:       bytes.Repeat([]byte{0x11}, 48),
		JWTTTL:          time.Hour,
		EncryptionKey:   bytes.Repeat([]byte{0x22}, 32),
		CORSOrigins:     []string{"http://localhost:3000"},
		ApprovalTimeout: 10 * time.Minute,
		DevMode:         true,
	}
	srv, err := httpapi.New(cfg, pool, logger)
	if err != nil {
		fmt.Fprintln(os.Stderr, "server:", err)
		os.Exit(1)
	}
	testPool, testServer = pool, srv
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Point the env helper at the httptest server.
	testBaseURL = ts.URL
	cfg.APIURL = ts.URL
	code := m.Run()
	pool.Close()
	cleanup()
	os.Exit(code)
}

var testBaseURL string

func startEmbedded() (string, func(), error) {
	port := freePort()
	dir, err := os.MkdirTemp("", "hackbot-pg-")
	if err != nil {
		return "", func() {}, err
	}
	wd, _ := os.Getwd()
	root := filepath.Dir(filepath.Dir(wd)) // internal/httpapi -> repo root
	binCache := filepath.Join(root, ".cache", "embedded-pg")

	pg := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().
		Version(embeddedpostgres.V16).
		Port(uint32(port)).
		DataPath(filepath.Join(dir, "data")).
		RuntimePath(filepath.Join(dir, "runtime")).
		BinariesPath(binCache).
		StartTimeout(180 * time.Second))
	if err := pg.Start(); err != nil {
		os.RemoveAll(dir)
		return "", func() {}, err
	}
	testPG = pg
	dsn := fmt.Sprintf("postgres://postgres:postgres@127.0.0.1:%d/postgres?sslmode=disable", port)
	return dsn, func() {
		_ = pg.Stop()
		os.RemoveAll(dir)
	}, nil
}

func freePort() int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// ── helpers ─────────────────────────────────────────────────────────────────

type env struct {
	t     *testing.T
	base  string
	token string
	http  *http.Client
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, base: testBaseURL, http: &http.Client{Timeout: 20 * time.Second}}
	out := e.expect(http.MethodPost, "/api/auth/login", map[string]any{
		"username": "admin", "password": "test-password-123",
	}, http.StatusOK)
	e.token = str(out["token"])
	if e.token == "" {
		t.Fatal("login returned empty token")
	}
	return e
}

func (e *env) request(method, path string, body any) (int, map[string]any, string) {
	e.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.base+path, rdr)
	if err != nil {
		e.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if e.token != "" {
		req.Header.Set("Authorization", "Bearer "+e.token)
	}
	resp, err := e.http.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var m map[string]any
	if len(raw) > 0 && resp.Header.Get("Content-Type") != "text/markdown; charset=utf-8" {
		_ = json.Unmarshal(raw, &m)
	}
	return resp.StatusCode, m, string(raw)
}

func (e *env) expect(method, path string, body any, want int) map[string]any {
	e.t.Helper()
	code, m, raw := e.request(method, path, body)
	if code != want {
		e.t.Fatalf("%s %s: status %d want %d\nbody: %s", method, path, code, want, raw)
	}
	return m
}

func (e *env) raw(method, path string) (int, string, http.Header) {
	e.t.Helper()
	req, _ := http.NewRequest(method, e.base+path, nil)
	if e.token != "" {
		req.Header.Set("Authorization", "Bearer "+e.token)
	}
	resp, err := e.http.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func num(v any) int {
	f, _ := v.(float64)
	return int(f)
}

func items(m map[string]any) []any {
	v, _ := m["items"].([]any)
	return v
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func errCode(m map[string]any) string {
	return str(obj(m["error"])["code"])
}

func idOf(m map[string]any) string {
	return str(m["id"])
}

// ── tests ───────────────────────────────────────────────────────────────────

func TestAuthRequired(t *testing.T) {
	e := &env{t: t, base: testBaseURL, http: &http.Client{Timeout: 5 * time.Second}}
	code, m, _ := e.request(http.MethodGet, "/api/engagements", nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request: status %d", code)
	}
	if errCode(m) != "unauthorized" {
		t.Fatalf("error code = %q", errCode(m))
	}
	e.expect(http.MethodPost, "/api/auth/login", map[string]any{"username": "admin", "password": "wrong"}, http.StatusUnauthorized)
	e = newEnv(t)
	out := e.expect(http.MethodGet, "/api/me", nil, http.StatusOK)
	if str(out["user"]) != "admin" {
		t.Fatalf("/api/me = %v", out)
	}
	if code, _, _ := e.request(http.MethodGet, "/api/healthz", nil); code != http.StatusOK {
		t.Fatalf("healthz = %d", code)
	}
}

func TestEndToEnd(t *testing.T) {
	e := newEnv(t)

	// Stub provider /models upstream.
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test-abcd1234" {
			t.Errorf("upstream Authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"model-b"},{"id":"model-a"}]}`)
	}))
	defer upstream.Close()

	var (
		engagementID string
		assetID      string
		profileID    string
		taskID       string
		sessionID    string
		evidenceID   string
		findingID    string
		nodeID       string
		autoCallID   string
		pendingID    string
		blockedID    string
	)

	t.Run("engagement scope validation", func(t *testing.T) {
		bad := e.expect(http.MethodPost, "/api/engagements", map[string]any{
			"name": "no scope", "scope_rules": map[string]any{"allowed_ports": []int{443}},
		}, http.StatusBadRequest)
		if errCode(bad) != "validation_error" {
			t.Fatalf("expected validation_error, got %v", bad)
		}
		bad = e.expect(http.MethodPost, "/api/engagements", map[string]any{
			"name": "bad cidr", "scope_rules": map[string]any{"allowed_cidrs": []string{"10.0.0.0/99"}},
		}, http.StatusBadRequest)
		_ = bad

		created := e.expect(http.MethodPost, "/api/engagements", map[string]any{
			"name": "Acme internal",
			"scope_rules": map[string]any{
				"allowed_domains": []string{"app.example.com", "*.example.com"},
				"allowed_cidrs":   []string{"10.20.0.0/16"},
				"allowed_ports":   []int{80, 443, 8443},
				"denied_domains":  []string{"admin.example.com"},
				"allowed_schemes": []string{"http", "https"},
			},
		}, http.StatusCreated)
		engagementID = idOf(created)
		if engagementID == "" {
			t.Fatal("missing engagement id")
		}
		got := e.expect(http.MethodGet, "/api/engagements/"+engagementID, nil, http.StatusOK)
		if str(got["name"]) != "Acme internal" {
			t.Fatalf("engagement = %v", got)
		}
	})

	t.Run("assets and coverage", func(t *testing.T) {
		a := e.expect(http.MethodPost, "/api/engagements/"+engagementID+"/assets", map[string]any{
			"type": "domain", "value": "APP.Example.com.",
		}, http.StatusCreated)
		assetID = idOf(a)
		if str(a["value"]) != "app.example.com" {
			t.Fatalf("asset not normalized: %v", a)
		}
		e.expect(http.MethodPost, "/api/engagements/"+engagementID+"/assets", map[string]any{
			"type": "domain", "value": "app.example.com",
		}, http.StatusConflict)
		list := e.expect(http.MethodGet, "/api/engagements/"+engagementID+"/assets?coverage=untested", nil, http.StatusOK)
		if len(items(list)) != 1 {
			t.Fatalf("asset list = %v", list)
		}
		asset := e.expect(http.MethodGet, "/api/assets/"+assetID, nil, http.StatusOK)
		if asset["tested"] != false {
			t.Fatalf("new asset should be untested: %v", asset)
		}
	})

	t.Run("scope check endpoint", func(t *testing.T) {
		ok := e.expect(http.MethodPost, "/api/engagements/"+engagementID+"/scope-check", map[string]any{
			"target": "https://app.example.com/api",
		}, http.StatusOK)
		if ok["allowed"] != true {
			t.Fatalf("in-scope target denied: %v", ok)
		}
		denied := e.expect(http.MethodPost, "/api/engagements/"+engagementID+"/scope-check", map[string]any{
			"target": "https://evil.net/",
		}, http.StatusOK)
		if denied["allowed"] != false {
			t.Fatalf("out-of-scope target allowed: %v", denied)
		}
		denied = e.expect(http.MethodPost, "/api/engagements/"+engagementID+"/scope-check", map[string]any{
			"target": "https://admin.example.com/",
		}, http.StatusOK)
		if denied["allowed"] != false {
			t.Fatalf("denied host allowed: %v", denied)
		}
	})

	t.Run("llm profile and fetch models", func(t *testing.T) {
		p := e.expect(http.MethodPost, "/api/llm-profiles", map[string]any{
			"name": "local-deepseek", "format": "openai-compatible",
			"base_url": upstream.URL, "model": "deepseek-v4.1-flash",
			"api_key": "sk-test-abcd1234",
		}, http.StatusCreated)
		profileID = idOf(p)
		if p["api_key_last4"] != "1234" || p["has_api_key"] != true {
			t.Fatalf("profile metadata = %v", p)
		}
		if _, ok := p["api_key"]; ok {
			t.Fatal("api_key leaked in response")
		}
		if _, ok := p["api_key_encrypted"]; ok {
			t.Fatal("api_key_encrypted leaked in response")
		}
		models := e.expect(http.MethodPost, "/api/llm-profiles/"+profileID+"/fetch-models", nil, http.StatusOK)
		if num(models["count"]) != 2 {
			t.Fatalf("models = %v", models)
		}
		// Metadata endpoint must not leak the key either.
		_, _, listing := e.request(http.MethodGet, "/api/llm-profiles", nil)
		if strings.Contains(listing, "sk-test-abcd1234") || strings.Contains(listing, "api_key_encrypted") {
			t.Fatal("profile list leaked secret material")
		}
		_, _, detail := e.request(http.MethodGet, "/api/llm-profiles/"+profileID, nil)
		if strings.Contains(detail, "sk-test-abcd1234") || strings.Contains(detail, "api_key_encrypted") {
			t.Fatal("profile detail leaked secret material")
		}
	})

	t.Run("task transition rules", func(t *testing.T) {
		tk := e.expect(http.MethodPost, "/api/tasks", map[string]any{
			"engagement_id":  engagementID,
			"goal":           "Find authentication weaknesses on app.example.com",
			"llm_profile_id": profileID,
			"budget_tokens":  200000,
			"budget_turns":   40,
			"role_profiles":  map[string]any{"worker": profileID},
		}, http.StatusCreated)
		taskID = idOf(tk)
		if taskID == "" {
			t.Fatalf("task = %v", tk)
		}
		if got := obj(tk["role_profiles"]); str(got["worker"]) != profileID {
			t.Fatalf("role_profiles = %v", tk["role_profiles"])
		}
		e.expect(http.MethodPatch, "/api/tasks/"+taskID, map[string]any{"status": "completed"}, http.StatusConflict)
		moved := e.expect(http.MethodPatch, "/api/tasks/"+taskID, map[string]any{"status": "planning"}, http.StatusOK)
		if str(moved["status"]) != "planning" {
			t.Fatalf("task status = %v", moved)
		}

		sess := e.expect(http.MethodPost, "/api/tasks/"+taskID+"/sessions", map[string]any{
			"agent_role": "worker", "model_profile": "local-deepseek/deepseek-v4.1-flash",
		}, http.StatusCreated)
		sessionID = idOf(sess)
	})

	t.Run("gate auto-approves in-scope GET", func(t *testing.T) {
		out := e.expect(http.MethodPost, "/api/tasks/"+taskID+"/tool-calls", map[string]any{
			"session_id": sessionID, "tool_name": "http_request",
			"input": map[string]any{"method": "GET", "url": "https://app.example.com/api/users"},
		}, http.StatusOK)
		if str(out["decision"]) != "auto_approved" || out["approved"] != true {
			t.Fatalf("gate = %v", out)
		}
		autoCallID = str(out["tool_call_id"])
		tc := e.expect(http.MethodGet, "/api/tool-calls/"+autoCallID, nil, http.StatusOK)
		if tc["approved"] != true || str(tc["status"]) != "approved" {
			t.Fatalf("tool call = %v", tc)
		}
		// Report execution result.
		done := e.expect(http.MethodPatch, "/api/tool-calls/"+autoCallID, map[string]any{
			"status": "completed", "output": map[string]any{"status": 200, "bytes": 120},
		}, http.StatusOK)
		if str(done["status"]) != "completed" {
			t.Fatalf("tool call completion = %v", done)
		}
	})

	t.Run("gate blocks out-of-scope target", func(t *testing.T) {
		code, body, raw := e.request(http.MethodPost, "/api/tasks/"+taskID+"/tool-calls", map[string]any{
			"session_id": sessionID, "tool_name": "http_request",
			"input": map[string]any{"method": "POST", "url": "https://evil.net/steal"},
		})
		if code != http.StatusForbidden || errCode(body) != "scope_denied" {
			t.Fatalf("status=%d body=%s", code, raw)
		}
		details := obj(body["error"])["details"]
		gate := obj(details)
		blockedID = str(gate["tool_call_id"])
		if blockedID == "" {
			t.Fatalf("missing tool call id in %s", raw)
		}
		tc := e.expect(http.MethodGet, "/api/tool-calls/"+blockedID, nil, http.StatusOK)
		if str(tc["status"]) != "scope_blocked" || tc["approved"] != false {
			t.Fatalf("blocked tool call = %v", tc)
		}
	})

	t.Run("gate pauses in-scope write for human", func(t *testing.T) {
		// Subscribe directly to the broker: deterministic and covers the same
		// publish path the SSE handler consumes.
		engID := uuid.MustParse(engagementID)
		ch, cancel := testServer.Broker().Subscribe(&engID, nil)
		defer cancel()

		out := e.expect(http.MethodPost, "/api/tasks/"+taskID+"/tool-calls", map[string]any{
			"session_id": sessionID, "tool_name": "http_request",
			"input": map[string]any{"method": "POST", "url": "https://app.example.com/api/users"},
		}, http.StatusAccepted)
		if str(out["decision"]) != "pending" {
			t.Fatalf("gate = %v", out)
		}
		pendingID = str(out["approval_id"])
		if pendingID == "" {
			t.Fatal("missing approval id")
		}
		select {
		case ev := <-ch:
			if ev.Type != "approval.pending" {
				t.Fatalf("event type = %q", ev.Type)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no approval.pending SSE event")
		}

		// SSE endpoint itself: hello frame + token-in-query auth.
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Get(
			e.base + "/api/approvals/stream?access_token=" + e.token)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("stream status = %d", resp.StatusCode)
		}
		br := bufio.NewReader(resp.Body)
		line1, _ := br.ReadString('\n')
		line2, _ := br.ReadString('\n')
		line3, _ := br.ReadString('\n')
		if !strings.Contains(line1, "retry:") || line2 != "\n" || !strings.Contains(line3, "event: hello") {
			t.Fatalf("unexpected SSE preamble: %q %q %q", line1, line2, line3)
		}

		queue := e.expect(http.MethodGet, "/api/approvals?status=pending", nil, http.StatusOK)
		if len(items(queue)) != 1 {
			t.Fatalf("pending approvals = %v", queue)
		}
		decided := e.expect(http.MethodPost, "/api/approvals/"+pendingID+"/decision", map[string]any{
			"decision": "approved", "reason": "in scope, intentional write test",
		}, http.StatusOK)
		if str(decided["decision"]) != "approved" {
			t.Fatalf("decision = %v", decided)
		}
		select {
		case ev := <-ch:
			if ev.Type != "approval.decided" {
				t.Fatalf("event type = %q", ev.Type)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no approval.decided SSE event")
		}
		tc := e.expect(http.MethodGet, "/api/tool-calls/"+strings.TrimSpace(str(decided["tool_call_id"])), nil, http.StatusOK)
		if tc["approved"] != true || str(tc["status"]) != "approved" {
			t.Fatalf("approved tool call = %v", tc)
		}
		e.expect(http.MethodPost, "/api/approvals/"+pendingID+"/decision", map[string]any{
			"decision": "denied",
		}, http.StatusConflict)
	})

	t.Run("gate denies destructive shell", func(t *testing.T) {
		code, body, raw := e.request(http.MethodPost, "/api/tasks/"+taskID+"/tool-calls", map[string]any{
			"session_id": sessionID, "tool_name": "bash",
			"input": map[string]any{"command": "rm -rf /tmp/whatever"},
		})
		if code != http.StatusForbidden || errCode(body) != "rule_denied" {
			t.Fatalf("status=%d body=%s", code, raw)
		}
	})

	t.Run("gate defaults to approval with no target", func(t *testing.T) {
		out := e.expect(http.MethodPost, "/api/tasks/"+taskID+"/tool-calls", map[string]any{
			"session_id": sessionID, "tool_name": "read_file",
			"input": map[string]any{"path": "/etc/hosts"},
		}, http.StatusAccepted)
		if str(out["decision"]) != "pending" {
			t.Fatalf("gate = %v", out)
		}
		scopeObj := obj(out["scope"])
		if scopeObj["applicable"] != false {
			t.Fatalf("scope = %v", scopeObj)
		}
	})

	t.Run("evidence finding and coverage", func(t *testing.T) {
		ev := e.expect(http.MethodPost, "/api/evidence", map[string]any{
			"request":  map[string]any{"method": "GET", "url": "https://app.example.com/api/users", "headers": map[string]any{"Accept": "*/*"}},
			"response": map[string]any{"status": 200, "body": `[{"id":1,"role":"admin"}]`},
			"method":   "GET", "url": "https://app.example.com/api/users",
			"status_code": 200, "source": "tool",
		}, http.StatusCreated)
		evidenceID = idOf(ev)
		if str(ev["sha256"]) == "" {
			t.Fatal("evidence missing sha256")
		}
		var sqlHash string
		if err := testPool.QueryRow(context.Background(), `
			SELECT encode(sha256(convert_to(request::text,'UTF8') || decode('00','hex') || convert_to(response::text,'UTF8')), 'hex')
			FROM evidence WHERE id = $1`, evidenceID).Scan(&sqlHash); err != nil {
			t.Fatalf("verify evidence hash in SQL: %v", err)
		}
		if sqlHash != str(ev["sha256"]) {
			t.Fatalf("evidence hash mismatch: api=%s sql=%s", ev["sha256"], sqlHash)
		}

		node := e.expect(http.MethodPost, "/api/tasks/"+taskID+"/nodes", map[string]any{
			"type": "fact", "content": map[string]any{"claim": "GET /api/users returns all users"},
		}, http.StatusCreated)
		nodeID = idOf(node)
		e.expect(http.MethodPost, "/api/tasks/"+taskID+"/anchors", map[string]any{
			"node_id": nodeID, "asset_id": assetID,
		}, http.StatusCreated)

		f := e.expect(http.MethodPost, "/api/findings", map[string]any{
			"task_id": taskID, "node_id": nodeID,
			"title": "Unauthenticated user listing", "severity": "high",
			"poc":         map[string]any{"curl": "curl -s https://app.example.com/api/users"},
			"evidence_id": evidenceID, "status": "unverified",
		}, http.StatusCreated)
		findingID = idOf(f)

		asset := e.expect(http.MethodGet, "/api/assets/"+assetID, nil, http.StatusOK)
		if asset["tested"] != true || num(asset["findings_count"]) != 1 {
			t.Fatalf("asset coverage = %v", asset)
		}
		cov := e.expect(http.MethodGet, "/api/engagements/"+engagementID+"/coverage", nil, http.StatusOK)
		if num(cov["total"]) != 1 || num(cov["tested"]) != 1 || num(cov["untested"]) != 0 {
			t.Fatalf("coverage = %v", cov)
		}

		detail := e.expect(http.MethodGet, "/api/findings/"+findingID, nil, http.StatusOK)
		if detail["evidence"] == nil {
			t.Fatalf("finding detail missing evidence: %v", detail)
		}
		bulk := e.expect(http.MethodPost, "/api/findings/bulk-status", map[string]any{
			"ids": []string{findingID}, "status": "verified",
		}, http.StatusOK)
		if num(bulk["updated"]) != 1 {
			t.Fatalf("bulk update = %v", bulk)
		}
	})

	t.Run("report markdown", func(t *testing.T) {
		code, body, hdr := e.raw(http.MethodGet, "/api/tasks/"+taskID+"/report.md?download=1")
		if code != http.StatusOK {
			t.Fatalf("report status = %d", code)
		}
		for _, want := range []string{"Hackbot Report", "Unauthenticated user listing", "HIGH", "app.example.com/api/users", "Findings summary"} {
			if !strings.Contains(body, want) {
				t.Errorf("report missing %q", want)
			}
		}
		if !strings.Contains(hdr.Get("Content-Disposition"), "attachment") {
			t.Errorf("Content-Disposition = %q", hdr.Get("Content-Disposition"))
		}
		pdfCode, pdfBody, pdfHdr := e.raw(http.MethodGet, "/api/tasks/"+taskID+"/report.pdf")
		if pdfCode != http.StatusOK || !strings.HasPrefix(pdfBody, "%PDF-1.4") || pdfHdr.Get("Content-Type") != "application/pdf" {
			t.Fatalf("report.pdf = %d %q %q", pdfCode, pdfHdr.Get("Content-Type"), pdfBody[:min(20, len(pdfBody))])
		}
	})

	t.Run("hitl messages", func(t *testing.T) {
		m := e.expect(http.MethodPost, "/api/tasks/"+taskID+"/messages", map[string]any{
			"content": "Focus on the admin API next.",
		}, http.StatusCreated)
		if str(m["role"]) != "human" {
			t.Fatalf("message = %v", m)
		}
		list := e.expect(http.MethodGet, "/api/tasks/"+taskID+"/messages", nil, http.StatusOK)
		if len(items(list)) != 1 {
			t.Fatalf("messages = %v", list)
		}
	})

	t.Run("approval rules crud", func(t *testing.T) {
		r := e.expect(http.MethodPost, "/api/approval-rules", map[string]any{
			"name": "allow-nmap-version-scan", "priority": 5, "match_type": "argv_prefix",
			"pattern": "nmap -sV", "effect": "auto_approve",
		}, http.StatusCreated)
		ruleID := idOf(r)
		e.expect(http.MethodPost, "/api/approval-rules", map[string]any{
			"name": "broken", "match_type": "regex", "pattern": "([", "effect": "auto_approve",
		}, http.StatusBadRequest)
		e.expect(http.MethodPatch, "/api/approval-rules/"+ruleID, map[string]any{"enabled": false}, http.StatusOK)
		e.expect(http.MethodDelete, "/api/approval-rules/"+ruleID, nil, http.StatusNoContent)
		e.expect(http.MethodGet, "/api/approval-rules/"+ruleID, nil, http.StatusNotFound)
	})

	t.Run("graph", func(t *testing.T) {
		g := e.expect(http.MethodGet, "/api/tasks/"+taskID+"/graph", nil, http.StatusOK)
		if len(g["nodes"].([]any)) != 1 || len(g["anchors"].([]any)) != 1 {
			t.Fatalf("graph = %v", g)
		}
		e.expect(http.MethodPost, "/api/tasks/"+taskID+"/edges", map[string]any{
			"from_node_id": nodeID, "to_node_id": nodeID, "kind": "spawns",
		}, http.StatusBadRequest)
	})

	t.Run("delete engagement requires confirmation", func(t *testing.T) {
		e.expect(http.MethodDelete, "/api/engagements/"+engagementID, nil, http.StatusBadRequest)
	})
}

func TestMigrationsIdempotent(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	res, err := database.Migrate(context.Background(), testPool, db.Migrations(), logger)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Applied) != 0 {
		t.Fatalf("re-applied migrations: %v", res.Applied)
	}
	if len(res.Skipped) < 4 {
		t.Fatalf("expected >=4 skipped, got %v", res.Skipped)
	}
}

func TestLinkLocalProviderBlocked(t *testing.T) {
	e := newEnv(t)
	p := e.expect(http.MethodPost, "/api/llm-profiles", map[string]any{
		"name": "metadata-probe", "format": "openai-compatible",
		"base_url": "http://169.254.169.254/latest", "model": "x",
	}, http.StatusCreated)
	id := idOf(p)
	code, body, raw := e.request(http.MethodPost, "/api/llm-profiles/"+id+"/fetch-models", nil)
	if code != http.StatusBadRequest || errCode(body) != "validation_error" {
		t.Fatalf("status=%d body=%s", code, raw)
	}
	e.expect(http.MethodDelete, "/api/llm-profiles/"+id, nil, http.StatusNoContent)
}

func TestApprovalExpiry(t *testing.T) {
	ctx := context.Background()
	engID, taskID, sessID, callID, apprID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	futureCallID, futureApprID := uuid.New(), uuid.New()

	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO engagements (id, name, scope_rules) VALUES ($1,'expiry-test','{"allowed_domains":["example.com"]}')`, []any{engID}},
		{`INSERT INTO tasks (id, engagement_id, goal, status) VALUES ($1,$2,'expiry test','running')`, []any{taskID, engID}},
		{`INSERT INTO sessions (id, task_id, agent_role, status) VALUES ($1,$2,'worker','running')`, []any{sessID, taskID}},
		{`INSERT INTO tool_calls (id, session_id, tool_name, input, status) VALUES ($1,$2,'bash','{}','pending_approval')`, []any{callID, sessID}},
		{`INSERT INTO tool_calls (id, session_id, tool_name, input, status) VALUES ($1,$2,'bash','{}','pending_approval')`, []any{futureCallID, sessID}},
		{`INSERT INTO approvals (id, tool_call_id, decision, expires_at) VALUES ($1,$2,'pending', now() - interval '1 minute')`, []any{apprID, callID}},
		{`INSERT INTO approvals (id, tool_call_id, decision, expires_at) VALUES ($1,$2,'pending', now() + interval '1 hour')`, []any{futureApprID, futureCallID}},
	} {
		if _, err := testPool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("fixture: %v", err)
		}
	}
	expired, err := testServer.Store().ExpireApprovals(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range expired {
		if e.ID == apprID {
			found = true
		}
		if e.ID == futureApprID {
			t.Fatal("future approval was expired")
		}
	}
	if !found {
		t.Fatalf("expired approval not returned: %+v", expired)
	}
	var status, decision string
	if err := testPool.QueryRow(ctx, `SELECT status FROM tool_calls WHERE id=$1`, callID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := testPool.QueryRow(ctx, `SELECT decision FROM approvals WHERE id=$1`, apprID).Scan(&decision); err != nil {
		t.Fatal(err)
	}
	if status != "denied" || decision != "expired" {
		t.Fatalf("status=%q decision=%q", status, decision)
	}
	var futureDecision string
	if err := testPool.QueryRow(ctx, `SELECT decision FROM approvals WHERE id=$1`, futureApprID).Scan(&futureDecision); err != nil {
		t.Fatal(err)
	}
	if futureDecision != "pending" {
		t.Fatalf("future decision = %q", futureDecision)
	}
}

func TestSeedDemoSQL(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "scripts", "seed_demo.sql"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, err := testPool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Conn().PgConn().Exec(ctx, string(raw)).ReadAll(); err != nil {
		t.Fatalf("seed SQL: %v", err)
	}
	var eng, assets, nodes, findings, rules, evidence, approvals int
	if err := testPool.QueryRow(ctx, `
		SELECT
		 (SELECT count(*) FROM engagements WHERE name='DEMO - Northwind Portal'),
		 (SELECT count(*) FROM assets a JOIN engagements e ON e.id=a.engagement_id WHERE e.name='DEMO - Northwind Portal'),
		 (SELECT count(*) FROM exploration_nodes n JOIN tasks t ON t.id=n.task_id JOIN engagements e ON e.id=t.engagement_id WHERE e.name='DEMO - Northwind Portal'),
		 (SELECT count(*) FROM findings f JOIN tasks t ON t.id=f.task_id JOIN engagements e ON e.id=t.engagement_id WHERE e.name='DEMO - Northwind Portal'),
		 (SELECT count(*) FROM approval_rules r JOIN engagements e ON e.id=r.engagement_id WHERE e.name='DEMO - Northwind Portal'),
		 (SELECT count(*) FROM evidence ev JOIN tasks t ON t.id=ev.task_id JOIN engagements e ON e.id=t.engagement_id WHERE e.name='DEMO - Northwind Portal'),
		 (SELECT count(*) FROM approvals ap JOIN tool_calls tc ON tc.id=ap.tool_call_id JOIN sessions s ON s.id=tc.session_id JOIN tasks t ON t.id=s.task_id JOIN engagements e ON e.id=t.engagement_id WHERE e.name='DEMO - Northwind Portal')`).
		Scan(&eng, &assets, &nodes, &findings, &rules, &evidence, &approvals); err != nil {
		t.Fatal(err)
	}
	if eng != 1 || assets != 5 || nodes != 9 || findings != 3 || rules != 3 || evidence != 3 || approvals != 3 {
		t.Fatalf("demo counts eng=%d assets=%d nodes=%d findings=%d rules=%d evidence=%d approvals=%d",
			eng, assets, nodes, findings, rules, evidence, approvals)
	}
}
