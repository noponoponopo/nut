package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/engine"
	"github.com/noponoponopo/nut/internal/glob"
	"github.com/noponoponopo/nut/internal/ir"
	"github.com/noponoponopo/nut/internal/parser"
	"github.com/noponoponopo/nut/internal/runner"
)

func cmdValidate(ctx *runner.SpecContext, isAudit bool, pa parsedArgs) int {
	rep := runner.ValidateSpec(ctx)
	if pa.asJSON || pa.format == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		return ir.StatusExitCode(rep.Status)
	}
	fmt.Printf("Spec validation: %s (%d error(s), %d warning(s))\n", rep.Status, len(rep.Errors), len(rep.Warnings))
	for _, e := range rep.Errors {
		fmt.Printf("  [ERROR] %s\n", e)
	}
	for _, w := range rep.Warnings {
		fmt.Printf("  [WARN]  %s\n", w)
	}
	if isAudit {
		if len(rep.MissingExamples) > 0 {
			fmt.Printf("\nRules missing self-test examples (%d): %s\n", len(rep.MissingExamples), strings.Join(rep.MissingExamples, ", "))
		}
		if len(rep.UnverifiedHeadings) > 0 {
			fmt.Printf("\nUNVERIFIED prose-only headings (%d):\n", len(rep.UnverifiedHeadings))
			for _, h := range rep.UnverifiedHeadings {
				fmt.Printf("  - %s:%d — %s\n", h.File, h.Line, strings.Join(h.Path, " > "))
			}
		}
	}
	return ir.StatusExitCode(rep.Status)
}

func cmdFix(cwd string, ctx *runner.SpecContext, specFiles []string, pa parsedArgs) int {
	start := time.Now()
	fixes := runner.RunFix(ctx, pa.only)
	checks := runner.RunVerifications(ctx, pa.only)
	var statuses []ir.Status
	for _, f := range fixes {
		statuses = append(statuses, f.Status)
	}
	for _, c := range checks {
		statuses = append(statuses, c.Status)
	}
	report := ir.RunReport{
		Timestamp:  time.Now().UTC().Format(time.RFC3339),
		Cwd:        cwd,
		SpecFiles:  ctx.Spec.Files,
		Overall:    ir.CombineStatuses(statuses),
		Checks:     append(fixes, checks...),
		DurationMs: float64(time.Since(start).Microseconds()) / 1000.0,
	}
	return printReportWithFormat(os.Stdout, report, pa.format, pa.asJSON, pa.verbose)
}

func cmdExplain(cwd string, ctx *runner.SpecContext, target string, pa parsedArgs) int {
	b, ok := ctx.BlocksByName[target]
	if !ok {
		fmt.Fprintf(os.Stderr, "Unknown block %q\n", target)
		return 2
	}
	lock, _ := runner.LoadRatchetLock(cwd)
	var locked *ir.RatchetEntry
	if lock != nil {
		if e, exists := lock.Entries[target]; exists {
			locked = &e
		}
	}
	info := map[string]any{
		"name":         b.Name,
		"category":     b.Category,
		"keyword":      b.Keyword,
		"guarantee":    runner.InferGuarantee(b),
		"target":       b.Target,
		"location":     b.Location,
		"ratchet_lock": locked,
	}
	if pa.asJSON || pa.format == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(info)
		return 0
	}
	fmt.Printf("Block:     %s (%s / %s)\n", b.Name, b.Category, b.Keyword)
	fmt.Printf("Location:  %s:%d-%d\n", b.Location.File, b.Location.Line, b.Location.EndLine)
	if len(b.Location.HeadingPath) > 0 {
		fmt.Printf("Section:   %s\n", strings.Join(b.Location.HeadingPath, " > "))
	}
	fmt.Printf("Guarantee: %s\n", runner.InferGuarantee(b))
	if b.Target != "" {
		fmt.Printf("Target:    %s\n", b.Target)
	}
	if b.Location.Narrative != "" {
		fmt.Printf("Rationale: %s\n", b.Location.Narrative)
	}
	if locked != nil {
		fmt.Printf("Ratchet:   locked (hash=%s, fail_examples=%d)\n", locked.ContentHash, locked.FailExamples)
	}
	return 0
}

