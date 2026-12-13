// Package toolcall normalizes an opencode tool invocation into:
//
//   - a canonical string used by approval rules ("GET https://host/x",
//     a raw shell command, or "<tool> {json}"),
//   - argv-style tokens for argv_prefix rules,
//   - the network targets the scope gate must authorize.
//
// Target extraction is deliberately conservative: values are only read from
// URL/host-shaped keys and from shell command tokens. Request bodies, headers,
// and tool payloads are never scanned, so attacker-controlled payload content
// cannot manufacture phantom targets (and cannot slip a real target past us).
package toolcall

import (
	"encoding/json"
	"net"
	"net/netip"
	"regexp"
	"strings"

	"github.com/dhinesh2411/hackbot/internal/scope"
)

const maxTargets = 100

// Parsed is the normalized view of one tool invocation.
type Parsed struct {
	ToolName  string
	Canonical string
	FullInput string
	Tokens    []string
	Command   string
	Targets   []scope.Target
}

var (
	urlKeys  = []string{"url", "uri", "endpoint", "base_url", "baseurl", "target_url", "targeturl", "request_url"}
	hostKeys = []string{"host", "hostname", "domain", "address", "addr", "ip", "dest", "destination"}
	skipKeys = map[string]bool{
		"headers": true, "header": true, "body": true, "cookies": true, "cookie": true,
		"payload": true, "data": true, "json": true, "params": true, "query": true,
		"authorization": true, "user_agent": true, "useragent": true,
	}
	fileExts = map[string]bool{
		".py": true, ".sh": true, ".js": true, ".mjs": true, ".cjs": true, ".ts": true,
		".php": true, ".txt": true, ".json": true, ".yaml": true, ".yml": true,
		".md": true, ".go": true, ".rb": true, ".pl": true, ".html": true, ".htm": true,
		".xml": true, ".csv": true, ".log": true, ".zip": true, ".tar": true, ".gz": true,
		".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".svg": true, ".pdf": true,
		".docx": true, ".xlsx": true, ".db": true, ".sql": true, ".conf": true, ".ini": true,
		".toml": true, ".lock": true, ".map": true, ".dex": true, ".apk": true, ".ipa": true,
		".bin": true, ".out": true, ".err": true, ".bak": true,
	}
	domainRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9_-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9_-]{0,61}[a-z0-9])?)+$`)

	networkTools = map[string]bool{
		"curl": true, "wget": true, "http": true, "https": true, "httpie": true, "httpx": true,
		"nmap": true, "masscan": true, "naabu": true, "rustscan": true,
		"ffuf": true, "feroxbuster": true, "gobuster": true, "dirb": true, "dirsearch": true,
		"nuclei": true, "nikto": true, "whatweb": true, "wpscan": true, "sqlmap": true,
		"dnsx": true, "subfinder": true, "amass": true, "assetfinder": true,
		"dig": true, "host": true, "nslookup": true, "whois": true, "ping": true, "traceroute": true,
		"nc": true, "netcat": true, "ncat": true, "ssh": true, "ftp": true, "sftp": true,
		"openssl": true, "katana": true, "gau": true, "waybackurls": true, "gospider": true,
		"hakrawler": true, "dalfox": true, "kxss": true, "arjun": true, "paramspider": true,
		"aquatone": true, "zap-cli": true, "interactsh-client": true,
	}
)

// Parse normalizes a tool call. It never fails: malformed input yields a
// canonical fallback and whatever targets could be recovered.
func Parse(toolName string, input json.RawMessage) Parsed {
	p := Parsed{ToolName: toolName}
	tn := strings.ToLower(strings.TrimSpace(toolName))

	var root any
	if len(input) > 0 && string(input) != "null" {
		dec := json.NewDecoder(strings.NewReader(string(input)))
		dec.UseNumber()
		_ = dec.Decode(&root)
	}
	m, _ := root.(map[string]any)

	// Full input as compact JSON; approval string/regex rules may match either
	// the canonical form or the entire tool input.
	p.FullInput = "{}"
	if root != nil {
		if b, err := json.Marshal(root); err == nil {
			p.FullInput = string(b)
		}
	}

	command, _ := lookupString(m, "command", "cmd", "script", "shell")
	p.Command = strings.TrimSpace(command)

	urlVal, _ := lookupString(m, "url", "uri", "endpoint", "base_url", "baseurl", "target_url")

	httpish := isHTTPTool(tn)

	switch {
	case p.Command != "":
		p.Canonical = truncate(p.Command, 8192)
		p.Tokens = tokenize(p.Command)
	case urlVal != "":
		method, _ := lookupString(m, "method")
		method = strings.ToUpper(strings.TrimSpace(method))
		if method == "" && httpish {
			method = "GET"
		}
		if method != "" {
			p.Canonical = method + " " + urlVal
		} else {
			p.Canonical = "URL " + urlVal
		}
		p.Tokens = strings.Fields(p.Canonical)
	default:
		p.Canonical = truncate(tn+" "+p.FullInput, 8192)
		p.Tokens = strings.Fields(p.Canonical)
	}

	// ── target extraction ────────────────────────────────────────────────────
	seen := map[string]bool{}
	add := func(t scope.Target, err error) {
		if err != nil || len(p.Targets) >= maxTargets {
			return
		}
		key := t.String()
		if seen[key] {
			return
		}
		seen[key] = true
		p.Targets = append(p.Targets, t)
	}

	if p.Command != "" {
		netCtx := networkCommand(p.Tokens)
		for _, tok := range p.Tokens {
			for _, cand := range candidatesFromToken(tok, netCtx) {
				t, err := scope.Parse(cand)
				add(t, err)
			}
		}
	}

	if m != nil {
		walkTargets(m, "", 0, func(key, value string) {
			k := strings.ToLower(key)
			if skipKeys[k] {
				return
			}
			switch {
			case contains(urlKeys, k):
				if hostLike(value) {
					t, err := scope.Parse(value)
					add(t, err)
				}
			case contains(hostKeys, k), k == "target", k == "targets":
				if hostLike(value) {
					t, err := scope.Parse(value)
					add(t, err)
				}
			}
		})
	}

	return p
}

// IsInternal reports whether a tool is one of the plugin's non-network tools.
// Their payloads (PoCs, intents) may contain URLs that must not be treated as
// scope targets.
func IsInternal(toolName string) bool {
	switch strings.ToLower(strings.TrimSpace(toolName)) {
	case "hackbot_submit_intents", "hackbot_submit_worker_report", "hackbot_record_finding", "hackbot_list_findings", "hackbot_oob", "hackbot_h1_search",
		"hackbot_redteam_arsenal", "hackbot_redteam_playbook":
		return true
	}
	return false
}

// Tokenize exposes the shell splitter for approval-rule matching.
func Tokenize(command string) []string { return tokenize(command) }

// SimpleCommandTokens returns the significant argv tokens of a single simple
// command, for argv_prefix approval rules.
//
// It returns ok=false when the command is not a single simple command:
// pipes, redirections, command separators, background jobs, subshells,
// command substitution, variable expansion, or unterminated quotes. Interpreters
// (bash, sh, python, perl, …) are rejected too, because their real command is
// not visible in argv.
//
// "Significant" means: leading VAR=value assignments are dropped, tokens
// starting with '-' are ignored, and argv[0] is reduced to its base name.
// Flag values that are separate tokens remain; users should keep patterns
// flag-free and scope remains enforced independently.
func SimpleCommandTokens(command string) ([]string, bool) {
	if command == "" || hasShellMeta(command) {
		return nil, false
	}
	raw := tokenize(command)
	sig := make([]string, 0, len(raw))
	for _, tok := range raw {
		if isEnvAssignment(tok) {
			continue
		}
		if strings.HasPrefix(tok, "-") {
			continue
		}
		sig = append(sig, tok)
	}
	if len(sig) == 0 {
		return nil, false
	}
	sig[0] = baseName(sig[0])
	if interpreterFirstTokens[sig[0]] {
		return nil, false
	}
	return sig, true
}

var interpreterFirstTokens = map[string]bool{
	"bash": true, "sh": true, "zsh": true, "dash": true, "ksh": true, "fish": true,
	"csh": true, "tcsh": true, "python": true, "python2": true, "python3": true,
	"perl": true, "ruby": true, "node": true, "nodejs": true, "php": true, "lua": true,
	"awk": true, "gawk": true, "sed": true, "env": true, "xargs": true, "eval": true,
	"source": true, ".": true,
}

func hasShellMeta(command string) bool {
	var quote rune
	escaped := false
	for _, ch := range command {
		if escaped {
			escaped = false
			continue
		}
		if quote != 0 {
			if quote == '"' && ch == '\\' {
				escaped = true
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'':
			quote = ch
		case '"':
			quote = ch
		case '\\':
			escaped = true
		case '|', '&', ';', '\n', '\r', '`', '>', '<', '(', ')', '$':
			return true
		}
	}
	return quote != 0
}

