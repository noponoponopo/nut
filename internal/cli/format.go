package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/noponoponopo/nut/internal/ir"
)

func useColor() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func badge(status ir.Status, color bool) string {
	if !color {
		return fmt.Sprintf("[%s]", status)
	}
	switch status {
	case ir.StatusPass:
		return "\x1b[32m[PASS]\x1b[0m"
	case ir.StatusWarn:
		return "\x1b[33m[WARN]\x1b[0m"
	case ir.StatusSkipped:
		return "\x1b[2m[SKIPPED]\x1b[0m"
	case ir.StatusFail:
		return "\x1b[31m[FAIL]\x1b[0m"
	case ir.StatusError:
		return "\x1b[31;1m[ERROR]\x1b[0m"
	case ir.StatusUnsupported, ir.StatusIncomparable:
		return "\x1b[33m[" + string(status) + "]\x1b[0m"
	default:
		return "\x1b[33m[INCONCLUSIVE]\x1b[0m"
	}
}

func dim(s string, color bool) string {
	if !color {
		return s
	}
	return "\x1b[2m" + s + "\x1b[0m"
}

func bold(s string, color bool) string {
	if !color {
		return s
	}
	return "\x1b[1m" + s + "\x1b[0m"
}

func printReportWithFormat(w io.Writer, report ir.RunReport, format string, asJSON bool, verbose ...bool) int {
	if asJSON {
		format = "json"
	}
	isVerbose := len(verbose) > 0 && verbose[0]
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(os.Stderr, "error writing JSON report: %v\n", err)
			return 2
		}
	case "sarif":
		PrintSARIF(w, report)
	case "junit":
		PrintJUnit(w, report)
	case "github", "gha":
		PrintGitHubActions(w, report)
	default:
		printTextReport(w, report, isVerbose)
	}
	return ir.StatusExitCode(report.Overall)
}

func printTextReport(w io.Writer, report ir.RunReport, verbose bool) {
	color := useColor()

	if len(report.Checks) > 0 {
		fmt.Fprintln(w, bold("Checks", color))
		for _, c := range report.Checks {
			tags := fmt.Sprintf("[%s · %s]", c.Guarantee, c.Evidence.Engine)
			if c.Cached {
				tags += " (cached)"
			}
			if c.Flaky {
				tags += " (flaky)"
			}
			fmt.Fprintf(w, "  %s %-24s %s %s\n",
				badge(c.Status, color),
				c.Name,
				dim(tags, color),
				dim(fmt.Sprintf("(%.1fms)", c.Evidence.DurationMs), color),
			)
			if c.Status != ir.StatusPass && c.Status != ir.StatusSkipped {
				fmt.Fprintf(w, "      %s\n", c.Summary)
				if c.Narrative != "" {
					firstLine := strings.SplitN(c.Narrative, "\n", 2)[0]
					fmt.Fprintf(w, "      %s %s\n", dim("why:", color), firstLine)
				}
				limit := len(c.Evidence.Findings)
				if !verbose && limit > 8 {
					limit = 8
				}
				for i := 0; i < limit; i++ {
					f := c.Evidence.Findings[i]
					loc := ""
					if f.File != "" {
						loc = f.File
						if f.Line > 0 {
							loc = fmt.Sprintf("%s:%d", f.File, f.Line)
						}
						loc += " — "
					}
					fmt.Fprintf(w, "      - %s%s\n", loc, f.Message)
					if f.Snippet != "" {
						fmt.Fprintf(w, "        %s\n", dim(f.Snippet, color))
					}
					if f.Remediation != "" {
						fmt.Fprintf(w, "        %s %s\n", dim("fix:", color), f.Remediation)
					}
				}
				if len(c.Evidence.Findings) > limit {
					fmt.Fprintf(w, "      %s\n", dim(fmt.Sprintf("... and %d more (use --verbose to show all)", len(c.Evidence.Findings)-limit), color))
				}
			}
		}
	}

	if len(report.SelfTests) > 0 {
		fmt.Fprintln(w, bold("Self-Tests", color))
		for _, s := range report.SelfTests {
			fmt.Fprintf(w, "  %s %-24s %s\n", badge(s.Status, color), s.Name, dim(s.Summary, color))
		}
	}

	if len(report.Metrics) > 0 {
		fmt.Fprintln(w, bold("Metrics", color))
		for _, m := range report.Metrics {
			if m.Status == ir.StatusPass {
				extra := ""
				if len(m.Samples) > 1 {
					extra = dim(fmt.Sprintf(" (min %.2f / med %.2f / p95 %.2f / max %.2f / cv %.3f)", m.Min, m.Median, m.P95, m.Max, m.CV), color)
				}
				fmt.Fprintf(w, "  %s %-24s %.2f %s%s\n", badge(m.Status, color), m.Name, m.Value, m.Unit, extra)
			} else {
				fmt.Fprintf(w, "  %s %-24s %s\n", badge(m.Status, color), m.Name, m.Error)
			}
		}
	}

	if len(report.Evaluations) > 0 {
		fmt.Fprintln(w, bold("Evaluations", color))
		for _, e := range report.Evaluations {
			fmt.Fprintf(w, "  %s %-24s %s\n", badge(e.Status, color), e.Name, e.Summary)
			for _, d := range e.Details {
				fmt.Fprintf(w, "      %s %s — %s\n", badge(d.Status, color), d.Expression, d.Message)
			}
		}
	}

	if len(report.Ratchet) > 0 {
		fmt.Fprintln(w, bold("Ratchet", color))
		for _, r := range report.Ratchet {
			fmt.Fprintf(w, "  %s %-24s %s\n", badge(r.Status, color), r.Name, r.Summary)
			for _, f := range r.Evidence.Findings {
				fmt.Fprintf(w, "      - %s\n", f.Message)
			}
		}
	}

	fmt.Fprintf(w, "\n%s %s %s\n",
		bold("Overall:", color),
		badge(report.Overall, color),
		dim(fmt.Sprintf("(%.1fms, %d spec file(s))", report.DurationMs, len(report.SpecFiles)), color),
	)
}
