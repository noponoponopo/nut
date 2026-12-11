package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

var reSizeLimit = regexp.MustCompile(`(?i)^([\d.]+)\s*(B|KB|MB|GB)?$`)

func HasStructuredRules(block ir.RawBlock) bool {
	return len(block.Fields["json"]) > 0 ||
		len(block.Fields["yaml"]) > 0 ||
		len(block.Fields["toml"]) > 0 ||
		len(block.Fields["ini"]) > 0 ||
		len(block.Fields["env-file"]) > 0 ||
		len(block.Fields["csv"]) > 0 ||
		len(block.Fields["schema"]) > 0 ||
		len(block.Fields["max-lines"]) > 0 ||
		len(block.Fields["max-size"]) > 0 ||
		len(block.Fields["max-files"]) > 0
}

func RunStructuredCheck(cwd string, block ir.RawBlock, files []string, guarantee ir.GuaranteeLevel) ir.CheckResult {
	start := time.Now()
	allowEmpty := block.HasFlag("allow-empty")

	explicit := append([]string{}, block.Fields["file"]...)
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
			Evidence:  ir.Evidence{Engine: "builtin:structured", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
		}
	}

	var findings []ir.Finding

	if mfStr := block.Field("max-files"); mfStr != "" {
		limit, err := strconv.Atoi(strings.TrimSpace(mfStr))
		if err != nil {
			return structuredError(block, guarantee, start, fmt.Sprintf("invalid max-files %q", mfStr))
		}
		if len(files) > limit {
			findings = append(findings, ir.Finding{
				Message: fmt.Sprintf("Matched %d files, exceeding max-files limit of %d", len(files), limit),
			})
		}
	}

	maxLines := -1
	if mlStr := block.Field("max-lines"); mlStr != "" {
		n, err := strconv.Atoi(strings.TrimSpace(mlStr))
		if err != nil {
			return structuredError(block, guarantee, start, fmt.Sprintf("invalid max-lines %q", mlStr))
		}
		maxLines = n
	}

	var maxSize int64 = -1
	if msStr := block.Field("max-size"); msStr != "" {
		sz, err := parseByteSize(msStr)
		if err != nil {
			return structuredError(block, guarantee, start, err.Error())
		}
		maxSize = sz
	}

	asserts := collectStructuredAsserts(block)
	schemaPath := block.Field("schema")
	var schemaObj any
	if schemaPath != "" {
		sBytes, err := os.ReadFile(filepath.Join(cwd, schemaPath))
		if err != nil {
			return structuredError(block, guarantee, start, fmt.Sprintf("failed to read schema %q: %v", schemaPath, err))
		}
		if err := unmarshalJSONCBytes(sBytes, &schemaObj); err != nil {
			return structuredError(block, guarantee, start, fmt.Sprintf("invalid schema JSON %q: %v", schemaPath, err))
		}
	}

	for _, rel := range files {
		full := filepath.Join(cwd, rel)
		info, err := os.Stat(full)
		if err != nil {
			findings = append(findings, ir.Finding{File: rel, Message: fmt.Sprintf("File not found: %s", rel)})
			continue
		}
		if maxSize >= 0 && info.Size() > maxSize {
			findings = append(findings, ir.Finding{
				File:    rel,
				Message: fmt.Sprintf("File size %d bytes exceeds max-size %d bytes", info.Size(), maxSize),
			})
		}

		if maxLines >= 0 || len(asserts) > 0 || schemaObj != nil {
			data, err := os.ReadFile(full)
			if err != nil {
				findings = append(findings, ir.Finding{File: rel, Message: fmt.Sprintf("Failed to read: %v", err)})
				continue
			}
			if maxLines >= 0 {
				lineCount := countLines(data)
				if lineCount > maxLines {
					findings = append(findings, ir.Finding{
						File:    rel,
						Message: fmt.Sprintf("Line count %d exceeds max-lines %d", lineCount, maxLines),
					})
				}
			}
			if len(asserts) > 0 || schemaObj != nil {
				parsed, err := parseStructuredFile(rel, data, block)
				if err != nil {
					findings = append(findings, ir.Finding{File: rel, Message: fmt.Sprintf("Structured parse error: %v", err)})
					continue
				}
				for _, expr := range asserts {
					if f := evaluateJSONAssertion(rel, parsed, expr); f != nil {
						findings = append(findings, *f)
					}
				}
				if schemaObj != nil {
					for _, serr := range ValidateSimpleJSONSchema(parsed, schemaObj, "$") {
						findings = append(findings, ir.Finding{File: rel, Message: "Schema violation: " + serr})
					}
				}
			}
		}
	}

	status := ir.StatusPass
	summary := fmt.Sprintf("Checked %d file(s), 0 structural violations", len(files))
	if len(findings) > 0 {
		status = ir.StatusFail
		summary = fmt.Sprintf("%d structural violation(s) across %d file(s)", len(findings), len(files))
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
			Engine:       "builtin:structured",
			DurationMs:   float64(time.Since(start).Microseconds()) / 1000.0,
			CheckedFiles: len(files),
			Findings:     findings,
		},
	}
}

