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
	case v == "injection_other", strings.Contains(v, "injection"):
		return "injection_other"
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
