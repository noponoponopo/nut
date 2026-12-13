package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/noponoponopo/nut/internal/ir"
)

type DepGraph struct {
	Edges        map[string][]string
	RawImports   map[string][]ExtractedImport
	ModulePrefix string
}

type tsConfigData struct {
	Extends         string `json:"extends"`
	CompilerOptions struct {
		BaseURL string              `json:"baseUrl"`
		Paths   map[string][]string `json:"paths"`
	} `json:"compilerOptions"`
}

func BuildDepGraph(cwd string, files []string, aliases map[string][]string) *DepGraph {
	return buildDepGraph(cwd, files, nil, newImportResolver(files, aliases, nil))
}

func DetectCycles(g *DepGraph) []ir.Finding {
	state := make(map[string]int, len(g.RawImports))
	stack := make([]string, 0, 16)
	var findings []ir.Finding
	var seenCycle map[string]bool

	nodes := make([]string, 0, len(g.RawImports))
	for k := range g.RawImports {
		nodes = append(nodes, k)
	}
	sort.Strings(nodes)

	var dfs func(u string)
	dfs = func(u string) {
		state[u] = 1
		stack = append(stack, u)
		for _, v := range g.Edges[u] {
			if _, tracked := g.RawImports[v]; !tracked {
				continue
			}
			if state[v] == 1 {
				idx := 0
				for i, s := range stack {
					if s == v {
						idx = i
						break
					}
				}
				cycle := append(append([]string(nil), stack[idx:]...), v)
				key := strings.Join(cycle, " -> ")
				if seenCycle == nil {
					seenCycle = make(map[string]bool)
				}
				if !seenCycle[key] {
					seenCycle[key] = true
					findings = append(findings, ir.Finding{
						File:    v,
						Message: fmt.Sprintf("Cyclic dependency detected: %s", key),
					})
				}
			} else if state[v] == 0 {
				dfs(v)
			}
		}
		stack = stack[:len(stack)-1]
		state[u] = 2
	}

	for _, n := range nodes {
		if state[n] == 0 {
			dfs(n)
		}
	}
	return findings
}

func CheckTransitiveForbidden(g *DepGraph, forbidden []string) []ir.Finding {
	var findings []ir.Finding
	nodes := make([]string, 0, len(g.RawImports))
	for k := range g.RawImports {
		nodes = append(nodes, k)
	}
	sort.Strings(nodes)

	for _, start := range nodes {
		visited := map[string]bool{start: true}
		type item struct {
			node string
			path []string
		}
		queue := []item{{node: start, path: []string{start}}}
		reported := make(map[string]bool)

		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, nxt := range g.Edges[cur.node] {
				for _, rule := range forbidden {
					if matchesImportRule(nxt, rule) && !reported[rule] {
						reported[rule] = true
						chain := strings.Join(append(append([]string(nil), cur.path...), nxt), " -> ")
						findings = append(findings, ir.Finding{
							File:    start,
							Message: fmt.Sprintf("Transitive forbidden import %q via %s", rule, chain),
						})
					}
				}
				if !visited[nxt] {
					visited[nxt] = true
					if _, tracked := g.RawImports[nxt]; tracked {
						queue = append(queue, item{node: nxt, path: append(append([]string(nil), cur.path...), nxt)})
					}
				}
			}
		}
	}
	return findings
}

func CheckEntrypointBoundaries(cwd string, files []string, aliases map[string][]string, entrypoints []string) []ir.Finding {
	preExtracted := make(map[string][]ExtractedImport, len(files))
	for _, rel := range files {
		data, err := os.ReadFile(filepath.Join(cwd, rel))
		if err != nil {
			continue
		}
		norm := rel
		if os.PathSeparator != '/' {
			norm = filepath.ToSlash(rel)
		}
		preExtracted[norm] = ExtractImports(string(data))
	}
	return checkEntrypointBoundariesFromImports(cwd, files, entrypoints, preExtracted, newImportResolver(files, aliases, nil))
}

func ReverseDependents(cwd string, allFiles []string, changedFiles map[string]bool) map[string]bool {
	aliases := loadTSConfigAliases(cwd)
	g := BuildDepGraph(cwd, allFiles, aliases)

	rev := make(map[string][]string)
	for from, tos := range g.Edges {
		for _, to := range tos {
			rev[to] = append(rev[to], from)
		}
	}

	affected := make(map[string]bool, len(changedFiles))
	var queue []string
	for f := range changedFiles {
		norm := filepath.ToSlash(f)
		affected[norm] = true
		queue = append(queue, norm)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, dep := range rev[cur] {
			if !affected[dep] {
				affected[dep] = true
				queue = append(queue, dep)
			}
		}
	}
	return affected
}

