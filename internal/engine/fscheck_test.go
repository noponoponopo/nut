package engine

import (
	"path/filepath"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
)

func TestRunFSCheckNamingPairAndHygiene(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "pkg/my-util.go"), "package pkg\n")
	writeFile(t, filepath.Join(dir, "pkg/my-util_test.go"), "package pkg\n")

	blk := ir.RawBlock{
		Name: "fs-ok",
		Fields: map[string][]string{
			"naming":        {"kebab-case"},
			"pair":          {"*.go -> *_test.go"},
			"forbid-binary": {"true"},
			"line-ending":   {"lf"},
			"final-newline": {"true"},
			"no-bom":        {"true"},
		},
	}
	if res := RunFSCheck(dir, blk, []string{"pkg/my-util.go"}, ir.GuaranteeContract); res.Status != ir.StatusPass {
		t.Fatalf("expected fs check PASS, got %+v", res)
	}

	writeFile(t, filepath.Join(dir, "mix.txt"), "a\r\nb\nc\r\n")
	crlfBlk := ir.RawBlock{Name: "crlf", Fields: map[string][]string{"line-ending": {"crlf"}}}
	if res := RunFSCheck(dir, crlfBlk, []string{"mix.txt"}, ir.GuaranteeContract); res.Status != ir.StatusFail {
		t.Fatalf("expected mixed LF/CRLF to fail crlf check, got %+v", res)
	}

	writeFile(t, filepath.Join(dir, "bom.txt"), "\xef\xbb\xbfhello")
	bomBlk := ir.RawBlock{Name: "bom", Fields: map[string][]string{"no-bom": {"true"}, "final-newline": {"true"}}}
	if res := RunFSCheck(dir, bomBlk, []string{"bom.txt"}, ir.GuaranteeContract); res.Status != ir.StatusFail || len(res.Evidence.Findings) != 2 {
		t.Fatalf("expected 2 hygiene findings (BOM + final newline), got %+v", res)
	}
}

func TestCheckNamingStyles(t *testing.T) {
	cases := []struct {
		file string
		rule string
		want bool
	}{
		{"a/my-file.go", "kebab-case", true},
		{"a/my_file.go", "snake_case", true},
		{"a/myFile.go", "camelCase", true},
		{"a/MyFile.go", "PascalCase", true},
		{"a/MyFile.go", "kebab-case", false},
		{"a/v1_api.go", `/^v[0-9]+_[a-z]+\.go$/`, true},
	}
	for _, tc := range cases {
		if got := checkNaming(tc.file, tc.rule); got != tc.want {
			t.Errorf("checkNaming(%q, %q) = %v, want %v", tc.file, tc.rule, got, tc.want)
		}
	}
}
