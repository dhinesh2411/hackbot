package httpapi

import (
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"strings"
	"time"

	"github.com/dhinesh2411/hackbot/internal/model"
	principalsvc "github.com/dhinesh2411/hackbot/internal/principals"
	"github.com/dhinesh2411/hackbot/internal/store"
)

type principalRequest struct {
	Name               string            `json:"name"`
	RoleLabel          string            `json:"role_label"`
	AuthMethod         string            `json:"auth_method"`
	LoginMacro         json.RawMessage   `json:"login_macro"`
	Headers            map[string]string `json:"headers"`
	ClearHeaders       bool              `json:"clear_headers"`
	TokenStorageKey    *string           `json:"token_storage_key"`
	Username           *string           `json:"username"`
	Password           *string           `json:"password"`
	TOTPSecret         *string           `json:"totp_secret"`
	LoginURL           string            `json:"login_url"`
	LoginStrategy      string            `json:"login_strategy"`
	SuccessSelector    string            `json:"success_selector"`
	SuccessURLContains string            `json:"success_url_contains"`
	FailureSelector    string            `json:"failure_selector"`
	AutoLogin          *bool             `json:"auto_login"`
	UsernameField      string            `json:"username_field"`
	PasswordField      string            `json:"password_field"`
	TokenJSONPath      string            `json:"token_json_path"`
	SessionTTLSeconds  *int              `json:"session_ttl_seconds"`
}
type principalSessionRequest struct {
	State     json.RawMessage `json:"state"`
	ExpiresAt *time.Time      `json:"expires_at"`
}

