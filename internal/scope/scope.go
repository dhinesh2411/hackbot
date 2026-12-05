// Package scope implements the hard gate that decides whether a tool call's
// network target is inside an engagement's authorized scope.
//
// Fail-closed rules:
//   - a scope with no allowed_domains and no allowed_cidrs is invalid;
//   - denies always beat allows;
//   - an IP literal must fall inside an allowed CIDR (private or not);
//   - a CIDR target must be fully contained in an allowed CIDR;
//   - when allowed_ports is set, a target whose port is unknown is denied;
//   - when allowed_schemes is set, a target whose scheme is unknown is denied.
package scope

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// Rules is the JSON shape stored in engagements.scope_rules.
type Rules struct {
	AllowedDomains      []string `json:"allowed_domains"`
	AllowedCIDRs        []string `json:"allowed_cidrs"`
	AllowedPorts        []int    `json:"allowed_ports"`
	DeniedDomains       []string `json:"denied_domains"`
	DeniedCIDRs         []string `json:"denied_cidrs"`
	DeniedPorts         []int    `json:"denied_ports"`
	AllowedSchemes      []string `json:"allowed_schemes"`
	AllowedPathPrefixes []string `json:"allowed_path_prefixes,omitempty"`
	DeniedPathPrefixes  []string `json:"denied_path_prefixes,omitempty"`
}

// Target is a parsed network target: a URL host, a bare host[:port], an IP,
// or a CIDR range.
type Target struct {
	Raw    string
	Scheme string
	Host   string
	Port   int
	Path   string
	Prefix *netip.Prefix
}

// String renders a normalized representation used for logs and verdicts.
func (t Target) String() string {
	if t.Prefix != nil {
		return t.Prefix.String()
	}
	if t.Scheme != "" {
		base := t.Scheme + "://" + t.Host
		if t.Port > 0 {
			base = fmt.Sprintf("%s://%s:%d", t.Scheme, t.Host, t.Port)
		}
		if t.Path != "" {
			base += t.Path
		}
		return base
	}
	if t.Port > 0 {
		return fmt.Sprintf("%s:%d", t.Host, t.Port)
	}
	if t.Path != "" {
		return t.Host + t.Path
	}
	return t.Host
}

// Result is a per-target verdict.
type Result struct {
	Target  string `json:"target"`
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"`
	Matched string `json:"matched,omitempty"`
}

// Decision is the aggregate verdict for a tool call.
type Decision struct {
	Allowed    bool     `json:"allowed"`
	Applicable bool     `json:"applicable"`
	Reason     string   `json:"reason"`
	Results    []Result `json:"results"`
}

type domainMatcher struct {
	exact  string // non-empty for exact hosts
	suffix string // non-empty for *.suffix wildcards
}

func (m domainMatcher) String() string {
	if m.suffix != "" {
		return "*." + m.suffix
	}
	return m.exact
}

func (m domainMatcher) matches(host string) bool {
	if m.suffix != "" {
		return strings.HasSuffix(host, "."+m.suffix)
	}
	return host == m.exact
}

// Engine is a compiled, immutable scope ruleset.
type pathPrefix struct {
	scheme string
	host   string
	port   int
	path   string
}

func (p pathPrefix) matches(t Target) bool {
	if p.scheme != "" && !strings.EqualFold(p.scheme, t.Scheme) {
		return false
	}
	if p.host != "" && normalizeHost(p.host) != normalizeHost(t.Host) {
		return false
	}
	if p.port > 0 && t.Port > 0 && p.port != t.Port {
		return false
	}
	path := t.Path
	if path == "" {
		return false
	}
	prefix := p.path
	if prefix == "" {
		prefix = "/"
	}
	if path == prefix {
		return true
	}
	return strings.HasPrefix(path, strings.TrimSuffix(prefix, "/")+"/")
}

