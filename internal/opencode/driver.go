package opencode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// CLIRunner executes `opencode run --standalone --format json`.
type CLIRunner struct {
	Bin    string
	Logger *slog.Logger
}

// NewCLIRunner returns a runner using bin (default "opencode").
func NewCLIRunner(bin string, logger *slog.Logger) *CLIRunner {
	if bin == "" {
		bin = "opencode"
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &CLIRunner{Bin: bin, Logger: logger}
}

// Run starts one session and streams its JSON events to sink.
func (r *CLIRunner) Run(ctx context.Context, spec SessionSpec, sink Sink) (Result, error) {
	var res Result
	if sink == nil {
		sink = NopSink{}
	}
	if spec.Workspace == "" {
		return res, errors.New("opencode: empty workspace")
	}
	if spec.Agent == "" {
		spec.Agent = string(spec.Role)
	}
	timeout := spec.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	args := []string{"run", "--standalone", "--agent", spec.Agent, "--format", "json"}
	if spec.Model != "" {
		args = append(args, "--model", spec.Model)
	}
	args = append(args, spec.Prompt)

	cmd := exec.CommandContext(runCtx, r.Bin, args...)
	cmd.Dir = spec.Workspace
	cmd.Env = spec.Env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return res, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return res, err
	}
	if err := cmd.Start(); err != nil {
		return res, fmt.Errorf("opencode start: %w", err)
	}

	var (
		usage         Usage
		text          strings.Builder
		errMsg        string
		sessionID     string
		stepCount     int
		budgetHit     atomic.Bool
		doneSeen      atomic.Bool
		stderrBuf     cappedBuffer
		scanWG        sync.WaitGroup
		sessionIDOnce sync.Once
	)
	emitSession := func(id string) {
		if id == "" {
			return
		}
		sessionIDOnce.Do(func() { sink.OnSessionID(id) })
	}

	// Done-file watcher: stop the process once the plugin has persisted the
	// structured output, after a short grace period for the final turn.
	watchDone := func() {
		if len(spec.DoneFiles) == 0 {
			return
		}
		ticker := time.NewTicker(300 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				all := true
				for _, f := range spec.DoneFiles {
					if _, err := os.Stat(f); err != nil {
						all = false
						break
					}
				}
				if all {
					doneSeen.Store(true)
					time.Sleep(1500 * time.Millisecond)
					cancel()
					return
				}
			}
		}
	}
	go watchDone()

	scanWG.Add(1)
	go func() {
		defer scanWG.Done()
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
		for scanner.Scan() {
			line := scanner.Bytes()
			if len(strings.TrimSpace(string(line))) == 0 {
				continue
			}
			var raw map[string]any
			dec := json.NewDecoder(strings.NewReader(string(line)))
			dec.UseNumber()
			if err := dec.Decode(&raw); err != nil {
				if r.Logger != nil {
					r.Logger.Debug("opencode non-json output", "line", truncateString(string(line), 240))
				}
				continue
			}
			typ, _ := raw["type"].(string)
			if sid, _ := raw["sessionID"].(string); sid != "" {
				sessionID = sid
				emitSession(sid)
			}
			part, _ := raw["part"].(map[string]any)
			ev := Event{Type: typ, SessionID: sessionID, Raw: raw, At: time.Now()}
			switch typ {
			case "text":
				if part != nil {
					ev.Text = asString(part["text"])
					text.WriteString(ev.Text)
				}
			case "tool_use":
				if part != nil {
					ev.Tool = asString(part["tool"])
					state, _ := part["state"].(map[string]any)
					if state != nil {
						ev.Input = state["input"]
						ev.Output = state["output"]
						if ev.Output == nil {
							if meta, _ := state["metadata"].(map[string]any); meta != nil {
								ev.Output = meta["content"]
							}
						}
						if st, _ := state["status"].(string); st != "" {
							ev.Type = "tool_use"
						}
					}
				}
			case "step_finish":
				stepCount++
				usage.Turns = stepCount
				if part != nil {
					if cost, ok := asFloat(part["cost"]); ok {
						usage.Cost += cost
					}
					if toks, _ := part["tokens"].(map[string]any); toks != nil {
						usage.InputTokens += asInt(toks["input"])
						usage.OutputTokens += asInt(toks["output"])
						usage.ReasoningTokens += asInt(toks["reasoning"])
					}
				}
				sink.OnUsage(usage)
				if spec.Budget != nil && !spec.Budget(usage) {
					budgetHit.Store(true)
					cancel()
				}
			case "error":
				if e, _ := raw["error"].(map[string]any); e != nil {
					errMsg = asString(e["message"])
					ev.Error = errMsg
				}
			}
			if typ != "" {
				sink.OnEvent(ev)
			}
		}
	}()

	scanWG.Add(1)
	go func() {
		defer scanWG.Done()
		_, _ = io.Copy(&stderrBuf, io.LimitReader(stderr, 256*1024))
	}()

	waitErr := cmd.Wait()
	scanWG.Wait()
	res.ExitCode = -1
	if cmd.ProcessState != nil {
		res.ExitCode = cmd.ProcessState.ExitCode()
	}
	res.OpenCodeSessionID = sessionID
	res.Text = text.String()
	res.Stderr = truncateString(stderrBuf.String(), 8192)
	res.Done = doneSeen.Load() || allFilesExist(spec.DoneFiles)

	if usage.TotalTokens() == 0 {
		usage.InputTokens = int64(len(spec.Prompt)) / 4
		usage.OutputTokens = int64(text.Len()) / 4
		if usage.Turns == 0 {
			usage.Turns = 1
		}
		usage.Estimated = true
		sink.OnUsage(usage)
	}
	res.Usage = usage

	switch {
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		res.Err = fmt.Errorf("opencode session timed out after %s", timeout)
		return res, res.Err
	case ctx.Err() != nil:
		res.Err = ctx.Err()
		return res, ctx.Err()
	case budgetHit.Load():
		res.Err = ErrBudgetExceeded
		return res, ErrBudgetExceeded
	case res.Done:
		// The structured output is on disk; a SIGKILL after done is expected.
		return res, nil
	case waitErr != nil:
		msg := errMsg
		if msg == "" {
			msg = strings.TrimSpace(stderrBuf.String())
		}
		if msg == "" {
			msg = waitErr.Error()
		}
		res.Err = fmt.Errorf("opencode exited %d: %s", res.ExitCode, truncateString(msg, 2000))
		return res, res.Err
	case errMsg != "":
		res.Err = errors.New(errMsg)
		return res, res.Err
	default:
		return res, nil
	}
}

func allFilesExist(files []string) bool {
	if len(files) == 0 {
		return false
	}
	for _, f := range files {
		if _, err := os.Stat(f); err != nil {
			return false
		}
	}
	return true
}

type cappedBuffer struct {
	b strings.Builder
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	const max = 256 * 1024
	if b.b.Len() < max {
		remaining := max - b.b.Len()
		if len(p) > remaining {
			b.b.Write(p[:remaining])
		} else {
			b.b.Write(p)
		}
	}
	return len(p), nil
}

func (b *cappedBuffer) String() string { return b.b.String() }

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case nil:
		return ""
	default:
		return fmt.Sprint(x)
	}
}

func asInt(v any) int64 {
	switch x := v.(type) {
	case json.Number:
		n, _ := x.Int64()
		return n
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	default:
		return 0
	}
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case float64:
		return x, true
	case int64:
		return float64(x), true
	default:
		return 0, false
	}
}

func truncateString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
