package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
)

func TestExtractImportsMultiLanguage(t *testing.T) {
	src := `/*
import "ignored-block-comment";
*/
import (
	"fmt"
	alias "database/sql"
)
import {
	foo
} from "./local";
const lazy = () => import("./dynamic");
from sklearn.metrics import accuracy_score
use std::collections::HashMap;
FROM node:22-alpine
`
	imps := ExtractImports(src)
	got := make(map[string]bool)
	for _, imp := range imps {
		got[imp.Specifier] = true
	}
	if got["ignored-block-comment"] {
		t.Fatal("block comment import should have been ignored")
	}
	for _, want := range []string{"fmt", "database/sql", "./local", "./dynamic", "sklearn.metrics", "std::collections::HashMap", "node:22-alpine"} {
		if !got[want] {
			t.Errorf("missing expected import %q in %+v", want, imps)
		}
	}
}

func TestRunImportCheckBoundariesAndGraph(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "src/a.ts"), "import { b } from \"./b\";\nconst c = () => import(\"./c\");\n")
	writeFile(t, filepath.Join(dir, "src/b.ts"), "import { a } from \"./a\";\n")
	writeFile(t, filepath.Join(dir, "src/c.ts"), "import \"database/sql\";\n")
	writeFile(t, filepath.Join(dir, "src/mod/index.ts"), "export const ok = 1;\n")
	writeFile(t, filepath.Join(dir, "src/mod/internal.ts"), "export const secret = 2;\n")
	writeFile(t, filepath.Join(dir, "src/consumer.ts"), "import { secret } from \"./mod/internal\";\n")

	files := []string{"src/a.ts", "src/b.ts", "src/c.ts", "src/mod/index.ts", "src/mod/internal.ts", "src/consumer.ts"}

	cycleRes := RunImportCheck(dir, ir.RawBlock{Name: "no-cycles", Fields: map[string][]string{"no-cycles": {"true"}}}, files, ir.GuaranteeStatic)
	if cycleRes.Status != ir.StatusFail {
		t.Errorf("expected no-cycles FAIL, got %s", cycleRes.Status)
	}

	transRes := RunImportCheck(dir, ir.RawBlock{Name: "no-trans", Fields: map[string][]string{"forbid-transitive-import": {"database/sql"}}}, files, ir.GuaranteeStatic)
	if transRes.Status != ir.StatusFail {
		t.Errorf("expected forbid-transitive-import FAIL, got %s", transRes.Status)
	}

	entryRes := RunImportCheck(dir, ir.RawBlock{Name: "entry", Fields: map[string][]string{"entrypoint": {"src/mod/index.ts"}}}, files, ir.GuaranteeStatic)
	if entryRes.Status != ir.StatusFail {
		t.Errorf("expected entrypoint FAIL, got %s", entryRes.Status)
	}

	emptyRes := RunImportCheck(dir, ir.RawBlock{Name: "empty"}, nil, ir.GuaranteeStatic)
	if emptyRes.Status != ir.StatusInconclusive {
		t.Errorf("expected empty target INCONCLUSIVE, got %s", emptyRes.Status)
	}

	allowEmptyRes := RunImportCheck(dir, ir.RawBlock{Name: "allow-empty", Flags: []string{"allow-empty"}}, nil, ir.GuaranteeStatic)
	if allowEmptyRes.Status != ir.StatusPass {
		t.Errorf("expected allow-empty PASS, got %s", allowEmptyRes.Status)
	}
}

func TestImportSnippetAllowAndForbid(t *testing.T) {
	blk := ir.RawBlock{Fields: map[string][]string{"allow-import": {"fmt", "strings"}}}
	if findings := TestImportSnippet(blk, "import \"fmt\"\n"); len(findings) != 0 {
		t.Fatalf("expected allowed import to pass, got %+v", findings)
	}
	if findings := TestImportSnippet(blk, "import \"os/exec\"\n"); len(findings) != 1 {
		t.Fatalf("expected disallowed import to fail, got %+v", findings)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
