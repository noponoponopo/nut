package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

type TargetResolver func(target string) ([]string, error)

type fileFact struct {
	Path        string
	Name        string
	Stem        string
	Ext         string
	Dir         string
	Lines       int
	Bytes       int
	Content     string
	InCycle     bool
	ImportCount int
	DirectImps  []string
	TransImps   []string
}

type logicEvalCtx struct {
	cwd       string
	resolve   TargetResolver
	preds     map[string]LogicPredDef
	lets      map[string]any
	files     map[string]*fileFact
	targets   map[string][]string
	depGraphs map[string]*DepGraph
	parsedDoc map[string]any
	checked   map[string]bool
	solver    string
}

type witnessTrace struct {
	Bindings []string
	File     string
	Reason   string
}

func HasLogicRules(block ir.RawBlock) bool {
	for _, k := range []string{"assert", "requires", "ensures", "invariant", "pred", "var", "let"} {
		if len(block.Fields[k]) > 0 {
			return true
		}
	}
	return false
}

func RunLogicCheck(cwd string, block ir.RawBlock, resolve TargetResolver, guarantee ir.GuaranteeLevel) ir.CheckResult {
	start := time.Now()
	res := ir.CheckResult{
		Name:      block.Name,
		Category:  block.Category,
		Guarantee: guarantee,
		Narrative: block.Location.Narrative,
		Location:  block.Location,
		Evidence:  ir.Evidence{Engine: "builtin:logic"},
	}

	prog, err := ParseLogicProgram(block.Fields, block.Lines)
	if err != nil {
		res.Status = ir.StatusError
		res.Summary = fmt.Sprintf("Logic parse error: %v", err)
		res.Evidence.DurationMs = float64(time.Since(start).Microseconds()) / 1000.0
		return res
	}

	ctx := newLogicEvalCtx(cwd, resolve, prog.Preds, block.Field("solver"))
	smtTimeout := ParseDuration(block.Field("timeout"), 30*time.Second)
	hasExplicitGuarantee := block.Field("guarantee") != "" || block.Field("level") != ""

	var findings []ir.Finding
	provedFormal := 0
	evaluatedStatic := 0
	unsupportedErr := ""

	if len(prog.Ensures) > 0 || len(prog.Invariants) > 0 {
		smtStatus, smtFindings, msg := VerifyContractViaSMT(prog, ctx.solver, smtTimeout)
		switch smtStatus {
		case ir.StatusPass:
			provedFormal += len(prog.Ensures) + len(prog.Invariants)
		case ir.StatusFail:
			findings = append(findings, smtFindings...)
		case ir.StatusUnsupported:
			unsupportedErr = msg
		default:
			res.Status = ir.StatusError
			res.Summary = msg
			res.Evidence.DurationMs = float64(time.Since(start).Microseconds()) / 1000.0
			return res
		}
	}

	if len(prog.Vars) == 0 && len(prog.Ensures) == 0 && len(prog.Invariants) == 0 {
		for _, ld := range prog.Lets {
			if v, err := ctx.eval(ld.Expr, nil); err == nil {
				ctx.lets[ld.Name] = v
			}
		}
	}

	for _, f := range prog.Assertions {
		if q, ok := f.Expr.(exprQuant); ok && !q.IsCodebaseQuant() {
			smtStatus, smtFindings, msg := VerifyMathQuantViaSMT(prog, q, f.Raw, ctx.solver, smtTimeout)
			switch smtStatus {
			case ir.StatusPass:
				provedFormal++
			case ir.StatusFail:
				findings = append(findings, smtFindings...)
			case ir.StatusUnsupported:
				unsupportedErr = msg
			default:
				res.Status = ir.StatusError
				res.Summary = msg
				res.Evidence.DurationMs = float64(time.Since(start).Microseconds()) / 1000.0
				return res
			}
			continue
		}

		if q, ok := f.Expr.(exprQuant); ok && q.IsCodebaseQuant() {
			evaluatedStatic++
			okVal, wit, err := ctx.evalCodebaseQuant(q, nil)
			if err != nil {
				res.Status = ir.StatusError
				res.Summary = fmt.Sprintf("Evaluation error in %q: %v", f.Raw, err)
				res.Evidence.DurationMs = float64(time.Since(start).Microseconds()) / 1000.0
				return res
			}
			if !okVal {
				msg := wit.Reason
				if len(wit.Bindings) > 0 {
					msg = fmt.Sprintf("Counterexample [%s]: %s", strings.Join(wit.Bindings, ", "), wit.Reason)
				}
				findings = append(findings, ir.Finding{
					RuleID:  block.Name,
					File:    wit.File,
					Message: msg,
					Snippet: f.Raw,
				})
			}
			continue
		}

		evaluatedStatic++
		v, err := ctx.eval(f.Expr, nil)
		if err != nil {
			res.Status = ir.StatusError
			res.Summary = fmt.Sprintf("Evaluation error in %q: %v", f.Raw, err)
			res.Evidence.DurationMs = float64(time.Since(start).Microseconds()) / 1000.0
			return res
		}
		if !toBool(v) {
			findings = append(findings, ir.Finding{
				RuleID:  block.Name,
				Message: fmt.Sprintf("Assertion failed: %s", ctx.explainFailure(f.Expr, nil)),
				Snippet: f.Raw,
			})
		}
	}

	res.Evidence.CheckedFiles = len(ctx.checked)
	res.Evidence.Findings = findings
	res.Evidence.DurationMs = float64(time.Since(start).Microseconds()) / 1000.0

	if unsupportedErr != "" && len(findings) == 0 {
		res.Status = ir.StatusUnsupported
		res.Summary = unsupportedErr
		return res
	}

	if !hasExplicitGuarantee && provedFormal > 0 && evaluatedStatic == 0 {
		res.Guarantee = ir.GuaranteeFormal
	}

	if len(findings) > 0 {
		res.Status = ir.StatusFail
		res.Summary = fmt.Sprintf("%d logic/contract violation(s) found", len(findings))
		return res
	}

	res.Status = ir.StatusPass
	switch {
	case provedFormal > 0 && evaluatedStatic > 0:
		res.Summary = fmt.Sprintf("Verified %d formal proof(s) and %d codebase formula(s)", provedFormal, evaluatedStatic)
	case provedFormal > 0:
		res.Summary = fmt.Sprintf("Q.E.D. (%d formal contract/proof obligation(s) proved via SMT)", provedFormal)
	default:
		res.Summary = fmt.Sprintf("Verified %d logic formula(s) across %d file(s)", evaluatedStatic, len(ctx.checked))
	}
	return res
}

