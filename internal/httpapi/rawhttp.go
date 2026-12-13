package httpapi

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

type rawHTTPResponse struct {
	Status int
	Header http.Header
	Body   []byte
}

// rawHTTPDo sends an HTTP/1.1 request with the request target written exactly
// as supplied. The verifier falls back to it when net/url rejects evidence URLs
// containing deliberately malformed escapes (for example the double-encoded
// traversal path used by CVE-2021-41773). Only plain http:// is supported.
func rawHTTPDo(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) (*rawHTTPResponse, error) {
	lower := strings.ToLower(rawURL)
	if !strings.HasPrefix(lower, "http://") {
		return nil, fmt.Errorf("raw HTTP fallback supports http:// only")
	}
	rest := rawURL[len("http://"):]
	authority := rest
	target := "/"
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		authority = rest[:i]
		target = rest[i:]
	}
	if authority == "" {
		return nil, fmt.Errorf("raw URL has no authority")
	}
	host, port := authority, "80"
	if h, p, err := net.SplitHostPort(authority); err == nil {
		host, port = h, p
	}
	addr := net.JoinHostPort(host, port)
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	deadline := time.Now().Add(20 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)

	if method == "" {
		method = http.MethodGet
	}
	if !strings.HasPrefix(target, "/") {
		target = "/" + target
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s HTTP/1.1\r\n", method, target)
	fmt.Fprintf(&b, "Host: %s\r\n", authority)
	for k, v := range headers {
		if strings.EqualFold(k, "Host") || strings.EqualFold(k, "Content-Length") ||
			strings.EqualFold(k, "Connection") || strings.EqualFold(k, "Transfer-Encoding") {
			continue
		}
		fmt.Fprintf(&b, "%s: %s\r\n", k, v)
	}
	if len(body) > 0 || method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
		fmt.Fprintf(&b, "Content-Length: %d\r\n", len(body))
	}
	b.WriteString("Connection: close\r\n\r\n")
	if _, err := conn.Write([]byte(b.String())); err != nil {
		return nil, err
	}
	if len(body) > 0 {
		if _, err := conn.Write(body); err != nil {
			return nil, err
		}
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: method})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return nil, err
	}
	return &rawHTTPResponse{Status: resp.StatusCode, Header: resp.Header, Body: payload}, nil
}