func isEnvAssignment(tok string) bool {
	i := strings.IndexByte(tok, '=')
	if i <= 0 {
		return false
	}
	for j, ch := range tok[:i] {
		if j == 0 {
			if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_') {
				return false
			}
			continue
		}
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_') {
			return false
		}
	}
	return true
}

func baseName(s string) string {
	if i := strings.LastIndexByte(s, '/'); i >= 0 && i+1 < len(s) {
		return s[i+1:]
	}
	return s
}

// isHTTPTool reports whether the tool is a structured HTTP client.
func isHTTPTool(tn string) bool {
	return strings.Contains(tn, "http") || strings.Contains(tn, "fetch") ||
		strings.Contains(tn, "request") || strings.Contains(tn, "curl") ||
		strings.Contains(tn, "browser") || strings.Contains(tn, "proxy")
}

func networkCommand(tokens []string) bool {
	for i, tok := range tokens {
		if i > 3 {
			break
		}
		base := strings.ToLower(lastPathSegment(tok))
		if networkTools[base] {
			return true
		}
	}
	return false
}

func lastPathSegment(s string) string {
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// lookupString finds the first case-insensitive key with a string value.
func lookupString(m map[string]any, keys ...string) (string, bool) {
	for k, v := range m {
		lk := strings.ToLower(k)
		for _, want := range keys {
			if lk == want {
				if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s), true
				}
			}
		}
	}
	return "", false
}

