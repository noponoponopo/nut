package engine

import "strings"

func parseSMTModel(out string, varNames []string) map[string]string {
	vals := make(map[string]string)
	want := make(map[string]bool, len(varNames))
	for _, v := range varNames {
		want[v] = true
	}
	const marker = "(define-fun"
	i := 0
	for i < len(out) {
		idx := strings.Index(out[i:], marker)
		if idx < 0 {
			break
		}
		start := i + idx
		pos := start + len(marker)
		if pos >= len(out) || (out[pos] != ' ' && out[pos] != '\t' && out[pos] != '\n' && out[pos] != '\r') {
			i = pos
			continue
		}
		end := findMatchingParen(out, start)
		if end < 0 {
			break
		}
		inner := strings.TrimSpace(out[pos:end])
		if name, val, ok := splitSMTDefineFun(inner); ok && want[name] {
			vals[name] = normalizeSMTValue(val)
		}
		i = end + 1
	}
	return vals
}

func findMatchingParen(s string, openIdx int) int {
	depth := 0
	inStr := false
	for i := openIdx; i < len(s); i++ {
		ch := s[i]
		if inStr {
			if ch == '"' {
				if i+1 < len(s) && s[i+1] == '"' {
					i++
					continue
				}
				inStr = false
			}
			continue
		}
		switch ch {
		case '"':
			inStr = true
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func readSMTToken(s string, pos int) (string, int) {
	for pos < len(s) && (s[pos] == ' ' || s[pos] == '\t' || s[pos] == '\n' || s[pos] == '\r') {
		pos++
	}
	if pos >= len(s) {
		return "", pos
	}
	if s[pos] == '(' {
		end := findMatchingParen(s, pos)
		if end < 0 {
			return s[pos:], len(s)
		}
		return s[pos : end+1], end + 1
	}
	if s[pos] == '|' {
		end := strings.IndexByte(s[pos+1:], '|')
		if end >= 0 {
			return s[pos+1 : pos+1+end], pos + 2 + end
		}
	}
	start := pos
	for pos < len(s) && s[pos] != ' ' && s[pos] != '\t' && s[pos] != '\n' && s[pos] != '\r' && s[pos] != '(' && s[pos] != ')' {
		pos++
	}
	return s[start:pos], pos
}

func splitSMTDefineFun(inner string) (string, string, bool) {
	name, pos := readSMTToken(inner, 0)
	params, pos := readSMTToken(inner, pos)
	_, pos = readSMTToken(inner, pos)
	if name == "" || strings.TrimSpace(params) != "()" {
		return "", "", false
	}
	val := strings.TrimSpace(inner[pos:])
	if val == "" {
		return "", "", false
	}
	return name, val, true
}

func normalizeSMTValue(val string) string {
	val = strings.Join(strings.Fields(val), " ")
	if strings.HasPrefix(val, "(- ") && strings.HasSuffix(val, ")") {
		inner := strings.TrimSpace(val[3 : len(val)-1])
		if strings.HasPrefix(inner, "(/ ") && strings.HasSuffix(inner, ")") {
			parts := strings.Fields(inner[3 : len(inner)-1])
			if len(parts) == 2 {
				return "-" + parts[0] + "/" + parts[1]
			}
		}
		return "-" + inner
	}
	if strings.HasPrefix(val, "(/ ") && strings.HasSuffix(val, ")") {
		parts := strings.Fields(val[3 : len(val)-1])
		if len(parts) == 2 {
			return parts[0] + "/" + parts[1]
		}
	}
	return val
}
