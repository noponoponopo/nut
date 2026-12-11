package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/noponoponopo/nut/internal/glob"
	"github.com/noponoponopo/nut/internal/ir"
)

type headingEntry struct {
	level int
	text  string
}

func ParseMarkdown(file, content string) ir.NutSpec {
	spec := ir.NutSpec{
		Files: []string{file},
	}

	normalized := content
	if strings.Contains(normalized, "\r\n") {
		normalized = strings.ReplaceAll(normalized, "\r\n", "\n")
	}
	rawLines := strings.Split(normalized, "\n")

	var headings []headingEntry
	var currentHPath []string
	var narrative []string
	var autoCounts map[string]int
	currentHeadingIdx := -1

	for i := 0; i < len(rawLines); i++ {
		line := rawLines[i]

		if level, text, ok := parseHeadingLine(line); ok {
			for len(headings) > 0 && headings[len(headings)-1].level >= level {
				headings = headings[:len(headings)-1]
			}
			headings = append(headings, headingEntry{level: level, text: text})
			hPath := make([]string, len(headings))
			for idx, h := range headings {
				hPath[idx] = h.text
			}
			currentHPath = hPath
			spec.Headings = append(spec.Headings, ir.HeadingSection{
				File: file,
				Line: i + 1,
				Path: hPath,
			})
			currentHeadingIdx = len(spec.Headings) - 1
			narrative = narrative[:0]
			continue
		}

		if fenceChar, fenceLen, info, ok := parseFenceLine(line); ok {
			startLine := i + 1
			bodyStart := i + 1
			i++
			closed := false
			for i < len(rawLines) {
				if isClosingFence(rawLines[i], fenceChar, fenceLen) {
					closed = true
					break
				}
				i++
			}
			bodyLines := rawLines[bodyStart:i]
			endLine := i + 1

			if !closed {
				spec.Diagnostics = append(spec.Diagnostics, ir.ParseDiagnostic{
					File:     file,
					Line:     startLine,
					Severity: "error",
					Message:  fmt.Sprintf("Unclosed fenced code block starting at line %d", startLine),
				})
			}

			if isNutFenceInfo(info) {
				rest := strings.TrimSpace(info[4:])
				hdr := parseHeader(rest)
				if hdr == nil {
					spec.Diagnostics = append(spec.Diagnostics, ir.ParseDiagnostic{
						File:     file,
						Line:     startLine,
						Severity: "error",
						Message:  fmt.Sprintf("Unknown nut block header %q", info),
					})
					continue
				}
				if len(hdr.unknownTokens) > 0 {
					spec.Diagnostics = append(spec.Diagnostics, ir.ParseDiagnostic{
						File:     file,
						Line:     startLine,
						Severity: "error",
						Message:  fmt.Sprintf("Unrecognized token(s) in nut block header %q: %s", info, strings.Join(hdr.unknownTokens, ", ")),
					})
				}

				fields, lines, effectiveBody := parseBody(hdr.category, hdr.keyword, bodyLines)

				name := hdr.name
				if name == "" && hdr.category == ir.CategoryExample && hdr.exampleTarget != "" {
					expect := hdr.exampleExpect
					if expect == "" {
						expect = "case"
					}
					base := "example-" + expect + "-" + hdr.exampleTarget
					if autoCounts == nil {
						autoCounts = make(map[string]int)
					}
					autoCounts[base]++
					if autoCounts[base] == 1 {
						name = base
					} else {
						name = fmt.Sprintf("%s-%d", base, autoCounts[base])
					}
				}
				if name == "" {
					base := hdr.keyword
					if len(headings) > 0 {
						if slug := slugifyHeading(headings[len(headings)-1].text); slug != "" {
							base = slug
						}
					}
					if autoCounts == nil {
						autoCounts = make(map[string]int)
					}
					autoCounts[base]++
					if autoCounts[base] == 1 {
						name = base
					} else {
						name = fmt.Sprintf("%s-%d", base, autoCounts[base])
					}
				}

				var narr string
				if len(narrative) == 1 {
					narr = strings.TrimSpace(narrative[0])
				} else if len(narrative) > 1 {
					narr = strings.TrimSpace(strings.Join(narrative, "\n"))
				}

				blk := ir.RawBlock{
					Category:      hdr.category,
					Keyword:       hdr.keyword,
					Name:          name,
					Target:        firstNonEmpty(hdr.target, firstField(fields, "in", "on", "target")),
					Extends:       firstNonEmpty(hdr.extends, firstField(fields, "extend", "extends", "from")),
					Via:           firstNonEmpty(hdr.via, firstField(fields, "via", "engine")),
					OutputPath:    firstNonEmpty(hdr.outputPath, firstField(fields, "to", "output")),
					ExampleExpect: hdr.exampleExpect,
					ExampleTarget: hdr.exampleTarget,
					Flags:         hdr.flags,
					Body:          effectiveBody,
					Fields:        fields,
					Lines:         lines,
					Location: ir.SourceLocation{
						File:        file,
						Line:        startLine,
						EndLine:     endLine,
						HeadingPath: currentHPath,
						Narrative:   narr,
					},
				}
				if len(blk.Fields["matrix"]) == 0 {
					spec.Blocks = append(spec.Blocks, blk)
					if currentHeadingIdx >= 0 {
						spec.Headings[currentHeadingIdx].BlockCount++
					}
				} else {
					expanded, mDiags := expandMatrixBlock(blk)
					spec.Diagnostics = append(spec.Diagnostics, mDiags...)
					spec.Blocks = append(spec.Blocks, expanded...)
					if currentHeadingIdx >= 0 {
						spec.Headings[currentHeadingIdx].BlockCount += len(expanded)
					}
				}
			}
			continue
		}

		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if len(narrative) > 0 && narrative[len(narrative)-1] != "" {
				narrative = append(narrative, "")
			}
		} else if !strings.HasPrefix(trimmed, "<!--") {
			if currentHeadingIdx >= 0 {
				spec.Headings[currentHeadingIdx].HasProse = true
			}
			narrative = append(narrative, trimmed)
			if len(narrative) > 12 {
				narrative = narrative[len(narrative)-12:]
			}
		}
	}

	return spec
}

