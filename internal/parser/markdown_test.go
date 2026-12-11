package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
)

func TestParseMarkdownNaturalSyntax(t *testing.T) {
	md := `# Architecture Spec

## Domain Layer

Domain must never import infra packages.

` + "```nut define domain\nsrc/domain/**/*.go\n!src/domain/**/*_test.go\n```\n" + `
` + "```nut define hot-domain extend domain\nsrc/hot/**/*.go\n```\n" + `
` + "```nut rule domain-isolation in domain\nforbid import: ../infra/**, internal/infra/**\n```\n" + `
` + "```nut example fail domain-isolation\nimport \"../infra/db\"\n```\n" + `
` + "```nut example pass domain-isolation\nimport \"fmt\"\n```\n" + `
## Public API

` + "```nut enforce public-boundary -> src/api.go\npackage api\n```\n" + `
## Performance

` + "```nut bench parse-speed\nrun: echo 12.5\nparse: /([\\d.]+)/\nunit: ms\n```\n" + `
` + "```nut budget perf-budget\nparse-speed <= 50ms\n```\n" + `
` + "```nut gate merge\nrequire: domain-isolation, perf-budget\n```\n"

	spec := ParseMarkdown("specs/arch.md", md)
	if len(spec.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", spec.Diagnostics)
	}
	if len(spec.Blocks) != 9 {
		t.Fatalf("expected 9 blocks, got %d", len(spec.Blocks))
	}
	if spec.Blocks[0].Category != ir.CategoryDefine || spec.Blocks[0].Name != "domain" {
		t.Errorf("block 0 mismatch: %+v", spec.Blocks[0])
	}
	if spec.Blocks[1].Extends != "domain" {
		t.Errorf("expected extends=domain, got %q", spec.Blocks[1].Extends)
	}

	rule := spec.Blocks[2]
	if rule.Target != "domain" {
		t.Errorf("expected target=domain, got %q", rule.Target)
	}
	if rule.Location.Narrative != "Domain must never import infra packages." {
		t.Errorf("unexpected narrative: %q", rule.Location.Narrative)
	}
	if len(rule.Location.HeadingPath) != 2 || rule.Location.HeadingPath[1] != "Domain Layer" {
		t.Errorf("unexpected headingPath: %+v", rule.Location.HeadingPath)
	}
	if spec.Blocks[3].ExampleExpect != "fail" || spec.Blocks[3].ExampleTarget != "domain-isolation" {
		t.Errorf("fail example mismatch: %+v", spec.Blocks[3])
	}
	if spec.Blocks[4].ExampleExpect != "pass" || spec.Blocks[4].ExampleTarget != "domain-isolation" {
		t.Errorf("pass example mismatch: %+v", spec.Blocks[4])
	}
	if spec.Blocks[5].Category != ir.CategoryEnforce || spec.Blocks[5].OutputPath != "src/api.go" {
		t.Errorf("enforce mismatch: %+v", spec.Blocks[5])
	}
}

func TestAutoNameFromJapaneseHeading(t *testing.T) {
	md := "## デバッグ出力の禁止\n\n```nut forbid in src/**/*.go\nfmt.Println(\n```\n"
	spec := ParseMarkdown("spec.md", md)
	if len(spec.Blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(spec.Blocks))
	}
	if spec.Blocks[0].Name != "デバッグ出力の禁止" {
		t.Errorf("unexpected auto name: %q", spec.Blocks[0].Name)
	}
}

func TestMatrixExpansionAndNestedCodeFence(t *testing.T) {
	md := "````markdown\n```nut forbid ignored-inside-outer-fence in *.go\nBAD\n```\n````\n\n" +
		"```nut forbid check-{{pkg}} in pkg/{{pkg}}/**/*.go via pattern\n" +
		"matrix: pkg=alpha,beta\n" +
		"FORBID_{{pkg}}\n" +
		"```\n"

	spec := ParseMarkdown("spec.md", md)
	if len(spec.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", spec.Diagnostics)
	}
	if len(spec.Blocks) != 2 {
		t.Fatalf("expected 2 matrix-expanded blocks, got %d: %+v", len(spec.Blocks), spec.Blocks)
	}
	if spec.Blocks[0].Name != "check-alpha" || spec.Blocks[0].Target != "pkg/alpha/**/*.go" || spec.Blocks[0].Via != "pattern" {
		t.Errorf("unexpected first matrix block: %+v", spec.Blocks[0])
	}
	if spec.Blocks[1].Name != "check-beta" || spec.Blocks[1].Lines[0] != "FORBID_beta" {
		t.Errorf("unexpected second matrix block: %+v", spec.Blocks[1])
	}
}

func TestRecursiveIncludeWithGlobAndCycleProtection(t *testing.T) {
	tmp := t.TempDir()
	write := func(rel, content string) string {
		p := filepath.Join(tmp, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	root := write("SPEC.nut", "# Root Spec\n\n```nut include\nspecs/arch.nut\nspecs/extra/*.md\n```\n\n```nut define root-src\n**/*.go\n```\n")
	write("specs/arch.nut", "# Arch\n\n```nut include ../SPEC.nut\n```\n\n```nut forbid no-debug in root-src\nDEBUG\n```\n")
	write("specs/extra/perf.md", "# Perf\n\n```nut measure size\nsize: root-src\n```\n")

	spec, err := LoadSpecs([]string{root})
	if err != nil {
		t.Fatalf("LoadSpecs failed: %v", err)
	}
	if len(spec.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", spec.Diagnostics)
	}
	if len(spec.Files) != 3 {
		t.Fatalf("expected 3 loaded spec files, got %d (%v)", len(spec.Files), spec.Files)
	}
	if len(spec.Blocks) != 3 {
		t.Fatalf("expected 3 merged blocks, got %d", len(spec.Blocks))
	}
}

func TestIncludeMissingFileError(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "SPEC.nut")
	if err := os.WriteFile(root, []byte("```nut include\nspecs/missing.nut\n```\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSpecs([]string{root}); err == nil {
		t.Fatal("expected error for missing include file")
	}
}
