package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/noponoponopo/nut/internal/engine"
	"github.com/noponoponopo/nut/internal/ir"
)

func RunSelfTests(ctx *SpecContext) []ir.CheckResult {
	var examples []ir.RawBlock
	for _, b := range ctx.Spec.Blocks {
		if b.Category == ir.CategoryExample {
			examples = append(examples, b)
		}
	}
	if len(examples) == 0 {
		return nil
	}

	results := make([]ir.CheckResult, len(examples))
	globalEnv := mergeGlobalEnv(ctx)

	var wg sync.WaitGroup
	for idx, ex := range examples {
		wg.Add(1)
		go func(i int, b ir.RawBlock) {
			defer wg.Done()
			start := time.Now()
			targetRule, ok := ctx.BlocksByName[b.ExampleTarget]
			if !ok {
				results[i] = ir.CheckResult{
					Name:      b.Name,
					Category:  ir.CategoryExample,
					Status:    ir.StatusError,
					Guarantee: ir.GuaranteeStatic,
					Summary:   fmt.Sprintf("Example references unknown rule %q", b.ExampleTarget),
					Location:  b.Location,
					Evidence:  ir.Evidence{Engine: "builtin:selftest"},
				}
				return
			}

			eng := detectVerifyEngine(ctx, targetRule)
			var findings []ir.Finding
			var unsupported bool
			var err error

			multiFiles := parseExampleFiles(b)
			virtualFile := b.Field("file")

			switch {
			case multiFiles != nil:
				findings, err = runMultiFileSelfTest(ctx, targetRule, eng, multiFiles, globalEnv)
			case targetRule.Category == ir.CategoryEnforce:
				expected := targetRule.Body
				if !strings.HasSuffix(expected, "\n") {
					expected += "\n"
				}
				actual := b.Body
				if !strings.HasSuffix(actual, "\n") {
					actual += "\n"
				}
				if actual != expected {
					findings = []ir.Finding{{File: "<example>", Message: "Enforce example content differs from spec"}}
				}
			case eng == "builtin:imports":
				if virtualFile == "" {
					virtualFile = "snippet.txt"
				}
				findings, err = runMultiFileSelfTest(ctx, targetRule, eng, map[string]string{virtualFile: b.Body}, globalEnv)
			case eng == "builtin:pattern":
				findings, err = engine.TestPatternSnippet(targetRule, virtualFile, b.Body)
			case eng == "builtin:structured":
				findings, err = engine.TestStructuredSnippet(targetRule, b.Body)
			case eng == "builtin:fs":
				findings = engine.TestFSSnippet(targetRule, virtualFile, b.Body)
			case eng == "adapter:ast-grep":
				findings, unsupported, err = engine.TestAstGrepSnippet(targetRule, b.Body)
			case eng == "adapter:semgrep":
				findings, unsupported, err = engine.TestSemgrepSnippet(targetRule, virtualFile, b.Body)
			case eng == "builtin:docs" || eng == "builtin:logic" || eng == "builtin:shell" || strings.HasPrefix(eng, "custom:"):
				fName := virtualFile
				if fName == "" {
					if eng == "builtin:docs" {
						fName = "snippet.md"
					} else {
						fName = "snippet.txt"
					}
				}
				findings, err = runMultiFileSelfTest(ctx, targetRule, eng, map[string]string{fName: b.Body}, globalEnv)
			default:
				unsupported = true
			}

			dur := float64(time.Since(start).Microseconds()) / 1000.0
			if unsupported {
				results[i] = ir.CheckResult{
					Name:      b.Name,
					Category:  ir.CategoryExample,
					Status:    ir.StatusUnsupported,
					Guarantee: ir.GuaranteeStatic,
					Summary:   fmt.Sprintf("Self-test unsupported for engine %s", eng),
					Location:  b.Location,
					Evidence:  ir.Evidence{Engine: eng, DurationMs: dur},
				}
				return
			}
			if err != nil {
				results[i] = ir.CheckResult{
					Name:      b.Name,
					Category:  ir.CategoryExample,
					Status:    ir.StatusError,
					Guarantee: ir.GuaranteeStatic,
					Summary:   fmt.Sprintf("Self-test error: %v", err),
					Location:  b.Location,
					Evidence:  ir.Evidence{Engine: eng, DurationMs: dur},
				}
				return
			}

			expectFail := b.ExampleExpect == "fail"
			didFail := len(findings) > 0

			if expectFail == didFail {
				msg := fmt.Sprintf("Self-test PASS: rule %q correctly passed valid example", targetRule.Name)
				if expectFail {
					msg = fmt.Sprintf("Self-test PASS: rule %q correctly caught invalid example (%d finding)", targetRule.Name, len(findings))
				}
				results[i] = ir.CheckResult{
					Name:      b.Name,
					Category:  ir.CategoryExample,
					Status:    ir.StatusPass,
					Guarantee: ir.GuaranteeStatic,
					Summary:   msg,
					Location:  b.Location,
					Evidence:  ir.Evidence{Engine: eng, DurationMs: dur},
				}
				return
			}

			msg := fmt.Sprintf("Self-test FAIL: rule %q falsely flagged valid example", targetRule.Name)
			if expectFail {
				msg = fmt.Sprintf("Self-test FAIL: rule %q MISSED invalid example (expected violation, got 0)", targetRule.Name)
			}
			results[i] = ir.CheckResult{
				Name:      b.Name,
				Category:  ir.CategoryExample,
				Status:    ir.StatusFail,
				Guarantee: ir.GuaranteeStatic,
				Summary:   msg,
				Location:  b.Location,
				Evidence:  ir.Evidence{Engine: eng, DurationMs: dur, Findings: findings},
			}
		}(idx, ex)
	}
	wg.Wait()
	return results
}

