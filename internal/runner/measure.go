package runner

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/engine"
	"github.com/noponoponopo/nut/internal/ir"
)

type metricSpec struct {
	name     string
	jsonPath string
	re       *regexp.Regexp
	unit     string
}

func RunMeasures(ctx *SpecContext, onlyNames map[string]bool) []ir.MetricSample {
	for _, name := range slices.Sorted(maps.Keys(onlyNames)) {
		if b, ok := ctx.BlocksByName[name]; !ok || b.Category != ir.CategoryMeasure {
			return []ir.MetricSample{{Name: name, Status: ir.StatusError, Error: fmt.Sprintf("unknown measurement block %q", name)}}
		}
	}
	var results []ir.MetricSample
	globalEnv := mergeGlobalEnv(ctx)

	for _, b := range ctx.Spec.Blocks {
		if b.Category != ir.CategoryMeasure {
			continue
		}
		if len(onlyNames) > 0 && !onlyNames[b.Name] {
			continue
		}
		results = append(results, runMeasureBlock(ctx, b, globalEnv)...)
	}
	return results
}

func parseIntDefault(raw string, def int) int {
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 0 {
		return def
	}
	return n
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func extractJSONNumber(raw, path string) (float64, error) {
	var data any
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return 0, fmt.Errorf("failed to parse JSON output (%v); output snippet: %q", err, clipSnippet(raw, 160))
	}
	cur := data
	for _, seg := range strings.Split(path, ".") {
		switch node := cur.(type) {
		case map[string]any:
			val, ok := node[seg]
			if !ok {
				return 0, fmt.Errorf("json key %q not found in path %q", seg, path)
			}
			cur = val
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return 0, fmt.Errorf("json array index %q out of bounds in path %q", seg, path)
			}
			cur = node[idx]
		default:
			return 0, fmt.Errorf("json path %q not found", path)
		}
	}
	switch v := cur.(type) {
	case float64:
		return v, nil
	case string:
		return parseMetricNumber(v)
	default:
		return 0, fmt.Errorf("json path %q is not a number", path)
	}
}

func clipSnippet(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

func parseMetricNumber(raw string) (float64, error) {
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || !isFinite(v) {
		return 0, fmt.Errorf("expected a finite number, got %q", raw)
	}
	return v, nil
}

func checkRewardHackingGuards(ctx *SpecContext, b ir.RawBlock) error {

	if reqs := splitCSV(b.Fields["require-pass"]); len(reqs) > 0 {
		only := make(map[string]bool, len(reqs))
		for _, r := range reqs {
			only[r] = true
		}
		checks := RunVerifications(ctx, only)
		for _, c := range checks {
			if c.Status != ir.StatusPass && c.Status != ir.StatusWarn {
				return fmt.Errorf("require-pass check %q did not pass (%s)", c.Name, c.Status)
			}
		}
	}

	if ref := strings.TrimSpace(b.Field("trusted-ref")); ref != "" {
		cmd := exec.Command("git", "diff", "--quiet", ref, "--", b.Location.File)
		cmd.Dir = ctx.Cwd
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("trusted-ref violation: %s differs from %s", b.Location.File, ref)
		}
	}
	return nil
}

