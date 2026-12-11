package engine

import (
	"path/filepath"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
)

func TestRunDocsCheckLinksAndAnchors(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "other.md"), "# Section One\n")
	writeFile(t, filepath.Join(dir, "DOC.md"), "# Hello World\nSee [ok](#hello-world), [ext](https://example.com), [other](other.md#section-one), and [bad](#missing-sec).\n")

	res := RunDocsCheck(dir, ir.RawBlock{
		Name:   "links",
		Fields: map[string][]string{"check-links": {"true"}},
	}, []string{"DOC.md"}, ir.GuaranteeContract)
	if res.Status != ir.StatusFail || len(res.Evidence.Findings) != 1 {
		t.Fatalf("expected 1 broken anchor finding, got %+v", res)
	}
}

func TestRunDocsCheckBreakingChanges(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "api-v1.json"), `{"users": {"get": true, "delete": true}}`)
	writeFile(t, filepath.Join(dir, "api-v2.json"), `{"users": {"get": true}}`)

	res := RunDocsCheck(dir, ir.RawBlock{
		Name:   "compat",
		Fields: map[string][]string{"breaking-change": {"api-v1.json"}},
	}, []string{"api-v2.json"}, ir.GuaranteeContract)
	if res.Status != ir.StatusFail || len(res.Evidence.Findings) == 0 {
		t.Fatalf("expected breaking-change FAIL, got %+v", res)
	}
}
