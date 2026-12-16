package httpapi

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	htmltemplate "html/template"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/dhinesh2411/hackbot/internal/model"
	"github.com/dhinesh2411/hackbot/internal/store"
)

//go:embed assets/tcs-logo.png
var reportLogo []byte

func tcsLogoDataURI() htmltemplate.URL {
	return htmltemplate.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(reportLogo))
}

type reportAnnotation struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Label string  `json:"label"`
	Color string  `json:"color"`
}

type reportFinding struct {
	Number          string
	Title           string
	Severity        string
	SeverityLabel   string
	CVSS            string
	CVSSVector      string
	CWE             string
	VRT             string
	Status          string
	Verification    string
	Verified        bool
	URL             string
	Method          string
	Description     string
	Impact          string
	Steps           []string
	StepsHTML       htmltemplate.HTML
	Curl            string
	Remediation     string
	References      string
	Techniques      htmltemplate.HTML
	TaskGoal        string
	SHA             string
	ScreenshotURI   htmltemplate.URL
	AnnotationsHTML htmltemplate.HTML
	HasScreenshot   bool
	EvidenceSummary htmltemplate.HTML
}

type reportTaskSummary struct {
	ID       string
	Goal     string
	Status   string
	Findings int
}

type reportData struct {
	Product      string
	Client       string
	Title        string
	Date         string
	Project      string
	Version      string
	Generated    string
	Logo         htmltemplate.URL
	Scope        htmltemplate.HTML
	Tasks        []reportTaskSummary
	Findings     []reportFinding
	Counts       map[string]int
	Total        int
	Verified     int
	AssetsTotal  int64
	AssetsTested int64
	CoveragePct  float64
	Print        bool
	IsTaskReport bool
	Interim      bool
	Partial      bool
	StatusLabel  string
	StatusDetail string
	MatrixTotal  int
	MatrixTested int
	MatrixPct    float64
}

func (s *Server) reportHTML(w http.ResponseWriter, r *http.Request) {
	taskID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	task, err := s.store.GetTask(r.Context(), taskID)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	eng, err := s.store.GetEngagement(r.Context(), task.EngagementID)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	data, err := s.buildReportData(r.Context(), eng, []model.Task{*task}, true)
	if err != nil {
		s.storeErr(w, err, "report")
		return
	}
	data.Print = r.URL.Query().Get("print") == "1"
	s.renderReportHTML(w, r, data, fmt.Sprintf("hackbot-task-%s.html", taskID))
}

func (s *Server) engagementReportHTML(w http.ResponseWriter, r *http.Request) {
	engID, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	eng, err := s.store.GetEngagement(r.Context(), engID)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	tasks, _, err := s.store.ListTasks(r.Context(), store.TaskFilter{EngagementID: &engID, Limit: 500})
	if err != nil {
		s.storeErr(w, err, "tasks")
		return
	}
	data, err := s.buildReportData(r.Context(), eng, tasks, false)
	if err != nil {
		s.storeErr(w, err, "report")
		return
	}
	data.Print = r.URL.Query().Get("print") == "1"
	s.renderReportHTML(w, r, data, fmt.Sprintf("hackbot-engagement-%s.html", engID))
}

func (s *Server) findingReportHTML(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	f, err := s.store.GetFinding(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "finding")
		return
	}
	task, err := s.store.GetTask(r.Context(), f.TaskID)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	eng, err := s.store.GetEngagement(r.Context(), task.EngagementID)
	if err != nil {
		s.storeErr(w, err, "engagement")
		return
	}
	data, err := s.buildReportData(r.Context(), eng, []model.Task{*task}, true)
	if err != nil {
		s.storeErr(w, err, "report")
		return
	}
	// Keep only the requested finding for the single-finding export.
	filtered := make([]reportFinding, 0, 1)
	for _, rf := range data.Findings {
		if strings.HasSuffix(rf.URL, f.Path) && rf.Title == f.Title {
			filtered = append(filtered, rf)
		}
	}
	if len(filtered) == 0 && len(data.Findings) > 0 {
		filtered = data.Findings[:1]
	}
	data.Findings = filtered
	data.Total = len(filtered)
	data.Print = r.URL.Query().Get("print") == "1"
	s.renderReportHTML(w, r, data, fmt.Sprintf("hackbot-finding-%s.html", id))
}