func validPrincipal(p principalRequest) error {
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 120 {
		return fmt.Errorf("name must be 1-120 chars")
	}
	if len(p.RoleLabel) > 120 {
		return fmt.Errorf("role_label too long")
	}
	if p.AuthMethod == "" {
		p.AuthMethod = "form"
	}
	if !model.Contains(model.PrincipalAuthMethods, p.AuthMethod) {
		return fmt.Errorf("auth_method must be form, basic, bearer or cookie")
	}
	if p.TokenStorageKey != nil && len(*p.TokenStorageKey) > 200 {
		return fmt.Errorf("token_storage_key too long")
	}
	for k, v := range p.Headers {
		if len(k) == 0 || len(k) > 200 {
			return fmt.Errorf("header names must be 1-200 chars")
		}
		if strings.EqualFold(k, "Host") || strings.EqualFold(k, "Content-Length") {
			return fmt.Errorf("reserved header name %q", k)
		}
		if len(v) > 4096 {
			return fmt.Errorf("header values must be <=4096 chars")
		}
	}
	if p.LoginStrategy == "" {
		p.LoginStrategy = "browser"
	}
	if !model.Contains([]string{"browser", "http_form", "http_json", "basic", "bearer", "cookie"}, p.LoginStrategy) {
		return fmt.Errorf("login_strategy is invalid")
	}
	if len(p.LoginURL) > 4096 {
		return fmt.Errorf("login_url too long")
	}
	if p.LoginURL != "" && !strings.HasPrefix(p.LoginURL, "http://") && !strings.HasPrefix(p.LoginURL, "https://") {
		return fmt.Errorf("login_url must be http(s)")
	}
	if strings.HasPrefix(p.LoginStrategy, "http_") && p.LoginURL == "" {
		return fmt.Errorf("login_url is required for this strategy")
	}
	if p.SessionTTLSeconds != nil && (*p.SessionTTLSeconds < 60 || *p.SessionTTLSeconds > 86400) {
		return fmt.Errorf("session_ttl_seconds must be 60..86400")
	}
	if len(p.LoginMacro) > 0 {
		var a []map[string]any
		if json.Unmarshal(p.LoginMacro, &a) != nil {
			return fmt.Errorf("login_macro must be an array of steps")
		}
	}
	return nil
}
func (s *Server) listPrincipals(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	items, err := s.store.ListPrincipals(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "principals")
		return
	}
	for i := range items {
		setCredentialFlags(&items[i])
		applyLoginMacroView(&items[i], roleFrom(r.Context()))
		if len(items[i].StaticHeadersEncrypted) > 0 {
			if raw, e := s.cipher.Decrypt(items[i].StaticHeadersEncrypted); e == nil {
				var h map[string]string
				_ = json.Unmarshal([]byte(raw), &h)
				items[i].HeaderNames = headerNamesFromMap(h)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}
func (s *Server) createPrincipal(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req principalRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.AuthMethod = strings.ToLower(strings.TrimSpace(req.AuthMethod))
	if err := validPrincipal(req); err != nil {
		writeValidation(w, err.Error())
		return
	}
	if req.AuthMethod == "" {
		req.AuthMethod = "form"
	}
	if req.LoginStrategy == "" {
		req.LoginStrategy = "browser"
	}
	if req.UsernameField == "" {
		req.UsernameField = "username"
	}
	if req.PasswordField == "" {
		req.PasswordField = "password"
	}
	if _, err := s.store.GetEngagement(r.Context(), id); err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	var enc []byte
	if len(req.Headers) > 0 {
		b, _ := json.Marshal(req.Headers)
		var e error
		enc, e = s.cipher.Encrypt(string(b))
		if e != nil {
			s.storeErr(w, e, "encrypt headers")
			return
		}
	} else if req.ClearHeaders {
		enc = []byte{}
	}
	key := ""
	if req.TokenStorageKey != nil {
		key = *req.TokenStorageKey
	}
	encCred := func(v *string) ([]byte, error) {
		if v == nil || *v == "" {
			return nil, nil
		}
		return s.cipher.Encrypt(*v)
	}
	ue, e := encCred(req.Username)
	if e != nil {
		s.storeErr(w, e, "encrypt username")
		return
	}
	pe, e := encCred(req.Password)
	if e != nil {
		s.storeErr(w, e, "encrypt password")
		return
	}
	te, e := encCred(req.TOTPSecret)
	if e != nil {
		s.storeErr(w, e, "encrypt totp")
		return
	}
	auto := true
	if req.AutoLogin != nil {
		auto = *req.AutoLogin
	}
	ttl := 3600
	if req.SessionTTLSeconds != nil {
		ttl = *req.SessionTTLSeconds
	}
	uf := req.UsernameField
	if uf == "" {
		uf = "username"
	}
	pf := req.PasswordField
	if pf == "" {
		pf = "password"
	}
	p, err := s.store.CreatePrincipal(r.Context(), store.CreatePrincipalParams{EngagementID: id, Name: req.Name, RoleLabel: req.RoleLabel, AuthMethod: req.AuthMethod, LoginMacro: req.LoginMacro, StaticHeadersEncrypted: enc, TokenStorageKey: key, UsernameEncrypted: ue, PasswordEncrypted: pe, TOTPSecretEncrypted: te, LoginURL: req.LoginURL, LoginStrategy: req.LoginStrategy, SuccessSelector: req.SuccessSelector, SuccessURLContains: req.SuccessURLContains, FailureSelector: req.FailureSelector, AutoLogin: auto, UsernameField: uf, PasswordField: pf, TokenJSONPath: req.TokenJSONPath, SessionTTLSeconds: ttl})
	if err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	p.HeaderNames = headerNamesFromMap(req.Headers)
	setCredentialFlags(p)
	applyLoginMacroView(p, roleFrom(r.Context()))
	writeJSON(w, http.StatusCreated, p)
}
func (s *Server) updatePrincipal(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	var req principalRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	cur, err := s.store.GetPrincipal(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		req.Name = cur.Name
	}
	if strings.TrimSpace(req.RoleLabel) == "" {
		req.RoleLabel = cur.RoleLabel
	}
	if strings.TrimSpace(req.AuthMethod) == "" {
		req.AuthMethod = cur.AuthMethod
	}
	if len(req.LoginMacro) == 0 {
		req.LoginMacro = cur.LoginMacro
	}
	// Login configuration is PATCH-like: omitted strings preserve the stored
	// value. Credentials keep their explicit nil/empty/value semantics below.
	if req.LoginURL == "" {
		req.LoginURL = cur.LoginURL
	}
	if req.LoginStrategy == "" {
		req.LoginStrategy = cur.LoginStrategy
	}
	if req.SuccessSelector == "" {
		req.SuccessSelector = cur.SuccessSelector
	}
	if req.SuccessURLContains == "" {
		req.SuccessURLContains = cur.SuccessURLContains
	}
	if req.FailureSelector == "" {
		req.FailureSelector = cur.FailureSelector
	}
	if req.UsernameField == "" {
		req.UsernameField = cur.UsernameField
	}
	if req.PasswordField == "" {
		req.PasswordField = cur.PasswordField
	}
	if req.TokenJSONPath == "" {
		req.TokenJSONPath = cur.TokenJSONPath
	}
	req.Name = strings.TrimSpace(req.Name)
	req.AuthMethod = strings.ToLower(strings.TrimSpace(req.AuthMethod))
	if err := validPrincipal(req); err != nil {
		writeValidation(w, err.Error())
		return
	}
	if req.AuthMethod == "" {
		req.AuthMethod = "form"
	}
	if req.LoginStrategy == "" {
		req.LoginStrategy = "browser"
	}
	if req.UsernameField == "" {
		req.UsernameField = "username"
	}
	if req.PasswordField == "" {
		req.PasswordField = "password"
	}
	var enc []byte
	if len(req.Headers) > 0 {
		b, _ := json.Marshal(req.Headers)
		var e error
		enc, e = s.cipher.Encrypt(string(b))
		if e != nil {
			s.storeErr(w, e, "encrypt headers")
			return
		}
	} else if req.ClearHeaders {
		enc = []byte{}
	}
	encCred := func(v *string) ([]byte, error) {
		if v == nil {
			return nil, nil
		}
		if *v == "" {
			return []byte{}, nil
		}
		return s.cipher.Encrypt(*v)
	}
	ue, e := encCred(req.Username)
	if e != nil {
		s.storeErr(w, e, "encrypt username")
		return
	}
	pe, e := encCred(req.Password)
	if e != nil {
		s.storeErr(w, e, "encrypt password")
		return
	}
	te, e := encCred(req.TOTPSecret)
	if e != nil {
		s.storeErr(w, e, "encrypt totp")
		return
	}
	uf := req.UsernameField
	if uf == "" {
		uf = "username"
	}
	pf := req.PasswordField
	if pf == "" {
		pf = "password"
	}
	p, err := s.store.UpdatePrincipal(r.Context(), id, store.PrincipalUpdate{Name: &req.Name, RoleLabel: &req.RoleLabel, AuthMethod: &req.AuthMethod, LoginMacro: &req.LoginMacro, StaticHeadersEncrypted: enc, TokenStorageKey: req.TokenStorageKey, UsernameEncrypted: ue, PasswordEncrypted: pe, TOTPSecretEncrypted: te, LoginURL: &req.LoginURL, LoginStrategy: &req.LoginStrategy, SuccessSelector: &req.SuccessSelector, SuccessURLContains: &req.SuccessURLContains, FailureSelector: &req.FailureSelector, AutoLogin: req.AutoLogin, UsernameField: &uf, PasswordField: &pf, TokenJSONPath: &req.TokenJSONPath, SessionTTLSeconds: req.SessionTTLSeconds})
	if err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	if len(req.Headers) > 0 {
		p.HeaderNames = headerNamesFromMap(req.Headers)
	} else if len(p.StaticHeadersEncrypted) > 0 {
		if raw, e := s.cipher.Decrypt(p.StaticHeadersEncrypted); e == nil {
			var h map[string]string
			_ = json.Unmarshal([]byte(raw), &h)
			p.HeaderNames = headerNamesFromMap(h)
		}
	}
	setCredentialFlags(p)
	applyLoginMacroView(p, roleFrom(r.Context()))
	writeJSON(w, http.StatusOK, p)
}
func (s *Server) deletePrincipal(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.store.DeletePrincipal(r.Context(), id); err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (s *Server) savePrincipalSession(w http.ResponseWriter, r *http.Request) {
	if roleFrom(r.Context()) != "admin" && userFrom(r.Context()) != "orchestrator" {
		writeErr(w, http.StatusForbidden, "forbidden", "only service/admin may write principal session state", nil)
		return
	}
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetPrincipal(r.Context(), id); err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	var req principalSessionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.State) == 0 || len(req.State) > 2<<20 {
		writeValidation(w, "state must be JSON (<=2 MiB)")
		return
	}
	enc, err := s.cipher.Encrypt(string(req.State))
	if err != nil {
		s.storeErr(w, err, "encrypt session")
		return
	}
	ps, err := s.store.SavePrincipalSession(r.Context(), id, enc, req.ExpiresAt)
	if err != nil {
		s.storeErr(w, err, "principal session")
		return
	}
	writeJSON(w, http.StatusCreated, ps)
}
func (s *Server) getPrincipal(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	p, err := s.store.GetPrincipal(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	if len(p.StaticHeadersEncrypted) > 0 {
		if raw, e := s.cipher.Decrypt(p.StaticHeadersEncrypted); e == nil {
			var h map[string]string
			_ = json.Unmarshal([]byte(raw), &h)
			p.HeaderNames = headerNamesFromMap(h)
		}
	}
	setCredentialFlags(p)
	applyLoginMacroView(p, roleFrom(r.Context()))
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) getPrincipalSession(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	ps, enc, err := s.store.LatestPrincipalSession(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "principal session")
		return
	}
	state, err := s.cipher.Decrypt(enc)
	if err != nil {
		s.storeErr(w, err, "decrypt session")
		return
	}
	if roleFrom(r.Context()) != "admin" && userFrom(r.Context()) != "orchestrator" {
		var st struct {
			Cookies []struct {
				Name string `json:"name"`
			} `json:"cookies"`
			Storage struct {
				Origins []struct {
					Origin string `json:"origin"`
				} `json:"origins"`
			} `json:"storage"`
		}
		_ = json.Unmarshal([]byte(state), &st)
		names := []string{}
		origins := []string{}
		for _, c := range st.Cookies {
			if c.Name != "" {
				names = append(names, c.Name)
			}
		}
		for _, o := range st.Storage.Origins {
			if o.Origin != "" {
				origins = append(origins, o.Origin)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"session": ps, "cookie_names": names, "storage_origins": origins})
		return
	}
	static := map[string]string{}
	if p, e := s.store.GetPrincipal(r.Context(), id); e == nil && len(p.StaticHeadersEncrypted) > 0 {
		if raw, de := s.cipher.Decrypt(p.StaticHeadersEncrypted); de == nil {
			_ = json.Unmarshal([]byte(raw), &static)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": ps, "state": json.RawMessage(state), "static_headers": static})
}
func (s *Server) testPrincipalLogin(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	p, err := s.store.GetPrincipal(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "principal")
		return
	}
	var reqBody struct {
		TaskID *uuid.UUID `json:"task_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&reqBody)
	var taskID uuid.UUID
	if reqBody.TaskID != nil {
		taskID = *reqBody.TaskID
	} else {
		tasks, _, err := s.store.ListTasks(r.Context(), store.TaskFilter{EngagementID: &p.EngagementID, Limit: 1})
		if err != nil || len(tasks) == 0 {
			writeValidation(w, "task_id is required for a principal with no existing task")
			return
		}
		taskID = tasks[0].ID
	}
	task, err := s.store.GetTask(r.Context(), taskID)
	if err != nil || task.EngagementID != p.EngagementID {
		writeValidation(w, "task_id must belong to the principal engagement")
		return
	}
	sessions, _ := s.store.ListSessions(r.Context(), taskID)
	var sessionID uuid.UUID
	if len(sessions) > 0 {
		sessionID = sessions[len(sessions)-1].ID
	} else {
		sess, err := s.store.CreateSession(r.Context(), store.CreateSessionParams{TaskID: taskID, AgentRole: "reporter", ModelProfile: "principal-test"})
		if err != nil {
			s.storeErr(w, err, "session")
			return
		}
		sessionID = sess.ID
	}
	ps, err := s.principalLogin.LoginWithOptions(r.Context(), id, taskID, sessionID, principalsvc.LoginOptions{})
	if err != nil {
		writePrincipalLoginError(w, err)
		return
	}
	writePrincipalLoginSession(w, ps)

}

func (s *Server) evidencePrincipals(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	taskID, err := s.store.TaskForEvidence(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "evidence task")
		return
	}
	task, err := s.store.GetTask(r.Context(), *taskID)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	items, err := s.store.ListPrincipals(r.Context(), task.EngagementID)
	if err != nil {
		s.storeErr(w, err, "principals")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func headerNamesFromMap(h map[string]string) []string {
	names := make([]string, 0, len(h))
	for k := range h {
		names = append(names, k)
	}
	return names
}

func setCredentialFlags(p *model.Principal) {
	p.HasUsername = len(p.UsernameEncrypted) > 0
	p.HasPassword = len(p.PasswordEncrypted) > 0
	p.HasTOTP = len(p.TOTPSecretEncrypted) > 0
}

// applyLoginMacroView exposes only the step count to read-only incident roles;
// login macros can contain literal credentials from legacy principals.
func applyLoginMacroView(p *model.Principal, role string) {
	var steps []json.RawMessage
	if len(p.LoginMacro) > 0 && string(p.LoginMacro) != "null" {
		_ = json.Unmarshal(p.LoginMacro, &steps)
	}
	p.LoginMacroSteps = len(steps)
	if role == "dfir" || role == "blue" {
		p.LoginMacro = json.RawMessage("[]")
	}
}
