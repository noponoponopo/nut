package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/noponoponopo/nut/internal/ir"
)

const (
	weaveStartMarker   = "<!-- nut:status -->"
	weaveEndMarker     = "<!-- /nut:status -->"
	checksStartMarker  = "<!-- nut:checks -->"
	checksEndMarker    = "<!-- /nut:checks -->"
	metricsStartMarker = "<!-- nut:metrics -->"
	metricsEndMarker   = "<!-- /nut:metrics -->"
)

var reBlockMarker = regexp.MustCompile(`(?s)<!-- nut:block:([a-zA-Z0-9_.-]+) -->.*?<!-- /nut:block:([a-zA-Z0-9_.-]+) -->`)

func WeaveReport(cwd string, report ir.RunReport) ([]string, error) {
	var updated []string

	for _, rel := range report.SpecFiles {
		full := filepath.Join(cwd, rel)
		data, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		orig := string(data)
		content := orig
		modified := false

		startIdx := strings.Index(content, weaveStartMarker)
		endIdx := strings.Index(content, weaveEndMarker)
		if startIdx >= 0 && endIdx > startIdx {
			existing := content[startIdx : endIdx+len(weaveEndMarker)]
			rendered := renderMergedStatusMarkdown(existing, report)
			content = content[:startIdx] + rendered + content[endIdx+len(weaveEndMarker):]
			modified = true
		}

		if newContent, blkChanged := applyBlockMarkers(content, report); blkChanged {
			content = newContent
			modified = true
		}

		if modified {
			if content != orig {
				if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
					return updated, err
				}
			}
			updated = append(updated, rel)
		}
	}

	if len(updated) == 0 {
		outRel := filepath.Join(".nut", "report.md")
		outFull := filepath.Join(cwd, outRel)
		if err := os.MkdirAll(filepath.Dir(outFull), 0o755); err != nil {
			return nil, err
		}
		doc := "# nut Verification Report\n\n" + renderMergedStatusMarkdown("", report) + "\n"
		if err := os.WriteFile(outFull, []byte(doc), 0o644); err != nil {
			return nil, err
		}
		updated = append(updated, filepath.ToSlash(outRel))
	}

	return updated, nil
}

func extractBetween(content, start, end string) string {
	si := strings.Index(content, start)
	if si < 0 {
		return ""
	}
	ei := strings.Index(content[si:], end)
	if ei < 0 {
		return ""
	}
	return content[si : si+ei+len(end)]
}

func renderChecksSection(report ir.RunReport) string {
	var b strings.Builder
	b.Grow(128 + len(report.Checks)*96)
	b.WriteString(checksStartMarker + "\n")
	if len(report.Checks) > 0 {
		b.WriteString("| Check | Status | Guarantee | Engine | Summary |\n")
		b.WriteString("| --- | --- | --- | --- | --- |\n")
		for _, c := range report.Checks {
			summary := c.Summary
			if strings.IndexByte(summary, '|') >= 0 {
				summary = strings.ReplaceAll(summary, "|", "\\|")
			}
			fmt.Fprintf(&b, "| `%s` | **%s** | `%s` | `%s` | %s |\n",
				c.Name, c.Status, c.Guarantee, c.Evidence.Engine, summary)
		}
		b.WriteByte('\n')
	}
	if len(report.SelfTests) > 0 {
		pass := 0
		for _, st := range report.SelfTests {
			if st.Status == ir.StatusPass {
				pass++
			}
		}
		fmt.Fprintf(&b, "- **Self-Tests**: %d / %d passed\n", pass, len(report.SelfTests))
	}
	b.WriteString(checksEndMarker)
	return b.String()
}

func renderMetricsSection(report ir.RunReport) string {
	var b strings.Builder
	b.Grow(128 + len(report.Metrics)*80)
	b.WriteString(metricsStartMarker + "\n")
	if len(report.Metrics) > 0 {
		b.WriteString("| Metric | Value | Median / P95 | Status |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		for _, m := range report.Metrics {
			stats := "-"
			if len(m.Samples) > 1 {
				stats = fmt.Sprintf("%.2f / %.2f %s (CV %.2f)", m.Median, m.P95, m.Unit, m.CV)
			}
			fmt.Fprintf(&b, "| `%s` | **%.2f %s** | %s | `%s` |\n",
				m.Name, m.Value, m.Unit, stats, m.Status)
		}
		b.WriteByte('\n')
	}
	if len(report.Evaluations) > 0 {
		for _, e := range report.Evaluations {
			fmt.Fprintf(&b, "- **Evaluate `%s`** (`%s`): %s\n", e.Name, e.Status, e.Summary)
		}
	}
	b.WriteString(metricsEndMarker)
	return b.String()
}

func renderMergedStatusMarkdown(existingStatus string, report ir.RunReport) string {
	var checksSec, metricsSec string
	if len(report.Checks) > 0 || len(report.SelfTests) > 0 {
		checksSec = renderChecksSection(report)
	} else {
		checksSec = extractBetween(existingStatus, checksStartMarker, checksEndMarker)
	}

	if len(report.Metrics) > 0 || len(report.Evaluations) > 0 {
		metricsSec = renderMetricsSection(report)
	} else {
		metricsSec = extractBetween(existingStatus, metricsStartMarker, metricsEndMarker)
	}

	var b strings.Builder
	b.Grow(len(checksSec) + len(metricsSec) + 128)
	b.WriteString(weaveStartMarker + "\n")
	fmt.Fprintf(&b, "> **nut status**: `%s` | updated: `%s` | duration: `%.1fms`\n\n",
		report.Overall, report.Timestamp, report.DurationMs)
	if checksSec != "" {
		b.WriteString(checksSec)
		b.WriteString("\n\n")
	}
	if metricsSec != "" {
		b.WriteString(metricsSec)
		b.WriteByte('\n')
	}
	b.WriteString(weaveEndMarker)
	return b.String()
}

func applyBlockMarkers(content string, report ir.RunReport) (string, bool) {
	if !strings.Contains(content, "<!-- nut:block:") {
		return content, false
	}
	byName := make(map[string]string, len(report.Checks)+len(report.Metrics))
	for _, c := range report.Checks {
		byName[c.Name] = fmt.Sprintf("`%s`: **%s** (`%s`, %s)", c.Name, c.Status, c.Guarantee, c.Summary)
	}
	for _, m := range report.Metrics {
		byName[m.Name] = fmt.Sprintf("`%s`: **%.2f %s** (`%s`)", m.Name, m.Value, m.Unit, m.Status)
	}
	changed := false
	updated := reBlockMarker.ReplaceAllStringFunc(content, func(match string) string {
		m := reBlockMarker.FindStringSubmatch(match)
		if len(m) < 3 || m[1] != m[2] {
			return match
		}
		if summary, ok := byName[m[1]]; ok {
			changed = true
			return fmt.Sprintf("<!-- nut:block:%s -->\n%s\n<!-- /nut:block:%s -->", m[1], summary, m[1])
		}
		return match
	})
	return updated, changed
}
