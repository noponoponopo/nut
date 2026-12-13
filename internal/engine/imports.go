package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/glob"
	"github.com/noponoponopo/nut/internal/ir"
)

type ExtractedImport struct {
	Specifier string
	Line      int
	Snippet   string
}

type importSeenKey struct {
	line int
	spec string
}

var (
	reESImport      = regexp.MustCompile(`\b(?:import|export)\s+(?:type\s+)?(?:.*?\s+from\s+)?["']([^"']+)["']`)
	reMultiESImport = regexp.MustCompile(`(?s)\b(?:import|export)\s+(?:type\s+)?\{[^}]*\}\s*from\s*["']([^"']+)["']`)
	reDynamicImport = regexp.MustCompile(`\bimport\s*\(\s*["']([^"']+)["']\s*\)`)
	reCJSImport     = regexp.MustCompile(`\b(?:require|require_relative|import)\s*(?:\(\s*|\s+)["']([^"']+)["']`)
	reCSSImport     = regexp.MustCompile(`^\s*@(?:import|use|forward)\s+["']([^"']+)["']`)
	reGoImport      = regexp.MustCompile(`^\s*(?:import\s+)?(?:[a-zA-Z_][a-zA-Z0-9_]*\s+|\.\s+|_\s+)?"([^"]+)"`)
	rePyFrom        = regexp.MustCompile(`^\s*from\s+([a-zA-Z0-9_.]+)\s+import\b`)
	rePyImport      = regexp.MustCompile(`^\s*import\s+([a-zA-Z0-9_.]+)(?:\s|$|,|;)`)
	reRustUse       = regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?use\s+([a-zA-Z0-9_:]+)\s*;`)
	reCInclude      = regexp.MustCompile(`^\s*#(?:include|import)\s+[<"]([^>"]+)[>"]`)
	reUsingNS       = regexp.MustCompile(`^\s*(?:global\s+)?using\s+(?:static\s+)?([a-zA-Z0-9_.]+)\s*;`)
	rePHPUse        = regexp.MustCompile(`^\s*use\s+([a-zA-Z0-9_\\]+)(?:\s+as\s+[a-zA-Z0-9_]+)?\s*;`)
	reElixir        = regexp.MustCompile(`^\s*(?:alias|import|use)\s+([A-Z][a-zA-Z0-9_.]*)`)
	reDockerFrom    = regexp.MustCompile(`(?i)^\s*FROM\s+(?:--platform=\S+\s+)?([^\s]+)`)
	reTFSource      = regexp.MustCompile(`^\s*source\s*=\s*"([^"]+)"`)
)

func StripCommentsPreservingLines(src string) string {
	return stripImportComments(src, commentSyntax{blockStar: true, lineTokens: []string{"//"}})
}