func (s *Server) buildReportData(ctx context.Context, eng *model.Engagement, tasks []model.Task, isTask bool) (*reportData, error) {
	data := &reportData{
		Product:      "Hackbot " + Version,
		Client:       eng.Name,
		Title:        "Security Assessment Findings Report",
		Date:         time.Now().UTC().Format("January 2, 2006"),
		Project:      eng.ID.String()[:8],
		Version:      "1.0",
		Generated:    time.Now().UTC().Format(time.RFC3339),
		Logo:         tcsLogoDataURI(),
		Counts:       map[string]int{},
		Scope:        formatScopeForReport(eng.ScopeRules),
		IsTaskReport: isTask,
	}
	totalAssets, testedAssets, _ := s.store.AssetCoverageSummary(ctx, eng.ID)
	data.AssetsTotal, data.AssetsTested = totalAssets, testedAssets
	if totalAssets > 0 {
		data.CoveragePct = float64(testedAssets) / float64(totalAssets) * 100
	}
	if mm, err := s.store.CoverageMatrixSummary(ctx, eng.ID, 1); err == nil {
		data.MatrixTotal, data.MatrixTested = mm.Total, mm.Tested
		if mm.Total > 0 {
			data.MatrixPct = float64(mm.Tested) / float64(mm.Total) * 100
		}
	}
	for _, t := range tasks {
		switch t.Status {
		case "completed":
		case "cancelled", "failed", "stalled":
			data.Partial = true
		default:
			data.Interim = true
		}
	}
	if (totalAssets > 0 && data.CoveragePct < 99.9) || (data.MatrixTotal > 0 && data.MatrixPct < 99.9) {
		data.Partial = true
	}
	data.StatusLabel = "FINAL REPORT"
	if data.Interim {
		data.StatusLabel = "INTERIM REPORT"
	} else if data.Partial {
		data.StatusLabel = "PARTIAL COVERAGE REPORT"
	}
	statusBits := []string{}
	if len(tasks) > 0 {
		if isTask {
			statusBits = append(statusBits, "task status: "+tasks[0].Status)
		} else {
			done := 0
			for _, t := range tasks {
				if t.Status == "completed" {
					done++
				}
			}
			statusBits = append(statusBits, fmt.Sprintf("tasks completed: %d/%d", done, len(tasks)))
		}
	}
	if isTask && len(tasks) > 0 {
		t := tasks[0]
		if t.BudgetTokens > 0 {
			statusBits = append(statusBits, fmt.Sprintf("token budget used: %.1f%%", float64(t.TokensUsed)/float64(t.BudgetTokens)*100))
		}
		if t.BudgetTurns > 0 {
			statusBits = append(statusBits, fmt.Sprintf("turn budget used: %.1f%%", float64(t.TurnsUsed)/float64(t.BudgetTurns)*100))
		}
	}
	statusBits = append(statusBits, fmt.Sprintf("asset coverage: %.1f%% (%d/%d)", data.CoveragePct, data.AssetsTested, data.AssetsTotal))
	if data.MatrixTotal > 0 {
		statusBits = append(statusBits, fmt.Sprintf("matrix tested: %.1f%% (%d/%d)", data.MatrixPct, data.MatrixTested, data.MatrixTotal))
	}
	statusBits = append(statusBits, fmt.Sprintf("findings in this report: %d", data.Total))
	data.StatusDetail = strings.Join(statusBits, " · ")
	for _, t := range tasks {
		fs, err := s.store.ListFindingsWithEvidence(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		evs, _, _ := s.store.ListEvidence(ctx, store.EvidenceFilter{TaskID: &t.ID, Limit: 500})
		data.Tasks = append(data.Tasks, reportTaskSummary{
			ID: t.ID.String()[:8], Goal: t.Goal, Status: t.Status, Findings: len(fs),
		})
		for _, f := range fs {
			rf := buildReportFinding(ctx, s, eng, t, f, evs, len(data.Findings)+1)
			data.Findings = append(data.Findings, rf)
			data.Counts[f.Severity]++
			data.Total++
			if rf.Verified {
				data.Verified++
			}
		}
	}
	if data.StatusDetail == "" || strings.HasSuffix(data.StatusDetail, "findings in this report: 0") {
		data.StatusDetail = strings.TrimSuffix(data.StatusDetail, "findings in this report: 0") + fmt.Sprintf("findings in this report: %d", data.Total)
	}
	return data, nil
}

func buildReportFinding(ctx context.Context, s *Server, eng *model.Engagement, task model.Task, f model.FindingDetail, taskEvidence []model.Evidence, index int) reportFinding {
	rf := reportFinding{
		Number:        fmt.Sprintf("HB-%03d", index),
		Title:         f.Title,
		Severity:      f.Severity,
		SeverityLabel: strings.Title(f.Severity),
		Status:        f.Status,
		Verification:  f.VerificationStatus,
		Verified:      f.VerificationStatus == "eligible" || f.Status == "verified",
		CWE:           f.CWE,
		VRT:           f.VRT,
		CVSSVector:    f.CVSSVector,
		TaskGoal:      task.Goal,
		Method:        f.Method,
	}
	if f.CVSSScore != nil {
		rf.CVSS = fmt.Sprintf("%.1f", *f.CVSSScore)
	} else {
		rf.CVSS = defaultCVSSForSeverity(f.Severity)
	}
	if rf.CVSSVector == "" {
		rf.CVSSVector = "N/A"
	}
	if rf.CWE == "" {
		rf.CWE = "N/A"
	}
	if rf.VRT == "" {
		rf.VRT = inferVulnClass(f.Title)
	}
	rf.Verification = reportVerificationLabel(f.VerificationStatus, f.Status)
	rf.URL = findingReportURL(f)
	if rf.Method == "" {
		rf.Method = "HTTP"
	}
	poc := map[string]any{}
	if len(f.PoC) > 0 && string(f.PoC) != "null" {
		_ = json.Unmarshal(f.PoC, &poc)
	}
	rf.Description = firstPocText(poc, "description", "summary", "details", "note")
	if rf.Description == "" {
		rf.Description = f.IncidentNotes
	}
	if rf.Description == "" {
		rf.Description = "The finding was recorded by the assessment workflow. Review the evidence and reproduction steps below."
	}
	rf.Impact = firstPocText(poc, "impact", "result", "proof", "consequence")
	steps := pocSteps(poc)
	rf.Curl = generateCurlFromEvidence(f.Evidence)
	if rf.Curl == "" {
		rf.Curl = firstPocText(poc, "curl", "command")
	}
	if len(steps) == 0 && rf.Curl != "" {
		steps = []string{"Send the request below with curl.", "Compare the response with the original evidence.", "Confirm the proof and record the evidence hash."}
	}
	if len(steps) == 0 {
		steps = []string{"Follow the recorded evidence request against the in-scope target.", "Observe the response that proves the issue.", "Capture the response/evidence for verification."}
	}
	rf.Steps = steps
	rf.StepsHTML = stepsHTML(steps)
	rf.Remediation = f.Remediation
	if rf.Remediation == "" {
		rf.Remediation = firstPocText(poc, "remediation", "fix", "recommendation")
	}
	if rf.Remediation == "" {
		rf.Remediation = defaultRemediation(f)
	}
	if f.Evidence != nil {
		rf.SHA = f.Evidence.SHA256
		rf.EvidenceSummary = evidenceSummaryHTML(f.Evidence)
	}
	// Screenshot: prefer the finding's own screenshot evidence, otherwise a
	// matching screenshot from the same task.
	var shot *model.Evidence
	if f.Evidence != nil && strings.EqualFold(f.Evidence.Method, "SCREENSHOT") {
		shot = f.Evidence
	} else {
		for i := range taskEvidence {
			ev := &taskEvidence[i]
			if !strings.EqualFold(ev.Method, "SCREENSHOT") {
				continue
			}
			if f.Endpoint != "" && strings.Contains(strings.ToLower(ev.URL), strings.ToLower(f.Endpoint)) {
				shot = ev
				break
			}
			if f.Path != "" && strings.Contains(strings.ToLower(ev.URL), strings.ToLower(f.Path)) {
				shot = ev
				break
			}
		}
	}
	if shot != nil {
		if uri, ok := screenshotDataURI(shot); ok {
			rf.ScreenshotURI = uri
			rf.HasScreenshot = true
			rf.AnnotationsHTML = annotationsHTML(shot.Annotations)
		}
	}
	rf.Techniques = techniqueLinks(f.TechniqueIDs)
	refs := []string{}
	if rf.CWE != "" && rf.CWE != "N/A" {
		refs = append(refs, "https://cwe.mitre.org/data/definitions/"+strings.TrimPrefix(strings.ToUpper(rf.CWE), "CWE-")+".html")
	}
	if rf.VRT != "" {
		refs = append(refs, "VRT: "+rf.VRT)
	}
	rf.References = strings.Join(refs, " · ")
	_ = ctx
	_ = eng
	_ = s
	return rf
}

func reportVerificationLabel(status, findingStatus string) string {
	if status == "eligible" || findingStatus == "verified" {
		return "2-of-2 verified"
	}
	if status == "failed" {
		return "verification failed"
	}
	return findingStatus
}

func findingReportURL(f model.FindingDetail) string {
	if f.Endpoint != "" {
		u := f.Endpoint
		if f.Path != "" {
			u = strings.TrimRight(u, "/") + "/" + strings.TrimLeft(f.Path, "/")
		}
		return u
	}
	if f.Evidence != nil && f.Evidence.URL != "" {
		return f.Evidence.URL
	}
	return "N/A"
}

func firstPocText(m map[string]any, keys ...string) string {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch x := v.(type) {
		case string:
			if strings.TrimSpace(x) != "" {
				return x
			}
		case []any:
			var parts []string
			for _, it := range x {
				parts = append(parts, fmt.Sprint(it))
			}
			return strings.Join(parts, "\n")
		case map[string]any:
			b, _ := json.MarshalIndent(x, "", "  ")
			return string(b)
		default:
			return fmt.Sprint(x)
		}
	}
	return ""
}

