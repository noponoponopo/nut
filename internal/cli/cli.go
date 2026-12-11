package cli

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
	"github.com/noponoponopo/nut/internal/mcp"
	"github.com/noponoponopo/nut/internal/parser"
	"github.com/noponoponopo/nut/internal/runner"
)

type parsedArgs struct {
	command               string
	positionals           []string
	specs                 []string
	extraArgs             []string
	asJSON                bool
	format                string
	only                  map[string]bool
	changed               bool
	changedBase           string
	affected              bool
	saveBaseline          bool
	saveViolationBaseline bool
	against               string
	weave                 bool
	checksOnly            bool
	benchOnly             bool
	noRatchet             bool
	ratchetBase           string
	noCache               bool
	noRecord              bool
	verbose               bool
	jobs                  int
	seed                  string
	reason                string
	minGuarantee          string
}

const usageText = `nut — Literate Specification Compiler, Verifier & Benchmarker

Usage:
  nut check    [specs...] [--spec path] [--format text|json|sarif|junit|github] [--only name]
                          [--changed] [--changed-base ref] [--affected]
                          [--jobs N] [--no-cache] [--no-record] [--seed S] [--weave] [--verbose]
                          [--no-ratchet] [--ratchet-base ref] [--save-violation-baseline]
                          [--min-guarantee level]
  nut bench    [specs...] [--format fmt] [--only name] [--save-baseline] [--against ref] [--no-record] [--weave]
  nut gate     [name] [specs...] [--format fmt] [--ratchet-base ref] [--min-guarantee level] [--no-record]
  nut validate [specs...] [--json]
  nut audit    [specs...] [--json]
  nut fix      [specs...] [--only name] [--format fmt]
  nut tangle   [specs...] [--only name]
  nut weave    [specs...] [--checks-only | --bench-only]
  nut selftest [specs...] [--format fmt]
  nut explain  <block-name> [specs...] [--json]
  nut frontier [specs...] [--json]
  nut runs     [limit] [--json]
  nut replay   <run-id|latest> [specs...] [--format fmt]
  nut run      <tool|workflow> [specs...] [--format fmt] [-- args...]
  nut watch    [specs...] [--only name]
  nut ratchet  update [--reason "..."] [specs...]
  nut list     [specs...]
  nut init     [path]
  nut mcp      [specs...]
  nut version
`