func cmdFrontier(cwd string, ctx *runner.SpecContext, pa parsedArgs) int {
	pts, dirs, err := runner.ComputeParetoFrontier(cwd, ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "frontier error: %v\n", err)
		return 2
	}
	if pa.asJSON || pa.format == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"objectives": dirs, "frontier": pts})
		return 0
	}
	if len(pts) == 0 {
		fmt.Println("No historical benchmark entries match all objectives yet. Run `nut bench` first.")
		return 0
	}
	fmt.Printf("Pareto Frontier (%d non-dominated point(s)):\n", len(pts))
	keys := make([]string, 0, len(dirs))
	for k := range dirs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, p := range pts {
		var parts []string
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s=%.2f", k, p.Metrics[k]))
		}
		fmt.Printf("  #%d [%s] %s\n", i+1, p.Timestamp, strings.Join(parts, ", "))
	}
	return 0
}

func cmdRuns(cwd string, pa parsedArgs) int {
	limit := 20
	if len(pa.positionals) > 0 {
		if n, err := strconv.Atoi(pa.positionals[0]); err == nil && n > 0 {
			limit = n
		}
	}
	recs, err := runner.ListRunRecords(cwd, limit)
	if err != nil {
		fmt.Fprintf(os.Stderr, "runs error: %v\n", err)
		return 2
	}
	if pa.asJSON || pa.format == "json" {
		type summary struct {
			RunID      string    `json:"run_id"`
			Timestamp  string    `json:"timestamp"`
			Command    string    `json:"command,omitempty"`
			Overall    ir.Status `json:"overall"`
			GitCommit  string    `json:"git_commit,omitempty"`
			DurationMs float64   `json:"duration_ms"`
		}
		out := make([]summary, 0, len(recs))
		for _, r := range recs {
			cmd, commit := "", ""
			if r.Provenance != nil {
				cmd = r.Provenance.Command
				commit = r.Provenance.GitCommit
			}
			out = append(out, summary{
				RunID:      r.RunID,
				Timestamp:  r.Timestamp,
				Command:    cmd,
				Overall:    r.Overall,
				GitCommit:  commit,
				DurationMs: r.DurationMs,
			})
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
		return 0
	}
	if len(recs) == 0 {
		fmt.Println("No run records found in .nut/runs/. Run `nut check`, `nut bench`, or `nut gate` first.")
		return 0
	}
	for _, r := range recs {
		cmd, commit := "-", "-"
		if r.Provenance != nil {
			if r.Provenance.Command != "" {
				cmd = r.Provenance.Command
			}
			if r.Provenance.GitCommit != "" {
				commit = r.Provenance.GitCommit
			}
		}
		fmt.Printf("%-24s %-12s %-14s %-10s %7.1fms  %s\n", r.RunID, "["+string(r.Overall)+"]", cmd, commit, r.DurationMs, r.Timestamp)
	}
	return 0
}

func cmdReplay(cwd string, ctx *runner.SpecContext, specFiles []string, runID string, pa parsedArgs) int {
	prev, err := runner.LoadRunRecord(cwd, runID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "replay error: %v\n", err)
		return 2
	}
	cmd := ""
	if prev.Provenance != nil {
		cmd = prev.Provenance.Command
		if prev.Provenance.Seed != "" {
			ctx.Seed = prev.Provenance.Seed
		}
	}
	ctx.NoCache = true

	if strings.HasPrefix(cmd, "gate:") {
		gateName := strings.TrimPrefix(cmd, "gate:")
		report, err := runner.RunGate(cwd, ctx, ctx.Spec.Files, gateName, runner.GateOptions{
			MinGuarantee: pa.minGuarantee,
			Against:      pa.against,
			NoRatchet:    pa.noRatchet,
			RatchetBase:  pa.ratchetBase,
			Seed:         ctx.Seed,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "replay error: %v\n", err)
			return 2
		}
		if !pa.asJSON {
			fmt.Fprintf(os.Stderr, "Replayed %s (%s: previous=%s, current=%s)\n", prev.RunID, cmd, prev.Overall, report.Overall)
		}
		return printReportWithFormat(os.Stdout, report, pa.format, pa.asJSON, pa.verbose)
	}

	if cmd == "bench" {
		only := make(map[string]bool)
		for _, m := range prev.Metrics {
			if _, ok := ctx.BlocksByName[m.Name]; ok {
				only[m.Name] = true
			}
		}
		baseline, err := runner.LoadComparisonBaseline(cwd, pa.against)
		if err != nil {
			fmt.Fprintf(os.Stderr, "replay baseline error: %v\n", err)
			return 2
		}
		metrics := runner.RunMeasures(ctx, only)
		evals := runner.RunBenchmarkEvaluations(ctx, metrics, baseline, len(only) > 0, false)
		var statuses []ir.Status
		for _, m := range metrics {
			statuses = append(statuses, m.Status)
		}
		for _, e := range evals {
			statuses = append(statuses, e.Status)
		}
		replayed := ir.RunReport{
			Timestamp:   time.Now().UTC().Format(time.RFC3339),
			Cwd:         cwd,
			SpecFiles:   ctx.Spec.Files,
			Overall:     ir.CombineStatuses(statuses),
			Metrics:     metrics,
			Evaluations: evals,
		}
		if !pa.asJSON {
			fmt.Fprintf(os.Stderr, "Replayed %s (bench: previous=%s, current=%s)\n", prev.RunID, prev.Overall, replayed.Overall)
		}
		return printReportWithFormat(os.Stdout, replayed, pa.format, pa.asJSON, pa.verbose)
	}

	if cmd != "check" {
		fmt.Fprintf(os.Stderr, "replay error: unsupported recorded command %q\n", cmd)
		return 2
	}
	only := make(map[string]bool)
	for _, c := range prev.Checks {
		if c.Category == ir.CategoryVerify || c.Category == ir.CategoryEnforce {
			only[c.Name] = true
		}
	}
	if len(only) == 0 {
		fmt.Fprintln(os.Stderr, "replay error: recorded run has no checks to replay")
		return 2
	}
	checks := runner.RunVerifications(ctx, only)
	var statuses []ir.Status
	for _, c := range checks {
		statuses = append(statuses, c.Status)
	}
	replayed := ir.RunReport{
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Cwd:       cwd,
		SpecFiles: ctx.Spec.Files,
		Overall:   ir.CombineStatuses(statuses),
		Checks:    checks,
	}
	if !pa.asJSON {
		fmt.Fprintf(os.Stderr, "Replayed %s (previous overall=%s, current overall=%s)\n", prev.RunID, prev.Overall, replayed.Overall)
	}
	return printReportWithFormat(os.Stdout, replayed, pa.format, pa.asJSON, pa.verbose)
}