func ExtractImports(text string) []ExtractedImport {
	cleaned := StripCommentsPreservingLines(text)
	var imports []ExtractedImport
	var seen map[importSeenKey]bool

	add := func(spec string, line int, snippet string) {
		if seen == nil {
			seen = make(map[importSeenKey]bool, 8)
		}
		key := importSeenKey{line: line, spec: spec}
		if seen[key] {
			return
		}
		seen[key] = true
		imports = append(imports, ExtractedImport{Specifier: spec, Line: line, Snippet: snippet})
	}

	if hasMultilineBraceFrom(cleaned) {
		for _, loc := range reMultiESImport.FindAllStringSubmatchIndex(cleaned, -1) {
			spec := cleaned[loc[2]:loc[3]]
			line := strings.Count(cleaned[:loc[0]], "\n") + 1
			matched := cleaned[loc[0]:loc[1]]
			if nl := strings.IndexByte(matched, '\n'); nl >= 0 {
				matched = matched[:nl]
			}
			add(spec, line, strings.TrimSpace(matched))
		}
	}

	if strings.Contains(cleaned, "import(") || strings.Contains(cleaned, "import (") {
		for _, loc := range reDynamicImport.FindAllStringSubmatchIndex(cleaned, -1) {
			spec := cleaned[loc[2]:loc[3]]
			line := strings.Count(cleaned[:loc[0]], "\n") + 1
			add(spec, line, fmt.Sprintf("import(%q)", spec))
		}
	}

	inGoImportBlock := false
	lineNum := 0
	pos := 0
	n := len(cleaned)
	for pos <= n {
		end := strings.IndexByte(cleaned[pos:], '\n')
		var raw string
		if end < 0 {
			raw = cleaned[pos:]
			pos = n + 1
		} else {
			raw = cleaned[pos : pos+end]
			pos += end + 1
		}
		lineNum++

		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		c0 := trimmed[0]
		if c0 == '*' || (c0 == '/' && len(trimmed) > 1 && trimmed[1] == '/') {
			continue
		}
		if c0 == '#' && !strings.HasPrefix(trimmed, "#include") && !strings.HasPrefix(trimmed, "#import") {
			continue
		}

		if inGoImportBlock {
			if c0 == ')' {
				inGoImportBlock = false
				continue
			}
			if spec, ok := extractGoImportLine(trimmed); ok {
				add(spec, lineNum, trimmed)
			}
			continue
		}

		if c0 == 'i' && (strings.HasPrefix(trimmed, "import (") || trimmed == "import(") {
			inGoImportBlock = true
			continue
		}

		if c0 == 'i' && (strings.HasPrefix(trimmed, "import \"") ||
			(strings.HasPrefix(trimmed, "import ") && strings.IndexByte(trimmed, '"') >= 0 && !strings.Contains(trimmed, "from") && strings.IndexByte(trimmed, ';') < 0)) {
			if spec, ok := extractGoImportLine(trimmed); ok {
				add(spec, lineNum, trimmed)
				continue
			}
		}

		if spec, ok := matchLineImport(raw, trimmed); ok {
			add(spec, lineNum, trimmed)
		}
	}
	return imports
}

func RunImportCheck(cwd string, block ir.RawBlock, files []string, guarantee ir.GuaranteeLevel) ir.CheckResult {
	return RunImportCheckWithOptions(cwd, block, files, guarantee, ImportCheckOptions{})
}