func pocSteps(m map[string]any) []string {
	for _, k := range []string{"steps", "repro", "reproduction", "procedure", "proof_steps"} {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch x := v.(type) {
		case string:
			var out []string
			for _, line := range strings.Split(x, "\n") {
				line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "-"))
				if line != "" {
					out = append(out, line)
				}
			}
			if len(out) > 0 {
				return out
			}
		case []any:
			var out []string
			for _, it := range x {
				out = append(out, strings.TrimSpace(fmt.Sprint(it)))
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	return nil
}

func stepsHTML(steps []string) htmltemplate.HTML {
	var b strings.Builder
	b.WriteString("<ol>")
	for _, s := range steps {
		b.WriteString("<li>")
		b.WriteString(html.EscapeString(s))
		b.WriteString("</li>")
	}
	b.WriteString("</ol>")
	return htmltemplate.HTML(b.String())
}

func screenshotDataURI(ev *model.Evidence) (htmltemplate.URL, bool) {
	if ev == nil || !strings.EqualFold(ev.Method, "SCREENSHOT") {
		return "", false
	}
	var resp struct {
		Body     string `json:"body"`
		Mime     string `json:"mime"`
		Encoding string `json:"encoding"`
	}
	if err := json.Unmarshal(ev.Response, &resp); err != nil || resp.Body == "" {
		return "", false
	}
	mime := resp.Mime
	if mime == "" {
		mime = "image/png"
	}
	return htmltemplate.URL("data:" + mime + ";base64," + resp.Body), true
}

func annotationsHTML(raw json.RawMessage) htmltemplate.HTML {
	var anns []reportAnnotation
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &anns)
	}
	var b strings.Builder
	for i, a := range anns {
		color := a.Color
		if color == "" {
			color = "red"
		}
		label := a.Label
		if label == "" {
			label = fmt.Sprintf("%d", i+1)
		}
		b.WriteString(fmt.Sprintf(`<div class="ann-box ann-%s" style="left:%.4f%%;top:%.4f%%;width:%.4f%%;height:%.4f%%"><span>%s</span></div>`,
			html.EscapeString(color), a.X*100, a.Y*100, a.W*100, a.H*100, html.EscapeString(label)))
	}
	return htmltemplate.HTML(b.String())
}

