package engine

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

func StripJSONC(src string) string {
	if !needsJSONCStrip(src) {
		return src
	}
	var out strings.Builder
	out.Grow(len(src))
	inStr := false
	n := len(src)
	for i := 0; i < n; i++ {
		ch := src[i]
		if inStr {
			out.WriteByte(ch)
			if ch == '\\' && i+1 < n {
				i++
				out.WriteByte(src[i])
			} else if ch == '"' {
				inStr = false
			}
			continue
		}
		if ch == '"' {
			inStr = true
			out.WriteByte(ch)
			continue
		}
		if ch == '/' && i+1 < n && src[i+1] == '/' {
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			if i < n {
				out.WriteByte('\n')
			}
			continue
		}
		if ch == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		if ch == ',' {
			if isJSONTrailingComma(src, i+1) {
				continue
			}
		}
		out.WriteByte(ch)
	}
	return out.String()
}

func ParseSimpleYAML(src string) (any, error) {
	if strings.Contains(src, "\r\n") {
		src = strings.ReplaceAll(src, "\r\n", "\n")
	}
	lines := strings.Split(src, "\n")
	type frame struct {
		indent  int
		m       map[string]any
		parentM map[string]any
		key     string
	}
	root := make(map[string]any, 8)
	stack := make([]frame, 1, 8)
	stack[0] = frame{indent: -1, m: root}

	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		cleaned := stripInlineHashComment(raw)
		trimmed := strings.TrimSpace(cleaned)
		if trimmed == "" || trimmed == "---" || trimmed == "..." || trimmed[0] == '#' {
			continue
		}
		indent := countLeadingSpaces(cleaned)

		if trimmed == "-" || strings.HasPrefix(trimmed, "- ") {
			itemStr := ""
			if len(trimmed) > 2 {
				itemStr = strings.TrimSpace(trimmed[2:])
			}

			for len(stack) > 1 && indent < stack[len(stack)-1].indent {
				stack = stack[:len(stack)-1]
			}

			if len(stack) > 1 && stack[len(stack)-1].indent == indent && stack[len(stack)-1].parentM == nil {
				stack = stack[:len(stack)-1]
			}
			top := &stack[len(stack)-1]
			ownerMap := top.parentM
			ownerKey := top.key
			if ownerMap == nil {
				ownerMap = top.m
				ownerKey = top.key
			}
			if ownerMap == nil || ownerKey == "" {
				continue
			}

			var sl []any
			if existing, ok := ownerMap[ownerKey].([]any); ok {
				sl = existing
			}
			if sep := findYAMLKeySep(itemStr); sep > 0 {
				k := strings.Trim(strings.TrimSpace(itemStr[:sep]), `"'`)
				vStr := strings.TrimSpace(itemStr[sep+1:])
				obj := map[string]any{k: parseScalarValue(vStr)}
				sl = append(sl, obj)
				ownerMap[ownerKey] = sl
				stack = append(stack, frame{indent: indent + 2, m: obj})
			} else {
				sl = append(sl, parseScalarValue(itemStr))
				ownerMap[ownerKey] = sl
			}
			continue
		}

		for len(stack) > 1 && indent <= stack[len(stack)-1].indent {
			stack = stack[:len(stack)-1]
		}
		top := &stack[len(stack)-1]
		sep := findYAMLKeySep(trimmed)
		if sep < 0 || top.m == nil {
			continue
		}
		key := trimQuotes(strings.TrimSpace(trimmed[:sep]))
		valStr := strings.TrimSpace(trimmed[sep+1:])

		if valStr == "|" || valStr == ">" || valStr == "|-" || valStr == ">-" {
			var blockLines []string
			baseIndent := -1
			for i+1 < len(lines) {
				next := lines[i+1]
				if strings.TrimSpace(next) == "" {
					blockLines = append(blockLines, "")
					i++
					continue
				}
				ni := countLeadingSpaces(next)
				if ni <= indent {
					break
				}
				if baseIndent < 0 {
					baseIndent = ni
				}
				cut := baseIndent
				if ni < cut {
					cut = ni
				}
				blockLines = append(blockLines, next[cut:])
				i++
			}
			joiner := "\n"
			if strings.HasPrefix(valStr, ">") {
				joiner = " "
			}
			top.m[key] = strings.TrimRight(strings.Join(blockLines, joiner), "\n ")
			continue
		}

		if valStr == "" {
			child := make(map[string]any, 4)
			top.m[key] = child
			top.key = key
			stack = append(stack, frame{indent: indent, m: child, parentM: top.m, key: key})
		} else {
			top.m[key] = parseScalarValue(valStr)
		}
	}
	return root, nil
}

