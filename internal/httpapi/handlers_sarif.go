package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool    sarifTool     `json:"tool"`
	Results []sarifResult `json:"results"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name           string      `json:"name"`
	Version        string      `json:"version"`
	InformationURI string      `json:"informationUri,omitempty"`
	Rules          []sarifRule `json:"rules"`
}

type sarifRule struct {
	ID               string         `json:"id"`
	Name             string         `json:"name,omitempty"`
	ShortDescription sarifMessage   `json:"shortDescription"`
	Properties       map[string]any `json:"properties,omitempty"`
	DefaultConfig    map[string]any `json:"defaultConfiguration,omitempty"`
}

type sarifMessage struct {
	Text string `json:"text"`
}

type sarifResult struct {
	RuleID     string          `json:"ruleId"`
	RuleIndex  int             `json:"ruleIndex"`
	Level      string          `json:"level"`
	Message    sarifMessage    `json:"message"`
	Locations  []sarifLocation `json:"locations,omitempty"`
	Properties map[string]any  `json:"properties,omitempty"`
}

type sarifLocation struct {
	PhysicalLocation sarifPhysical `json:"physicalLocation"`
}

type sarifPhysical struct {
	ArtifactLocation sarifArtifact `json:"artifactLocation"`
}

type sarifArtifact struct {
	URI string `json:"uri"`
}

func slugify(s string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case !lastDash:
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 80 {
		out = out[:80]
	}
	if out == "" {
		out = "finding"
	}
	return out
}

func sarifLevel(severity string) string {
	switch strings.ToLower(severity) {
	case "critical", "high":
		return "error"
	case "medium":
		return "warning"
	case "low":
		return "note"
	default:
		return "none"
	}
}

// reportSARIF exports the task's findings as SARIF 2.1.0 for code-scanning and
// vulnerability dashboards.
func (s *Server) reportSARIF(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetTask(r.Context(), taskID); err != nil {
		s.storeErr(w, err, "task")
		return
	}
	findings, err := s.store.ListFindingsWithEvidence(r.Context(), taskID)
	if err != nil {
		s.storeErr(w, err, "findings")
		return
	}
	rules := []sarifRule{}
	ruleIndex := map[string]int{}
	results := make([]sarifResult, 0, len(findings))
	for _, f := range findings {
		key := ""
		switch {
		case f.CWE != "":
			key = f.CWE
		case f.VRT != "":
			key = "vrt/" + slugify(f.VRT)
		default:
			key = "hackbot/" + slugify(f.Title)
		}
		idx, seen := ruleIndex[key]
		if !seen {
			idx = len(rules)
			ruleIndex[key] = idx
			props := map[string]any{"tags": []string{"security", f.Severity}}
			if f.VRT != "" {
				props["vrt"] = f.VRT
			}
			if f.CWE != "" {
				props["cwe"] = f.CWE
			}
			rules = append(rules, sarifRule{
				ID: key, Name: f.Title,
				ShortDescription: sarifMessage{Text: f.Title},
				Properties:       props,
				DefaultConfig:    map[string]any{"level": sarifLevel(f.Severity)},
			})
		}
		msg := f.Title
		if f.VerificationStatus != "" && f.VerificationStatus != "unverified" {
			msg += " (verification: " + f.VerificationStatus + ")"
		}
		loc := sarifLocation{PhysicalLocation: sarifPhysical{ArtifactLocation: sarifArtifact{URI: "hackbot:finding/" + f.ID.String()}}}
		if f.Evidence != nil && f.Evidence.URL != "" {
			if u, err := url.Parse(f.Evidence.URL); err == nil && u.Scheme != "" {
				loc.PhysicalLocation.ArtifactLocation.URI = u.String()
			}
		}
		props := map[string]any{
			"finding_id":          f.ID.String(),
			"severity":            f.Severity,
			"status":              f.Status,
			"verification_status": f.VerificationStatus,
		}
		if f.Fingerprint != "" {
			props["fingerprint"] = f.Fingerprint
		}
		if f.CVSSScore != nil {
			props["cvss_score"] = *f.CVSSScore
		}
		if f.CVSSVector != "" {
			props["cvss_vector"] = f.CVSSVector
		}
		if f.VRT != "" {
			props["vrt"] = f.VRT
		}
		if f.CWE != "" {
			props["cwe"] = f.CWE
		}
		if f.Remediation != "" {
			props["remediation"] = f.Remediation
		}
		if f.Evidence != nil && f.Evidence.SHA256 != "" {
			props["evidence_sha256"] = f.Evidence.SHA256
		}
		results = append(results, sarifResult{
			RuleID: key, RuleIndex: idx, Level: sarifLevel(f.Severity),
			Message: sarifMessage{Text: msg}, Locations: []sarifLocation{loc}, Properties: props,
		})
	}
	log := sarifLog{
		Schema:  "https://json.schemastore.org/sarif-2.1.0.json",
		Version: "2.1.0",
		Runs: []sarifRun{{
			Tool: sarifTool{Driver: sarifDriver{
				Name: "Hackbot", Version: Version,
				InformationURI: "https://github.com/dhinesh2411/hackbot",
				Rules:          rules,
			}},
			Results: results,
		}},
	}
	body, err := json.MarshalIndent(log, "", "  ")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal_error", "sarif encode failed", nil)
		return
	}
	w.Header().Set("Content-Type", "application/sarif+json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="hackbot-task-%s.sarif"`, taskID))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
