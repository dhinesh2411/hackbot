package httpapi_test

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// rawEchoServer accepts raw TCP connections and echoes the request body as the
// response body. It deliberately does not parse the request target, so it can
// accept malformed escapes such as the double-encoded traversal path used by
// CVE-2021-41773.
func rawEchoServer(t *testing.T, conns int) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for i := 0; i < conns; i++ {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				if _, err := br.ReadString('\n'); err != nil {
					return
				}
				contentLength := 0
				for {
					line, err := br.ReadString('\n')
					if err != nil {
						return
					}
					if line == "\r\n" || line == "\n" {
						break
					}
					if strings.HasPrefix(strings.ToLower(line), "content-length:") {
						contentLength, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(strings.ToLower(line), "content-length:")))
					}
				}
				body := make([]byte, contentLength)
				if _, err := io.ReadFull(br, body); err != nil {
					return
				}
				resp := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
					len(body), string(body))
				_, _ = c.Write([]byte(resp))
			}(conn)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

func TestVerifierRawHTTPFallbackAndStringBody(t *testing.T) {
	addr, closeFn := rawEchoServer(t, 2)
	defer closeFn()
	_, portStr, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portStr)

	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "raw-http-verifier", map[string]any{
		"allowed_domains": []string{}, "allowed_cidrs": []string{"127.0.0.1/32"},
		"allowed_ports": []int{port}, "allowed_schemes": []string{"http"},
	})
	defer e.expect(http.MethodDelete, "/api/engagements/"+eng+"?confirm=true", nil, http.StatusNoContent)
	task := makeTask(t, e, eng)

	// Deliberately invalid escapes: net/url rejects this, but the raw fallback
	// must send the exact request target and the exact (unquoted) string body.
	rawURL := "http://" + addr + "/cgi-bin/%%32%65%%32%65/bin/sh"
	body := "echo;id"
	ev := makeEvidence(t, e, task, map[string]any{
		"method": "POST", "url": rawURL, "body": body,
		"headers": map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	}, map[string]any{"status": 200, "body": body, "headers": map[string]string{"Content-Type": "text/plain"}}, rawURL, "POST", 200, "")

	f := e.expect(http.MethodPost, "/api/findings", map[string]any{
		"task_id": task, "title": "raw fallback RCE", "severity": "critical",
		"poc": map[string]any{}, "evidence_id": ev,
	}, http.StatusCreated)
	v := e.expect(http.MethodPost, "/api/findings/"+str(f["id"])+"/verify", map[string]any{
		"mode": "normalized", "expect": "same",
	}, http.StatusOK)
	if str(v["verification_status"]) != "eligible" {
		t.Fatalf("raw fallback verify = %v", v)
	}
	attempts, _ := v["attempts"].([]any)
	if len(attempts) != 2 {
		t.Fatalf("attempts = %v", v["attempts"])
	}
	if got := str(obj(attempts[0])["transport"]); got != "raw" {
		t.Fatalf("attempt transport = %q want raw", got)
	}
}

func TestVerifierStringBodyIsNotJSONQuoted(t *testing.T) {
	// A normal http URL with a string body must reproduce exactly, without
	// wrapping the body in JSON quotes.
	addr, closeFn := rawEchoServer(t, 2)
	defer closeFn()
	_, portStr, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portStr)
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "string-body-verifier", map[string]any{
		"allowed_domains": []string{}, "allowed_cidrs": []string{"127.0.0.1/32"},
		"allowed_ports": []int{port}, "allowed_schemes": []string{"http"},
	})
	defer e.expect(http.MethodDelete, "/api/engagements/"+eng+"?confirm=true", nil, http.StatusNoContent)
	task := makeTask(t, e, eng)
	u := "http://" + addr + "/cgi-bin/echo"
	body := "echo;id"
	ev := makeEvidence(t, e, task, map[string]any{
		"method": "POST", "url": u, "body": body,
		"headers": map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	}, map[string]any{"status": 200, "body": body, "headers": map[string]string{"Content-Type": "text/plain"}}, u, "POST", 200, "")
	f := e.expect(http.MethodPost, "/api/findings", map[string]any{
		"task_id": task, "title": "string body exact", "severity": "critical",
		"poc": map[string]any{}, "evidence_id": ev,
	}, http.StatusCreated)
	v := e.expect(http.MethodPost, "/api/findings/"+str(f["id"])+"/verify", map[string]any{}, http.StatusOK)
	if str(v["verification_status"]) != "eligible" {
		t.Fatalf("string body verify = %v", v)
	}
}
