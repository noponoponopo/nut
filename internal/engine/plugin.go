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
	"strconv"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

type semgrepOutput struct {
	Results []struct {
		CheckID string `json:"check_id"`
		Path    string `json:"path"`
		Start   struct {
			Line int `json:"line"`
			Col  int `json:"col"`
		} `json:"start"`
		Extra struct {
			Message string `json:"message"`
			Lines   string `json:"lines"`
		} `json:"extra"`
	} `json:"results"`
}

func RunSemgrepCheck(cwd string, block ir.RawBlock, files []string, guarantee ir.GuaranteeLevel) ir.CheckResult {
	start := time.Now()
	bin, err := exec.LookPath("semgrep")
	if err != nil {
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusUnsupported,
			Guarantee: guarantee,
			Summary:   "Engine `semgrep` is not installed on PATH.",
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence:  ir.Evidence{Engine: "adapter:semgrep", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
		}
	}

	args := []string{"scan", "--json", "--quiet"}
	if cfg := block.Field("config"); cfg != "" {
		args = append(args, "--config", cfg)
	} else if pat := block.Field("pattern"); pat != "" {
		args = append(args, "-e", pat)
		if lang := block.Field("lang"); lang != "" {
			args = append(args, "--lang", lang)
		}
	} else if len(block.Lines) > 0 {
		args = append(args, "-e", block.Lines[0])
		if lang := block.Field("lang"); lang != "" {
			args = append(args, "--lang", lang)
		}
	} else {
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusError,
			Guarantee: guarantee,
			Summary:   "Semgrep rule requires `pattern:` or `config:`.",
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence:  ir.Evidence{Engine: "adapter:semgrep", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
		}
	}

	if len(files) == 0 && !block.HasFlag("allow-empty") && block.Target != "" {
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusInconclusive,
			Guarantee: guarantee,
			Summary:   fmt.Sprintf("No files matched target %q. Fail-closed as INCONCLUSIVE.", block.Target),
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence:  ir.Evidence{Engine: "adapter:semgrep", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
		}
	}
	args = append(args, files...)

	timeout := ParseDuration(block.Field("timeout"), 120*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = cwd
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	dur := float64(time.Since(start).Microseconds()) / 1000.0
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusError,
			Guarantee: guarantee,
			Summary:   fmt.Sprintf("semgrep timed out after %s", timeout),
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence:  ir.Evidence{Engine: "adapter:semgrep", Command: "semgrep " + strings.Join(args, " "), DurationMs: dur, Stderr: stderr.String()},
		}
	}

	var parsed semgrepOutput
	if jerr := json.Unmarshal(stdout.Bytes(), &parsed); jerr != nil || (runErr != nil && len(parsed.Results) == 0) {
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusError,
			Guarantee: guarantee,
			Summary:   fmt.Sprintf("semgrep execution failed: %v", runErr),
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence: ir.Evidence{
				Engine:     "adapter:semgrep",
				Command:    "semgrep " + strings.Join(args, " "),
				DurationMs: dur,
				Stderr:     stderr.String(),
			},
		}
	}

	remediation := block.Field("remediation")
	findings := make([]ir.Finding, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		msg := r.Extra.Message
		if msg == "" {
			msg = fmt.Sprintf("Semgrep rule matched: %s", r.CheckID)
		}
		findings = append(findings, ir.Finding{
			RuleID:      r.CheckID,
			File:        r.Path,
			Line:        r.Start.Line,
			Column:      r.Start.Col,
			Message:     msg,
			Snippet:     strings.TrimSpace(r.Extra.Lines),
			Remediation: remediation,
		})
	}

	status := ir.StatusPass
	summary := fmt.Sprintf("semgrep checked %d file(s), 0 findings", len(files))
	if len(findings) > 0 {
		status = ir.StatusFail
		summary = fmt.Sprintf("semgrep found %d violation(s)", len(findings))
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
			Engine:       "adapter:semgrep",
			Command:      "semgrep " + strings.Join(args, " "),
			DurationMs:   dur,
			CheckedFiles: len(files),
			Findings:     findings,
		},
	}
}