type Engine struct {
	raw             Rules
	allowedDomains  []domainMatcher
	deniedDomains   []domainMatcher
	allowedPrefixes []netip.Prefix
	deniedPrefixes  []netip.Prefix
	allowedPorts    map[int]bool
	deniedPorts     map[int]bool
	schemes         map[string]bool
	allowedPaths    []pathPrefix
	deniedPaths     []pathPrefix
}

// Compile validates raw JSON and builds an Engine.
func Compile(raw json.RawMessage) (*Engine, error) {
	var r Rules
	if len(strings.TrimSpace(string(raw))) == 0 || string(raw) == "null" {
		return nil, errors.New("scope: empty scope_rules")
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("scope: invalid rules: %w", err)
	}
	return compileRules(r)
}

func compileRules(r Rules) (*Engine, error) {
	e := &Engine{
		raw:          r,
		allowedPorts: map[int]bool{},
		deniedPorts:  map[int]bool{},
		schemes:      map[string]bool{},
	}
	if len(r.AllowedDomains) == 0 && len(r.AllowedCIDRs) == 0 {
		return nil, errors.New("scope: at least one allowed_domains or allowed_cidrs entry is required (fail-closed)")
	}
	for _, d := range r.AllowedDomains {
		m, err := compileDomain(d)
		if err != nil {
			return nil, fmt.Errorf("scope: allowed_domains: %w", err)
		}
		e.allowedDomains = appendUniqueDomain(e.allowedDomains, m)
	}
	for _, d := range r.DeniedDomains {
		m, err := compileDomain(d)
		if err != nil {
			return nil, fmt.Errorf("scope: denied_domains: %w", err)
		}
		e.deniedDomains = appendUniqueDomain(e.deniedDomains, m)
	}
	for _, c := range r.AllowedCIDRs {
		p, err := compilePrefix(c)
		if err != nil {
			return nil, fmt.Errorf("scope: allowed_cidrs: %w", err)
		}
		e.allowedPrefixes = append(e.allowedPrefixes, p)
	}
	for _, c := range r.DeniedCIDRs {
		p, err := compilePrefix(c)
		if err != nil {
			return nil, fmt.Errorf("scope: denied_cidrs: %w", err)
		}
		e.deniedPrefixes = append(e.deniedPrefixes, p)
	}
	for _, p := range r.AllowedPorts {
		if p < 1 || p > 65535 {
			return nil, fmt.Errorf("scope: allowed_ports: %d out of range", p)
		}
		e.allowedPorts[p] = true
	}
	for _, p := range r.DeniedPorts {
		if p < 1 || p > 65535 {
			return nil, fmt.Errorf("scope: denied_ports: %d out of range", p)
		}
		e.deniedPorts[p] = true
	}
	for _, s := range r.AllowedSchemes {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" || len(s) > 32 {
			return nil, fmt.Errorf("scope: invalid scheme %q", s)
		}
		for _, ch := range s {
			if !(ch >= 'a' && ch <= 'z') && !(ch >= '0' && ch <= '9') && ch != '+' && ch != '-' && ch != '.' {
				return nil, fmt.Errorf("scope: invalid scheme %q", s)
			}
		}
		e.schemes[s] = true
	}
	for _, raw := range r.AllowedPathPrefixes {
		p, err := compilePathPrefix(raw)
		if err != nil {
			return nil, fmt.Errorf("scope: allowed_path_prefixes: %w", err)
		}
		e.allowedPaths = append(e.allowedPaths, p)
	}
	for _, raw := range r.DeniedPathPrefixes {
		p, err := compilePathPrefix(raw)
		if err != nil {
			return nil, fmt.Errorf("scope: denied_path_prefixes: %w", err)
		}
		e.deniedPaths = append(e.deniedPaths, p)
	}
	return e, nil
}

// CompileJSON is a helper for callers holding a generic object.
func CompileJSON(v any) (*Engine, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return Compile(raw)
}

