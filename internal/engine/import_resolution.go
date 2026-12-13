package engine

import (
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

type importResolver struct {
	cwd       string
	roots     []string
	aliases   map[string][]string
	aliasKeys []string
	fileSet   map[string]bool
	stemIndex map[string][]string
}

var resolveExtensions = [...]string{
	".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs",
	".vue", ".svelte", ".go", ".py", ".rs",
	"/index.ts", "/index.tsx", "/index.js", "/index.jsx", "/index.mjs", "/index.mts",
	"/__init__.py", "/mod.rs",
}

func newImportResolver(files []string, aliases map[string][]string, roots []string) importResolver {
	r := importResolver{
		roots:     normalizeRoots(roots),
		aliases:   aliases,
		fileSet:   make(map[string]bool, len(files)),
		stemIndex: make(map[string][]string, len(files)),
	}
	for _, file := range files {
		norm := filepath.ToSlash(file)
		r.fileSet[norm] = true
		indexFileStem(norm, r.stemIndex)
	}
	for key := range aliases {
		r.aliasKeys = append(r.aliasKeys, key)
	}
	sort.Slice(r.aliasKeys, func(i, j int) bool {
		a, b := r.aliasKeys[i], r.aliasKeys[j]
		if len(a) == len(b) {
			return a < b
		}
		return len(a) > len(b)
	})
	return r
}

func normalizeRoots(roots []string) []string {
	if len(roots) == 0 {
		return nil
	}
	out := make([]string, 0, len(roots))
	for _, r := range roots {
		if r = strings.TrimSpace(r); r != "" {
			out = append(out, filepath.ToSlash(filepath.Clean(r)))
		}
	}
	return out
}

func indexFileStem(norm string, stemIndex map[string][]string) {
	ext := filepath.Ext(norm)
	if ext != "" {
		stem := strings.TrimSuffix(norm, ext)
		stemIndex[stem] = append(stemIndex[stem], norm)
		base := strings.TrimSuffix(filepath.Base(norm), ext)
		if isImportIndex(base) {
			dir := filepath.ToSlash(filepath.Dir(norm))
			if dir != "." && dir != "" {
				stemIndex[dir] = append(stemIndex[dir], norm)
			}
		}
	}
}

func isImportIndex(stem string) bool {
	return stem == "index" || stem == "mod" || stem == "__init__"
}

func normalizeSpecCandidates(fromFile, spec string) []string {
	var out []string
	add := func(s string) {
		s = strings.TrimPrefix(strings.TrimSpace(s), "/")
		if s == "" {
			return
		}
		for _, existing := range out {
			if existing == s {
				return
			}
		}
		out = append(out, s)
	}
	if strings.Contains(spec, "::") {
		trimmed := strings.TrimPrefix(spec, "crate::")
		add(strings.ReplaceAll(trimmed, "::", "/"))
	}
	if strings.Contains(spec, `\`) {
		add(strings.ReplaceAll(spec, `\`, "/"))
	}
	add(spec)
	if !strings.ContainsAny(spec, `/\`) && strings.Contains(spec, ".") {
		switch strings.ToLower(path.Ext(fromFile)) {
		case ".py", ".pyi", ".java", ".kt", ".kts", ".cs", ".scala", ".ex", ".exs":
			add(strings.ReplaceAll(spec, ".", "/"))
		}
	}
	return out
}

func (r importResolver) target(fromFile, spec string) string {
	dir := path.Dir(fromFile)
	if strings.HasPrefix(spec, ".") {
		return r.match(path.Join(dir, spec))
	}
	if module, ok := strings.CutPrefix(spec, "crate::"); ok && strings.HasSuffix(fromFile, ".rs") {
		stem := strings.ReplaceAll(module, "::", "/")
		for _, root := range r.roots {
			if target := r.rustModule(root, stem); target != "" {
				return target
			}
		}
		return r.rustModule(r.rustCrateDir(dir), stem)
	}
	for _, key := range r.aliasKeys {
		if suffix, ok := strings.CutPrefix(spec, key); ok {
			for _, base := range r.aliases[key] {
				resolved := filepath.ToSlash(filepath.Clean(base + suffix))
				if target := r.match(resolved); target != "" {
					return target
				}
			}
		}
	}

	candidates := normalizeSpecCandidates(fromFile, spec)
	probe := func(root string) string {
		for _, cand := range candidates {
			if target := r.match(path.Join(root, cand)); target != "" {
				return target
			}
		}
		return ""
	}
	for _, root := range r.roots {
		if target := probe(root); target != "" {
			return target
		}
	}
	if !strings.ContainsAny(spec, `/\.:`) || strings.HasSuffix(fromFile, ".go") {
		dir = "."
	}
	for {
		if target := probe(dir); target != "" {
			return target
		}
		if parent := path.Dir(dir); parent != dir {
			dir = parent
		} else {
			return ""
		}
	}
}

func (r importResolver) rustCrateDir(dir string) string {
	for cur := dir; ; cur = path.Dir(cur) {
		if path.Base(cur) == "src" || r.exists(path.Join(cur, "lib.rs")) || r.exists(path.Join(cur, "main.rs")) {
			return cur
		}
		if path.Dir(cur) == cur {
			return cur
		}
	}
}

func (r importResolver) rustModule(root, stem string) string {
	for stem != "" {
		base := path.Join(root, stem)
		for _, file := range []string{base + ".rs", base + "/mod.rs"} {
			if r.exists(file) {
				return file
			}
		}
		last := strings.LastIndexByte(stem, '/')
		if last < 0 {
			break
		}
		stem = stem[:last]
	}
	return ""
}

func resolveSpecifierPaths(fromFile, spec string, aliases map[string][]string) []string {
	if strings.HasPrefix(spec, ".") {
		dir := filepath.Dir(fromFile)
		joined := filepath.Clean(filepath.Join(dir, spec))
		if os.PathSeparator != '/' {
			joined = filepath.ToSlash(joined)
		}
		return []string{joined}
	}
	if len(aliases) > 0 {
		var out []string
		for k, vs := range aliases {
			if strings.HasPrefix(spec, k) {
				suffix := strings.TrimPrefix(spec, k)
				for _, v := range vs {
					out = append(out, filepath.ToSlash(filepath.Clean(v+suffix)))
				}
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	out := normalizeSpecCandidates(fromFile, spec)
	if strings.HasPrefix(spec, "crate::") {
		out = append([]string{"src/" + strings.ReplaceAll(strings.TrimPrefix(spec, "crate::"), "::", "/")}, out...)
	}
	return out
}

func (r importResolver) exists(file string) bool {
	if r.fileSet[file] {
		return true
	}
	if r.cwd == "" || !filepath.IsLocal(file) {
		return false
	}
	info, err := os.Stat(filepath.Join(r.cwd, file))
	return err == nil && info.Mode().IsRegular()
}

func (r importResolver) match(resolved string) string {
	if r.exists(resolved) {
		return resolved
	}

	switch {
	case strings.HasSuffix(resolved, ".js"):
		stem := strings.TrimSuffix(resolved, ".js")
		for _, ext := range []string{".ts", ".tsx", ".jsx"} {
			if r.exists(stem + ext) {
				return stem + ext
			}
		}
	case strings.HasSuffix(resolved, ".mjs"):
		if stem := strings.TrimSuffix(resolved, ".mjs"); r.exists(stem + ".mts") {
			return stem + ".mts"
		}
	case strings.HasSuffix(resolved, ".cjs"):
		if stem := strings.TrimSuffix(resolved, ".cjs"); r.exists(stem + ".cts") {
			return stem + ".cts"
		}
	}
	for _, ext := range resolveExtensions {
		if r.exists(resolved + ext) {
			return resolved + ext
		}
	}
	if matches := r.stemIndex[resolved]; len(matches) > 0 {
		return matches[0]
	}
	if r.cwd != "" && filepath.IsLocal(resolved) {
		entries, _ := os.ReadDir(filepath.Join(r.cwd, resolved))
		for _, entry := range entries {
			name := entry.Name()
			if ext := path.Ext(name); ext != "" && isImportIndex(strings.TrimSuffix(name, ext)) {
				if target := path.Join(resolved, name); r.exists(target) {
					return target
				}
			}
		}
	}
	return ""
}
