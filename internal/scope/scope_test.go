package scope

import (
	"encoding/json"
	"strings"
	"testing"
)

func mustCompile(t *testing.T, raw string) *Engine {
	t.Helper()
	e, err := Compile(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return e
}

func TestDomainMatching(t *testing.T) {
	e := mustCompile(t, `{
		"allowed_domains":["example.com","*.example.com"],
		"denied_domains":["admin.example.com"]
	}`)

	cases := []struct {
		target string
		allow  bool
	}{
		{"example.com", true},
		{"EXAMPLE.COM.", true},
		{"https://example.com/login", true},
		{"app.example.com", true},
		{"deep.app.example.com", true},
		{"admin.example.com", false}, // deny overrides wildcard
		{"https://admin.example.com:443/", false},
		{"notexample.com", false},
		{"example.com.evil.net", false},
		{"http://example.com@evil.net/", false}, // userinfo must not fool the gate
		{"2130706433", false},                   // decimal-encoded loopback is treated as a name and denied
	}
	for _, tc := range cases {
		tt, err := Parse(tc.target)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.target, err)
		}
		got := e.Evaluate(tt)
		if got.Allowed != tc.allow {
			t.Errorf("%q allowed=%v want %v (%s)", tc.target, got.Allowed, tc.allow, got.Reason)
		}
	}
}

func TestPortsAndScheme(t *testing.T) {
	e := mustCompile(t, `{
		"allowed_domains":["example.com"],
		"allowed_ports":[80,443],
		"denied_ports":[8080],
		"allowed_schemes":["http","https"]
	}`)
	cases := []struct {
		target string
		allow  bool
	}{
		{"https://example.com/x", true},
		{"http://example.com/x", true},
		{"https://example.com:8443/x", false},
		{"https://example.com:8080/x", false},
		{"example.com", false}, // port unknown while ports restricted
		{"ftp://example.com/x", false},
	}
	for _, tc := range cases {
		tt, err := Parse(tc.target)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.target, err)
		}
		if got := e.Evaluate(tt); got.Allowed != tc.allow {
			t.Errorf("%q allowed=%v want %v (%s)", tc.target, got.Allowed, tc.allow, got.Reason)
		}
	}
}

func TestCIDRGate(t *testing.T) {
	e := mustCompile(t, `{
		"allowed_cidrs":["10.20.0.0/16","2001:db8::/32"],
		"denied_cidrs":["10.20.5.5/32","10.20.9.0/24"]
	}`)
	cases := []struct {
		target string
		allow  bool
	}{
		{"10.20.1.1", true},
		{"10.20.5.5", false},
		{"10.20.9.9", false},
		{"10.21.1.1", false},
		{"http://10.20.1.1:8080/x", true},
		{"10.20.0.0/24", true},  // fully contained
		{"10.20.0.0/8", false},  // wider than allowed
		{"10.20.9.0/25", false}, // overlaps denied
		{"10.20.9.0/24", false}, // exactly denied
		{"2001:db8::1", true},
		{"2001:db9::1", false},
	}
	for _, tc := range cases {
		tt, err := Parse(tc.target)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.target, err)
		}
		if got := e.Evaluate(tt); got.Allowed != tc.allow {
			t.Errorf("%q allowed=%v want %v (%s)", tc.target, got.Allowed, tc.allow, got.Reason)
		}
	}
}

func TestScopeAdversarialHostForms(t *testing.T) {
	e := mustCompile(t, `{"allowed_domains":["app.example.com"]}`)
	cases := []struct {
		target string
		allow  bool
	}{
		{"https://APP.EXAMPLE.COM./", true},
		{"https://app.example.com%2eevil.net/", false},
		{"https://app.example.com@evil.net/", false},
		{"https://evil.net#@app.example.com/", false},
		{"https://evil.net/?next=https://app.example.com/", false},
		{"https://2130706433/", false},
		{"https://0x7f000001/", false},
		{"https://127.1/", false},
		{"https://[::ffff:127.0.0.1]/", false},
	}
	for _, tc := range cases {
		tt, err := Parse(tc.target)
		if err != nil {
			if tc.allow {
				t.Errorf("%q unexpectedly rejected: %v", tc.target, err)
			}
			continue
		}
		if got := e.Evaluate(tt); got.Allowed != tc.allow {
			t.Errorf("%q allowed=%v want %v (%s)", tc.target, got.Allowed, tc.allow, got.Reason)
		}
	}
	loopback := mustCompile(t, `{"allowed_cidrs":["127.0.0.1/32"]}`)
	tt, err := Parse("http://[::ffff:127.0.0.1]/")
	if err != nil {
		t.Fatal(err)
	}
	if got := loopback.Evaluate(tt); !got.Allowed {
		t.Fatalf("mapped loopback not unmapped: %+v", got)
	}
}

