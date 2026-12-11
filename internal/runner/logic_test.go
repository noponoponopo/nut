package runner_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noponoponopo/nut/internal/cli"
	"github.com/noponoponopo/nut/internal/ir"
	"github.com/noponoponopo/nut/internal/parser"
	"github.com/noponoponopo/nut/internal/runner"
)

func TestLogicCodebaseRelationalAndWitness(t *testing.T) {
	files := map[string]string{
		"src/api/good.go":    "package api\n// Handler ok\nfunc Handle() {}\n",
		"src/api/bad.go":     "package api\nimport \"database/sql\"\n// Handler bad\nfunc Bad() { _ = sql.ErrNoRows }\n",
		"pkg/a/package.json": `{"name": "a", "version": "1.2.0"}`,
		"pkg/b/package.json": `{"name": "b", "version": "1.2.0"}`,
		"pkg/c/package.json": `{"name": "c", "version": "2.0.0"}`,
	}

	spec := "# Logic Spec\n\n" +
		"```nut define api\nsrc/api/*.go\n```\n\n" +
		"```nut define synced-pkgs\npkg/a/package.json\npkg/b/package.json\n```\n\n" +
		"```nut define all-pkgs\npkg/*/package.json\n```\n\n" +
		"```nut define empty-set\ndoes-not-exist/*.go\n```\n\n" +
		"```nut invariant api-isolation\n" +
		"pred is_handler(f) := f.contains(\"Handler\")\n" +
		"forall f in api: is_handler(f) => !f.imports(\"database/sql\")\n" +
		"```\n\n" +
		"```nut invariant version-sync-pass\n" +
		"forall a in synced-pkgs, b in synced-pkgs: a.json(\"version\") == b.json(\"version\")\n" +
		"```\n\n" +
		"```nut invariant version-sync-fail\n" +
		"forall a in all-pkgs, b in all-pkgs: a.json(\"version\") == b.json(\"version\")\n" +
		"```\n\n" +
		"```nut verify inline-assert-pass\n" +
		"assert: count(api) == 2 && exists f in api: f.name == \"good.go\"\n" +
		"assert: forall f in empty-set: f.lines < 0\n" +
		"```\n\n" +
		"```nut invariant empty-exists-fail\n" +
		"exists f in empty-set: f.lines >= 0\n" +
		"```\n"

	results := runSpecInTempDir(t, files, spec)

	r1 := findCheck(t, results, "api-isolation")
	if r1.Status != ir.StatusFail {
		t.Fatalf("expected api-isolation FAIL, got %s (%s)", r1.Status, r1.Summary)
	}
	if len(r1.Evidence.Findings) != 1 {
		t.Fatalf("expected 1 finding, got %d", len(r1.Evidence.Findings))
	}
	msg := r1.Evidence.Findings[0].Message
	if !strings.Contains(msg, "Counterexample [f = src/api/bad.go") ||
		!strings.Contains(msg, "premise (is_handler(f)) is TRUE") ||
		!strings.Contains(msg, "conclusion (!f.imports(\"database/sql\")) is FALSE") {
		t.Fatalf("unexpected counterexample message: %s", msg)
	}

	r2 := findCheck(t, results, "version-sync-pass")
	if r2.Status != ir.StatusPass {
		t.Fatalf("expected version-sync-pass PASS, got %s (%s)", r2.Status, r2.Summary)
	}

	r3 := findCheck(t, results, "version-sync-fail")
	if r3.Status != ir.StatusFail {
		t.Fatalf("expected version-sync-fail FAIL, got %s", r3.Status)
	}
	if len(r3.Evidence.Findings) == 0 || !strings.Contains(r3.Evidence.Findings[0].Message, "pkg/c/package.json") {
		t.Fatalf("expected counterexample referencing pkg/c/package.json, got %+v", r3.Evidence.Findings)
	}

	r4 := findCheck(t, results, "inline-assert-pass")
	if r4.Status != ir.StatusPass {
		t.Fatalf("expected inline-assert-pass PASS, got %s (%s)", r4.Status, r4.Summary)
	}

	r5 := findCheck(t, results, "empty-exists-fail")
	if r5.Status != ir.StatusFail {
		t.Fatalf("expected empty-exists-fail FAIL, got %s", r5.Status)
	}
}