func newLogicEvalCtx(cwd string, resolve TargetResolver, preds map[string]LogicPredDef, solver string) *logicEvalCtx {
	return &logicEvalCtx{
		cwd:       cwd,
		resolve:   resolve,
		preds:     preds,
		lets:      make(map[string]any),
		files:     make(map[string]*fileFact),
		targets:   make(map[string][]string),
		depGraphs: make(map[string]*DepGraph),
		parsedDoc: make(map[string]any),
		checked:   make(map[string]bool),
		solver:    solver,
	}
}

func (c *logicEvalCtx) resolveFiles(target string) ([]string, error) {
	if cached, ok := c.targets[target]; ok {
		return cached, nil
	}
	files, err := c.resolve(target)
	if err != nil {
		return nil, err
	}
	c.targets[target] = files
	for _, f := range files {
		c.checked[f] = true
	}
	return files, nil
}

func (c *logicEvalCtx) loadFile(rel string) (*fileFact, error) {
	norm := filepath.ToSlash(rel)
	if ff, ok := c.files[norm]; ok {
		return ff, nil
	}
	data, err := os.ReadFile(filepath.Join(c.cwd, norm))
	if err != nil {
		return nil, err
	}
	content := string(data)
	lines := 0
	if len(data) > 0 {
		lines = strings.Count(content, "\n") + 1
		if strings.HasSuffix(content, "\n") {
			lines--
		}
	}
	base := filepath.Base(norm)
	ext := filepath.Ext(base)
	dir := filepath.ToSlash(filepath.Dir(norm))
	imps := ExtractImports(content)
	direct := make([]string, 0, len(imps))
	for _, im := range imps {
		direct = append(direct, im.Specifier)
	}
	ff := &fileFact{
		Path:        norm,
		Name:        base,
		Stem:        strings.TrimSuffix(base, ext),
		Ext:         ext,
		Dir:         dir,
		Lines:       lines,
		Bytes:       len(data),
		Content:     content,
		ImportCount: len(direct),
		DirectImps:  direct,
	}
	c.files[norm] = ff
	return ff, nil
}

