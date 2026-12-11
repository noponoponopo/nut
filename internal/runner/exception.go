package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/glob"
	"github.com/noponoponopo/nut/internal/ir"
)

type parsedException struct {
	name     string
	rule     string
	file     string
	reason   string
	expires  time.Time
	hasExp   bool
	expired  bool
	parseErr string
	loc      ir.SourceLocation
}

type ViolationBaseline struct {
	UpdatedAt    string          `json:"updated_at"`
	Fingerprints map[string]bool `json:"fingerprints"`
}

const violationBaselineRelPath = ".nut/violations-baseline.json"

var reInlineIgnore = regexp.MustCompile(`nut-ignore\s+([a-zA-Z0-9_.-]+)(?:\s*\(\s*expires\s*:\s*([^)]+?)\s*\))?`)

func ValidateWhenExpr(raw string) error {
	expr := strings.TrimSpace(raw)
	if expr == "" {
		return nil
	}
	if strings.HasPrefix(expr, "!") {
		expr = strings.TrimSpace(expr[1:])
	}
	k, v, ok := strings.Cut(expr, "=")
	if !ok || strings.TrimSpace(k) == "" || strings.TrimSpace(v) == "" {
		return fmt.Errorf("invalid `when:` expression %q (expected key=value such as os=darwin, arch=arm64, env=CI, exists=tool)", raw)
	}
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "os", "arch", "env", "exists":
		return nil
	default:
		return fmt.Errorf("unknown `when:` key %q in %q (supported: os, arch, env, exists)", strings.TrimSpace(k), raw)
	}
}

func EvaluateWhen(cwd string, whenExprs []string) (bool, string, error) {
	for _, raw := range whenExprs {
		expr := strings.TrimSpace(raw)
		if expr == "" {
			continue
		}
		if err := ValidateWhenExpr(raw); err != nil {
			return false, "", err
		}
		negate := strings.HasPrefix(expr, "!")
		if negate {
			expr = strings.TrimSpace(expr[1:])
		}
		k, v, _ := strings.Cut(expr, "=")
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		matched := false
		switch k {
		case "os":
			matched = strings.EqualFold(runtime.GOOS, v)
		case "arch":
			matched = strings.EqualFold(runtime.GOARCH, v)
		case "env":
			val, exists := os.LookupEnv(v)
			matched = exists && val != "" && val != "0" && !strings.EqualFold(val, "false")
		case "exists":
			if strings.Contains(v, "/") || strings.HasPrefix(v, ".") {
				_, err := os.Stat(filepath.Join(cwd, v))
				matched = err == nil
			} else {
				_, err := exec.LookPath(v)
				matched = err == nil
			}
		}
		if negate {
			matched = !matched
		}
		if !matched {
			return false, fmt.Sprintf("Skipped due to `when: %s`", raw), nil
		}
	}
	return true, "", nil
}

func CheckExpiredExceptions(ctx *SpecContext, now time.Time) []ir.CheckResult {
	var results []ir.CheckResult
	for _, ex := range parseExceptions(ctx.Exceptions, now) {
		if ex.parseErr != "" {
			results = append(results, ir.CheckResult{
				Name:      "exception:" + ex.name,
				Category:  ir.CategoryOperate,
				Status:    ir.StatusError,
				Guarantee: ir.GuaranteeContract,
				Summary:   fmt.Sprintf("Exception %q has %s", ex.name, ex.parseErr),
				Location:  ex.loc,
				Evidence: ir.Evidence{
					Engine: "builtin:exception",
					Findings: []ir.Finding{{
						File:    ex.loc.File,
						Line:    ex.loc.Line,
						Message: fmt.Sprintf("Exception %q: %s", ex.name, ex.parseErr),
					}},
				},
			})
			continue
		}
		if ex.expired {
			results = append(results, ir.CheckResult{
				Name:      "exception:" + ex.name,
				Category:  ir.CategoryOperate,
				Status:    ir.StatusFail,
				Guarantee: ir.GuaranteeContract,
				Summary:   fmt.Sprintf("Exception %q for rule %q expired on %s", ex.name, ex.rule, ex.expires.Format("2006-01-02")),
				Location:  ex.loc,
				Evidence: ir.Evidence{
					Engine: "builtin:exception",
					Findings: []ir.Finding{{
						File:    ex.loc.File,
						Line:    ex.loc.Line,
						Message: fmt.Sprintf("Expired exception %q (reason: %s)", ex.name, ex.reason),
					}},
				},
			})
		}
	}
	return results
}

func ViolationFingerprint(ruleName string, f ir.Finding) string {
	h := sha256.Sum256([]byte(ruleName + "|" + f.File + "|" + f.Message + "|" + f.Snippet))
	return hex.EncodeToString(h[:8])
}

func LoadViolationBaseline(cwd string) (*ViolationBaseline, error) {
	data, err := os.ReadFile(filepath.Join(cwd, violationBaselineRelPath))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var vb ViolationBaseline
	if err := json.Unmarshal(data, &vb); err != nil {
		return nil, err
	}
	return &vb, nil
}