func TestLogicTypedContractsAndTypeInferenceSMT(t *testing.T) {
	if _, err := exec.LookPath("z3"); err != nil {
		if _, err2 := exec.LookPath("cvc5"); err2 != nil {
			t.Skip("z3/cvc5 not installed")
		}
	}

	spec := "# Formal Contracts\n\n" +
		"```nut contract withdraw-typed\n" +
		"var balance: Nat\n" +
		"var amount: Nat\n" +
		"let next = balance - amount\n" +
		"requires: amount <= balance\n" +
		"ensures: next >= 0 && next <= balance\n" +
		"```\n\n" +
		"```nut proof withdraw-inferred\n" +
		"let next = balance - amount\n" +
		"requires: balance >= 0 && amount >= 0 && amount <= balance\n" +
		"ensures: next >= 0\n" +
		"```\n\n" +
		"```nut contract withdraw-buggy\n" +
		"var balance: Nat\n" +
		"var amount: Nat\n" +
		"requires: amount >= 0\n" +
		"ensures: balance - amount >= 0\n" +
		"```\n\n" +
		"```nut proof math-quant-inferred\n" +
		"forall x, y: x > 0 && y > 0 => x + y > x\n" +
		"forall r: r >= 1.5 => r > 1.0\n" +
		"```\n\n" +
		"```nut proof legacy-shell-proof\n" +
		"run: echo ok\n" +
		"```\n"

	results := runSpecInTempDir(t, nil, spec)

	rTyped := findCheck(t, results, "withdraw-typed")
	if rTyped.Status != ir.StatusPass || rTyped.Guarantee != ir.GuaranteeFormal {
		t.Fatalf("expected withdraw-typed PASS [formal], got %s [%s] (%s)", rTyped.Status, rTyped.Guarantee, rTyped.Summary)
	}

	rInf := findCheck(t, results, "withdraw-inferred")
	if rInf.Status != ir.StatusPass || rInf.Guarantee != ir.GuaranteeFormal {
		t.Fatalf("expected withdraw-inferred PASS [formal], got %s [%s] (%s)", rInf.Status, rInf.Guarantee, rInf.Summary)
	}

	rBuggy := findCheck(t, results, "withdraw-buggy")
	if rBuggy.Status != ir.StatusFail {
		t.Fatalf("expected withdraw-buggy FAIL, got %s", rBuggy.Status)
	}
	if len(rBuggy.Evidence.Findings) == 0 ||
		!strings.Contains(rBuggy.Evidence.Findings[0].Message, "Counterexample [") ||
		!strings.Contains(rBuggy.Evidence.Findings[0].Message, "requires (amount >= 0) is TRUE") {
		t.Fatalf("expected structured SMT counterexample, got %+v", rBuggy.Evidence.Findings)
	}

	rQuant := findCheck(t, results, "math-quant-inferred")
	if rQuant.Status != ir.StatusPass || rQuant.Guarantee != ir.GuaranteeFormal {
		t.Fatalf("expected math-quant-inferred PASS [formal], got %s [%s] (%s)", rQuant.Status, rQuant.Guarantee, rQuant.Summary)
	}

	rLegacy := findCheck(t, results, "legacy-shell-proof")
	if rLegacy.Status != ir.StatusPass || rLegacy.Evidence.Engine != "builtin:shell" {
		t.Fatalf("expected legacy-shell-proof to remain builtin:shell PASS, got %s (%s)", rLegacy.Status, rLegacy.Evidence.Engine)
	}
}

func TestGateMinGuaranteeEnforcement(t *testing.T) {
	if _, err := exec.LookPath("z3"); err != nil {
		if _, err2 := exec.LookPath("cvc5"); err2 != nil {
			t.Skip("z3/cvc5 not installed")
		}
	}

	dir := t.TempDir()
	spec := "# Gate Guarantee Test\n\n" +
		"```nut contract formal-ok\n" +
		"var n: Nat\n" +
		"ensures: n + 1 > n\n" +
		"```\n\n" +
		"```nut test shell-ok\n" +
		"run: echo ok\n" +
		"```\n\n" +
		"```nut gate formal-only\n" +
		"min-guarantee: formal\n" +
		"require: formal-ok\n" +
		"```\n\n" +
		"```nut gate formal-rejects-test\n" +
		"min-guarantee: formal\n" +
		"require: formal-ok, shell-ok\n" +
		"```\n"

	specPath := filepath.Join(dir, "SPEC.md")
	if err := os.WriteFile(specPath, []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}

	origWd, _ := os.Getwd()
	defer os.Chdir(origWd)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	if code := cli.Run([]string{"gate", "formal-only", "--no-ratchet", "--json"}); code != 0 {
		t.Fatalf("expected gate formal-only exit 0, got %d", code)
	}
	if code := cli.Run([]string{"gate", "formal-rejects-test", "--no-ratchet", "--json"}); code != 1 {
		t.Fatalf("expected gate formal-rejects-test exit 1 due to min-guarantee violation, got %d", code)
	}
}

func runSpecInTempDir(t *testing.T, files map[string]string, specContent string) []ir.CheckResult {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	specPath := filepath.Join(dir, "SPEC.md")
	if err := os.WriteFile(specPath, []byte(specContent), 0o644); err != nil {
		t.Fatal(err)
	}
	spec, err := parser.LoadSpecs([]string{specPath})
	if err != nil {
		t.Fatalf("LoadSpecs failed: %v", err)
	}
	if len(spec.Diagnostics) > 0 {
		t.Fatalf("unexpected parse diagnostics: %+v", spec.Diagnostics)
	}
	ctx, err := runner.BuildSpecContext(dir, spec)
	if err != nil {
		t.Fatalf("BuildSpecContext failed: %v", err)
	}
	return runner.RunVerifications(ctx, nil)
}

func findCheck(t *testing.T, results []ir.CheckResult, name string) ir.CheckResult {
	t.Helper()
	for _, r := range results {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("check %q not found in results", name)
	return ir.CheckResult{}
}