// NormalizeHost validates a bare hostname/IP (no scheme, port, or path) and
// returns its canonical form. Useful for asset ingestion.
func NormalizeHost(raw string) (string, error) {
	h := normalizeHost(raw)
	if h == "" || strings.ContainsAny(h, "/:@?#") || !validHost(h) {
		return "", fmt.Errorf("invalid hostname %q", raw)
	}
	return h, nil
}

// Rules returns the validated raw rules.
func (e *Engine) Rules() Rules { return e.raw }

// Evaluate checks one target.
func (e *Engine) Evaluate(t Target) Result {
	r := Result{Target: t.String(), Allowed: false}

	deny := func(reason, matched string) Result {
		r.Reason, r.Matched = reason, matched
		return r
	}

	// URL path prefixes. Denies win; if any allow path prefixes are configured
	// a target with an unknown path fails closed (a host-only target cannot
	// prove it is inside a path-restricted scope).
	for _, p := range e.deniedPaths {
		if p.matches(t) {
			return deny("url path matches denied prefix "+p.path, "deny path "+p.path)
		}
	}
	if len(e.allowedPaths) > 0 {
		if t.Path == "" {
			return deny("url path unknown while scope restricts path prefixes", "allowed_path_prefixes")
		}
		matched := false
		for _, p := range e.allowedPaths {
			if p.matches(t) {
				matched = true
				r.Matched = "allow path " + p.path
				break
			}
		}
		if !matched {
			return deny("url path is not under any allowed path prefix", "allowed_path_prefixes")
		}
	}

	// Scheme (denied if restricted and not allow-listed; unknown also fails
	// closed when a restriction exists).
	if len(e.schemes) > 0 {
		if t.Scheme == "" {
			return deny("target scheme unknown while scope restricts schemes", "allowed_schemes")
		}
		if !e.schemes[strings.ToLower(t.Scheme)] {
			return deny("scheme "+t.Scheme+" is not allowed", "allowed_schemes")
		}
	}

	// Ports.
	if len(e.allowedPorts) > 0 || len(e.deniedPorts) > 0 {
		if t.Port > 0 {
			if e.deniedPorts[t.Port] {
				return deny("port "+strconv.Itoa(t.Port)+" is denied", "denied_ports")
			}
			if len(e.allowedPorts) > 0 && !e.allowedPorts[t.Port] {
				return deny("port "+strconv.Itoa(t.Port)+" is not in allowed_ports", "allowed_ports")
			}
		} else if len(e.allowedPorts) > 0 {
			return deny("port unknown while scope restricts ports", "allowed_ports")
		}
	}

	// CIDR target: must be fully contained in an allowed prefix and must not
	// overlap a denied prefix.
	if t.Prefix != nil {
		for _, d := range e.deniedPrefixes {
			if prefixesOverlap(*t.Prefix, d) {
				return deny("cidr overlaps denied range "+d.String(), "deny cidr "+d.String())
			}
		}
		for _, a := range e.allowedPrefixes {
			if prefixContains(a, *t.Prefix) {
				r.Allowed = true
				r.Reason = "cidr contained in allowed range"
				r.Matched = "allow cidr " + a.String()
				return r
			}
		}
		return deny("cidr is not fully contained in any allowed_cidrs entry", "allowed_cidrs")
	}

	host := normalizeHost(t.Host)
	if host == "" {
		return deny("empty host", "parse")
	}

	// IP literal.
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		for _, d := range e.deniedPrefixes {
			if d.Contains(addr) {
				return deny("ip is inside denied range "+d.String(), "deny cidr "+d.String())
			}
		}
		for _, a := range e.allowedPrefixes {
			if a.Contains(addr) {
				r.Allowed = true
				r.Reason = "ip inside allowed range"
				r.Matched = "allow cidr " + a.String()
				return r
			}
		}
		return deny("ip is not inside any allowed_cidrs entry", "allowed_cidrs")
	}

	// Domain.
	for _, d := range e.deniedDomains {
		if d.matches(host) {
			return deny("host matches denied domain "+d.String(), "deny domain "+d.String())
		}
	}
	for _, a := range e.allowedDomains {
		if a.matches(host) {
			r.Allowed = true
			r.Reason = "host matches allowed domain"
			r.Matched = "allow domain " + a.String()
			return r
		}
	}
	return deny("host is not in allowed_domains", "allowed_domains")
}

