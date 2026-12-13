package runner

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/noponoponopo/nut/internal/ir"
	"github.com/noponoponopo/nut/internal/parser"
)

func TestCacheInvalidatesOnSchemaAndPairChange(t *testing.T) {
	tmp := t.TempDir()
	mustWrite(t, filepath.Join(tmp, "tsconfig.json"), `{"compilerOptions":{"strict":true},"items":[{"id":"a"}]}`)
	mustWrite(t, filepath.Join(tmp, "schema.json"), `{"type":"object","required":["compilerOptions","items"]}`)
	mustWrite(t, filepath.Join(tmp, "pkg/my-util.go"), "package pkg\n")
	mustWrite(t, filepath.Join(tmp, "pkg/my-util_test.go"), "package pkg\n")

	md := "```nut check jsonc-and-schema in tsconfig.json\njson: compilerOptions.strict == true\nschema: schema.json\n```\n" +
		"```nut fs naming-and-pair in pkg/my-util.go\npair: *.go -> *_test.go\n```\n"

	ctx, err := BuildSpecContext(tmp, parser.ParseMarkdown("SPEC.md", md))
	if err != nil {
		t.Fatal(err)
	}
	if checks := RunVerifications(ctx, nil); len(checks) != 2 || checks[0].Status != ir.StatusPass || checks[1].Status != ir.StatusPass {
		t.Fatalf("expected initial PASS, got %+v", checks)
	}

	selection := map[string]bool{"jsonc-and-schema": true}
	if check := RunVerifications(ctx, selection)[0]; check.Status != ir.StatusPass || !check.Cached {
		t.Fatalf("unchanged schema should reuse cached passing result: %+v", check)
	}
	schema := filepath.Join(tmp, "schema.json")
	mustWrite(t, schema, `{"type":"object","required":["missing"]}`)
	if check := RunVerifications(ctx, selection)[0]; check.Status != ir.StatusFail || check.Cached {
		t.Fatalf("changed schema should invalidate cache and fail: %+v", check)
	}
	if err := os.Rename(schema, filepath.Join(tmp, "renamed-schema.json")); err != nil {
		t.Fatal(err)
	}
	if check := RunVerifications(ctx, selection)[0]; check.Status != ir.StatusError || check.Cached {
		t.Fatalf("missing schema should produce an error: %+v", check)
	}
	if err := os.Rename(filepath.Join(tmp, "pkg/my-util_test.go"), filepath.Join(tmp, "pkg/renamed_test.go")); err != nil {
		t.Fatal(err)
	}
	if c := findCheck(RunVerifications(ctx, nil), "naming-and-pair"); c.Status != ir.StatusFail {
		t.Fatalf("expected failure after moving pair file, got %+v", c)
	}
}

func TestCacheInvalidatesOnImportSyntaxChange(t *testing.T) {
	tmp := t.TempDir()
	mustWrite(t, filepath.Join(tmp, "src/a.rs"), "use std::ffi::{CStr, CString};\n")

	run := func(syntax string) ir.CheckResult {
		md := "```nut import-syntax grouped\n" + syntax + "\n```\n" +
			"```nut rule no-ffi in src/a.rs\nforbid import: std::ffi\n```\n"
		ctx, err := BuildSpecContext(tmp, parser.ParseMarkdown("SPEC.md", md))
		if err != nil {
			t.Fatal(err)
		}
		return RunVerifications(ctx, nil)[0]
	}

	grouped := `/\buse\s+([a-zA-Z0-9_:]+)::\{/`
	if check := run(grouped); check.Status != ir.StatusFail || check.Cached {
		t.Fatalf("expected initial uncached FAIL, got %+v", check)
	}
	if check := run(grouped); check.Status != ir.StatusFail || !check.Cached {
		t.Fatalf("unchanged import-syntax should reuse cached result: %+v", check)
	}
	if check := run(`/\bnever\s+(\w+)/`); check.Status != ir.StatusPass || check.Cached {
		t.Fatalf("changed import-syntax should invalidate cache and pass: %+v", check)
	}
	for range 2 {
		if check := run("run: echo std::ffi"); check.Status != ir.StatusFail || check.Cached {
			t.Fatalf("import-syntax with run: must not be cached: %+v", check)
		}
	}
}

