package cli

import (
	"io"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
)

func BenchmarkExportReports(b *testing.B) {
	checks := make([]ir.CheckResult, 0, 12)
	for i := 0; i < 12; i++ {
		checks = append(checks, ir.CheckResult{
			Name:      "rule-check",
			Category:  ir.CategoryVerify,
			Status:    ir.StatusPass,
			Guarantee: ir.GuaranteeStatic,
			Summary:   "0 violations across 40 files",
			Location:  ir.SourceLocation{File: "SPEC.nut", Line: 10 + i},
			Evidence:  ir.Evidence{Engine: "builtin:pattern", DurationMs: 1.2},
		})
	}
	report := ir.RunReport{
		RunID:      "bench-run-1",
		Timestamp:  "2026-01-01T00:00:00Z",
		Cwd:        ".",
		SpecFiles:  []string{"SPEC.nut"},
		Overall:    ir.StatusPass,
		Checks:     checks,
		DurationMs: 15.4,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		PrintSARIF(io.Discard, report)
		PrintJUnit(io.Discard, report)
		PrintGitHubActions(io.Discard, report)
	}
}
