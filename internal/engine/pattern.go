package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

type compiledMatcher struct {
	raw     string
	literal string
	re      *regexp.Regexp
}

type commentSyntax struct {
	blockStar  bool
	lineTokens []string
	checkPre   bool
}

func RunPatternCheck(cwd string, block ir.RawBlock, files []string, guarantee ir.GuaranteeLevel) ir.CheckResult {
	start := time.Now()
	allowEmpty := block.HasFlag("allow-empty")

	explicit := append([]string{}, block.Fields["file"]...)
	explicit = append(explicit, block.Fields["exists"]...)
	if len(explicit) > 0 {
		files = explicit
	}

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
			Evidence:  ir.Evidence{Engine: "builtin:pattern", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
		}
	}

	forbid, require, err := collectMatchers(block)
	if err != nil {
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    ir.StatusError,
			Guarantee: guarantee,
			Summary:   fmt.Sprintf("Invalid pattern/regex: %v", err),
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence:  ir.Evidence{Engine: "builtin:pattern", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
		}
	}

	multiline := block.HasFlag("multiline")
	ignoreComments := block.HasFlag("ignore-comments")
	ignoreStrings := block.HasFlag("ignore-strings")
	commentRules := splitImportRules(block.Fields["comment-syntax"])
	remediation := block.Field("remediation")

	var findings []ir.Finding
	for _, rel := range files {
		full := filepath.Join(cwd, rel)
		data, err := os.ReadFile(full)
		if err != nil {
			findings = append(findings, ir.Finding{
				File:    rel,
				Message: fmt.Sprintf("Expected file does not exist or cannot be read: %s", rel),
			})
			continue
		}
		if len(forbid) == 0 && len(require) == 0 {
			continue
		}
		cs := resolveCommentSyntax(rel, commentRules)
		text := preprocessPatternTextWithSyntax(string(data), ignoreComments, ignoreStrings, cs)
		findings = append(findings, scanForbidden(rel, text, forbid, multiline, remediation)...)
		findings = append(findings, scanRequired(rel, text, require, remediation)...)
	}

	status := ir.StatusPass
	summary := fmt.Sprintf("Checked %d file(s), 0 violations", len(files))
	if len(findings) > 0 {
		status = ir.StatusFail
		summary = fmt.Sprintf("%d violation(s) across %d file(s)", len(findings), len(files))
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
			Engine:       "builtin:pattern",
			DurationMs:   float64(time.Since(start).Microseconds()) / 1000.0,
			CheckedFiles: len(files),
			Findings:     findings,
		},
	}
}

func TestPatternSnippet(block ir.RawBlock, file, snippet string) ([]ir.Finding, error) {
	forbid, require, err := collectMatchers(block)
	if err != nil {
		return nil, err
	}
	if file == "" {
		file = "<example>"
	}
	cs := resolveCommentSyntax(file, splitImportRules(block.Fields["comment-syntax"]))
	text := preprocessPatternTextWithSyntax(snippet, block.HasFlag("ignore-comments"), block.HasFlag("ignore-strings"), cs)
	remediation := block.Field("remediation")
	out := scanForbidden(file, text, forbid, block.HasFlag("multiline"), remediation)
	if len(require) > 0 {
		out = append(out, scanRequired(file, text, require, remediation)...)
	}
	return out, nil
}

func compileMatcher(expr string, forceRegex bool) (compiledMatcher, error) {
	if !forceRegex && strings.HasPrefix(expr, "/") && strings.LastIndex(expr, "/") > 0 {
		last := strings.LastIndex(expr, "/")
		body := expr[1:last]
		flags := expr[last+1:]
		if strings.Contains(flags, "i") {
			body = "(?i)" + body
		}
		if strings.Contains(flags, "m") {
			body = "(?m)" + body
		}
		if strings.Contains(flags, "s") {
			body = "(?s)" + body
		}
		re, err := regexp.Compile(body)
		if err != nil {
			return compiledMatcher{}, err
		}
		return compiledMatcher{raw: expr, re: re}, nil
	}
	if forceRegex {
		re, err := regexp.Compile(expr)
		if err != nil {
			return compiledMatcher{}, err
		}
		return compiledMatcher{raw: expr, re: re}, nil
	}
	return compiledMatcher{raw: expr, literal: expr}, nil
}

func (m compiledMatcher) matchAny(text string) bool {
	if m.re == nil {
		return strings.Contains(text, m.literal)
	}
	return m.re.MatchString(text)
}

func (m compiledMatcher) findCol(line string) int {
	if m.re == nil {
		return strings.Index(line, m.literal)
	}
	if loc := m.re.FindStringIndex(line); loc != nil {
		return loc[0]
	}
	return -1
}