func cmdRunOperate(cwd string, ctx *runner.SpecContext, specFiles []string, name string, pa parsedArgs) int {
	if tool, ok := ctx.Tools[name]; ok {
		extra := map[string]string{}
		if len(pa.extraArgs) > 0 {
			extra["NUT_ARGS"] = strings.Join(pa.extraArgs, " ")
		}
		res := engine.RunShellCheck(cwd, tool, extra, ir.GuaranteeCustom)
		res.Evidence.Engine = "tool:" + name
		report := ir.RunReport{
			Timestamp: time.Now().UTC().Format(time.RFC3339),
			Cwd:       cwd,
			SpecFiles: ctx.Spec.Files,
			Overall:   res.Status,
			Checks:    []ir.CheckResult{res},
		}
		return printReportWithFormat(os.Stdout, report, pa.format, pa.asJSON, pa.verbose)
	}
	if wf, ok := ctx.Workflows[name]; ok {
		return runWorkflowSteps(cwd, ctx, wf, pa)
	}
	fmt.Fprintf(os.Stderr, "No tool or workflow named %q found in spec\n", name)
	return 2
}

func runWorkflowSteps(cwd string, ctx *runner.SpecContext, wf ir.RawBlock, pa parsedArgs) int {
	start := time.Now()
	steps := append([]string{}, wf.Lines...)
	for _, s := range wf.Fields["steps"] {
		for _, p := range strings.Split(s, ",") {
			if tp := strings.TrimSpace(p); tp != "" {
				steps = append(steps, tp)
			}
		}
	}
	var allChecks []ir.CheckResult
	var allMetrics []ir.MetricSample
	var allEvals []ir.EvaluationResult
	var statuses []ir.Status
	baseline, _ := runner.LoadComparisonBaseline(cwd, pa.against)

	for _, step := range steps {
		step = strings.TrimSpace(step)
		if step == "" {
			continue
		}
		blk, exists := ctx.BlocksByName[step]
		if !exists {
			errRes := ir.CheckResult{
				Name:     step,
				Status:   ir.StatusError,
				Summary:  fmt.Sprintf("workflow %q references unknown step %q", wf.Name, step),
				Evidence: ir.Evidence{Engine: "builtin:workflow"},
			}
			allChecks = append(allChecks, errRes)
			statuses = append(statuses, ir.StatusError)
			break
		}
		stepFailed := false
		switch {
		case blk.Category == ir.CategoryOperate && blk.Keyword == "tool":
			res := engine.RunShellCheck(cwd, blk, nil, ir.GuaranteeCustom)
			res.Evidence.Engine = "tool:" + blk.Name
			allChecks = append(allChecks, res)
			statuses = append(statuses, res.Status)
			stepFailed = res.Status != ir.StatusPass && res.Status != ir.StatusWarn && res.Status != ir.StatusSkipped
		case blk.Category == ir.CategoryOperate && blk.Keyword == "gate":
			rep, err := runner.RunGate(cwd, ctx, ctx.Spec.Files, blk.Name, runner.GateOptions{
				MinGuarantee: pa.minGuarantee,
				Against:      pa.against,
				NoRatchet:    pa.noRatchet,
				RatchetBase:  pa.ratchetBase,
				Seed:         pa.seed,
			})
			if err != nil {
				allChecks = append(allChecks, ir.CheckResult{Name: blk.Name, Status: ir.StatusError, Summary: err.Error(), Evidence: ir.Evidence{Engine: "builtin:gate"}})
				statuses = append(statuses, ir.StatusError)
				stepFailed = true
			} else {
				allChecks = append(allChecks, rep.Checks...)
				allMetrics = append(allMetrics, rep.Metrics...)
				allEvals = append(allEvals, rep.Evaluations...)
				statuses = append(statuses, rep.Overall)
				stepFailed = rep.Overall != ir.StatusPass && rep.Overall != ir.StatusWarn && rep.Overall != ir.StatusSkipped
			}
		case blk.Category == ir.CategoryVerify || blk.Category == ir.CategoryEnforce:
			res := runner.RunVerifications(ctx, map[string]bool{blk.Name: true})
			allChecks = append(allChecks, res...)
			for _, r := range res {
				statuses = append(statuses, r.Status)
				if r.Status != ir.StatusPass && r.Status != ir.StatusWarn && r.Status != ir.StatusSkipped {
					stepFailed = true
				}
			}
		case blk.Category == ir.CategoryMeasure:
			ms := runner.RunMeasures(ctx, map[string]bool{blk.Name: true})
			allMetrics = append(allMetrics, ms...)
			for _, m := range ms {
				statuses = append(statuses, m.Status)
				if m.Status != ir.StatusPass && m.Status != ir.StatusSkipped {
					stepFailed = true
				}
			}
		case blk.Category == ir.CategoryEvaluate:
			evs := runner.RunBenchmarkEvaluations(ctx, allMetrics, baseline, true, false)
			for _, e := range evs {
				if e.Name == blk.Name {
					allEvals = append(allEvals, e)
					statuses = append(statuses, e.Status)
					if e.Status != ir.StatusPass && e.Status != ir.StatusWarn && e.Status != ir.StatusSkipped {
						stepFailed = true
					}
				}
			}
		default:
			allChecks = append(allChecks, ir.CheckResult{
				Name:     blk.Name,
				Status:   ir.StatusError,
				Summary:  fmt.Sprintf("block %q (%s) is not executable as a workflow step", blk.Name, blk.Category),
				Evidence: ir.Evidence{Engine: "builtin:workflow"},
			})
			statuses = append(statuses, ir.StatusError)
			stepFailed = true
		}
		if stepFailed {
			break
		}
	}

	report := ir.RunReport{
		Timestamp:   time.Now().UTC().Format(time.RFC3339),
		Cwd:         cwd,
		SpecFiles:   ctx.Spec.Files,
		Overall:     ir.CombineStatuses(statuses),
		Checks:      allChecks,
		Metrics:     allMetrics,
		Evaluations: allEvals,
		DurationMs:  float64(time.Since(start).Microseconds()) / 1000.0,
	}
	return printReportWithFormat(os.Stdout, report, pa.format, pa.asJSON, pa.verbose)
}

