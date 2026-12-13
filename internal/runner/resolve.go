package runner

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/noponoponopo/nut/internal/engine"
	"github.com/noponoponopo/nut/internal/glob"
	"github.com/noponoponopo/nut/internal/ir"
)

type ResolvedDefine struct {
	Name            string
	Includes        []string
	Excludes        []string
	Union           []string
	Intersect       []string
	Subtract        []string
	Env             map[string]string
	NoDefaultIgnore bool
	Raw             ir.RawBlock
}

type SpecContext struct {
	Cwd            string
	Spec           ir.NutSpec
	Defines        map[string]*ResolvedDefine
	Engines        map[string]ir.RawBlock
	ImportSyntaxes map[string]ir.RawBlock
	Exceptions     []ir.RawBlock
	Tools          map[string]ir.RawBlock
	Workflows      map[string]ir.RawBlock
	BlocksByName   map[string]ir.RawBlock
	DuplicateNames []string
	ChangedSet     map[string]bool
	ChangedActive  bool
	MaxJobs        int
	NoCache        bool
	Seed           string

	mu           sync.Mutex
	fileCache    map[string][]string
	allFileCache map[string][]string
	inflight     map[string]*resolveCall
}

type resolveCall struct {
	wg    sync.WaitGroup
	files []string
	err   error
}