func collectMatchers(block ir.RawBlock) ([]compiledMatcher, []compiledMatcher, error) {
	var forbid []compiledMatcher
	var require []compiledMatcher
	add := func(list *[]compiledMatcher, expr string, forceRegex bool) error {
		m, e := compileMatcher(expr, forceRegex)
		if e != nil {
			return e
		}
		*list = append(*list, m)
		return nil
	}

	for _, p := range block.Fields["forbid"] {
		if err := add(&forbid, p, false); err != nil {
			return nil, nil, err
		}
	}
	for _, p := range block.Fields["not-contains"] {
		if err := add(&forbid, p, false); err != nil {
			return nil, nil, err
		}
	}
	for _, p := range block.Fields["regex"] {
		var err error
		if block.Keyword == "require" {
			err = add(&require, p, true)
		} else {
			err = add(&forbid, p, true)
		}
		if err != nil {
			return nil, nil, err
		}
	}
	for _, p := range block.Fields["pattern"] {
		var err error
		if block.Keyword == "require" {
			err = add(&require, p, false)
		} else {
			err = add(&forbid, p, false)
		}
		if err != nil {
			return nil, nil, err
		}
	}
	for _, p := range block.Fields["contains"] {
		if err := add(&require, p, false); err != nil {
			return nil, nil, err
		}
	}
	for _, p := range block.Fields["require"] {
		if err := add(&require, p, false); err != nil {
			return nil, nil, err
		}
	}
	for _, line := range block.Lines {
		var err error
		if block.Keyword == "require" {
			err = add(&require, line, false)
		} else {
			err = add(&forbid, line, false)
		}
		if err != nil {
			return nil, nil, err
		}
	}
	return forbid, require, nil
}

func isHashPreprocessor(rest string) bool {
	for _, kw := range []string{"#!", "#include", "#import", "#define", "#undef", "#ifdef", "#ifndef", "#if ", "#elif", "#else", "#endif", "#pragma", "#error", "#warning"} {
		if strings.HasPrefix(rest, kw) {
			return true
		}
	}
	return false
}

func resolveCommentSyntax(rel string, explicit []string) commentSyntax {
	if len(explicit) > 0 {
		var cs commentSyntax
		for _, tok := range explicit {
			t := strings.TrimSpace(tok)
			if t == "" || strings.EqualFold(t, "none") {
				continue
			}
			if t == "/* */" || t == "/**/" || t == "/*" {
				cs.blockStar = true
				continue
			}
			cs.lineTokens = append(cs.lineTokens, t)
		}
		return cs
	}
	ext := strings.ToLower(filepath.Ext(rel))
	base := strings.ToLower(filepath.Base(rel))
	switch ext {
	case ".rs", ".swift", ".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".hpp", ".hxx", ".m", ".mm",
		".go", ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts",
		".java", ".kt", ".kts", ".cs", ".dart", ".scala", ".zig", ".v":
		return commentSyntax{blockStar: true, lineTokens: []string{"//"}}
	case ".php":
		return commentSyntax{blockStar: true, lineTokens: []string{"//", "#"}}
	case ".py", ".rb", ".sh", ".bash", ".zsh", ".yml", ".yaml", ".toml", ".ini", ".env", ".pl", ".r", ".ex", ".exs", ".tf", ".hcl":
		return commentSyntax{lineTokens: []string{"#"}}
	case ".sql":
		return commentSyntax{blockStar: true, lineTokens: []string{"--"}}
	case ".lua", ".hs", ".elm", ".ada":
		return commentSyntax{lineTokens: []string{"--"}}
	}
	if base == "dockerfile" || base == "makefile" || base == "gemfile" || base == "rakefile" {
		return commentSyntax{lineTokens: []string{"#"}}
	}
	return commentSyntax{blockStar: true, lineTokens: []string{"//", "#"}, checkPre: true}
}

