package auth

import (
	"bytes"
	"testing"
	"time"
)

func TestIssueAndParse(t *testing.T) {
	m, err := New(bytes.Repeat([]byte{1}, 32), "admin", "correct horse", "", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Authenticate("admin", "correct horse") {
		t.Fatal("valid credentials rejected")
	}
	if m.Authenticate("admin", "wrong") || m.Authenticate("nobody", "correct horse") {
		t.Fatal("invalid credentials accepted")
	}
	tok, exp, err := m.Issue("admin")
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(exp) < 50*time.Minute {
		t.Fatalf("unexpected expiry %s", exp)
	}
	claims, err := m.Parse(tok)
	if err != nil {
		t.Fatal(err)
	}
	if claims.User != "admin" || claims.Subject != "admin" {
		t.Fatalf("claims = %+v", claims)
	}
}

func TestRejectsWrongSecretAndAlg(t *testing.T) {
	a, _ := New(bytes.Repeat([]byte{1}, 32), "admin", "pw", "", time.Hour)
	b, _ := New(bytes.Repeat([]byte{2}, 32), "admin", "pw", "", time.Hour)
	tok, _, _ := a.Issue("admin")
	if _, err := b.Parse(tok); err == nil {
		t.Fatal("token accepted under a different secret")
	}
	// alg=none must be rejected by WithValidMethods.
	none := "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0.eyJ1c3IiOiJhZG1pbiIsImlzcyI6ImhhY2tib3QiLCJleHAiOjk5OTk5OTk5OTl9."
	if _, err := a.Parse(none); err == nil {
		t.Fatal("alg=none token accepted")
	}
}

func TestPasswordHashPath(t *testing.T) {
	m1, err := New(bytes.Repeat([]byte{1}, 32), "admin", "pw", "", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tok, _, _ := m1.Issue("admin")
	_ = tok
	m2, err := New(bytes.Repeat([]byte{1}, 32), "admin", "pw", "", time.Hour)
	if err != nil || !m2.Authenticate("admin", "pw") {
		t.Fatal("password path failed")
	}
}
