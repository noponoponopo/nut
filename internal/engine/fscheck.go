package engine

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

var (
	reKebab  = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	reSnake  = regexp.MustCompile(`^[a-z0-9]+(?:_[a-z0-9]+)*$`)
	reCamel  = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*$`)
	rePascal = regexp.MustCompile(`^[A-Z][a-zA-Z0-9]*$`)
)

func HasFSRules(block ir.RawBlock) bool {
	return block.Keyword == "fs" ||
		len(block.Fields["naming"]) > 0 ||
		len(block.Fields["pair"]) > 0 ||
		block.HasFlag("forbid-binary") ||
		len(block.Fields["line-ending"]) > 0 ||
		block.HasFlag("final-newline") ||
		block.HasFlag("no-bom") ||
		(block.Keyword == "fs" && len(block.Fields["mode"]) > 0)
}

func RunFSCheck(cwd string, block ir.RawBlock, files []string, guarantee ir.GuaranteeLevel) ir.CheckResult {
	start := time.Now()
	explicit := block.Fields["file"]
	if len(explicit) > 0 {
		files = explicit
	}
	if len(files) == 0 {
		status := ir.StatusInconclusive
		summary := fmt.Sprintf("No files matched target %q. Fail-closed as INCONCLUSIVE.", block.Target)
		if block.HasFlag("allow-empty") {
			status = ir.StatusPass
			summary = "No target files matched (allow-empty)"
		}
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    status,
			Guarantee: guarantee,
			Summary:   summary,
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence:  ir.Evidence{Engine: "builtin:fs", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
		}
	}

	var findings []ir.Finding
	naming := block.Field("naming")
	pairs := block.Fields["pair"]
	wantModeStr := ""
	if block.Keyword == "fs" {
		wantModeStr = block.Field("mode")
	}
	var wantMode os.FileMode
	hasWantMode := false
	if wantModeStr != "" {
		parsed, err := strconv.ParseUint(strings.TrimSpace(wantModeStr), 8, 32)
		if err != nil {
			return ir.CheckResult{
				Name:      block.Name,
				Category:  block.Category,
				Status:    ir.StatusError,
				Guarantee: guarantee,
				Summary:   fmt.Sprintf("invalid octal file mode %q", wantModeStr),
				Narrative: block.Location.Narrative,
				Location:  block.Location,
				Evidence:  ir.Evidence{Engine: "builtin:fs", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
			}
		}
		wantMode = os.FileMode(parsed)
		hasWantMode = true
	}

	for _, rel := range files {
		if naming != "" && !checkNaming(rel, naming) {
			findings = append(findings, ir.Finding{
				File:    rel,
				Message: fmt.Sprintf("Filename does not match naming convention %q", naming),
			})
		}
		for _, p := range pairs {
			if expected, ok := checkPairExists(cwd, rel, p); !ok {
				findings = append(findings, ir.Finding{
					File:    rel,
					Message: fmt.Sprintf("Missing required paired file: %s (rule: %s)", expected, p),
				})
			}
		}

		full := filepath.Join(cwd, rel)
		info, err := os.Stat(full)
		if err != nil {
			findings = append(findings, ir.Finding{File: rel, Message: fmt.Sprintf("File not found: %s", rel)})
			continue
		}
		if hasWantMode && info.Mode().Perm() != wantMode {
			findings = append(findings, ir.Finding{
				File:    rel,
				Message: fmt.Sprintf("File mode %04o does not match expected %04o", info.Mode().Perm(), wantMode),
			})
		}
		if block.HasFlag("forbid-binary") || block.HasFlag("no-bom") || block.Field("line-ending") != "" || block.HasFlag("final-newline") {
			data, err := os.ReadFile(full)
			if err != nil {
				findings = append(findings, ir.Finding{File: rel, Message: fmt.Sprintf("Failed to read file: %v", err)})
				continue
			}
			findings = append(findings, checkFileHygieneBytes(rel, data, block)...)
		}
	}

	status := ir.StatusPass
	summary := fmt.Sprintf("Checked filesystem hygiene across %d file(s), 0 violations", len(files))
	if len(findings) > 0 {
		status = ir.StatusFail
		summary = fmt.Sprintf("%d filesystem hygiene violation(s) in %d file(s)", len(findings), len(files))
	}

	return ir.CheckResult{
		Name:      block.Name,
		Category:  block.Category,
		Status:    status,
		Guarantee: guarantee,
		Summary:   summary,
		Narrative: block.Location.Narrative,
		Location:  block.Location,
		Evidence: ir.Evidence{
			Engine:       "builtin:fs",
			DurationMs:   float64(time.Since(start).Microseconds()) / 1000.0,
			CheckedFiles: len(files),
			Findings:     findings,
		},
	}
}

func TestFSSnippet(block ir.RawBlock, fileName, snippet string) []ir.Finding {
	var findings []ir.Finding
	if naming := block.Field("naming"); naming != "" && fileName != "" && !checkNaming(fileName, naming) {
		findings = append(findings, ir.Finding{File: fileName, Message: fmt.Sprintf("Filename does not match %q", naming)})
	}
	findings = append(findings, checkFileHygieneBytes(fileName, []byte(snippet), block)...)
	return findings
}

func checkNaming(rel, rule string) bool {
	base := filepath.Base(rel)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	switch strings.ToLower(strings.TrimSpace(rule)) {
	case "kebab-case", "kebab":
		return reKebab.MatchString(stem)
	case "snake_case", "snake":
		return reSnake.MatchString(stem)
	case "camelcase", "camel":
		return reCamel.MatchString(stem)
	case "pascalcase", "pascal":
		return rePascal.MatchString(stem)
	default:
		pat := strings.Trim(strings.TrimSpace(rule), "/")
		re, err := regexp.Compile(pat)
		if err != nil {
			return false
		}
		return re.MatchString(base)
	}
}

func checkPairExists(cwd, rel, pairRule string) (string, bool) {
	lhs, rhs, ok := strings.Cut(pairRule, "->")
	if !ok {
		return "", true
	}
	lhs = strings.TrimSpace(lhs)
	rhs = strings.TrimSpace(rhs)
	base := filepath.Base(rel)
	lhsSuffix := strings.TrimPrefix(lhs, "*")
	if !strings.HasSuffix(base, lhsSuffix) {
		return "", true
	}
	stem := strings.TrimSuffix(base, lhsSuffix)
	expectedBase := strings.ReplaceAll(rhs, "*", stem)
	expectedRel := filepath.ToSlash(filepath.Join(filepath.Dir(rel), expectedBase))
	if _, err := os.Stat(filepath.Join(cwd, expectedRel)); err != nil {
		return expectedRel, false
	}
	return expectedRel, true
}

func checkFileHygieneBytes(rel string, data []byte, block ir.RawBlock) []ir.Finding {
	var findings []ir.Finding
	if block.HasFlag("forbid-binary") {
		sample := data
		if len(sample) > 8000 {
			sample = sample[:8000]
		}
		if bytes.IndexByte(sample, 0) >= 0 {
			findings = append(findings, ir.Finding{File: rel, Message: "Binary content (NUL byte) is forbidden"})
		}
	}
	if block.HasFlag("no-bom") && len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		findings = append(findings, ir.Finding{File: rel, Message: "UTF-8 BOM is forbidden"})
	}
	if le := strings.ToLower(block.Field("line-ending")); le != "" {
		hasCRLF := bytes.Contains(data, []byte("\r\n"))
		if le == "lf" && hasCRLF {
			findings = append(findings, ir.Finding{File: rel, Message: "CRLF line endings found (expected LF)"})
		}
		if le == "crlf" {
			for idx := 0; idx < len(data); idx++ {
				if data[idx] == '\n' && (idx == 0 || data[idx-1] != '\r') {
					findings = append(findings, ir.Finding{File: rel, Message: "LF line endings found (expected CRLF)"})
					break
				}
			}
		}
	}
	if block.HasFlag("final-newline") && len(data) > 0 && data[len(data)-1] != '\n' {
		findings = append(findings, ir.Finding{File: rel, Message: "Missing trailing newline at EOF"})
	}
	return findings
}