func SaveViolationBaseline(cwd string, checks []ir.CheckResult) (int, error) {
	fps := make(map[string]bool)
	for _, c := range checks {
		for _, f := range c.Evidence.Findings {
			fps[ViolationFingerprint(c.Name, f)] = true
		}
	}
	vb := ViolationBaseline{
		UpdatedAt:    time.Now().UTC().Format(time.RFC3339),
		Fingerprints: fps,
	}
	dir := filepath.Join(cwd, ".nut")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	data, err := json.MarshalIndent(vb, "", "  ")
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(filepath.Join(cwd, violationBaselineRelPath), append(data, '\n'), 0o644); err != nil {
		return 0, err
	}
	return len(fps), nil
}

func ApplyExceptionsAndBaseline(ctx *SpecContext, res ir.CheckResult, block ir.RawBlock, vb *ViolationBaseline, now time.Time) ir.CheckResult {
	if res.Status != ir.StatusFail {
		return res
	}
	if len(res.Evidence.Findings) > 0 {
		exceptions := parseExceptions(ctx.Exceptions, now)
		var remaining []ir.Finding
		suppressedCount := 0

		for _, f := range res.Evidence.Findings {

			if vb != nil && vb.Fingerprints[ViolationFingerprint(res.Name, f)] {
				suppressedCount++
				continue
			}

			exempt := false
			for _, ex := range exceptions {
				if ex.expired || ex.parseErr != "" {
					continue
				}
				if ex.rule != "" && ex.rule != res.Name && ex.rule != "*" {
					continue
				}
				if !exceptionMatchesFile(ctx, ex.file, f.File) {
					continue
				}
				exempt = true
				break
			}
			if exempt {
				suppressedCount++
				continue
			}

			if sup, expF := matchesInlineIgnore(ctx.Cwd, res.Name, f, now); sup {
				suppressedCount++
				continue
			} else if expF != nil {
				remaining = append(remaining, *expF)
			}
			remaining = append(remaining, f)
		}

		res.Evidence.Findings = remaining
		if len(remaining) == 0 && suppressedCount > 0 {
			res.Status = ir.StatusPass
			res.Summary = fmt.Sprintf("PASS (%d finding(s) suppressed by active exception/baseline)", suppressedCount)
			return res
		}
	}

	sev := strings.ToLower(strings.TrimSpace(block.Field("severity")))
	if sev == "warn" || sev == "warning" || sev == "advisory" {
		res.Severity = sev
		res.Status = ir.StatusWarn
		res.Summary = fmt.Sprintf("[WARN] %s", res.Summary)
	}
	return res
}

func parseExceptions(blocks []ir.RawBlock, now time.Time) []parsedException {
	var out []parsedException
	for _, b := range blocks {
		pe := parsedException{
			name:   b.Name,
			rule:   b.Field("rule"),
			file:   b.Field("file"),
			reason: b.Field("reason"),
			loc:    b.Location,
		}
		if pe.file == "" {
			pe.file = b.Target
		}
		if expStr := strings.TrimSpace(b.Field("expires")); expStr != "" {
			if t, err := time.Parse("2006-01-02", expStr); err == nil {
				pe.expires = t
				pe.hasExp = true
				pe.expired = now.After(t.Add(24 * time.Hour))
			} else {
				pe.parseErr = fmt.Sprintf("invalid expires date %q (expected YYYY-MM-DD)", expStr)
			}
		}
		out = append(out, pe)
	}
	return out
}

func matchesInlineIgnore(cwd string, ruleName string, f ir.Finding, now time.Time) (suppressed bool, expiredFinding *ir.Finding) {
	if f.File == "" || f.Line <= 0 {
		return false, nil
	}
	data, err := os.ReadFile(filepath.Join(cwd, f.File))
	if err != nil {
		return false, nil
	}
	lines := strings.Split(string(data), "\n")
	checkIdxs := []int{f.Line - 1}
	if f.Line >= 2 {
		checkIdxs = append(checkIdxs, f.Line-2)
	}
	for _, idx := range checkIdxs {
		if idx < 0 || idx >= len(lines) {
			continue
		}
		if m := reInlineIgnore.FindStringSubmatch(lines[idx]); m != nil && (m[1] == ruleName || m[1] == "*") {
			if expRaw := strings.TrimSpace(m[2]); expRaw != "" {
				t, err := time.Parse("2006-01-02", expRaw)
				if err != nil {
					return false, &ir.Finding{
						File:    f.File,
						Line:    idx + 1,
						Message: fmt.Sprintf("Inline nut-ignore for %q has invalid expires date %q (expected YYYY-MM-DD)", ruleName, expRaw),
					}
				}
				if now.After(t.Add(24 * time.Hour)) {
					return false, &ir.Finding{
						File:    f.File,
						Line:    idx + 1,
						Message: fmt.Sprintf("Inline nut-ignore for %q expired on %s", ruleName, expRaw),
					}
				}
			}
			return true, nil
		}
	}
	return false, nil
}

func exceptionMatchesFile(ctx *SpecContext, exFile, findingFile string) bool {
	if exFile == "" || findingFile == "" {
		return true
	}
	if exFile == findingFile || glob.Match(exFile, findingFile) {
		return true
	}
	if _, isDef := ctx.Defines[exFile]; isDef {
		files, err := ctx.ResolveAllTargetFiles(exFile)
		if err == nil {
			for _, f := range files {
				if f == findingFile {
					return true
				}
			}
		}
	}
	return false
}
