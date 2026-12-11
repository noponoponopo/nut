package glob

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

type ScanOptions struct {
	NoDefaultIgnore bool
	NoNutIgnore     bool
}

var (
	DefaultIgnoreDirs = map[string]bool{
		".git":          true,
		".hg":           true,
		".svn":          true,
		".nut":          true,
		"node_modules":  true,
		"dist":          true,
		"build":         true,
		"out":           true,
		"target":        true,
		"vendor":        true,
		".next":         true,
		".nuxt":         true,
		".svelte-kit":   true,
		".astro":        true,
		".turbo":        true,
		".cache":        true,
		"coverage":      true,
		".venv":         true,
		"venv":          true,
		"__pycache__":   true,
		".pytest_cache": true,
		".mypy_cache":   true,
		".ruff_cache":   true,
		".gradle":       true,
		".dart_tool":    true,
		"Pods":          true,
		"DerivedData":   true,
		".terraform":    true,
		"obj":           true,
		"_build":        true,
		".zig-cache":    true,
		"zig-out":       true,
	}

	compiledCache sync.Map
)

func Compile(pattern string) (*regexp.Regexp, error) {
	norm := strings.TrimSpace(pattern)
	if os.PathSeparator != '/' {
		norm = filepath.ToSlash(norm)
	}
	if cached, ok := compiledCache.Load(norm); ok {
		return cached.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile("^" + compileGlobPart(norm) + "$")
	if err != nil {
		return nil, err
	}
	compiledCache.Store(norm, re)
	return re, nil
}

func Match(pattern, path string) bool {
	re, err := Compile(pattern)
	if err != nil {
		return false
	}
	if os.PathSeparator != '/' {
		path = filepath.ToSlash(path)
	}
	return re.MatchString(path)
}

func ScanFiles(root string, includes, excludes []string) ([]string, error) {
	return ScanFilesWithOptions(root, includes, excludes, ScanOptions{})
}

func ScanFilesWithOptions(root string, includes, excludes []string, opts ScanOptions) ([]string, error) {
	if len(includes) == 0 {
		return nil, nil
	}

	incRes := make([]*regexp.Regexp, 0, len(includes))
	normIncludes := make([]string, 0, len(includes))
	for _, p := range includes {
		trimmed := strings.TrimSpace(p)
		if os.PathSeparator != '/' {
			trimmed = filepath.ToSlash(trimmed)
		}
		normIncludes = append(normIncludes, trimmed)
		re, err := Compile(trimmed)
		if err != nil {
			return nil, err
		}
		incRes = append(incRes, re)
	}

	allExcludes := excludes
	if !opts.NoNutIgnore {
		if nutIgnores := loadNutIgnore(root); len(nutIgnores) > 0 {
			allExcludes = make([]string, 0, len(excludes)+len(nutIgnores))
			allExcludes = append(allExcludes, excludes...)
			for _, pat := range nutIgnores {
				if !explicitlyTargetsDir(normIncludes, strings.TrimSuffix(pat, "/**")) {
					allExcludes = append(allExcludes, pat)
				}
			}
		}
	}
	excRes := make([]*regexp.Regexp, 0, len(allExcludes))
	for _, p := range allExcludes {
		re, err := Compile(p)
		if err != nil {
			return nil, err
		}
		excRes = append(excRes, re)
	}

	var explicitIgnored map[string]bool
	if !opts.NoDefaultIgnore {
		for dirName := range DefaultIgnoreDirs {
			if explicitlyTargetsDir(normIncludes, dirName) {
				if explicitIgnored == nil {
					explicitIgnored = make(map[string]bool)
				}
				explicitIgnored[dirName] = true
			}
		}
	}

	rootClean := filepath.Clean(root)
	walkRoot := rootClean
	if prefix := commonWalkPrefix(normIncludes); prefix != "" {
		candidate := filepath.Join(rootClean, filepath.FromSlash(prefix))
		if info, err := os.Stat(candidate); err == nil {
			if info.IsDir() {
				walkRoot = candidate
			} else {
				if matchAny(incRes, prefix) && !matchAny(excRes, prefix) {
					return []string{prefix}, nil
				}
				return nil, nil
			}
		} else {
			return nil, nil
		}
	}

	rootPrefix := rootClean
	if !strings.HasSuffix(rootPrefix, string(os.PathSeparator)) {
		rootPrefix += string(os.PathSeparator)
	}

	var matched []string
	err := filepath.WalkDir(walkRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path == rootClean {
			return nil
		}
		var rel string
		if strings.HasPrefix(path, rootPrefix) {
			rel = path[len(rootPrefix):]
		} else {
			r, rerr := filepath.Rel(rootClean, path)
			if rerr != nil || r == "." {
				return nil
			}
			rel = r
		}
		if os.PathSeparator != '/' {
			rel = filepath.ToSlash(rel)
		}

		if d.IsDir() {
			if !opts.NoDefaultIgnore {
				base := d.Name()
				if DefaultIgnoreDirs[base] && !explicitIgnored[base] {
					return filepath.SkipDir
				}
			}
			return nil
		}

		if !matchAny(incRes, rel) {
			return nil
		}
		if matchAny(excRes, rel) {
			return nil
		}
		matched = append(matched, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(matched)
	return matched, nil
}

func matchAny(res []*regexp.Regexp, s string) bool {
	for _, re := range res {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

func literalDirPrefix(pattern string) string {
	var parts []string
	for _, seg := range strings.Split(pattern, "/") {
		if seg == "" || strings.ContainsAny(seg, "*?[{") {
			break
		}
		parts = append(parts, seg)
	}
	if len(parts) == 0 {
		return ""
	}
	if !strings.ContainsAny(pattern, "*?[{") {
		return strings.Join(parts, "/")
	}
	return strings.Join(parts, "/")
}

func commonWalkPrefix(patterns []string) string {
	if len(patterns) == 0 {
		return ""
	}
	if len(patterns) == 1 && !strings.ContainsAny(patterns[0], "*?[{") {
		return strings.TrimPrefix(patterns[0], "./")
	}
	var common []string
	for i, pat := range patterns {
		p := strings.TrimPrefix(pat, "./")
		prefix := literalDirPrefix(p)
		if prefix == "" {
			return ""
		}
		if !strings.ContainsAny(p, "*?[{") {
			dir := filepath.ToSlash(filepath.Dir(p))
			if dir == "." {
				return ""
			}
			prefix = dir
		}
		segs := strings.Split(prefix, "/")
		if i == 0 {
			common = segs
			continue
		}
		limit := len(common)
		if len(segs) < limit {
			limit = len(segs)
		}
		k := 0
		for k < limit && common[k] == segs[k] {
			k++
		}
		common = common[:k]
		if len(common) == 0 {
			return ""
		}
	}
	return strings.Join(common, "/")
}

func findMatchingBrace(s string, start int) int {
	depth := 0
	for i := start; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if s[i] == '{' {
			depth++
		} else if s[i] == '}' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func splitTopLevelComma(s string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		switch s[i] {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	parts = append(parts, strings.TrimSpace(s[start:]))
	return parts
}

func compileGlobPart(pattern string) string {
	var b strings.Builder
	b.Grow(len(pattern) * 2)
	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		switch ch {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				if i+2 < len(pattern) && pattern[i+2] == '/' {
					b.WriteString("(?:.*/)?")
					i += 2
				} else {
					b.WriteString(".*")
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '[':
			end := -1
			for j := i + 1; j < len(pattern); j++ {
				if pattern[j] == ']' && j > i+1 {
					end = j
					break
				}
			}
			if end > 0 {
				inner := pattern[i+1 : end]
				if strings.HasPrefix(inner, "!") {
					inner = "^" + inner[1:]
				}
				b.WriteByte('[')
				b.WriteString(inner)
				b.WriteByte(']')
				i = end
			} else {
				b.WriteString(`\[`)
			}
		case '{':
			end := findMatchingBrace(pattern, i)
			if end > i {
				parts := splitTopLevelComma(pattern[i+1 : end])
				b.WriteString("(?:")
				for pi, part := range parts {
					if pi > 0 {
						b.WriteByte('|')
					}
					b.WriteString(compileGlobPart(part))
				}
				b.WriteByte(')')
				i = end
			} else {
				b.WriteString(`\{`)
			}
		case '.', '+', '(', ')', '|', '^', '$', ']', '}', '\\':
			b.WriteByte('\\')
			b.WriteByte(ch)
		default:
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func explicitlyTargetsDir(normIncludes []string, dirName string) bool {
	prefix := dirName + "/"
	mid := "/" + dirName + "/"
	for _, norm := range normIncludes {
		if norm == dirName || strings.HasPrefix(norm, prefix) || strings.Contains(norm, mid) {
			return true
		}
	}
	return false
}

func loadNutIgnore(root string) []string {
	data, err := os.ReadFile(filepath.Join(root, ".nutignore"))
	if err != nil {
		return nil
	}
	content := string(data)
	if strings.Contains(content, "\r\n") {
		content = strings.ReplaceAll(content, "\r\n", "\n")
	}
	var patterns []string
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "./")
		if strings.HasSuffix(line, "/") {
			line = line + "**"
		}
		patterns = append(patterns, line)
		if !strings.Contains(line, "/") {
			patterns = append(patterns, "**/"+line, "**/"+line+"/**")
		}
	}
	return patterns
}