func evidenceSummaryHTML(ev *model.Evidence) htmltemplate.HTML {
	if ev == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<strong>%s</strong> %s", html.EscapeString(ev.Method), html.EscapeString(ev.URL))
	if ev.StatusCode != nil {
		fmt.Fprintf(&b, " — HTTP %d", *ev.StatusCode)
	}
	if ev.SHA256 != "" {
		fmt.Fprintf(&b, "<br><span class=\"mono\">SHA-256: %s</span>", html.EscapeString(ev.SHA256))
	}
	return htmltemplate.HTML(b.String())
}

func generateCurlFromEvidence(ev *model.Evidence) string {
	if ev == nil || strings.EqualFold(ev.Method, "SCREENSHOT") {
		return ""
	}
	var sr storedHTTPRequest
	_ = json.Unmarshal(ev.Request, &sr)
	method := strings.ToUpper(strings.TrimSpace(sr.Method))
	if method == "" {
		method = strings.ToUpper(strings.TrimSpace(ev.Method))
	}
	rawURL := sr.URL
	if rawURL == "" {
		rawURL = ev.URL
	}
	if rawURL == "" || method == "" || method == "SCREENSHOT" {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "curl -sS -X %s '%s'", method, shellSingleQuote(rawURL))
	keys := make([]string, 0, len(sr.Headers))
	for k := range sr.Headers {
		l := strings.ToLower(k)
		if l == "host" || l == "content-length" || l == "connection" || l == "accept-encoding" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, " \\\n  -H '%s: %s'", shellSingleQuote(k), shellSingleQuote(sr.Headers[k]))
	}
	if sr.Multipart != nil {
		for k, v := range sr.Multipart.Fields {
			fmt.Fprintf(&b, " \\\n  -F '%s=%s'", shellSingleQuote(k), shellSingleQuote(v))
		}
		for _, f := range sr.Multipart.Files {
			fmt.Fprintf(&b, " \\\n  -F '%s=@%s;type=%s'", shellSingleQuote(f.Field), shellSingleQuote(f.Filename), shellSingleQuote(f.ContentType))
		}
	} else if sr.BodyB64 != "" {
		fmt.Fprintf(&b, " \\\n  --data-binary @payload.bin")
	} else if len(sr.Body) > 0 && string(sr.Body) != "null" {
		var s string
		if json.Unmarshal(sr.Body, &s) == nil {
			if s != "" {
				fmt.Fprintf(&b, " \\\n  --data-binary '%s'", shellSingleQuote(s))
			}
		}
	}
	return b.String()
}

func shellSingleQuote(s string) string {
	return strings.ReplaceAll(s, "'", "'\\''")
}

func defaultCVSSForSeverity(sev string) string {
	switch strings.ToLower(sev) {
	case "critical":
		return "9.0–10.0"
	case "high":
		return "7.0–8.9"
	case "medium":
		return "4.0–6.9"
	case "low":
		return "0.1–3.9"
	default:
		return "N/A"
	}
}

func defaultRemediation(f model.FindingDetail) string {
	hay := strings.ToLower(f.VulnerabilityClass + " " + f.Title + " " + f.VRT)
	switch {
	case strings.Contains(hay, "idor") || strings.Contains(hay, "bola") || strings.Contains(hay, "object"):
		return "Enforce object-level authorization on every request: derive the object owner from the authenticated session and deny access when the caller does not own the object. Test with multiple roles and cross-tenant IDs."
	case strings.Contains(hay, "bfla") || strings.Contains(hay, "function-level") || strings.Contains(hay, "admin"):
		return "Enforce function-level authorization server-side on every privileged route/action. Do not rely on hidden UI or client-side role checks; deny by default."
	case strings.Contains(hay, "sql"):
		return "Use parameterized queries/prepared statements, validate input types and apply least-privilege database accounts. Remove verbose SQL errors from responses."
	case strings.Contains(hay, "xss") || strings.Contains(hay, "cross-site"):
		return "Apply context-aware output encoding, sanitize rich-text input and deploy a restrictive Content-Security-Policy. Validate on the server."
	case strings.Contains(hay, "ssrf") || strings.Contains(hay, "request forgery"):
		return "Use an allowlist for outbound destinations, block link-local/private/metadata IPs and do not follow arbitrary redirects. Run outbound fetchers with least privilege."
	case strings.Contains(hay, "command") || strings.Contains(hay, "rce") || strings.Contains(hay, "code execution"):
		return "Avoid shell invocation with user input; use parameterized APIs/allowlists. Run services as an unprivileged user and apply vendor patches."
	case strings.Contains(hay, "path") || strings.Contains(hay, "traversal") || strings.Contains(hay, "lfi"):
		return "Normalize and canonicalize paths, reject traversal sequences and serve files from a strict allowlist outside user-controlled paths."
	case strings.Contains(hay, "upload") || strings.Contains(hay, "file write"):
		return "Restrict uploads by content type and content inspection, store outside the web root, randomize filenames and disable execution in upload directories."
	case strings.Contains(hay, "csrf"):
		return "Require anti-CSRF tokens or strict SameSite cookies for state-changing requests, and verify Origin/Referer."
	case strings.Contains(hay, "auth") || strings.Contains(hay, "jwt") || strings.Contains(hay, "session"):
		return "Enforce strong authentication/session controls, validate tokens server-side, revoke sessions on logout/password change and apply rate limiting/MFA."
	default:
		return "Apply vendor patches, enforce least privilege and validate all input on the server. Add a regression test that reproduces the original proof before closing the finding."
	}
}

