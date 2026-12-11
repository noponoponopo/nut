package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

type astGrepMatch struct {
	File    string `json:"file"`
	Text    string `json:"text"`
	Message string `json:"message"`
	RuleID  string `json:"ruleId"`
	Range   struct {
		Start struct {
			Line   int `json:"line"`
			Column int `json:"column"`
		} `json:"start"`
	} `json:"range"`
}

func RunAstGrepCheck(cwd string, block ir.RawBlock, files []string, guarantee ir.GuaranteeLevel) ir.CheckResult {
	start := time.Now()
	bin := findAstGrepBinary()

	if bin == "" {
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusUnsupported,
			Guarantee: guarantee,
			Summary:   "Engine `ast-grep` (`sg`) is not installed on PATH.",
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence:  ir.Evidence{Engine: "adapter:ast-grep", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
		}
	}

	allowEmpty := block.HasFlag("allow-empty")
	if len(files) == 0 {
		status := ir.StatusInconclusive
		summary := fmt.Sprintf("No files matched target %q. Fail-closed as INCONCLUSIVE.", block.Target)
		if allowEmpty {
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
			Evidence:  ir.Evidence{Engine: "adapter:ast-grep", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
		}
	}

	matches, cmdStr, stderr, err := invokeAstGrep(bin, block, files, cwd)
	dur := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusError,
			Guarantee: guarantee,
			Summary:   fmt.Sprintf("ast-grep failed: %v", err),
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence:  ir.Evidence{Engine: "adapter:ast-grep", Command: cmdStr, DurationMs: dur, CheckedFiles: len(files), Stderr: stderr},
		}
	}

	requireMode := strings.EqualFold(block.Field("mode"), "require") || block.Keyword == "require"
	remediation := block.Field("remediation")

	if requireMode {
		if len(matches) > 0 {
			return ir.CheckResult{
				Name:      block.Name,
				Category:  block.Category,
				Status:    ir.StatusPass,
				Guarantee: guarantee,
				Summary:   fmt.Sprintf("ast-grep required pattern matched %d time(s) across %d file(s)", len(matches), len(files)),
				Narrative: block.Location.Narrative,
				Location:  block.Location,
				Evidence:  ir.Evidence{Engine: "adapter:ast-grep", Command: cmdStr, DurationMs: dur, CheckedFiles: len(files)},
			}
		}
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusFail,
			Guarantee: guarantee,
			Summary:   fmt.Sprintf("ast-grep required pattern matched 0 times across %d file(s)", len(files)),
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence: ir.Evidence{
				Engine:       "adapter:ast-grep",
				Command:      cmdStr,
				DurationMs:   dur,
				CheckedFiles: len(files),
				Findings:     []ir.Finding{{Message: "Required AST pattern not found", Remediation: remediation}},
			},
		}
	}

	findings := make([]ir.Finding, 0, len(matches))
	for _, m := range matches {
		firstLine := strings.SplitN(strings.TrimSpace(m.Text), "\n", 2)[0]
		msg := m.Message
		if msg == "" {
			msg = fmt.Sprintf("AST pattern matched: %s", block.Field("pattern"))
		}
		findings = append(findings, ir.Finding{
			RuleID:      m.RuleID,
			File:        m.File,
			Line:        m.Range.Start.Line + 1,
			Column:      m.Range.Start.Column + 1,
			Message:     msg,
			Snippet:     firstLine,
			Remediation: remediation,
		})
	}

	status := ir.StatusPass
	summary := fmt.Sprintf("ast-grep checked %d file(s), 0 matches", len(files))
	if len(findings) > 0 {
		status = ir.StatusFail
		summary = fmt.Sprintf("ast-grep found %d violation(s) in %d file(s)", len(findings), len(files))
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
			Engine:       "adapter:ast-grep",
			Command:      cmdStr,
			DurationMs:   dur,
			CheckedFiles: len(files),
			Findings:     findings,
		},
	}
}

