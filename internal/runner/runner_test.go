package runner

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
	"github.com/noponoponopo/nut/internal/parser"
)

func TestEndToEndVerifySelfTestEnforceMeasureEvalRatchetWeave(t *testing.T) {
	tmp := t.TempDir()

	mustWrite(t, filepath.Join(tmp, "src/domain/user.go"), `package domain

import "strings"

func Normalize(s string) string { return strings.TrimSpace(s) }
`)
	mustWrite(t, filepath.Join(tmp, "src/infra/db.go"), `package infra

import "database/sql"

var _ *sql.DB
`)

	specContent := `# Mini App Spec

<!-- nut:status -->
<!-- /nut:status -->

## 1. Layers

` + "```nut define domain\nsrc/domain/**/*.go\n```\n" + `
## 2. Boundary Rules

Domain must stay independent of infra and database drivers.

` + "```nut rule domain-isolation in domain\nforbid import: database/sql, ../infra/**\n```\n" + `
` + "```nut example fail domain-isolation\nimport \"database/sql\"\n```\n" + `
` + "```nut example pass domain-isolation\nimport \"strings\"\n```\n" + `
## 3. Structural Enforcement

` + "```nut enforce version-const -> src/domain/version.go\npackage domain\n\nconst SpecVersion = \"1.0.0\"\n```\n" + `
## 4. Metrics & Budgets

` + "```nut measure domain-size\nsize: domain\nunit: KB\n```\n" + `
` + "```nut budget size-budget\ndomain-size <= 100KB\n```\n"

	specPath := filepath.Join(tmp, "specs/arch.md")
	mustWrite(t, specPath, specContent)

	spec, err := parser.LoadSpecs([]string{specPath})
	if err != nil {
		t.Fatalf("LoadSpecs failed: %v", err)
	}
	ctx, err := BuildSpecContext(tmp, spec)
	if err != nil {
		t.Fatalf("BuildSpecContext failed: %v", err)
	}

	checksBefore := RunVerifications(ctx, nil)
	if findCheck(checksBefore, "version-const").Status != ir.StatusFail {
		t.Fatalf("expected version-const to FAIL before tangle")
	}

	tangled := RunTangle(ctx, nil)
	if len(tangled) != 1 || tangled[0].Status != ir.StatusPass {
		t.Fatalf("expected tangle PASS, got %+v", tangled)
	}

	checks := RunVerifications(ctx, nil)
	for _, c := range checks {
		if c.Status != ir.StatusPass {
			t.Fatalf("expected check %s PASS, got %s (%s)", c.Name, c.Status, c.Summary)
		}
	}
	selfTests := RunSelfTests(ctx)
	if len(selfTests) != 2 {
		t.Fatalf("expected 2 self-tests, got %d", len(selfTests))
	}
	for _, st := range selfTests {
		if st.Status != ir.StatusPass {
			t.Fatalf("expected self-test %s PASS, got %s (%s)", st.Name, st.Status, st.Summary)
		}
	}

	metrics := RunMeasures(ctx, nil)
	if len(metrics) != 1 || metrics[0].Status != ir.StatusPass {
		t.Fatalf("expected 1 passing metric, got %+v", metrics)
	}
	evals := RunEvaluations(ctx, metrics, nil)
	if len(evals) != 1 || evals[0].Status != ir.StatusPass {
		t.Fatalf("expected budget PASS, got %+v", evals)
	}

	if _, err := UpdateRatchetLock(tmp, ctx, "initial"); err != nil {
		t.Fatalf("UpdateRatchetLock failed: %v", err)
	}
	if r := CheckRatchet(tmp, ctx); len(r) != 1 || r[0].Status != ir.StatusPass {
		t.Fatalf("expected ratchet PASS, got %+v", r)
	}

	relaxedSpec := parser.ParseMarkdown(specPath, specContent[:len(specContent)-26]+"domain-size <= 500KB\n```\n")
	relaxedCtx, _ := BuildSpecContext(tmp, relaxedSpec)
	rFail := CheckRatchet(tmp, relaxedCtx)
	if len(rFail) != 1 || rFail[0].Status != ir.StatusFail {
		t.Fatalf("expected ratchet FAIL on budget relaxation, got %+v", rFail)
	}

	report := ir.RunReport{
		Timestamp:   "2026-12-11T00:00:00Z",
		Cwd:         tmp,
		SpecFiles:   []string{"specs/arch.md"},
		Overall:     ir.StatusPass,
		Checks:      checks,
		SelfTests:   selfTests,
		Metrics:     metrics,
		Evaluations: evals,
	}
	updated, err := WeaveReport(tmp, report)
	if err != nil || len(updated) != 1 {
		t.Fatalf("WeaveReport failed: updated=%v err=%v", updated, err)
	}
}

