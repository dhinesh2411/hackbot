// Package principals implements server-side login for stored principals.
//
// This is the only package allowed to decrypt principal credentials. It never
// logs or returns plaintext credentials; session state is encrypted at rest by
// the store and only the API's redacted session metadata is returned.
package principals

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/cryptoutil"
	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/scope"
	"github.com/dhinesh2411/hackbot/internal/store"
)

// Service performs scope-checked principal logins.
type Service struct {
	Store        *store.Store
	Cipher       *cryptoutil.Cipher
	BrowserURL   string
	BrowserToken string
	// APIURL and APIToken are passed to the browser bridge so its network
	// route can call the engagement scope callback. They are never sent to
	// the model or returned by the login API.
	APIURL       string
	APIToken     string
	APITokenFunc func() (string, error)
	HTTP         *http.Client
}

// LoginOptions controls optional verification. The zero value is the safe
// default: Basic auth stores the header without making a network request.
type LoginOptions struct {
	VerifyLogin bool
}

var (
	// ErrStrategyNotImplemented is returned for strategies that are explicitly
	// outside this slice. Callers must never treat it as a successful login.
	ErrStrategyNotImplemented = errors.New("login strategy not implemented")
	// ErrScopeDenied is returned when login_url is outside the engagement scope.
	ErrScopeDenied = errors.New("login_url is outside the engagement scope")
	// ErrRateLimited is returned after too many login attempts in the window.
	ErrRateLimited = errors.New("login rate limit exceeded")
	// ErrBlockedByUpstream is returned when the login endpoint itself refuses
	// the attempt (HTTP 423/429 or a lockout response).
	ErrBlockedByUpstream = errors.New("login blocked by upstream")
	// ErrCredentialsUnavailable is returned when the vault has no usable
	// username/password for the strategy.
	ErrCredentialsUnavailable = errors.New("principal credentials are not configured")
	// ErrLoginNoSession means a form login returned a page but established no
	// cookie and did not match success_url_contains.
	ErrLoginNoSession = errors.New("form login did not establish a session")
	// ErrUnresolvedPlaceholder rejects macro placeholders other than the
	// supported username/password substitutions.
	ErrUnresolvedPlaceholder = errors.New("login macro contains an unresolved placeholder")
	// ErrBrowserUnavailable means no browser bridge is configured.
	ErrBrowserUnavailable = errors.New("browser bridge is not configured")
	// ErrBrowserLoginFailed covers bridge-reported login failures. It never
	// carries the bridge's error text, which could include page details.
	ErrBrowserLoginFailed = errors.New("browser login failed")
	// ErrTOTPNotConfigured means the macro requires TOTP but no usable secret
	// is stored. No code is fabricated and the bridge is not called.
	ErrTOTPNotConfigured = errors.New("totp secret is not configured")
	// ErrLoginURLRequired means the selected strategy needs a login URL.
	ErrLoginURLRequired = errors.New("login_url is required for this strategy")
)

const maxResponseBytes = 2 << 20

// Login performs a login with default options.
func (s *Service) Login(ctx context.Context, principalID, taskID, sessionID uuid.UUID) (*model.PrincipalSession, error) {
	return s.LoginWithOptions(ctx, principalID, taskID, sessionID, LoginOptions{})
}

