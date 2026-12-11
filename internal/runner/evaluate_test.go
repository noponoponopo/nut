package runner

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
	"github.com/noponoponopo/nut/internal/parser"
)

func TestMeasureMultiMetricUnitsGzipRSSAndStrictPareto(t *testing.T) {
	tmp := t.TempDir()
	mustWrite(t, filepath.Join(tmp, "bundle.js"), strings.Repeat("console.log('hello world');\n", 100))

	md := "\n```nut measure bundle-gz\ngzip-size: bundle.js\nunit: KB\n```\n" +
		"\n```nut measure multi-bench\nrun: printf '{\"lat\": 500, \"mem\": 20}'\nwarmup: 0\nruns: 1\nmetric: lat_ms=json:lat:ms\nmetric: mem_mb=json:mem:MB\n```\n" +
		"\n```nut budget unit-conv-budget\nlat_ms <= 1s\nmem_mb <= 100MB\nbundle-gz <= 50KB\n```\n" +
		"\n```nut objective strict-obj\nenforce: true\nminimize lat_ms\nminimize mem_mb\n```\n"

	spec := parser.ParseMarkdown("SPEC.md", md)
	ctx, err := BuildSpecContext(tmp, spec)
	if err != nil {
		t.Fatal(err)
	}
	metrics := RunMeasures(ctx, nil)
	if len(metrics) != 3 {
		t.Fatalf("expected 3 metrics, got %d: %+v", len(metrics), metrics)
	}
	evals := RunEvaluations(ctx, metrics, nil)
	if evals[0].Status != ir.StatusPass {
		t.Errorf("expected unit-converted budget PASS (500ms <= 1s), got %+v", evals[0])
	}

	betterBase := &BaselineStore{
		UpdatedAt:      time.Now().UTC().Format(time.RFC3339),
		EnvFingerprint: ComputeEnvFingerprint(),
		Metrics: map[string]BaselineItem{
			"lat_ms": {Value: 100, Unit: "ms"},
			"mem_mb": {Value: 10, Unit: "MB"},
		},
	}
	evalsReg := RunEvaluations(ctx, metrics, betterBase)
	if evalsReg[1].Status != ir.StatusFail {
		t.Errorf("expected strict-obj FAIL on pareto-dominated regression, got %+v", evalsReg[1])
	}

	envSpec := parser.ParseMarkdown("e.md", "```nut budget env-b\nstrict-env: true\nlat_ms <= baseline * 1.1\n```\n")
	envCtx, _ := BuildSpecContext(tmp, envSpec)
	otherEnvBase := &BaselineStore{
		EnvFingerprint: "other-os/other-arch/cpu1/go1.0",
		Metrics:        map[string]BaselineItem{"lat_ms": {Value: 500, Unit: "ms"}},
	}
	envEvals := RunEvaluations(envCtx, metrics, otherEnvBase)
	if envEvals[0].Status != ir.StatusIncomparable {
		t.Errorf("expected INCOMPARABLE on strict-env mismatch, got %+v", envEvals[0])
	}
}

func TestRelativeBudgetAndWeightedZeroBaseline(t *testing.T) {
	for _, tc := range []struct {
		line       string
		base       float64
		mode       string
		want       ir.Status
		ratchetLen int
	}{
		{"latency <= baseline * 110%", 1, "", ir.StatusFail, 1},
		{"latency <= baseline * 1.10", 1, "", ir.StatusFail, 1},
		{"latency <= baseline * 110%", 2, "", ir.StatusPass, 1},
		{"latency <= baseline * 110ms", 10, "", ir.StatusError, 0},
		{"latency <= baseline * 10", 1e308, "", ir.StatusError, 1},
		{"latency <= baseline + 2ms", 0, "", ir.StatusPass, 1},
		{"latency <= baseline + 10%", 2, "", ir.StatusPass, 1},
		{"latency <= baseline - 10%", 2, "", ir.StatusFail, 1},
		{"minimize latency", 0, "weighted", ir.StatusIncomparable, 0},
		{"minimize latency", 0, "", ir.StatusFail, 0},
	} {
		t.Run(tc.line+"/"+tc.mode, func(t *testing.T) {
			b := ir.RawBlock{Lines: []string{tc.line}, Flags: []string{"enforce"}, Fields: map[string][]string{"mode": {tc.mode}}}
			metrics := map[string]ir.MetricSample{"latency": {Value: 2, Unit: "ms", Status: ir.StatusPass}}
			baseline := &BaselineStore{Metrics: map[string]BaselineItem{"latency": {Value: tc.base, Unit: "ms"}}}
			if got := evalBlock(b, metrics, nil, baseline, false); got.Status != tc.want {
				t.Fatalf("expected %s, got %+v", tc.want, got)
			}
			if got := ParseRelativeBudgetConstraints(b); len(got) != tc.ratchetLen {
				t.Fatalf("unexpected Ratchet constraints: %v", got)
			}
		})
	}
}

