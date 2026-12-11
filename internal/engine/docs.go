package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/noponoponopo/nut/internal/ir"
)

var (
	reMDLink = regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)
	reHTMLID = regexp.MustCompile(`(?i)\b(?:id|name)=["']([^"']+)["']`)
)

func HasDocsRules(block ir.RawBlock) bool {
	return block.Keyword == "docs" ||
		block.HasFlag("check-links") ||
		len(block.Fields["breaking-change"]) > 0
}

func RunDocsCheck(cwd string, block ir.RawBlock, files []string, guarantee ir.GuaranteeLevel) ir.CheckResult {
	start := time.Now()
	if explicit := block.Fields["file"]; len(explicit) > 0 {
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
			Evidence:  ir.Evidence{Engine: "builtin:docs", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
		}
	}

	var findings []ir.Finding
	checkLinks := block.HasFlag("check-links")
	breakingBase := block.Field("breaking-change")
	var anchorCache map[string]map[string]bool
	var contentCache map[string]string
	if checkLinks {
		anchorCache = make(map[string]map[string]bool, len(files))
		contentCache = make(map[string]string, len(files))
	}

	for _, rel := range files {
		if checkLinks {
			full := filepath.Join(cwd, rel)
			content, ok := contentCache[full]
			if !ok {
				data, err := os.ReadFile(full)
				if err != nil {
					findings = append(findings, ir.Finding{File: rel, Message: fmt.Sprintf("Failed to read file: %v", err)})
					continue
				}
				content = string(data)
				contentCache[full] = content
			}
			findings = append(findings, checkMarkdownLinks(cwd, rel, full, content, anchorCache, contentCache)...)
		}
		if breakingBase != "" {
			findings = append(findings, checkBreakingChanges(cwd, rel, breakingBase)...)
		}
	}

	status := ir.StatusPass
	summary := fmt.Sprintf("Verified docs/contracts across %d file(s), 0 issues", len(files))
	if len(findings) > 0 {
		status = ir.StatusFail
		summary = fmt.Sprintf("%d docs/contract issue(s) across %d file(s)", len(findings), len(files))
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
			Engine:       "builtin:docs",
			DurationMs:   float64(time.Since(start).Microseconds()) / 1000.0,
			CheckedFiles: len(files),
			Findings:     findings,
		},
	}
}

func githubAnchorSlug(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range strings.ToLower(strings.TrimSpace(text)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte('-')
		}
	}
	return b.String()
}

func parseMDHeadingText(trimmed string) (string, bool) {
	if len(trimmed) < 3 || trimmed[0] != '#' {
		return "", false
	}
	level := 0
	for level < len(trimmed) && level < 6 && trimmed[level] == '#' {
		level++
	}
	if level >= len(trimmed) || (trimmed[level] != ' ' && trimmed[level] != '\t') {
		return "", false
	}
	rest := strings.TrimSpace(trimmed[level:])
	rest = strings.TrimRight(rest, "#")
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", false
	}
	return rest, true
}

func extractMarkdownAnchors(content string) map[string]bool {
	anchors := make(map[string]bool)
	counts := make(map[string]int)
	inFence := false
	pos := 0
	n := len(content)
	for pos <= n {
		end := strings.IndexByte(content[pos:], '\n')
		var line string
		if end < 0 {
			line = content[pos:]
			pos = n + 1
		} else {
			line = content[pos : pos+end]
			pos += end + 1
		}
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if headingText, ok := parseMDHeadingText(trimmed); ok {
			slug := githubAnchorSlug(headingText)
			if slug != "" {
				c := counts[slug]
				counts[slug] = c + 1
				if c == 0 {
					anchors[slug] = true
				} else {
					anchors[fmt.Sprintf("%s-%d", slug, c)] = true
				}
			}
		}
		if strings.IndexByte(line, '=') >= 0 {
			for _, m := range reHTMLID.FindAllStringSubmatch(line, -1) {
				if id := strings.ToLower(strings.TrimSpace(m[1])); id != "" {
					anchors[id] = true
				}
			}
		}
	}
	return anchors
}