func (c *logicEvalCtx) ensureDepGraph(target string) (*DepGraph, error) {
	if g, ok := c.depGraphs[target]; ok {
		return g, nil
	}
	files, err := c.resolveFiles(target)
	if err != nil {
		return nil, err
	}
	aliases := loadTSConfigAliases(c.cwd)
	g := BuildDepGraph(c.cwd, files, aliases)
	c.depGraphs[target] = g

	cycleFiles := make(map[string]bool)
	for _, f := range DetectCycles(g) {
		cycleFiles[f.File] = true
	}
	for _, rel := range files {
		ff, err := c.loadFile(rel)
		if err != nil {
			continue
		}
		if cycleFiles[ff.Path] {
			ff.InCycle = true
		}

		visited := map[string]bool{ff.Path: true}
		queue := append([]string(nil), g.Edges[ff.Path]...)
		var trans []string
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			if visited[cur] {
				continue
			}
			visited[cur] = true
			trans = append(trans, cur)
			if _, tracked := g.RawImports[cur]; tracked {
				queue = append(queue, g.Edges[cur]...)
			}
		}
		ff.TransImps = trans
	}
	return g, nil
}

func (c *logicEvalCtx) parseStructuredFile(rel, format string) (any, error) {
	key := format + ":" + rel
	if doc, ok := c.parsedDoc[key]; ok {
		return doc, nil
	}
	data, err := os.ReadFile(filepath.Join(c.cwd, rel))
	if err != nil {
		return nil, err
	}
	var doc any
	switch format {
	case "json":
		if err := json.Unmarshal([]byte(StripJSONC(string(data))), &doc); err != nil {
			return nil, err
		}
	case "yaml":
		doc, err = ParseSimpleYAML(string(data))
	case "toml":
		doc, err = ParseSimpleTOML(string(data))
	default:
		return nil, fmt.Errorf("unsupported format %q", format)
	}
	if err != nil {
		return nil, err
	}
	c.parsedDoc[key] = doc
	return doc, nil
}

func lookupDotPath(doc any, path string) any {
	cur := doc
	for _, seg := range strings.Split(path, ".") {
		switch node := cur.(type) {
		case map[string]any:
			cur = node[seg]
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil
			}
			cur = node[idx]
		default:
			return nil
		}
	}
	return cur
}

func formatFileWitness(varName string, ff *fileFact) string {
	return fmt.Sprintf("%s = %s (lines=%d, bytes=%d, imports=%d)", varName, ff.Path, ff.Lines, ff.Bytes, ff.ImportCount)
}

func (c *logicEvalCtx) explainFailure(expr LogicExpr, env map[string]any) string {
	switch e := expr.(type) {
	case exprBinary:
		switch e.Op {
		case "=>":
			lv, errL := c.eval(e.Left, env)
			rv, errR := c.eval(e.Right, env)
			if errL == nil && errR == nil && toBool(lv) && !toBool(rv) {
				sub := c.explainFailure(e.Right, env)
				return fmt.Sprintf("premise (%s) is TRUE, but conclusion (%s) is FALSE [%s]", e.Left.String(), e.Right.String(), sub)
			}
		case "&&":
			if lv, err := c.eval(e.Left, env); err == nil && !toBool(lv) {
				return c.explainFailure(e.Left, env)
			}
			if rv, err := c.eval(e.Right, env); err == nil && !toBool(rv) {
				return c.explainFailure(e.Right, env)
			}
		case "==", "!=", "<", "<=", ">", ">=":
			lv, errL := c.eval(e.Left, env)
			rv, errR := c.eval(e.Right, env)
			if errL == nil && errR == nil {
				return fmt.Sprintf("%s %s %s evaluated to %v %s %v", e.Left.String(), e.Op, e.Right.String(), lv, e.Op, rv)
			}
		}
	case exprCall:
		if e.Obj == nil {
			if pd, ok := c.preds[e.Name]; ok && len(pd.Params) == len(e.Args) {
				subEnv := copyEnv(env)
				for i, p := range pd.Params {
					if v, err := c.eval(e.Args[i], env); err == nil {
						subEnv[p] = v
					}
				}
				return fmt.Sprintf("predicate %s failed: %s", e.Name, c.explainFailure(pd.Body, subEnv))
			}
		}
	}
	return fmt.Sprintf("%s evaluated to false", expr.String())
}

func copyEnv(in map[string]any) map[string]any {
	out := make(map[string]any, len(in)+2)
	for k, v := range in {
		out[k] = v
	}
	return out
}

func toBool(v any) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	default:
		return true
	}
}

func toFloat(v any) (float64, error) {
	switch x := v.(type) {
	case float64:
		return x, nil
	case int:
		return float64(x), nil
	case int64:
		return float64(x), nil
	default:
		return 0, fmt.Errorf("expected number, got %T", v)
	}
}

func valuesEqual(a, b any) bool {
	if af, errA := toFloat(a); errA == nil {
		if bf, errB := toFloat(b); errB == nil {
			return af == bf
		}
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}