func preprocessPatternTextWithSyntax(text string, ignoreComments, ignoreStrings bool, cs commentSyntax) string {
	if !ignoreComments && !ignoreStrings {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	n := len(text)
	for i := 0; i < n; i++ {
		if text[i] == '"' || text[i] == '\'' {
			q := text[i]
			if q == '\'' {
				hasClose := false
				for j := i + 1; j < n && text[j] != '\n'; j++ {
					if text[j] == '\\' && j+1 < n {
						j++
						continue
					}
					if text[j] == '\'' {
						hasClose = true
						break
					}
				}
				if !hasClose {
					b.WriteByte(q)
					continue
				}
			}
			b.WriteByte(q)
			i++
			for i < n && text[i] != q && text[i] != '\n' {
				if text[i] == '\\' && i+1 < n {
					if ignoreStrings {
						b.WriteString("  ")
					} else {
						b.WriteByte(text[i])
						b.WriteByte(text[i+1])
					}
					i += 2
					continue
				}
				if ignoreStrings {
					b.WriteByte(' ')
				} else {
					b.WriteByte(text[i])
				}
				i++
			}
			if i < n {
				b.WriteByte(text[i])
			}
			continue
		}
		if text[i] == '`' {
			b.WriteByte('`')
			i++
			for i < n && text[i] != '`' {
				if text[i] == '\n' {
					b.WriteByte('\n')
				} else if ignoreStrings {
					b.WriteByte(' ')
				} else {
					b.WriteByte(text[i])
				}
				i++
			}
			if i < n {
				b.WriteByte('`')
			}
			continue
		}
		if ignoreComments && cs.blockStar && i+1 < n && text[i] == '/' && text[i+1] == '*' {
			b.WriteString("  ")
			i += 2
			for i < n {
				if i+1 < n && text[i] == '*' && text[i+1] == '/' {
					b.WriteString("  ")
					i++
					break
				}
				if text[i] == '\n' {
					b.WriteByte('\n')
				} else {
					b.WriteByte(' ')
				}
				i++
			}
			continue
		}
		if ignoreComments && matchLineCommentPrefix(text[i:], cs) {
			for i < n && text[i] != '\n' {
				b.WriteByte(' ')
				i++
			}
			if i < n {
				b.WriteByte('\n')
			}
			continue
		}
		b.WriteByte(text[i])
	}
	return b.String()
}

func matchLineCommentPrefix(rest string, cs commentSyntax) bool {
	for _, tok := range cs.lineTokens {
		if strings.HasPrefix(rest, tok) {
			if tok == "#" && cs.checkPre && isHashPreprocessor(rest) {
				return false
			}
			return true
		}
	}
	return false
}

func scanForbidden(file, text string, matchers []compiledMatcher, multiline bool, remediation string) []ir.Finding {
	if len(matchers) == 0 {
		return nil
	}
	var findings []ir.Finding
	if multiline {
		for _, m := range matchers {
			if m.re == nil {
				if m.literal == "" {
					continue
				}
				offset := 0
				for {
					idx := strings.Index(text[offset:], m.literal)
					if idx < 0 {
						break
					}
					start := offset + idx
					line := strings.Count(text[:start], "\n") + 1
					matched := text[start : start+len(m.literal)]
					if nl := strings.IndexByte(matched, '\n'); nl >= 0 {
						matched = matched[:nl]
					}
					findings = append(findings, ir.Finding{
						File:        file,
						Line:        line,
						Message:     fmt.Sprintf("Forbidden multiline pattern matched: %s", m.raw),
						Snippet:     strings.TrimSpace(matched),
						Remediation: remediation,
					})
					offset = start + len(m.literal)
				}
				continue
			}
			for _, loc := range m.re.FindAllStringIndex(text, -1) {
				line := strings.Count(text[:loc[0]], "\n") + 1
				matched := text[loc[0]:loc[1]]
				if nl := strings.IndexByte(matched, '\n'); nl >= 0 {
					matched = matched[:nl]
				}
				findings = append(findings, ir.Finding{
					File:        file,
					Line:        line,
					Message:     fmt.Sprintf("Forbidden multiline pattern matched: %s", m.raw),
					Snippet:     strings.TrimSpace(matched),
					Remediation: remediation,
				})
			}
		}
		return findings
	}

	var active []compiledMatcher
	for _, m := range matchers {
		if m.matchAny(text) {
			active = append(active, m)
		}
	}
	if len(active) == 0 {
		return nil
	}

	lineNum := 0
	pos := 0
	n := len(text)
	for pos <= n {
		end := strings.IndexByte(text[pos:], '\n')
		var line string
		if end < 0 {
			line = text[pos:]
			pos = n + 1
		} else {
			line = text[pos : pos+end]
			pos += end + 1
		}
		lineNum++
		for _, m := range active {
			if col := m.findCol(line); col >= 0 {
				findings = append(findings, ir.Finding{
					File:        file,
					Line:        lineNum,
					Column:      col + 1,
					Message:     fmt.Sprintf("Forbidden pattern matched: %s", m.raw),
					Snippet:     strings.TrimSpace(line),
					Remediation: remediation,
				})
			}
		}
	}
	return findings
}

func scanRequired(file, text string, matchers []compiledMatcher, remediation string) []ir.Finding {
	if len(matchers) == 0 {
		return nil
	}
	var findings []ir.Finding
	for _, m := range matchers {
		if !m.matchAny(text) {
			findings = append(findings, ir.Finding{
				File:        file,
				Message:     fmt.Sprintf("Required pattern not found: %s", m.raw),
				Remediation: remediation,
			})
		}
	}
	return findings
}
