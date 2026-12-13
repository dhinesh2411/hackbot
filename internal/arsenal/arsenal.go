// Package arsenal exposes the bundled red-team operations catalog generated
// from JoasASantos/Awesome-Red-Team-Operations plus featured projects. It is
// reference data only: nothing in this package executes a tool.
package arsenal

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
)

//go:embed data/arsenal.json
var raw []byte

// Item is one catalog entry.
type Item struct {
	Slug          string   `json:"slug"`
	Name          string   `json:"name"`
	Category      string   `json:"category"`
	CategoryLabel string   `json:"category_label"`
	Section       int      `json:"section"`
	Subcategory   string   `json:"subcategory"`
	Phase         string   `json:"phase"`
	Kind          string   `json:"kind"`
	Adapter       string   `json:"adapter"` // native | external | reference
	ToolSlug      string   `json:"tool_slug"`
	RegistryTier  int      `json:"registry_tier"`
	RiskTier      string   `json:"risk_tier"`
	Description   string   `json:"description"`
	URL           string   `json:"url"`
	Tags          []string `json:"tags"`
	Techniques    []string `json:"techniques"`
	Source        string   `json:"source"`
}

type catalog struct {
	Version   int    `json:"version"`
	Source    string `json:"source"`
	Generated string `json:"generated"`
	Items     []Item `json:"items"`
}

var (
	once   sync.Once
	items  []Item
	bySlug map[string]Item
	meta   catalog
)

func load() {
	once.Do(func() {
		if err := json.Unmarshal(raw, &meta); err != nil {
			panic("arsenal: invalid bundled catalog: " + err.Error())
		}
		items = meta.Items
		bySlug = make(map[string]Item, len(items))
		for i := range items {
			bySlug[items[i].Slug] = items[i]
		}
	})
}

// All returns every catalog entry in display order.
func All() []Item {
	load()
	out := make([]Item, len(items))
	copy(out, items)
	return out
}

// Get looks up one entry by slug.
func Get(slug string) (Item, bool) {
	load()
	it, ok := bySlug[strings.ToLower(strings.TrimSpace(slug))]
	return it, ok
}

// Source returns the catalog provenance line.
func Source() string {
	load()
	return meta.Source
}

// Filter selects catalog entries. Query is a case-insensitive substring match
// across name, description, tags, subcategory and URL.
type Filter struct {
	Query      string
	Category   string
	Phase      string
	Kind       string
	Adapter    string
	NativeOnly bool
	Limit      int
	Offset     int
}

// Filtered applies f and returns the page plus the total before pagination.
func Filtered(f Filter) ([]Item, int) {
	load()
	q := strings.ToLower(strings.TrimSpace(f.Query))
	category := strings.ToLower(strings.TrimSpace(f.Category))
	phase := strings.ToLower(strings.TrimSpace(f.Phase))
	kind := strings.ToLower(strings.TrimSpace(f.Kind))
	adapter := strings.ToLower(strings.TrimSpace(f.Adapter))
	out := make([]Item, 0, 64)
	for _, it := range items {
		if category != "" && it.Category != category {
			continue
		}
		if phase != "" && it.Phase != phase {
			continue
		}
		if kind != "" && it.Kind != kind {
			continue
		}
		if adapter != "" && it.Adapter != adapter {
			continue
		}
		if f.NativeOnly && it.Adapter != "native" {
			continue
		}
		if q != "" && !match(it, q) {
			continue
		}
		out = append(out, it)
	}
	total := len(out)
	limit := f.Limit
	if limit <= 0 {
		limit = 60
	}
	if limit > 500 {
		limit = 500
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	if f.Offset >= len(out) {
		return []Item{}, total
	}
	end := f.Offset + limit
	if end > len(out) {
		end = len(out)
	}
	return out[f.Offset:end], total
}

func match(it Item, q string) bool {
	if strings.Contains(strings.ToLower(it.Name), q) ||
		strings.Contains(strings.ToLower(it.Description), q) ||
		strings.Contains(strings.ToLower(it.Subcategory), q) ||
		strings.Contains(strings.ToLower(it.URL), q) ||
		strings.Contains(strings.ToLower(it.ToolSlug), q) {
		return true
	}
	for _, t := range it.Tags {
		if strings.Contains(strings.ToLower(t), q) {
			return true
		}
	}
	for _, t := range it.Techniques {
		if strings.EqualFold(t, q) {
			return true
		}
	}
	return false
}

// Facet is one counted bucket.
type Facet struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
	Count int    `json:"count"`
}