func TestFailClosedEmptyTargetIsInconclusive(t *testing.T) {
	tmp := t.TempDir()
	spec := parser.ParseMarkdown("spec.md", "```nut forbid no-todo in nonexistent/**/*.go\nTODO\n```\n")
	ctx, err := BuildSpecContext(tmp, spec)
	if err != nil {
		t.Fatalf("BuildSpecContext failed: %v", err)
	}
	res := RunVerifications(ctx, nil)
	if len(res) != 1 || res[0].Status != ir.StatusInconclusive {
		t.Fatalf("expected INCONCLUSIVE for empty target, got %+v", res)
	}
}

func TestDetectGitChangedFilesIncludesUntrackedFilesInNewDirectories(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "--quiet", "--template=")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	const path = "src/new/入力 file.txt"
	mustWrite(t, filepath.Join(dir, path), "example\n")
	changed, err := DetectGitChangedFiles(dir, "")
	if err != nil || !changed[path] {
		t.Fatalf("changed files = %v, error = %v; expected %q", changed, err, path)
	}
}

func TestDocsCheckRechecksLinkTargets(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "guide.md"), "See [details](details.md)\n")
	target := filepath.Join(dir, "details.md")
	mustWrite(t, target, "# Details\n")
	spec := parser.ParseMarkdown("SPEC.md", "```nut docs links in guide.md\ncheck-links: true\n```\n")
	ctx, err := BuildSpecContext(dir, spec)
	if err != nil {
		t.Fatal(err)
	}
	if result := findCheck(RunVerifications(ctx, nil), "links"); result.Status != ir.StatusPass {
		t.Fatalf("intact link: %+v", result)
	}
	if err := os.Rename(target, filepath.Join(dir, "moved.md")); err != nil {
		t.Fatal(err)
	}
	if result := findCheck(RunVerifications(ctx, nil), "links"); result.Status != ir.StatusFail {
		t.Fatalf("broken link: %+v", result)
	}
}