func ParseSimpleTOML(src string) (any, error) {
	if strings.Contains(src, "\r\n") {
		src = strings.ReplaceAll(src, "\r\n", "\n")
	}
	root := make(map[string]any)
	cur := root
	lines := strings.Split(src, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(stripInlineHashComment(lines[i]))
		if line == "" || line[0] == '#' {
			continue
		}
		if strings.HasPrefix(line, "[[") && strings.HasSuffix(line, "]]") {
			sec := strings.TrimSpace(line[2 : len(line)-2])
			parts := strings.Split(sec, ".")
			target := root
			for _, part := range parts[:len(parts)-1] {
				part = strings.TrimSpace(part)
				if next, ok := target[part].(map[string]any); ok {
					target = next
				} else {
					m := make(map[string]any)
					target[part] = m
					target = m
				}
			}
			last := strings.TrimSpace(parts[len(parts)-1])
			elem := make(map[string]any)
			sl, _ := target[last].([]any)
			target[last] = append(sl, elem)
			cur = elem
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			sec := strings.Trim(line, "[] ")
			cur = root
			for _, part := range strings.Split(sec, ".") {
				part = strings.TrimSpace(part)
				if next, ok := cur[part].(map[string]any); ok {
					cur = next
				} else {
					m := make(map[string]any)
					cur[part] = m
					cur = m
				}
			}
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			valStr := strings.TrimSpace(v)

			if strings.HasPrefix(valStr, "[") && !strings.HasSuffix(valStr, "]") {
				var buf strings.Builder
				buf.WriteString(valStr)
				for i+1 < len(lines) {
					i++
					next := strings.TrimSpace(stripInlineHashComment(lines[i]))
					if next == "" {
						continue
					}
					buf.WriteByte(' ')
					buf.WriteString(next)
					if strings.HasSuffix(next, "]") {
						break
					}
				}
				valStr = buf.String()
			}
			cur[trimQuotes(strings.TrimSpace(k))] = parseScalarValue(valStr)
		}
	}
	return root, nil
}

func ParseEnvOrINI(src string) (any, error) {
	if strings.Contains(src, "\r\n") {
		src = strings.ReplaceAll(src, "\r\n", "\n")
	}
	root := make(map[string]any)
	cur := root
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' && line[len(line)-1] == ']' {
			sec := strings.TrimSpace(line[1 : len(line)-1])
			m := make(map[string]any)
			root[sec] = m
			cur = m
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		if k, v, ok := strings.Cut(line, "="); ok {
			cur[strings.TrimSpace(k)] = parseScalarValue(v)
		}
	}
	return root, nil
}

func ParseCSVAsStructured(src string) (any, error) {
	r := csv.NewReader(strings.NewReader(src))
	records, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return map[string]any{"headers": []any{}, "rows": []any{}}, nil
	}
	headers := make([]any, len(records[0]))
	for i, h := range records[0] {
		headers[i] = h
	}
	rows := make([]any, 0, len(records)-1)
	for _, rec := range records[1:] {
		obj := make(map[string]any, len(records[0]))
		for i, h := range records[0] {
			if i < len(rec) {
				obj[h] = parseScalarValue(rec[i])
			}
		}
		rows = append(rows, obj)
	}
	return map[string]any{"headers": headers, "rows": rows}, nil
}

