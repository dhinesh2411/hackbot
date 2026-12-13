package httpapi

import (
	"context"
	"net/url"
	"path"
	"strings"

	"github.com/google/uuid"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

// canonicalVulnClass maps agent labels to the coverage-matrix classes.
func canonicalVulnClass(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	// Normalize punctuation so "path-traversal", "path_traversal" and
	// "path traversal" all canonicalize the same way.
	n := strings.NewReplacer("-", " ", "_", " ", "  ", " ").Replace(v)
	aliases := map[string]string{
		"arbitrary file write":           "arbitrary_file_write",
		"file write":                     "arbitrary_file_write",
		"path traversal":                 "path_traversal",
		"directory traversal":            "path_traversal",
		"local file inclusion":           "path_traversal",
		"arbitrary file read":            "path_traversal",
		"file read":                      "path_traversal",
		"file upload":                    "file_upload",
		"unrestricted upload":            "file_upload",
		"command injection":              "command_injection",
		"os command injection":           "command_injection",
		"remote code execution":          "command_injection",
		"code execution":                 "command_injection",
		"xml external entity":            "XXE",
		"xml injection":                  "XXE",
		"cross site request forgery":     "CSRF",
		"open redirect":                  "open_redirect",
		"template injection":             "SSTI",
		"server side template injection": "SSTI",
		"nosql injection":                "NoSQLi",
		"ldap injection":                 "LDAP_injection",
		"race condition":                 "race_condition",
		"information disclosure":         "information_disclosure",
		"sensitive data exposure":        "information_disclosure",
		"mass assignment":                "auth_bypass",
		"default credential":             "auth_bypass",
		"default credentials":            "auth_bypass",
		"default password":               "auth_bypass",
		"weak password":                  "auth_bypass",
		"session management":             "auth_bypass",
		"json web token":                 "auth_bypass",
		"cors misconfiguration":          "auth_bypass",
		"subdomain takeover":             "auth_bypass",
		"http smuggling":                 "injection_other",
		"request smuggling":              "injection_other",
		"host header":                    "injection_other",
		"cache poisoning":                "injection_other",
		"cache deception":                "injection_other",
		"prompt injection":               "injection_other",
		"clickjacking":                   "injection_other",
		"dependency confusion":           "injection_other",
		"misconfiguration":               "information_disclosure",
		"security misconfiguration":      "information_disclosure",
	}
	if c, ok := aliases[n]; ok {
		return c
	}
	switch {
	case v == "idor", strings.Contains(v, "bola"), strings.Contains(v, "object-level authorization"):
		return "IDOR"
	case v == "bfla", strings.Contains(v, "function-level authorization"):
		return "BFLA"
	case v == "sqli", strings.Contains(v, "sql injection"):
		return "SQLi"
	case v == "xss", strings.Contains(v, "cross-site scripting"):
		return "XSS"
	case v == "ssrf", strings.Contains(v, "server-side request forgery"):
		return "SSRF"
	case strings.Contains(v, "business_logic"), strings.Contains(v, "business logic"):
		return "business_logic"
	case strings.Contains(v, "auth_bypass"), strings.Contains(v, "auth bypass"):
		return "auth_bypass"
	case v == "injection_other":
		return "injection_other"
	case v == "path_traversal" || v == "traversal" || strings.Contains(v, "path traversal") ||
		strings.Contains(v, "directory traversal") || v == "lfi" || strings.Contains(v, "local file inclusion") ||
		strings.Contains(v, "arbitrary file read") || strings.Contains(v, "file read"):
		return "path_traversal"
	case v == "arbitrary_file_write" || v == "file_write" || strings.Contains(v, "arbitrary file write") ||
		strings.Contains(v, "file write") || strings.Contains(v, "put upload"):
		return "arbitrary_file_write"
	case v == "file_upload" || strings.Contains(v, "file upload") || strings.Contains(v, "unrestricted upload") ||
		strings.Contains(v, "webshell"):
		return "file_upload"
	case v == "command_injection" || v == "cmdi" || v == "rce" || strings.Contains(v, "command injection") ||
		strings.Contains(v, "remote code execution") || strings.Contains(v, "code execution"):
		return "command_injection"
	case v == "information_disclosure" || strings.Contains(v, "information disclosure") ||
		strings.Contains(v, "sensitive data exposure") || strings.Contains(v, "info disclosure"):
		return "information_disclosure"
	case v == "xxe" || strings.Contains(v, "xml external entity") || strings.Contains(v, "xml injection"):
		return "XXE"
	case v == "csrf" || strings.Contains(v, "cross-site request forgery"):
		return "CSRF"
	case v == "open_redirect" || strings.Contains(v, "open redirect"):
		return "open_redirect"
	case v == "ssti" || strings.Contains(v, "template injection") || strings.Contains(v, "server-side template"):
		return "SSTI"
	case v == "nosqli" || strings.Contains(v, "nosql"):
		return "NoSQLi"
	case v == "ldap_injection" || strings.Contains(v, "ldap"):
		return "LDAP_injection"
	case v == "race_condition" || v == "race" || strings.Contains(v, "race condition"):
		return "race_condition"
	case v == "cors" || strings.Contains(v, "cors"):
		return "auth_bypass"
	case v == "jwt" || v == "oauth" || strings.Contains(v, "json web token"):
		return "auth_bypass"
	case v == "default_credentials" || strings.Contains(v, "default credential") || strings.Contains(v, "default password"):
		return "auth_bypass"
	case v == "weak_password" || strings.Contains(v, "weak password"):
		return "auth_bypass"
	case v == "session" || strings.Contains(v, "session management"):
		return "auth_bypass"
	case v == "mass_assignment" || strings.Contains(v, "mass assignment") || v == "bopla":
		return "auth_bypass"
	case v == "business_logic" || strings.Contains(v, "business logic"):
		return "business_logic"
	case v == "http_smuggling" || strings.Contains(v, "smuggling") || strings.Contains(v, "host header") ||
		strings.Contains(v, "cache poison") || strings.Contains(v, "cache deception") ||
		strings.Contains(v, "websocket") || strings.Contains(v, "graphql") ||
		strings.Contains(v, "prompt injection") || strings.Contains(v, "clickjacking") ||
		strings.Contains(v, "dependency confusion"):
		return "injection_other"
	case v == "misconfiguration" || strings.Contains(v, "misconfiguration"):
		return "information_disclosure"
	case strings.Contains(v, "subdomain takeover") || strings.Contains(v, "takeover"):
		return "auth_bypass"
	}
	for _, c := range vulnClasses {
		if strings.EqualFold(c, raw) {
			return c
		}
	}
	return ""
}

func skipEndpointPath(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".js", ".css", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".ico",
		".woff", ".woff2", ".ttf", ".map", ".webp", ".mp4", ".webm":
		return true
	}
	return false
}