func runMeasureBlock(ctx *SpecContext, b ir.RawBlock, globalEnv map[string]string) []ir.MetricSample {
	start := time.Now()
	envFP := ComputeEnvFingerprint()

	if ok, reason, whenErr := EvaluateWhen(ctx.Cwd, b.Fields["when"]); whenErr != nil {
		return []ir.MetricSample{{
			Name: b.Name, Status: ir.StatusError, Engine: "builtin:when",
			Location: b.Location, Error: whenErr.Error(), EnvFingerprint: envFP,
		}}
	} else if !ok {
		return []ir.MetricSample{{
			Name: b.Name, Status: ir.StatusSkipped, Engine: "builtin:when",
			Location: b.Location, Error: reason, EnvFingerprint: envFP,
		}}
	}

	if err := checkRewardHackingGuards(ctx, b); err != nil {
		return []ir.MetricSample{{
			Name: b.Name, Status: ir.StatusFail, Engine: "builtin:guard",
			DurationMs: float64(time.Since(start).Microseconds()) / 1000.0,
			Location:   b.Location, Error: err.Error(), EnvFingerprint: envFP,
		}}
	}

	if countTarget := b.Field("count"); countTarget != "" {
		files, err := ctx.ResolveTargetFiles(countTarget)
		if err != nil {
			return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:count", Location: b.Location, Error: err.Error()}}
		}
		return []ir.MetricSample{{Name: b.Name, Value: float64(len(files)), Unit: "files", Status: ir.StatusPass, Engine: "builtin:count", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0, Location: b.Location, EnvFingerprint: envFP}}
	}

	if linesTarget := b.Field("lines"); linesTarget != "" {
		files, err := ctx.ResolveTargetFiles(linesTarget)
		if err != nil {
			return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:lines", Location: b.Location, Error: err.Error()}}
		}
		if len(files) == 0 && !b.HasFlag("allow-empty") {
			return []ir.MetricSample{{Name: b.Name, Status: ir.StatusInconclusive, Engine: "builtin:lines", Location: b.Location, Error: fmt.Sprintf("No files matched lines target %q", linesTarget)}}
		}
		totalLines := 0
		for _, rel := range files {
			data, err := os.ReadFile(filepath.Join(ctx.Cwd, rel))
			if err != nil {
				return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:lines", Location: b.Location, Error: err.Error()}}
			}
			totalLines += bytes.Count(data, []byte{'\n'})
			if len(data) > 0 && data[len(data)-1] != '\n' {
				totalLines++
			}
		}
		return []ir.MetricSample{{Name: b.Name, Value: float64(totalLines), Unit: "lines", Status: ir.StatusPass, Engine: "builtin:lines", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0, Location: b.Location, EnvFingerprint: envFP}}
	}

	if gzTarget := b.Field("gzip-size"); gzTarget != "" {
		files, err := ctx.ResolveTargetFiles(gzTarget)
		if err != nil {
			return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:gzip-size", Location: b.Location, Error: err.Error()}}
		}
		if len(files) == 0 && !b.HasFlag("allow-empty") {
			return []ir.MetricSample{{Name: b.Name, Status: ir.StatusInconclusive, Engine: "builtin:gzip-size", Location: b.Location, Error: fmt.Sprintf("No files matched gzip-size target %q", gzTarget)}}
		}
		var totalGz int64
		for _, rel := range files {
			data, rerr := os.ReadFile(filepath.Join(ctx.Cwd, rel))
			if rerr != nil {
				return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:gzip-size", Location: b.Location, Error: rerr.Error()}}
			}
			var buf bytes.Buffer
			gw := gzip.NewWriter(&buf)
			_, _ = gw.Write(data)
			_ = gw.Close()
			totalGz += int64(buf.Len())
		}
		return []ir.MetricSample{sizeMetric(b, totalGz, "KB", "builtin:gzip-size", envFP, start)}
	}

	if sizeTarget := b.Field("size"); sizeTarget != "" {
		files, err := ctx.ResolveTargetFiles(sizeTarget)
		if err != nil {
			return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:size", Location: b.Location, Error: err.Error()}}
		}
		if len(files) == 0 && !b.HasFlag("allow-empty") {
			return []ir.MetricSample{{Name: b.Name, Status: ir.StatusInconclusive, Engine: "builtin:size", Location: b.Location, Error: fmt.Sprintf("No files matched size target %q", sizeTarget)}}
		}
		var totalBytes int64
		for _, rel := range files {
			info, err := os.Stat(filepath.Join(ctx.Cwd, rel))
			if err != nil {
				return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:size", Location: b.Location, Error: err.Error()}}
			}
			totalBytes += info.Size()
		}
		return []ir.MetricSample{sizeMetric(b, totalBytes, "KB", "builtin:size", envFP, start)}
	}

	if rssCmd := b.Field("max-rss"); rssCmd != "" {
		return []ir.MetricSample{measureMaxRSS(ctx, b, rssCmd, globalEnv, envFP, start)}
	}

	command := b.Field("run")
	if command == "" {
		command = b.Field("cmd")
	}
	if command == "" {
		command = b.Field("command")
	}
	if command == "" && len(b.Lines) > 0 {
		command = strings.Join(b.Lines, " && ")
	}
	if strings.TrimSpace(command) == "" {
		return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:bench", Location: b.Location, Error: "Missing `run:`, `size:`, `gzip-size:`, `max-rss:`, `count:`, or `lines:`"}}
	}

	warmup := parseIntDefault(b.Field("warmup"), 1)
	runs := parseIntDefault(b.Field("runs"), 0)
	if runs == 0 {
		runs = parseIntDefault(b.Field("iterations"), 3)
	}
	if runs < 1 {
		runs = 1
	}
	timeout := engine.ParseDuration(b.Field("timeout"), 60*time.Second)

	workDir := ctx.Cwd
	if sub := b.Field("cwd"); sub != "" {
		if filepath.IsAbs(sub) {
			workDir = sub
		} else {
			workDir = filepath.Join(ctx.Cwd, sub)
		}
	}

	env := engine.BuildProcessEnv(b, globalEnv)

	execOnce := func() (float64, string, error) {
		t0 := time.Now()
		cctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		cmd := engine.ShellCommandContext(cctx, command)
		cmd.Dir = workDir
		cmd.Env = env
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := engine.RunShellCommand(cmd); err != nil {
			if errors.Is(cctx.Err(), context.DeadlineExceeded) {
				return 0, "", fmt.Errorf("benchmark timed out after %s", timeout)
			}
			return 0, stderr.String(), err
		}
		return float64(time.Since(t0).Microseconds()) / 1000.0, stdout.String(), nil
	}

	metricSpecs, err := parseMetricSpecs(b.Fields["metric"])
	if err != nil {
		return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:bench", Location: b.Location, Error: err.Error()}}
	}

	for i := 0; i < warmup; i++ {
		if _, stderr, err := execOnce(); err != nil {
			return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:bench", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0, Location: b.Location, Error: fmt.Sprintf("warmup failed: %v (%s)", err, strings.TrimSpace(stderr))}}
		}
	}

	if len(metricSpecs) > 0 {
		return runMultiMetricBench(b, metricSpecs, runs, execOnce, envFP, start)
	}

	parsePattern := b.Field("parse")
	jsonPath := b.Field("json")
	unit := b.Field("unit")
	if unit == "" {
		if parsePattern == "" && jsonPath == "" {
			unit = "ms"
		} else {
			unit = "score"
		}
	}

	var parseRe *regexp.Regexp
	if parsePattern != "" {
		expr := strings.TrimSpace(parsePattern)
		if strings.HasPrefix(expr, "/") && strings.LastIndex(expr, "/") > 0 {
			expr = expr[1:strings.LastIndex(expr, "/")]
		}
		var err error
		parseRe, err = regexp.Compile(expr)
		if err != nil {
			return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:bench", Location: b.Location, Error: fmt.Sprintf("invalid parse regex: %v", err)}}
		}
	}

	samples := make([]float64, 0, runs)
	for i := 0; i < runs; i++ {
		elapsedMs, stdout, err := execOnce()
		if err != nil {
			return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:bench", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0, Location: b.Location, Error: fmt.Sprintf("run %d failed: %v", i+1, err)}}
		}
		if jsonPath != "" {
			v, err := extractJSONNumber(stdout, jsonPath)
			if err != nil {
				return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:bench", Location: b.Location, Error: err.Error()}}
			}
			samples = append(samples, v)
		} else if parseRe != nil {
			m := parseRe.FindStringSubmatch(stdout)
			if len(m) < 2 {
				return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:bench", Location: b.Location, Error: fmt.Sprintf("parse regex %q did not capture a value (stdout: %q)", parsePattern, clipSnippet(stdout, 160))}}
			}
			v, err := parseMetricNumber(m[1])
			if err != nil {
				return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:bench", Location: b.Location, Error: err.Error()}}
			}
			samples = append(samples, v)
		} else {
			samples = append(samples, elapsedMs)
		}
	}

	return []ir.MetricSample{finalizeMetricSample(b.Name, unit, samples, b, envFP, start)}
}