func ValidateSimpleJSONSchema(data any, schema any, path string) []string {
	sm, ok := schema.(map[string]any)
	if !ok {
		return nil
	}
	var errs []string
	if path == "" {
		path = "$"
	}

	if wantType, ok := sm["type"].(string); ok {
		if !matchesJSONSchemaType(data, wantType) {
			errs = append(errs, fmt.Sprintf("%s: expected type %q", path, wantType))
			return errs
		}
	} else if typeList, ok := sm["type"].([]any); ok {
		matched := false
		for _, tl := range typeList {
			if ts, ok := tl.(string); ok && matchesJSONSchemaType(data, ts) {
				matched = true
				break
			}
		}
		if !matched {
			errs = append(errs, fmt.Sprintf("%s: value does not match allowed types %v", path, typeList))
			return errs
		}
	}

	if enumVals, ok := sm["enum"].([]any); ok {
		found := false
		actJSON, _ := json.Marshal(data)
		for _, ev := range enumVals {
			evJSON, _ := json.Marshal(ev)
			if string(actJSON) == string(evJSON) {
				found = true
				break
			}
		}
		if !found {
			errs = append(errs, fmt.Sprintf("%s: value %s not in enum", path, string(actJSON)))
		}
	}

	if f, ok := data.(float64); ok {
		if minV, ok := sm["minimum"].(float64); ok && f < minV {
			errs = append(errs, fmt.Sprintf("%s: %v < minimum %v", path, f, minV))
		}
		if maxV, ok := sm["maximum"].(float64); ok && f > maxV {
			errs = append(errs, fmt.Sprintf("%s: %v > maximum %v", path, f, maxV))
		}
	}

	if s, ok := data.(string); ok {
		if minL, ok := sm["minLength"].(float64); ok && float64(len([]rune(s))) < minL {
			errs = append(errs, fmt.Sprintf("%s: length %d < minLength %v", path, len([]rune(s)), minL))
		}
		if maxL, ok := sm["maxLength"].(float64); ok && float64(len([]rune(s))) > maxL {
			errs = append(errs, fmt.Sprintf("%s: length %d > maxLength %v", path, len([]rune(s)), maxL))
		}
		if pat, ok := sm["pattern"].(string); ok {
			if re, err := regexp.Compile(pat); err == nil && !re.MatchString(s) {
				errs = append(errs, fmt.Sprintf("%s: %q does not match pattern %q", path, s, pat))
			}
		}
	}

	if arr, ok := data.([]any); ok {
		if minI, ok := sm["minItems"].(float64); ok && float64(len(arr)) < minI {
			errs = append(errs, fmt.Sprintf("%s: array length %d < minItems %v", path, len(arr), minI))
		}
		if maxI, ok := sm["maxItems"].(float64); ok && float64(len(arr)) > maxI {
			errs = append(errs, fmt.Sprintf("%s: array length %d > maxItems %v", path, len(arr), maxI))
		}
		if itemSchema, exists := sm["items"]; exists {
			for idx, elem := range arr {
				errs = append(errs, ValidateSimpleJSONSchema(elem, itemSchema, fmt.Sprintf("%s[%d]", path, idx))...)
			}
		}
	}

	if obj, ok := data.(map[string]any); ok {
		if reqs, ok := sm["required"].([]any); ok {
			for _, r := range reqs {
				if rk, ok := r.(string); ok {
					if _, exists := obj[rk]; !exists {
						errs = append(errs, fmt.Sprintf("%s: missing required property %q", path, rk))
					}
				}
			}
		}
		props, _ := sm["properties"].(map[string]any)
		for k, subSchema := range props {
			if v, exists := obj[k]; exists {
				errs = append(errs, ValidateSimpleJSONSchema(v, subSchema, path+"."+k)...)
			}
		}
		if addProps, ok := sm["additionalProperties"].(bool); ok && !addProps {
			for k := range obj {
				if _, declared := props[k]; !declared {
					errs = append(errs, fmt.Sprintf("%s: additional property %q is not allowed", path, k))
				}
			}
		}
	}
	return errs
}

func needsJSONCStrip(src string) bool {
	if strings.Contains(src, "//") || strings.Contains(src, "/*") {
		return true
	}
	for i := 0; i < len(src); i++ {
		if src[i] == ',' && isJSONTrailingComma(src, i+1) {
			return true
		}
	}
	return false
}