func TestImportSyntaxCommandExamples(t *testing.T) {
	cmd := "cat {{file}} >/dev/null && cat {{rel}}"
	if runtime.GOOS == "windows" {
		cmd = "type {{file}} >NUL && type {{rel}}"
	}
	for _, tc := range []struct {
		command string
		want    ir.Status
	}{
		{cmd, ir.StatusPass},
		{"exit 7", ir.StatusError},
	} {
		md := "```nut import-syntax read-example\nrun: " + tc.command + "\n```\n" +
			"```nut rule no-module\nforbid import: example/module\n```\n" +
			"```nut example fail no-module\nfile: folder/with %PATH% & space.txt\nexample/module\n```\n"
		ctx, err := BuildSpecContext(t.TempDir(), parser.ParseMarkdown("SPEC.md", md))
		if err != nil {
			t.Fatal(err)
		}
		if check := RunSelfTests(ctx)[0]; check.Status != tc.want {
			t.Fatalf("%q: expected %s, got %+v", tc.command, tc.want, check)
		}
	}
}

func TestImportResolutionTracksFilesOutsideScope(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "app/main.ts"), "import \"pkg/private\";\n")
	mustWrite(t, filepath.Join(dir, "app/pkg/private.ts"), "import \"../main\";\n")
	md := "```nut rule public-api in app/**/*.ts\nroot: lib\nentrypoint: lib/pkg/index.ts\n```\n" +
		"```nut rule acyclic in app/**/*.ts\nroot: lib\nno-cycles: true\n```\n"
	ctx, err := BuildSpecContext(dir, parser.ParseMarkdown("SPEC.md", md))
	if err != nil {
		t.Fatal(err)
	}
	checks := RunVerifications(ctx, nil)
	if findCheck(checks, "public-api").Status != ir.StatusPass || findCheck(checks, "acyclic").Status != ir.StatusFail {
		t.Fatalf("expected fallback to the cyclic app module: %+v", checks)
	}
	mustWrite(t, filepath.Join(dir, "lib/pkg/private/index.vue"), "export const helper = 1;\n")
	checks = RunVerifications(ctx, nil)
	if findCheck(checks, "public-api").Status != ir.StatusFail || findCheck(checks, "acyclic").Status != ir.StatusPass {
		t.Fatalf("expected the newly resolvable private lib module to take precedence: %+v", checks)
	}
}
func TestSetOpsValidateUnverifiedAndWeaveNonDestructive(t *testing.T) {
	tmp := t.TempDir()
	mustWrite(t, filepath.Join(tmp, "pkg/a.go"), "package pkg\n")
	mustWrite(t, filepath.Join(tmp, "pkg/b.go"), "package pkg\n")

	md := "# Title\n\nProse without any check block.\n\n## Checks\n\n" +
		"```nut define set-a\npkg/a.go\n```\n" +
		"```nut define set-b\npkg/b.go\n```\n" +
		"```nut define set-both\nunion: set-a, set-b\nsubtract: set-b\n```\n" +
		"```nut forbid mat-{{k}} in set-both\nmatrix: k=one,two\nFORBIDDEN_{{k}}\n```\n"

	ctx, err := BuildSpecContext(tmp, parser.ParseMarkdown("SPEC.md", md))
	if err != nil {
		t.Fatal(err)
	}
	files, _ := ctx.ResolveTargetFiles("set-both")
	if len(files) != 1 || files[0] != "pkg/a.go" {
		t.Errorf("expected set-both=[pkg/a.go], got %v", files)
	}
	if _, ok := ctx.BlocksByName["mat-one"]; !ok {
		t.Fatalf("expected matrix-expanded block mat-one")
	}

	valRep := ValidateSpec(ctx)
	if len(valRep.UnverifiedHeadings) == 0 {
		t.Errorf("expected at least 1 UNVERIFIED heading")
	}

	weaveFile := filepath.Join(tmp, "W.md")
	mustWrite(t, weaveFile, "# W\n<!-- nut:status -->\n<!-- /nut:status -->\n<!-- nut:block:marker-sync -->\n<!-- /nut:block:marker-sync -->\n")
	_, _ = WeaveReport(tmp, ir.RunReport{
		Timestamp: "t1", SpecFiles: []string{"W.md"}, Overall: ir.StatusPass,
		Checks: []ir.CheckResult{{Name: "marker-sync", Status: ir.StatusPass, Guarantee: ir.GuaranteeType, Summary: "ok", Evidence: ir.Evidence{Engine: "builtin:tangle"}}},
	})
	_, _ = WeaveReport(tmp, ir.RunReport{
		Timestamp: "t2", SpecFiles: []string{"W.md"}, Overall: ir.StatusPass,
		Metrics: []ir.MetricSample{{Name: "lat", Value: 12, Unit: "ms", Status: ir.StatusPass}},
	})
	wData, _ := os.ReadFile(weaveFile)
	ws := string(wData)
	if !strings.Contains(ws, "marker-sync") || !strings.Contains(ws, "`lat`") {
		t.Errorf("expected non-destructive merge of checks and metrics in weave, got:\n%s", ws)
	}
}