// LoginWithOptions loads the principal and engagement, validates login_url
// against the engagement scope, performs the configured strategy, stores the
// encrypted session state, and records a login event. It returns only session
// metadata.
func (s *Service) LoginWithOptions(ctx context.Context, principalID, taskID, sessionID uuid.UUID, opts LoginOptions) (*model.PrincipalSession, error) {
	_ = sessionID // reserved for browser/event correlation; not used by these strategies
	if s == nil || s.Store == nil || s.Cipher == nil {
		return nil, errors.New("principals: service is not configured")
	}
	p, err := s.Store.GetPrincipal(ctx, principalID)
	if err != nil {
		return nil, err
	}
	eng, err := s.Store.GetEngagement(ctx, p.EngagementID)
	if err != nil {
		return nil, err
	}

	// Rate limit before touching credentials or the network. The blocked event
	// is itself an attempt record and keeps the counter monotonic.
	n, err := s.Store.CountRecentLoginEvents(ctx, principalID)
	if err != nil {
		return nil, err
	}
	if n >= 3 {
		_ = s.Store.InsertLoginEvent(ctx, principalID, optionalUUID(taskID), p.LoginStrategy, "blocked", "rate limit")
		return nil, ErrRateLimited
	}

	event := func(result, reason string) {
		_ = s.Store.InsertLoginEvent(ctx, principalID, optionalUUID(taskID), p.LoginStrategy, result, reason)
	}
	recordFailure := func(err error) {
		result, reason := "failed", loginFailureReason(err)
		if errors.Is(err, ErrBlockedByUpstream) {
			result, reason = "blocked", "upstream blocked"
		}
		event(result, reason)
	}

	strategy := strings.ToLower(strings.TrimSpace(p.LoginStrategy))
	switch strategy {
	case "http_json", "basic", "http_form", "browser", "bearer", "cookie":
		// implemented below
	default:
		event("failed", "strategy not implemented")
		return nil, fmt.Errorf("%w: %s", ErrStrategyNotImplemented, strategy)
	}

	engine, err := scope.Compile(eng.ScopeRules)
	if err != nil {
		event("failed", "scope could not be compiled")
		return nil, fmt.Errorf("login scope: %w", err)
	}
	requiresURL := strategy == "browser" || strategy == "http_form" || strategy == "http_json"
	if requiresURL && strings.TrimSpace(p.LoginURL) == "" {
		event("failed", "login_url is not configured")
		return nil, ErrLoginURLRequired
	}
	if strings.TrimSpace(p.LoginURL) != "" {
		target, err := scope.Parse(p.LoginURL)
		if err != nil {
			event("failed", "login_url is invalid")
			return nil, fmt.Errorf("login_url is invalid: %w", err)
		}
		if verdict := engine.Evaluate(target); !verdict.Allowed {
			event("failed", "scope denied")
			return nil, fmt.Errorf("%w: %s", ErrScopeDenied, verdict.Reason)
		}
	}

	var username, password string
	needsCredentials := false
	switch strategy {
	case "http_json", "http_form", "basic":
		needsCredentials = true
	case "browser":
		needsCredentials = macroUsesCredentialPlaceholders(p.LoginMacro)
	}
	if needsCredentials {
		username, err = s.decrypt(p.UsernameEncrypted)
		if err != nil {
			event("failed", "username could not be decrypted")
			return nil, errors.New("principal username could not be decrypted")
		}
		password, err = s.decrypt(p.PasswordEncrypted)
		if err != nil {
			event("failed", "password could not be decrypted")
			return nil, errors.New("principal password could not be decrypted")
		}
		if username == "" || password == "" {
			event("failed", "credentials not configured")
			return nil, ErrCredentialsUnavailable
		}
	}

	var totpCode string
	if strategy == "browser" && macroNeedsTOTP(p.LoginMacro) {
		secret, derr := s.decrypt(p.TOTPSecretEncrypted)
		if derr != nil || strings.TrimSpace(secret) == "" {
			event("failed", "totp not configured")
			return nil, ErrTOTPNotConfigured
		}
		code, gerr := GenerateTOTP(secret, time.Now())
		if gerr != nil {
			event("failed", "totp not configured")
			return nil, ErrTOTPNotConfigured
		}
		totpCode = code
	}

	client := s.httpClient(engine)
	headers := map[string]string{}
	var cookies []sessionCookie
	var cookieExpires *time.Time
	var browserState json.RawMessage
	switch strategy {
	case "http_json":
		token, jsonCookies, jsonExpiry, err := s.loginHTTPJSON(ctx, engine, p, username, password)
		if err != nil {
			recordFailure(err)
			return nil, err
		}
		headers["Authorization"] = "Bearer " + token
		cookies, cookieExpires = jsonCookies, jsonExpiry
	case "basic":
		// Default Basic login is offline: the scope gate above is the only
		// requirement. Verification is opt-in and never silently implied.
		if opts.VerifyLogin {
			if strings.TrimSpace(p.LoginURL) == "" {
				recordFailure(ErrLoginURLRequired)
				return nil, ErrLoginURLRequired
			}
			if err := s.verifyBasic(ctx, client, p, username, password); err != nil {
				recordFailure(err)
				return nil, err
			}
		}
		headers["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
	case "http_form":
		formCookies, formExpiry, err := s.loginHTTPForm(ctx, engine, p, username, password)
		if err != nil {
			recordFailure(err)
			return nil, err
		}
		cookies, cookieExpires = formCookies, formExpiry
	case "bearer":
		auth, err := s.bearerHeader(p, password)
		if err != nil {
			recordFailure(err)
			return nil, err
		}
		headers["Authorization"] = auth
	case "cookie":
		cookie, err := s.cookieHeader(p)
		if err != nil {
			recordFailure(err)
			return nil, err
		}
		headers["Cookie"] = cookie
	case "browser":
		browserState, cookieExpires, err = s.loginBrowser(ctx, engine, p, username, password, totpCode, taskID, sessionID)
		if err != nil {
			recordFailure(err)
			return nil, err
		}
	}

	var stateRaw []byte
	if len(browserState) > 0 {
		stateRaw = []byte(browserState)
	} else {
		if cookies == nil {
			cookies = []sessionCookie{}
		}
		stateRaw, err = json.Marshal(map[string]any{
			"headers": headers,
			"cookies": cookies,
		})
		if err != nil {
			event("failed", "session state could not be encoded")
			return nil, errors.New("session state could not be encoded")
		}
	}
	enc, err := s.Cipher.Encrypt(string(stateRaw))
	if err != nil {
		event("failed", "session state could not be encrypted")
		return nil, errors.New("session state could not be encrypted")
	}
	ttl := p.SessionTTLSeconds
	if ttl <= 0 {
		ttl = 3600
	}
	expires := time.Now().Add(time.Duration(ttl) * time.Second)
	if cookieExpires != nil {
		expires = *cookieExpires
	}
	loginCount := 1
	if prev, _, e := s.Store.LatestPrincipalSession(ctx, principalID); e == nil && prev != nil {
		loginCount = prev.LoginCount + 1
	}
	ps, err := s.Store.SavePrincipalSessionFull(ctx, principalID, enc, &expires, "active", loginCount)
	if err != nil {
		event("failed", "session could not be saved")
		return nil, err
	}
	event("success", "")
	return ps, nil
}

func (s *Service) decrypt(blob []byte) (string, error) {
	if len(blob) == 0 {
		return "", nil
	}
	return s.Cipher.Decrypt(blob)
}

func optionalUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func (s *Service) staticHeaders(p *model.Principal) (map[string]string, error) {
	if len(p.StaticHeadersEncrypted) == 0 {
		return map[string]string{}, nil
	}
	raw, err := s.decrypt(p.StaticHeadersEncrypted)
	if err != nil {
		return nil, errors.New("principal static headers could not be decrypted")
	}
	var headers map[string]string
	if err := json.Unmarshal([]byte(raw), &headers); err != nil {
		return nil, errors.New("principal static headers are invalid")
	}
	return headers, nil
}

func headerValue(headers map[string]string, want string) string {
	for k, v := range headers {
		if strings.EqualFold(k, want) {
			return v
		}
	}
	return ""
}

func (s *Service) bearerHeader(p *model.Principal, password string) (string, error) {
	static, err := s.staticHeaders(p)
	if err != nil {
		return "", err
	}
	if auth := strings.TrimSpace(headerValue(static, "Authorization")); auth != "" {
		// A stored raw token is common; normalize it to a bearer header. An
		// explicit scheme (Bearer/Basic/...) is preserved.
		if !strings.ContainsAny(auth, " \t") {
			auth = "Bearer " + auth
		}
		return auth, nil
	}
	token := password
	if token == "" {
		token, err = s.decrypt(p.PasswordEncrypted)
		if err != nil {
			return "", errors.New("principal bearer token could not be decrypted")
		}
	}
	if strings.TrimSpace(token) == "" {
		return "", ErrCredentialsUnavailable
	}
	return "Bearer " + token, nil
}

func (s *Service) cookieHeader(p *model.Principal) (string, error) {
	static, err := s.staticHeaders(p)
	if err != nil {
		return "", err
	}
	cookie := headerValue(static, "Cookie")
	if strings.TrimSpace(cookie) == "" {
		return "", ErrCredentialsUnavailable
	}
	return cookie, nil
}

func (s *Service) httpClient(engine *scope.Engine) *http.Client {
	base := s.HTTP
	if base == nil {
		base = &http.Client{Timeout: 30 * time.Second}
	}
	cp := *base
	cp.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		t, err := scope.Parse(req.URL.String())
		if err != nil {
			return ErrScopeDenied
		}
		if v := engine.Evaluate(t); !v.Allowed {
			return ErrScopeDenied
		}
		return nil
	}
	return &cp
}