func parseMetricSpecs(defs []string) ([]metricSpec, error) {
	var specs []metricSpec
	seen := make(map[string]bool, len(defs))
	for _, raw := range defs {
		name, expr, ok := strings.Cut(raw, "=")
		sp := metricSpec{name: strings.TrimSpace(name), unit: "score"}
		expr = strings.TrimSpace(expr)
		if !ok || sp.name == "" || seen[sp.name] {
			return nil, fmt.Errorf("invalid or duplicate metric %q", raw)
		}
		var unit string
		if rest, ok := strings.CutPrefix(expr, "json:"); ok {
			path, suffix, _ := strings.Cut(rest, ":")
			sp.jsonPath, unit = strings.TrimSpace(path), suffix
			if sp.jsonPath == "" {
				return nil, fmt.Errorf("metric %q is missing a JSON path", sp.name)
			}
		} else if last := strings.LastIndexByte(expr, '/'); strings.HasPrefix(expr, "/") && last > 0 {
			re, err := regexp.Compile(expr[1:last])
			if err != nil || re.NumSubexp() == 0 {
				return nil, fmt.Errorf("metric %q requires a valid regex with a capture group", sp.name)
			}
			sp.re = re
			unit = strings.TrimPrefix(strings.TrimSpace(expr[last+1:]), ":")
		} else {
			return nil, fmt.Errorf("invalid expression for metric %q", sp.name)
		}
		if unit = strings.TrimSpace(unit); unit != "" {
			sp.unit = unit
		}
		seen[sp.name] = true
		specs = append(specs, sp)
	}
	return specs, nil
}