func checkMarkdownLinks(cwd, rel, full, content string, anchorCache map[string]map[string]bool, contentCache map[string]string) []ir.Finding {
	if !strings.Contains(content, "](") {
		return nil
	}
	var findings []ir.Finding
	dir := filepath.Dir(full)
	var selfAnchors map[string]bool
	inFence := false
	lineNum := 0
	pos := 0
	n := len(content)
	for pos <= n {
		end := strings.IndexByte(content[pos:], '\n')
		var line string
		if end < 0 {
			line = content[pos:]
			pos = n + 1
		} else {
			line = content[pos : pos+end]
			pos += end + 1
		}
		lineNum++
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence || !strings.Contains(line, "](") {
			continue
		}
		for _, m := range reMDLink.FindAllStringSubmatch(line, -1) {
			rawTarget := strings.TrimSpace(m[1])

			if sp := strings.IndexAny(rawTarget, " \t"); sp >= 0 {
				rawTarget = rawTarget[:sp]
			}
			rawTarget = strings.Trim(rawTarget, "<>")
			if rawTarget == "" ||
				strings.HasPrefix(rawTarget, "http://") ||
				strings.HasPrefix(rawTarget, "https://") ||
				strings.HasPrefix(rawTarget, "mailto:") {
				continue
			}

			filePart, anchorPart, hasAnchor := strings.Cut(rawTarget, "#")
			anchorPart = strings.ToLower(strings.TrimSpace(anchorPart))

			if filePart == "" {
				if hasAnchor && anchorPart != "" {
					if selfAnchors == nil {
						if cached, ok := anchorCache[full]; ok {
							selfAnchors = cached
						} else {
							selfAnchors = extractMarkdownAnchors(content)
							anchorCache[full] = selfAnchors
						}
					}
					if !selfAnchors[anchorPart] {
						findings = append(findings, ir.Finding{
							File:    rel,
							Line:    lineNum,
							Message: fmt.Sprintf("Broken anchor link \"#%s\"", anchorPart),
							Snippet: trimmed,
						})
					}
				}
				continue
			}

			resolved := filepath.Join(dir, filePart)
			info, err := os.Stat(resolved)
			if err != nil {
				findings = append(findings, ir.Finding{
					File:    rel,
					Line:    lineNum,
					Message: fmt.Sprintf("Broken relative link %q", filePart),
					Snippet: trimmed,
				})
				continue
			}
			if hasAnchor && anchorPart != "" && !info.IsDir() {
				ext := strings.ToLower(filepath.Ext(resolved))
				if ext == ".md" || ext == ".nut" {
					targetAnchors, cached := anchorCache[resolved]
					if !cached {
						if tContent, ok := contentCache[resolved]; ok {
							targetAnchors = extractMarkdownAnchors(tContent)
						} else if data, rerr := os.ReadFile(resolved); rerr == nil {
							s := string(data)
							contentCache[resolved] = s
							targetAnchors = extractMarkdownAnchors(s)
						} else {
							targetAnchors = map[string]bool{}
						}
						anchorCache[resolved] = targetAnchors
					}
					if !targetAnchors[anchorPart] {
						findings = append(findings, ir.Finding{
							File:    rel,
							Line:    lineNum,
							Message: fmt.Sprintf("Broken anchor %q in linked file %q", "#"+anchorPart, filePart),
							Snippet: trimmed,
						})
					}
				}
			}
		}
	}
	return findings
}

func flattenKeys(prefix string, v any, out map[string]bool) {
	switch node := v.(type) {
	case map[string]any:
		for k, val := range node {
			p := k
			if prefix != "" {
				p = prefix + "." + k
			}
			out[p] = true
			flattenKeys(p, val, out)
		}
	}
}

func parseContractObject(rel string, data []byte) (any, error) {
	ext := strings.ToLower(filepath.Ext(rel))
	if ext == ".yaml" || ext == ".yml" {
		return ParseSimpleYAML(string(data))
	}
	var obj any
	if err := unmarshalJSONCBytes(data, &obj); err != nil {
		return nil, err
	}
	return obj, nil
}

func checkBreakingChanges(cwd, currentRel, baselineRel string) []ir.Finding {
	curBytes, err := os.ReadFile(filepath.Join(cwd, currentRel))
	if err != nil {
		return []ir.Finding{{File: currentRel, Message: fmt.Sprintf("Failed to read current contract: %v", err)}}
	}
	baseBytes, err := os.ReadFile(filepath.Join(cwd, baselineRel))
	if err != nil {
		return []ir.Finding{{File: baselineRel, Message: fmt.Sprintf("Failed to read baseline contract: %v", err)}}
	}
	curObj, err := parseContractObject(currentRel, curBytes)
	if err != nil {
		return []ir.Finding{{File: currentRel, Message: fmt.Sprintf("Invalid contract %s: %v", currentRel, err)}}
	}
	baseObj, err := parseContractObject(baselineRel, baseBytes)
	if err != nil {
		return []ir.Finding{{File: baselineRel, Message: fmt.Sprintf("Invalid contract %s: %v", baselineRel, err)}}
	}
	curKeys := make(map[string]bool)
	baseKeys := make(map[string]bool)
	flattenKeys("", curObj, curKeys)
	flattenKeys("", baseObj, baseKeys)

	var findings []ir.Finding
	for k := range baseKeys {
		if !curKeys[k] {
			findings = append(findings, ir.Finding{
				File:    currentRel,
				Message: fmt.Sprintf("Breaking change: contract key %q present in %s was removed", k, baselineRel),
			})
		}
	}
	return findings
}