func (s *Service) loginHTTPJSON(ctx context.Context, engine *scope.Engine, p *model.Principal, username, password string) (string, []sessionCookie, *time.Time, error) {
	uf := strings.TrimSpace(p.UsernameField)
	if uf == "" {
		uf = "username"
	}
	pf := strings.TrimSpace(p.PasswordField)
	if pf == "" {
		pf = "password"
	}
	body, err := json.Marshal(map[string]string{uf: username, pf: password})
	if err != nil {
		return "", nil, nil, errors.New("login request could not be encoded")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return "", nil, nil, errors.New("could not create cookie jar")
	}
	rec := newCookieRecorder(jar)
	client := s.formClient(engine, jar, rec)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.LoginURL, bytes.NewReader(body))
	if err != nil {
		return "", nil, nil, fmt.Errorf("login request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrScopeDenied) {
			return "", nil, nil, ErrScopeDenied
		}
		return "", nil, nil, fmt.Errorf("login request failed: %w", err)
	}
	defer resp.Body.Close()
	rec.observe(resp)
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", nil, nil, errors.New("login response could not be read")
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusLocked {
		return "", nil, nil, fmt.Errorf("%w: HTTP %d", ErrBlockedByUpstream, resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", nil, nil, fmt.Errorf("login endpoint returned HTTP %d", resp.StatusCode)
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", nil, nil, errors.New("login response is not valid JSON")
	}
	path := strings.TrimSpace(p.TokenJSONPath)
	if path == "" {
		return "", nil, nil, errors.New("token_json_path is not configured")
	}
	token, ok := lookupJSONPath(payload, path)
	if !ok || strings.TrimSpace(token) == "" {
		return "", nil, nil, errors.New("token was not found at token_json_path")
	}
	if u, perr := url.Parse(p.LoginURL); perr == nil {
		rec.addJar(u)
	}
	cookies := rec.list()
	return token, cookies, earliestExpiry(cookies), nil
}