// EvaluateAll applies the gate to every extracted target. No targets means the
// scope gate is not applicable (the approval-rule stage still runs).
func (e *Engine) EvaluateAll(targets []Target) Decision {
	d := Decision{Applicable: len(targets) > 0}
	if len(targets) == 0 {
		d.Allowed = true
		d.Reason = "no network target extracted; scope gate not applicable"
		return d
	}
	for _, t := range targets {
		res := e.Evaluate(t)
		d.Results = append(d.Results, res)
		if !res.Allowed && d.Reason == "" {
			d.Reason = res.Target + ": " + res.Reason
		}
	}
	d.Allowed = d.Reason == ""
	if d.Allowed {
		d.Reason = "all targets inside scope"
	}
	return d
}

// ── parsing ──────────────────────────────────────────────────────────────────

// Parse accepts URLs, host[:port], IPs, [v6]:port and CIDRs.
func Parse(raw string) (Target, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Target{}, errors.New("scope: empty target")
	}
	t := Target{Raw: raw}

	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			return Target{}, fmt.Errorf("scope: parse url: %w", err)
		}
		if u.Host == "" {
			return Target{}, fmt.Errorf("scope: url has no host: %q", raw)
		}
		t.Scheme = strings.ToLower(u.Scheme)
		t.Host = normalizeHost(u.Hostname())
		t.Path = cleanPath(u.Path)
		if p := u.Port(); p != "" {
			n, err := strconv.Atoi(p)
			if err != nil || n < 1 || n > 65535 {
				return Target{}, fmt.Errorf("scope: invalid port %q", p)
			}
			t.Port = n
		} else {
			t.Port = defaultPort(t.Scheme)
		}
		if t.Host == "" {
			return Target{}, fmt.Errorf("scope: url has no host: %q", raw)
		}
		return t, nil
	}

	// CIDR vs host/path.
	if i := strings.IndexByte(s, '/'); i >= 0 {
		slashed := s[i+1:]
		if slashed != "" && allDigits(slashed) {
			p, err := netip.ParsePrefix(s)
			if err != nil {
				return Target{}, fmt.Errorf("scope: invalid cidr %q: %w", s, err)
			}
			p = p.Masked()
			t.Prefix = &p
			t.Host = p.Addr().String()
			return t, nil
		}
		// Treat a bare host/path as a host + path. The path is checked only
		// when the scope has path prefixes configured.
		t.Path = cleanPath(s[i:])
		s = s[:i]
	}

	// Bracketed IPv6, optionally with a port.
	if strings.HasPrefix(s, "[") {
		if host, port, err := net.SplitHostPort(s); err == nil {
			return parseHostPort(host, port, raw)
		}
		if strings.HasSuffix(s, "]") {
			return parseHostPort(s[1:len(s)-1], "", raw)
		}
	}

	if addr, err := netip.ParseAddr(s); err == nil {
		t.Host = normalizeHost(addr.String())
		return t, nil
	}
	if host, port, err := net.SplitHostPort(s); err == nil {
		return parseHostPort(host, port, raw)
	}
	// Bare host (or host:non-numeric, which validation rejects below).
	if strings.Contains(s, ":") {
		return Target{}, fmt.Errorf("scope: invalid host:port %q", raw)
	}
	t.Host = normalizeHost(s)
	if !validHost(t.Host) {
		return Target{}, fmt.Errorf("scope: invalid host %q", raw)
	}
	return t, nil
}

