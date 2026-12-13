package runner

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

type ValidationReport struct {
	Status             ir.Status           `json:"status"`
	Errors             []string            `json:"errors,omitempty"`
	Warnings           []string            `json:"warnings,omitempty"`
	UnverifiedHeadings []ir.HeadingSection `json:"unverified_headings,omitempty"`
	MissingExamples    []string            `json:"missing_examples,omitempty"`
}

type FrontierPoint struct {
	Timestamp string             `json:"timestamp"`
	Metrics   map[string]float64 `json:"metrics"`
}

func ValidateSpec(ctx *SpecContext) ValidationReport {
	rep := ValidationReport{Status: ir.StatusPass}

	for _, d := range ctx.Spec.Diagnostics {
		msg := fmt.Sprintf("%s:%d: %s", d.File, d.Line, d.Message)
		if d.Severity == "error" {
			rep.Errors = append(rep.Errors, msg)
		} else {
			rep.Warnings = append(rep.Warnings, msg)
		}
	}

	for _, dup := range ctx.DuplicateNames {
		rep.Errors = append(rep.Errors, fmt.Sprintf("Duplicate block name %q", dup))
	}

	usedDefines := make(map[string]bool)
	usedEngines := make(map[string]bool)
	hasExample := make(map[string]bool)
	definedMetrics := make(map[string]bool)

	for _, b := range ctx.Spec.Blocks {
		if b.Category == ir.CategoryMeasure {
			definedMetrics[b.Name] = true
			for _, raw := range b.Fields["metric"] {
				if name, _, ok := strings.Cut(raw, "="); ok && strings.TrimSpace(name) != "" {
					definedMetrics[strings.TrimSpace(name)] = true
				}
			}
		}
	}

	for _, b := range ctx.Spec.Blocks {
		if b.Category == ir.CategoryExample && b.ExampleTarget != "" {
			hasExample[b.ExampleTarget] = true
			if _, ok := ctx.BlocksByName[b.ExampleTarget]; !ok {
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s:%d: example %q references unknown rule %q", b.Location.File, b.Location.Line, b.Name, b.ExampleTarget))
			}
		}

		for _, w := range b.Fields["when"] {
			if err := ValidateWhenExpr(w); err != nil {
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s:%d: block %q: %v", b.Location.File, b.Location.Line, b.Name, err))
			}
		}

		for _, ref := range []string{b.Target, b.Extends, b.Field("size"), b.Field("gzip-size"), b.Field("lines"), b.Field("count"), b.Field("file")} {
			if ref != "" {
				if _, ok := ctx.Defines[ref]; ok {
					usedDefines[ref] = true
				}
			}
		}
		if d, ok := ctx.Defines[b.Name]; ok {
			for _, ref := range append(append(append([]string(nil), d.Union...), d.Intersect...), d.Subtract...) {
				usedDefines[ref] = true
			}
		}

		if b.Keyword == "invariant" || b.Keyword == "contract" || b.Keyword == "proof" || len(b.Fields["assert"]) > 0 {
			for defName := range ctx.Defines {
				if strings.Contains(b.Body, defName) {
					usedDefines[defName] = true
				}
			}
		}

		if modeStr := strings.TrimSpace(b.Field("mode")); modeStr != "" && b.Category == ir.CategoryVerify {
			if _, err := strconv.ParseUint(modeStr, 8, 32); err != nil {
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s:%d: block %q has invalid octal mode %q", b.Location.File, b.Location.Line, b.Name, modeStr))
			}
		}

		if b.Via != "" {
			eng := resolveVerifyEngine(ctx, b.Via)
			if eng == "" {
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s:%d: block %q references unknown engine %q", b.Location.File, b.Location.Line, b.Name, b.Via))
			} else if name, ok := strings.CutPrefix(eng, "custom:"); ok {
				usedEngines[name] = true
			}
		}

		for _, synRef := range splitCSV(b.Fields["import-syntax"]) {
			if _, ok := ctx.ImportSyntaxes[strings.ToLower(synRef)]; !ok {
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s:%d: block %q references unknown import-syntax %q", b.Location.File, b.Location.Line, b.Name, synRef))
			}
		}

		for _, dep := range dependencies(b) {
			target, ok := ctx.BlocksByName[dep]
			if !ok || (isVerification(b) && !isVerification(target)) {
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s:%d: block %q depends on unknown or invalid block %q", b.Location.File, b.Location.Line, b.Name, dep))
			}
		}

		if b.Category == ir.CategoryOperate && b.Keyword == "exception" {
			if expStr := strings.TrimSpace(b.Field("expires")); expStr != "" {
				if _, err := time.Parse("2006-01-02", expStr); err != nil {
					rep.Errors = append(rep.Errors, fmt.Sprintf("%s:%d: exception %q has invalid expires date %q (expected YYYY-MM-DD)", b.Location.File, b.Location.Line, b.Name, expStr))
				}
			}
			if ruleRef := strings.TrimSpace(b.Field("rule")); ruleRef != "" && ruleRef != "*" {
				if _, ok := ctx.BlocksByName[ruleRef]; !ok {
					rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s:%d: exception %q references unknown rule %q", b.Location.File, b.Location.Line, b.Name, ruleRef))
				}
			}
		}

		if b.Category == ir.CategoryOperate && b.Keyword == "workflow" {
			steps := append(splitCSV(b.Fields["steps"]), b.Lines...)
			for _, step := range steps {
				step = strings.TrimSpace(step)
				if step == "" {
					continue
				}
				if _, ok := ctx.BlocksByName[step]; !ok {
					rep.Errors = append(rep.Errors, fmt.Sprintf("%s:%d: workflow %q references unknown step %q", b.Location.File, b.Location.Line, b.Name, step))
				}
			}
		}

		if b.Category == ir.CategoryOperate && b.Keyword == "gate" {
			for _, r := range gateRequirements(b) {
				if err := validateGateRequirement(ctx, b.Name, r); err != nil {
					rep.Errors = append(rep.Errors, fmt.Sprintf("%s:%d: %v", b.Location.File, b.Location.Line, err))
				}
			}
			if mg := strings.ToLower(strings.TrimSpace(b.Field("min-guarantee"))); mg != "" {
				if _, ok := ir.GuaranteeRank[ir.GuaranteeLevel(mg)]; !ok {
					rep.Errors = append(rep.Errors, fmt.Sprintf("%s:%d: gate %q has unknown min-guarantee %q", b.Location.File, b.Location.Line, b.Name, mg))
				}
			}
		}

		if b.Category == ir.CategoryEvaluate {
			for _, line := range b.Lines {
				if mName := evaluationMetricName(line); mName != "" && !definedMetrics[mName] {
					rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s:%d: evaluate %q references undefined metric %q", b.Location.File, b.Location.Line, b.Name, mName))
				}
			}
		}

		if b.Category == ir.CategoryVerify && (b.Keyword == "rule" || b.Keyword == "forbid") {
			if !hasExample[b.Name] {
				rep.MissingExamples = append(rep.MissingExamples, b.Name)
			}
		}
	}

	var finalMissing []string
	for _, name := range rep.MissingExamples {
		if !hasExample[name] {
			finalMissing = append(finalMissing, name)
		}
	}
	rep.MissingExamples = finalMissing

	for name := range ctx.Defines {
		if !usedDefines[name] {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("Unused define %q", name))
		}
	}
	for name := range ctx.Engines {
		if !usedEngines[name] {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("Unused custom engine %q", name))
		}
	}

	for _, h := range ctx.Spec.Headings {
		if h.HasProse && h.BlockCount == 0 {
			rep.UnverifiedHeadings = append(rep.UnverifiedHeadings, h)
		}
	}

	if len(rep.Errors) > 0 {
		rep.Status = ir.StatusFail
	}
	return rep
}

