package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type profileCreateRequest struct {
	Name         string          `json:"name"`
	Format       string          `json:"format"`
	BaseURL      string          `json:"base_url"`
	Model        string          `json:"model"`
	APIKey       string          `json:"api_key"`
	ExtraHeaders json.RawMessage `json:"extra_headers"`
	Enabled      *bool           `json:"enabled"`
}

type profileUpdateRequest struct {
	Name         *string          `json:"name"`
	Format       *string          `json:"format"`
	BaseURL      *string          `json:"base_url"`
	Model        *string          `json:"model"`
	APIKey       *string          `json:"api_key"`
	ExtraHeaders *json.RawMessage `json:"extra_headers"`
	Enabled      *bool            `json:"enabled"`
}

func validateProfileBaseURL(format, raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if format == "native" {
		if raw != "" {
			return "", errBadValue("native profiles must not set base_url (opencode owns provider auth)")
		}
		return "", nil
	}
	if raw == "" {
		switch format {
		case "anthropic":
			return "https://api.anthropic.com/v1", nil
		case "openai":
			return "https://api.openai.com/v1", nil
		default:
			return "", errBadValue("base_url is required for openai-compatible profiles")
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errBadValue("base_url is not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errBadValue("base_url must use http or https")
	}
	if u.Host == "" {
		return "", errBadValue("base_url must include a host")
	}
	if u.User != nil {
		return "", errBadValue("base_url must not contain credentials")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func validHeaderName(s string) bool {
	if s == "" {
		return false
	}
	for _, ch := range s {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9':
		case strings.ContainsRune("!#$%&'*+-.^_`|~", ch):
		default:
			return false
		}
	}
	return true
}

func validateExtraHeaders(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage("{}"), nil
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, errBadValue("extra_headers must be an object of string values")
	}
	for k, v := range m {
		if !validHeaderName(k) {
			return nil, errBadValue("invalid header name: " + k)
		}
		if strings.ContainsAny(v, "\r\n") {
			return nil, errBadValue("header value must not contain newlines: " + k)
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func apiKeyLast4(key string) string {
	if utf8.RuneCountInString(key) <= 4 {
		return key
	}
	r := []rune(key)
	return string(r[len(r)-4:])
}

func (s *Server) createProfile(w http.ResponseWriter, r *http.Request) {
	var req profileCreateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Model = strings.TrimSpace(req.Model)
	if req.Name == "" || len(req.Name) > 120 {
		writeValidation(w, "name is required (1-120 chars)")
		return
	}
	if !model.Contains(model.ProfileFormats, req.Format) {
		writeValidation(w, "format must be one of: "+strings.Join(model.ProfileFormats, ", "))
		return
	}
	if req.Model == "" || len(req.Model) > 200 {
		writeValidation(w, "model is required (1-200 chars)")
		return
	}
	baseURL, err := validateProfileBaseURL(req.Format, req.BaseURL)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	headers, err := validateExtraHeaders(req.ExtraHeaders)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	var encrypted []byte
	last4 := ""
	if req.APIKey != "" {
		encrypted, err = s.cipher.Encrypt(req.APIKey)
		if err != nil {
			s.log.Error("encrypt api key", "err", err)
			writeErr(w, http.StatusInternalServerError, "internal_error", "could not store api key", nil)
			return
		}
		last4 = apiKeyLast4(req.APIKey)
	}
	p, err := s.store.CreateProfile(r.Context(), model.LLMProfile{
		Name: req.Name, Format: req.Format, BaseURL: baseURL, Model: req.Model,
		APIKeyLast4: last4, ExtraHeaders: headers, Enabled: enabled,
	}, encrypted)
	if err != nil {
		s.storeErr(w, err, "llm profile")
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) listProfiles(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListProfiles(r.Context())
	if err != nil {
		s.storeErr(w, err, "llm profiles")
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Total: int64(len(items)), Limit: len(items), Offset: 0})
}

func (s *Server) getProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	p, err := s.store.GetProfile(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "llm profile")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) updateProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req profileUpdateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	current, err := s.store.GetProfile(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "llm profile")
		return
	}
	if req.Name != nil {
		n := strings.TrimSpace(*req.Name)
		if n == "" || len(n) > 120 {
			writeValidation(w, "name must be 1-120 chars")
			return
		}
		req.Name = &n
	}
	effectiveFormat := current.Format
	if req.Format != nil {
		if !model.Contains(model.ProfileFormats, *req.Format) {
			writeValidation(w, "format must be one of: "+strings.Join(model.ProfileFormats, ", "))
			return
		}
		effectiveFormat = *req.Format
	}
	if req.Model != nil {
		m := strings.TrimSpace(*req.Model)
		if m == "" || len(m) > 200 {
			writeValidation(w, "model must be 1-200 chars")
			return
		}
		req.Model = &m
	}
	var baseURLPtr *string
	if req.BaseURL != nil || req.Format != nil {
		currentURL := current.BaseURL
		if req.BaseURL != nil {
			currentURL = *req.BaseURL
		}
		normalized, err := validateProfileBaseURL(effectiveFormat, currentURL)
		if err != nil {
			writeValidation(w, err.Error())
			return
		}
		baseURLPtr = &normalized
	}
	update := store.ProfileUpdate{
		Name: req.Name, Format: req.Format, BaseURL: baseURLPtr, Model: req.Model, Enabled: req.Enabled,
	}
	if req.ExtraHeaders != nil {
		headers, err := validateExtraHeaders(*req.ExtraHeaders)
		if err != nil {
			writeValidation(w, err.Error())
			return
		}
		update.ExtraHeaders = &headers
	}
	if req.APIKey != nil {
		if *req.APIKey == "" {
			update.ClearAPIKey = true
			update.APIKeyLast4 = strPtr("")
		} else {
			enc, err := s.cipher.Encrypt(*req.APIKey)
			if err != nil {
				s.log.Error("encrypt api key", "err", err)
				writeErr(w, http.StatusInternalServerError, "internal_error", "could not store api key", nil)
				return
			}
			update.APIKeyEncrypted = enc
			update.APIKeyLast4 = strPtr(apiKeyLast4(*req.APIKey))
		}
	}
	p, err := s.store.UpdateProfile(r.Context(), id, update)
	if err != nil {
		s.storeErr(w, err, "llm profile")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) deleteProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.store.DeleteProfile(r.Context(), id); err != nil {
		s.storeErr(w, err, "llm profile")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// safeProviderURL blocks link-local/metadata endpoints while still allowing
// localhost and private relays (an explicit requirement for this platform).
func safeProviderURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errBadValue("invalid provider URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errBadValue("provider URL must use http or https")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return nil, errBadValue("provider URL has no host")
	}
	if host == "metadata.google.internal" || host == "metadata" {
		return nil, errBadValue("provider host is blocked")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
			return nil, errBadValue("provider address is blocked")
		}
	}
	return u, nil
}

func (s *Server) fetchProfileModels(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	p, err := s.store.GetProfile(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "llm profile")
		return
	}
	enc, format, baseURL, modelName, err := s.store.GetProfileSecret(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "llm profile")
		return
	}
	apiKey := ""
	if len(enc) > 0 {
		apiKey, err = s.cipher.Decrypt(enc)
		if err != nil {
			s.log.Error("decrypt api key", "profile", id, "err", err)
			writeErr(w, http.StatusInternalServerError, "key_decrypt_failed", "stored API key cannot be decrypted (was HACKBOT_ENCRYPTION_KEY changed?)", nil)
			return
		}
	}
	endpoint := strings.TrimRight(baseURL, "/") + "/models"
	if format == "native" {
		writeValidation(w, "native profiles use opencode's configured provider; there is no base_url to fetch models from")
		return
	}
	u, err := safeProviderURL(endpoint)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_url", err.Error(), nil)
		return
	}
	req.Header.Set("Accept", "application/json")
	if raw := p.ExtraHeaders; len(raw) > 0 {
		var headers map[string]string
		if json.Unmarshal(raw, &headers) == nil {
			for k, v := range headers {
				req.Header.Set(k, v)
			}
		}
	}
	if apiKey != "" {
		if format == "anthropic" {
			req.Header.Set("x-api-key", apiKey)
			if req.Header.Get("anthropic-version") == "" {
				req.Header.Set("anthropic-version", "2023-06-01")
			}
		} else {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
	}
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			_, err := safeProviderURL(req.URL.String())
			return err
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "provider_unreachable", "could not reach provider: "+err.Error(), nil)
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		writeErr(w, http.StatusBadGateway, "provider_read_error", err.Error(), nil)
		return
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 512 {
			snippet = snippet[:512]
		}
		writeErr(w, http.StatusBadGateway, "provider_error",
			"provider returned an error", map[string]any{"status": resp.StatusCode, "body": snippet})
		return
	}
	ids := extractModelIDs(body)
	writeJSON(w, http.StatusOK, map[string]any{
		"profile_id": id, "models": ids, "count": len(ids),
		"endpoint": u.String(), "default_model": modelName,
	})
}

