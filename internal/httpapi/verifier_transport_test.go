package httpapi_test

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testCert(t *testing.T, cn string, isCA bool, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) ([]byte, []byte, *x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  isCA,
	}
	if isCA {
		tmpl.KeyUsage |= x509.KeyUsageCertSign
	}
	if ip := net.ParseIP("127.0.0.1"); ip != nil && !isCA {
		tmpl.IPAddresses = []net.IP{ip}
		tmpl.DNSNames = []string{"localhost"}
	}
	if parent == nil {
		parent = tmpl
		parentKey = key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return certPEM, keyPEM, cert, key
}

// rawTLSEchoServer is the TLS counterpart of rawEchoServer. It deliberately
// does not parse the request target, so malformed traversal escapes are
// accepted and echoed back.
func rawTLSEchoServer(t *testing.T, conns int) (string, func()) {
	t.Helper()
	certPEM, keyPEM, _, _ := testCert(t, "127.0.0.1", false, nil, nil)
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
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
				resp := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), string(body))
				_, _ = c.Write([]byte(resp))
			}(conn)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

func TestVerifierHTTPSRawFallback(t *testing.T) {
	addr, closeFn := rawTLSEchoServer(t, 2)
	defer closeFn()
	_, portStr, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portStr)
	t.Setenv("HACKBOT_VERIFIER_TLS_INSECURE", "1")

	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "https-raw-verifier", map[string]any{
		"allowed_domains": []string{}, "allowed_cidrs": []string{"127.0.0.1/32"},
		"allowed_ports": []int{port}, "allowed_schemes": []string{"https"},
	})
	defer e.expect(http.MethodDelete, "/api/engagements/"+eng+"?confirm=true", nil, http.StatusNoContent)
	task := makeTask(t, e, eng)
	rawURL := "https://" + addr + "/cgi-bin/%%32%65%%32%65/bin/sh"
	body := "echo;id"
	ev := makeEvidence(t, e, task, map[string]any{
		"method": "POST", "url": rawURL, "body": body,
		"headers": map[string]string{"Content-Type": "application/x-www-form-urlencoded"},
	}, map[string]any{"status": 200, "body": body, "headers": map[string]string{"Content-Type": "text/plain"}}, rawURL, "POST", 200, "")
	f := e.expect(http.MethodPost, "/api/findings", map[string]any{
		"task_id": task, "title": "https raw fallback", "severity": "critical",
		"poc": map[string]any{}, "evidence_id": ev,
	}, http.StatusCreated)
	v := e.expect(http.MethodPost, "/api/findings/"+str(f["id"])+"/verify", map[string]any{"mode": "normalized"}, http.StatusOK)
	if str(v["verification_status"]) != "eligible" {
		t.Fatalf("https raw verify = %v", v)
	}
	attempts, _ := v["attempts"].([]any)
	if len(attempts) == 0 || str(obj(attempts[0])["transport"]) != "raw" {
		t.Fatalf("https raw transport = %v", v["attempts"])
	}
	got := e.expect(http.MethodGet, "/api/findings/"+str(f["id"]), nil, http.StatusOK)
	if str(got["status"]) != "verified" {
		t.Fatalf("finding status after eligible = %v", got["status"])
	}
}

