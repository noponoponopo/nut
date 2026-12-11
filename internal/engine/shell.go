package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

var (
	reFormal   = regexp.MustCompile(`\b(tlc|tla|apalache|alloy|lean|coq|z3|kani)\b`)
	reType     = regexp.MustCompile(`\b(tsc|mypy|pyright|cargo check|go vet|go build)\b`)
	reStatic   = regexp.MustCompile(`\b(semgrep|eslint|biome|clippy|ruff|ast-grep|sg|staticcheck|golangci-lint)\b`)
	reProperty = regexp.MustCompile(`\b(fast-check|hypothesis|proptest|quickcheck|fuzz)\b`)
	reE2E      = regexp.MustCompile(`\b(playwright|cypress|selenium|puppeteer)\b`)
	reTest     = regexp.MustCompile(`\b(test|pytest|vitest|jest)\b`)

	defaultSecretPatterns = []*regexp.Regexp{
		regexp.MustCompile(`sk-[A-Za-z0-9_-]{20,}`),
		regexp.MustCompile(`ghp_[A-Za-z0-9]{20,}`),
		regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
		regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._-]{20,}`),
	}
)

func InferShellGuarantee(command string) ir.GuaranteeLevel {
	lower := strings.ToLower(command)
	switch {
	case reFormal.MatchString(lower):
		return ir.GuaranteeFormal
	case reType.MatchString(lower):
		return ir.GuaranteeType
	case reStatic.MatchString(lower):
		return ir.GuaranteeStatic
	case reProperty.MatchString(lower):
		return ir.GuaranteeProperty
	case reE2E.MatchString(lower):
		return ir.GuaranteeE2E
	case reTest.MatchString(lower):
		return ir.GuaranteeTest
	default:
		return ir.GuaranteeCustom
	}
}

func ParseDuration(raw string, fallback time.Duration) time.Duration {
	if raw == "" {
		return fallback
	}
	if d, err := time.ParseDuration(strings.TrimSpace(raw)); err == nil {
		return d
	}
	return fallback
}

func RedactSecrets(text string, extraPatterns []string) string {
	out := text
	for _, re := range defaultSecretPatterns {
		out = re.ReplaceAllString(out, "[REDACTED]")
	}
	for _, raw := range extraPatterns {
		if raw == "" {
			continue
		}
		if re, err := regexp.Compile(raw); err == nil {
			out = re.ReplaceAllString(out, "[REDACTED]")
		}
	}
	return out
}

func BuildProcessEnv(block ir.RawBlock, extraEnv map[string]string) []string {
	envMap := make(map[string]string)
	if block.HasFlag("isolate-env") {
		for _, k := range []string{"PATH", "HOME", "TMPDIR", "USER", "LANG"} {
			if v, ok := os.LookupEnv(k); ok {
				envMap[k] = v
			}
		}
	} else {
		for _, entry := range os.Environ() {
			if k, v, ok := strings.Cut(entry, "="); ok {
				envMap[k] = v
			}
		}
	}
	for k, v := range extraEnv {
		envMap[k] = v
	}
	if seed := block.Field("seed"); seed != "" {
		envMap["NUT_SEED"] = seed
	}
	for _, entry := range block.Fields["env"] {
		if k, v, ok := strings.Cut(entry, "="); ok {
			envMap[strings.TrimSpace(k)] = v
		}
	}
	keys := make([]string, 0, len(envMap))
	for k := range envMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	env := make([]string, 0, len(keys))
	for _, k := range keys {
		env = append(env, k+"="+envMap[k])
	}
	return env
}

func ShellCommandContext(ctx context.Context, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = time.Second
	return cmd
}

func RunShellCommand(cmd *exec.Cmd) error {
	err := cmd.Run()
	if cmd.Process != nil && cmd.Cancel != nil {
		_ = cmd.Cancel()
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		return fmt.Errorf("shell child processes kept output open: %w", err)
	}
	return err
}

func RunShellCheck(cwd string, block ir.RawBlock, extraEnv map[string]string, explicitGuarantee ir.GuaranteeLevel) (result ir.CheckResult) {
	start := time.Now()
	command := block.Field("run")
	if command == "" {
		command = block.Field("cmd")
	}
	if command == "" {
		command = block.Field("command")
	}
	if command == "" && len(block.Lines) > 0 {
		command = strings.Join(block.Lines, " && ")
	}

	guarantee := explicitGuarantee
	if guarantee == "" {
		guarantee = InferShellGuarantee(command)
	}

	if strings.TrimSpace(command) == "" {
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusError,
			Guarantee: guarantee,
			Summary:   "No command specified in `run:` field.",
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence:  ir.Evidence{Engine: "builtin:shell", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
		}
	}

	workDir := cwd
	if sub := block.Field("cwd"); sub != "" {
		if filepath.IsAbs(sub) {
			workDir = sub
		} else {
			workDir = filepath.Join(cwd, sub)
		}
	}

	env := BuildProcessEnv(block, extraEnv)
	redacts := block.Fields["redact"]
	timeout := ParseDuration(block.Field("timeout"), 60*time.Second)

	if setupCmd := block.Field("setup"); setupCmd != "" {
		if out, err := runShellHook(workDir, env, setupCmd, timeout); err != nil {
			return ir.CheckResult{
				Name:      block.Name,
				Category:  block.Category,
				Status:    ir.StatusError,
				Guarantee: guarantee,
				Summary:   fmt.Sprintf("setup failed: %v", err),
				Narrative: block.Location.Narrative,
				Location:  block.Location,
				Evidence:  ir.Evidence{Engine: "builtin:shell", Command: setupCmd, Stderr: RedactSecrets(trimBytes(string(out), 2000), redacts)},
			}
		}
	}

	if teardownCmd := block.Field("teardown"); teardownCmd != "" {
		defer func() {
			if out, err := runShellHook(workDir, env, teardownCmd, timeout); err != nil && result.Status == ir.StatusPass {
				result.Status = ir.StatusError
				result.Summary = fmt.Sprintf("teardown failed: %v", err)
				result.Evidence.Findings = append(result.Evidence.Findings, ir.Finding{Message: RedactSecrets(tailLines(string(out), 6), redacts)})
			}
		}()
	}

	if svcCmd := block.Field("service"); svcCmd != "" {
		hcTimeout := ParseDuration(block.Field("healthcheck-timeout"), timeout)
		cleanup, err := startServiceWithHealthcheck(workDir, env, svcCmd, block.Field("healthcheck"), hcTimeout)
		if err != nil {
			return ir.CheckResult{
				Name:      block.Name,
				Category:  block.Category,
				Status:    ir.StatusError,
				Guarantee: guarantee,
				Summary:   err.Error(),
				Narrative: block.Location.Narrative,
				Location:  block.Location,
				Evidence:  ir.Evidence{Engine: "builtin:shell", Command: svcCmd},
			}
		}
		defer cleanup()
	}

	retries := 0
	if rStr := block.Field("retries"); rStr != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(rStr)); err == nil && n > 0 {
			retries = n
		}
	}

	var lastStatus ir.Status
	var lastSummary string
	var lastStdout, lastStderr string
	attempts := 0

	for attempt := 0; attempt <= retries; attempt++ {
		attempts++
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		cmd := ShellCommandContext(ctx, command)
		cmd.Dir = workDir
		cmd.Env = env

		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := RunShellCommand(cmd)
		timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
		cancel()

		lastStdout = RedactSecrets(trimBytes(stdout.String(), 4000), redacts)
		lastStderr = RedactSecrets(trimBytes(stderr.String(), 4000), redacts)

		if timedOut {
			lastStatus = ir.StatusError
			lastSummary = fmt.Sprintf("Command timed out after %s", timeout)
			continue
		}

		if errors.Is(err, exec.ErrWaitDelay) {
			lastStatus = ir.StatusError
			lastSummary = err.Error()
			continue
		}

		exitCode := 0
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				exitCode = exitErr.ExitCode()
			} else {
				exitCode = 1
			}
		}

		switch exitCode {
		case 0:
			lastStatus = ir.StatusPass
			dur := float64(time.Since(start).Microseconds()) / 1000.0
			lastSummary = fmt.Sprintf("Command succeeded (%.0fms)", dur)
			if attempt > 0 {
				lastSummary = fmt.Sprintf("Command succeeded on retry %d/%d (flaky, %.0fms)", attempt+1, retries+1, dur)
			}
		case 127:
			lastStatus = ir.StatusUnsupported
			lastSummary = "Required tool not found on PATH (exit 127)"
		default:
			lastStatus = ir.StatusFail
			lastSummary = fmt.Sprintf("Command failed with exit code %d", exitCode)
		}

		if lastStatus == ir.StatusPass || lastStatus == ir.StatusUnsupported {
			break
		}
	}

	dur := float64(time.Since(start).Microseconds()) / 1000.0
	var findings []ir.Finding
	if lastStatus != ir.StatusPass {
		msg := tailLines(lastStderr, 6)
		if msg == "" {
			msg = tailLines(lastStdout, 6)
		}
		if msg == "" {
			msg = lastSummary
		}
		findings = append(findings, ir.Finding{Message: msg, Remediation: block.Field("remediation")})
	}

	return ir.CheckResult{
		Name:      block.Name,
		Category:  block.Category,
		Status:    lastStatus,
		Guarantee: guarantee,
		Summary:   lastSummary,
		Narrative: block.Location.Narrative,
		Flaky:     lastStatus == ir.StatusPass && attempts > 1,
		Attempts:  attempts,
		Location:  block.Location,
		Evidence: ir.Evidence{
			Engine:     "builtin:shell",
			Command:    command,
			DurationMs: dur,
			Findings:   findings,
			Stdout:     lastStdout,
			Stderr:     lastStderr,
		},
	}
}

func tailLines(s string, maxLines int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n")
}

func trimBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[len(s)-max:]
}

func startServiceWithHealthcheck(workDir string, env []string, serviceCmd, healthCmd string, timeout time.Duration) (func(), error) {
	svc := exec.Command("sh", "-c", serviceCmd)
	svc.Dir = workDir
	svc.Env = env
	svc.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := svc.Start(); err != nil {
		return nil, fmt.Errorf("failed to start service: %w", err)
	}
	cleanup := func() {
		_ = syscall.Kill(-svc.Process.Pid, syscall.SIGTERM)
		done := make(chan struct{})
		go func() {
			_ = svc.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(time.Second):
		}
		_ = syscall.Kill(-svc.Process.Pid, syscall.SIGKILL)
		<-done
	}

	if healthCmd != "" {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		for {
			hc := ShellCommandContext(ctx, healthCmd)
			hc.Dir = workDir
			hc.Env = env
			if err := RunShellCommand(hc); err == nil {
				break
			}
			select {
			case <-ctx.Done():
				cleanup()
				return nil, fmt.Errorf("service healthcheck %q timed out after %s", healthCmd, timeout)
			case <-time.After(150 * time.Millisecond):
			}
		}
	}
	return cleanup, nil
}

func runShellHook(workDir string, env []string, command string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := ShellCommandContext(ctx, command)
	cmd.Dir = workDir
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := RunShellCommand(cmd)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return out.Bytes(), fmt.Errorf("timed out after %s", timeout)
	}
	return out.Bytes(), err
}
