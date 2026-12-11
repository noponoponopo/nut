package runner

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/noponoponopo/nut/internal/ir"
)

var (
	reBudgetConst    = regexp.MustCompile(`^([a-zA-Z0-9_.-]+)\s*(<=|>=|<|>|==)\s*([\d.]+)\s*([a-zA-Zµ%]*)$`)
	reBudgetBaseline = regexp.MustCompile(`^([a-zA-Z0-9_.-]+)\s*(<=|>=|<|>)\s*baseline\s*(?:([*+-])\s*([\d.]+)\s*([a-zA-Zµ%]*))?$`)
	reObjective      = regexp.MustCompile(`^(minimize|maximize)\s+([a-zA-Z0-9_.-]+)(?:\s*\*\s*([\d.]+))?$`)
)

func ParseBudgetConstraints(block ir.RawBlock) map[string]ir.BudgetConstraint {
	out := make(map[string]ir.BudgetConstraint)
	for _, line := range block.Lines {
		if m := reBudgetConst.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			val, err := parseBudgetDecimal(m[3])
			if err != nil {
				continue
			}
			key := fmt.Sprintf("%s:%s", m[1], m[2])
			rounded, _ := val.Float64()
			addBudgetConstraint(out, key, ir.BudgetConstraint{Op: m[2], Value: rounded, Unit: m[4], ExactValue: val.RatString()})
		}
	}
	return out
}

func ParseRelativeBudgetConstraints(block ir.RawBlock) map[string]ir.RelativeBudgetConstraint {
	out := make(map[string]ir.RelativeBudgetConstraint)
	for _, line := range block.Lines {
		if m := reBudgetBaseline.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			factor, err := parseRelativeBudgetFactor(m[3], m[4], m[5])
			if err != nil {
				continue
			}
			key := fmt.Sprintf("%s:%s", m[1], m[2])
			factorValue, _ := factor.Float64()
			constraint := ir.RelativeBudgetConstraint{Op: m[2], Arith: m[3], Factor: factorValue, Unit: m[5], ExactFactor: factor.RatString()}
			if m[3] == "*" {
				constraint.Unit = ""
			}
			addBudgetConstraint(out, key, constraint)
		}
	}
	return out
}

func RunEvaluations(ctx *SpecContext, metrics []ir.MetricSample, baseline *BaselineStore) []ir.EvaluationResult {
	return RunBenchmarkEvaluations(ctx, metrics, baseline, false, false)
}

func RunBenchmarkEvaluations(ctx *SpecContext, metrics []ir.MetricSample, baseline *BaselineStore, partial, initialBaseline bool) []ir.EvaluationResult {
	metricMap := make(map[string]ir.MetricSample, len(metrics))
	duplicates := make(map[string]bool)
	for _, m := range metrics {
		if _, exists := metricMap[m.Name]; exists {
			duplicates[m.Name] = true
		}
		metricMap[m.Name] = m
	}

	var results []ir.EvaluationResult
	for _, b := range ctx.Spec.Blocks {
		if b.Category != ir.CategoryEvaluate {
			continue
		}
		if partial {
			b.Lines = selectEvaluationLines(b.Lines, metricMap)
			if len(b.Lines) == 0 {
				continue
			}
		}
		results = append(results, evalBlock(b, metricMap, duplicates, baseline, initialBaseline))
	}
	return results
}

func compareVal(actual float64, op string, threshold float64) bool {
	switch op {
	case "<=":
		return actual <= threshold
	case "<":
		return actual < threshold
	case ">=":
		return actual >= threshold
	case ">":
		return actual > threshold
	case "==":
		return actual == threshold
	default:
		return false
	}
}

func addBudgetConstraint[T any](out map[string]T, key string, constraint T) {
	name := key
	for i := 2; ; i++ {
		if _, exists := out[name]; !exists {
			out[name] = constraint
			return
		}
		name = fmt.Sprintf("%s#%d", key, i)
	}
}

