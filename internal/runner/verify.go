package runner

import (
	"fmt"
	"maps"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/noponoponopo/nut/internal/engine"
	"github.com/noponoponopo/nut/internal/ir"
)

func InferGuarantee(block ir.RawBlock) ir.GuaranteeLevel {
	if g := ir.GuaranteeLevel(strings.ToLower(block.Field("guarantee"))); g != "" {
		return g
	}
	if g := ir.GuaranteeLevel(strings.ToLower(block.Field("level"))); g != "" {
		return g
	}
	if block.Category == ir.CategoryEnforce {
		return ir.GuaranteeType
	}
	eng := detectVerifyEngine(nil, block)
	switch eng {
	case "adapter:ast-grep", "adapter:semgrep", "builtin:imports", "builtin:pattern", "builtin:logic":
		return ir.GuaranteeStatic
	case "builtin:structured", "builtin:fs", "builtin:docs":
		return ir.GuaranteeContract
	case "builtin:shell":
		cmd := block.Field("run")
		if cmd == "" {
			cmd = block.Field("cmd")
		}
		if cmd == "" {
			cmd = block.Field("command")
		}
		return engine.InferShellGuarantee(cmd)
	default:
		return ir.GuaranteeCustom
	}
}

func RunVerifications(ctx *SpecContext, onlyNames map[string]bool) []ir.CheckResult {
	for _, name := range slices.Sorted(maps.Keys(onlyNames)) {
		b, ok := ctx.BlocksByName[name]
		if !ok || !isVerification(b) {
			return []ir.CheckResult{errorCheck(ir.RawBlock{Name: name}, ir.GuaranteeCustom, "builtin:dag", fmt.Errorf("unknown verification or enforcement block %q", name))}
		}
	}
	if len(onlyNames) > 0 {
		onlyNames = withPrerequisites(ctx, onlyNames)
	}
	var targets []ir.RawBlock
	for _, b := range ctx.Spec.Blocks {
		if !isVerification(b) {
			continue
		}
		if len(onlyNames) > 0 && !onlyNames[b.Name] {
			continue
		}
		targets = append(targets, b)
	}

	now := time.Now().UTC()
	vb, _ := LoadViolationBaseline(ctx.Cwd)
	globalEnv := mergeGlobalEnv(ctx)
	runCache := newRunHashCache(ctx.Cwd)

	results := make([]ir.CheckResult, len(targets))
	idxByName := make(map[string]int, len(targets))
	for i, b := range targets {
		idxByName[b.Name] = i
	}

	deps := make([][]int, len(targets))
	inDegree := make([]int, len(targets))
	dependents := make([][]int, len(targets))

	for i, b := range targets {
		for _, dn := range dependencies(b) {
			di, ok := idxByName[dn]
			if !ok {
				results[i] = errorCheck(b, InferGuarantee(b), "builtin:dag", fmt.Errorf("%q depends on unknown or non-verification block %q", b.Name, dn))
				continue
			}
			deps[i] = append(deps[i], di)
			dependents[di] = append(dependents[di], i)
			inDegree[i]++
		}
	}

	maxJobs := ctx.MaxJobs
	if maxJobs <= 0 {
		maxJobs = max(runtime.GOMAXPROCS(0), 2)
	}
	sem := make(chan struct{}, maxJobs)

	var lockMu sync.Mutex
	lockGroups := make(map[string]*sync.Mutex)
	getLock := func(group string) *sync.Mutex {
		lockMu.Lock()
		defer lockMu.Unlock()
		m, ok := lockGroups[group]
		if !ok {
			m = &sync.Mutex{}
			lockGroups[group] = m
		}
		return m
	}

	done := make([]bool, len(targets))
	processed := 0

	for processed < len(targets) {
		var ready []int
		for i := range targets {
			if !done[i] && inDegree[i] == 0 {
				ready = append(ready, i)
			}
		}
		if len(ready) == 0 {

			for i, b := range targets {
				if !done[i] {
					results[i] = errorCheck(b, InferGuarantee(b), "builtin:dag", fmt.Errorf("cyclic `depends-on` dependency involving %q", b.Name))
					done[i] = true
					processed++
				}
			}
			break
		}

		var wg sync.WaitGroup
		for _, i := range ready {
			done[i] = true
			processed++
			if results[i].Status == ir.StatusError {
				continue
			}
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				b := targets[idx]

				for _, dIdx := range deps[idx] {
					st := results[dIdx].Status
					if st != ir.StatusPass && st != ir.StatusWarn && st != ir.StatusSkipped {
						results[idx] = ir.CheckResult{
							Name:      b.Name,
							Category:  b.Category,
							Status:    ir.StatusSkipped,
							Guarantee: InferGuarantee(b),
							Summary:   fmt.Sprintf("Skipped because prerequisite %q finished with %s", targets[dIdx].Name, st),
							Narrative: b.Location.Narrative,
							Location:  b.Location,
							Evidence:  ir.Evidence{Engine: "builtin:dag"},
						}
						return
					}
				}

				sem <- struct{}{}
				defer func() { <-sem }()

				group := b.Field("lock")
				if group == "" && b.HasFlag("serial") {
					group = "__serial__"
				}
				if group != "" {
					m := getLock(group)
					m.Lock()
					defer m.Unlock()
				}

				results[idx] = executeSingleVerification(ctx, b, globalEnv, vb, runCache, now)
			}(i)
		}
		wg.Wait()

		for _, i := range ready {
			for _, depIdx := range dependents[i] {
				inDegree[depIdx]--
			}
		}
	}

	if expired := CheckExpiredExceptions(ctx, now); len(expired) > 0 {
		results = append(results, expired...)
	}
	return results
}

