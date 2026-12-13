package httpapi

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

type rawHTTPResponse struct {
	Status int
	Header http.Header
	Body   []byte
}

// verifierTLSConfig builds the TLS configuration used by both the normal
// verifier client and the raw fallback. Client certificates make mTLS targets
// verifiable; the CA file adds a private trust root.
func verifierTLSConfig(serverName string) (*tls.Config, error) {
	cfg := &tls.Config{ServerName: serverName, MinVersion: tls.VersionTLS12}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("HACKBOT_VERIFIER_TLS_INSECURE"))) {
	case "1", "true", "yes":
		cfg.InsecureSkipVerify = true // lab-only opt-in
	}
	if ca := strings.TrimSpace(os.Getenv("HACKBOT_VERIFIER_TLS_CA")); ca != "" {
		pem, err := os.ReadFile(ca)
		if err != nil {
			return nil, fmt.Errorf("read HACKBOT_VERIFIER_TLS_CA: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("HACKBOT_VERIFIER_TLS_CA contains no PEM certificates")
		}
		cfg.RootCAs = pool
	}
	certFile := strings.TrimSpace(os.Getenv("HACKBOT_VERIFIER_TLS_CERT"))
	keyFile := strings.TrimSpace(os.Getenv("HACKBOT_VERIFIER_TLS_KEY"))
	if certFile != "" || keyFile != "" {
		if certFile == "" || keyFile == "" {
			return nil, fmt.Errorf("both HACKBOT_VERIFIER_TLS_CERT and HACKBOT_VERIFIER_TLS_KEY are required")
		}
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return nil, fmt.Errorf("load verifier client certificate: %w", err)
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	return cfg, nil
}

// verifierHTTPClient is the normal (URL-parseable) verifier transport. It
// supports private CAs and client certificates for mTLS evidence.
func verifierHTTPClient() (*http.Client, error) {
	cfg, err := verifierTLSConfig("")
	if err != nil {
		return nil, err
	}
	tr := &http.Transport{TLSClientConfig: cfg}
	return &http.Client{
		Timeout:   20 * time.Second,
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

// rawHTTPDo sends an HTTP/1.1 request with the request target written exactly
// as supplied. The verifier falls back to it when net/url rejects evidence URLs
// containing deliberately malformed escapes (for example the double-encoded
// traversal path used by CVE-2021-41773). http:// and https:// are supported;
// https uses the verifier TLS config (CA and optional client certificate).
func rawHTTPDo(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) (*rawHTTPResponse, error) {
	lower := strings.ToLower(rawURL)
	scheme := ""
	switch {
	case strings.HasPrefix(lower, "http://"):
		scheme = "http"
	case strings.HasPrefix(lower, "https://"):
		scheme = "https"
	default:
		return nil, fmt.Errorf("raw HTTP fallback supports http:// and https:// only")
	}
	rest := rawURL[len(scheme)+3:]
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
	if scheme == "https" {
		port = "443"
	}
	if h, p, err := net.SplitHostPort(authority); err == nil {
		host, port = h, p
	}
	host = strings.Trim(host, "[]")
	addr := net.JoinHostPort(host, port)
	dialer := net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	var err error
	if scheme == "https" {
		cfg, cfgErr := verifierTLSConfig(host)
		if cfgErr != nil {
			return nil, cfgErr
		}
		conn, err = tls.DialWithDialer(&dialer, "tcp", addr, cfg)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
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
