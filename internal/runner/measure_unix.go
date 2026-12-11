//go:build !windows

package runner

import (
	"os"
	"runtime"
	"syscall"
)

func extractMaxRSSBytes(ps *os.ProcessState) (int64, bool, error) {
	if ps == nil {
		return 0, true, nil
	}
	if ru, ok := ps.SysUsage().(*syscall.Rusage); ok {
		if runtime.GOOS == "darwin" {
			return ru.Maxrss, true, nil
		}
		return ru.Maxrss * 1024, true, nil
	}
	return 0, true, nil
}