func RunTangle(ctx *SpecContext, onlyNames map[string]bool) []ir.CheckResult {
	var results []ir.CheckResult
	for _, b := range ctx.Spec.Blocks {
		if b.Category != ir.CategoryEnforce {
			continue
		}
		if len(onlyNames) > 0 && !onlyNames[b.Name] {
			continue
		}
		results = append(results, engine.RunEnforceBlock(ctx.Cwd, b, "tangle"))
	}
	return results
}

func resolveVerifyEngine(ctx *SpecContext, via string) string {
	via = strings.ToLower(via)
	if ctx != nil {
		if _, ok := ctx.Engines[via]; ok {
			return "custom:" + via
		}
	}
	switch via {
	case "ast-grep", "sg":
		return "adapter:ast-grep"
	case "semgrep":
		return "adapter:semgrep"
	case "imports":
		return "builtin:imports"
	case "structured", "json", "yaml", "toml":
		return "builtin:structured"
	case "fs":
		return "builtin:fs"
	case "docs":
		return "builtin:docs"
	case "shell", "cmd":
		return "builtin:shell"
	case "pattern":
		return "builtin:pattern"
	case "logic":
		return "builtin:logic"
	}
	return ""
}

func detectVerifyEngine(ctx *SpecContext, block ir.RawBlock) string {
	if block.Via != "" {
		if eng := resolveVerifyEngine(ctx, block.Via); eng != "" || ctx != nil {
			return eng
		}
	}
	hasShellCmd := block.Field("run") != "" || block.Field("cmd") != "" || block.Field("command") != ""
	if engine.HasLogicRules(block) || (!hasShellCmd && (block.Keyword == "invariant" || block.Keyword == "contract" || block.Keyword == "proof")) {
		return "builtin:logic"
	}
	if len(block.Fields["forbid-import"]) > 0 ||
		len(block.Fields["no-import"]) > 0 ||
		len(block.Fields["allow-import"]) > 0 ||
		block.HasFlag("no-cycles") ||
		len(block.Fields["forbid-transitive-import"]) > 0 ||
		len(block.Fields["entrypoint"]) > 0 ||
		len(block.Fields["forbid-internal-import"]) > 0 {
		return "builtin:imports"
	}
	if engine.HasFSRules(block) {
		return "builtin:fs"
	}
	if engine.HasDocsRules(block) {
		return "builtin:docs"
	}
	if engine.HasStructuredRules(block) {
		return "builtin:structured"
	}
	if block.Field("run") != "" || block.Field("cmd") != "" || block.Field("command") != "" {
		return "builtin:shell"
	}
	return "builtin:pattern"
}

func mergeGlobalEnv(ctx *SpecContext) map[string]string {
	env := make(map[string]string)
	for _, d := range ctx.Defines {
		for k, v := range d.Env {
			env[k] = v
		}
	}
	if ctx.Cwd != "" {
		env["NUT_ROOT"] = ctx.Cwd
	}
	if ctx.Seed != "" {
		env["NUT_SEED"] = ctx.Seed
	}
	return env
}