func TestVerifierMTLSClientCertificate(t *testing.T) {
	caPEM, _, caCert, caKey := testCert(t, "test-ca", true, nil, nil)
	clientPEM, clientKeyPEM, _, _ := testCert(t, "verifier-client", false, caCert, caKey)
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("ca pool")
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			http.Error(w, "no client cert", http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(body)
	}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	srv.StartTLS()
	defer srv.Close()

	dir := t.TempDir()
	certFile := filepath.Join(dir, "client.pem")
	keyFile := filepath.Join(dir, "client.key")
	if err := os.WriteFile(certFile, clientPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, clientKeyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HACKBOT_VERIFIER_TLS_INSECURE", "1")
	t.Setenv("HACKBOT_VERIFIER_TLS_CERT", certFile)
	t.Setenv("HACKBOT_VERIFIER_TLS_KEY", keyFile)

	e := newEnv(t)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	eng := makeEngagementWithScope(t, e, "mtls-verifier", map[string]any{
		"allowed_domains": []string{}, "allowed_cidrs": []string{"127.0.0.1/32"},
		"allowed_ports": []int{port}, "allowed_schemes": []string{"https"},
	})
	defer e.expect(http.MethodDelete, "/api/engagements/"+eng+"?confirm=true", nil, http.StatusNoContent)
	task := makeTask(t, e, eng)
	body := "mtls-body"
	ev := makeEvidence(t, e, task, map[string]any{
		"method": "POST", "url": srv.URL + "/echo", "body": body,
		"headers": map[string]string{"Content-Type": "text/plain"},
	}, map[string]any{"status": 200, "body": body, "headers": map[string]string{"Content-Type": "text/plain"}}, srv.URL+"/echo", "POST", 200, "")
	f := e.expect(http.MethodPost, "/api/findings", map[string]any{
		"task_id": task, "title": "mtls replay", "severity": "high",
		"poc": map[string]any{}, "evidence_id": ev,
	}, http.StatusCreated)
	v := e.expect(http.MethodPost, "/api/findings/"+str(f["id"])+"/verify", map[string]any{"mode": "normalized"}, http.StatusOK)
	if str(v["verification_status"]) != "eligible" {
		t.Fatalf("mtls verify = %v", v)
	}
}

func TestVerifierMultipartAndBinaryBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/multipart":
			if err := r.ParseMultipartForm(2 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if r.FormValue("field") != "value" {
				http.Error(w, "missing field", http.StatusBadRequest)
				return
			}
			f, _, err := r.FormFile("file")
			if err != nil {
				http.Error(w, "missing file", http.StatusBadRequest)
				return
			}
			defer f.Close()
			b, _ := io.ReadAll(f)
			if string(b) != "payload" {
				http.Error(w, "bad file", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("ok"))
		case "/binary":
			b, _ := io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write(b)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	e := newEnv(t)
	eng := makeEngagementWithScope(t, e, "multipart-verifier", map[string]any{
		"allowed_domains": []string{}, "allowed_cidrs": []string{"127.0.0.1/32"},
		"allowed_ports": []int{port}, "allowed_schemes": []string{"http"},
	})
	defer e.expect(http.MethodDelete, "/api/engagements/"+eng+"?confirm=true", nil, http.StatusNoContent)
	task := makeTask(t, e, eng)

	fileB64 := base64.StdEncoding.EncodeToString([]byte("payload"))
	ev := makeEvidence(t, e, task, map[string]any{
		"method": "POST", "url": srv.URL + "/multipart",
		"multipart": map[string]any{
			"fields": map[string]string{"field": "value"},
			"files":  []any{map[string]any{"field": "file", "filename": "a.txt", "content_type": "text/plain", "content_b64": fileB64}},
		},
	}, map[string]any{"status": 200, "body": "ok", "headers": map[string]string{"Content-Type": "text/plain"}}, srv.URL+"/multipart", "POST", 200, "")
	f := e.expect(http.MethodPost, "/api/findings", map[string]any{
		"task_id": task, "title": "multipart replay", "severity": "high",
		"poc": map[string]any{}, "evidence_id": ev,
	}, http.StatusCreated)
	v := e.expect(http.MethodPost, "/api/findings/"+str(f["id"])+"/verify", map[string]any{"mode": "normalized"}, http.StatusOK)
	if str(v["verification_status"]) != "eligible" {
		t.Fatalf("multipart verify = %v", v)
	}

	bin := base64.StdEncoding.EncodeToString([]byte("binary-body"))
	ev2 := makeEvidence(t, e, task, map[string]any{
		"method": "POST", "url": srv.URL + "/binary", "body_b64": bin,
		"headers": map[string]string{"Content-Type": "application/octet-stream"},
	}, map[string]any{"status": 200, "body": "binary-body", "headers": map[string]string{"Content-Type": "text/plain"}}, srv.URL+"/binary", "POST", 200, "")
	f2 := e.expect(http.MethodPost, "/api/findings", map[string]any{
		"task_id": task, "title": "binary body replay", "severity": "high",
		"poc": map[string]any{}, "evidence_id": ev2,
	}, http.StatusCreated)
	v2 := e.expect(http.MethodPost, "/api/findings/"+str(f2["id"])+"/verify", map[string]any{"mode": "normalized"}, http.StatusOK)
	if str(v2["verification_status"]) != "eligible" {
		t.Fatalf("binary verify = %v", v2)
	}
}

var _ = tls.VersionTLS12
