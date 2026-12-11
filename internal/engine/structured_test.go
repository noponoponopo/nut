package engine

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
)

func TestRunStructuredCheckAssertionsAndSizeLimits(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "config.json"), `{
  // comment
  "compilerOptions": {"strict": true},
  "items": [{"id": "a"}, {"id": "b"}],
  "tags": ["web", "core"],
}`)
	writeFile(t, filepath.Join(dir, "schema.json"), `{"type":"object","required":["compilerOptions","items"]}`)

	blk := ir.RawBlock{
		Name: "json-check",
		Fields: map[string][]string{
			"json": {
				"compilerOptions.strict == true",
				"items.*.id == exists",
				"items.# >= 2",
				"tags contains core",
				"compilerOptions.allowJs == absent",
			},
			"schema": {"schema.json"},
		},
	}
	if res := RunStructuredCheck(dir, blk, []string{"config.json"}, ir.GuaranteeContract); res.Status != ir.StatusPass {
		t.Fatalf("expected structured check PASS, got %+v", res)
	}

	writeFile(t, filepath.Join(dir, "big.txt"), strings.Repeat("line\n", 20))
	sizeBlk := ir.RawBlock{
		Name: "size-limit",
		Fields: map[string][]string{
			"max-lines": {"10"},
			"max-size":  {"1KB"},
		},
	}
	if res := RunStructuredCheck(dir, sizeBlk, []string{"big.txt"}, ir.GuaranteeContract); res.Status != ir.StatusFail {
		t.Fatalf("expected max-lines violation FAIL, got %+v", res)
	}
}

func TestStructuredSnippetCheck(t *testing.T) {
	blk := ir.RawBlock{
		Fields: map[string][]string{
			"json": {"version == 1.0"},
		},
	}
	if findings, err := TestStructuredSnippet(blk, `{"version": "1.0"}`); err != nil || len(findings) != 0 {
		t.Fatalf("expected pass, got findings=%+v err=%v", findings, err)
	}
	if findings, err := TestStructuredSnippet(blk, `{"version": "2.0"}`); err != nil || len(findings) != 1 {
		t.Fatalf("expected 1 finding, got findings=%+v err=%v", findings, err)
	}
}
