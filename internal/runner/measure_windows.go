//go:build windows

package runner

import (
	"fmt"
	"os"
)

func extractMaxRSSBytes(ps *os.ProcessState) (int64, bool, error) {
	return 0, false, fmt.Errorf("max-rss measurement is not supported on windows")
}