func Run(args []string) int {
	pa, err := parseCLIArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}
	if pa.command == "" || pa.command == "help" || pa.command == "-h" || pa.command == "--help" {
		fmt.Print(usageText)
		return 0
	}
	if pa.command == "version" || pa.command == "--version" || pa.command == "-V" {
		fmt.Printf("%s %s\n", ir.AppName, ir.ResolvedVersion())
		return 0
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}

	switch pa.command {
	case "init":
		return cmdInit(cwd, pa.positionals)
	case "runs":
		return cmdRuns(cwd, pa)
	case "mcp":
		if err := mcp.ServeStdio(cwd, append(append([]string(nil), pa.specs...), pa.positionals...)); err != nil {
			fmt.Fprintf(os.Stderr, "mcp error: %v\n", err)
			return 2
		}
		return 0
	case "watch":
		return cmdWatch(cwd, append(append([]string(nil), pa.specs...), pa.positionals...), pa)
	}

	specArgs := pa.positionals
	ratchetSub := ""
	gateName := ""
	subTarget := ""

	switch pa.command {
	case "ratchet":
		if len(specArgs) > 0 && (specArgs[0] == "update" || specArgs[0] == "check") {
			ratchetSub = specArgs[0]
			specArgs = specArgs[1:]
		}
	case "gate":
		if len(specArgs) > 0 && (len(pa.specs) > 0 || !isSpecPathArg(cwd, specArgs[0])) {
			gateName = specArgs[0]
			specArgs = specArgs[1:]
		}
	case "explain", "replay", "run":
		if len(specArgs) == 0 {
			fmt.Fprintf(os.Stderr, "Usage: nut %s <name>\n", pa.command)
			return 2
		}
		subTarget = specArgs[0]
		specArgs = specArgs[1:]
	}
	specArgs = append(append([]string(nil), pa.specs...), specArgs...)

	specFiles, err := runner.DiscoverSpecFiles(cwd, specArgs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error discovering specs: %v\n", err)
		return 2
	}
	if len(specFiles) == 0 {
		fmt.Fprintf(os.Stderr, "No spec files found (looked for SPEC.nut, SPEC.md, nut.md, specs/**/*.{nut,md}). Run `nut init` to create SPEC.nut.\n")
		return 2
	}

	spec, err := parser.LoadSpecs(specFiles)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error loading specs: %v\n", err)
		return 2
	}
	for _, d := range spec.Diagnostics {
		fmt.Fprintf(os.Stderr, "%s:%d: [%s] %s\n", d.File, d.Line, d.Severity, d.Message)
	}

	ctx, err := runner.BuildSpecContext(cwd, spec)
	if err != nil {
		fmt.Fprintf(os.Stderr, "spec resolution error: %v\n", err)
		return 2
	}
	ctx.MaxJobs = pa.jobs
	ctx.NoCache = pa.noCache
	ctx.Seed = pa.seed

	if pa.changed {
		ctx.ChangedActive = true
		changed, err := runner.DetectGitChangedFiles(cwd, pa.changedBase)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: --changed could not detect git changes: %v\n", err)
			return 2
		}
		if pa.affected {
			changed = runner.ExpandAffectedFiles(cwd, changed)
		}
		ctx.ChangedSet = changed
	}

	switch pa.command {
	case "list":
		return cmdList(spec)
	case "validate":
		return cmdValidate(ctx, false, pa)
	case "audit":
		return cmdValidate(ctx, true, pa)
	case "fix":
		return cmdFix(cwd, ctx, specFiles, pa)
	case "explain":
		return cmdExplain(cwd, ctx, subTarget, pa)
	case "frontier":
		return cmdFrontier(cwd, ctx, pa)
	case "replay":
		return cmdReplay(cwd, ctx, specFiles, subTarget, pa)
	case "run":
		return cmdRunOperate(cwd, ctx, specFiles, subTarget, pa)
	case "tangle":
		return cmdTangle(cwd, ctx, specFiles, pa)
	case "selftest":
		return cmdSelfTest(cwd, ctx, specFiles, pa)
	case "ratchet":
		return cmdRatchet(cwd, ctx, specFiles, ratchetSub, pa)
	case "bench":
		return cmdBench(cwd, ctx, specFiles, pa)
	case "gate":
		return cmdGate(cwd, ctx, specFiles, gateName, pa)
	case "weave":
		return cmdWeave(cwd, ctx, pa)
	case "check":
		return cmdCheck(cwd, ctx, specFiles, pa)
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n%s", pa.command, usageText)
		return 2
	}
}