func RunFix(ctx *SpecContext, onlyNames map[string]bool) []ir.CheckResult {
	var results []ir.CheckResult
	globalEnv := mergeGlobalEnv(ctx)

	for _, b := range ctx.Spec.Blocks {
		if len(onlyNames) > 0 && !onlyNames[b.Name] {
			continue
		}
		if b.Category == ir.CategoryEnforce {
			results = append(results, engine.RunEnforceBlock(ctx.Cwd, b, "tangle"))
			continue
		}
		if b.Category == ir.CategoryVerify {
			fixCmd := b.Field("fix")
			if fixCmd == "" {
				continue
			}
			files, _ := ctx.ResolveTargetFiles(b.Target)
			rendered, cleanup := engine.RenderCustomEngineCommand(fixCmd, b, files)
			cloned := b
			cloned.Fields = copyFields(b.Fields)
			cloned.Fields["run"] = []string{rendered}
			res := engine.RunShellCheck(ctx.Cwd, cloned, globalEnv, InferGuarantee(b))
			cleanup()
			res.Evidence.Engine = "builtin:fix"
			results = append(results, res)
		}
	}
	return results
}

func parseExampleFiles(b ir.RawBlock) map[string]string {
	files := make(map[string]string)
	lines := strings.Split(b.Body, "\n")
	curPath := b.Field("file")
	var buf []string
	foundMulti := false

	flush := func() {
		if curPath == "" {
			curPath = "snippet.txt"
		}
		files[curPath] = strings.Join(buf, "\n")
		buf = nil
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "--- file:") && strings.HasSuffix(trimmed, "---") {
			if foundMulti || len(buf) > 0 {
				flush()
			}
			foundMulti = true
			inner := strings.TrimSuffix(strings.TrimPrefix(trimmed, "--- file:"), "---")
			curPath = strings.TrimSpace(inner)
			continue
		}
		buf = append(buf, line)
	}
	if foundMulti {
		flush()
		return files
	}
	return nil
}

func runMultiFileSelfTest(ctx *SpecContext, rule ir.RawBlock, eng string, files map[string]string, globalEnv map[string]string) ([]ir.Finding, error) {
	tmpDir, err := os.MkdirTemp("", "nut-selftest-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	relPaths := make([]string, 0, len(files))
	for rel, content := range files {
		if !filepath.IsLocal(rel) {
			return nil, fmt.Errorf("invalid example file path %q", rel)
		}
		clean := filepath.ToSlash(filepath.Clean(rel))
		full := filepath.Join(tmpDir, clean)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return nil, err
		}
		relPaths = append(relPaths, clean)
	}
	sort.Strings(relPaths)

	switch {
	case eng == "builtin:imports":
		res := engine.RunImportCheckWithOptions(tmpDir, rule, relPaths, ir.GuaranteeStatic, engine.ImportCheckOptions{Syntaxes: ctx.ImportSyntaxes})
		if res.Status == ir.StatusError {
			return nil, fmt.Errorf("%s", res.Summary)
		}
		return res.Evidence.Findings, nil
	case eng == "builtin:pattern":
		res := engine.RunPatternCheck(tmpDir, rule, relPaths, ir.GuaranteeStatic)
		return res.Evidence.Findings, nil
	case eng == "builtin:structured":
		res := engine.RunStructuredCheck(tmpDir, rule, relPaths, ir.GuaranteeContract)
		return res.Evidence.Findings, nil
	case eng == "builtin:fs":
		res := engine.RunFSCheck(tmpDir, rule, relPaths, ir.GuaranteeContract)
		return res.Evidence.Findings, nil
	case eng == "builtin:docs":
		res := engine.RunDocsCheck(tmpDir, rule, relPaths, ir.GuaranteeContract)
		return res.Evidence.Findings, nil
	case eng == "builtin:logic":
		resolver := func(_ string) ([]string, error) { return relPaths, nil }
		res := engine.RunLogicCheck(tmpDir, rule, resolver, ir.GuaranteeStatic)
		if res.Status == ir.StatusError {
			return nil, fmt.Errorf("%s", res.Summary)
		}
		return res.Evidence.Findings, nil
	case strings.HasPrefix(eng, "custom:"):
		engName := strings.TrimPrefix(eng, "custom:")
		engDef := ctx.Engines[engName]
		tmpl := engDef.Field("run")
		if tmpl == "" {
			tmpl = engDef.Field("cmd")
		}
		rendered, cleanup := engine.RenderCustomEngineCommand(tmpl, rule, relPaths)
		defer cleanup()
		cloned := rule
		cloned.Fields = copyFields(rule.Fields)
		cloned.Fields["run"] = []string{rendered}
		res := engine.RunShellCheck(tmpDir, cloned, globalEnv, ir.GuaranteeStatic)
		if res.Status != ir.StatusPass {
			if len(res.Evidence.Findings) > 0 {
				return res.Evidence.Findings, nil
			}
			return []ir.Finding{{Message: res.Summary}}, nil
		}
		return nil, nil
	default:
		res := engine.RunShellCheck(tmpDir, rule, globalEnv, ir.GuaranteeTest)
		if res.Status != ir.StatusPass {
			if len(res.Evidence.Findings) > 0 {
				return res.Evidence.Findings, nil
			}
			return []ir.Finding{{Message: res.Summary}}, nil
		}
		return nil, nil
	}
}