func parseRelativeBudgetFactor(arith, value, unit string) (*big.Rat, error) {
	if arith == "*" && unit != "" && unit != "%" {
		return nil, fmt.Errorf("invalid baseline multiplier unit %q", unit)
	}
	if value == "" {
		return big.NewRat(1, 1), nil
	}
	if arith == "*" && unit == "%" {
		value += "e-2"
	}
	return parseBudgetDecimal(value)
}

func parseBudgetDecimal(value string) (*big.Rat, error) {
	if _, err := parseMetricNumber(value); err != nil {
		return nil, err
	}
	number, ok := new(big.Rat).SetString(value)
	if !ok {
		return nil, fmt.Errorf("invalid budget number %q", value)
	}
	return number, nil
}

func decimalValue(value float64) *big.Rat {
	result, _ := new(big.Rat).SetString(strconv.FormatFloat(value, 'g', -1, 64))
	return result
}

func evaluationMetricName(line string) string {
	line = strings.TrimSpace(line)
	if m := reObjective.FindStringSubmatch(line); m != nil {
		return m[2]
	}
	if m := reBudgetBaseline.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	if m := reBudgetConst.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	return ""
}

func selectEvaluationLines(lines []string, metrics map[string]ir.MetricSample) []string {
	objectivesComplete := true
	for _, line := range lines {
		if m := reObjective.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			if _, ok := metrics[m[2]]; !ok {
				objectivesComplete = false
				break
			}
		}
	}
	var selected []string
	for _, line := range lines {
		if !objectivesComplete && reObjective.MatchString(strings.TrimSpace(line)) {
			continue
		}
		name := evaluationMetricName(line)
		if _, ok := metrics[name]; ok || name == "" {
			selected = append(selected, line)
		}
	}
	return selected
}

func unitMismatchItem(expr, actualUnit, otherUnit string) ir.EvaluationItem {
	return ir.EvaluationItem{
		Expression: expr,
		Status:     ir.StatusError,
		Message:    fmt.Sprintf("Incompatible units: metric is %q but expression uses %q", actualUnit, otherUnit),
	}
}