func parseCLIArgs(args []string) (parsedArgs, error) {
	pa := parsedArgs{only: make(map[string]bool), format: "text"}
	if len(args) == 0 {
		return pa, nil
	}
	pa.command = args[0]
	for i := 1; i < len(args); i++ {
		raw := args[i]
		if raw == "--" {
			pa.extraArgs = append(pa.extraArgs, args[i+1:]...)
			break
		}
		a := raw
		inlineVal := ""
		hasInlineVal := false
		if strings.HasPrefix(raw, "--") {
			if k, v, ok := strings.Cut(raw, "="); ok {
				a = k
				inlineVal = v
				hasInlineVal = true
			}
		}
		var argErr error
		value := func() string {
			if hasInlineVal {
				if strings.TrimSpace(inlineVal) == "" {
					argErr = fmt.Errorf("%s requires a non-empty value", a)
					return ""
				}
				return inlineVal
			}
			if i+1 == len(args) || strings.TrimSpace(args[i+1]) == "" || strings.HasPrefix(args[i+1], "-") {
				argErr = fmt.Errorf("%s requires a value", a)
				return ""
			}
			i++
			return args[i]
		}
		rejectInline := func() {
			if hasInlineVal {
				argErr = fmt.Errorf("%s does not take a value", a)
			}
		}
		switch a {
		case "--json":
			rejectInline()
			pa.asJSON = true
			pa.format = "json"
		case "--format":
			pa.format = strings.ToLower(strings.TrimSpace(value()))
			switch pa.format {
			case "text", "json", "sarif", "junit", "github", "gha":
			default:
				if argErr == nil {
					argErr = fmt.Errorf("unknown report format %q", pa.format)
				}
			}
		case "--changed":
			rejectInline()
			pa.changed = true
		case "--changed-base":
			pa.changed = true
			pa.changedBase = value()
		case "--affected":
			rejectInline()
			pa.affected = true
			pa.changed = true
		case "--save-baseline":
			rejectInline()
			pa.saveBaseline = true
		case "--save-violation-baseline":
			rejectInline()
			pa.saveViolationBaseline = true
		case "--against":
			pa.against = value()
		case "--weave":
			rejectInline()
			pa.weave = true
		case "--checks-only":
			rejectInline()
			pa.checksOnly = true
		case "--bench-only":
			rejectInline()
			pa.benchOnly = true
		case "--no-ratchet":
			rejectInline()
			pa.noRatchet = true
		case "--ratchet-base":
			pa.ratchetBase = value()
		case "--no-cache":
			rejectInline()
			pa.noCache = true
		case "--no-record":
			rejectInline()
			pa.noRecord = true
		case "--verbose", "-v":
			rejectInline()
			pa.verbose = true
		case "--jobs", "-j":
			n, err := strconv.Atoi(value())
			if err == nil && n > 0 {
				pa.jobs = n
			} else if argErr == nil {
				argErr = fmt.Errorf("%s requires a positive integer", a)
			}
		case "--seed":
			pa.seed = value()
		case "--only":
			for _, name := range strings.Split(value(), ",") {
				if n := strings.TrimSpace(name); n != "" {
					pa.only[n] = true
				}
			}
			if argErr == nil && len(pa.only) == 0 {
				argErr = fmt.Errorf("--only requires at least one block name")
			}
		case "--reason":
			pa.reason = value()
		case "--min-guarantee":
			pa.minGuarantee = value()
		case "--spec", "-s":
			pa.specs = append(pa.specs, value())
		case "-h", "--help":
			pa.command = "help"
		case "--version", "-V":
			pa.command = "version"
		default:
			if strings.HasPrefix(raw, "-") {
				argErr = fmt.Errorf("unknown flag %q (run `nut --help` for usage)", raw)
			} else {
				pa.positionals = append(pa.positionals, raw)
			}
		}
		if argErr != nil {
			return pa, argErr
		}
	}
	return pa, nil
}

func cmdRatchet(cwd string, ctx *runner.SpecContext, specFiles []string, sub string, pa parsedArgs) int {
	if sub == "update" {
		lock, err := runner.UpdateRatchetLock(cwd, ctx, pa.reason)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ratchet update failed: %v\n", err)
			return 2
		}
		fmt.Printf("Updated .nut/ratchet.lock.json (%d entries locked).\n", len(lock.Entries))
		return 0
	}
	start := time.Now()
	res := runner.CheckRatchetWithBase(cwd, ctx, pa.ratchetBase)
	if len(res) == 0 {
		fmt.Println("No ratchet lock found. Run `nut ratchet update --reason \"initial lock\"` to enable ratchet protection.")
		return 0
	}
	report := ir.RunReport{
		Timestamp:  time.Now().UTC().Format(time.RFC3339),
		Cwd:        cwd,
		SpecFiles:  ctx.Spec.Files,
		Overall:    ir.CombineStatuses([]ir.Status{res[0].Status}),
		Ratchet:    res,
		DurationMs: float64(time.Since(start).Microseconds()) / 1000.0,
	}
	return printReportWithFormat(os.Stdout, report, pa.format, pa.asJSON, pa.verbose)
}