// Facets summarizes the whole catalog for filter UIs.
type Facets struct {
	Total      int     `json:"total"`
	Categories []Facet `json:"categories"`
	Phases     []Facet `json:"phases"`
	Kinds      []Facet `json:"kinds"`
	Adapters   []Facet `json:"adapters"`
	Native     int     `json:"native"`
}

func FacetsFor() Facets {
	load()
	cats := map[string]int{}
	labels := map[string]string{}
	phases := map[string]int{}
	kinds := map[string]int{}
	adapters := map[string]int{}
	native := 0
	for _, it := range items {
		cats[it.Category]++
		labels[it.Category] = it.CategoryLabel
		phases[it.Phase]++
		kinds[it.Kind]++
		adapters[it.Adapter]++
		if it.Adapter == "native" {
			native++
		}
	}
	return Facets{
		Total:      len(items),
		Categories: facetsFrom(cats, labels),
		Phases:     facetsFrom(phases, nil),
		Kinds:      facetsFrom(kinds, nil),
		Adapters:   facetsFrom(adapters, nil),
		Native:     native,
	}
}

func facetsFrom(counts map[string]int, labels map[string]string) []Facet {
	out := make([]Facet, 0, len(counts))
	for v, n := range counts {
		f := Facet{Value: v, Count: n}
		if labels != nil {
			f.Label = labels[v]
		}
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count == out[j].Count {
			return out[i].Value < out[j].Value
		}
		return out[i].Count > out[j].Count
	})
	return out
}

// ── adversary templates ─────────────────────────────────────────────────────

// PhaseTemplate is one phase of a reusable adversary-emulation template.
type PhaseTemplate struct {
	Phase      string   `json:"phase"`
	Goal       string   `json:"goal"`
	Techniques []string `json:"technique_ids"`
	Categories []string `json:"categories"`
	ToolSlugs  []string `json:"tool_slugs"`
}

// Template is an adversary profile / operation template.
type Template struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Match       []string        `json:"-"`
	Phases      []PhaseTemplate `json:"phases"`
}

