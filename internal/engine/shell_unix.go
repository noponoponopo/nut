//go:build !windows

package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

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

func startServiceProcess(workDir string, env []string, serviceCmd string) (func(), error) {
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
	return cleanup, nil
}