func cmdWeave(cwd string, ctx *runner.SpecContext, pa parsedArgs) int {
	start := time.Now()
	var checks, selfTests, ratchet []ir.CheckResult
	var metrics []ir.MetricSample
	var evals []ir.EvaluationResult
	var statuses []ir.Status

	hasMeasures := false
	for _, b := range ctx.Spec.Blocks {
		if b.Category == ir.CategoryMeasure {
			hasMeasures = true
			break
		}
	}

	if !pa.benchOnly {
		checks = runner.EnforceMinGuarantee(runner.RunVerifications(ctx, pa.only), pa.minGuarantee, ir.SourceLocation{}, "weave")
		selfTests = runner.RunSelfTests(ctx)
		if !pa.noRatchet {
			ratchet = runner.CheckRatchetWithBase(cwd, ctx, pa.ratchetBase)
		}
		for _, c := range checks {
			statuses = append(statuses, c.Status)
		}
		for _, s := range selfTests {
			statuses = append(statuses, s.Status)
		}
		for _, r := range ratchet {
			statuses = append(statuses, r.Status)
		}
	}

	if !pa.checksOnly && hasMeasures {
		baseline, err := runner.LoadComparisonBaseline(cwd, pa.against)
		if err != nil {
			fmt.Fprintf(os.Stderr, "load baseline: %v\n", err)
			return 2
		}
		metrics = runner.RunMeasures(ctx, nil)
		evals = runner.RunBenchmarkEvaluations(ctx, metrics, baseline, false, false)
		for _, m := range metrics {
			statuses = append(statuses, m.Status)
		}
		for _, e := range evals {
			statuses = append(statuses, e.Status)
		}
	}

	if len(ctx.Spec.Diagnostics) > 0 {
		statuses = append(statuses, ir.StatusError)
	}

	prov := runner.BuildProvenance(cwd, ctx.Spec, "weave", pa.seed)
	report := ir.RunReport{
		RunID:       prov.RunID,
		Timestamp:   prov.Timestamp,
		Cwd:         cwd,
		SpecFiles:   ctx.Spec.Files,
		Overall:     ir.CombineStatuses(statuses),
		Provenance:  prov,
		Checks:      checks,
		SelfTests:   selfTests,
		Metrics:     metrics,
		Evaluations: evals,
		Ratchet:     ratchet,
		DurationMs:  float64(time.Since(start).Microseconds()) / 1000.0,
	}
	if updated, err := runner.WeaveReport(cwd, report); err == nil && !pa.asJSON {
		fmt.Fprintf(os.Stderr, "Woven report into: %s\n", strings.Join(updated, ", "))
	}
	return printReportWithFormat(os.Stdout, report, pa.format, pa.asJSON, pa.verbose)
}

func cmdCheck(cwd string, ctx *runner.SpecContext, specFiles []string, pa parsedArgs) int {
	start := time.Now()
	checks := runner.EnforceMinGuarantee(runner.RunVerifications(ctx, pa.only), pa.minGuarantee, ir.SourceLocation{}, "check")
	if pa.saveViolationBaseline {
		n, err := runner.SaveViolationBaseline(cwd, checks)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: failed to save violation baseline: %v\n", err)
		} else if !pa.asJSON {
			fmt.Fprintf(os.Stderr, "Saved %d violation fingerprint(s) to .nut/violations-baseline.json\n", n)
		}
	}
	selfTests := runner.RunSelfTests(ctx)
	var ratchet []ir.CheckResult
	if !pa.noRatchet {
		ratchet = runner.CheckRatchetWithBase(cwd, ctx, pa.ratchetBase)
	}

	var statuses []ir.Status
	for _, c := range checks {
		statuses = append(statuses, c.Status)
	}
	for _, s := range selfTests {
		statuses = append(statuses, s.Status)
	}
	for _, r := range ratchet {
		statuses = append(statuses, r.Status)
	}
	if len(ctx.Spec.Diagnostics) > 0 {
		statuses = append(statuses, ir.StatusError)
	}

	prov := runner.BuildProvenance(cwd, ctx.Spec, "check", pa.seed)
	report := ir.RunReport{
		RunID:      prov.RunID,
		Timestamp:  prov.Timestamp,
		Cwd:        cwd,
		SpecFiles:  ctx.Spec.Files,
		Overall:    ir.CombineStatuses(statuses),
		Provenance: prov,
		Checks:     checks,
		SelfTests:  selfTests,
		Ratchet:    ratchet,
		DurationMs: float64(time.Since(start).Microseconds()) / 1000.0,
	}
	if !pa.noRecord {
		_ = runner.SaveRunRecord(cwd, report)
	}

	if pa.weave {
		if updated, err := runner.WeaveReport(cwd, report); err == nil && !pa.asJSON {
			fmt.Fprintf(os.Stderr, "Woven report into: %s\n", strings.Join(updated, ", "))
		}
	}

	return printReportWithFormat(os.Stdout, report, pa.format, pa.asJSON, pa.verbose)
}