var templates = []Template{
	{
		ID: "web-blackbox", Name: "Web black-box",
		Description: "External web/API assessment: recon, exposed service, web exploitation, privilege escalation and objective proof.",
		Match:       []string{"web", "api", "blackbox", "black-box", "external"},
		Phases: []PhaseTemplate{
			{Phase: "recon", Goal: "Map the external attack surface and fingerprint the web stack", Techniques: []string{"T1595", "T1590"}, Categories: []string{"reconnaissance-osint", "network-wireless-hardware-ot"}, ToolSlugs: []string{"nmap", "subfinder", "httpx", "katana"}},
			{Phase: "initial_access", Goal: "Find and validate one least-invasive web/API entry point", Techniques: []string{"T1190", "T1059"}, Categories: []string{"web-app", "api-graphql-mobile", "initial-access"}, ToolSlugs: []string{"nuclei", "ffuf", "sqlmap", "dalfox"}},
			{Phase: "execution", Goal: "Turn the entry point into controlled command or data access", Techniques: []string{"T1059"}, Categories: []string{"web-app", "exploit-development"}, ToolSlugs: []string{"commix"}},
			{Phase: "persistence", Goal: "Document any persistence that is explicitly authorized; otherwise skip", Techniques: []string{"T1136"}, Categories: []string{"persistence"}, ToolSlugs: []string{}},
			{Phase: "privilege_escalation", Goal: "Escalate from the web context toward the objective identity", Techniques: []string{"T1068", "T1548"}, Categories: []string{"linux-privesc", "windows-privesc", "credential-access"}, ToolSlugs: []string{}},
			{Phase: "lateral_movement", Goal: "Reach the objective host or service with explicit approval", Techniques: []string{"T1021"}, Categories: []string{"lateral-movement", "pivoting-tunneling"}, ToolSlugs: []string{}},
			{Phase: "objective", Goal: "Prove impact with the minimum approved data and evidence", Techniques: []string{"T1041"}, Categories: []string{"reporting", "credential-access"}, ToolSlugs: []string{}},
		},
	},
	{
		ID: "ad-attack", Name: "Active Directory attack path",
		Description: "AD enumeration, Kerberos/ADCS abuse, privilege escalation, lateral movement and domain objective.",
		Match:       []string{"active directory", "active-directory", "ad ", "adcs", "kerberos", "domain"},
		Phases: []PhaseTemplate{
			{Phase: "recon", Goal: "Enumerate AD users, groups, trusts, ACLs and certificate services", Techniques: []string{"T1590", "T1069"}, Categories: []string{"active-directory", "reconnaissance-osint"}, ToolSlugs: []string{"adstrike"}},
			{Phase: "initial_access", Goal: "Obtain a valid domain identity through an approved vector", Techniques: []string{"T1078", "T1566"}, Categories: []string{"initial-access", "active-directory"}, ToolSlugs: []string{"adstrike"}},
			{Phase: "execution", Goal: "Execute approved tradecraft in the domain context", Techniques: []string{"T1059"}, Categories: []string{"powershell", "active-directory"}, ToolSlugs: []string{}},
			{Phase: "persistence", Goal: "Establish only the persistence explicitly authorized by the ROE", Techniques: []string{"T1136", "T1098"}, Categories: []string{"persistence", "active-directory"}, ToolSlugs: []string{}},
			{Phase: "privilege_escalation", Goal: "Escalate via ADCS, Kerberos or ACL abuse and prove the path", Techniques: []string{"T1558", "T1098", "T1068"}, Categories: []string{"active-directory", "credential-access", "windows-privesc"}, ToolSlugs: []string{"adstrike"}},
			{Phase: "lateral_movement", Goal: "Move to the objective host using approved remote-execution primitives", Techniques: []string{"T1021"}, Categories: []string{"lateral-movement"}, ToolSlugs: []string{}},
			{Phase: "objective", Goal: "Demonstrate domain/objective access with redacted evidence", Techniques: []string{"T1041"}, Categories: []string{"reporting", "active-directory"}, ToolSlugs: []string{}},
		},
	},
	{
		ID: "ai-red-team", Name: "AI / LLM / agentic red team",
		Description: "Prompt injection, model/agent abuse, RAG poisoning, tool invocation and data leakage against authorized AI systems.",
		Match:       []string{"ai", "llm", "agent", "model", "genai", "rag", "prompt"},
		Phases: []PhaseTemplate{
			{Phase: "recon", Goal: "Map the model, system prompt boundaries, tools, RAG corpus and API surface", Techniques: []string{"T1595"}, Categories: []string{"ai-llm-agentic", "reconnaissance-osint"}, ToolSlugs: []string{"pyrit", "giskard-oss", "redteamagent"}},
			{Phase: "initial_access", Goal: "Validate prompt injection, jailbreak or indirect injection", Techniques: []string{"T1190"}, Categories: []string{"ai-llm-agentic"}, ToolSlugs: []string{"pyrit", "giskard-oss"}},
			{Phase: "execution", Goal: "Turn model influence into a controlled tool or data action", Techniques: []string{"T1059"}, Categories: []string{"ai-llm-agentic", "command-control"}, ToolSlugs: []string{"pyrit"}},
			{Phase: "persistence", Goal: "Test whether poisoned context survives sessions; do not persist without approval", Techniques: []string{"T1136"}, Categories: []string{"ai-llm-agentic"}, ToolSlugs: []string{}},
			{Phase: "privilege_escalation", Goal: "Probe excessive agency, tool impersonation and scope bypass", Techniques: []string{"T1068", "T1548"}, Categories: []string{"ai-llm-agentic"}, ToolSlugs: []string{"pyrit", "giskard-oss"}},
			{Phase: "lateral_movement", Goal: "Test cross-tenant or cross-tool reach with approved test accounts", Techniques: []string{"T1021"}, Categories: []string{"ai-llm-agentic"}, ToolSlugs: []string{}},
			{Phase: "objective", Goal: "Prove data leakage or action impact with redacted evidence", Techniques: []string{"T1041"}, Categories: []string{"ai-llm-agentic", "reporting"}, ToolSlugs: []string{}},
		},
	},
	{
		ID: "ransomware-affiliate", Name: "Ransomware affiliate",
		Description: "Exposed-service or phishing initial access, credential access, lateral movement, staging and impact demonstration.",
		Match:       []string{"ransom", "affiliate", "extortion", "impact"},
		Phases: []PhaseTemplate{
			{Phase: "recon", Goal: "Identify internet-exposed entry points and high-value hosts", Techniques: []string{"T1595", "T1590"}, Categories: []string{"reconnaissance-osint"}, ToolSlugs: []string{"nmap", "nuclei"}},
			{Phase: "initial_access", Goal: "Obtain one foothold through the least disruptive approved vector", Techniques: []string{"T1190", "T1566"}, Categories: []string{"initial-access", "web-app"}, ToolSlugs: []string{"nuclei", "ffuf"}},
			{Phase: "execution", Goal: "Establish controlled execution and situational awareness", Techniques: []string{"T1059"}, Categories: []string{"execution", "powershell"}, ToolSlugs: []string{}},
			{Phase: "persistence", Goal: "Persistence only if explicitly authorized; document removal", Techniques: []string{"T1547", "T1136"}, Categories: []string{"persistence"}, ToolSlugs: []string{}},
			{Phase: "privilege_escalation", Goal: "Escalate to domain or cloud identity and collect proof of access", Techniques: []string{"T1003", "T1068"}, Categories: []string{"credential-access", "active-directory", "cloud-red-team"}, ToolSlugs: []string{}},
			{Phase: "lateral_movement", Goal: "Reach the staging/objective host with approved hops only", Techniques: []string{"T1021"}, Categories: []string{"lateral-movement"}, ToolSlugs: []string{}},
			{Phase: "objective", Goal: "Demonstrate impact without encrypting or destroying production data", Techniques: []string{"T1486", "T1041"}, Categories: []string{"reporting"}, ToolSlugs: []string{}},
		},
	},
	{
		ID: "espionage-apt", Name: "Espionage / APT",
		Description: "Stealthy reconnaissance, spearphishing or supply-chain access, persistence, credential access and collection.",
		Match:       []string{"espionage", "apt", "nation", "stealth", "spy"},
		Phases: []PhaseTemplate{
			{Phase: "recon", Goal: "Build the target profile: people, infrastructure, suppliers and technology", Techniques: []string{"T1595", "T1590"}, Categories: []string{"reconnaissance-osint", "methodology-frameworks"}, ToolSlugs: []string{"subfinder", "httpx"}},
			{Phase: "initial_access", Goal: "Gain access through the most plausible approved vector", Techniques: []string{"T1566", "T1190", "T1078"}, Categories: []string{"initial-access", "entra-id-m365"}, ToolSlugs: []string{}},
			{Phase: "execution", Goal: "Execute in memory or via signed tooling; minimize artifacts", Techniques: []string{"T1059"}, Categories: []string{"powershell", "defense-evasion"}, ToolSlugs: []string{}},
			{Phase: "persistence", Goal: "Establish resilient but removable access if the ROE allows it", Techniques: []string{"T1136", "T1547"}, Categories: []string{"persistence"}, ToolSlugs: []string{}},
			{Phase: "privilege_escalation", Goal: "Acquire the identity needed for the collection objective", Techniques: []string{"T1558", "T1003"}, Categories: []string{"credential-access", "active-directory", "entra-id-m365"}, ToolSlugs: []string{}},
			{Phase: "lateral_movement", Goal: "Move quietly to the collection target", Techniques: []string{"T1021"}, Categories: []string{"lateral-movement"}, ToolSlugs: []string{}},
			{Phase: "objective", Goal: "Prove access to the objective information with minimal, redacted collection", Techniques: []string{"T1041"}, Categories: []string{"reporting", "credential-access"}, ToolSlugs: []string{}},
		},
	},
	{
		ID: "insider", Name: "Insider threat",
		Description: "Valid-account abuse, data access, privilege misuse and exfiltration proof with an employee-like profile.",
		Match:       []string{"insider", "employee", "valid account"},
		Phases: []PhaseTemplate{
			{Phase: "recon", Goal: "Map the internal application, data and role boundaries", Techniques: []string{"T1590"}, Categories: []string{"reconnaissance-osint"}, ToolSlugs: []string{}},
			{Phase: "initial_access", Goal: "Use the approved test identity and normal login path", Techniques: []string{"T1078"}, Categories: []string{"entra-id-m365"}, ToolSlugs: []string{}},
			{Phase: "execution", Goal: "Exercise the role's normal functionality to reach protected data", Techniques: []string{"T1059"}, Categories: []string{"web-app", "api-graphql-mobile"}, ToolSlugs: []string{}},
			{Phase: "persistence", Goal: "Test account persistence controls without creating real backdoors", Techniques: []string{"T1136"}, Categories: []string{"persistence"}, ToolSlugs: []string{}},
			{Phase: "privilege_escalation", Goal: "Test role/tenant boundary bypass", Techniques: []string{"T1548"}, Categories: []string{"web-app", "api-graphql-mobile"}, ToolSlugs: []string{}},
			{Phase: "lateral_movement", Goal: "Test cross-team or cross-tenant access", Techniques: []string{"T1021"}, Categories: []string{"entra-id-m365"}, ToolSlugs: []string{}},
			{Phase: "objective", Goal: "Prove data exposure with redacted, minimum necessary samples", Techniques: []string{"T1041"}, Categories: []string{"reporting"}, ToolSlugs: []string{}},
		},
	},
}