func techniqueLinks(raw json.RawMessage) htmltemplate.HTML {
	var ids []string
	_ = json.Unmarshal(raw, &ids)
	if len(ids) == 0 {
		return "—"
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf(`<a href="https://attack.mitre.org/techniques/%s/">%s</a>`, html.EscapeString(id), html.EscapeString(id)))
	}
	if len(parts) == 0 {
		return "—"
	}
	return htmltemplate.HTML(strings.Join(parts, ", "))
}

func formatScopeForReport(raw json.RawMessage) htmltemplate.HTML {
	var rules scopeRulesForReport
	if err := json.Unmarshal(raw, &rules); err != nil {
		return htmltemplate.HTML(html.EscapeString(string(raw)))
	}
	var b strings.Builder
	if len(rules.AllowedDomains) > 0 {
		fmt.Fprintf(&b, "<strong>Allowed domains:</strong> %s<br>", html.EscapeString(strings.Join(rules.AllowedDomains, ", ")))
	}
	if len(rules.AllowedCIDRs) > 0 {
		fmt.Fprintf(&b, "<strong>Allowed CIDRs:</strong> %s<br>", html.EscapeString(strings.Join(rules.AllowedCIDRs, ", ")))
	}
	if len(rules.AllowedPorts) > 0 {
		var ps []string
		for _, p := range rules.AllowedPorts {
			ps = append(ps, fmt.Sprint(p))
		}
		fmt.Fprintf(&b, "<strong>Allowed ports:</strong> %s<br>", html.EscapeString(strings.Join(ps, ", ")))
	}
	if len(rules.AllowedSchemes) > 0 {
		fmt.Fprintf(&b, "<strong>Allowed schemes:</strong> %s<br>", html.EscapeString(strings.Join(rules.AllowedSchemes, ", ")))
	}
	if len(rules.AllowedPathPrefixes) > 0 {
		fmt.Fprintf(&b, "<strong>Allowed path prefixes:</strong> %s<br>", html.EscapeString(strings.Join(rules.AllowedPathPrefixes, ", ")))
	}
	if len(rules.DeniedDomains) > 0 {
		fmt.Fprintf(&b, "<strong>Denied domains:</strong> %s<br>", html.EscapeString(strings.Join(rules.DeniedDomains, ", ")))
	}
	if len(rules.DeniedCIDRs) > 0 {
		fmt.Fprintf(&b, "<strong>Denied CIDRs:</strong> %s<br>", html.EscapeString(strings.Join(rules.DeniedCIDRs, ", ")))
	}
	if b.Len() == 0 {
		return "No scope entries recorded."
	}
	return htmltemplate.HTML(b.String())
}

type scopeRulesForReport struct {
	AllowedDomains      []string `json:"allowed_domains"`
	AllowedCIDRs        []string `json:"allowed_cidrs"`
	AllowedPorts        []int    `json:"allowed_ports"`
	AllowedSchemes      []string `json:"allowed_schemes"`
	AllowedPathPrefixes []string `json:"allowed_path_prefixes"`
	DeniedDomains       []string `json:"denied_domains"`
	DeniedCIDRs         []string `json:"denied_cidrs"`
}

