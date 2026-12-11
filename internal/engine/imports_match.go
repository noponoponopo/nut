package engine

import (
	"regexp"
	"strings"
)

func extractGoImportLine(trimmed string) (string, bool) {
	q1 := strings.IndexByte(trimmed, '"')
	if q1 < 0 {
		return "", false
	}
	if q1 == 0 {
		q2 := strings.IndexByte(trimmed[1:], '"')
		if q2 > 0 {
			return trimmed[1 : 1+q2], true
		}
		return "", false
	}
	if m := reGoImport.FindStringSubmatch(trimmed); m != nil {
		return m[1], true
	}
	return "", false
}

func hasMultilineBraceFrom(src string) bool {
	if !strings.Contains(src, "from") {
		return false
	}
	pos := 0
	for {
		idx := strings.IndexByte(src[pos:], '{')
		if idx < 0 {
			return false
		}
		open := pos + idx
		closeIdx := strings.IndexByte(src[open+1:], '}')
		if closeIdx < 0 {
			return false
		}
		if strings.IndexByte(src[open+1:open+1+closeIdx], '\n') >= 0 {
			return true
		}
		pos = open + 1 + closeIdx + 1
	}
}

func extractQuotedAfter(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 3 || (s[0] != '"' && s[0] != '\'') {
		return "", false
	}
	end := strings.IndexByte(s[1:], s[0])
	if end <= 0 {
		return "", false
	}
	return s[1 : 1+end], true
}

func extractESImportFast(trimmed string) (string, bool) {
	if idx := strings.LastIndex(trimmed, " from "); idx > 0 {
		if spec, ok := extractQuotedAfter(trimmed[idx+6:]); ok {
			return spec, true
		}
	}
	if idx := strings.LastIndex(trimmed, "}from "); idx > 0 {
		if spec, ok := extractQuotedAfter(trimmed[idx+6:]); ok {
			return spec, true
		}
	}
	return "", false
}

func extractPyFromFast(trimmed string) (string, bool) {
	rest := strings.TrimSpace(trimmed[4:])
	sp := strings.IndexAny(rest, " \t")
	if sp <= 0 {
		return "", false
	}
	mod := rest[:sp]
	after := strings.TrimSpace(rest[sp+1:])
	if !strings.HasPrefix(after, "import") || (len(after) > 6 && after[6] != ' ' && after[6] != '\t') {
		return "", false
	}
	for i := 0; i < len(mod); i++ {
		c := mod[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '.') {
			return "", false
		}
	}
	return mod, true
}

func extractRustUseFast(trimmed string) (string, bool) {
	if !strings.HasSuffix(trimmed, ";") {
		return "", false
	}
	rest := strings.TrimSpace(trimmed[3 : len(trimmed)-1])
	if rest == "" {
		return "", false
	}
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == ':') {
			return "", false
		}
	}
	return rest, true
}

func extractDockerFromFast(trimmed string) (string, bool) {
	rest := strings.TrimSpace(trimmed[4:])
	if strings.HasPrefix(rest, "--platform=") {
		sp := strings.IndexAny(rest, " \t")
		if sp < 0 {
			return "", false
		}
		rest = strings.TrimSpace(rest[sp+1:])
	}
	if rest == "" {
		return "", false
	}
	if sp := strings.IndexAny(rest, " \t"); sp >= 0 {
		rest = rest[:sp]
	}
	return rest, true
}

func firstRegexSubmatch(raw string, res ...*regexp.Regexp) (string, bool) {
	for _, re := range res {
		if m := re.FindStringSubmatch(raw); m != nil {
			return m[1], true
		}
	}
	return "", false
}

func matchLineImport(raw, trimmed string) (string, bool) {
	switch trimmed[0] {
	case '@':
		return firstRegexSubmatch(raw, reCSSImport)
	case '#':
		return firstRegexSubmatch(raw, reCInclude)
	case 'F':
		if len(trimmed) > 5 && strings.EqualFold(trimmed[:4], "FROM") && (trimmed[4] == ' ' || trimmed[4] == '\t') {
			if spec, ok := extractDockerFromFast(trimmed); ok {
				return spec, true
			}
			return firstRegexSubmatch(raw, reDockerFrom)
		}
		return "", false
	case 'f':
		if strings.HasPrefix(trimmed, "from ") || strings.HasPrefix(trimmed, "from\t") {
			if spec, ok := extractPyFromFast(trimmed); ok {
				return spec, true
			}
			if spec, ok := firstRegexSubmatch(raw, rePyFrom, reDockerFrom); ok {
				return spec, true
			}
		}
	case 'i':
		if strings.HasPrefix(trimmed, "import") {
			if spec, ok := extractESImportFast(trimmed); ok {
				return spec, true
			}
			if spec, ok := firstRegexSubmatch(raw, reESImport, reCJSImport, rePyImport, reElixir); ok {
				return spec, true
			}
		}
	case 'e':
		if strings.HasPrefix(trimmed, "export") {
			if spec, ok := extractESImportFast(trimmed); ok {
				return spec, true
			}
			if spec, ok := firstRegexSubmatch(raw, reESImport); ok {
				return spec, true
			}
		}
	case 'u':
		if strings.HasPrefix(trimmed, "use ") || strings.HasPrefix(trimmed, "use\t") {
			if spec, ok := extractRustUseFast(trimmed); ok {
				return spec, true
			}
			if spec, ok := firstRegexSubmatch(raw, reRustUse, rePHPUse, reElixir); ok {
				return spec, true
			}
		} else if strings.HasPrefix(trimmed, "using ") || strings.HasPrefix(trimmed, "using\t") {
			if spec, ok := firstRegexSubmatch(raw, reUsingNS); ok {
				return spec, true
			}
		}
	case 'p':
		if strings.HasPrefix(trimmed, "pub") {
			if spec, ok := firstRegexSubmatch(raw, reRustUse); ok {
				return spec, true
			}
		}
	case 'g':
		if strings.HasPrefix(trimmed, "global ") {
			if spec, ok := firstRegexSubmatch(raw, reUsingNS); ok {
				return spec, true
			}
		}
	case 'a':
		if strings.HasPrefix(trimmed, "alias ") {
			if spec, ok := firstRegexSubmatch(raw, reElixir); ok {
				return spec, true
			}
		}
	case 's':
		if strings.HasPrefix(trimmed, "source") {
			if spec, ok := firstRegexSubmatch(raw, reTFSource); ok {
				return spec, true
			}
		}
	}

	if strings.Contains(trimmed, "require") {
		if spec, ok := firstRegexSubmatch(raw, reCJSImport); ok {
			return spec, true
		}
	}
	if strings.Contains(trimmed, "import") || strings.Contains(trimmed, "export") {
		return firstRegexSubmatch(raw, reESImport, reCJSImport)
	}
	return "", false
}