func runMultiMetricBench(b ir.RawBlock, specs []metricSpec, runs int, execOnce func() (float64, string, error), envFP string, start time.Time) []ir.MetricSample {
	collected := make(map[string][]float64, len(specs))
	for i := 0; i < runs; i++ {
		_, stdout, err := execOnce()
		if err != nil {
			return []ir.MetricSample{{Name: b.Name, Status: ir.StatusError, Engine: "builtin:bench", Location: b.Location, Error: fmt.Sprintf("run %d failed: %v", i+1, err)}}
		}
		for _, sp := range specs {
			var v float64
			var perr error
			if sp.jsonPath != "" {
				v, perr = extractJSONNumber(stdout, sp.jsonPath)
			} else if sp.re != nil {
				m := sp.re.FindStringSubmatch(stdout)
				if len(m) < 2 {
					perr = fmt.Errorf("regex did not match for %s", sp.name)
				} else {
					v, perr = parseMetricNumber(m[1])
				}
			}
			if perr != nil {
				return []ir.MetricSample{{Name: sp.name, Status: ir.StatusError, Engine: "builtin:bench", Location: b.Location, Error: perr.Error()}}
			}
			collected[sp.name] = append(collected[sp.name], v)
		}
	}

	out := make([]ir.MetricSample, 0, len(specs))
	for _, sp := range specs {
		out = append(out, finalizeMetricSample(sp.name, sp.unit, collected[sp.name], b, envFP, start))
	}
	return out
}

func finalizeMetricSample(name, unit string, samples []float64, b ir.RawBlock, envFP string, start time.Time) ir.MetricSample {
	st := ComputeFullStats(samples)
	for _, v := range []float64{st.Mean, st.Median, st.Min, st.Max, st.P95, st.StdDev, st.CV, st.CI95} {
		if !isFinite(v) {
			return ir.MetricSample{Name: name, Status: ir.StatusError, Engine: "builtin:bench", Location: b.Location, Error: "non-finite benchmark statistics"}
		}
	}
	status := ir.StatusPass
	errMsg := ""
	if maxCVStr := b.Field("max-cv"); maxCVStr != "" {
		if maxCV, err := strconv.ParseFloat(strings.TrimSpace(maxCVStr), 64); err == nil && len(samples) > 1 && st.CV > maxCV {
			status = ir.StatusInconclusive
			errMsg = fmt.Sprintf("Measurement noise too high: CV=%.3f > max-cv=%.3f", st.CV, maxCV)
		}
	}
	return ir.MetricSample{
		Name:           name,
		Value:          st.Median,
		Unit:           unit,
		Samples:        samples,
		Mean:           st.Mean,
		Median:         st.Median,
		Min:            st.Min,
		Max:            st.Max,
		P95:            st.P95,
		StdDev:         st.StdDev,
		CV:             st.CV,
		CI95:           st.CI95,
		EnvFingerprint: envFP,
		Status:         status,
		Engine:         "builtin:bench",
		DurationMs:     float64(time.Since(start).Microseconds()) / 1000.0,
		Location:       b.Location,
		Error:          errMsg,
	}
}