func workspaceFingerprint(cwd string) string {
	files, _ := glob.ScanFiles(cwd, []string{"**/*"}, nil)
	h := sha256.New()
	for _, f := range files {
		if info, err := os.Stat(filepath.Join(cwd, f)); err == nil {
			fmt.Fprintf(h, "%s:%d:%d\n", f, info.Size(), info.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

func cmdWatch(cwd string, specArgs []string, pa parsedArgs) int {
	fmt.Fprintln(os.Stderr, "Watching for file changes (Ctrl+C to stop)...")
	lastFP := ""
	for {
		fp := workspaceFingerprint(cwd)
		if fp != lastFP {
			specFiles, err := runner.DiscoverSpecFiles(cwd, specArgs)
			if err != nil {
				fmt.Fprintf(os.Stderr, "[watch] spec discovery error: %v\n", err)
			} else if len(specFiles) == 0 {
				fmt.Fprintf(os.Stderr, "[watch] no spec files found\n")
			} else if spec, err := parser.LoadSpecs(specFiles); err != nil {
				fmt.Fprintf(os.Stderr, "[watch] spec load error: %v\n", err)
			} else if ctx, err := runner.BuildSpecContext(cwd, spec); err != nil {
				fmt.Fprintf(os.Stderr, "[watch] spec resolution error: %v\n", err)
			} else {
				for _, d := range spec.Diagnostics {
					fmt.Fprintf(os.Stderr, "%s:%d: [%s] %s\n", d.File, d.Line, d.Severity, d.Message)
				}
				ctx.MaxJobs = pa.jobs
				ctx.NoCache = pa.noCache
				ctx.Seed = pa.seed
				_ = cmdCheck(cwd, ctx, specFiles, pa)
			}

			lastFP = workspaceFingerprint(cwd)
		}
		time.Sleep(1 * time.Second)
	}
}

func cmdList(spec ir.NutSpec) int {
	for _, b := range spec.Blocks {
		extra := ""
		if b.Target != "" {
			extra += " in " + b.Target
		}
		if b.OutputPath != "" {
			extra += " -> " + b.OutputPath
		}
		if b.Via != "" {
			extra += " via " + b.Via
		}
		fmt.Printf("%-10s %-24s %-10s %s:%d%s\n", b.Category, b.Name, "("+b.Keyword+")", b.Location.File, b.Location.Line, extra)
	}
	return 0
}

func cmdTangle(cwd string, ctx *runner.SpecContext, specFiles []string, pa parsedArgs) int {
	start := time.Now()
	checks := runner.RunTangle(ctx, pa.only)
	statuses := make([]ir.Status, 0, len(checks))
	for _, c := range checks {
		statuses = append(statuses, c.Status)
	}
	report := ir.RunReport{
		Timestamp:  time.Now().UTC().Format(time.RFC3339),
		Cwd:        cwd,
		SpecFiles:  ctx.Spec.Files,
		Overall:    ir.CombineStatuses(statuses),
		Checks:     checks,
		DurationMs: float64(time.Since(start).Microseconds()) / 1000.0,
	}
	return printReportWithFormat(os.Stdout, report, pa.format, pa.asJSON, pa.verbose)
}

func cmdSelfTest(cwd string, ctx *runner.SpecContext, specFiles []string, pa parsedArgs) int {
	start := time.Now()
	st := runner.RunSelfTests(ctx)
	statuses := make([]ir.Status, 0, len(st))
	for _, s := range st {
		statuses = append(statuses, s.Status)
	}
	report := ir.RunReport{
		Timestamp:  time.Now().UTC().Format(time.RFC3339),
		Cwd:        cwd,
		SpecFiles:  ctx.Spec.Files,
		Overall:    ir.CombineStatuses(statuses),
		SelfTests:  st,
		DurationMs: float64(time.Since(start).Microseconds()) / 1000.0,
	}
	return printReportWithFormat(os.Stdout, report, pa.format, pa.asJSON, pa.verbose)
}

func isSpecPathArg(cwd, arg string) bool {
	if strings.HasSuffix(arg, ".md") || strings.HasSuffix(arg, ".nut") {
		return true
	}
	full := arg
	if !filepath.IsAbs(full) {
		full = filepath.Join(cwd, arg)
	}
	_, err := os.Stat(full)
	return err == nil
}