// endpointFromURL normalizes an HTTP evidence URL into an endpoint row. It
// skips synthetic evidence (HAR/screenshot/OOB) and obvious static assets.
func (s *Server) endpointFromURL(ctx context.Context, taskID uuid.UUID, method, rawURL, source string) (*store.Endpoint, error) {
	m := strings.ToUpper(strings.TrimSpace(method))
	switch m {
	case "", "HAR", "SCREENSHOT", "OOB":
		return nil, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, nil
	}
	u.Path = strings.TrimSpace(u.Path)
	if u.Path == "" {
		u.Path = "/"
	}
	if skipEndpointPath(u.Path) {
		return nil, nil
	}
	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return s.store.UpsertEndpoint(ctx, task.EngagementID, store.EndpointImport{
		Host: u.Host, Method: m, Path: u.Path, Source: source,
	})
}

func (s *Server) recordCoverage(ctx context.Context, endpointID uuid.UUID, class string, principalID *uuid.UUID, result string, evidenceID *uuid.UUID) {
	if endpointID == uuid.Nil || class == "" {
		return
	}
	if _, err := s.store.UpsertEndpointTest(ctx, endpointID, class, principalID, result, evidenceID); err != nil {
		s.log.Warn("coverage update", "endpoint_id", endpointID, "class", class, "result", result, "err", err)
	}
}

// autoCoverageFromEvidence discovers the endpoint for every evidence row and,
// when the evidence carries explicit coverage metadata, records the test.
func (s *Server) autoCoverageFromEvidence(ctx context.Context, e *model.Evidence, coverage *evidenceCoverage) {
	if e == nil || e.TaskID == nil {
		return
	}
	ep, err := s.endpointFromURL(ctx, *e.TaskID, e.Method, e.URL, "evidence")
	if err != nil || ep == nil {
		return
	}
	if coverage == nil {
		return
	}
	class := canonicalVulnClass(coverage.VulnerabilityClass)
	result := strings.ToLower(strings.TrimSpace(coverage.Result))
	if class == "" || (result != "tested_clean" && result != "tested_inconclusive" && result != "inconclusive") {
		return
	}
	if result == "tested_inconclusive" {
		result = "inconclusive"
	}
	s.recordCoverage(ctx, ep.ID, class, e.PrincipalID, result, &e.ID)
}

// autoCoverageFromFinding marks the endpoint × class × principal cell as
// tested_vulnerable whenever a finding is recorded, so the matrix follows the
// actual findings instead of staying at zero.
func (s *Server) autoCoverageFromFinding(ctx context.Context, taskID uuid.UUID, host, method, p, class string, principalID *uuid.UUID, evidenceID *uuid.UUID) {
	class = canonicalVulnClass(class)
	if class == "" || host == "" {
		return
	}
	if u, err := url.Parse(host); err == nil && u.Host != "" {
		host = u.Host
		if p == "" {
			p = u.Path
		}
	}
	if p == "" {
		return
	}
	m := strings.ToUpper(strings.TrimSpace(method))
	if m == "" {
		m = "GET"
	}
	task, err := s.store.GetTask(ctx, taskID)
	if err != nil {
		return
	}
	ep, err := s.store.UpsertEndpoint(ctx, task.EngagementID, store.EndpointImport{
		Host: host, Method: m, Path: p, Source: "finding",
	})
	if err != nil || ep == nil {
		return
	}
	s.recordCoverage(ctx, ep.ID, class, principalID, "tested_vulnerable", evidenceID)
}