func isJSONTrailingComma(src string, j int) bool {
	n := len(src)
	for j < n {
		c := src[j]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			j++
			continue
		}
		if c == '/' && j+1 < n && src[j+1] == '/' {
			j += 2
			for j < n && src[j] != '\n' {
				j++
			}
			continue
		}
		if c == '/' && j+1 < n && src[j+1] == '*' {
			j += 2
			for j+1 < n && !(src[j] == '*' && src[j+1] == '/') {
				j++
			}
			j += 2
			continue
		}
		return c == '}' || c == ']'
	}
	return false
}

func countLeadingSpaces(s string) int {
	i := 0
	for i < len(s) && s[i] == ' ' {
		i++
	}
	return i
}

func trimQuotes(s string) string {
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return strings.Trim(s, `"'`)
}

func splitInlineList(inner string) []string {
	var parts []string
	inQ := byte(0)
	depth := 0
	start := 0
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		if inQ != 0 {
			if c == '\\' && i+1 < len(inner) {
				i++
			} else if c == inQ {
				inQ = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQ = c
			continue
		}
		if c == '[' || c == '{' {
			depth++
			continue
		}
		if c == ']' || c == '}' {
			if depth > 0 {
				depth--
			}
			continue
		}
		if c == ',' && depth == 0 {
			if p := strings.TrimSpace(inner[start:i]); p != "" {
				parts = append(parts, p)
			}
			start = i + 1
		}
	}
	if p := strings.TrimSpace(inner[start:]); p != "" {
		parts = append(parts, p)
	}
	return parts
}

func parseScalarValue(raw string) any {
	s := strings.TrimSpace(raw)
	if s == "" || s == "null" || s == "~" {
		return nil
	}
	c0 := s[0]
	last := s[len(s)-1]
	if len(s) >= 2 && ((c0 == '"' && last == '"') || (c0 == '\'' && last == '\'')) {
		return s[1 : len(s)-1]
	}
	if s == "true" {
		return true
	}
	if s == "false" {
		return false
	}
	if (c0 >= '0' && c0 <= '9') || c0 == '-' || c0 == '+' || c0 == '.' {
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
	}
	if c0 == '[' && last == ']' {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if inner == "" {
			return []any{}
		}
		parts := splitInlineList(inner)
		arr := make([]any, 0, len(parts))
		for _, p := range parts {
			arr = append(arr, parseScalarValue(p))
		}
		return arr
	}
	if c0 == '{' && last == '}' {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		obj := make(map[string]any)
		if inner == "" {
			return obj
		}
		for _, part := range splitInlineList(inner) {
			if k, v, ok := strings.Cut(part, ":"); ok {
				obj[trimQuotes(strings.TrimSpace(k))] = parseScalarValue(v)
			} else if k, v, ok := strings.Cut(part, "="); ok {
				obj[trimQuotes(strings.TrimSpace(k))] = parseScalarValue(v)
			}
		}
		return obj
	}
	return s
}

func stripInlineHashComment(line string) string {
	if strings.IndexByte(line, '#') < 0 {
		return line
	}
	inQ := byte(0)
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inQ != 0 {
			if c == inQ && (i == 0 || line[i-1] != '\\') {
				inQ = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQ = c
			continue
		}
		if c == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
			return strings.TrimRight(line[:i], " \t")
		}
	}
	return line
}

func findYAMLKeySep(s string) int {
	if strings.IndexByte(s, ':') < 0 {
		return -1
	}
	inQ := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQ != 0 {
			if c == inQ && (i == 0 || s[i-1] != '\\') {
				inQ = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQ = c
			continue
		}
		if c == ':' && (i+1 == len(s) || s[i+1] == ' ' || s[i+1] == '\t') {
			return i
		}
	}
	return -1
}

func matchesJSONSchemaType(data any, wantType string) bool {
	switch wantType {
	case "object":
		_, ok := data.(map[string]any)
		return ok
	case "array":
		_, ok := data.([]any)
		return ok
	case "string":
		_, ok := data.(string)
		return ok
	case "number":
		_, ok := data.(float64)
		return ok
	case "integer":
		f, ok := data.(float64)
		return ok && f == float64(int64(f))
	case "boolean":
		_, ok := data.(bool)
		return ok
	case "null":
		return data == nil
	default:
		return false
	}
}
