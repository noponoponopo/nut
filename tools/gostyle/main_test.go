package main

import (
	"go/parser"
	"go/token"
	"testing"
)

func TestNoCodeComments(t *testing.T) {
	bad := "package p\n// note\nfunc F() {}\n"
	if vs := runRule(t, bad, ruleNoCodeComments); len(vs) != 1 {
		t.Fatalf("expected 1 comment violation, got %+v", vs)
	}

	good := "package p\nconst s = \"a//b\"\nfunc F() {}\n"
	if vs := runRule(t, good, ruleNoCodeComments); len(vs) != 0 {
		t.Fatalf("expected 0 violations for string literal, got %+v", vs)
	}
}

func TestCanonicalDeclOrder(t *testing.T) {
	good := "package p\n\ntype T struct{}\n\nconst C = 1\n\nvar V = 2\n\nfunc Exported() {}\n\nfunc (T) Method() {}\n\nfunc helper() {}\n\nfunc (T) privateMethod() {}\n"
	if vs := runRule(t, good, ruleCanonicalOrder); len(vs) != 0 {
		t.Fatalf("expected 0 order violations, got %+v", vs)
	}

	cases := []struct {
		name string
		src  string
	}{
		{"type-after-const", "package p\nconst C = 1\ntype T struct{}\n"},
		{"const-after-var", "package p\nvar V = 1\nconst C = 2\n"},
		{"var-after-func", "package p\nfunc F() {}\nvar V = 1\n"},
		{"exported-after-unexported", "package p\nfunc helper() {}\nfunc Exported() {}\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if vs := runRule(t, tc.src, ruleCanonicalOrder); len(vs) == 0 {
				t.Fatalf("expected order violation for %s", tc.name)
			}
		})
	}
}

func TestImportGrouping(t *testing.T) {
	good := "package p\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n\n\t\"github.com/noponoponopo/nut/internal/ir\"\n)\n"
	if vs := runRule(t, good, ruleImportGrouping); len(vs) != 0 {
		t.Fatalf("expected 0 import violations, got %+v", vs)
	}

	cases := []struct {
		name string
		src  string
	}{
		{"missing-blank-line", "package p\nimport (\n\t\"fmt\"\n\t\"github.com/noponoponopo/nut/internal/ir\"\n)\n"},
		{"unsorted", "package p\nimport (\n\t\"strings\"\n\t\"fmt\"\n)\n"},
		{"internal-before-stdlib", "package p\nimport (\n\t\"github.com/noponoponopo/nut/internal/ir\"\n\n\t\"fmt\"\n)\n"},
		{"dot-import", "package p\nimport . \"fmt\"\n"},
		{"multiple-blocks", "package p\nimport \"fmt\"\nimport \"os\"\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if vs := runRule(t, tc.src, ruleImportGrouping); len(vs) == 0 {
				t.Fatalf("expected import violation for %s", tc.name)
			}
		})
	}
}

func TestNoNakedReturns(t *testing.T) {
	bad := "package p\nfunc F() (x int) {\n\tx = 1\n\treturn\n}\n"
	if vs := runRule(t, bad, ruleNoNakedReturns); len(vs) != 1 {
		t.Fatalf("expected 1 naked return violation, got %+v", vs)
	}

	good := "package p\nfunc F() (x int) {\n\tx = 1\n\treturn x\n}\n"
	if vs := runRule(t, good, ruleNoNakedReturns); len(vs) != 0 {
		t.Fatalf("expected 0 naked return violations, got %+v", vs)
	}
}

func TestNoInitFunc(t *testing.T) {
	bad := "package p\nfunc init() {}\n"
	if vs := runRule(t, bad, ruleNoInitFunc); len(vs) != 1 {
		t.Fatalf("expected 1 init violation, got %+v", vs)
	}

	good := "package p\nfunc Setup() {}\n"
	if vs := runRule(t, good, ruleNoInitFunc); len(vs) != 0 {
		t.Fatalf("expected 0 init violations, got %+v", vs)
	}
}

func runRule(t *testing.T, src string, rule string) []violation {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	return checkAST(fset, "sample.go", file, rule)
}