func RunImportCheckWithOptions(cwd string, block ir.RawBlock, files []string, guarantee ir.GuaranteeLevel, opts ImportCheckOptions) ir.CheckResult {
	start := time.Now()
	customSyntaxes, err := compileImportSyntaxes(block, opts.Syntaxes)
	if err != nil || len(files) == 0 {
		status := ir.StatusInconclusive
		summary := fmt.Sprintf("No files matched target %q. Fail-closed as INCONCLUSIVE.", block.Target)
		if err != nil {
			status, summary = ir.StatusError, err.Error()
		} else if block.HasFlag("allow-empty") {
			status, summary = ir.StatusPass, "No target files matched (allow-empty)"
		}
		return ir.CheckResult{
			Name:      block.Name,
			Category:  block.Category,
			Status:    status,
			Guarantee: guarantee,
			Summary:   summary,
			Narrative: block.Location.Narrative,
			Location:  block.Location,
			Evidence:  ir.Evidence{Engine: "builtin:imports", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
		}
	}

	aliases := loadTSConfigAliases(cwd)
	forbidden, allowed := getImportRules(block)
	noCycles := block.HasFlag("no-cycles")
	trans := splitImportRules(block.Fields["forbid-transitive-import"])
	entrypoints := append(splitImportRules(block.Fields["entrypoint"]), splitImportRules(block.Fields["forbid-internal-import"])...)
	needGraph := noCycles || len(trans) > 0 || len(entrypoints) > 0

	var findings []ir.Finding
	var preExtracted map[string][]ExtractedImport
	var extractErr error
	if needGraph {
		preExtracted = make(map[string][]ExtractedImport, len(files))
	}

	for _, rel := range files {
		data, err := os.ReadFile(filepath.Join(cwd, rel))
		if err != nil {
			findings = append(findings, ir.Finding{File: rel, Message: fmt.Sprintf("Failed to read file: %v", err)})
			continue
		}
		src := string(data)
		imps := ExtractImports(src)
		if len(customSyntaxes) > 0 {
			custom, err := extractCustomImports(cwd, rel, src, customSyntaxes)
			if err != nil {
				extractErr = fmt.Errorf("%s: import-syntax command failed: %w", rel, err)
				break
			}
			imps = mergeExtractedImports(imps, custom)
		}
		if preExtracted != nil {
			norm := rel
			if os.PathSeparator != '/' {
				norm = filepath.ToSlash(rel)
			}
			preExtracted[norm] = imps
		}
		if len(forbidden) > 0 || len(allowed) > 0 {
			findings = append(findings, checkExtractedImports(rel, imps, forbidden, allowed, aliases)...)
		}
	}

	if needGraph && extractErr == nil {
		resolver := newImportResolver(files, aliases, splitImportRules(block.Fields["root"]))
		if noCycles || len(trans) > 0 {
			graph := buildDepGraph(cwd, files, preExtracted, resolver)
			if noCycles {
				findings = append(findings, DetectCycles(graph)...)
			}
			if len(trans) > 0 {
				findings = append(findings, CheckTransitiveForbidden(graph, trans)...)
			}
		}
		if len(entrypoints) > 0 {
			findings = append(findings, checkEntrypointBoundariesFromImports(cwd, files, entrypoints, preExtracted, resolver)...)
		}
	}

	status := ir.StatusPass
	summary := fmt.Sprintf("Verified imports across %d file(s), 0 violations", len(files))
	if extractErr != nil {
		status = ir.StatusError
		summary = extractErr.Error()
	} else if len(findings) > 0 {
		status = ir.StatusFail
		summary = fmt.Sprintf("%d import boundary violation(s) in %d file(s)", len(findings), len(files))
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
			Engine:       "builtin:imports",
			DurationMs:   float64(time.Since(start).Microseconds()) / 1000.0,
			CheckedFiles: len(files),
			Findings:     findings,
		},
	}
}

func TestImportSnippet(block ir.RawBlock, snippet string) []ir.Finding {
	forbidden, allowed := getImportRules(block)
	return checkExtractedImports("<example>", ExtractImports(snippet), forbidden, allowed, nil)
}