func TestRecordAndListRuns(t *testing.T) {
	tmp := t.TempDir()
	rep := ir.RunReport{
		RunID:     "run-test-001",
		Timestamp: "2026-12-12T00:00:00Z",
		Cwd:       tmp,
		Overall:   ir.StatusPass,
	}
	if err := SaveRunRecord(tmp, rep); err != nil {
		t.Fatalf("SaveRunRecord failed: %v", err)
	}
	runs, err := ListRunRecords(tmp, 10)
	if err != nil || len(runs) != 1 || runs[0].RunID != "run-test-001" {
		t.Fatalf("unexpected run records: %+v err=%v", runs, err)
	}
}

func TestSaveRunRecordPrunesOldest(t *testing.T) {
	tmp := t.TempDir()
	total := MaxRunRecords + 5
	for i := 0; i < total; i++ {
		id := "run-20261212-0000" + string(rune('0'+i/10)) + string(rune('0'+i%10)) + "-aaaa"
		if err := SaveRunRecord(tmp, ir.RunReport{RunID: id, Overall: ir.StatusPass}); err != nil {
			t.Fatalf("SaveRunRecord(%s) failed: %v", id, err)
		}
	}
	runs, err := ListRunRecords(tmp, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != MaxRunRecords {
		t.Fatalf("expected %d retained runs, got %d", MaxRunRecords, len(runs))
	}
	if runs[len(runs)-1].RunID != "run-20261212-000005-aaaa" {
		t.Fatalf("expected oldest retained run to be 05, got %s", runs[len(runs)-1].RunID)
	}
}

func TestPruneCacheEntriesAndHistoryTrim(t *testing.T) {
	tmp := t.TempDir()
	for _, key := range []string{"k1", "k2", "k3", "k4"} {
		SaveCachedCheck(tmp, key, ir.CheckResult{Name: key, Status: ir.StatusPass})
	}
	cacheDir := filepath.Join(tmp, ".nut", "cache")
	pruneCacheEntries(cacheDir, 2)
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 cache entries after prune, got %d", len(entries))
	}

	for i := 0; i < 5; i++ {
		if err := AppendHistory(tmp, []ir.MetricSample{{
			Name:    "lat",
			Value:   float64(i + 1),
			Unit:    "ms",
			Samples: []float64{1, 2, 3},
			Status:  ir.StatusPass,
		}}); err != nil {
			t.Fatalf("AppendHistory failed: %v", err)
		}
	}
	histPath := filepath.Join(tmp, ".nut", "history.jsonl")
	raw, err := os.ReadFile(histPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"samples"`) {
		t.Fatalf("expected compact history without samples array, got: %s", string(raw))
	}
	trimHistoryFile(histPath, 2)
	trimmed, err := os.ReadFile(histPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(trimmed)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 history lines after trim, got %d", len(lines))
	}
}