func isPureEngine(eng string) bool {
	switch eng {
	case "builtin:imports", "builtin:pattern", "builtin:structured":
		return true
	}
	return false
}

func executeSingleVerification(ctx *SpecContext, b ir.RawBlock, globalEnv map[string]string, vb *ViolationBaseline, runCache *runHashCache, now time.Time) ir.CheckResult {

	if ok, reason, whenErr := EvaluateWhen(ctx.Cwd, b.Fields["when"]); whenErr != nil {
		return errorCheck(b, InferGuarantee(b), "builtin:when", whenErr)
	} else if !ok {
		return ir.CheckResult{
			Name:      b.Name,
			Category:  b.Category,
			Status:    ir.StatusSkipped,
			Guarantee: InferGuarantee(b),
			Summary:   reason,
			Narrative: b.Location.Narrative,
			Location:  b.Location,
			Evidence:  ir.Evidence{Engine: "builtin:when"},
		}
	}

	if b.Category == ir.CategoryEnforce {
		return engine.RunEnforceBlock(ctx.Cwd, b, "check")
	}

	if b.Target == "" && b.Extends != "" {
		if parent, ok := ctx.BlocksByName[b.Extends]; ok {
			b.Target = parent.Target
		}
	}

	guarantee := InferGuarantee(b)
	eng := detectVerifyEngine(ctx, b)
	if eng == "" {
		return errorCheck(b, guarantee, "builtin:verify", fmt.Errorf("unknown engine %q", b.Via))
	}

	if ctx.ChangedActive && (eng == "builtin:shell" || strings.HasPrefix(eng, "custom:")) {
		watchTarget := b.Field("watch")
		if watchTarget == "" && eng == "builtin:shell" {
			watchTarget = b.Target
		}
		if watchTarget != "" {
			matched, err := ctx.ResolveTargetFiles(watchTarget)
			if err == nil && len(matched) == 0 {
				return ir.CheckResult{
					Name:      b.Name,
					Category:  b.Category,
					Status:    ir.StatusSkipped,
					Guarantee: guarantee,
					Summary:   "Skipped (--changed: no watched files modified)",
					Narrative: b.Location.Narrative,
					Location:  b.Location,
					Evidence:  ir.Evidence{Engine: eng},
				}
			}
		}
	}

	var res ir.CheckResult
	if strings.HasPrefix(eng, "custom:") {
		engName := strings.TrimPrefix(eng, "custom:")
		engDef := ctx.Engines[engName]
		tmpl := engDef.Field("run")
		if tmpl == "" {
			tmpl = engDef.Field("cmd")
		}
		if tmpl == "" {
			tmpl = engDef.Field("command")
		}
		if g := ir.GuaranteeLevel(strings.ToLower(engDef.Field("guarantee"))); g != "" && b.Field("guarantee") == "" {
			guarantee = g
		}
		files, err := ctx.ResolveTargetFiles(b.Target)
		if err != nil {
			return errorCheck(b, guarantee, eng, err)
		}
		if ctx.ChangedActive && b.Target != "" && len(files) == 0 {
			return skippedChangedCheck(b, guarantee, eng)
		}
		renderedCmd, cleanup := engine.RenderCustomEngineCommand(tmpl, b, files)
		defer cleanup()

		cloned := b
		cloned.Fields = copyFields(b.Fields)
		cloned.Fields["run"] = []string{renderedCmd}
		res = engine.RunShellCheck(ctx.Cwd, cloned, globalEnv, guarantee)
		res.Evidence.Engine = eng
		res.Evidence.CheckedFiles = len(files)

		fmtType := engDef.Field("format")
		if fmtType == "" {
			fmtType = b.Field("format")
		}
		if fmtType != "" {
			if parsed, ok := engine.ParseStructuredPluginFindings(fmtType, res.Evidence.Stdout); ok {
				res.Evidence.Findings = parsed
				if len(parsed) > 0 {
					res.Status = ir.StatusFail
					res.Summary = fmt.Sprintf("%s reported %d finding(s)", eng, len(parsed))
				}
			}
		}
	} else if eng == "builtin:shell" {
		res = engine.RunShellCheck(ctx.Cwd, b, globalEnv, guarantee)
	} else if eng == "builtin:logic" {
		if ctx.ChangedActive && !logicBlockHasChangedTarget(ctx, b) {
			return skippedChangedCheck(b, guarantee, eng)
		}

		res = engine.RunLogicCheck(ctx.Cwd, b, ctx.ResolveAllTargetFiles, guarantee)
	} else {
		files, err := ctx.ResolveTargetFiles(b.Target)
		if err != nil {
			return errorCheck(b, guarantee, eng, err)
		}
		if ctx.ChangedActive && b.Target != "" && len(files) == 0 {
			return skippedChangedCheck(b, guarantee, eng)
		}

		cacheKey := ""
		if !ctx.NoCache && isPureEngine(eng) && len(files) > 0 {
			cacheKey = computePureCacheKeyWithRunCache(runCache, ctx.Cwd, b, eng, files, ctx.ImportSyntaxes)
			if cached, ok := LoadCachedCheck(ctx.Cwd, cacheKey); ok {
				return ApplyExceptionsAndBaseline(ctx, *cached, b, vb, now)
			}
		}

		switch eng {
		case "adapter:ast-grep":
			res = engine.RunAstGrepCheck(ctx.Cwd, b, files, guarantee)
		case "adapter:semgrep":
			res = engine.RunSemgrepCheck(ctx.Cwd, b, files, guarantee)
		case "builtin:imports":
			res = engine.RunImportCheckWithOptions(ctx.Cwd, b, files, guarantee, engine.ImportCheckOptions{Syntaxes: ctx.ImportSyntaxes})
		case "builtin:fs":
			res = engine.RunFSCheck(ctx.Cwd, b, files, guarantee)
		case "builtin:docs":
			res = engine.RunDocsCheck(ctx.Cwd, b, files, guarantee)
		case "builtin:structured":
			res = engine.RunStructuredCheck(ctx.Cwd, b, files, guarantee)
		default:
			res = engine.RunPatternCheck(ctx.Cwd, b, files, guarantee)
		}

		if cacheKey != "" && (res.Status == ir.StatusPass || res.Status == ir.StatusFail) {
			SaveCachedCheck(ctx.Cwd, cacheKey, res)
		}
	}

	return ApplyExceptionsAndBaseline(ctx, res, b, vb, now)
}