func TestAstGrepSnippet(block ir.RawBlock, snippet string) (findings []ir.Finding, unsupported bool, err error) {
	bin := findAstGrepBinary()
	if bin == "" {
		return nil, true, nil
	}
	lang := block.Field("lang")
	if lang == "" {
		lang = block.Field("language")
	}
	if lang == "" {
		lang = "go"
	}

	tmpDir, err := os.MkdirTemp("", "nut-sg-*")
	if err != nil {
		return nil, false, err
	}
	defer os.RemoveAll(tmpDir)

	tmpFile := filepath.Join(tmpDir, "snippet"+langToExt(lang))
	if err := os.WriteFile(tmpFile, []byte(snippet), 0o644); err != nil {
		return nil, false, err
	}

	matches, _, _, err := invokeAstGrep(bin, block, []string{tmpFile}, tmpDir)
	if err != nil {
		return nil, false, err
	}
	requireMode := strings.EqualFold(block.Field("mode"), "require") || block.Keyword == "require"
	if requireMode {
		if len(matches) == 0 {
			return []ir.Finding{{File: "<example>", Message: "Required AST pattern not found"}}, false, nil
		}
		return nil, false, nil
	}
	for _, m := range matches {
		firstLine := strings.SplitN(strings.TrimSpace(m.Text), "\n", 2)[0]
		findings = append(findings, ir.Finding{
			File:    "<example>",
			Line:    m.Range.Start.Line + 1,
			Message: fmt.Sprintf("AST pattern matched: %s", block.Field("pattern")),
			Snippet: firstLine,
		})
	}
	return findings, false, nil
}

func findAstGrepBinary() string {
	for _, name := range []string{"ast-grep", "sg"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func langToExt(lang string) string {
	switch strings.ToLower(lang) {
	case "go":
		return ".go"
	case "ts", "typescript":
		return ".ts"
	case "tsx":
		return ".tsx"
	case "js", "javascript":
		return ".js"
	case "jsx":
		return ".jsx"
	case "py", "python":
		return ".py"
	case "rs", "rust":
		return ".rs"
	case "java":
		return ".java"
	case "c":
		return ".c"
	case "cpp":
		return ".cpp"
	default:
		if lang == "" {
			return ".go"
		}
		return "." + strings.ToLower(lang)
	}
}

func invokeAstGrep(bin string, block ir.RawBlock, files []string, cwd string) ([]astGrepMatch, string, string, error) {
	ruleFile := block.Field("rule-file")
	cfgFile := block.Field("config")

	var args []string
	if ruleFile != "" {
		args = []string{"scan", "--rule", ruleFile, "--json=compact"}
	} else if cfgFile != "" {
		args = []string{"scan", "--config", cfgFile, "--json=compact"}
	} else {
		pattern := block.Field("pattern")
		if pattern == "" && len(block.Lines) > 0 {
			pattern = block.Lines[0]
		}
		if pattern == "" {
			return nil, "", "", fmt.Errorf("missing `pattern:`, `rule-file:`, or `config:` for ast-grep rule")
		}
		args = []string{"run", "--pattern", pattern, "--json=compact"}
		lang := block.Field("lang")
		if lang == "" {
			lang = block.Field("language")
		}
		if lang != "" {
			args = append(args, "--lang", lang)
		}
	}
	args = append(args, files...)

	cmdStr := bin + " " + strings.Join(args, " ")
	timeout := ParseDuration(block.Field("timeout"), 60*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = cwd
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, cmdStr, stderr.String(), fmt.Errorf("ast-grep timed out after %s", timeout)
	}
	out := strings.TrimSpace(stdout.String())
	if out == "" || out == "[]" {
		if err != nil && strings.TrimSpace(stderr.String()) != "" {
			return nil, cmdStr, stderr.String(), err
		}
		return nil, cmdStr, stderr.String(), nil
	}

	var matches []astGrepMatch
	if jerr := json.Unmarshal([]byte(out), &matches); jerr != nil {
		return nil, cmdStr, stderr.String(), fmt.Errorf("parse ast-grep json: %w", jerr)
	}
	return matches, cmdStr, stderr.String(), nil
}