func cmdBench(cwd string, ctx *runner.SpecContext, specFiles []string, pa parsedArgs) int {
	if len(ctx.Spec.Diagnostics) > 0 {
		return 2
	}
	start := time.Now()
	baseline, err := runner.LoadComparisonBaseline(cwd, pa.against)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load baseline: %v\n", err)
		return 2
	}
	metrics := runner.RunMeasures(ctx, pa.only)
	_ = runner.AppendHistory(cwd, metrics)
	partial := len(pa.only) > 0
	evals := runner.RunBenchmarkEvaluations(ctx, metrics, baseline, partial, pa.saveBaseline)
	canSave := pa.saveBaseline
	for _, result := range evals {
		if result.Status == ir.StatusFail || result.Status == ir.StatusError {
			canSave = false
			break
		}
	}
	if canSave {
		if err := runner.SaveBaseline(cwd, metrics, partial); err != nil {
			fmt.Fprintf(os.Stderr, "save baseline: %v\n", err)
			return 2
		} else if !pa.asJSON {
			fmt.Fprintln(os.Stderr, "Saved baseline to .nut/baseline.json")
		}
	}

	var statuses []ir.Status
	for _, m := range metrics {
		statuses = append(statuses, m.Status)
	}
	for _, e := range evals {
		statuses = append(statuses, e.Status)
	}

	prov := runner.BuildProvenance(cwd, ctx.Spec, "bench", pa.seed)
	report := ir.RunReport{
		RunID:       prov.RunID,
		Timestamp:   prov.Timestamp,
		Cwd:         cwd,
		SpecFiles:   ctx.Spec.Files,
		Overall:     ir.CombineStatuses(statuses),
		Provenance:  prov,
		Metrics:     metrics,
		Evaluations: evals,
		DurationMs:  float64(time.Since(start).Microseconds()) / 1000.0,
	}
	if !pa.noRecord {
		_ = runner.SaveRunRecord(cwd, report)
	}

	if pa.weave {
		if updated, err := runner.WeaveReport(cwd, report); err == nil && !pa.asJSON {
			fmt.Fprintf(os.Stderr, "Woven report into: %s\n", strings.Join(updated, ", "))
		}
	}

	return printReportWithFormat(os.Stdout, report, pa.format, pa.asJSON, pa.verbose)
}

func cmdGate(cwd string, ctx *runner.SpecContext, specFiles []string, gateName string, pa parsedArgs) int {
	report, err := runner.RunGate(cwd, ctx, ctx.Spec.Files, gateName, runner.GateOptions{
		MinGuarantee: pa.minGuarantee,
		Against:      pa.against,
		NoRatchet:    pa.noRatchet,
		RatchetBase:  pa.ratchetBase,
		Seed:         pa.seed,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}
	if !pa.noRecord {
		_ = runner.SaveRunRecord(cwd, report)
	}

	return printReportWithFormat(os.Stdout, report, pa.format, pa.asJSON, pa.verbose)
}