func LoadSpecs(paths []string) (ir.NutSpec, error) {
	merged := ir.NutSpec{}
	visited := make(map[string]bool)

	var loadOne func(specPath string) error
	loadOne = func(specPath string) error {
		clean := filepath.Clean(specPath)
		abs, err := filepath.Abs(clean)
		if err != nil {
			abs = clean
		}
		if visited[abs] {
			return nil
		}
		visited[abs] = true

		data, err := os.ReadFile(clean)
		if err != nil {
			return fmt.Errorf("read spec %s: %w", specPath, err)
		}
		displayPath := filepath.ToSlash(clean)
		s := ParseMarkdown(displayPath, string(data))
		merged.Files = append(merged.Files, displayPath)
		merged.Headings = append(merged.Headings, s.Headings...)
		merged.Diagnostics = append(merged.Diagnostics, s.Diagnostics...)

		baseDir := filepath.Dir(clean)
		for _, b := range s.Blocks {
			if b.Category != ir.CategoryInclude {
				merged.Blocks = append(merged.Blocks, b)
				continue
			}
			var refs []string
			if b.Name != "" && b.Name != b.Keyword {
				if strings.ContainsAny(b.Name, "/.*?") || strings.HasSuffix(b.Name, ".md") || strings.HasSuffix(b.Name, ".nut") {
					refs = append(refs, b.Name)
				}
			}
			refs = append(refs, b.Fields["file"]...)
			refs = append(refs, b.Fields["include"]...)
			refs = append(refs, b.Lines...)
			for _, r := range refs {
				r = strings.TrimSpace(r)
				if r == "" || strings.HasPrefix(r, "#") {
					continue
				}
				if strings.ContainsAny(r, "*?{[") {
					matches, err := glob.ScanFiles(baseDir, []string{r}, nil)
					if err != nil {
						return fmt.Errorf("include glob %q in %s: %w", r, displayPath, err)
					}
					if len(matches) == 0 {
						merged.Diagnostics = append(merged.Diagnostics, ir.ParseDiagnostic{
							File:     displayPath,
							Line:     b.Location.Line,
							Severity: "error",
							Message:  fmt.Sprintf("include pattern %q matched 0 files", r),
						})
						continue
					}
					for _, m := range matches {
						if err := loadOne(filepath.Join(baseDir, m)); err != nil {
							return err
						}
					}
				} else {
					target := r
					if !filepath.IsAbs(target) {
						target = filepath.Join(baseDir, target)
					}
					if err := loadOne(target); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}

	for _, p := range paths {
		if err := loadOne(p); err != nil {
			return merged, err
		}
	}
	return merged, nil
}

func parseHeadingLine(line string) (int, string, bool) {
	if len(line) < 3 || line[0] != '#' {
		return 0, "", false
	}
	level := 0
	for level < len(line) && level < 6 && line[level] == '#' {
		level++
	}
	if level >= len(line) || (line[level] != ' ' && line[level] != '\t') {
		return 0, "", false
	}
	rest := strings.TrimSpace(line[level:])
	rest = strings.TrimRight(rest, "#")
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return 0, "", false
	}
	return level, rest, true
}

func parseFenceLine(line string) (byte, int, string, bool) {
	i := 0
	n := len(line)
	for i < n && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	if n-i < 3 {
		return 0, 0, "", false
	}
	ch := line[i]
	if ch != '`' && ch != '~' {
		return 0, 0, "", false
	}
	start := i
	for i < n && line[i] == ch {
		i++
	}
	fenceLen := i - start
	if fenceLen < 3 {
		return 0, 0, "", false
	}
	return ch, fenceLen, strings.TrimSpace(line[i:]), true
}

func isClosingFence(line string, fenceChar byte, fenceLen int) bool {
	s := strings.TrimSpace(line)
	if len(s) < fenceLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] != fenceChar {
			return false
		}
	}
	return true
}