func ComputeParetoFrontier(cwd string, ctx *SpecContext) ([]FrontierPoint, map[string]string, error) {
	dirs := make(map[string]string)
	for _, b := range ctx.Spec.Blocks {
		if b.Category != ir.CategoryEvaluate {
			continue
		}
		for _, line := range b.Lines {
			if m := reObjective.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
				dirs[m[2]] = strings.ToLower(m[1])
			}
		}
	}
	if len(dirs) == 0 {
		return nil, dirs, fmt.Errorf("no objective directives (`minimize`/`maximize`) found in spec")
	}

	f, err := os.Open(filepath.Join(cwd, ".nut", "history.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, dirs, nil
		}
		return nil, dirs, err
	}
	defer f.Close()

	var points []FrontierPoint
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		var row struct {
			Timestamp string            `json:"timestamp"`
			Metrics   []ir.MetricSample `json:"metrics"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			continue
		}
		mMap := make(map[string]float64)
		for _, m := range row.Metrics {
			if m.Status == ir.StatusPass {
				if _, tracked := dirs[m.Name]; tracked {
					mMap[m.Name] = m.Value
				}
			}
		}
		if len(mMap) == len(dirs) {
			points = append(points, FrontierPoint{Timestamp: row.Timestamp, Metrics: mMap})
		}
	}

	dominates := func(a, b FrontierPoint) bool {
		betterInOne := false
		for metric, dir := range dirs {
			va, vb := a.Metrics[metric], b.Metrics[metric]
			if dir == "minimize" {
				if va > vb {
					return false
				}
				if va < vb {
					betterInOne = true
				}
			} else {
				if va < vb {
					return false
				}
				if va > vb {
					betterInOne = true
				}
			}
		}
		return betterInOne
	}

	var frontier []FrontierPoint
	for i, p := range points {
		dominated := false
		for j, other := range points {
			if i != j && dominates(other, p) {
				dominated = true
				break
			}
		}
		if !dominated {
			frontier = append(frontier, p)
		}
	}
	return frontier, dirs, nil
}
