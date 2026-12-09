package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestPrincipalCredentialsEncryptedAndRedacted(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e-creds")
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{"name": "cred-user", "username": "alice@example.com", "password": "SuperSecret!", "totp_secret": "JBSWY3DPEHPK3PXP", "login_url": "https://example.com/login", "login_strategy": "browser"}, http.StatusCreated)
	if p["has_username"] != true || p["has_password"] != true || p["has_totp"] != true {
		t.Fatalf("flags: %#v", p)
	}
	raw := string(mustJSON(t, p))
	if strings.Contains(raw, "SuperSecret") || strings.Contains(raw, "alice@example.com") || strings.Contains(raw, "JBSWY3DPEHPK3PXP") {
		t.Fatalf("secret leaked: %s", raw)
	}
	stored, err := testServer.Store().GetPrincipal(context.Background(), uuid.MustParse(str(p["id"])))
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.PasswordEncrypted) == 0 || strings.Contains(string(stored.PasswordEncrypted), "SuperSecret") {
		t.Fatal("password not encrypted at rest")
	}
}
func TestPrincipalCredentialPatchSemantics(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e-patch")
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{"name": "patch-user", "username": "u", "password": "p"}, http.StatusCreated)
	u := e.expect(http.MethodPatch, "/api/principals/"+str(p["id"]), map[string]any{"name": "renamed"}, http.StatusOK)
	if u["has_username"] != true || u["has_password"] != true {
		t.Fatalf("nil changed credentials: %#v", u)
	}
	c := e.expect(http.MethodPatch, "/api/principals/"+str(p["id"]), map[string]any{"password": ""}, http.StatusOK)
	if c["has_password"] != false || c["has_username"] != true {
		t.Fatalf("clear semantics: %#v", c)
	}
	s := e.expect(http.MethodPatch, "/api/principals/"+str(p["id"]), map[string]any{"password": "new"}, http.StatusOK)
	if s["has_password"] != true {
		t.Fatalf("set semantics: %#v", s)
	}
}
func TestPrincipalCredentialValidation(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e-validation")
	e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{"name": "bad", "login_strategy": "nope"}, http.StatusBadRequest)
	e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{"name": "bad2", "login_strategy": "http_form", "login_url": "ftp://x"}, http.StatusBadRequest)
}
func TestPrincipalCredentialRBAC(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e-rbac")
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{"name": "rbac-user", "username": "u", "password": "p"}, http.StatusCreated)
	dfir := newEnvAs(t, "dfir-cred", "dfir-pass", "dfir")
	got := dfir.expect(http.MethodGet, "/api/principals/"+str(p["id"]), nil, http.StatusOK)
	if got["has_password"] != true || strings.Contains(string(mustJSON(t, got)), "\"p\"") {
		t.Fatalf("dfir redaction: %#v", got)
	}
	dfir.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{"name": "nope"}, http.StatusForbidden)
}

func TestPrincipalLoginMacroRedactedForDFIR(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e-macro-redact")
	secret := "LITERAL-SECRET-VALUE"
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{
		"name": "macro-redact",
		"login_macro": []any{
			map[string]any{"action": "fill", "selector": "#username", "value": secret},
			map[string]any{"action": "click", "selector": "#submit"},
		},
	}, http.StatusCreated)
	id := str(p["id"])

	admin := e.expect(http.MethodGet, "/api/principals/"+id, nil, http.StatusOK)
	if num(admin["login_macro_steps"]) != 2 {
		t.Fatalf("admin steps: %#v", admin)
	}
	if raw := string(mustJSON(t, admin)); !strings.Contains(raw, secret) {
		t.Fatalf("admin should see the full macro: %s", raw)
	}

	dfir := newEnvAs(t, "dfir-macro", "dfir-pass", "dfir")
	got := dfir.expect(http.MethodGet, "/api/principals/"+id, nil, http.StatusOK)
	if num(got["login_macro_steps"]) != 2 {
		t.Fatalf("dfir steps: %#v", got)
	}
	if raw := string(mustJSON(t, got)); strings.Contains(raw, secret) {
		t.Fatalf("dfir saw a literal macro value: %s", raw)
	}
	if steps, ok := got["login_macro"].([]any); !ok || len(steps) != 0 {
		t.Fatalf("dfir macro should be empty: %#v", got["login_macro"])
	}

	list := dfir.expect(http.MethodGet, "/api/engagements/"+eng+"/principals", nil, http.StatusOK)
	if raw := string(mustJSON(t, list)); strings.Contains(raw, secret) {
		t.Fatalf("dfir list saw a literal macro value: %s", raw)
	}
}

func TestPrincipalStaticHeadersClear(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8e-header-clear")
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{
		"name": "header-clear", "headers": map[string]string{"Authorization": "Bearer TOKEN"},
	}, http.StatusCreated)
	if names, _ := p["header_names"].([]any); len(names) != 1 {
		t.Fatalf("header names: %#v", p["header_names"])
	}
	got := e.expect(http.MethodPatch, "/api/principals/"+str(p["id"]), map[string]any{"clear_headers": true}, http.StatusOK)
	if names, _ := got["header_names"].([]any); len(names) != 0 {
		t.Fatalf("headers not cleared: %#v", got["header_names"])
	}
}
