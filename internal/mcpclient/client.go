// Package mcpclient is a minimal MCP JSON-RPC client used only for the
// "Test connection" action. Runtime MCP connections are owned by opencode.
package mcpclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// Connection is the stored mcp_server_configs.connection shape.
type Connection struct {
	Command     []string          `json:"command"`
	Args        []string          `json:"args"`
	Environment map[string]string `json:"environment"`
	CWD         string            `json:"cwd"`
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers"`
}

type rpcResponse struct {
	ID     any             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// TestConnection starts/connects to a server, lists tools, and returns names.
func TestConnection(ctx context.Context, transport string, raw json.RawMessage) ([]string, error) {
	var c Connection
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, fmt.Errorf("connection JSON: %w", err)
		}
	}
	switch transport {
	case "stdio":
		return testStdio(ctx, c)
	case "http", "sse":
		return testHTTP(ctx, c)
	default:
		return nil, fmt.Errorf("unsupported transport %q", transport)
	}
}

func testStdio(parent context.Context, c Connection) ([]string, error) {
	cmdline := append([]string{}, c.Command...)
	if len(cmdline) == 0 && len(c.Args) > 0 {
		cmdline = append(cmdline, c.Args...)
	}
	if len(cmdline) == 0 {
		return nil, errors.New("stdio connection requires command[]")
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cmdline[0], cmdline[1:]...)
	if c.CWD != "" {
		cmd.Dir = c.CWD
	}
	cmd.Env = append([]string{}, baseEnv()...)
	for k, v := range c.Environment {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	defer func() {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		_ = cmd.Wait()
	}()
	reader := bufio.NewReaderSize(stdout, 4<<20)
	enc := json.NewEncoder(stdin)
	send := func(v any) error { return enc.Encode(v) }
	if err := send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2024-11-05", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "hackbot", "version": "phase6"},
	}}); err != nil {
		return nil, err
	}
	if _, err := readResult(ctx, reader, 1); err != nil {
		return nil, withStderr(err, &stderr)
	}
	_ = send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	if err := send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list", "params": map[string]any{}}); err != nil {
		return nil, err
	}
	res, err := readResult(ctx, reader, 2)
	if err != nil {
		return nil, withStderr(err, &stderr)
	}
	return toolNames(res)
}

func testHTTP(parent context.Context, c Connection) ([]string, error) {
	if strings.TrimSpace(c.URL) == "" {
		return nil, errors.New("http/sse connection requires url")
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	sessionID := ""
	do := func(id int, method string, params any) (json.RawMessage, error) {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if sessionID != "" {
			req.Header.Set("Mcp-Session-Id", sessionID)
		}
		for k, v := range c.Headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
			sessionID = sid
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 {
			return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		return parseHTTPBody(raw, id)
	}
	if _, err := do(1, "initialize", map[string]any{
		"protocolVersion": "2024-11-05", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "hackbot", "version": "phase6"},
	}); err != nil {
		return nil, err
	}
	// initialized notification (best-effort; no id)
	_, _ = do(0, "notifications/initialized", map[string]any{})
	res, err := do(2, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	return toolNames(res)
}

func parseHTTPBody(raw []byte, id int) (json.RawMessage, error) {
	trim := bytes.TrimSpace(raw)
	if len(trim) == 0 {
		return nil, errors.New("empty MCP response")
	}
	// SSE: take the last data: JSON object (notifications may precede it).
	if bytes.Contains(trim, []byte("data:")) {
		var last []byte
		for _, line := range bytes.Split(trim, []byte("\n")) {
			line = bytes.TrimSpace(line)
			if bytes.HasPrefix(line, []byte("data:")) {
				last = bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
			}
		}
		if len(last) > 0 {
			trim = last
		}
	}
	var r rpcResponse
	if err := json.Unmarshal(trim, &r); err != nil {
		return nil, fmt.Errorf("invalid MCP JSON: %w (%s)", err, truncate(string(trim), 300))
	}
	if r.Error != nil {
		return nil, fmt.Errorf("MCP error %d: %s", r.Error.Code, r.Error.Message)
	}
	return r.Result, nil
}

func readResult(ctx context.Context, r *bufio.Reader, id int) (json.RawMessage, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line, err := r.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var env rpcResponse
		if err := json.Unmarshal(line, &env); err != nil {
			continue
		}
		if fmt.Sprint(env.ID) != fmt.Sprint(id) {
			continue
		}
		if env.Error != nil {
			return nil, fmt.Errorf("MCP error %d: %s", env.Error.Code, env.Error.Message)
		}
		return env.Result, nil
	}
}

func toolNames(raw json.RawMessage) ([]string, error) {
	var out struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("tools/list result: %w", err)
	}
	names := make([]string, 0, len(out.Tools))
	for _, t := range out.Tools {
		if t.Name != "" {
			names = append(names, t.Name)
		}
	}
	if len(names) == 0 {
		return nil, errors.New("server returned no tools")
	}
	return names, nil
}

func baseEnv() []string {
	return []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/tmp", "LANG=C.UTF-8", "LC_ALL=C.UTF-8", "TERM=dumb"}
}

func withStderr(err error, stderr *bytes.Buffer) error {
	s := strings.TrimSpace(stderr.String())
	if s == "" {
		return err
	}
	return fmt.Errorf("%w (stderr: %s)", err, truncate(s, 300))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