func stripImportComments(src string, syntax commentSyntax) string {
	if !needsCommentStrip(src, syntax) {
		return src
	}
	var b strings.Builder
	b.Grow(len(src))
	n := len(src)
	for i := 0; i < n; i++ {
		if matchLineCommentPrefix(src[i:], syntax) {
			for i < n && src[i] != '\n' {
				b.WriteByte(' ')
				i++
			}
			if i < n {
				b.WriteByte('\n')
			}
			continue
		}
		if syntax.blockStar && i+1 < n && src[i] == '/' && src[i+1] == '*' {
			b.WriteString("  ")
			i += 2
			for i < n {
				if i+1 < n && src[i] == '*' && src[i+1] == '/' {
					b.WriteString("  ")
					i++
					break
				}
				if src[i] == '\n' {
					b.WriteByte('\n')
				} else {
					b.WriteByte(' ')
				}
				i++
			}
			continue
		}
		if i+2 < n && ((src[i] == '"' && src[i+1] == '"' && src[i+2] == '"') ||
			(src[i] == '\'' && src[i+1] == '\'' && src[i+2] == '\'')) {
			q := src[i]
			b.WriteString("   ")
			i += 3
			for i < n {
				if src[i] == '\\' && i+1 < n {
					if src[i+1] == '\n' {
						b.WriteString(" \n")
					} else {
						b.WriteString("  ")
					}
					i += 2
					continue
				}
				if i+2 < n && src[i] == q && src[i+1] == q && src[i+2] == q {
					b.WriteString("   ")
					i += 2
					break
				}
				if src[i] == '\n' {
					b.WriteByte('\n')
				} else {
					b.WriteByte(' ')
				}
				i++
			}
			continue
		}
		if src[i] == '"' || src[i] == '\'' {
			q := src[i]
			if q == '\'' {
				hasClose := false
				for j := i + 1; j < n && src[j] != '\n'; j++ {
					if src[j] == '\\' && j+1 < n {
						j++
						continue
					}
					if src[j] == '\'' {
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
			for i < n && src[i] != q && src[i] != '\n' {
				if src[i] == '\\' && i+1 < n {
					b.WriteByte(src[i])
					b.WriteByte(src[i+1])
					i += 2
					continue
				}
				b.WriteByte(src[i])
				i++
			}
			if i < n {
				b.WriteByte(src[i])
			}
			continue
		}
		if src[i] == '`' {
			b.WriteByte(' ')
			i++
			for i < n && src[i] != '`' {
				if src[i] == '\n' {
					b.WriteByte('\n')
				} else {
					b.WriteByte(' ')
				}
				i++
			}
			if i < n {
				b.WriteByte(' ')
			}
			continue
		}
		b.WriteByte(src[i])
	}
	return b.String()
}

func needsCommentStrip(src string, syntax commentSyntax) bool {
	for _, token := range syntax.lineTokens {
		if strings.Contains(src, token) {
			return true
		}
	}
	return (syntax.blockStar && strings.Contains(src, "/*")) ||
		strings.Contains(src, "`") ||
		strings.Contains(src, `"""`) ||
		strings.Contains(src, `'''`)
}

func splitImportRules(vals []string) []string {
	var out []string
	for _, v := range vals {
		for _, part := range strings.Split(v, ",") {
			p := strings.TrimSpace(part)
			if p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func matchesImportRule(specifier, pattern string) bool {
	if specifier == pattern {
		return true
	}
	if strings.ContainsAny(pattern, "*?") {
		if glob.Match(pattern, specifier) {
			return true
		}
	}
	for _, sep := range []string{"/", ".", "::", `\`} {
		if strings.HasPrefix(specifier, pattern+sep) {
			return true
		}
	}
	return false
}

func getImportRules(block ir.RawBlock) ([]string, []string) {
	var forbidden []string
	var allowed []string
	forbidden = append(forbidden, splitImportRules(block.Fields["forbid-import"])...)
	forbidden = append(forbidden, splitImportRules(block.Fields["no-import"])...)
	allowed = append(allowed, splitImportRules(block.Fields["allow-import"])...)
	return forbidden, allowed
}

func checkExtractedImports(file string, imps []ExtractedImport, forbidden, allowed []string, aliases map[string][]string) []ir.Finding {
	var findings []ir.Finding
	for _, imp := range imps {
		candidates := []string{imp.Specifier}
		for _, resolved := range resolveSpecifierPaths(file, imp.Specifier, aliases) {
			if resolved != "" && resolved != imp.Specifier {
				candidates = append(candidates, resolved)
			}
		}
		for _, rule := range forbidden {
			matched := false
			for _, c := range candidates {
				if matchesImportRule(c, rule) {
					matched = true
					break
				}
			}
			if matched {
				findings = append(findings, ir.Finding{
					File:    file,
					Line:    imp.Line,
					Message: fmt.Sprintf("Forbidden import %q (matches %q)", imp.Specifier, rule),
					Snippet: imp.snippetOrSpec(),
				})
			}
		}
		if len(allowed) > 0 {
			ok := false
			for _, rule := range allowed {
				for _, c := range candidates {
					if matchesImportRule(c, rule) {
						ok = true
						break
					}
				}
				if ok {
					break
				}
			}
			if !ok {
				findings = append(findings, ir.Finding{
					File:    file,
					Line:    imp.Line,
					Message: fmt.Sprintf("Import %q is not in allowed list: %s", imp.Specifier, strings.Join(allowed, ", ")),
					Snippet: imp.snippetOrSpec(),
				})
			}
		}
	}
	return findings
}

func (e ExtractedImport) snippetOrSpec() string {
	if e.Snippet != "" {
		return e.Snippet
	}
	return e.Specifier
}