// verifyBasic is only called when the caller explicitly requests verification.
// It performs the scoped GET but does not change the stored header/value.
func (s *Service) verifyBasic(ctx context.Context, client *http.Client, p *model.Principal, username, password string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.LoginURL, nil)
	if err != nil {
		return fmt.Errorf("login request: %w", err)
	}
	req.SetBasicAuth(username, password)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrScopeDenied) {
			return ErrScopeDenied
		}
		return fmt.Errorf("login request failed: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBytes))
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusLocked {
		return fmt.Errorf("%w: HTTP %d", ErrBlockedByUpstream, resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("login endpoint returned HTTP %d", resp.StatusCode)
	}
	return nil
}

// sessionCookie is the stable JSON shape stored in encrypted session state.
type sessionCookie struct {
	Name      string `json:"name"`
	Value     string `json:"value"`
	Domain    string `json:"domain"`
	Path      string `json:"path"`
	Expires   string `json:"expires"`
	expiresAt time.Time
}

type cookieRecorder struct {
	mu      sync.Mutex
	jar     http.CookieJar
	cookies map[string]sessionCookie
}

func newCookieRecorder(jar http.CookieJar) *cookieRecorder {
	return &cookieRecorder{jar: jar, cookies: map[string]sessionCookie{}}
}

func (r *cookieRecorder) observe(resp *http.Response) {
	if resp == nil || resp.Request == nil || resp.Request.URL == nil {
		return
	}
	now := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ck := range resp.Cookies() {
		if ck == nil || ck.Name == "" || ck.MaxAge < 0 {
			continue
		}
		domain := ck.Domain
		if domain == "" {
			domain = resp.Request.URL.Hostname()
		}
		path := ck.Path
		if path == "" {
			path = cookieDefaultPath(resp.Request.URL.Path)
		}
		expiresAt := ck.Expires
		if ck.MaxAge > 0 {
			// Max-Age takes precedence over Expires when both are present.
			expiresAt = now.Add(time.Duration(ck.MaxAge) * time.Second)
		}
		expires := ""
		if !expiresAt.IsZero() {
			expires = expiresAt.UTC().Format(time.RFC3339)
		}
		key := cookieKey(ck.Name, domain, path)
		r.cookies[key] = sessionCookie{
			Name: ck.Name, Value: ck.Value, Domain: domain, Path: path,
			Expires: expires, expiresAt: expiresAt,
		}
	}
}

// addJar fills in cookies that were already in the jar but not observed in a
// response (e.g. cookies loaded by a custom jar). Metadata defaults to the URL.
func (r *cookieRecorder) addJar(urls ...*url.URL) {
	if r.jar == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range urls {
		if u == nil {
			continue
		}
		for _, ck := range r.jar.Cookies(u) {
			if ck == nil || ck.Name == "" {
				continue
			}
			domain := ck.Domain
			if domain == "" {
				domain = u.Hostname()
			}
			path := ck.Path
			if path == "" {
				path = cookieDefaultPath(u.Path)
			}
			key := cookieKey(ck.Name, domain, path)
			if _, exists := r.cookies[key]; exists {
				continue
			}
			r.cookies[key] = sessionCookie{Name: ck.Name, Value: ck.Value, Domain: domain, Path: path}
		}
	}
}

// valueKeys includes the value so a rotated session cookie counts as new.
func (r *cookieRecorder) valueKeys() map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]bool, len(r.cookies))
	for _, c := range r.cookies {
		out[cookieKey(c.Name, c.Domain, c.Path)+"|"+c.Value] = true
	}
	return out
}

