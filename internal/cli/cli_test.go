package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestGenericInitAndCheck(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("source.txt", []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"init"}); code != 0 {
		t.Fatalf("init exit = %d, want 0", code)
	}
	if code := Run([]string{"check"}); code != 0 {
		t.Fatalf("clean check exit = %d, want 0", code)
	}
	for _, invalid := range [][]string{{"--only"}, {"--only", ","}, {"--format", "jsno"}, {"missing.nut"}} {
		if code := Run(append([]string{"check", "SPEC.nut"}, invalid...)); code != 2 {
			t.Fatalf("check with %q exit = %d, want 2", invalid, code)
		}
	}
	if err := os.WriteFile("source.txt", []byte("DO_NOT_COMMIT\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"check"}); code != 1 {
		t.Fatalf("check with violation exit = %d, want 1", code)
	}
	if code := Run([]string{"check", "--only", "no-debug-leftover"}); code != 2 {
		t.Fatalf("check with unknown rule exit = %d, want 2", code)
	}
}

func TestSubcommandsListValidateAuditExplainTangleFixRatchetRunWeave(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("app.txt", []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec := strings.Join([]string{
		"# Demo Spec",
		"<!-- nut:status -->",
		"<!-- /nut:status -->",
		"```nut forbid no-bad in app.txt",
		"BAD",
		"```",
		"```nut example fail no-bad",
		"BAD",
		"```",
		"```nut example pass no-bad",
		"ok",
		"```",
		"```nut enforce gen -> out.txt",
		"generated",
		"```",
		"```nut tool say-hi",
		"run: echo hi",
		"```",
	}, "\n") + "\n"
	if err := os.WriteFile("SPEC.nut", []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"list"},
		{"validate"},
		{"audit"},
		{"selftest"},
		{"tangle"},
		{"fix"},
		{"explain", "no-bad"},
		{"ratchet", "update", "--reason", "init"},
		{"run", "say-hi"},
		{"weave"},
		{"--help"},
	} {
		if code := Run(args); code != 0 {
			t.Fatalf("Run(%v) = %d, want 0", args, code)
		}
	}

	if code := Run([]string{"unknown-subcommand"}); code != 2 {
		t.Fatalf("unknown subcommand exit = %d, want 2", code)
	}
}

func TestBenchSelectionAndFailedEvaluationPreservesBaseline(t *testing.T) {
	t.Chdir(t.TempDir())
	spec := "```nut bench alpha\nrun: echo 2\nparse: /([0-9]+)/\nruns: 1\n```\n" +
		"```nut bench beta\nrun: echo 1\nparse: /([0-9]+)/\nruns: 1\n```\n" +
		"```nut budget budgets\nalpha <= 2\nbeta <= 1\nalpha <= baseline * 110%\n```\n"
	if err := os.WriteFile("SPEC.nut", []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"bench", "--save-baseline"}); code != 0 {
		t.Fatalf("initial baseline exit = %d, want 0", code)
	}
	before, err := os.ReadFile(".nut/baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"bench", "--only", "alpha"}); code != 0 {
		t.Fatalf("selected benchmark exit = %d, want 0", code)
	}
	if err := os.WriteFile("SPEC.nut", []byte(strings.Replace(spec, "echo 2", "echo 3", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"bench", "--only", "alpha", "--save-baseline"}); code != 1 {
		t.Fatalf("budget violation exit = %d, want 1", code)
	}
	after, err := os.ReadFile(".nut/baseline.json")
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("failed evaluation changed the baseline: %v", err)
	}
}

func TestParseCLIArgsEqualsJobsAndUnknownFlags(t *testing.T) {
	pa, err := parseCLIArgs([]string{"check", "--format=sarif", "--jobs=4", "--only=a,b", "--verbose"})
	if err != nil {
		t.Fatalf("parseCLIArgs failed: %v", err)
	}
	if pa.format != "sarif" || pa.jobs != 4 || !pa.only["a"] || !pa.only["b"] || !pa.verbose {
		t.Fatalf("unexpected parsedArgs: %+v", pa)
	}
	if _, err := parseCLIArgs([]string{"check", "--nonexistent-flag"}); err == nil {
		t.Fatal("expected unknown flag error")
	}
	for _, args := range [][]string{{"--jobs", "0"}, {"--jobs", "abc"}, {"-j", "-1"}} {
		if _, err := parseCLIArgs(append([]string{"check"}, args...)); err == nil {
			t.Fatalf("accepted invalid job count: %v", args)
		}
	}
	if pa2, err := parseCLIArgs([]string{"check", "-j", "2"}); err != nil || pa2.jobs != 2 {
		t.Fatalf("expected two jobs, got %d (%v)", pa2.jobs, err)
	}
}

func TestVersionCommand(t *testing.T) {
	for _, arg := range []string{"version", "--version", "-V"} {
		if code := Run([]string{arg}); code != 0 {
			t.Fatalf("%s exit = %d, want 0", arg, code)
		}
	}
}

func TestNoRecordFlagSkipsRunHistory(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("app.txt", []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec := "```nut forbid no-bad in app.txt\nBAD\n```\n"
	if err := os.WriteFile("SPEC.nut", []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"check", "--no-record"}); code != 0 {
		t.Fatalf("check --no-record exit = %d, want 0", code)
	}
	if entries, err := os.ReadDir(".nut/runs"); err == nil && len(entries) > 0 {
		t.Fatalf("expected no run records with --no-record, got %d", len(entries))
	}
}

func TestCustomEntrypointPathAndSpecFlag(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("app.txt", []byte("clean\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("SPEC.md", []byte("```nut forbid always-fail in app.txt\nclean\n```\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll("alt", 0o755); err != nil {
		t.Fatal(err)
	}
	altSpec := strings.Join([]string{
		"```nut include",
		"rules.nut",
		"```",
		"```nut gate quick",
		"require: no-bad",
		"```",
	}, "\n") + "\n"
	if err := os.WriteFile("alt/SPEC.nut", []byte(altSpec), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("alt/rules.nut", []byte("```nut forbid no-bad in app.txt\nBAD\n```\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if code := Run([]string{"check", "--no-record"}); code != 1 {
		t.Fatalf("default root SPEC.md check exit = %d, want 1", code)
	}
	for _, args := range [][]string{
		{"check", "alt/SPEC.nut", "--no-record"},
		{"check", "alt", "--no-record"},
		{"check", "--spec", "alt/SPEC.nut", "--no-record"},
		{"check", "-s", "alt", "--no-record"},
		{"gate", "quick", "--spec", "alt/SPEC.nut", "--no-record"},
		{"gate", "quick", "alt", "--no-record"},
		{"gate", "alt", "--no-record"},
		{"list", "--spec", "alt/SPEC.nut"},
	} {
		if code := Run(args); code != 0 {
			t.Fatalf("Run(%v) = %d, want 0", args, code)
		}
	}

	t.Setenv("NUT_SPEC", "alt/SPEC.nut")
	if code := Run([]string{"check", "--no-record"}); code != 0 {
		t.Fatalf("check with NUT_SPEC exit = %d, want 0", code)
	}
}
