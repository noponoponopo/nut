package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
)

func TestRunEnforceFullMarkerAndAppendIdempotency(t *testing.T) {
	dir := t.TempDir()

	fullBlk := ir.RawBlock{
		Name:       "version",
		Category:   ir.CategoryEnforce,
		OutputPath: "ver.go",
		Body:       "package ver\n\nconst V = 1\n",
	}
	if r := RunEnforceBlock(dir, fullBlk, "check"); r.Status != ir.StatusFail {
		t.Fatalf("expected drift FAIL before tangle, got %+v", r)
	}
	if r := RunEnforceBlock(dir, fullBlk, "tangle"); r.Status != ir.StatusPass {
		t.Fatalf("expected tangle PASS, got %+v", r)
	}
	if r := RunEnforceBlock(dir, fullBlk, "check"); r.Status != ir.StatusPass {
		t.Fatalf("expected check PASS after tangle, got %+v", r)
	}

	writeFile(t, filepath.Join(dir, "marked.go"), "package m\n// nut:begin gen\nold\n// nut:end gen\n")
	markerBlk := ir.RawBlock{
		Name:       "marker-sync",
		Category:   ir.CategoryEnforce,
		OutputPath: "marked.go",
		Body:       "const X = 42",
		Fields:     map[string][]string{"marker": {"gen"}},
	}
	if r := RunEnforceBlock(dir, markerBlk, "tangle"); r.Status != ir.StatusPass {
		t.Fatalf("marker tangle failed: %+v", r)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "marked.go"))
	if !strings.Contains(string(data), "const X = 42") {
		t.Fatalf("marker content missing: %s", string(data))
	}

	appendBlk := ir.RawBlock{
		Name:       "app",
		Category:   ir.CategoryEnforce,
		OutputPath: "out.txt",
		Body:       "line1\n",
		Fields:     map[string][]string{"append": {"true"}},
	}
	if r := RunEnforceBlock(dir, appendBlk, "tangle"); r.Status != ir.StatusPass {
		t.Fatalf("first append failed: %+v", r)
	}
	if r := RunEnforceBlock(dir, appendBlk, "tangle"); r.Status != ir.StatusPass {
		t.Fatalf("second append failed: %+v", r)
	}
	outData, _ := os.ReadFile(filepath.Join(dir, "out.txt"))
	if string(outData) != "line1\n" {
		t.Fatalf("append was not idempotent: %q", string(outData))
	}
}
