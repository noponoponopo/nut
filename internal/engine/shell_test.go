package engine

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

func TestShellWaitDelayStopsBackgroundChildren(t *testing.T) {
	cmd := ShellCommandContext(t.Context(), "(sleep 0.2; touch finished) &")
	cmd.Dir = t.TempDir()
	cmd.Stdout = new(bytes.Buffer)
	cmd.WaitDelay = 20 * time.Millisecond
	if err := RunShellCommand(cmd); !errors.Is(err, exec.ErrWaitDelay) {
		t.Fatalf("expected WaitDelay error, got %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(cmd.Dir, "finished")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("background child survived: stat = %v", err)
	}
}

func TestShellTimeoutStopsChildProcesses(t *testing.T) {
	for _, phase := range []string{"run", "setup", "teardown", "healthcheck"} {
		t.Run(phase, func(t *testing.T) {
			cwd := t.TempDir()
			block := ir.RawBlock{Fields: map[string][]string{"run": {"true"}, "timeout": {"50ms"}}}
			block.Fields[phase] = []string{"sleep 3; true"}
			if phase == "healthcheck" {
				block.Fields["service"] = []string{"sleep 3"}
			}
			start := time.Now()
			result := RunShellCheck(cwd, block, nil, "")
			if elapsed := time.Since(start); elapsed >= 2*time.Second {
				t.Fatalf("timeout did not stop the child process: elapsed %s", elapsed)
			}
			if result.Status != ir.StatusError || !strings.Contains(result.Summary, "timed out") {
				t.Fatalf("expected timeout error, got %+v", result)
			}
		})
	}
}