func TestRelativeBudgetDecimalBoundaries(t *testing.T) {
	for _, tc := range []struct {
		baseline BaselineItem
		want     float64
	}{
		{BaselineItem{Value: 100, Unit: "ms"}, 110},
		{BaselineItem{Value: 0.067, Unit: "s"}, 73.7},
	} {
		metrics := map[string]ir.MetricSample{"latency": {Value: tc.want, Unit: "ms", Status: ir.StatusPass}}
		baseline := &BaselineStore{Metrics: map[string]BaselineItem{"latency": tc.baseline}}
		for _, factor := range []string{"110%", "1.10"} {
			for op, want := range map[string]ir.Status{"<=": ir.StatusPass, ">=": ir.StatusPass, "<": ir.StatusFail, ">": ir.StatusFail} {
				line := "latency " + op + " baseline * " + factor
				got := evalBlock(ir.RawBlock{Lines: []string{line}}, metrics, nil, baseline, false)
				if got.Status != want || got.Details[0].Threshold != tc.want {
					t.Fatalf("%s: expected %s at threshold %v, got %+v", line, want, tc.want, got)
				}
			}
		}
	}
}

func TestRelativeBudgetPercentOffset(t *testing.T) {
	for _, tc := range []struct {
		unit      string
		base      float64
		line      string
		threshold float64
	}{
		{"", 1000, "m <= baseline + 10%", 1100},
		{"ms", 1000, "m >= baseline - 10%", 900},
		{"%", 85, "m >= baseline - 2%", 83},
	} {
		metrics := map[string]ir.MetricSample{"m": {Value: tc.threshold, Unit: tc.unit, Status: ir.StatusPass}}
		baseline := &BaselineStore{Metrics: map[string]BaselineItem{"m": {Value: tc.base, Unit: tc.unit}}}
		got := evalBlock(ir.RawBlock{Lines: []string{tc.line}}, metrics, nil, baseline, false)
		if got.Status != ir.StatusPass || got.Details[0].Threshold != tc.threshold {
			t.Errorf("%s (unit %q): expected PASS at threshold %v, got %+v", tc.line, tc.unit, tc.threshold, got)
		}
	}
}

func TestBudgetUnitsAtDecimalBoundaries(t *testing.T) {
	for _, tc := range []struct {
		line       string
		value      float64
		unit       string
		want       ir.Status
		isRelative bool
	}{
		{"latency < 0.009s", 0.009, "s", ir.StatusFail, false},
		{"latency < 9ms", 0.009, "s", ir.StatusFail, false},
		{"latency <= 10µs", 10000, "ns", ir.StatusPass, false},
		{"latency <= baseline + 10µs", 10000, "ns", ir.StatusPass, true},
	} {
		b := ir.RawBlock{Lines: []string{tc.line}}
		metrics := map[string]ir.MetricSample{"latency": {Value: tc.value, Unit: tc.unit, Status: ir.StatusPass}}
		baseline := &BaselineStore{Metrics: map[string]BaselineItem{"latency": {Value: 0, Unit: tc.unit}}}
		if got := evalBlock(b, metrics, nil, baseline, false); got.Status != tc.want {
			t.Errorf("%s: expected %s, got %+v", tc.line, tc.want, got)
		}
		if tc.isRelative && len(ParseRelativeBudgetConstraints(b)) != 1 || !tc.isRelative && len(ParseBudgetConstraints(b)) != 1 {
			t.Errorf("Ratchet omitted %q", tc.line)
		}
	}
}

func TestBudgetThresholdRoundsToMeasurementPrecision(t *testing.T) {
	sample := sizeMetric(ir.RawBlock{}, 1, "GiB", "builtin:size", "", time.Now())
	metrics := map[string]ir.MetricSample{"size": sample}
	baseline := &BaselineStore{Metrics: map[string]BaselineItem{"size": {Value: 1, Unit: "B"}}}
	for _, line := range []string{"size == 1B", "size >= baseline * 100%"} {
		got := evalBlock(ir.RawBlock{Lines: []string{line}}, metrics, nil, baseline, false)
		if got.Status != ir.StatusPass || got.Details[0].Threshold != sample.Value {
			t.Fatalf("%s: expected parity with measurement, got %+v", line, got)
		}
	}
}

func TestByteMeasurementsRejectIncompatibleUnits(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "source.txt"), strings.Repeat("x", 1024))
	spec := parser.ParseMarkdown("SPEC.md", "```nut measure raw\nsize: source.txt\nunit: ms\n```\n"+
		"```nut measure compressed\ngzip-size: source.txt\nunit: unknown\n```\n"+
		"```nut measure memory\nmax-rss: true\nunit: ms\n```\n"+
		"```nut measure kib\nsize: source.txt\nunit: KiB\n```\n")
	ctx, err := BuildSpecContext(dir, spec)
	if err != nil {
		t.Fatal(err)
	}
	metrics := RunMeasures(ctx, nil)
	if len(metrics) != 4 || metrics[3].Status != ir.StatusPass || metrics[3].Value != 1 {
		t.Fatalf("unexpected byte measurements: %+v", metrics)
	}
	for _, m := range metrics[:3] {
		if m.Status != ir.StatusError || !strings.Contains(m.Error, "invalid size unit") {
			t.Fatalf("incompatible unit should produce an error: %+v", m)
		}
	}
}