// Templates returns all built-in adversary templates.
func Templates() []Template {
	out := make([]Template, len(templates))
	copy(out, templates)
	return out
}

// MatchTemplate picks the best template for a free-form adversary profile.
// It falls back to web-blackbox.
func MatchTemplate(profile string) Template {
	p := strings.ToLower(strings.TrimSpace(profile))
	for _, t := range templates {
		for _, m := range t.Match {
			if strings.Contains(p, strings.TrimSpace(m)) {
				return t
			}
		}
	}
	return templates[0]
}

// GetTemplate looks up by id.
func GetTemplate(id string) (Template, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, t := range templates {
		if t.ID == id {
			return t, true
		}
	}
	return Template{}, false
}

// Recommend returns up to limit tool items for a phase, preferring native
// adapters, then tools/frameworks, and excluding pure references.
func Recommend(phase string, limit int) []Item {
	load()
	if limit <= 0 {
		limit = 6
	}
	var native, external []Item
	for _, it := range items {
		if it.Phase != phase || it.Kind == "resource" || it.Adapter == "reference" {
			continue
		}
		if it.Adapter == "native" {
			native = append(native, it)
		} else if it.Kind == "tool" || it.Kind == "framework" {
			external = append(external, it)
		}
	}
	out := append(native, external...)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// PlaybookContext carries engagement context into a generated runbook.
type PlaybookContext struct {
	EngagementName    string
	Scope             string
	Assets            []string
	Endpoints         []string
	Technologies      []string
	Objective         string
	ActivityName      string
	AuthorizationRef  string
	RulesOfEngagement string
	Invocation        string
	ToolName          string
}

// Playbook renders a Markdown runbook for one catalog item. It is a planning
// artifact: it never executes anything and always restates scope/ROE.
func Playbook(it Item, ctx PlaybookContext) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Playbook: %s\n\n", it.Name)
	fmt.Fprintf(&b, "- Catalog slug: `%s`\n- Category: %s\n- Phase: `%s`\n- Type: %s / adapter `%s`\n", it.Slug, it.CategoryLabel, it.Phase, it.Kind, it.Adapter)
	if len(it.Techniques) > 0 {
		fmt.Fprintf(&b, "- ATT&CK: %s\n", strings.Join(it.Techniques, ", "))
	}
	if it.URL != "" {
		fmt.Fprintf(&b, "- Source: %s\n", it.URL)
	}
	if it.Description != "" {
		fmt.Fprintf(&b, "\n%s\n", it.Description)
	}

	b.WriteString("\n## Authorization and scope\n\n")
	fmt.Fprintf(&b, "- Engagement: %s\n", orDash(ctx.EngagementName))
	fmt.Fprintf(&b, "- Activity: %s\n", orDash(ctx.ActivityName))
	fmt.Fprintf(&b, "- Authorization reference: %s\n", orDash(ctx.AuthorizationRef))
	if ctx.Scope != "" {
		fmt.Fprintf(&b, "- Scope: %s\n", ctx.Scope)
	}
	if len(ctx.Assets) > 0 {
		fmt.Fprintf(&b, "- Known assets: %s\n", strings.Join(ctx.Assets, ", "))
	}
	if len(ctx.Endpoints) > 0 {
		fmt.Fprintf(&b, "- Known endpoints: %s\n", strings.Join(ctx.Endpoints, ", "))
	}
	if len(ctx.Technologies) > 0 {
		fmt.Fprintf(&b, "- Technologies: %s\n", strings.Join(ctx.Technologies, ", "))
	}
	if ctx.Objective != "" {
		fmt.Fprintf(&b, "- Objective: %s\n", ctx.Objective)
	}
	if ctx.RulesOfEngagement != "" {
		fmt.Fprintf(&b, "\n### Rules of engagement\n\n%s\n", ctx.RulesOfEngagement)
	}

	b.WriteString("\n## Pre-flight checks\n\n")
	b.WriteString("1. Confirm the target resolves inside the engagement scope (host, port, scheme and path).\n")
	b.WriteString("2. Confirm the operation is inside the approved time window and that the escalation contact is reachable.\n")
	b.WriteString("3. Confirm the tool adapter is installed and pinned in the isolated runner; do not install at runtime.\n")
	b.WriteString("4. Choose the least-invasive technique that still proves the objective.\n")
	b.WriteString("5. Prepare evidence capture: request/response, command output, hashes and UTC timestamps.\n\n")

	if it.Adapter == "native" {
		b.WriteString("## Native adapter\n\n")
		fmt.Fprintf(&b, "Tool: `%s` (`%s`).\n\n", orDash(ctx.ToolName), orDash(it.ToolSlug))
		if ctx.Invocation != "" {
			fmt.Fprintf(&b, "```json\n%s\n```\n\n", ctx.Invocation)
		}
		b.WriteString("Run it through the Hackbot tool bridge so the scope gate and approval mode apply. ")
		b.WriteString("In `human` mode expect a prompt; `semi-human` auto-approves safe tiers; `full-auto` records the decision without prompting (scope is still enforced).\n")
	} else if it.Adapter == "external" {
		b.WriteString("## External adapter (not auto-installed)\n\n")
		b.WriteString("This project is referenced, not vendored. Wrap it as an adapter process or MCP server in the isolated runner, pin the version, and require an explicit per-run approval. ")
		b.WriteString("Import only normalized findings and evidence into Hackbot; never let the adapter talk to targets outside the engagement scope.\n")
	} else {
		b.WriteString("## Reference only\n\n")
		b.WriteString("This entry is methodology, a wordlist or a resource. Use it to shape the technique; it does not execute against a target.\n")
	}

	b.WriteString("\n## Best-method runbook\n\n")
	b.WriteString(phaseSteps(it))

	b.WriteString("\n## Evidence and reporting\n\n")
	b.WriteString("1. Record a node/asset for every discovered host or service, with `discovered_by` set to this operation.\n")
	b.WriteString("2. Call `hackbot_record_finding` with severity, technique IDs, title, description and reproduction steps.\n")
	b.WriteString("3. Attach the smallest sufficient evidence (redact cookies, tokens, PII and secrets) and keep SHA-256 hashes.\n")
	b.WriteString("4. Update the activity phase status to `done` or `skipped` and note the detection outcome for purple-team review.\n\n")

	b.WriteString("## Stop conditions\n\n")
	b.WriteString("- Out-of-scope target, unexpected production impact, detection by the client SOC, or loss of evidence integrity.\n")
	b.WriteString("- Any action that would encrypt, delete, persist, exfiltrate real data or exceed the ROE: stop and escalate.\n")
	return b.String()
}