func TestGateRejectsNonExecutableRequirements(t *testing.T) {
	dir := t.TempDir()
	spec := parser.ParseMarkdown("SPEC.md", "```nut define files\n*.txt\n```\n"+
		"```nut test smoke\nrun: true\n```\n"+
		"```nut gate release\nrequire: smoke, files\n```\n")
	ctx, err := BuildSpecContext(dir, spec)
	if err != nil {
		t.Fatal(err)
	}
	if rep := ValidateSpec(ctx); rep.Status != ir.StatusFail || len(rep.Errors) != 1 {
		t.Fatalf("expected a validation error for the define requirement, got %+v", rep)
	}
	report, err := RunGate(dir, ctx, nil, "release", GateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Overall != ir.StatusError || findCheck(report.Checks, "files").Status != ir.StatusError || findCheck(report.Checks, "smoke").Status != ir.StatusPass {
		t.Fatalf("expected the gate to reject files and run smoke, got %+v", report.Checks)
	}
}

func TestGateReportsRequiredMultiMetricErrors(t *testing.T) {
	for _, expr := range []string{"json:missing", "json:nonfinite", "/[/"} {
		t.Run(expr, func(t *testing.T) {
			dir := t.TempDir()
			spec := parser.ParseMarkdown("SPEC.md", "```nut test smoke\nrun: true\n```\n"+
				"```nut bench latency\nrun: echo '{\"nonfinite\":\"NaN\"}'\nruns: 1\nmetric: p95="+expr+"\n```\n"+
				"```nut gate release\nrequire: smoke, latency\n```\n")
			ctx, err := BuildSpecContext(dir, spec)
			if err != nil {
				t.Fatal(err)
			}
			report, err := RunGate(dir, ctx, nil, "release", GateOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if report.Overall != ir.StatusError || len(report.Metrics) != 1 || report.Metrics[0].Status != ir.StatusError {
				t.Fatalf("expected metric error to fail gate, got %s: %+v", report.Overall, report.Metrics)
			}
		})
	}
}

func TestGateRunsOnlyRequiredMeasurements(t *testing.T) {
	dir := t.TempDir()
	spec := parser.ParseMarkdown("SPEC.md", "```nut bench latency\nrun: echo '{\"p95\":1}'\nruns: 1\nmetric: p95=json:p95:ms\n```\n"+
		"```nut bench unrelated\nrun: exit 1\n```\n"+
		"```nut budget latency-budget\np95 <= 5ms\n```\n"+
		"```nut gate release\nrequire: latency-budget\n```\n")
	ctx, err := BuildSpecContext(dir, spec)
	if err != nil {
		t.Fatal(err)
	}
	report, err := RunGate(dir, ctx, nil, "release", GateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if report.Overall != ir.StatusPass || len(report.Metrics) != 1 || report.Metrics[0].Name != "p95" {
		t.Fatalf("expected only the budget's measurement to run, got %s: %+v", report.Overall, report.Metrics)
	}
}

func TestGateRejectsInvalidVerificationPrerequisites(t *testing.T) {
	for _, dep := range []string{"missing", "files", "smoke"} {
		t.Run(dep, func(t *testing.T) {
			dir := t.TempDir()
			spec := parser.ParseMarkdown("SPEC.md", "```nut define files\n*.txt\n```\n"+
				"```nut test smoke\nrun: true\ndepends-on: "+dep+"\n```\n"+
				"```nut gate release\nrequire: smoke\n```\n")
			ctx, err := BuildSpecContext(dir, spec)
			if err != nil {
				t.Fatal(err)
			}
			report, err := RunGate(dir, ctx, nil, "release", GateOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if check := findCheck(report.Checks, "smoke"); report.Overall != ir.StatusError || check.Status != ir.StatusError {
				t.Fatalf("gate should reject prerequisite %q, got %+v", dep, report.Checks)
			}
		})
	}
}

func TestMultiEcosystemStructuredAndCustomEngine(t *testing.T) {
	tmp := t.TempDir()

	mustWrite(t, filepath.Join(tmp, "web/App.tsx"), `import React from "react";
import { Button } from "./Button";
export const App = () => <Button />;
`)
	mustWrite(t, filepath.Join(tmp, "ml/train.py"), `import numpy as np
from sklearn.metrics import accuracy_score
`)
	mustWrite(t, filepath.Join(tmp, "Dockerfile"), `FROM node:22-alpine
WORKDIR /app
`)
	mustWrite(t, filepath.Join(tmp, "tsconfig.json"), `{
  "compilerOptions": {
    "strict": true,
    "target": "ES2022"
  }
}
`)

	md := `# Polyglot Spec

` + "```nut define web-src\nfiles: web/**/*.{ts,tsx}\n```\n" + `
` + "```nut rule web-no-node-fs in web/**/*.{ts,tsx}, !web/**/*.test.{ts,tsx}\nforbid import: node:fs, fs\n```\n" + `
` + "```nut rule docker-pinned-base in Dockerfile\nforbid import: *:latest\n```\n" + `
` + "```nut check tsconfig-strict\nfile: tsconfig.json\njson: compilerOptions.strict == true\njson: compilerOptions.target == ES2022\njson: compilerOptions.allowJs == absent\n```\n" + `
` + "```nut check small-files in web-src\nmax-lines: 50\nmax-size: 10KB\n```\n" + `
` + "```nut engine custom-wc\nrun: wc -l {{files}}\nguarantee: static\n```\n" + `
` + "```nut verify run-custom in web-src via custom-wc\n```\n" + `
` + "```nut measure web-count\ncount: web-src\n```\n" + `
` + "```nut measure web-lines\nlines: web-src\n```\n"

	spec := parser.ParseMarkdown("specs/polyglot.md", md)
	if len(spec.Diagnostics) > 0 {
		t.Fatalf("unexpected diagnostics: %+v", spec.Diagnostics)
	}
	ctx, err := BuildSpecContext(tmp, spec)
	if err != nil {
		t.Fatalf("BuildSpecContext failed: %v", err)
	}

	checks := RunVerifications(ctx, nil)
	if len(checks) != 5 {
		t.Fatalf("expected 5 checks, got %d", len(checks))
	}
	for _, c := range checks {
		if c.Status != ir.StatusPass {
			t.Errorf("expected check %s PASS, got %s (%s)", c.Name, c.Status, c.Summary)
		}
	}

	metrics := RunMeasures(ctx, nil)
	if len(metrics) != 2 || metrics[0].Value != 1 || metrics[1].Value < 3 {
		t.Fatalf("unexpected count/lines metrics: %+v", metrics)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func findCheck(list []ir.CheckResult, name string) ir.CheckResult {
	for _, c := range list {
		if c.Name == name {
			return c
		}
	}
	return ir.CheckResult{}
}
