package engine

import (
	"path/filepath"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
)

func TestRunPatternCheckIgnoreCommentsStringsAndMultiline(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.go"), "package a\n// secret_token in comment\nconst s = \"secret_token in string\"\nfunc f() {\n\tstart()\n\tbadCall()\n}\n")

	ignoreBlk := ir.RawBlock{
		Name:   "no-secret",
		Fields: map[string][]string{"ignore-comments": {"true"}, "ignore-strings": {"true"}},
		Lines:  []string{"secret_token"},
	}
	if res := RunPatternCheck(dir, ignoreBlk, []string{"a.go"}, ir.GuaranteeStatic); res.Status != ir.StatusPass {
		t.Fatalf("expected ignore-comments/strings PASS, got %+v", res)
	}

	multiBlk := ir.RawBlock{
		Name:   "no-multi",
		Fields: map[string][]string{"multiline": {"true"}},
		Lines:  []string{`/start\(\)\s+badCall\(\)/`},
	}
	if res := RunPatternCheck(dir, multiBlk, []string{"a.go"}, ir.GuaranteeStatic); res.Status != ir.StatusFail {
		t.Fatalf("expected multiline FAIL, got %+v", res)
	}

	badRegexBlk := ir.RawBlock{
		Name:   "bad-regex",
		Fields: map[string][]string{"regex": {"["}},
	}
	if res := RunPatternCheck(dir, badRegexBlk, []string{"a.go"}, ir.GuaranteeStatic); res.Status != ir.StatusError {
		t.Fatalf("expected invalid regex ERROR, got %+v", res)
	}

	if res := RunPatternCheck(dir, ignoreBlk, nil, ir.GuaranteeStatic); res.Status != ir.StatusInconclusive {
		t.Fatalf("expected empty target INCONCLUSIVE, got %+v", res)
	}
}

func TestPatternSnippetContainsAndNotContains(t *testing.T) {
	blk := ir.RawBlock{
		Fields: map[string][]string{
			"contains":     {"StatusPass"},
			"not-contains": {"FORBIDDEN"},
		},
	}
	if findings, err := TestPatternSnippet(blk, "", "const StatusPass = 1\n"); err != nil || len(findings) != 0 {
		t.Fatalf("expected pass, got findings=%+v err=%v", findings, err)
	}
	if findings, err := TestPatternSnippet(blk, "", "const FORBIDDEN = 1\n"); err != nil || len(findings) != 2 {
		t.Fatalf("expected 2 findings (missing required + forbidden), got findings=%+v err=%v", findings, err)
	}
}

func TestRunPatternCheckCommentSyntaxDefaultsAndOverride(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.rs"), "pub fn f() { let _ = r#\"ok\"#; bad_call(); }\n")
	writeFile(t, filepath.Join(dir, "q.sql"), "-- bad_call() in sql comment\nSELECT 1;\n")

	rustBlk := ir.RawBlock{
		Name:   "rust-no-bad",
		Fields: map[string][]string{"ignore-comments": {"true"}, "ignore-strings": {"true"}},
		Lines:  []string{"bad_call"},
	}
	if res := RunPatternCheck(dir, rustBlk, []string{"a.rs"}, ir.GuaranteeStatic); res.Status != ir.StatusFail {
		t.Fatalf("expected # in .rs not to mask bad_call(), got %+v", res)
	}

	sqlBlk := ir.RawBlock{
		Name:   "sql-no-bad",
		Fields: map[string][]string{"ignore-comments": {"true"}, "comment-syntax": {"--"}},
		Lines:  []string{"bad_call"},
	}
	if res := RunPatternCheck(dir, sqlBlk, []string{"q.sql"}, ir.GuaranteeStatic); res.Status != ir.StatusPass {
		t.Fatalf("expected -- comment in .sql to be ignored, got %+v", res)
	}
}
