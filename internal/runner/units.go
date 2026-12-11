package runner

import (
	"math"
	"math/big"
	"sort"
	"strings"
)

type unitDef struct {
	family string
	scale  float64
}

type FullStats struct {
	Mean   float64
	Median float64
	Min    float64
	Max    float64
	P95    float64
	StdDev float64
	CV     float64
	CI95   float64
}

var unitTable = map[string]unitDef{
	"ns": {family: "time", scale: 1},
	"us": {family: "time", scale: 1e3},
	"µs": {family: "time", scale: 1e3},
	"ms": {family: "time", scale: 1e6},
	"s":  {family: "time", scale: 1e9},
	"m":  {family: "time", scale: 60e9},

	"b":   {family: "size", scale: 1},
	"kb":  {family: "size", scale: 1024},
	"mb":  {family: "size", scale: 1024 * 1024},
	"gb":  {family: "size", scale: 1024 * 1024 * 1024},
	"kib": {family: "size", scale: 1024},
	"mib": {family: "size", scale: 1024 * 1024},
	"gib": {family: "size", scale: 1024 * 1024 * 1024},
}

func ConvertUnit(val float64, fromUnit, toUnit string) (float64, bool) {
	from, to, ok := unitScales(fromUnit, toUnit)
	return val * (from / to), ok
}

func NormalizeMetricPair(actual float64, actualUnit string, threshold float64, thresholdUnit string) (float64, float64, string, bool) {
	if thresholdUnit == "" {
		return actual, threshold, actualUnit, true
	}
	if actualUnit == "" {
		return actual, threshold, thresholdUnit, true
	}
	conv, ok := ConvertUnit(threshold, thresholdUnit, actualUnit)
	return actual, conv, actualUnit, ok
}

func ComputeFullStats(samples []float64) FullStats {
	n := len(samples)
	if n == 0 {
		return FullStats{}
	}
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)

	sum := 0.0
	for _, v := range sorted {
		sum += v
	}
	mean := sum / float64(n)

	var median float64
	mid := n / 2
	if n%2 == 1 {
		median = sorted[mid]
	} else {
		median = (sorted[mid-1] + sorted[mid]) / 2.0
	}

	p95Idx := int(math.Ceil(0.95*float64(n))) - 1
	if p95Idx < 0 {
		p95Idx = 0
	}
	if p95Idx >= n {
		p95Idx = n - 1
	}

	var variance float64
	if n > 1 {
		for _, v := range sorted {
			d := v - mean
			variance += d * d
		}
		variance /= float64(n - 1)
	}
	stdDev := math.Sqrt(variance)
	cv := 0.0
	if mean != 0 {
		cv = stdDev / math.Abs(mean)
	}
	ci95 := 0.0
	if n > 1 {
		ci95 = 1.96 * stdDev / math.Sqrt(float64(n))
	}

	return FullStats{
		Mean:   mean,
		Median: median,
		Min:    sorted[0],
		Max:    sorted[n-1],
		P95:    sorted[p95Idx],
		StdDev: stdDev,
		CV:     cv,
		CI95:   ci95,
	}
}

func unitScales(fromUnit, toUnit string) (float64, float64, bool) {
	f := strings.ToLower(strings.TrimSpace(fromUnit))
	t := strings.ToLower(strings.TrimSpace(toUnit))
	if f == t || f == "" || t == "" {
		return 1, 1, true
	}
	fd, fok := unitTable[f]
	td, tok := unitTable[t]
	if !fok || !tok || fd.family != td.family {
		return 1, 1, false
	}
	return fd.scale, td.scale, true
}

func convertDecimalUnit(value *big.Rat, fromUnit, toUnit string) bool {
	from, to, ok := unitScales(fromUnit, toUnit)
	if ok && from != to {
		value.Mul(value, new(big.Rat).SetFloat64(from))
		value.Quo(value, new(big.Rat).SetFloat64(to))
	}
	return ok
}
