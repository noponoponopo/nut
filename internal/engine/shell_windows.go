//go:build windows

package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

func ShellCommandContext(ctx context.Context, command string) *exec.Cmd {
	comspec := os.Getenv("COMSPEC")
	if comspec == "" {
		comspec = "cmd.exe"
	}
	cmd := exec.CommandContext(ctx, comspec, "/D", "/V:OFF", "/S", "/C", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: syscall.EscapeArg(comspec) + ` /D /V:OFF /S /C "` + command + `"`,
	}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		return cmd.Process.Kill()
	}
	cmd.WaitDelay = time.Second
	return cmd
}

func startServiceProcess(workDir string, env []string, serviceCmd string) (func(), error) {
	comspec := os.Getenv("COMSPEC")
	if comspec == "" {
		comspec = "cmd.exe"
	}
	svc := exec.Command(comspec, "/C", serviceCmd)
	svc.Dir = workDir
	svc.Env = env
	if err := svc.Start(); err != nil {
		return nil, fmt.Errorf("failed to start service: %w", err)
	}
	cleanup := func() {
		if svc.Process != nil {
			_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(svc.Process.Pid)).Run()
			_ = svc.Process.Kill()
		}
		_ = svc.Wait()
	}
	return cleanup, nil
}