func buildDepGraph(cwd string, files []string, preExtracted map[string][]ExtractedImport, resolver importResolver) *DepGraph {
	if len(resolver.roots) > 0 {
		resolver.cwd = cwd
	}
	modPrefix := loadGoModulePrefix(cwd)
	modSlash := ""
	if modPrefix != "" {
		modSlash = modPrefix + "/"
	}

	var dirFiles map[string][]string
	if modSlash != "" {
		dirFiles = make(map[string][]string)
		for _, file := range files {
			norm := filepath.ToSlash(file)
			dir := path.Dir(norm)
			dirFiles[dir] = append(dirFiles[dir], norm)
		}
	}

	g := &DepGraph{
		Edges:        make(map[string][]string, len(files)),
		RawImports:   make(map[string][]ExtractedImport, len(files)),
		ModulePrefix: modPrefix,
	}

	seenEdge := make(map[string]bool, 8)
	for _, rel := range files {
		norm := rel
		if os.PathSeparator != '/' {
			norm = filepath.ToSlash(rel)
		}

		var imps []ExtractedImport
		if preExtracted != nil {
			var ok bool
			imps, ok = preExtracted[norm]
			if !ok {
				continue
			}
		} else {
			data, err := os.ReadFile(filepath.Join(cwd, rel))
			if err != nil {
				continue
			}
			imps = ExtractImports(string(data))
		}
		g.RawImports[norm] = imps

		clear(seenEdge)
		for _, imp := range imps {
			if modSlash != "" && strings.HasPrefix(imp.Specifier, modSlash) {
				pkgDir := imp.Specifier[len(modSlash):]
				for _, targetFile := range dirFiles[pkgDir] {
					if targetFile != norm && !seenEdge[targetFile] {
						seenEdge[targetFile] = true
						g.Edges[norm] = append(g.Edges[norm], targetFile)
					}
				}
				continue
			}

			target := resolver.target(norm, imp.Specifier)
			if target != "" && target != norm {
				if !seenEdge[target] {
					seenEdge[target] = true
					g.Edges[norm] = append(g.Edges[norm], target)
				}
			} else if !seenEdge[imp.Specifier] {
				seenEdge[imp.Specifier] = true
				g.Edges[norm] = append(g.Edges[norm], imp.Specifier)
			}
		}
	}
	return g
}

func checkEntrypointBoundariesFromImports(cwd string, files []string, entrypoints []string, preExtracted map[string][]ExtractedImport, resolver importResolver) []ir.Finding {
	resolver.cwd = cwd
	type modRule struct {
		dir        string
		entrypoint string
		epNoExt    string
	}
	mods := make([]modRule, 0, len(entrypoints))
	for _, ep := range entrypoints {
		norm := filepath.ToSlash(filepath.Clean(ep))
		mods = append(mods, modRule{
			dir:        filepath.ToSlash(filepath.Dir(norm)),
			entrypoint: norm,
			epNoExt:    strings.TrimSuffix(norm, filepath.Ext(norm)),
		})
	}

	var findings []ir.Finding
	for _, rel := range files {
		norm := rel
		if os.PathSeparator != '/' {
			norm = filepath.ToSlash(rel)
		}
		imps, ok := preExtracted[norm]
		if !ok {
			continue
		}
		for _, imp := range imps {
			target := resolver.target(norm, imp.Specifier)
			paths := []string{target}
			if target == "" {
				paths = resolveSpecifierPaths(norm, imp.Specifier, resolver.aliases)
			}
			for _, m := range mods {
				if norm == m.entrypoint || strings.HasPrefix(norm, m.dir+"/") {
					continue
				}
				for _, resolved := range paths {
					if !strings.HasPrefix(resolved, m.dir+"/") || resolved == m.entrypoint {
						continue
					}
					if target == "" && strings.TrimSuffix(resolved, filepath.Ext(resolved)) == m.epNoExt {
						continue
					}
					findings = append(findings, ir.Finding{
						File:    norm,
						Line:    imp.Line,
						Message: fmt.Sprintf("Direct internal import %q bypasses module entrypoint %q", imp.Specifier, m.entrypoint),
						Snippet: imp.snippetOrSpec(),
					})
					break
				}
			}
		}
	}
	return findings
}

func loadTSConfigFile(cfgPath string, visited map[string]bool) (string, map[string][]string) {
	abs, err := filepath.Abs(cfgPath)
	if err != nil {
		abs = cfgPath
	}
	if visited[abs] {
		return "", nil
	}
	visited[abs] = true

	data, err := os.ReadFile(abs)
	if err != nil {
		return "", nil
	}
	var cfg tsConfigData
	if err := json.Unmarshal([]byte(StripJSONC(string(data))), &cfg); err != nil {
		return "", nil
	}

	baseURL := ""
	paths := make(map[string][]string)
	if cfg.Extends != "" {
		parentPath := cfg.Extends
		if !filepath.IsAbs(parentPath) {
			parentPath = filepath.Join(filepath.Dir(abs), parentPath)
		}
		if !strings.HasSuffix(parentPath, ".json") {
			if _, err := os.Stat(parentPath + ".json"); err == nil {
				parentPath += ".json"
			}
		}
		pBase, pPaths := loadTSConfigFile(parentPath, visited)
		baseURL = pBase
		for k, v := range pPaths {
			paths[k] = append([]string(nil), v...)
		}
	}
	if cfg.CompilerOptions.BaseURL != "" {
		baseURL = cfg.CompilerOptions.BaseURL
	}
	for k, v := range cfg.CompilerOptions.Paths {
		paths[k] = append([]string(nil), v...)
	}
	return baseURL, paths
}

func loadTSConfigAliases(cwd string) map[string][]string {
	aliases := make(map[string][]string)
	for _, name := range []string{"tsconfig.json", "jsconfig.json"} {
		cfgPath := filepath.Join(cwd, name)
		if _, err := os.Stat(cfgPath); err != nil {
			continue
		}
		base, paths := loadTSConfigFile(cfgPath, make(map[string]bool))
		for alias, targets := range paths {
			if len(targets) == 0 {
				continue
			}
			k := strings.TrimSuffix(alias, "*")
			for _, t := range targets {
				v := strings.TrimSuffix(t, "*")
				if base != "" && base != "." {
					v = filepath.ToSlash(filepath.Join(base, v))
				}
				v = strings.TrimPrefix(v, "./")
				aliases[k] = append(aliases[k], v)
			}
		}
		if len(aliases) > 0 {
			break
		}
	}
	return aliases
}

func loadGoModulePrefix(cwd string) string {
	data, err := os.ReadFile(filepath.Join(cwd, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	return ""
}