func (r *cookieRecorder) list() []sessionCookie {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]sessionCookie, 0, len(r.cookies))
	for _, c := range r.cookies {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			if out[i].Domain == out[j].Domain {
				return out[i].Path < out[j].Path
			}
			return out[i].Domain < out[j].Domain
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func earliestExpiry(cookies []sessionCookie) *time.Time {
	var earliest *time.Time
	for _, c := range cookies {
		if c.expiresAt.IsZero() {
			continue
		}
		t := c.expiresAt
		if earliest == nil || t.Before(*earliest) {
			earliest = &t
		}
	}
	return earliest
}

func cookieKey(name, domain, path string) string {
	return name + "\x00" + domain + "\x00" + path
}

func cookieDefaultPath(p string) string {
	if p == "" || p[0] != '/' {
		return "/"
	}
	i := strings.LastIndex(p, "/")
	if i <= 0 {
		return "/"
	}
	return p[:i]
}

// formClient returns a client with a fresh cookie jar and a redirect checker
// that enforces scope on every hop. The recorder captures Set-Cookie metadata
// so the state can retain domain/path/expiry, not just name/value pairs.
func (s *Service) formClient(engine *scope.Engine, jar http.CookieJar, rec *cookieRecorder) *http.Client {
	base := s.HTTP
	if base == nil {
		base = &http.Client{Timeout: 30 * time.Second}
	}
	cp := *base
	cp.Jar = jar
	cp.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if rec != nil && req.Response != nil {
			rec.observe(req.Response)
		}
		t, err := scope.Parse(req.URL.String())
		if err != nil {
			return ErrScopeDenied
		}
		if v := engine.Evaluate(t); !v.Allowed {
			return ErrScopeDenied
		}
		return nil
	}
	return &cp
}

type parsedForm struct {
	Action string
	Hidden url.Values
}