func BuildSpecContext(cwd string, spec ir.NutSpec) (*SpecContext, error) {
	blocksByName := make(map[string]ir.RawBlock, len(spec.Blocks))
	var rawDefines map[string]ir.RawBlock
	var engines map[string]ir.RawBlock
	var importSyntaxes map[string]ir.RawBlock
	var tools map[string]ir.RawBlock
	var workflows map[string]ir.RawBlock
	var exceptions []ir.RawBlock
	var dupNames []string
	var seenDup map[string]bool

	for _, b := range spec.Blocks {
		if _, exists := blocksByName[b.Name]; exists && b.Category != ir.CategoryExample {
			if seenDup == nil {
				seenDup = make(map[string]bool)
			}
			if !seenDup[b.Name] {
				seenDup[b.Name] = true
				dupNames = append(dupNames, b.Name)
			}
		}
		blocksByName[b.Name] = b
		switch b.Category {
		case ir.CategoryDefine:
			if b.Keyword == "engine" || b.Keyword == "plugin" {
				if engines == nil {
					engines = make(map[string]ir.RawBlock)
				}
				engines[strings.ToLower(b.Name)] = b
			} else if b.Keyword == "import-syntax" {
				if importSyntaxes == nil {
					importSyntaxes = make(map[string]ir.RawBlock)
				}
				importSyntaxes[strings.ToLower(b.Name)] = b
			} else {
				if rawDefines == nil {
					rawDefines = make(map[string]ir.RawBlock)
				}
				rawDefines[b.Name] = b
			}
		case ir.CategoryOperate:
			switch b.Keyword {
			case "exception":
				exceptions = append(exceptions, b)
			case "tool":
				if tools == nil {
					tools = make(map[string]ir.RawBlock)
				}
				tools[b.Name] = b
			case "workflow":
				if workflows == nil {
					workflows = make(map[string]ir.RawBlock)
				}
				workflows[b.Name] = b
			}
		}
	}

	if engines == nil {
		engines = make(map[string]ir.RawBlock)
	}
	if tools == nil {
		tools = make(map[string]ir.RawBlock)
	}
	if workflows == nil {
		workflows = make(map[string]ir.RawBlock)
	}
	defines := make(map[string]*ResolvedDefine, len(rawDefines))

	var resolveDefine func(name string, visiting map[string]bool) (*ResolvedDefine, error)
	resolveDefine = func(name string, visiting map[string]bool) (*ResolvedDefine, error) {
		if d, ok := defines[name]; ok {
			return d, nil
		}
		b, ok := rawDefines[name]
		if !ok {
			return nil, fmt.Errorf("unknown define %q", name)
		}
		if visiting[name] {
			return nil, fmt.Errorf("circular define inheritance involving %q", name)
		}
		visiting[name] = true
		defer delete(visiting, name)

		res := &ResolvedDefine{
			Name:            name,
			NoDefaultIgnore: b.HasFlag("no-default-ignore"),
			Raw:             b,
			Union:           splitGlobList(b.Fields["union"]),
			Intersect:       splitGlobList(b.Fields["intersect"]),
			Subtract:        splitGlobList(b.Fields["subtract"]),
		}

		if b.Extends != "" {
			parent, err := resolveDefine(b.Extends, visiting)
			if err != nil {
				return nil, fmt.Errorf("define %q extends %q: %w", name, b.Extends, err)
			}
			res.Includes = append(res.Includes, parent.Includes...)
			res.Excludes = append(res.Excludes, parent.Excludes...)
			if parent.NoDefaultIgnore {
				res.NoDefaultIgnore = true
			}
			if len(parent.Env) > 0 {
				res.Env = make(map[string]string, len(parent.Env))
				for k, v := range parent.Env {
					res.Env[k] = v
				}
			}
		}

		for _, ref := range res.Union {
			if _, ok := rawDefines[ref]; ok {
				if _, err := resolveDefine(ref, visiting); err != nil {
					return nil, err
				}
			}
		}
		for _, ref := range res.Intersect {
			if _, ok := rawDefines[ref]; ok {
				if _, err := resolveDefine(ref, visiting); err != nil {
					return nil, err
				}
			}
		}
		for _, ref := range res.Subtract {
			if _, ok := rawDefines[ref]; ok {
				if _, err := resolveDefine(ref, visiting); err != nil {
					return nil, err
				}
			}
		}

		res.Includes = append(res.Includes, splitGlobList(b.Fields["include"])...)
		res.Includes = append(res.Includes, splitGlobList(b.Fields["files"])...)
		res.Excludes = append(res.Excludes, splitGlobList(b.Fields["exclude"])...)

		for _, entry := range b.Fields["env"] {
			if k, v, ok := strings.Cut(entry, "="); ok {
				if res.Env == nil {
					res.Env = make(map[string]string)
				}
				res.Env[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}

		for _, line := range b.Lines {
			if b.Keyword == "env" && strings.Contains(line, "=") {
				if k, v, ok := strings.Cut(line, "="); ok {
					if res.Env == nil {
						res.Env = make(map[string]string)
					}
					res.Env[strings.TrimSpace(k)] = strings.TrimSpace(v)
				}
			} else if strings.HasPrefix(line, "!") {
				res.Excludes = append(res.Excludes, strings.TrimSpace(line[1:]))
			} else {
				res.Includes = append(res.Includes, line)
			}
		}

		defines[name] = res
		return res, nil
	}

	if len(rawDefines) > 0 {
		visiting := make(map[string]bool, len(rawDefines))
		for name := range rawDefines {
			if _, err := resolveDefine(name, visiting); err != nil {
				return nil, err
			}
		}
	}

	return &SpecContext{
		Cwd:            cwd,
		Spec:           spec,
		Defines:        defines,
		Engines:        engines,
		ImportSyntaxes: importSyntaxes,
		Exceptions:     exceptions,
		Tools:          tools,
		Workflows:      workflows,
		BlocksByName:   blocksByName,
		DuplicateNames: dupNames,
	}, nil
}

func DetectGitChangedFiles(cwd, baseRef string) (map[string]bool, error) {
	changed := make(map[string]bool)
	if baseRef != "" {
		resolve := exec.Command("git", "rev-parse", "--verify", "--end-of-options", baseRef+"^{commit}")
		resolve.Dir = cwd
		ref, err := resolve.Output()
		if err != nil {
			return nil, fmt.Errorf("invalid git base %q: %w", baseRef, err)
		}
		cmd := exec.Command("git", "diff", "--name-only", "-z", strings.TrimSpace(string(ref))+"...HEAD", "--")
		cmd.Dir = cwd
		out, err := cmd.Output()
		if err != nil {
			return nil, err
		}
		for path := range strings.SplitSeq(string(out), "\x00") {
			if path != "" {
				changed[filepath.ToSlash(path)] = true
			}
		}
		return changed, nil
	}

	cmd := exec.Command("git", "status", "--porcelain=v1", "-z", "--untracked-files=all")
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	entries := strings.Split(string(out), "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}
		changed[filepath.ToSlash(entry[3:])] = true
		if strings.ContainsAny(entry[:2], "RC") {
			i++
		}
	}

	return changed, nil
}

func ExpandAffectedFiles(cwd string, changed map[string]bool) map[string]bool {
	if len(changed) == 0 {
		return changed
	}
	allFiles, err := glob.ScanFiles(cwd, []string{"**/*.{go,ts,tsx,mts,cts,js,jsx,mjs,cjs,vue,svelte,py,rs,java,kt,kts,swift,dart,c,cc,cpp,cxx,h,hh,hpp,hxx,cs,rb,php,ex,exs,scala,zig,lua}"}, nil)
	if err != nil || len(allFiles) == 0 {
		return changed
	}
	return engine.ReverseDependents(cwd, allFiles, changed)
}

func (c *SpecContext) ResolveAllTargetFiles(target string) ([]string, error) {
	if target == "" {
		return nil, nil
	}
	c.mu.Lock()
	if c.allFileCache != nil {
		if cached, ok := c.allFileCache[target]; ok {
			c.mu.Unlock()
			return cached, nil
		}
	}
	if c.inflight != nil {
		if call, ok := c.inflight[target]; ok {
			c.mu.Unlock()
			call.wg.Wait()
			return call.files, call.err
		}
	} else {
		c.inflight = make(map[string]*resolveCall)
	}
	call := &resolveCall{}
	call.wg.Add(1)
	c.inflight[target] = call
	c.mu.Unlock()

	files, err := c.resolveRawTarget(target)
	call.files = files
	call.err = err

	c.mu.Lock()
	delete(c.inflight, target)
	if err == nil {
		if c.allFileCache == nil {
			c.allFileCache = make(map[string][]string)
		}
		c.allFileCache[target] = files
	}
	c.mu.Unlock()
	call.wg.Done()
	return files, err
}

func (c *SpecContext) ResolveTargetFiles(target string) ([]string, error) {
	if target == "" {
		return nil, nil
	}

	if !c.ChangedActive {
		return c.ResolveAllTargetFiles(target)
	}

	c.mu.Lock()
	if c.fileCache != nil {
		if cached, ok := c.fileCache[target]; ok {
			c.mu.Unlock()
			return cached, nil
		}
	}
	c.mu.Unlock()

	files, err := c.ResolveAllTargetFiles(target)
	if err != nil {
		return nil, err
	}

	filtered := make([]string, 0, len(files))
	for _, f := range files {
		if c.ChangedSet[f] {
			filtered = append(filtered, f)
		}
	}

	c.mu.Lock()
	if c.fileCache == nil {
		c.fileCache = make(map[string][]string)
	}
	c.fileCache[target] = filtered
	c.mu.Unlock()
	return filtered, nil
}

func DiscoverSpecFiles(cwd string, explicit []string) ([]string, error) {
	if len(explicit) == 0 {
		if envSpec := strings.TrimSpace(os.Getenv("NUT_SPEC")); envSpec != "" {
			return DiscoverSpecFiles(cwd, []string{envSpec})
		}
		if entry, ok := findDirEntrypoint(cwd, cwd); ok {
			return []string{entry}, nil
		}
		return glob.ScanFiles(cwd, []string{"specs/**/*.{nut,md}"}, []string{"**/.nut-report.md"})
	}

	seen := make(map[string]bool)
	var out []string
	add := func(rel string) {
		rel = filepath.ToSlash(rel)
		if !seen[rel] {
			seen[rel] = true
			out = append(out, rel)
		}
	}

	for _, p := range explicit {
		full := p
		if !filepath.IsAbs(full) {
			full = filepath.Join(cwd, p)
		}
		if info, err := os.Stat(full); err == nil {
			if !info.IsDir() {
				rel, err := filepath.Rel(cwd, full)
				if err != nil {
					rel = p
				}
				add(rel)
				continue
			}
			if entry, ok := findDirEntrypoint(cwd, full); ok {
				add(entry)
				continue
			}
			relDir, err := filepath.Rel(cwd, full)
			if err != nil {
				relDir = p
			}
			relDir = filepath.ToSlash(relDir)
			pattern := "**/*.{nut,md}"
			if relDir != "." && relDir != "" {
				pattern = strings.TrimSuffix(relDir, "/") + "/**/*.{nut,md}"
			}
			matches, err := glob.ScanFiles(cwd, []string{pattern}, []string{"**/.nut-report.md"})
			if err != nil {
				return nil, err
			}
			if len(matches) == 0 {
				return nil, fmt.Errorf("no spec files found in directory %q", p)
			}
			for _, m := range matches {
				add(m)
			}
			continue
		}
		matches, err := glob.ScanFiles(cwd, []string{p}, nil)
		if err != nil {
			return nil, err
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("no spec files matched %q", p)
		}
		for _, m := range matches {
			add(m)
		}
	}
	sort.Strings(out)
	return out, nil
}

func findDirEntrypoint(cwd, dir string) (string, bool) {
	for _, entry := range []string{"SPEC.nut", "SPEC.md", "nut.md"} {
		full := filepath.Join(dir, entry)
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			rel, err := filepath.Rel(cwd, full)
			if err != nil {
				rel = full
			}
			return filepath.ToSlash(rel), true
		}
	}
	return "", false
}

func splitCSV(vals []string) []string {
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

func splitGlobList(values []string) []string {
	var patterns []string
	for _, value := range values {
		start := 0
		for i := 0; i < len(value); i++ {
			switch value[i] {
			case '{':
				if end := strings.IndexByte(value[i+1:], '}'); end >= 0 {
					i += end + 1
				}
			case ',':
				if pattern := strings.TrimSpace(value[start:i]); pattern != "" {
					patterns = append(patterns, pattern)
				}
				start = i + 1
			}
		}
		if pattern := strings.TrimSpace(value[start:]); pattern != "" {
			patterns = append(patterns, pattern)
		}
	}
	return patterns
}

func (c *SpecContext) resolveRawTarget(target string) ([]string, error) {
	if target == "" {
		return nil, nil
	}
	if def, ok := c.Defines[target]; ok {
		return c.resolveDefineFiles(def)
	}
	var includes, excludes []string
	for _, p := range splitGlobList([]string{target}) {
		if strings.HasPrefix(p, "!") {
			excludes = append(excludes, strings.TrimSpace(p[1:]))
		} else {
			includes = append(includes, p)
		}
	}
	return glob.ScanFiles(c.Cwd, includes, excludes)
}

func (c *SpecContext) resolveDefineFiles(def *ResolvedDefine) ([]string, error) {
	if len(def.Union) == 0 && len(def.Intersect) == 0 && len(def.Subtract) == 0 {
		if len(def.Includes) == 0 {
			return nil, nil
		}
		return glob.ScanFilesWithOptions(c.Cwd, def.Includes, def.Excludes, glob.ScanOptions{NoDefaultIgnore: def.NoDefaultIgnore})
	}

	fileSet := make(map[string]bool)
	hasBase := false

	if len(def.Includes) > 0 {
		base, err := glob.ScanFilesWithOptions(c.Cwd, def.Includes, def.Excludes, glob.ScanOptions{NoDefaultIgnore: def.NoDefaultIgnore})
		if err != nil {
			return nil, err
		}
		for _, f := range base {
			fileSet[f] = true
		}
		hasBase = true
	}

	for _, u := range def.Union {
		fs, err := c.resolveRawTarget(u)
		if err != nil {
			return nil, err
		}
		for _, f := range fs {
			fileSet[f] = true
		}
		hasBase = true
	}

	for _, inter := range def.Intersect {
		fs, err := c.resolveRawTarget(inter)
		if err != nil {
			return nil, err
		}
		other := make(map[string]bool, len(fs))
		for _, f := range fs {
			other[f] = true
		}
		if !hasBase {
			fileSet = other
			hasBase = true
		} else {
			for f := range fileSet {
				if !other[f] {
					delete(fileSet, f)
				}
			}
		}
	}

	for _, sub := range def.Subtract {
		fs, err := c.resolveRawTarget(sub)
		if err != nil {
			return nil, err
		}
		for _, f := range fs {
			delete(fileSet, f)
		}
	}

	if len(def.Excludes) > 0 && (len(def.Union) > 0 || len(def.Intersect) > 0) {
		for f := range fileSet {
			for _, ex := range def.Excludes {
				if glob.Match(ex, f) {
					delete(fileSet, f)
					break
				}
			}
		}
	}

	out := make([]string, 0, len(fileSet))
	for f := range fileSet {
		out = append(out, f)
	}
	sort.Strings(out)
	return out, nil
}
