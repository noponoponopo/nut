package engine

import (
	"os"
	"strings"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
)

func TestRedactSecrets(t *testing.T) {
	red := RedactSecrets("token=sk-1234567890abcdefghijklmnop", nil)
	if strings.Contains(red, "sk-1234") || !strings.Contains(red, "[REDACTED]") {
		t.Fatalf("expected secret redaction, got %q", red)
	}
}

func TestRenderCustomEngineCommand(t *testing.T) {
	cmd, cleanup := RenderCustomEngineCommand("lint {{files}} --list {{files-file}}", ir.RawBlock{Name: "my-check"}, []string{"a.go", "b.go"})
	defer cleanup()
	if !strings.Contains(cmd, "'a.go' 'b.go'") {
		t.Fatalf("expected quoted files in command, got %q", cmd)
	}
	parts := strings.Split(cmd, "--list ")
	if len(parts) != 2 {
		t.Fatalf("missing files-file argument: %q", cmd)
	}
	listPath := strings.Trim(strings.TrimSpace(parts[1]), "'")
	data, err := os.ReadFile(listPath)
	if err != nil || !strings.Contains(string(data), "a.go\nb.go") {
		t.Fatalf("unexpected files-file content: %q err=%v", string(data), err)
	}
}

func TestParseStructuredPluginFindings(t *testing.T) {
	linesOut := "src/a.go:12:unused variable\nsrc/b.go:5:3:bad style\n"
	findings, ok := ParseStructuredPluginFindings("lines", linesOut)
	if !ok || len(findings) != 2 || findings[0].File != "src/a.go" || findings[0].Line != 12 {
		t.Fatalf("unexpected lines findings: ok=%v %+v", ok, findings)
	}

	jsonOut := `[{"file":"main.go","line":7,"message":"boom"}]`
	jFindings, ok := ParseStructuredPluginFindings("json", jsonOut)
	if !ok || len(jFindings) != 1 || jFindings[0].Message != "boom" {
		t.Fatalf("unexpected json findings: ok=%v %+v", ok, jFindings)
	}

	sarifOut := `{"runs":[{"results":[{"ruleId":"R1","message":{"text":"issue"},"locations":[{"physicalLocation":{"artifactLocation":{"uri":"x.go"},"region":{"startLine":9}}}]}]}]}`
	sFindings, ok := ParseStructuredPluginFindings("sarif", sarifOut)
	if !ok || len(sFindings) != 1 || sFindings[0].File != "x.go" || sFindings[0].Line != 9 {
		t.Fatalf("unexpected sarif findings: ok=%v %+v", ok, sFindings)
	}
}
