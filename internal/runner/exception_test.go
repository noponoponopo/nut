package runner

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
	"github.com/noponoponopo/nut/internal/parser"
)

func TestExceptionsBaselineWarnWhenChangedAndDAG(t *testing.T) {
	tmp := t.TempDir()
	mustWrite(t, filepath.Join(tmp, "a.txt"), "BAD_TOKEN\n")
	mustWrite(t, filepath.Join(tmp, "b.txt"), "BAD_TOKEN // nut-ignore inline-rule (expires: 2099-12-31)\n")
	mustWrite(t, filepath.Join(tmp, "c.txt"), "WARN_TOKEN\n")

	md := "\n```nut forbid exc-rule in a.txt\nBAD_TOKEN\n```\n" +
		"\n```nut exception allow-a\nrule: exc-rule\nfile: a.txt\nreason: temporary\nexpires: 2099-12-31\n```\n" +
		"\n```nut exception expired-ex\nrule: exc-rule\nfile: a.txt\nreason: old\nexpires: 2020-01-01\n```\n" +
		"\n```nut forbid inline-rule in b.txt\nBAD_TOKEN\n```\n" +
		"\n```nut forbid warn-rule in c.txt\nseverity: warn\nWARN_TOKEN\n```\n" +
		"\n```nut test os-skip\nwhen: os=nonexistent-os\nrun: exit 1\n```\n" +
		"\n```nut test dag-step1\nrun: echo ok\n```\n" +
		"\n```nut test dag-step2\ndepends-on: dag-step1\nrun: echo ok2\n```\n"

	spec := parser.ParseMarkdown("SPEC.md", md)
	ctx, _ := BuildSpecContext(tmp, spec)
	ctx.NoCache = true
	checks := RunVerifications(ctx, nil)

	if c := findCheck(checks, "exc-rule"); c.Status != ir.StatusPass {
		t.Errorf("expected exc-rule PASS via active exception, got %s", c.Status)
	}
	if c := findCheck(checks, "exception:expired-ex"); c.Status != ir.StatusFail {
		t.Errorf("expected expired exception FAIL, got %s", c.Status)
	}
	if c := findCheck(checks, "inline-rule"); c.Status != ir.StatusPass {
		t.Errorf("expected inline-rule PASS via nut-ignore, got %s", c.Status)
	}
	if c := findCheck(checks, "warn-rule"); c.Status != ir.StatusWarn {
		t.Errorf("expected warn-rule WARN, got %s", c.Status)
	}
	if c := findCheck(checks, "os-skip"); c.Status != ir.StatusSkipped {
		t.Errorf("expected os-skip SKIPPED, got %s", c.Status)
	}
	if c := findCheck(checks, "dag-step2"); c.Status != ir.StatusPass {
		t.Errorf("expected dag-step2 PASS, got %s", c.Status)
	}

	mustWrite(t, filepath.Join(tmp, "v.txt"), "FORBIDDEN\n")
	vSpec := parser.ParseMarkdown("v.md", "```nut forbid v-rule in v.txt\nFORBIDDEN\n```\n")
	vCtx, _ := BuildSpecContext(tmp, vSpec)
	vCtx.NoCache = true
	before := RunVerifications(vCtx, nil)
	if before[0].Status != ir.StatusFail {
		t.Fatalf("expected v-rule FAIL before baseline")
	}
	if _, err := SaveViolationBaseline(tmp, before); err != nil {
		t.Fatal(err)
	}
	after := RunVerifications(vCtx, nil)
	if after[0].Status != ir.StatusPass {
		t.Errorf("expected v-rule PASS after saving violation baseline, got %s", after[0].Status)
	}

	vCtx.ChangedActive = true
	vCtx.ChangedSet = map[string]bool{"other.txt": true}
	vCtx.fileCache = make(map[string][]string)
	chRes := RunVerifications(vCtx, nil)
	if chRes[0].Status != ir.StatusSkipped {
		t.Errorf("expected SKIPPED on --changed with 0 matching files, got %s", chRes[0].Status)
	}
}

func TestFailClosedWhenExpiresAndDirectoryDiscover(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := EvaluateWhen(dir, []string{"bogus=1"}); err == nil {
		t.Fatal("expected error for unknown when key")
	}
	if _, _, err := EvaluateWhen(dir, []string{"missing_eq"}); err == nil {
		t.Fatal("expected error for malformed when expr")
	}

	specDir := filepath.Join(dir, "specs")
	_ = os.MkdirAll(specDir, 0o755)
	_ = os.WriteFile(filepath.Join(specDir, "a.nut"), []byte("```nut exception bad-exp\nrule: r1\nexpires: 2025/01/01\n```\n"), 0o644)
	found, err := DiscoverSpecFiles(dir, []string{"specs"})
	if err != nil || len(found) != 1 || found[0] != "specs/a.nut" {
		t.Fatalf("DiscoverSpecFiles(dir) failed: %v %v", found, err)
	}
	spec, err := parser.LoadSpecs([]string{filepath.Join(dir, found[0])})
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := BuildSpecContext(dir, spec)
	if err != nil {
		t.Fatal(err)
	}
	expChecks := CheckExpiredExceptions(ctx, time.Now())
	if len(expChecks) != 1 || expChecks[0].Status != ir.StatusError {
		t.Fatalf("expected StatusError for invalid expires, got %+v", expChecks)
	}
	warned := ApplyExceptionsAndBaseline(ctx, ir.CheckResult{Name: "r", Status: ir.StatusFail, Summary: "fail"}, ir.RawBlock{Fields: map[string][]string{"severity": {"warn"}}}, nil, time.Now())
	if warned.Status != ir.StatusWarn {
		t.Fatalf("expected finding-less FAIL with severity:warn to become WARN, got %s", warned.Status)
	}
}

func TestExpandAffectedFiles(t *testing.T) {
	tmp := t.TempDir()
	mustWrite(t, filepath.Join(tmp, "src/a.ts"), "const dyn = () => import(\"./c\");\n")
	mustWrite(t, filepath.Join(tmp, "src/c.ts"), "export const x = 1;\n")

	affected := ExpandAffectedFiles(tmp, map[string]bool{"src/c.ts": true})
	if !affected["src/a.ts"] {
		t.Errorf("expected src/a.ts to be affected by src/c.ts, got %+v", affected)
	}
}
