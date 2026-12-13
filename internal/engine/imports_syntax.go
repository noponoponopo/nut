package engine

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

type ImportCheckOptions struct {
	Syntaxes map[string]ir.RawBlock
}

type compiledImportSyntax struct {
	patterns []*regexp.Regexp
	runTmpl  string
	timeout  time.Duration
}

func compileImportSyntaxes(block ir.RawBlock, all map[string]ir.RawBlock) ([]compiledImportSyntax, error) {
	var selected []ir.RawBlock
	refs := splitImportRules(block.Fields["import-syntax"])
	if len(refs) > 0 {
		for _, ref := range refs {
			key := strings.ToLower(strings.TrimSpace(ref))
			sb, ok := all[key]
			if !ok {
				return nil, fmt.Errorf("unknown import-syntax %q", ref)
			}
			selected = append(selected, sb)
		}
	} else if len(all) > 0 {
		names := make([]string, 0, len(all))
		for k := range all {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			selected = append(selected, all[k])
		}
	}

	var out []compiledImportSyntax
	for _, sb := range selected {
		cs, err := compileSingleImportSyntax(sb)
		if err != nil {
			return nil, fmt.Errorf("import-syntax %q: %w", sb.Name, err)
		}
		if len(cs.patterns) > 0 || cs.runTmpl != "" {
			out = append(out, cs)
		}
	}

	inline := append([]string(nil), block.Fields["match"]...)
	inline = append(inline, block.Fields["regex"]...)
	if len(inline) > 0 {
		cs := compiledImportSyntax{}
		for _, raw := range inline {
			re, err := compileImportRegex(raw)
			if err != nil {
				return nil, fmt.Errorf("invalid import match %q: %w", raw, err)
			}
			cs.patterns = append(cs.patterns, re)
		}
		out = append(out, cs)
	}
	return out, nil
}

func compileSingleImportSyntax(sb ir.RawBlock) (compiledImportSyntax, error) {
	cs := compiledImportSyntax{
		timeout: ParseDuration(sb.Field("timeout"), 15*time.Second),
	}
	cmd := sb.Field("run")
	if cmd == "" {
		cmd = sb.Field("cmd")
	}
	if cmd == "" {
		cmd = sb.Field("command")
	}
	cs.runTmpl = strings.TrimSpace(cmd)

	raws := append([]string(nil), sb.Fields["match"]...)
	raws = append(raws, sb.Fields["regex"]...)
	raws = append(raws, sb.Fields["pattern"]...)
	raws = append(raws, sb.Lines...)
	for _, raw := range raws {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		re, err := compileImportRegex(raw)
		if err != nil {
			return cs, err
		}
		cs.patterns = append(cs.patterns, re)
	}
	return cs, nil
}

func compileImportRegex(raw string) (*regexp.Regexp, error) {
	expr := strings.TrimSpace(raw)
	if strings.HasPrefix(expr, "/") && strings.LastIndex(expr, "/") > 0 {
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
		expr = body
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, err
	}
	if re.NumSubexp() < 1 {
		return nil, fmt.Errorf("regex %q must contain at least one capture group for the import specifier", raw)
	}
	return re, nil
}

func extractCustomImports(cwd, rel, text string, syntaxes []compiledImportSyntax) ([]ExtractedImport, error) {
	if len(syntaxes) == 0 {
		return nil, nil
	}
	cleaned := stripImportComments(text, resolveCommentSyntax(rel, nil))
	var out []ExtractedImport
	seen := make(map[importSeenKey]bool)
	add := func(spec string, line int, snippet string) {
		spec = strings.TrimSpace(spec)
		if spec == "" {
			return
		}
		k := importSeenKey{line: line, spec: spec}
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, ExtractedImport{Specifier: spec, Line: line, Snippet: snippet})
	}

	for _, cs := range syntaxes {
		for _, re := range cs.patterns {
			line, prev := 1, 0
			for _, loc := range re.FindAllStringSubmatchIndex(cleaned, -1) {
				if loc[2] < 0 {
					continue
				}
				spec := cleaned[loc[2]:loc[3]]
				line += strings.Count(cleaned[prev:loc[0]], "\n")
				prev = loc[0]
				matched := cleaned[loc[0]:loc[1]]
				if nl := strings.IndexByte(matched, '\n'); nl >= 0 {
					matched = matched[:nl]
				}
				add(spec, line, strings.TrimSpace(matched))
			}
		}
		if cs.runTmpl != "" {
			specs, err := runImportExtractorCommand(cwd, rel, cs.runTmpl, cs.timeout)
			if err != nil {
				return out, err
			}
			for _, spec := range specs {
				add(spec, 1, spec)
			}
		}
	}
	return out, nil
}

func runImportExtractorCommand(cwd, rel, tmpl string, timeout time.Duration) ([]string, error) {
	file, err := filepath.Abs(filepath.Join(cwd, rel))
	if err != nil {
		return nil, err
	}
	rel = filepath.FromSlash(rel)
	fileArg, relArg := shellQuote(file), shellQuote(rel)
	if runtime.GOOS == "windows" {
		fileArg, relArg = `"%NUT_IMPORT_FILE%"`, `"%NUT_IMPORT_REL%"`
	}
	rendered := strings.NewReplacer("{{file}}", fileArg, "{{rel}}", relArg).Replace(tmpl)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := ShellCommandContext(ctx, rendered)
	cmd.Dir = cwd
	if runtime.GOOS == "windows" {
		cmd.Env = append(cmd.Environ(), "NUT_IMPORT_FILE="+file, "NUT_IMPORT_REL="+rel)
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := RunShellCommand(cmd); err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var specs []string
	for _, line := range strings.Split(stdout.String(), "\n") {
		if s := strings.TrimSpace(line); s != "" {
			specs = append(specs, s)
		}
	}
	return specs, nil
}

func mergeExtractedImports(base, extra []ExtractedImport) []ExtractedImport {
	if len(extra) == 0 {
		return base
	}
	seen := make(map[importSeenKey]bool, len(base)+len(extra))
	for _, im := range base {
		seen[importSeenKey{line: im.Line, spec: im.Specifier}] = true
	}
	out := append([]ExtractedImport(nil), base...)
	for _, im := range extra {
		k := importSeenKey{line: im.Line, spec: im.Specifier}
		if !seen[k] {
			seen[k] = true
			out = append(out, im)
		}
	}
	return out
}