func extractModelIDs(body []byte) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	collectArray := func(raw json.RawMessage) {
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return
		}
		for _, it := range items {
			var s string
			if json.Unmarshal(it, &s) == nil {
				add(s)
				continue
			}
			var obj map[string]any
			if json.Unmarshal(it, &obj) != nil {
				continue
			}
			for _, key := range []string{"id", "name", "model"} {
				if v, ok := obj[key].(string); ok {
					add(v)
					break
				}
			}
		}
	}
	var root map[string]json.RawMessage
	if json.Unmarshal(body, &root) == nil {
		for _, key := range []string{"data", "models"} {
			if raw, ok := root[key]; ok {
				collectArray(raw)
			}
		}
	} else {
		var arr []json.RawMessage
		if json.Unmarshal(body, &arr) == nil {
			collectArray(body)
		}
	}
	sort.Strings(out)
	return out
}

// testProfile fires a minimal provider completion so operators see auth/URL
// failures instead of silent misconfiguration. Native profiles are tested by
// opencode itself and are rejected here with an explanation.
func (s *Server) testProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	p, err := s.store.GetProfile(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "llm profile")
		return
	}
	enc, format, baseURL, modelName, err := s.store.GetProfileSecret(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "llm profile")
		return
	}
	if format == "native" {
		writeErr(w, http.StatusBadRequest, "native_profile_test_unsupported",
			"native profiles use opencode's own provider auth; test them with a task/session, not this endpoint", nil)
		return
	}
	apiKey := ""
	if len(enc) > 0 {
		apiKey, err = s.cipher.Decrypt(enc)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "key_decrypt_failed", "stored API key cannot be decrypted", nil)
			return
		}
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		writeValidation(w, "profile has no base_url")
		return
	}
	endpoint := baseURL + "/chat/completions"
	if format == "anthropic" {
		endpoint = baseURL + "/messages"
	}
	u, err := safeProviderURL(endpoint)
	if err != nil {
		writeValidation(w, err.Error())
		return
	}
	body := map[string]any{
		"model": modelName, "max_tokens": 8,
		"messages": []map[string]string{{"role": "user", "content": "Reply with OK."}},
	}
	if format == "anthropic" {
		body = map[string]any{
			"model": modelName, "max_tokens": 8,
			"messages": []map[string]string{{"role": "user", "content": "Reply with OK."}},
		}
	}
	payload, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_url", err.Error(), nil)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if raw := p.ExtraHeaders; len(raw) > 0 {
		var headers map[string]string
		if json.Unmarshal(raw, &headers) == nil {
			for k, v := range headers {
				req.Header.Set(k, v)
			}
		}
	}
	if apiKey != "" {
		if format == "anthropic" {
			req.Header.Set("x-api-key", apiKey)
			if req.Header.Get("anthropic-version") == "" {
				req.Header.Set("anthropic-version", "2023-06-01")
			}
		} else {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
	}
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			_, err := safeProviderURL(req.URL.String())
			return err
		},
	}
	start := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": false, "status": 0, "latency_ms": latency, "model": modelName,
			"endpoint": u.String(), "error": err.Error(),
		})
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	snippet := strings.TrimSpace(string(raw))
	if len(snippet) > 800 {
		snippet = snippet[:800]
	}
	okResp := resp.StatusCode >= 200 && resp.StatusCode <= 299
	out := map[string]any{
		"ok": okResp, "status": resp.StatusCode, "latency_ms": latency,
		"model": modelName, "endpoint": u.String(), "response": snippet,
	}
	if !okResp {
		out["error"] = "provider returned HTTP " + fmt.Sprint(resp.StatusCode)
	}
	writeJSON(w, http.StatusOK, out)
}