// walkTargets visits string values under URL/host-ish keys, bounded in depth
// and breadth. It does not descend into payload-ish keys.
func walkTargets(v any, key string, depth int, yield func(key, value string)) {
	if depth > 6 {
		return
	}
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			lk := strings.ToLower(k)
			if skipKeys[lk] {
				continue
			}
			walkTargets(child, k, depth+1, yield)
		}
	case []any:
		for _, child := range x {
			walkTargets(child, key, depth+1, yield)
		}
	case string:
		if key != "" {
			yield(key, x)
		}
	}
}

// hostLike filters out relative paths and random words before scope.Parse.
func hostLike(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "/") || strings.HasPrefix(s, ".") {
		return false
	}
	if strings.Contains(s, "://") {
		return true
	}
	if strings.Contains(s, "/") {
		return false
	}
	if s == "localhost" || strings.HasPrefix(s, "[") {
		return true
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return true
	}
	if host, port, err := net.SplitHostPort(s); err == nil && host != "" && port != "" {
		return true
	}
	return strings.Contains(s, ".")
}

// tokenize is a small POSIX-ish shell splitter used only for target/policy
// extraction (never for execution).
func tokenize(command string) []string {
	var (
		tokens  []string
		cur     strings.Builder
		quote   rune
		escaped bool
	)
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for _, ch := range command {
		if escaped {
			cur.WriteRune(ch)
			escaped = false
			continue
		}
		switch {
		case ch == '\\' && quote != '\'':
			escaped = true
		case quote != 0:
			if ch == quote {
				quote = 0
			} else {
				cur.WriteRune(ch)
			}
		case ch == '\'' || ch == '"':
			quote = ch
		case ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' ||
			ch == ';' || ch == '|' || ch == '&' || ch == '(' || ch == ')' ||
			ch == '`':
			flush()
		default:
			cur.WriteRune(ch)
		}
	}
	flush()
	return tokens
}

func candidatesFromToken(tok string, netCtx bool) []string {
	var out []string
	tok = strings.Trim(tok, `"'`+"`"+`,;(){}[]<>`)
	if tok == "" || strings.HasPrefix(tok, "-") {
		return nil
	}
	// key=value / --flag=value
	if i := strings.IndexByte(tok, '='); i > 0 {
		key := tok[:i]
		if isIdent(key) {
			tok = strings.Trim(tok[i+1:], `"'`+"`"+`,;(){}[]<>`)
		}
	}
	// user@host (ssh/scp style)
	if at := strings.LastIndexByte(tok, '@'); at >= 0 && !strings.Contains(tok, "://") {
		tok = tok[at+1:]
	}
	if tok == "" {
		return nil
	}
	if strings.Contains(tok, "://") {
		return []string{tok}
	}
	if strings.Contains(tok, "/") {
		// CIDR only; file paths and URL paths are ignored.
		slash := strings.LastIndexByte(tok, '/')
		if slash >= 0 && allDigits(tok[slash+1:]) {
			return []string{tok}
		}
		return nil
	}
	if strings.Contains(tok, ":") {
		if host, port, err := net.SplitHostPort(tok); err == nil && host != "" && allDigits(port) {
			return []string{tok}
		}
		// A bare IPv6 address contains ':' but is not host:port.
		if _, err := netip.ParseAddr(tok); err == nil {
			return []string{tok}
		}
		return nil
	}
	if _, err := netip.ParseAddr(tok); err == nil {
		return []string{tok}
	}
	if netCtx {
		lower := strings.ToLower(tok)
		if strings.Contains(lower, ".") && !hasFileExt(lower) && domainRE.MatchString(lower) {
			out = append(out, tok)
		}
	}
	return out
}

func hasFileExt(s string) bool {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '.' {
			return fileExts[s[i:]]
		}
		if s[i] == '/' {
			return false
		}
	}
	return false
}

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, ch := range s {
		if i == 0 && !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_') {
			return false
		}
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-') {
			return false
		}
	}
	return true
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