func evalBlock(b ir.RawBlock, metrics map[string]ir.MetricSample, duplicates map[string]bool, baseline *BaselineStore, initialBaseline bool) ir.EvaluationResult {
	var items []ir.EvaluationItem
	var statuses []ir.Status

	strictEnv := b.HasFlag("strict-env")
	currentEnv := ComputeEnvFingerprint()
	envMismatch := strictEnv && baseline != nil && baseline.EnvFingerprint != "" && baseline.EnvFingerprint != currentEnv

	betterCount := 0
	worseCount := 0
	objCount := 0
	weightedScore := 0.0
	lexVerdict := 0

	mode := strings.ToLower(strings.TrimSpace(b.Field("mode")))
	enforceObj := b.HasFlag("enforce") || mode == "strict"

	for _, rawLine := range b.Lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if name := evaluationMetricName(line); duplicates[name] {
			items = append(items, ir.EvaluationItem{Expression: line, Status: ir.StatusError, Message: fmt.Sprintf("Multiple measurements produced metric %q", name)})
			statuses = append(statuses, ir.StatusError)
			continue
		}

		if m := reObjective.FindStringSubmatch(line); m != nil {
			dir := strings.ToLower(m[1])
			name := m[2]
			weight := 1.0
			if m[3] != "" {
				w, err := parseMetricNumber(m[3])
				if err != nil {
					items = append(items, ir.EvaluationItem{Expression: line, Status: ir.StatusError, Message: err.Error()})
					statuses = append(statuses, ir.StatusError)
					continue
				}
				weight = w
			}
			objCount++
			sample, ok := metrics[name]
			if !ok || sample.Status != ir.StatusPass {
				items = append(items, ir.EvaluationItem{
					Expression: line,
					Status:     ir.StatusInconclusive,
					Message:    fmt.Sprintf("Metric %q not available for objective evaluation", name),
				})
				statuses = append(statuses, ir.StatusInconclusive)
				continue
			}
			if envMismatch {
				items = append(items, ir.EvaluationItem{
					Expression: line,
					Status:     ir.StatusIncomparable,
					Actual:     sample.Value,
					Unit:       sample.Unit,
					Message:    fmt.Sprintf("Environment mismatch (baseline=%s vs current=%s)", baseline.EnvFingerprint, currentEnv),
				})
				statuses = append(statuses, ir.StatusIncomparable)
				continue
			}
			if baseline == nil {
				items = append(items, ir.EvaluationItem{
					Expression: line,
					Status:     ir.StatusPass,
					Actual:     sample.Value,
					Unit:       sample.Unit,
					Message:    fmt.Sprintf("%s = %.2f%s (no baseline yet)", name, sample.Value, sample.Unit),
				})
				statuses = append(statuses, ir.StatusPass)
				continue
			}
			baseItem, hasBase := baseline.Metrics[name]
			if !hasBase {
				items = append(items, ir.EvaluationItem{
					Expression: line,
					Status:     ir.StatusPass,
					Actual:     sample.Value,
					Unit:       sample.Unit,
					Message:    fmt.Sprintf("%s = %.2f%s (not in baseline)", name, sample.Value, sample.Unit),
				})
				statuses = append(statuses, ir.StatusPass)
				continue
			}
			actVal, baseVal, normUnit, unitOK := NormalizeMetricPair(sample.Value, sample.Unit, baseItem.Value, baseItem.Unit)
			if !unitOK {
				items = append(items, unitMismatchItem(line, sample.Unit, baseItem.Unit))
				statuses = append(statuses, ir.StatusError)
				continue
			}
			delta := actVal - baseVal
			if mode == "weighted" && baseVal == 0 && delta != 0 {
				items = append(items, ir.EvaluationItem{
					Expression: line,
					Status:     ir.StatusIncomparable,
					Actual:     actVal,
					Baseline:   baseVal,
					Unit:       normUnit,
					Message:    fmt.Sprintf("Relative change for %q is undefined with a zero baseline", name),
				})
				statuses = append(statuses, ir.StatusIncomparable)
				continue
			}
			isBetter := (dir == "minimize" && delta < 0) || (dir == "maximize" && delta > 0)
			isWorse := (dir == "minimize" && delta > 0) || (dir == "maximize" && delta < 0)
			if baseVal != 0 {
				relChange := delta / math.Abs(baseVal)
				if dir == "minimize" {
					weightedScore += -relChange * weight
				} else {
					weightedScore += relChange * weight
				}
			}
			if lexVerdict == 0 {
				if isBetter {
					lexVerdict = 1
				} else if isWorse {
					lexVerdict = -1
				}
			}
			tag := "unchanged"
			if isBetter {
				betterCount++
				tag = "improved"
			} else if isWorse {
				worseCount++
				tag = "regressed"
			}
			items = append(items, ir.EvaluationItem{
				Expression: line,
				Status:     ir.StatusPass,
				Actual:     actVal,
				Baseline:   baseVal,
				Unit:       normUnit,
				Message:    fmt.Sprintf("%s = %.2f%s vs baseline %.2f%s (%s)", name, actVal, normUnit, baseVal, normUnit, tag),
			})
			statuses = append(statuses, ir.StatusPass)
			continue
		}

		if m := reBudgetBaseline.FindStringSubmatch(line); m != nil {
			name, op, arith, factorStr, fUnit := m[1], m[2], m[3], m[4], m[5]
			f, err := parseRelativeBudgetFactor(arith, factorStr, fUnit)
			if err != nil {
				items = append(items, ir.EvaluationItem{Expression: line, Status: ir.StatusError, Message: err.Error()})
				statuses = append(statuses, ir.StatusError)
				continue
			}
			sample, ok := metrics[name]
			if !ok || sample.Status != ir.StatusPass {
				items = append(items, ir.EvaluationItem{
					Expression: line,
					Status:     ir.StatusInconclusive,
					Message:    fmt.Sprintf("Metric %q not measured", name),
				})
				statuses = append(statuses, ir.StatusInconclusive)
				continue
			}
			if envMismatch {
				items = append(items, ir.EvaluationItem{
					Expression: line,
					Status:     ir.StatusIncomparable,
					Actual:     sample.Value,
					Unit:       sample.Unit,
					Message:    fmt.Sprintf("Environment mismatch (baseline=%s vs current=%s)", baseline.EnvFingerprint, currentEnv),
				})
				statuses = append(statuses, ir.StatusIncomparable)
				continue
			}
			if baseline == nil {
				status := ir.StatusInconclusive
				message := "No baseline recorded yet (run `nut bench --save-baseline`)"
				if initialBaseline {
					status = ir.StatusSkipped
					message = "No prior baseline; comparison skipped for initial save"
				}
				items = append(items, ir.EvaluationItem{Expression: line, Status: status, Actual: sample.Value, Unit: sample.Unit, Message: message})
				statuses = append(statuses, status)
				continue
			}
			baseItem, hasBase := baseline.Metrics[name]
			if !hasBase {
				status := ir.StatusInconclusive
				message := fmt.Sprintf("Metric %q missing from baseline", name)
				if initialBaseline {
					status = ir.StatusSkipped
					message = fmt.Sprintf("Metric %q not yet in baseline; skipped for save", name)
				}
				items = append(items, ir.EvaluationItem{
					Expression: line,
					Status:     status,
					Actual:     sample.Value,
					Unit:       sample.Unit,
					Message:    message,
				})
				statuses = append(statuses, status)
				continue
			}
			actVal, normUnit := sample.Value, sample.Unit
			if normUnit == "" {
				normUnit = baseItem.Unit
			}
			base := decimalValue(baseItem.Value)
			if base == nil || !isFinite(actVal) {
				items = append(items, ir.EvaluationItem{Expression: line, Status: ir.StatusError, Message: "Budget inputs are not finite"})
				statuses = append(statuses, ir.StatusError)
				continue
			}
			if !convertDecimalUnit(base, baseItem.Unit, normUnit) {
				items = append(items, unitMismatchItem(line, normUnit, baseItem.Unit))
				statuses = append(statuses, ir.StatusError)
				continue
			}
			exactThreshold := new(big.Rat).Set(base)
			if arith == "+" || arith == "-" {
				if fUnit == "%" && normUnit != "%" {
					f.Mul(f, base).Quo(f, big.NewRat(100, 1))
				} else if !convertDecimalUnit(f, fUnit, normUnit) {
					items = append(items, unitMismatchItem(line, normUnit, fUnit))
					statuses = append(statuses, ir.StatusError)
					continue
				}
			}
			switch arith {
			case "*":
				exactThreshold.Mul(base, f)
			case "+":
				exactThreshold.Add(base, f)
			case "-":
				exactThreshold.Sub(base, f)
			}
			baseVal, _ := base.Float64()
			threshold, _ := exactThreshold.Float64()
			if !isFinite(threshold) || !isFinite(baseVal) {
				items = append(items, ir.EvaluationItem{Expression: line, Status: ir.StatusError, Message: "Budget threshold or converted baseline is not finite"})
				statuses = append(statuses, ir.StatusError)
				continue
			}
			okCmp := compareVal(actVal, op, threshold)
			st := ir.StatusPass
			if !okCmp {
				st = ir.StatusFail
			}
			items = append(items, ir.EvaluationItem{
				Expression: line,
				Status:     st,
				Actual:     actVal,
				Threshold:  threshold,
				Baseline:   baseVal,
				Unit:       normUnit,
				Message:    fmt.Sprintf("%s = %.2f%s (limit %s %.2f%s, baseline %.2f%s)", name, actVal, normUnit, op, threshold, normUnit, baseVal, normUnit),
			})
			statuses = append(statuses, st)
			continue
		}

		if m := reBudgetConst.FindStringSubmatch(line); m != nil {
			name, op, valStr, unit := m[1], m[2], m[3], m[4]
			threshold, err := parseBudgetDecimal(valStr)
			if err != nil {
				items = append(items, ir.EvaluationItem{Expression: line, Status: ir.StatusError, Message: err.Error()})
				statuses = append(statuses, ir.StatusError)
				continue
			}
			sample, ok := metrics[name]
			if !ok || sample.Status != ir.StatusPass {
				items = append(items, ir.EvaluationItem{
					Expression: line,
					Status:     ir.StatusInconclusive,
					Message:    fmt.Sprintf("Metric %q not measured", name),
				})
				statuses = append(statuses, ir.StatusInconclusive)
				continue
			}
			actVal, normUnit := sample.Value, sample.Unit
			if normUnit == "" {
				normUnit = unit
			}
			if !convertDecimalUnit(threshold, unit, normUnit) {
				items = append(items, unitMismatchItem(line, normUnit, unit))
				statuses = append(statuses, ir.StatusError)
				continue
			}
			threshVal, _ := threshold.Float64()
			if !isFinite(threshVal) || !isFinite(actVal) {
				items = append(items, ir.EvaluationItem{Expression: line, Status: ir.StatusError, Message: "Budget threshold or measurement is not finite"})
				statuses = append(statuses, ir.StatusError)
				continue
			}
			okCmp := compareVal(actVal, op, threshVal)
			st := ir.StatusPass
			if !okCmp {
				st = ir.StatusFail
			}
			items = append(items, ir.EvaluationItem{
				Expression: line,
				Status:     st,
				Actual:     actVal,
				Threshold:  threshVal,
				Unit:       normUnit,
				Message:    fmt.Sprintf("%s = %.2f%s (budget %s %.2f%s)", name, actVal, normUnit, op, threshVal, normUnit),
			})
			statuses = append(statuses, st)
			continue
		}

		items = append(items, ir.EvaluationItem{
			Expression: line,
			Status:     ir.StatusError,
			Message:    fmt.Sprintf("Unrecognized evaluation expression: %q", line),
		})
		statuses = append(statuses, ir.StatusError)
	}

	overall := ir.CombineStatuses(statuses)
	summary := fmt.Sprintf("Evaluated %d constraint(s): %s", len(items), overall)

	if objCount > 0 && baseline != nil && !envMismatch {
		switch mode {
		case "weighted":
			if overall != ir.StatusPass {
				break
			}
			summary = fmt.Sprintf("Weighted objective (%d): score %+.4f vs baseline", objCount, weightedScore)
			if enforceObj && weightedScore < 0 {
				statuses = append(statuses, ir.StatusFail)
			}
		case "lex":
			tag := "equal"
			if lexVerdict > 0 {
				tag = "lex-improved"
			} else if lexVerdict < 0 {
				tag = "lex-regressed"
				if enforceObj {
					statuses = append(statuses, ir.StatusFail)
				}
			}
			summary = fmt.Sprintf("Lexicographic objective (%d): %s", objCount, tag)
		default:
			pareto := "equal"
			switch {
			case betterCount > 0 && worseCount == 0:
				pareto = "pareto-improved"
			case worseCount > 0 && betterCount == 0:
				pareto = "pareto-dominated"
				if enforceObj {
					statuses = append(statuses, ir.StatusFail)
				}
			case betterCount > 0 && worseCount > 0:
				pareto = "pareto-tradeoff"
			}
			summary = fmt.Sprintf("Objectives (%d): %s (+%d / -%d vs baseline)", objCount, pareto, betterCount, worseCount)
		}
	}

	return ir.EvaluationResult{
		Name:     b.Name,
		Status:   ir.CombineStatuses(statuses),
		Summary:  summary,
		Details:  items,
		Location: b.Location,
	}
}