var (
	formTagRe   = regexp.MustCompile(`(?is)<form\b([^>]*)>`)
	inputTagRe  = regexp.MustCompile(`(?is)<input\b([^>]*)>`)
	metaTagRe   = regexp.MustCompile(`(?is)<meta\b([^>]*)>`)
	formAttrRe  = regexp.MustCompile(`(?is)([a-zA-Z_:][-a-zA-Z0-9_:.]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `]+))`)
	hiddenType  = regexp.MustCompile(`(?i)^hidden$`)
	htmlComment = regexp.MustCompile(`(?is)<!--.*?-->`)
)

func parseLoginForm(body []byte) (*parsedForm, error) {
	body = htmlComment.ReplaceAll(body, nil)
	loc := formTagRe.FindSubmatchIndex(body)
	if loc == nil {
		return nil, errors.New("login form not found")
	}
	attrs := parseFormAttrs(string(body[loc[2]:loc[3]]))
	end := bytes.Index(bytes.ToLower(body[loc[1]:]), []byte("</form>"))
	formBody := body[loc[1]:]
	if end >= 0 {
		formBody = body[loc[1] : loc[1]+end]
	}
	hidden := url.Values{}
	for _, m := range inputTagRe.FindAllSubmatch(formBody, -1) {
		a := parseFormAttrs(string(m[1]))
		if !hiddenType.MatchString(strings.TrimSpace(a["type"])) {
			continue
		}
		name := strings.TrimSpace(html.UnescapeString(a["name"]))
		if name == "" {
			continue
		}
		hidden.Add(name, html.UnescapeString(a["value"]))
	}
	return &parsedForm{Action: strings.TrimSpace(attrs["action"]), Hidden: hidden}, nil
}

func metaCSRFToken(body []byte) (string, string) {
	for _, m := range metaTagRe.FindAllSubmatch(body, -1) {
		attrs := parseFormAttrs(string(m[1]))
		name := strings.TrimSpace(html.UnescapeString(attrs["name"]))
		content := strings.TrimSpace(html.UnescapeString(attrs["content"]))
		if name == "" || content == "" {
			continue
		}
		lower := strings.ToLower(name)
		if strings.Contains(lower, "csrf") || strings.Contains(lower, "xsrf") || strings.Contains(lower, "authenticity") {
			return name, content
		}
	}
	return "", ""
}

func parseFormAttrs(tag string) map[string]string {
	out := map[string]string{}
	for _, m := range formAttrRe.FindAllStringSubmatch(tag, -1) {
		val := m[2]
		if val == "" {
			val = m[3]
		}
		if val == "" {
			val = m[4]
		}
		out[strings.ToLower(m[1])] = val
	}
	return out
}

// loginHTTPForm performs GET (form + CSRF) then POST (credentials + hidden
// fields) using a fresh in-memory cookie jar. It refuses to post if the action
// resolves outside scope.
func (s *Service) loginHTTPForm(ctx context.Context, engine *scope.Engine, p *model.Principal, username, password string) ([]sessionCookie, *time.Time, error) {
	loginURL, err := url.Parse(p.LoginURL)
	if err != nil {
		return nil, nil, errors.New("login_url is invalid")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, nil, errors.New("could not create cookie jar")
	}
	rec := newCookieRecorder(jar)
	client := s.formClient(engine, jar, rec)

	getReq, err := http.NewRequestWithContext(ctx, http.MethodGet, p.LoginURL, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("login request: %w", err)
	}
	getReq.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	getResp, err := client.Do(getReq)
	if err != nil {
		return nil, nil, mapHTTPErr(err)
	}
	defer getResp.Body.Close()
	rec.observe(getResp)
	raw, err := io.ReadAll(io.LimitReader(getResp.Body, maxResponseBytes))
	if err != nil {
		return nil, nil, errors.New("login page could not be read")
	}
	if getResp.StatusCode == http.StatusTooManyRequests || getResp.StatusCode == http.StatusLocked {
		return nil, nil, fmt.Errorf("%w: HTTP %d", ErrBlockedByUpstream, getResp.StatusCode)
	}
	if getResp.StatusCode < 200 || getResp.StatusCode >= 400 {
		return nil, nil, fmt.Errorf("login page returned HTTP %d", getResp.StatusCode)
	}

	form, err := parseLoginForm(raw)
	if err != nil {
		return nil, nil, err
	}
	action := html.UnescapeString(form.Action)
	if action == "" {
		action = getResp.Request.URL.String()
	}
	actionURL, err := loginURL.Parse(action)
	if err != nil {
		return nil, nil, errors.New("login form action is invalid")
	}
	at, err := scope.Parse(actionURL.String())
	if err != nil {
		return nil, nil, ErrScopeDenied
	}
	if v := engine.Evaluate(at); !v.Allowed {
		return nil, nil, fmt.Errorf("%w: form action is outside scope", ErrScopeDenied)
	}

	rec.addJar(loginURL, actionURL)
	before := rec.valueKeys()

	values := url.Values{}
	for k, vv := range form.Hidden {
		for _, v := range vv {
			values.Add(k, v)
		}
	}
	uf := strings.TrimSpace(p.UsernameField)
	if uf == "" {
		uf = "username"
	}
	pf := strings.TrimSpace(p.PasswordField)
	if pf == "" {
		pf = "password"
	}
	// Meta-tag CSRF tokens are common in JS-rendered login pages. Add the
	// token to the form and to X-CSRF-Token, which covers both conventions.
	metaToken := ""
	if metaName, metaVal := metaCSRFToken(raw); metaVal != "" {
		metaToken = metaVal
		if values.Get(metaName) == "" {
			values.Set(metaName, metaVal)
		}
	}
	values.Set(uf, username)
	values.Set(pf, password)

	postReq, err := http.NewRequestWithContext(ctx, http.MethodPost, actionURL.String(), strings.NewReader(values.Encode()))
	if err != nil {
		return nil, nil, fmt.Errorf("login request: %w", err)
	}
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postReq.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	postReq.Header.Set("Referer", p.LoginURL)
	if loginURL.Scheme != "" && loginURL.Host != "" {
		postReq.Header.Set("Origin", loginURL.Scheme+"://"+loginURL.Host)
	}
	if metaToken != "" {
		postReq.Header.Set("X-CSRF-Token", metaToken)
	}
	postResp, err := client.Do(postReq)
	if err != nil {
		return nil, nil, mapHTTPErr(err)
	}
	defer postResp.Body.Close()
	rec.observe(postResp)
	_, _ = io.Copy(io.Discard, io.LimitReader(postResp.Body, maxResponseBytes))
	if postResp.StatusCode == http.StatusTooManyRequests || postResp.StatusCode == http.StatusLocked {
		return nil, nil, fmt.Errorf("%w: HTTP %d", ErrBlockedByUpstream, postResp.StatusCode)
	}
	if postResp.StatusCode < 200 || postResp.StatusCode >= 400 {
		return nil, nil, fmt.Errorf("login endpoint returned HTTP %d", postResp.StatusCode)
	}

	rec.addJar(loginURL, actionURL, postResp.Request.URL)
	after := rec.valueKeys()
	newCookie := false
	for k := range after {
		if !before[k] {
			newCookie = true
			break
		}
	}
	finalURL := postResp.Request.URL.String()
	successURL := strings.TrimSpace(p.SuccessURLContains) != "" &&
		strings.Contains(finalURL, strings.TrimSpace(p.SuccessURLContains))
	if !newCookie && !successURL {
		return nil, nil, ErrLoginNoSession
	}
	cookies := rec.list()
	return cookies, earliestExpiry(cookies), nil
}

func mapHTTPErr(err error) error {
	if errors.Is(err, ErrScopeDenied) {
		return ErrScopeDenied
	}
	return fmt.Errorf("login request failed: %w", err)
}

func macroUsesCredentialPlaceholders(raw json.RawMessage) bool {
	return bytes.Contains(raw, []byte("{{username}}")) || bytes.Contains(raw, []byte("{{password}}"))
}

func macroNeedsTOTP(raw json.RawMessage) bool {
	if bytes.Contains(raw, []byte("{{totp}}")) {
		return true
	}
	var steps []map[string]any
	if json.Unmarshal(raw, &steps) != nil {
		return false
	}
	for _, step := range steps {
		if strings.EqualFold(strings.TrimSpace(fmt.Sprint(step["action"])), "totp") {
			return true
		}
	}
	return false
}

// resolveLoginSteps substitutes {{username}}/{{password}} only in url/value and
// {{totp}} only in value; a totp step receives the generated code. Unknown,
// misplaced, or missing-secret placeholders are rejected before the bridge call.
func resolveLoginSteps(raw json.RawMessage, username, password, totp string) ([]map[string]any, error) {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "[]" {
		return nil, errors.New("principal has no login macro")
	}
	var steps []map[string]any
	if err := json.Unmarshal(raw, &steps); err != nil || len(steps) == 0 {
		return nil, errors.New("login macro is invalid")
	}
	placeholderRe := regexp.MustCompile(`\{\{[^}]*\}\}`)
	for _, step := range steps {
		action := strings.ToLower(strings.TrimSpace(fmt.Sprint(step["action"])))
		if action == "totp" && totp == "" {
			return nil, ErrTOTPNotConfigured
		}
		for field, value := range step {
			sv, ok := value.(string)
			if !ok {
				continue
			}
			for _, token := range placeholderRe.FindAllString(sv, -1) {
				switch token {
				case "{{username}}", "{{password}}":
					if field != "url" && field != "value" {
						return nil, ErrUnresolvedPlaceholder
					}
				case "{{totp}}":
					if field != "value" {
						return nil, ErrUnresolvedPlaceholder
					}
					if totp == "" {
						return nil, ErrTOTPNotConfigured
					}
				default:
					return nil, ErrUnresolvedPlaceholder
				}
			}
		}
	}
	for _, step := range steps {
		action := strings.ToLower(strings.TrimSpace(fmt.Sprint(step["action"])))
		if action == "totp" {
			if totp == "" {
				return nil, ErrTOTPNotConfigured
			}
			step["value"] = totp
		}
		for _, field := range []string{"url", "value"} {
			v, ok := step[field].(string)
			if !ok {
				continue
			}
			v = strings.ReplaceAll(v, "{{username}}", username)
			v = strings.ReplaceAll(v, "{{password}}", password)
			if field == "value" {
				v = strings.ReplaceAll(v, "{{totp}}", totp)
			}
			step[field] = v
		}
	}
	for _, step := range steps {
		for _, v := range step {
			if sv, ok := v.(string); ok && placeholderRe.MatchString(sv) {
				return nil, ErrUnresolvedPlaceholder
			}
		}
	}
	return steps, nil
}

func validateLoginStepURLs(engine *scope.Engine, steps []map[string]any) error {
	for _, step := range steps {
		raw, ok := step["url"].(string)
		if !ok || strings.TrimSpace(raw) == "" {
			continue
		}
		t, err := scope.Parse(raw)
		if err != nil {
			return fmt.Errorf("%w: login step url is invalid", ErrScopeDenied)
		}
		if v := engine.Evaluate(t); !v.Allowed {
			return fmt.Errorf("%w: login step url is outside scope", ErrScopeDenied)
		}
	}
	return nil
}

// loginBrowser executes the stored macro through the bridge. The bridge is
// responsible for page-level success/failure checks and returns only
// cookies/storageState; credentials never enter the session state.
func (s *Service) loginBrowser(ctx context.Context, engine *scope.Engine, p *model.Principal, username, password, totp string, taskID, sessionID uuid.UUID) (json.RawMessage, *time.Time, error) {
	browserURL := strings.TrimSpace(s.BrowserURL)
	if browserURL == "" {
		browserURL = strings.TrimSpace(os.Getenv("HACKBOT_BROWSER_URL"))
	}
	if browserURL == "" {
		return nil, nil, ErrBrowserUnavailable
	}
	browserToken := s.BrowserToken
	if browserToken == "" {
		browserToken = strings.TrimSpace(os.Getenv("HACKBOT_BROWSER_TOKEN"))
	}
	apiURL := s.APIURL
	if apiURL == "" {
		apiURL = strings.TrimSpace(os.Getenv("HACKBOT_API_URL"))
	}
	steps, err := resolveLoginSteps(p.LoginMacro, username, password, totp)
	if err != nil {
		return nil, nil, err
	}
	if err := validateLoginStepURLs(engine, steps); err != nil {
		return nil, nil, err
	}
	token := s.APIToken
	if s.APITokenFunc != nil {
		fresh, tokenErr := s.APITokenFunc()
		if tokenErr != nil {
			return nil, nil, ErrBrowserUnavailable
		}
		token = fresh
	}
	body, err := json.Marshal(map[string]any{
		"task_id":              taskID.String(),
		"session_id":           sessionID.String(),
		"principal_id":         p.ID.String(),
		"action":               "login",
		"steps":                steps,
		"success_selector":     p.SuccessSelector,
		"success_url_contains": p.SuccessURLContains,
		"failure_selector":     p.FailureSelector,
		"scope":                map[string]string{"api": apiURL, "token": token},
	})
	if err != nil {
		return nil, nil, errors.New("browser login request could not be encoded")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(browserURL, "/")+"/action", bytes.NewReader(body))
	if err != nil {
		return nil, nil, ErrBrowserUnavailable
	}
	req.Header.Set("content-type", "application/json")
	if browserToken != "" {
		req.Header.Set("authorization", "Bearer "+browserToken)
	}
	client := s.HTTP
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, ErrBrowserLoginFailed
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, nil, ErrBrowserLoginFailed
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("%w: bridge HTTP %d", ErrBrowserLoginFailed, resp.StatusCode)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, nil, ErrBrowserLoginFailed
	}
	if ok, _ := out["ok"].(bool); !ok {
		return nil, nil, ErrBrowserLoginFailed
	}
	state, ok := out["state"].(map[string]any)
	if !ok || state == nil {
		return nil, nil, ErrBrowserLoginFailed
	}
	stateRaw, err := json.Marshal(state)
	if err != nil {
		return nil, nil, ErrBrowserLoginFailed
	}
	return stateRaw, earliestBrowserExpiry(state), nil
}

func earliestBrowserExpiry(state map[string]any) *time.Time {
	raw, _ := state["cookies"].([]any)
	var earliest *time.Time
	for _, v := range raw {
		c, _ := v.(map[string]any)
		if c == nil {
			continue
		}
		var seconds float64
		switch x := c["expires"].(type) {
		case float64:
			seconds = x
		case json.Number:
			f, _ := x.Float64()
			seconds = f
		case string:
			if f, err := strconv.ParseFloat(x, 64); err == nil {
				seconds = f
			} else if parsed, err := time.Parse(time.RFC3339, x); err == nil {
				if earliest == nil || parsed.Before(*earliest) {
					cp := parsed
					earliest = &cp
				}
				continue
			}
		}
		if seconds <= 0 {
			continue
		}
		t := time.Unix(int64(seconds), 0)
		if earliest == nil || t.Before(*earliest) {
			cp := t
			earliest = &cp
		}
	}
	return earliest
}

// lookupJSONPath resolves a dot-separated path (e.g. "data.token") in decoded
// JSON. Array indexes are supported as decimal segments.
func lookupJSONPath(v any, path string) (string, bool) {
	cur := v
	for _, seg := range strings.Split(path, ".") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			return "", false
		}
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[seg]
			if !ok {
				return "", false
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return "", false
			}
			cur = node[idx]
		default:
			return "", false
		}
	}
	s, ok := cur.(string)
	if !ok {
		return "", false
	}
	return s, true
}

// loginFailureReason records a coarse, credential-free reason. It deliberately
// does not include the response body, which could echo a secret.
func loginFailureReason(err error) string {
	switch {
	case errors.Is(err, ErrScopeDenied):
		return "scope denied"
	case errors.Is(err, ErrBlockedByUpstream):
		return "blocked by upstream"
	case errors.Is(err, ErrCredentialsUnavailable):
		return "credentials not configured"
	case errors.Is(err, ErrLoginNoSession):
		return "no session established"
	case errors.Is(err, ErrTOTPNotConfigured):
		return "totp not configured"
	case errors.Is(err, ErrUnresolvedPlaceholder):
		return "unresolved placeholder"
	case errors.Is(err, ErrBrowserUnavailable):
		return "browser unavailable"
	case errors.Is(err, ErrBrowserLoginFailed):
		return "browser login failed"
	default:
		return "login failed"
	}
}

// ValidateLoginURL is exported for callers that want the same scope gate before
// saving a principal. It never performs network I/O.
func ValidateLoginURL(rawRules json.RawMessage, rawURL string) error {
	engine, err := scope.Compile(rawRules)
	if err != nil {
		return err
	}
	t, err := scope.Parse(rawURL)
	if err != nil {
		return err
	}
	if v := engine.Evaluate(t); !v.Allowed {
		return fmt.Errorf("%w: %s", ErrScopeDenied, v.Reason)
	}
	return nil
}
