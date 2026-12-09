package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestPrincipalStaticHeadersEncryptedAtRest(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8c-static")
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{
		"name": "static-user", "auth_method": "form", "headers": map[string]string{"Authorization": "Bearer SECRET", "X-Tenant": "acme"}, "token_storage_key": "access_token",
	}, http.StatusCreated)
	if str(p["token_storage_key"]) != "access_token" {
		t.Fatalf("token key: %#v", p)
	}
	names := p["header_names"].([]any)
	if len(names) != 2 {
		t.Fatalf("names=%v", names)
	}
	_, _, _ = e.raw(http.MethodGet, "/api/principals/"+str(p["id"]))
	id, _ := uuid.Parse(str(p["id"]))
	stored, err := testServer.Store().GetPrincipal(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.StaticHeadersEncrypted) == 0 {
		t.Fatal("encrypted headers empty")
	}
	if strings.Contains(string(stored.StaticHeadersEncrypted), "SECRET") || strings.Contains(string(stored.StaticHeadersEncrypted), "acme") {
		t.Fatal("plaintext headers at rest")
	}
}

func TestPrincipalTokenStorageKeyPatchPreserved(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8c-token")
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{"name": "token-user", "headers": map[string]string{"X-Tenant": "acme"}, "token_storage_key": "access_token"}, http.StatusCreated)
	u := e.expect(http.MethodPatch, "/api/principals/"+str(p["id"]), map[string]any{"name": "renamed"}, http.StatusOK)
	if str(u["token_storage_key"]) != "access_token" {
		t.Fatalf("token key lost: %#v", u)
	}
	u2 := e.expect(http.MethodPatch, "/api/principals/"+str(p["id"]), map[string]any{"token_storage_key": "new_token"}, http.StatusOK)
	if str(u2["token_storage_key"]) != "new_token" {
		t.Fatalf("token key not updated: %#v", u2)
	}
	names := u2["header_names"].([]any)
	if len(names) != 1 {
		t.Fatalf("header names lost: %#v", u2)
	}
}

func TestPrincipalSessionRedaction(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8c-redact")
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{"name": "redact-user", "headers": map[string]string{"Authorization": "Bearer SECRET"}, "token_storage_key": "access_token"}, http.StatusCreated)
	state := map[string]any{"cookies": []any{map[string]any{"name": "sid", "value": "SECRET"}}, "headers": map[string]any{"Authorization": "Bearer X"}, "storage": map[string]any{"origins": []any{map[string]any{"origin": "https://app", "localStorage": []any{map[string]any{"name": "access_token", "value": "T"}}}}}}
	e.expect(http.MethodPost, "/api/principals/"+str(p["id"])+"/session", map[string]any{"state": state, "expires_at": "2030-01-01T00:00:00Z"}, http.StatusCreated)
	dfir := newEnvAs(t, "dfir-redact", "dfir-pass", "dfir")
	out := dfir.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/session", nil, http.StatusOK)
	if out["state"] != nil {
		t.Fatalf("dfir got state: %#v", out)
	}
	raw := string(mustJSON(t, out))
	if strings.Contains(raw, "SECRET") || strings.Contains(raw, "Bearer X") || strings.Contains(raw, "\"T\"") {
		t.Fatalf("dfir leaked values: %s", raw)
	}
	admin := e.expect(http.MethodGet, "/api/principals/"+str(p["id"])+"/session", nil, http.StatusOK)
	if admin["state"] == nil || admin["static_headers"] == nil {
		t.Fatalf("admin missing state/static: %#v", admin)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPrincipalStaticHeadersRedacted(t *testing.T) {
	e := newEnv(t)
	eng := makeEngagement(t, e, "phase8c-redact-headers")
	p := e.expect(http.MethodPost, "/api/engagements/"+eng+"/principals", map[string]any{"name": "headers-user", "headers": map[string]string{"Authorization": "Bearer SECRET", "X-Tenant": "acme"}, "token_storage_key": "access_token"}, http.StatusCreated)
	dfir := newEnvAs(t, "dfir-headers", "dfir-pass", "dfir")
	raw := string(mustJSON(t, dfir.expect(http.MethodGet, "/api/principals/"+str(p["id"]), nil, http.StatusOK)))
	if strings.Contains(raw, "SECRET") || strings.Contains(raw, "acme") || strings.Contains(raw, "static_headers_encrypted") {
		t.Fatalf("dfir principal leaked: %s", raw)
	}
	listRaw := string(mustJSON(t, dfir.expect(http.MethodGet, "/api/engagements/"+eng+"/principals", nil, http.StatusOK)))
	if strings.Contains(listRaw, "SECRET") || strings.Contains(listRaw, "acme") {
		t.Fatalf("dfir list leaked: %s", listRaw)
	}
}