func (s *Server) renderReportHTML(w http.ResponseWriter, r *http.Request, data *reportData, filename string) {
	var buf bytes.Buffer
	if err := reportHTMLTemplate.Execute(&buf, data); err != nil {
		http.Error(w, "report render failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

var reportHTMLTemplate = htmltemplate.Must(htmltemplate.New("report").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>{{.Client}} — {{.Title}}</title>
<style>
  :root { --ink:#172033; --muted:#586174; --line:#d8dde7; --tcs:#0b2a6f; --accent:#b42318; --bg:#f4f6fa; }
  * { box-sizing: border-box; }
  body { margin:0; padding:0 0 40px; background:var(--bg); color:var(--ink); font-family: Arial, Helvetica, sans-serif; font-size: 11.5pt; line-height:1.5; }
  .toolbar { position:sticky; top:0; z-index:10; display:flex; gap:10px; align-items:center; justify-content:flex-end; padding:10px 18px; background:#0b1220; color:#fff; }
  .toolbar button { background:#e23b4c; color:#fff; border:0; border-radius:6px; padding:8px 14px; font-weight:700; cursor:pointer; }
  .toolbar .muted { color:#9aa7bd; margin-right:auto; font-size:10pt; }
  .page { max-width: 980px; margin: 26px auto; background:#fff; padding: 38px 48px; box-shadow: 0 4px 24px rgba(15,23,42,.12); }
  .cover { min-height: 760px; display:flex; flex-direction:column; }
  .cover-logo { height: 46px; width:auto; align-self:flex-start; }
  .cover .conf { margin-top: 46px; letter-spacing:.08em; font-weight:700; color:var(--accent); }
  .status-banner { margin-top: 18px; display:inline-block; padding:6px 12px; border-radius:5px; font-weight:800; letter-spacing:.08em; font-size:10pt; }
  .status-banner.interim { background:#fff7e6; color:#92400e; border:1px solid #d97706; }
  .status-banner.partial { background:#eff8ff; color:#175cd3; border:1px solid #84caff; }
  .status-banner.final { background:#ecfdf3; color:#067647; border:1px solid #75e0a7; }
  .status-detail { font-size:10pt; color:var(--muted); margin-top:8px; }
  .cover h1 { font-size: 40px; margin: 8px 0 0; letter-spacing:.02em; }
  .cover h2 { font-size: 22px; font-weight:600; margin: 6px 0 22px; color:var(--muted); }
  .cover .prepared { margin-top: 18px; font-size: 13pt; }
  .cover table { margin-top: 46px; border-collapse:collapse; width: 420px; font-size: 11pt; }
  .cover td { border-top:1px solid var(--line); padding:8px 4px; }
  .cover td:first-child { color:var(--muted); width:120px; }
  .section { margin-top: 34px; }
  h1 { font-size: 21px; margin: 0 0 12px; padding-bottom:8px; border-bottom: 2px solid var(--tcs); display:flex; align-items:center; gap:10px; }
  h2 { font-size: 16px; margin: 22px 0 8px; }
  h3 { font-size: 12.5px; margin: 16px 0 6px; text-transform: uppercase; letter-spacing:.06em; color:var(--tcs); }
  p { margin: 6px 0 10px; }
  .mini-logo { height: 22px; width:auto; }
  .muted { color: var(--muted); }
  .mono, code, pre { font-family: "DejaVu Sans Mono", Consolas, monospace; font-size: 9.5pt; }
  pre { background:#0f172a; color:#e6edf7; padding:12px 14px; border-radius:7px; overflow:auto; white-space:pre-wrap; word-break:break-word; }
  .notice { border-left: 4px solid #d97706; background:#fff7e6; padding:9px 12px; border-radius:4px; margin:10px 0; font-size:10.5pt; }
  .badge { display:inline-block; border-radius:999px; padding:3px 9px; font-size:8.8pt; font-weight:700; border:1px solid var(--line); margin-right:6px; }
  .b-critical { background:#7f1d1d; color:#fff; border-color:#7f1d1d; }
  .b-high { background:#b42318; color:#fff; border-color:#b42318; }
  .b-medium { background:#b54708; color:#fff; border-color:#b54708; }
  .b-low { background:#344054; color:#fff; border-color:#344054; }
  .b-info { background:#475467; color:#fff; border-color:#475467; }
  .b-ok { background:#067647; color:#fff; border-color:#067647; }
  .b-muted { background:#f2f4f7; color:#344054; }
  table { border-collapse: collapse; width:100%; margin: 10px 0; font-size:10.2pt; }
  th, td { border:1px solid var(--line); padding:7px 8px; text-align:left; vertical-align:top; }
  th { background:#eef2f8; font-weight:700; }
  .finding { margin-top: 26px; padding-top: 4px; }
  .finding-head { display:flex; align-items:center; gap:10px; flex-wrap:wrap; border-bottom:1px solid var(--line); padding-bottom:8px; margin-bottom:10px; }
  .finding-head h2 { margin:0; font-size:17px; flex:1; }
  .fid { font-family:monospace; font-weight:700; color:var(--tcs); }
  .meta-table td:first-child { width:160px; color:var(--muted); background:#fafbfc; }
  .shot-wrap { position:relative; display:inline-block; max-width:100%; border:1px solid var(--line); background:#fff; }
  .shot-wrap img { display:block; max-width:100%; height:auto; }
  .anns { position:absolute; inset:0; }
  .ann-box { position:absolute; border:2px solid #e23b4c; background:rgba(226,59,76,.08); box-sizing:border-box; }
  .ann-box span { position:absolute; top:-1.45em; left:-2px; background:#e23b4c; color:#fff; font-size:8.5pt; font-weight:700; padding:1px 5px; white-space:nowrap; border-radius:2px; }
  .ann-amber { border-color:#d97706; background:rgba(217,119,6,.10); } .ann-amber span { background:#d97706; }
  .ann-cyan { border-color:#0e7090; background:rgba(14,112,144,.10); } .ann-cyan span { background:#0e7090; }
  .ann-green { border-color:#067647; background:rgba(6,118,71,.10); } .ann-green span { background:#067647; }
  .ann-blue { border-color:#175cd3; background:rgba(23,92,211,.10); } .ann-blue span { background:#175cd3; }
  figure { margin: 12px 0; }
  figcaption { font-size: 9.5pt; color:var(--muted); margin-top: 6px; }
  ol { margin: 6px 0 10px 22px; padding:0; } li { margin: 3px 0; }
  .summary-cards { display:flex; gap:8px; flex-wrap:wrap; margin: 12px 0; }
  .summary-card { border:1px solid var(--line); border-radius:7px; padding:8px 12px; min-width:86px; background:#fafbfc; }
  .summary-card strong { display:block; font-size:18px; }
  .refs { color:var(--muted); font-size:9.5pt; overflow-wrap:anywhere; }
  .footer { margin-top: 30px; border-top:1px solid var(--line); padding-top:10px; color:var(--muted); font-size:9pt; display:flex; justify-content:space-between; }
  a { color:#175cd3; }
  @media print {
    body { background:#fff; padding:0; font-size:10.5pt; }
    .no-print { display:none !important; }
    .page { max-width:none; margin:0; padding:0; box-shadow:none; }
    .page-break { break-before: page; }
    .finding { break-inside: avoid-page; }
    .shot-wrap { break-inside: avoid; }
    a { color:inherit; text-decoration:none; }
  }
</style>
</head>
<body>
<div class="toolbar no-print">
  <span class="muted">TCS · Business Confidential · HTML report — use Print / Save as PDF</span>
  <button onclick="window.print()">Print / Save as PDF</button>
</div>
<main class="page">
  <section class="cover">
    <img class="cover-logo" src="{{.Logo}}" alt="TCS logo">
    <div class="conf">BUSINESS CONFIDENTIAL</div>
    {{if .Interim}}<div class="status-banner interim">INTERIM REPORT — SCAN IN PROGRESS</div>{{else if .Partial}}<div class="status-banner partial">PARTIAL COVERAGE REPORT</div>{{else}}<div class="status-banner final">FINAL REPORT</div>{{end}}
    <h1>{{.Client}}</h1>
    <h2>{{if .Interim}}Interim Security Assessment Findings Report{{else if .Partial}}Partial Security Assessment Findings Report{{else}}Security Assessment Findings Report{{end}}</h2>
    <div class="prepared">Prepared by <strong>TCS</strong> Security Assessment Team</div>
    <p class="status-detail">{{.StatusDetail}}</p>
    <table>
      <tr><td>Date</td><td>{{.Date}}</td></tr>
      <tr><td>Project</td><td>{{.Project}}</td></tr>
      <tr><td>Version</td><td>{{.Version}}</td></tr>
      <tr><td>Prepared for</td><td>{{.Client}}</td></tr>
      <tr><td>Prepared by</td><td>TCS Security Assessment Team</td></tr>
    </table>
  </section>

  <section class="section page-break">
    <h1><img class="mini-logo" src="{{.Logo}}" alt=""> Confidentiality Statement</h1>
    <p>This document is the exclusive property of {{.Client}} and TCS. It contains proprietary and confidential information. Duplication, redistribution, or use of this material is prohibited without the prior written consent of {{.Client}} and TCS.</p>
    <p>{{.Client}} may share this document with auditors under non-disclosure agreements to demonstrate penetration-test or assessment requirement compliance.</p>
  </section>

  <section class="section">
    <h1><img class="mini-logo" src="{{.Logo}}" alt=""> Disclaimer</h1>
    <p>A security assessment is a snapshot in time. The findings and recommendations reflect the information gathered during the assessment and not any changes or modifications made afterward.</p>
    <p>Time-limited engagements do not allow for a full evaluation of all security controls. TCS prioritized the assessment to identify the weakest security controls an attacker would exploit. TCS recommends that {{.Client}} review the findings and remediation guidance and conduct regular retesting.</p>
  </section>

  <section class="section">
    <h1><img class="mini-logo" src="{{.Logo}}" alt=""> Contact Information</h1>
    <table>
      <tr><th>Role</th><th>Organization</th><th>Details</th></tr>
      <tr><td>Assessment Team</td><td>TCS</td><td>TCS Security Assessment Team</td></tr>
      <tr><td>Client Contact</td><td>{{.Client}}</td><td>Security and compliance stakeholders</td></tr>
    </table>
  </section>

  <section class="section">
    <h1><img class="mini-logo" src="{{.Logo}}" alt=""> Assessment Overview</h1>
    <p>TCS performed an authorized security assessment for {{.Client}}. The assessment followed a structured workflow: planning, discovery, attack/validation and reporting. The Hackbot platform enforced scope and approval rules for every tool call and recorded evidence for every finding.</p>
    <p>This report documents the findings, evidence, reproduction steps, severity/CVSS, verification status and remediation guidance.</p>
  </section>

  <section class="section">
    <h1><img class="mini-logo" src="{{.Logo}}" alt=""> Scope</h1>
    <p>{{.Scope}}</p>
    <p class="muted">All testing was limited to the authorized scope above. Out-of-scope targets were blocked at the tool gate.</p>
  </section>

  <section class="section page-break">
    <h1><img class="mini-logo" src="{{.Logo}}" alt=""> Finding Severity Ratings</h1>
    <table>
      <tr><th>Severity</th><th>CVSS V3 Score Range</th><th>Definition</th></tr>
      <tr><td>Critical</td><td>9.0–10.0</td><td>Exploitation is straightforward and usually results in system/network compromise or high-impact data exposure.</td></tr>
      <tr><td>High</td><td>7.0–8.9</td><td>Exploitation is more difficult but could cause elevated access or significant data exposure.</td></tr>
      <tr><td>Medium</td><td>4.0–6.9</td><td>Vulnerabilities exist but require additional conditions or have limited impact.</td></tr>
      <tr><td>Low</td><td>0.1–3.9</td><td>Vulnerabilities are difficult to exploit but reduce the organization's security posture.</td></tr>
      <tr><td>Informational</td><td>N/A</td><td>No direct vulnerability; additional information or hardening guidance.</td></tr>
    </table>
    <h3>Risk Factors</h3>
    <p><strong>Likelihood</strong> measures the potential of a vulnerability being exploited based on difficulty, available tools and attacker skill. <strong>Impact</strong> measures the effect on confidentiality, integrity, availability, reputation and finances.</p>
  </section>

  <section class="section page-break">
    <h1><img class="mini-logo" src="{{.Logo}}" alt=""> Executive Summary</h1>
    {{if or .Interim .Partial}}<div class="notice"><strong>{{.StatusLabel}}.</strong> This report was generated before the assessment reached 100% completion. {{.StatusDetail}}. Findings reflect evidence captured by {{.Generated}}; rerun the report later for the final state.</div>{{end}}
    <p>TCS assessed {{.Client}} and recorded {{.Total}} finding(s). {{.Verified}} finding(s) are 2-of-2 verified with replayable evidence.</p>
    <div class="summary-cards">
      <div class="summary-card"><span class="muted">Critical</span><strong>{{index .Counts "critical"}}</strong></div>
      <div class="summary-card"><span class="muted">High</span><strong>{{index .Counts "high"}}</strong></div>
      <div class="summary-card"><span class="muted">Medium</span><strong>{{index .Counts "medium"}}</strong></div>
      <div class="summary-card"><span class="muted">Low</span><strong>{{index .Counts "low"}}</strong></div>
      <div class="summary-card"><span class="muted">Info</span><strong>{{index .Counts "info"}}</strong></div>
      <div class="summary-card"><span class="muted">Assets tested</span><strong>{{.AssetsTested}}/{{.AssetsTotal}}</strong></div>
      <div class="summary-card"><span class="muted">Matrix tested</span><strong>{{printf "%.0f" .MatrixPct}}%</strong></div>
    </div>
    <p>Coverage snapshot: {{printf "%.1f" .CoveragePct}}% of known assets have been tested. The technical findings below provide endpoint/URL, evidence, annotated PoC screenshots when available, reproduction steps, CVSS and remediation.</p>
  </section>

  <section class="section page-break">
    <h1><img class="mini-logo" src="{{.Logo}}" alt=""> Vulnerability Summary &amp; Report Card</h1>
    {{if .Findings}}
    <table>
      <tr><th>Finding ID</th><th>Vulnerability</th><th>Severity</th><th>CVSS</th><th>Status</th></tr>
      {{range .Findings}}
      <tr><td class="fid">{{.Number}}</td><td>{{.Title}}</td><td><span class="badge b-{{.Severity}}">{{.SeverityLabel}}</span></td><td>{{.CVSS}}</td><td>{{.Verification}}</td></tr>
      {{end}}
    </table>
    {{else}}<p class="muted">No findings recorded.</p>{{end}}
  </section>

  <section class="section page-break">
    <h1><img class="mini-logo" src="{{.Logo}}" alt=""> Technical Findings</h1>
    {{if not .Findings}}<p class="muted">No findings recorded.</p>{{end}}
    {{range .Findings}}
    <article class="finding page-break">
      <div class="finding-head">
        <span class="fid">{{.Number}}</span>
        <h2>{{.Title}}</h2>
        <span class="badge b-{{.Severity}}">{{.SeverityLabel}}</span>
        <span class="badge b-ok">{{.Verification}}</span>
      </div>
      <table class="meta-table">
        <tr><td>URL / Endpoint</td><td class="mono">{{.URL}}</td></tr>
        <tr><td>Method</td><td>{{.Method}}</td></tr>
        <tr><td>CVSS</td><td>{{.CVSS}} · {{.CVSSVector}}</td></tr>
        <tr><td>CWE / VRT</td><td>{{.CWE}} · {{.VRT}}</td></tr>
        <tr><td>ATT&amp;CK</td><td>{{.Techniques}}</td></tr>
        <tr><td>Finding status</td><td>{{.Status}}</td></tr>
        {{if .SHA}}<tr><td>Evidence SHA-256</td><td class="mono">{{.SHA}}</td></tr>{{end}}
      </table>
      <h3>Description</h3>
      <p>{{.Description}}</p>
      {{if .Impact}}<h3>Impact</h3><p>{{.Impact}}</p>{{end}}
      <h3>Proof / Evidence</h3>
      {{if .HasScreenshot}}
      <figure>
        <div class="shot-wrap">
          <img src="{{.ScreenshotURI}}" alt="PoC screenshot for {{.Title}}">
          <div class="anns">{{.AnnotationsHTML}}</div>
        </div>
        <figcaption>Figure {{.Number}}: {{.Title}} — annotated proof screenshot.</figcaption>
      </figure>
      {{else}}
      <div class="notice"><strong>No screenshot attached.</strong> Capture a screenshot with the Playwright browser tool and annotate it in the Evidence viewer; the annotated image will appear here on the next export.</div>
      {{end}}
      {{if .EvidenceSummary}}<p class="muted">{{.EvidenceSummary}}</p>{{end}}
      <h3>Steps to Reproduce</h3>
      {{.StepsHTML}}
      {{if .Curl}}<h3>Human-readable PoC (curl)</h3><pre>{{.Curl}}</pre>{{end}}
      <h3>Remediation / Fixing</h3>
      <p>{{.Remediation}}</p>
      {{if .References}}<p class="refs">References: {{.References}}</p>{{end}}
    </article>
    {{end}}
  </section>

  <div class="footer">
    <span><strong>TCS</strong> · {{.Client}} · Business Confidential</span>
    <span>Generated by {{.Product}} at {{.Generated}}</span>
  </div>
</main>
<script>
  if (location.search.indexOf('print=1') >= 0) {
    window.addEventListener('load', function () { setTimeout(function () { window.print(); }, 500); });
  }
</script>
</body>
</html>`))

func (s *Server) findingPoC(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUUIDParam(w, r, "id")
	if !ok {
		return
	}
	f, err := s.store.GetFinding(r.Context(), id)
	if err != nil {
		s.storeErr(w, err, "finding")
		return
	}
	task, err := s.store.GetTask(r.Context(), f.TaskID)
	if err != nil {
		s.storeErr(w, err, "task")
		return
	}
	eng, _ := s.store.GetEngagement(r.Context(), task.EngagementID)
	var ev *model.Evidence
	if f.EvidenceID != nil {
		ev, _ = s.store.GetEvidence(r.Context(), *f.EvidenceID)
	}
	fd := model.FindingDetail{Finding: *f, Evidence: ev}
	rf := buildReportFinding(r.Context(), s, eng, *task, fd, nil, 1)
	writeJSON(w, http.StatusOK, map[string]any{
		"finding_id": f.ID, "url": rf.URL, "method": rf.Method,
		"cvss": rf.CVSS, "cvss_vector": rf.CVSSVector,
		"description": rf.Description, "impact": rf.Impact,
		"steps": rf.Steps, "curl": rf.Curl, "remediation": rf.Remediation,
		"verification": rf.Verification, "verified": rf.Verified,
	})
}