func measureMaxRSS(ctx *SpecContext, b ir.RawBlock, command string, globalEnv map[string]string, envFP string, start time.Time) ir.MetricSample {
	timeout := engine.ParseDuration(b.Field("timeout"), 60*time.Second)
	warmup := parseIntDefault(b.Field("warmup"), 0)
	runs := parseIntDefault(b.Field("runs"), 0)
	if runs == 0 {
		runs = parseIntDefault(b.Field("iterations"), 1)
	}
	if runs < 1 {
		runs = 1
	}
	workDir := ctx.Cwd
	if sub := b.Field("cwd"); sub != "" {
		if filepath.IsAbs(sub) {
			workDir = sub
		} else {
			workDir = filepath.Join(ctx.Cwd, sub)
		}
	}
	env := engine.BuildProcessEnv(b, globalEnv)
	unit := strings.TrimSpace(b.Field("unit"))
	if unit == "" {
		unit = "MB"
	}
	execRSS := func() (float64, bool, error) {
		cctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		cmd := engine.ShellCommandContext(cctx, command)
		cmd.Dir = workDir
		cmd.Env = env
		if err := engine.RunShellCommand(cmd); err != nil {
			if errors.Is(cctx.Err(), context.DeadlineExceeded) {
				return 0, true, fmt.Errorf("max-rss command timed out after %s", timeout)
			}
			return 0, true, err
		}
		rssBytes, supported, err := extractMaxRSSBytes(cmd.ProcessState)
		if err != nil {
			return 0, supported, err
		}
		val, ok := ConvertUnit(float64(rssBytes), "B", unit)
		if !ok {
			return 0, true, fmt.Errorf("invalid size unit %q", unit)
		}
		return val, true, nil
	}
	for i := 0; i < warmup; i++ {
		if _, supported, err := execRSS(); err != nil {
			status := ir.StatusError
			if !supported {
				status = ir.StatusUnsupported
			}
			return ir.MetricSample{Name: b.Name, Status: status, Engine: "builtin:max-rss", Location: b.Location, Error: fmt.Sprintf("warmup failed: %v", err)}
		}
	}
	samples := make([]float64, 0, runs)
	for i := 0; i < runs; i++ {
		v, supported, err := execRSS()
		if err != nil {
			status := ir.StatusError
			if !supported {
				status = ir.StatusUnsupported
			}
			return ir.MetricSample{Name: b.Name, Status: status, Engine: "builtin:max-rss", Location: b.Location, Error: err.Error()}
		}
		samples = append(samples, v)
	}
	res := finalizeMetricSample(b.Name, unit, samples, b, envFP, start)
	res.Engine = "builtin:max-rss"
	return res
}

func sizeMetric(b ir.RawBlock, totalBytes int64, defaultUnit, engine, envFP string, start time.Time) ir.MetricSample {
	unit := b.Field("unit")
	if strings.TrimSpace(unit) == "" {
		unit = defaultUnit
	}
	value, ok := ConvertUnit(float64(totalBytes), "B", unit)
	if !ok {
		return ir.MetricSample{Name: b.Name, Status: ir.StatusError, Engine: engine, Location: b.Location, Error: fmt.Sprintf("invalid size unit %q", unit)}
	}
	return ir.MetricSample{
		Name:           b.Name,
		Value:          value,
		Unit:           unit,
		Status:         ir.StatusPass,
		Engine:         engine,
		DurationMs:     float64(time.Since(start).Microseconds()) / 1000.0,
		Location:       b.Location,
		EnvFingerprint: envFP,
	}
}