func TestStructuredSnippet(block ir.RawBlock, snippet string) ([]ir.Finding, error) {
	var findings []ir.Finding
	if mlStr := block.Field("max-lines"); mlStr != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(mlStr)); err == nil {
			lines := countLinesString(snippet)
			if lines > n {
				findings = append(findings, ir.Finding{File: "<example>", Message: fmt.Sprintf("Line count %d exceeds max-lines %d", lines, n)})
			}
		}
	}
	asserts := collectStructuredAsserts(block)
	if len(asserts) > 0 {
		parsed, err := parseStructuredString("<example>", snippet, block)
		if err != nil {
			return nil, err
		}
		for _, expr := range asserts {
			if f := evaluateJSONAssertion("<example>", parsed, expr); f != nil {
				findings = append(findings, *f)
			}
		}
	}
	return findings, nil
}

func parseByteSize(raw string) (int64, error) {
	m := reSizeLimit.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return 0, fmt.Errorf("invalid byte size %q (expected e.g. 500KB, 2MB, 1024B)", raw)
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, err
	}
	switch strings.ToUpper(m[2]) {
	case "KB":
		v *= 1024
	case "MB":
		v *= 1024 * 1024
	case "GB":
		v *= 1024 * 1024 * 1024
	}
	return int64(v), nil
}

func parseStructAssert(expr string) (string, string, string, bool) {
	s := strings.TrimSpace(expr)
	if s == "" {
		return "", "", "", false
	}
	i := 0
	for i < len(s) {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '.' || c == '*' || c == '#' || c == '-' {
			i++
			continue
		}
		break
	}
	if i == 0 {
		return "", "", "", false
	}
	path := s[:i]
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i >= len(s) {
		return "", "", "", false
	}
	var op string
	rest := s[i:]
	switch {
	case strings.HasPrefix(rest, "=="):
		op = "=="
	case strings.HasPrefix(rest, "!="):
		op = "!="
	case strings.HasPrefix(rest, "<="):
		op = "<="
	case strings.HasPrefix(rest, ">="):
		op = ">="
	case strings.HasPrefix(rest, "contains"):
		op = "contains"
	case rest[0] == '<':
		op = "<"
	case rest[0] == '>':
		op = ">"
	default:
		return "", "", "", false
	}
	want := strings.TrimSpace(rest[len(op):])
	if want == "" {
		return "", "", "", false
	}
	return path, op, trimQuotes(want), true
}

