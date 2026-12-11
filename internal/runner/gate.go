package runner

import (
	"fmt"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

type GateOptions struct {
	MinGuarantee string
	Against      string
	NoRatchet    bool
	RatchetBase  string
	Seed         string
}

func RunGate(cwd string, ctx *SpecContext, specFiles []string, gateName string, opts GateOptions) (ir.RunReport, error) {
	start := time.Now()
	var gateBlock *ir.RawBlock
	for i := range ctx.Spec.Blocks {
		b := &ctx.Spec.Blocks[i]
		if b.Category == ir.CategoryOperate && b.Keyword == "gate" && (gateName == "" || b.Name == gateName) {
			gateBlock = b
			break
		}
	}
	if gateBlock == nil {
		return ir.RunReport{}, fmt.Errorf("no gate block found matching %q", gateName)
	}

	reqs := gateRequirements(*gateBlock)
	reqSet := make(map[string]bool, len(reqs))
	verifySet := make(map[string]bool, len(reqs))
	var checks []ir.CheckResult
	for _, n := range reqs {
		if err := validateGateRequirement(ctx, gateBlock.Name, n); err != nil {
			checks = append(checks, ir.CheckResult{
				Name:      n,
				Category:  ir.CategoryOperate,
				Status:    ir.StatusError,
				Guarantee: ir.GuaranteeContract,
				Summary:   err.Error(),
				Location:  gateBlock.Location,
				Evidence:  ir.Evidence{Engine: "builtin:gate"},
			})
			continue
		}
		reqSet[n] = true
		if isVerification(ctx.BlocksByName[n]) {
			verifySet[n] = true
		}
	}

	minG := gateBlock.Field("min-guarantee")
	if opts.MinGuarantee != "" {
		minG = opts.MinGuarantee
	}
	if len(verifySet) > 0 || len(reqs) == 0 {
		checks = append(checks, RunVerifications(ctx, verifySet)...)
	} else if len(reqSet) > 0 {
		checks = append(checks, CheckExpiredExceptions(ctx, start)...)
	}
	checks = EnforceMinGuarantee(checks, minG, gateBlock.Location, gateBlock.Name)
	selfTests := RunSelfTests(ctx)

	needBench := false
	metricNames := make(map[string]bool)
	for name := range reqSet {
		b := ctx.BlocksByName[name]
		switch b.Category {
		case ir.CategoryMeasure:
			needBench = true
		case ir.CategoryEvaluate:
			needBench = true
			for _, line := range b.Lines {
				if name := evaluationMetricName(line); name != "" {
					metricNames[name] = true
				}
			}
		}
	}
	var metrics []ir.MetricSample
	var evals []ir.EvaluationResult
	var statuses []ir.Status
	if needBench {
		baseline, err := LoadComparisonBaseline(cwd, opts.Against)
		if err != nil {
			return ir.RunReport{}, fmt.Errorf("load baseline: %w", err)
		}
		env := mergeGlobalEnv(ctx)
		for _, b := range ctx.Spec.Blocks {
			if b.Category != ir.CategoryMeasure || (!reqSet[b.Name] && !producesRequiredMetric(b, metricNames)) {
				continue
			}
			samples := runMeasureBlock(ctx, b, env)
			metrics = append(metrics, samples...)
			if reqSet[b.Name] {
				for _, sample := range samples {
					statuses = append(statuses, sample.Status)
				}
			}
		}
		for _, e := range RunEvaluations(ctx, metrics, baseline) {
			if len(reqSet) == 0 || reqSet[e.Name] {
				evals = append(evals, e)
			}
		}
	}

	var ratchet []ir.CheckResult
	if !opts.NoRatchet {
		ratchet = CheckRatchetWithBase(cwd, ctx, opts.RatchetBase)
	}

	for _, c := range checks {
		statuses = append(statuses, c.Status)
	}
	for _, s := range selfTests {
		statuses = append(statuses, s.Status)
	}
	for _, e := range evals {
		statuses = append(statuses, e.Status)
	}
	for _, r := range ratchet {
		statuses = append(statuses, r.Status)
	}
	if len(ctx.Spec.Diagnostics) > 0 {
		statuses = append(statuses, ir.StatusError)
	}

	prov := BuildProvenance(cwd, ctx.Spec, "gate "+gateBlock.Name, opts.Seed)
	return ir.RunReport{
		RunID:       prov.RunID,
		Timestamp:   prov.Timestamp,
		Cwd:         cwd,
		SpecFiles:   specFiles,
		Overall:     ir.CombineStatuses(statuses),
		Provenance:  prov,
		Checks:      checks,
		SelfTests:   selfTests,
		Metrics:     metrics,
		Evaluations: evals,
		Ratchet:     ratchet,
		DurationMs:  float64(time.Since(start).Microseconds()) / 1000.0,
	}, nil
}

func EnforceMinGuarantee(checks []ir.CheckResult, minLevel string, loc ir.SourceLocation, scope string) []ir.CheckResult {
	minG := ir.GuaranteeLevel(strings.ToLower(strings.TrimSpace(minLevel)))
	if minG == "" {
		return checks
	}
	minRank, ok := ir.GuaranteeRank[minG]
	if !ok {
		return append(checks, ir.CheckResult{
			Name:      scope + ":min-guarantee",
			Category:  ir.CategoryOperate,
			Status:    ir.StatusError,
			Guarantee: ir.GuaranteeContract,
			Summary:   fmt.Sprintf("Unknown min-guarantee level %q (use formal|type|static|contract|property|test|e2e|runtime|custom)", minG),
			Location:  loc,
			Evidence:  ir.Evidence{Engine: "builtin:guarantee"},
		})
	}
	for i := range checks {
		if checks[i].Status == ir.StatusPass && ir.GuaranteeRank[checks[i].Guarantee] < minRank {
			checks[i].Status = ir.StatusFail
			checks[i].Summary = fmt.Sprintf("Guarantee %q is below required min-guarantee %q (%s)", checks[i].Guarantee, minG, checks[i].Summary)
		}
	}
	return checks
}

func gateRequirements(gate ir.RawBlock) []string {
	return append(splitCSV(gate.Fields["require"]), splitCSV(gate.Lines)...)
}

func validateGateRequirement(ctx *SpecContext, gate, name string) error {
	b, ok := ctx.BlocksByName[name]
	if !ok {
		return fmt.Errorf("gate %q requires unknown block %q", gate, name)
	}
	switch b.Category {
	case ir.CategoryVerify, ir.CategoryEnforce, ir.CategoryMeasure, ir.CategoryEvaluate:
		return nil
	default:
		return fmt.Errorf("gate %q cannot require %s block %q", gate, b.Category, name)
	}
}

func producesRequiredMetric(b ir.RawBlock, names map[string]bool) bool {
	if names[b.Name] {
		return true
	}
	for _, def := range b.Fields["metric"] {
		name, _, _ := strings.Cut(def, "=")
		if names[strings.TrimSpace(name)] {
			return true
		}
	}
	return false
}