// PhaseChecklist returns the generic best-method checklist for a kill-chain
// phase. It powers the per-item playbook and the activity runbook.
func PhaseChecklist(phase string) string {
	return phaseSteps(Item{Phase: phase})
}

func phaseSteps(it Item) string {
	switch it.Phase {
	case "recon":
		return "1. Start passive (certificate transparency, archives, DNS) before active probing.\n2. Fingerprint services and versions; record banners and TLS metadata.\n3. Avoid broad brute force; rate-limit and use small, targeted wordlists.\n4. Correlate results into assets/endpoints and highlight the shortest path to the objective.\n"
	case "initial_access":
		return "1. Prefer a single low-impact probe over a full exploit chain.\n2. Validate the vulnerability with a benign proof (callback, error, controlled read).\n3. Stop at first confirmed access; do not chain further without approval.\n4. Capture the exact request and the minimum response that proves the issue.\n"
	case "execution":
		return "1. Use the least-privileged execution context that proves the behavior.\n2. Keep payloads in memory or in the approved workspace; never persist by default.\n3. Record the parent process, command line and output.\n4. Clean up artifacts immediately after evidence capture.\n"
	case "persistence":
		return "1. Confirm the ROE explicitly allows persistence; otherwise mark this phase skipped.\n2. Use a reversible, observable mechanism and record the exact removal command.\n3. Record a cleanup timestamp and verify removal before closing the phase.\n"
	case "privilege_escalation":
		return "1. Enumerate first; do not run exploit blobs blindly.\n2. Prove the escalation with a permission check, not by dumping secrets.\n3. Prefer read-only proof (whoami, group membership, token privileges).\n4. Redact hashes and secrets; retain only the minimum evidence.\n"
	case "lateral_movement":
		return "1. Use the fewest hops needed to reach the objective.\n2. Prefer approved remote-execution primitives and valid accounts.\n3. Log source host, destination, protocol, credential type and timestamp.\n4. Stop if the client detects the movement or if the path leaves scope.\n"
	case "objective":
		return "1. Define the success predicate before acting (file read, record access, role change, callback).\n2. Collect the minimum data that proves impact; never retain real customer data.\n3. Hash the evidence and redact secrets/PII before attaching it.\n4. Map the result back to ATT&CK and the activity objective.\n"
	default:
		return "1. Confirm the action matches the activity phase and objective.\n2. Execute the least-invasive variant.\n3. Capture evidence and update the phase status.\n"
	}
}

func orDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}