func isNutFenceInfo(info string) bool {
	if len(info) < 4 {
		return false
	}
	if info[3] != ' ' && info[3] != '\t' {
		return false
	}
	return (info[0] == 'n' || info[0] == 'N') &&
		(info[1] == 'u' || info[1] == 'U') &&
		(info[2] == 't' || info[2] == 'T')
}

func parseKVLine(trimmed string) (string, string, bool) {
	colon := strings.IndexByte(trimmed, ':')
	if colon <= 0 {
		return "", "", false
	}
	keyPart := strings.TrimRight(trimmed[:colon], " \t")
	if len(keyPart) == 0 {
		return "", "", false
	}
	c0 := keyPart[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= 'A' && c0 <= 'Z')) {
		return "", "", false
	}
	for i := 1; i < len(keyPart); i++ {
		c := keyPart[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == ' ' || c == '_' || c == '-') {
			return "", "", false
		}
	}
	return keyPart, strings.TrimSpace(trimmed[colon+1:]), true
}

func parseBody(cat ir.BlockCategory, keyword string, rawLines []string) (map[string][]string, []string, string) {
	if cat == ir.CategoryExample {
		fields := make(map[string][]string)
		idx := 0
		for idx < len(rawLines) && strings.TrimSpace(rawLines[idx]) == "" {
			idx++
		}
		if idx < len(rawLines) {
			trimmed := strings.TrimSpace(rawLines[idx])
			if strings.HasPrefix(trimmed, "file:") {
				val := strings.TrimSpace(trimmed[5:])
				fields["file"] = []string{val}
				rawLines = rawLines[idx+1:]
			}
		}
		linesCopy := append([]string(nil), rawLines...)
		return fields, linesCopy, strings.Join(linesCopy, "\n")
	}

	if cat == ir.CategoryEnforce {
		fields := make(map[string][]string)
		var lines []string
		idx := 0
		for idx < len(rawLines) {
			trimmed := strings.TrimSpace(rawLines[idx])
			if trimmed == "" {
				if len(fields) > 0 {
					idx++
				}
				break
			}
			if rawKeyPart, val, ok := parseKVLine(trimmed); ok {
				rawKey := strings.ToLower(rawKeyPart)
				if enforceMetaKeys[rawKey] {
					key := strings.ReplaceAll(rawKey, " ", "-")
					fields[key] = append(fields[key], val)
					idx++
					continue
				}
			}
			break
		}
		contentLines := rawLines[idx:]
		for _, ln := range contentLines {
			if t := strings.TrimSpace(ln); t != "" {
				lines = append(lines, t)
			}
		}
		return fields, lines, strings.Join(contentLines, "\n")
	}

	fields := make(map[string][]string)
	var lines []string
	for i := 0; i < len(rawLines); i++ {
		raw := rawLines[i]
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if trimmed[0] == '#' && keyword != "forbid" {
			continue
		}

		if rawKeyPart, val, ok := parseKVLine(trimmed); ok {
			rawKey := strings.ToLower(rawKeyPart)
			if knownFieldKeys[rawKey] {
				key := strings.ReplaceAll(rawKey, " ", "-")
				if val == "|" {
					var multi []string
					baseIndent := -1
					for i+1 < len(rawLines) {
						next := rawLines[i+1]
						if strings.TrimSpace(next) == "" {
							multi = append(multi, "")
							i++
							continue
						}
						indent := len(next) - len(strings.TrimLeft(next, " \t"))
						if indent == 0 {
							break
						}
						if baseIndent < 0 {
							baseIndent = indent
						}
						cut := baseIndent
						if indent < cut {
							cut = indent
						}
						multi = append(multi, next[cut:])
						i++
					}
					fields[key] = append(fields[key], strings.TrimRight(strings.Join(multi, "\n"), "\n"))
					continue
				}
				fields[key] = append(fields[key], val)
				continue
			}
		}

		lines = append(lines, trimmed)
	}
	return fields, lines, strings.Join(rawLines, "\n")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func firstField(fields map[string][]string, keys ...string) string {
	for _, k := range keys {
		if vals := fields[k]; len(vals) > 0 && vals[0] != "" {
			return vals[0]
		}
	}
	return ""
}
