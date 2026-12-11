package ir

import (
	"runtime/debug"
	"strings"
)

const AppName = "nut"

var Version = "0.0.0"

func ResolvedVersion() string {
	if v := strings.TrimSpace(Version); v != "" && v != "0.0.0" {
		return v
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := strings.TrimSpace(info.Main.Version); v != "" && v != "(devel)" {
			return strings.TrimPrefix(v, "v")
		}
	}
	return Version
}
