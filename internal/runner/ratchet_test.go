package runner

import (
	"strings"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
	"github.com/noponoponopo/nut/internal/parser"
)

func TestRatchetProtectsAllBudgetConstraints(t *testing.T) {
	dir := t.TempDir()
	build := func(lines string) *SpecContext {
		spec := parser.ParseMarkdown("SPEC.md", "```nut budget latency-budget\n"+lines+"\n```\n")
		ctx, err := BuildSpecContext(dir, spec)
		if err != nil {
			t.Fatal(err)
		}
		return ctx
	}
	before := build("latency <= 5ms\nlatency <= 10ms\nlatency <= baseline * 110%\nlatency <= baseline * 120%")
	if _, err := UpdateRatchetLock(dir, before, "initial"); err != nil {
		t.Fatal(err)
	}
	equivalent := build("latency <= 10ms\nlatency <= 5ms\nlatency <= baseline * 1.20\nlatency <= baseline * 1.10")
	if checks := CheckRatchet(dir, equivalent); len(checks) != 1 || checks[0].Status != ir.StatusPass {
		t.Fatalf("reordered equivalent constraints should pass: %+v", checks)
	}
	weaker := build("latency <= 10ms\nlatency <= baseline * 120%")
	if checks := CheckRatchet(dir, weaker); len(checks) != 1 || checks[0].Status != ir.StatusFail || len(checks[0].Evidence.Findings) != 2 {
		t.Fatalf("both weakened constraints should fail: %+v", checks)
	}
	for _, factor := range []string{"* 100%", "* 110.00000000000001%", "+ 10%", "+ 10"} {
		changed := build("latency <= 5ms\nlatency <= 10ms\nlatency <= baseline " + factor + "\nlatency <= baseline * 120%")
		if checks := CheckRatchet(dir, changed); len(checks) != 1 || checks[0].Status != ir.StatusFail {
			t.Fatalf("a changed factor %s should fail: %+v", factor, checks)
		}
	}
}

func TestRatchetRequiresIdenticalPercentOffset(t *testing.T) {
	parse := func(line string) ir.RelativeBudgetConstraint {
		return ParseRelativeBudgetConstraints(ir.RawBlock{Lines: []string{line}})["m:<="]
	}
	prev := parse("m <= baseline + 10%")
	if !protectsRelativeBudget(parse("m <= baseline + 10.0%"), prev) {
		t.Fatal("an identical percent offset should stay protected")
	}
	if protectsRelativeBudget(parse("m <= baseline + 5%"), prev) {
		t.Fatal("a smaller percent offset relaxes the bound for a negative baseline")
	}
}

func TestRatchetDoesNotCompareUnitlessToExplicitBudget(t *testing.T) {
	prev := ir.BudgetConstraint{Op: "<=", Value: 10}
	cur := ir.BudgetConstraint{Op: "<=", Value: 9, Unit: "s"}
	if protectsBudget(cur, prev) {
		t.Fatal("a unitless budget cannot be compared without the measurement unit")
	}
	prev.Unit = "ms"
	if protectsBudget(cur, prev) {
		t.Fatal("9000ms does not protect a budget of 10ms")
	}
}

func TestRatchetProtectsEnforceOutputPath(t *testing.T) {
	dir := t.TempDir()
	build := func(target string) *SpecContext {
		spec := parser.ParseMarkdown("SPEC.md", "```nut enforce generated -> "+target+"\nhello\n```\n")
		ctx, err := BuildSpecContext(dir, spec)
		if err != nil {
			t.Fatal(err)
		}
		return ctx
	}
	if _, err := UpdateRatchetLock(dir, build("main.txt"), "initial"); err != nil {
		t.Fatal(err)
	}
	if checks := CheckRatchet(dir, build("other.txt")); len(checks) != 1 || checks[0].Status != ir.StatusFail {
		t.Fatalf("output path change should fail: %+v", checks)
	}
}

func TestRatchetDetectsRelativeBudgetAndGateDrop(t *testing.T) {
	tmp := t.TempDir()
	md := "```nut enforce gen -> out.txt\nhello\n```\n" +
		"```nut forbid rule-a in out.txt\nBAD\n```\n" +
		"```nut gate main-gate\nrequire: gen, rule-a\n```\n" +
		"```nut budget rel-budget\nlat <= baseline * 1.10\n```\n"

	ctx, err := BuildSpecContext(tmp, parser.ParseMarkdown("SPEC.md", md))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateRatchetLock(tmp, ctx, "lock"); err != nil {
		t.Fatal(err)
	}

	tamperedMD := strings.ReplaceAll(md, "baseline * 1.10", "baseline * 2.50")
	tamperedMD = strings.ReplaceAll(tamperedMD, "require: gen, rule-a", "require: gen")
	tamperedCtx, _ := BuildSpecContext(tmp, parser.ParseMarkdown("SPEC.md", tamperedMD))
	rRes := CheckRatchet(tmp, tamperedCtx)
	if len(rRes) != 1 || rRes[0].Status != ir.StatusFail || len(rRes[0].Evidence.Findings) < 2 {
		t.Errorf("expected ratchet to catch relative budget relaxation and gate drop, got %+v", rRes)
	}
}