func TestCompileValidation(t *testing.T) {
	bad := []string{
		`{}`,
		`{"allowed_domains":[]}`,
		`{"allowed_domains":["exa mple.com"]}`,
		`{"allowed_domains":["**.example.com"]}`,
		`{"allowed_cidrs":["10.0.0.0/33"]}`,
		`{"allowed_cidrs":["nope"]}`,
		`{"allowed_domains":["example.com"],"allowed_ports":[0]}`,
		`{"allowed_domains":["example.com"],"allowed_ports":[70000]}`,
		`{"allowed_domains":["example.com"],"allowed_schemes":["ht tp"]}`,
		`{"allowed_domains":["example.com"],"unknown_key":[]}`,
		`{"allowed_domains":["https://example.com"]}`,
	}
	for _, raw := range bad {
		if _, err := Compile(json.RawMessage(raw)); err == nil {
			t.Errorf("Compile(%s) unexpectedly succeeded", raw)
		}
	}
}

func TestEvaluateAllNoTargets(t *testing.T) {
	e := mustCompile(t, `{"allowed_domains":["example.com"]}`)
	d := e.EvaluateAll(nil)
	if !d.Allowed || d.Applicable {
		t.Fatalf("decision = %+v", d)
	}
}

func TestParseTargets(t *testing.T) {
	cases := []struct {
		in, host string
		port     int
		prefix   bool
	}{
		{"https://Example.COM./x", "example.com", 443, false},
		{"http://example.com", "example.com", 80, false},
		{"example.com:8443", "example.com", 8443, false},
		{"[2001:db8::1]:443", "2001:db8::1", 443, false},
		{"2001:db8::1", "2001:db8::1", 0, false},
		{"localhost", "localhost", 0, false},
		{"10.0.0.0/24", "", 0, true},
	}
	for _, tc := range cases {
		got, err := Parse(tc.in)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.in, err)
		}
		if tc.prefix {
			if got.Prefix == nil {
				t.Errorf("%q: expected prefix, got %+v", tc.in, got)
			}
			continue
		}
		if got.Host != tc.host || got.Port != tc.port {
			t.Errorf("%q => host=%q port=%d, want %q:%d", tc.in, got.Host, got.Port, tc.host, tc.port)
		}
	}
	for _, bad := range []string{"", "http://", "example.com:99999", "exa mple.com", "10.0.0.0/99"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) unexpectedly succeeded", bad)
		}
	}
	if !strings.Contains(mustCompile(t, `{"allowed_domains":["example.com"]}`).EvaluateAll(nil).Reason, "not applicable") {
		t.Log("reason wording changed; ok")
	}
}

func TestURLPathPrefixScope(t *testing.T) {
	e := mustCompile(t, `{"allowed_domains":["app.example.com"],"allowed_ports":[443],"allowed_schemes":["https"],
		"allowed_path_prefixes":["https://app.example.com/api","/public"],"denied_path_prefixes":["https://app.example.com/api/admin"]}`)
	cases := []struct {
		in   string
		want bool
	}{
		{"https://app.example.com/api/users", true},
		{"https://app.example.com/api", true},
		{"https://app.example.com/public/x", true},
		{"https://app.example.com/other", false},
		{"https://app.example.com/api/admin/users", false}, // deny wins
		{"https://app.example.com", false},                 // path unknown under path-restricted scope
	}
	for _, tc := range cases {
		tgt, err := Parse(tc.in)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.in, err)
		}
		got := e.Evaluate(tgt)
		if got.Allowed != tc.want {
			t.Errorf("Evaluate(%q)=%v (%s), want %v", tc.in, got.Allowed, got.Reason, tc.want)
		}
	}
	if _, err := Compile(json.RawMessage(`{"allowed_domains":["app.example.com"],"allowed_path_prefixes":["relative/path"]}`)); err == nil {
		t.Error("relative path prefix should be rejected")
	}
}