func copyFields(in map[string][]string) map[string][]string {
	out := make(map[string][]string, len(in))
	for k, v := range in {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func skippedChangedCheck(b ir.RawBlock, g ir.GuaranteeLevel, eng string) ir.CheckResult {
	return ir.CheckResult{
		Name:      b.Name,
		Category:  b.Category,
		Status:    ir.StatusSkipped,
		Guarantee: g,
		Summary:   "Skipped (--changed: no matching modified files)",
		Narrative: b.Location.Narrative,
		Location:  b.Location,
		Evidence:  ir.Evidence{Engine: eng},
	}
}

func logicBlockHasChangedTarget(ctx *SpecContext, b ir.RawBlock) bool {
	if b.Target != "" {
		files, err := ctx.ResolveTargetFiles(b.Target)
		if err != nil || len(files) > 0 {
			return true
		}
	}
	body := b.Body
	referencedAny := b.Target != ""
	for defName := range ctx.Defines {
		if strings.Contains(body, defName) {
			referencedAny = true
			files, err := ctx.ResolveTargetFiles(defName)
			if err != nil || len(files) > 0 {
				return true
			}
		}
	}
	return !referencedAny
}

func isVerification(b ir.RawBlock) bool {
	return b.Category == ir.CategoryVerify || b.Category == ir.CategoryEnforce
}

func dependencies(b ir.RawBlock) []string {
	return append(splitCSV(b.Fields["depends-on"]), splitCSV(b.Fields["after"])...)
}

func withPrerequisites(ctx *SpecContext, names map[string]bool) map[string]bool {
	out := make(map[string]bool, len(names))
	var visit func(string)
	visit = func(n string) {
		if out[n] {
			return
		}
		out[n] = true
		if b, ok := ctx.BlocksByName[n]; ok {
			for _, dep := range dependencies(b) {
				visit(dep)
			}
		}
	}
	for n := range names {
		visit(n)
	}
	return out
}

func errorCheck(b ir.RawBlock, g ir.GuaranteeLevel, eng string, err error) ir.CheckResult {
	return ir.CheckResult{
		Name:      b.Name,
		Category:  b.Category,
		Status:    ir.StatusError,
		Guarantee: g,
		Summary:   err.Error(),
		Narrative: b.Location.Narrative,
		Location:  b.Location,
		Evidence:  ir.Evidence{Engine: eng},
	}
}