func lookupStructuredSingle(root any, path string) (any, bool) {
	cur := root
	for len(path) > 0 {
		var seg string
		if dot := strings.IndexByte(path, '.'); dot >= 0 {
			seg = path[:dot]
			path = path[dot+1:]
		} else {
			seg = path
			path = ""
		}
		if seg == "#" {
			switch node := cur.(type) {
			case []any:
				return float64(len(node)), true
			case map[string]any:
				return float64(len(node)), true
			case string:
				return float64(len(node)), true
			default:
				return nil, false
			}
		}
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[seg]
			if !ok {
				return nil, false
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

func lookupStructuredPaths(root any, path string) ([]any, bool) {
	segs := strings.Split(path, ".")
	return walkSegments(root, segs)
}

func walkSegments(cur any, segs []string) ([]any, bool) {
	if len(segs) == 0 {
		return []any{cur}, true
	}
	seg := segs[0]
	rest := segs[1:]

	if seg == "#" {
		switch node := cur.(type) {
		case []any:
			return []any{float64(len(node))}, true
		case map[string]any:
			return []any{float64(len(node))}, true
		case string:
			return []any{float64(len(node))}, true
		default:
			return nil, false
		}
	}

	if seg == "*" {
		switch node := cur.(type) {
		case []any:
			if len(node) == 0 {
				return nil, false
			}
			var out []any
			allFound := true
			for _, elem := range node {
				vals, ok := walkSegments(elem, rest)
				if !ok {
					allFound = false
				}
				out = append(out, vals...)
			}
			return out, allFound && len(out) > 0
		case map[string]any:
			if len(node) == 0 {
				return nil, false
			}
			var out []any
			allFound := true
			for _, elem := range node {
				vals, ok := walkSegments(elem, rest)
				if !ok {
					allFound = false
				}
				out = append(out, vals...)
			}
			return out, allFound && len(out) > 0
		default:
			return nil, false
		}
	}

	switch node := cur.(type) {
	case map[string]any:
		next, ok := node[seg]
		if !ok {
			return nil, false
		}
		return walkSegments(next, rest)
	case []any:
		idx, err := strconv.Atoi(seg)
		if err != nil || idx < 0 || idx >= len(node) {
			return nil, false
		}
		return walkSegments(node[idx], rest)
	default:
		return nil, false
	}
}

func stringifyJSONVal(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case nil:
		return "null"
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

func evaluateSingleVal(file, path, op, wantRaw string, actual any) *ir.Finding {
	if op == "contains" {
		switch a := actual.(type) {
		case []any:
			for _, item := range a {
				if stringifyJSONVal(item) == wantRaw {
					return nil
				}
			}
			return &ir.Finding{File: file, Message: fmt.Sprintf("%s does not contain %q", path, wantRaw)}
		case string:
			if strings.Contains(a, wantRaw) {
				return nil
			}
			return &ir.Finding{File: file, Message: fmt.Sprintf("%s = %q does not contain %q", path, a, wantRaw)}
		default:
			return &ir.Finding{File: file, Message: fmt.Sprintf("%s is not a list or string for `contains`", path)}
		}
	}

	if aNum, ok := actual.(float64); ok {
		if wNum, err := strconv.ParseFloat(wantRaw, 64); err == nil {
			pass := false
			switch op {
			case "==":
				pass = aNum == wNum
			case "!=":
				pass = aNum != wNum
			case "<=":
				pass = aNum <= wNum
			case ">=":
				pass = aNum >= wNum
			case "<":
				pass = aNum < wNum
			case ">":
				pass = aNum > wNum
			}
			if !pass {
				return &ir.Finding{File: file, Message: fmt.Sprintf("%s = %v (expected %s %v)", path, aNum, op, wNum)}
			}
			return nil
		}
	}

	actStr := stringifyJSONVal(actual)
	pass := (op == "==" && actStr == wantRaw) || (op == "!=" && actStr != wantRaw)
	if !pass {
		return &ir.Finding{File: file, Message: fmt.Sprintf("%s = %q (expected %s %q)", path, actStr, op, wantRaw)}
	}
	return nil
}

func evaluateJSONAssertion(file string, root any, expr string) *ir.Finding {
	path, op, wantRaw, ok := parseStructAssert(expr)
	if !ok {
		return &ir.Finding{File: file, Message: fmt.Sprintf("Invalid assertion %q (expected `path == value`)", expr)}
	}

	if strings.IndexByte(path, '*') < 0 {
		val, exists := lookupStructuredSingle(root, path)
		if wantRaw == "exists" {
			if (op == "==" && !exists) || (op == "!=" && exists) {
				return &ir.Finding{File: file, Message: fmt.Sprintf("Path %q failed `%s exists` (exists=%v)", path, op, exists)}
			}
			return nil
		}
		if wantRaw == "absent" {
			if (op == "==" && exists) || (op == "!=" && !exists) {
				return &ir.Finding{File: file, Message: fmt.Sprintf("Path %q failed `%s absent`", path, op)}
			}
			return nil
		}
		if !exists {
			if op == "!=" {
				return nil
			}
			return &ir.Finding{File: file, Message: fmt.Sprintf("Path %q not found (expected %s %s)", path, op, wantRaw)}
		}
		return evaluateSingleVal(file, path, op, wantRaw, val)
	}

	vals, exists := lookupStructuredPaths(root, path)

	if wantRaw == "exists" {
		if (op == "==" && !exists) || (op == "!=" && exists) {
			return &ir.Finding{File: file, Message: fmt.Sprintf("Path %q failed `%s exists` (exists=%v)", path, op, exists)}
		}
		return nil
	}
	if wantRaw == "absent" {
		if (op == "==" && exists) || (op == "!=" && !exists) {
			return &ir.Finding{File: file, Message: fmt.Sprintf("Path %q failed `%s absent`", path, op)}
		}
		return nil
	}

	if !exists {
		if op == "!=" {
			return nil
		}
		return &ir.Finding{File: file, Message: fmt.Sprintf("Path %q not found (expected %s %s)", path, op, wantRaw)}
	}

	for _, v := range vals {
		if f := evaluateSingleVal(file, path, op, wantRaw, v); f != nil {
			return f
		}
	}
	return nil
}

func unmarshalJSONCBytes(data []byte, dst any) error {
	if !bytes.Contains(data, []byte("//")) && !bytes.Contains(data, []byte("/*")) {
		if err := json.Unmarshal(data, dst); err == nil {
			return nil
		}
	}
	return json.Unmarshal([]byte(StripJSONC(string(data))), dst)
}

func parseStructuredFile(rel string, data []byte, block ir.RawBlock) (any, error) {
	ext := strings.ToLower(filepath.Ext(rel))
	switch {
	case len(block.Fields["yaml"]) > 0 || ext == ".yaml" || ext == ".yml":
		return ParseSimpleYAML(string(data))
	case len(block.Fields["toml"]) > 0 || ext == ".toml":
		return ParseSimpleTOML(string(data))
	case len(block.Fields["ini"]) > 0 || len(block.Fields["env-file"]) > 0 || ext == ".ini" || ext == ".env" || strings.HasPrefix(filepath.Base(rel), ".env"):
		return ParseEnvOrINI(string(data))
	case len(block.Fields["csv"]) > 0 || ext == ".csv":
		return ParseCSVAsStructured(string(data))
	default:
		var parsed any
		if err := unmarshalJSONCBytes(data, &parsed); err != nil {
			return nil, err
		}
		return parsed, nil
	}
}

func parseStructuredString(rel, snippet string, block ir.RawBlock) (any, error) {
	ext := strings.ToLower(filepath.Ext(rel))
	switch {
	case len(block.Fields["yaml"]) > 0 || ext == ".yaml" || ext == ".yml":
		return ParseSimpleYAML(snippet)
	case len(block.Fields["toml"]) > 0 || ext == ".toml":
		return ParseSimpleTOML(snippet)
	case len(block.Fields["ini"]) > 0 || len(block.Fields["env-file"]) > 0 || ext == ".ini" || ext == ".env" || strings.HasPrefix(filepath.Base(rel), ".env"):
		return ParseEnvOrINI(snippet)
	case len(block.Fields["csv"]) > 0 || ext == ".csv":
		return ParseCSVAsStructured(snippet)
	default:
		var parsed any
		stripped := StripJSONC(snippet)
		if err := json.Unmarshal([]byte(stripped), &parsed); err != nil {
			return nil, err
		}
		return parsed, nil
	}
}

func collectStructuredAsserts(block ir.RawBlock) []string {
	var out []string
	for _, k := range []string{"json", "yaml", "toml", "ini", "env-file", "csv"} {
		out = append(out, block.Fields[k]...)
	}
	return out
}

func structuredError(block ir.RawBlock, g ir.GuaranteeLevel, start time.Time, msg string) ir.CheckResult {
	return ir.CheckResult{
		Name:      block.Name,
		Category:  block.Category,
		Status:    ir.StatusError,
		Guarantee: g,
		Summary:   msg,
		Narrative: block.Location.Narrative,
		Location:  block.Location,
		Evidence:  ir.Evidence{Engine: "builtin:structured", DurationMs: float64(time.Since(start).Microseconds()) / 1000.0},
	}
}

func countLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	n := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

func countLinesString(s string) int {
	if len(s) == 0 {
		return 0
	}
	n := strings.Count(s, "\n")
	if s[len(s)-1] != '\n' {
		n++
	}
	return n
}