func parseHostPort(host, port, raw string) (Target, error) {
	t := Target{Raw: raw, Host: normalizeHost(host)}
	if t.Host == "" {
		return Target{}, fmt.Errorf("scope: empty host in %q", raw)
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return Target{}, fmt.Errorf("scope: invalid port %q", port)
		}
		t.Port = n
	}
	return t, nil
}

func cleanPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	// Keep a stable prefix shape without allowing ../ escapes.
	for strings.Contains(p, "/../") {
		p = strings.ReplaceAll(p, "/../", "/")
	}
	p = strings.ReplaceAll(p, "//", "/")
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}

func compilePathPrefix(raw string) (pathPrefix, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return pathPrefix{}, errors.New("empty path prefix")
	}
	if strings.Contains(v, "://") {
		u, err := url.Parse(v)
		if err != nil || u.Host == "" {
			return pathPrefix{}, fmt.Errorf("invalid URL path prefix %q", raw)
		}
		p := pathPrefix{scheme: strings.ToLower(u.Scheme), host: normalizeHost(u.Hostname()), path: cleanPath(u.Path)}
		if p.path == "" {
			p.path = "/"
		}
		if port := u.Port(); port != "" {
			n, err := strconv.Atoi(port)
			if err != nil || n < 1 || n > 65535 {
				return pathPrefix{}, fmt.Errorf("invalid URL path prefix port %q", port)
			}
			p.port = n
		} else {
			p.port = defaultPort(p.scheme)
		}
		return p, nil
	}
	if !strings.HasPrefix(v, "/") {
		return pathPrefix{}, fmt.Errorf("path prefix %q must be /path or an absolute URL", raw)
	}
	return pathPrefix{path: cleanPath(v)}, nil
}

func defaultPort(scheme string) int {
	switch scheme {
	case "http", "ws":
		return 80
	case "https", "wss":
		return 443
	}
	return 0
}

func normalizeHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	h = strings.TrimSuffix(h, ".")
	if i := strings.IndexByte(h, '%'); i >= 0 { // IPv6 zone
		h = h[:i]
	}
	return h
}

func validHost(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return true
	}
	for _, label := range strings.Split(h, ".") {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		for _, ch := range label {
			if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' {
				continue
			}
			return false
		}
	}
	return true
}

func compileDomain(raw string) (domainMatcher, error) {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimSuffix(d, ".")
	if d == "" {
		return domainMatcher{}, errors.New("empty domain")
	}
	if strings.Contains(d, "*") {
		if !strings.HasPrefix(d, "*.") || strings.Count(d, "*") != 1 {
			return domainMatcher{}, fmt.Errorf("invalid wildcard %q (only *.example.com is supported)", raw)
		}
		suffix := strings.TrimPrefix(d, "*.")
		if !validHost(suffix) {
			return domainMatcher{}, fmt.Errorf("invalid wildcard suffix %q", suffix)
		}
		return domainMatcher{suffix: suffix}, nil
	}
	if !validHost(d) {
		return domainMatcher{}, fmt.Errorf("invalid hostname %q", raw)
	}
	return domainMatcher{exact: d}, nil
}

func compilePrefix(raw string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(strings.TrimSpace(raw))
	if err != nil {
		return netip.Prefix{}, err
	}
	return p.Masked(), nil
}

func prefixContains(outer, inner netip.Prefix) bool {
	if outer.Addr().Is4() != inner.Addr().Is4() {
		return false
	}
	return outer.Bits() <= inner.Bits() && outer.Contains(inner.Addr())
}

func prefixesOverlap(a, b netip.Prefix) bool {
	if a.Addr().Is4() != b.Addr().Is4() {
		return false
	}
	return a.Contains(b.Addr()) || b.Contains(a.Addr())
}

func appendUniqueDomain(list []domainMatcher, m domainMatcher) []domainMatcher {
	for _, existing := range list {
		if existing == m {
			return list
		}
	}
	return append(list, m)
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
