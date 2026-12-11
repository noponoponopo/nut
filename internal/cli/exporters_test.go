package cli

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
)

func TestJSONReportEncodeErrorExitsNonzero(t *testing.T) {
	var buf bytes.Buffer
	report := ir.RunReport{Overall: ir.StatusPass, Metrics: []ir.MetricSample{{Value: math.NaN()}}}
	if code := printReportWithFormat(&buf, report, "json", false); code != 2 {
		t.Fatalf("invalid JSON report exit = %d, want 2", code)
	}
}

func TestExportersSARIFJUnitGitHub(t *testing.T) {
	rep := ir.RunReport{
		Overall: ir.StatusFail,
		Checks: []ir.CheckResult{
			{
				Name:      "no-any",
				Status:    ir.StatusFail,
				Guarantee: ir.GuaranteeStatic,
				Summary:   "1 violation",
				Evidence: ir.Evidence{
					Engine: "builtin:pattern",
					Findings: []ir.Finding{
						{File: "src/app.ts", Line: 10, Column: 5, Message: "Avoid any"},
					},
				},
			},
			{
				Name:      "skipped-check",
				Status:    ir.StatusSkipped,
				Guarantee: ir.GuaranteeTest,
				Summary:   "Skipped",
			},
		},
		SelfTests: []ir.CheckResult{
			{Name: "st1", Status: ir.StatusFail, Summary: "selftest failed"},
		},
		Evaluations: []ir.EvaluationResult{
			{
				Name:    "ev1",
				Status:  ir.StatusFail,
				Summary: "budget fail",
				Details: []ir.EvaluationItem{
					{Expression: "x <= 1", Status: ir.StatusFail, Message: "too high"},
				},
			},
		},
	}

	var sarifBuf bytes.Buffer
	PrintSARIF(&sarifBuf, rep)
	sarifOut := sarifBuf.String()
	if !strings.Contains(sarifOut, `"version": "2.1.0"`) || !strings.Contains(sarifOut, `"src/app.ts"`) || !strings.Contains(sarifOut, "st1") || !strings.Contains(sarifOut, "ev1") {
		t.Errorf("unexpected SARIF output: %s", sarifOut)
	}

	var junitBuf bytes.Buffer
	PrintJUnit(&junitBuf, rep)
	junitOut := junitBuf.String()
	if !strings.Contains(junitOut, "<testsuite") || !strings.Contains(junitOut, "<failure") || !strings.Contains(junitOut, "<skipped") || !strings.Contains(junitOut, "st1") || !strings.Contains(junitOut, "ev1") {
		t.Errorf("unexpected JUnit output: %s", junitOut)
	}

	var ghBuf bytes.Buffer
	PrintGitHubActions(&ghBuf, rep)
	ghOut := ghBuf.String()
	if !strings.Contains(ghOut, "::error title=no-any,file=src/app.ts,line=10,col=5::Avoid any") || !strings.Contains(ghOut, "st1") || !strings.Contains(ghOut, "ev1") {
		t.Errorf("unexpected GitHub Actions output: %s", ghOut)
	}
}