func TestSemgrepSnippet(block ir.RawBlock, fileName, snippet string) ([]ir.Finding, bool, error) {
	if _, err := exec.LookPath("semgrep"); err != nil {
		return nil, true, nil
	}
	tmpDir, err := os.MkdirTemp("", "nut-semgrep-*")
	if err != nil {
		return nil, false, err
	}
	defer os.RemoveAll(tmpDir)
	if fileName == "" {
		fileName = "snippet" + langToExt(block.Field("lang"))
	}
	tmpFile := filepath.Join(tmpDir, filepath.Base(fileName))
	if err := os.WriteFile(tmpFile, []byte(snippet), 0o644); err != nil {
		return nil, false, err
	}
	res := RunSemgrepCheck(tmpDir, block, []string{filepath.Base(tmpFile)}, ir.GuaranteeStatic)
	if res.Status == ir.StatusError {
		return nil, false, fmt.Errorf("%s", res.Summary)
	}
	return res.Evidence.Findings, false, nil
}

func RenderCustomEngineCommand(template string, block ir.RawBlock, files []string) (string, func()) {
	quotedFiles := make([]string, len(files))
	for i, f := range files {
		quotedFiles[i] = shellQuote(f)
	}
	cleanup := func() {}
	out := template
	if strings.Contains(out, "{{files-file}}") {
		if f, err := os.CreateTemp("", "nut-files-*.txt"); err == nil {
			_, _ = f.WriteString(strings.Join(files, "\n") + "\n")
			_ = f.Close()
			out = strings.ReplaceAll(out, "{{files-file}}", shellQuote(f.Name()))
			cleanup = func() { _ = os.Remove(f.Name()) }
		}
	}
	out = strings.ReplaceAll(out, "{{files}}", strings.Join(quotedFiles, " "))
	out = strings.ReplaceAll(out, "{{target}}", block.Target)
	out = strings.ReplaceAll(out, "{{name}}", block.Name)
	out = strings.ReplaceAll(out, "{{body}}", strings.TrimSpace(block.Body))
	for k, vals := range block.Fields {
		if len(vals) > 0 {
			out = strings.ReplaceAll(out, "{{"+k+"}}", vals[0])
		}
	}
	return out, cleanup
}

func ParseStructuredPluginFindings(format, stdout string) ([]ir.Finding, bool) {
	stdout = strings.TrimSpace(stdout)
	if stdout == "" {
		return nil, false
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json":
		var list []ir.Finding
		if err := json.Unmarshal([]byte(stdout), &list); err == nil {
			return list, true
		}
		var wrapped struct {
			Findings []ir.Finding `json:"findings"`
		}
		if err := json.Unmarshal([]byte(stdout), &wrapped); err == nil {
			return wrapped.Findings, true
		}
	case "sarif":
		var sarif struct {
			Runs []struct {
				Results []struct {
					RuleID  string `json:"ruleId"`
					Message struct {
						Text string `json:"text"`
					} `json:"message"`
					Locations []struct {
						PhysicalLocation struct {
							ArtifactLocation struct {
								URI string `json:"uri"`
							} `json:"artifactLocation"`
							Region struct {
								StartLine   int `json:"startLine"`
								StartColumn int `json:"startColumn"`
							} `json:"region"`
						} `json:"physicalLocation"`
					} `json:"locations"`
				} `json:"results"`
			} `json:"runs"`
		}
		if err := json.Unmarshal([]byte(stdout), &sarif); err == nil {
			var out []ir.Finding
			for _, run := range sarif.Runs {
				for _, r := range run.Results {
					f := ir.Finding{RuleID: r.RuleID, Message: r.Message.Text}
					if len(r.Locations) > 0 {
						loc := r.Locations[0].PhysicalLocation
						f.File = loc.ArtifactLocation.URI
						f.Line = loc.Region.StartLine
						f.Column = loc.Region.StartColumn
					}
					out = append(out, f)
				}
			}
			return out, true
		}
	case "lines":
		var out []ir.Finding
		for _, line := range strings.Split(stdout, "\n") {
			parts := strings.SplitN(strings.TrimSpace(line), ":", 4)
			if len(parts) >= 3 {
				ln, _ := strconv.Atoi(parts[1])
				if len(parts) == 4 {
					col, _ := strconv.Atoi(parts[2])
					out = append(out, ir.Finding{File: parts[0], Line: ln, Column: col, Message: strings.TrimSpace(parts[3])})
				} else {
					out = append(out, ir.Finding{File: parts[0], Line: ln, Message: strings.TrimSpace(parts[2])})
				}
			}
		}
		return out, len(out) > 0
	}
	return nil, false
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
