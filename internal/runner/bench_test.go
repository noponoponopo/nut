package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
	"github.com/noponoponopo/nut/internal/parser"
)

func BenchmarkBuildSpecContext(b *testing.B) {
	doc := strings.Join([]string{
		"# Bench Spec",
		"```nut define base",
		"src/**/*.go",
		"!**/*_test.go",
		"```",
		"```nut define core extends base",
		"!src/legacy/**",
		"```",
		"```nut forbid no-todo in core",
		"TODO_FIX",
		"```",
		"```nut rule no-sql in core",
		"forbid import: database/sql",
		"```",
		"```nut gate quick",
		"require: no-todo, no-sql",
		"```",
	}, "\n") + "\n"
	spec := parser.ParseMarkdown("SPEC.nut", doc)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctx, err := BuildSpecContext(".", spec)
		if err != nil || len(ctx.Defines) != 2 {
			b.Fatalf("BuildSpecContext failed: %v", err)
		}
	}
}

func BenchmarkRunVerifications(b *testing.B) {
	dir, spec := setupBenchWorkspace(b)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ctx, err := BuildSpecContext(dir, spec)
		if err != nil {
			b.Fatal(err)
		}
		ctx.NoCache = true
		results := RunVerifications(ctx, nil)
		if len(results) != 2 || results[0].Status != ir.StatusPass {
			b.Fatalf("unexpected verification results: %+v", results)
		}
	}
}

func BenchmarkRunVerificationsCached(b *testing.B) {
	dir, spec := setupBenchWorkspace(b)
	ctx, err := BuildSpecContext(dir, spec)
	if err != nil {
		b.Fatal(err)
	}
	_ = RunVerifications(ctx, nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c, err := BuildSpecContext(dir, spec)
		if err != nil {
			b.Fatal(err)
		}
		results := RunVerifications(c, nil)
		if len(results) != 2 || results[0].Status != ir.StatusPass {
			b.Fatalf("unexpected cached results: %+v", results)
		}
	}
}

func BenchmarkRatchetCheck(b *testing.B) {
	dir, spec := setupBenchWorkspace(b)
	ctx, err := BuildSpecContext(dir, spec)
	if err != nil {
		b.Fatal(err)
	}
	if _, err := UpdateRatchetLock(dir, ctx, "bench"); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := CheckRatchet(dir, ctx)
		if len(res) != 1 || res[0].Status != ir.StatusPass {
			b.Fatalf("unexpected ratchet result: %+v", res)
		}
	}
}

func BenchmarkWeaveReport(b *testing.B) {
	dir := b.TempDir()
	specContent := "# Spec\n\n<!-- nut:status -->\n<!-- /nut:status -->\n"
	if err := os.WriteFile(filepath.Join(dir, "SPEC.nut"), []byte(specContent), 0o644); err != nil {
		b.Fatal(err)
	}
	report := ir.RunReport{
		Timestamp:  "2026-01-01T00:00:00Z",
		Cwd:        dir,
		SpecFiles:  []string{"SPEC.nut"},
		Overall:    ir.StatusPass,
		DurationMs: 12.5,
		Checks: []ir.CheckResult{
			{Name: "no-todo", Status: ir.StatusPass, Guarantee: ir.GuaranteeStatic, Summary: "0 violations", Evidence: ir.Evidence{Engine: "builtin:pattern"}},
			{Name: "no-sql", Status: ir.StatusPass, Guarantee: ir.GuaranteeStatic, Summary: "0 violations", Evidence: ir.Evidence{Engine: "builtin:imports"}},
		},
		Metrics: []ir.MetricSample{
			{Name: "cli-startup", Value: 5.5, Unit: "ms", Status: ir.StatusPass},
		},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		updated, err := WeaveReport(dir, report)
		if err != nil || len(updated) != 1 {
			b.Fatalf("WeaveReport failed: %v", err)
		}
	}
}

func setupBenchWorkspace(b *testing.B) (string, ir.NutSpec) {
	b.Helper()
	dir := b.TempDir()
	srcDir := filepath.Join(dir, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 15; i++ {
		code := fmt.Sprintf("package src\n\nimport \"strings\"\n\nfunc F%d(s string) string { return strings.TrimSpace(s) }\n", i)
		if err := os.WriteFile(filepath.Join(srcDir, fmt.Sprintf("f%02d.go", i)), []byte(code), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	doc := strings.Join([]string{
		"# Bench Spec",
		"```nut define src-go",
		"src/**/*.go",
		"```",
		"```nut forbid no-debug in src-go",
		"fmt.Println(",
		"```",
		"```nut rule no-sql in src-go",
		"forbid import: database/sql",
		"```",
	}, "\n") + "\n"
	return dir, parser.ParseMarkdown("SPEC.nut", doc)
}
