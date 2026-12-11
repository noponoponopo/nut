package engine

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func (c *logicEvalCtx) eval(expr LogicExpr, env map[string]any) (any, error) {
	switch e := expr.(type) {
	case exprBool:
		return e.Val, nil
	case exprNum:
		return e.Val, nil
	case exprStr:
		return e.Val, nil
	case exprIdent:
		if v, ok := env[e.Name]; ok {
			return v, nil
		}
		if v, ok := c.lets[e.Name]; ok {
			return v, nil
		}
		return nil, fmt.Errorf("unbound identifier %q", e.Name)
	case exprUnary:
		v, err := c.eval(e.Expr, env)
		if err != nil {
			return nil, err
		}
		if e.Op == "!" {
			return !toBool(v), nil
		}
		if e.Op == "-" {
			f, err := toFloat(v)
			if err != nil {
				return nil, err
			}
			return -f, nil
		}
		return nil, fmt.Errorf("unknown unary op %q", e.Op)
	case exprBinary:
		return c.evalBinary(e, env)
	case exprMember:
		obj, err := c.eval(e.Obj, env)
		if err != nil {
			return nil, err
		}
		return c.evalMember(obj, e.Prop)
	case exprCall:
		return c.evalCall(e, env)
	case exprAggregate:
		return c.evalAggregate(e, env)
	case exprQuant:
		ok, _, err := c.evalCodebaseQuant(e, env)
		return ok, err
	default:
		return nil, fmt.Errorf("unsupported expression %T", expr)
	}
}

func (c *logicEvalCtx) evalBinary(e exprBinary, env map[string]any) (any, error) {

	switch e.Op {
	case "&&":
		lv, err := c.eval(e.Left, env)
		if err != nil || !toBool(lv) {
			return false, err
		}
		rv, err := c.eval(e.Right, env)
		return toBool(rv), err
	case "||":
		lv, err := c.eval(e.Left, env)
		if err != nil || toBool(lv) {
			return true, err
		}
		rv, err := c.eval(e.Right, env)
		return toBool(rv), err
	case "=>":
		lv, err := c.eval(e.Left, env)
		if err != nil {
			return nil, err
		}
		if !toBool(lv) {
			return true, nil
		}
		rv, err := c.eval(e.Right, env)
		return toBool(rv), err
	case "<=>":
		lv, err := c.eval(e.Left, env)
		if err != nil {
			return nil, err
		}
		rv, err := c.eval(e.Right, env)
		if err != nil {
			return nil, err
		}
		return toBool(lv) == toBool(rv), nil
	}

	lv, err := c.eval(e.Left, env)
	if err != nil {
		return nil, err
	}
	rv, err := c.eval(e.Right, env)
	if err != nil {
		return nil, err
	}

	switch e.Op {
	case "==":
		return valuesEqual(lv, rv), nil
	case "!=":
		return !valuesEqual(lv, rv), nil
	case "contains":
		return strings.Contains(fmt.Sprint(lv), fmt.Sprint(rv)), nil
	case "in":
		return strings.Contains(fmt.Sprint(rv), fmt.Sprint(lv)), nil
	case "matches":
		re, err := regexp.Compile(fmt.Sprint(rv))
		if err != nil {
			return nil, fmt.Errorf("invalid regex %q: %w", rv, err)
		}
		return re.MatchString(fmt.Sprint(lv)), nil
	}

	lf, errL := toFloat(lv)
	rf, errR := toFloat(rv)
	if errL != nil || errR != nil {
		if e.Op == "+" {
			return fmt.Sprint(lv) + fmt.Sprint(rv), nil
		}
		return nil, fmt.Errorf("numeric operator %q requires numbers (got %T and %T)", e.Op, lv, rv)
	}
	switch e.Op {
	case "<":
		return lf < rf, nil
	case "<=":
		return lf <= rf, nil
	case ">":
		return lf > rf, nil
	case ">=":
		return lf >= rf, nil
	case "+":
		return lf + rf, nil
	case "-":
		return lf - rf, nil
	case "*":
		return lf * rf, nil
	case "/":
		if rf == 0 {
			return nil, fmt.Errorf("division by zero")
		}
		return lf / rf, nil
	case "%":
		if rf == 0 {
			return nil, fmt.Errorf("modulo by zero")
		}
		return math.Mod(lf, rf), nil
	}
	return nil, fmt.Errorf("unknown binary op %q", e.Op)
}

func (c *logicEvalCtx) evalMember(obj any, prop string) (any, error) {
	if ff, ok := obj.(*fileFact); ok {
		switch prop {
		case "path":
			return ff.Path, nil
		case "name":
			return ff.Name, nil
		case "stem":
			return ff.Stem, nil
		case "ext":
			return ff.Ext, nil
		case "dir":
			return ff.Dir, nil
		case "lines":
			return float64(ff.Lines), nil
		case "bytes", "size":
			return float64(ff.Bytes), nil
		case "in_cycle":
			return ff.InCycle, nil
		case "import_count":
			return float64(ff.ImportCount), nil
		default:
			return nil, fmt.Errorf("unknown file property %q", prop)
		}
	}
	if m, ok := obj.(map[string]any); ok {
		return m[prop], nil
	}
	return nil, fmt.Errorf("cannot access property %q on %T", prop, obj)
}

func (c *logicEvalCtx) evalCall(e exprCall, env map[string]any) (any, error) {

	if e.Obj != nil {
		obj, err := c.eval(e.Obj, env)
		if err != nil {
			return nil, err
		}
		ff, ok := obj.(*fileFact)
		if !ok {
			return nil, fmt.Errorf("method %s() is only supported on file objects", e.Name)
		}
		args := make([]any, len(e.Args))
		for i, a := range e.Args {
			v, err := c.eval(a, env)
			if err != nil {
				return nil, err
			}
			args[i] = v
		}
		switch e.Name {
		case "contains":
			if len(args) != 1 {
				return nil, fmt.Errorf("contains() expects 1 argument")
			}
			return strings.Contains(ff.Content, fmt.Sprint(args[0])), nil
		case "matches":
			if len(args) != 1 {
				return nil, fmt.Errorf("matches() expects 1 argument")
			}
			re, err := regexp.Compile(fmt.Sprint(args[0]))
			if err != nil {
				return nil, err
			}
			return re.MatchString(ff.Content), nil
		case "imports":
			if len(args) != 1 {
				return nil, fmt.Errorf("imports() expects 1 argument")
			}
			pat := fmt.Sprint(args[0])
			for _, imp := range ff.DirectImps {
				if matchesImportRule(imp, pat) {
					return true, nil
				}
			}
			return false, nil
		case "transitive_imports":
			if len(args) != 1 {
				return nil, fmt.Errorf("transitive_imports() expects 1 argument")
			}
			pat := fmt.Sprint(args[0])
			for _, imp := range ff.TransImps {
				if matchesImportRule(imp, pat) {
					return true, nil
				}
			}
			return false, nil
		case "json", "yaml", "toml":
			if len(args) != 1 {
				return nil, fmt.Errorf("%s() expects 1 dot-path argument", e.Name)
			}
			doc, err := c.parseStructuredFile(ff.Path, e.Name)
			if err != nil {
				return nil, err
			}
			return lookupDotPath(doc, fmt.Sprint(args[0])), nil
		default:
			return nil, fmt.Errorf("unknown file method %q", e.Name)
		}
	}

	if pd, ok := c.preds[e.Name]; ok {
		if len(pd.Params) != len(e.Args) {
			return nil, fmt.Errorf("predicate %s expects %d args, got %d", e.Name, len(pd.Params), len(e.Args))
		}
		subEnv := copyEnv(env)
		for i, param := range pd.Params {
			v, err := c.eval(e.Args[i], env)
			if err != nil {
				return nil, err
			}
			subEnv[param] = v
		}
		return c.eval(pd.Body, subEnv)
	}

	args := make([]any, len(e.Args))
	for i, a := range e.Args {
		v, err := c.eval(a, env)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}
	switch e.Name {
	case "exists_file":
		if len(args) != 1 {
			return nil, fmt.Errorf("exists_file() expects 1 path argument")
		}
		_, err := os.Stat(filepath.Join(c.cwd, fmt.Sprint(args[0])))
		return err == nil, nil
	case "json", "yaml", "toml":
		if len(args) != 2 {
			return nil, fmt.Errorf("%s(file, path) expects 2 arguments", e.Name)
		}
		doc, err := c.parseStructuredFile(fmt.Sprint(args[0]), e.Name)
		if err != nil {
			return nil, err
		}
		return lookupDotPath(doc, fmt.Sprint(args[1])), nil
	case "min", "max":
		if len(args) < 2 {
			return nil, fmt.Errorf("%s() expects at least 2 arguments", e.Name)
		}
		best, err := toFloat(args[0])
		if err != nil {
			return nil, err
		}
		for _, a := range args[1:] {
			v, err := toFloat(a)
			if err != nil {
				return nil, err
			}
			if (e.Name == "min" && v < best) || (e.Name == "max" && v > best) {
				best = v
			}
		}
		return best, nil
	default:
		return nil, fmt.Errorf("unknown function or predicate %q", e.Name)
	}
}

func (c *logicEvalCtx) evalAggregate(e exprAggregate, env map[string]any) (any, error) {
	files, err := c.resolveFiles(e.Target)
	if err != nil {
		return nil, err
	}
	if e.Kind == "count" && e.Var == "" {
		return float64(len(files)), nil
	}
	_, _ = c.ensureDepGraph(e.Target)

	var vals []float64
	matchedCount := 0
	for _, rel := range files {
		ff, err := c.loadFile(rel)
		if err != nil {
			return nil, err
		}
		subEnv := copyEnv(env)
		subEnv[e.Var] = ff
		if e.Where != nil {
			w, err := c.eval(e.Where, subEnv)
			if err != nil {
				return nil, err
			}
			if !toBool(w) {
				continue
			}
		}
		matchedCount++
		if e.Kind != "count" {
			v, err := c.eval(e.Value, subEnv)
			if err != nil {
				return nil, err
			}
			f, err := toFloat(v)
			if err != nil {
				return nil, err
			}
			vals = append(vals, f)
		}
	}
	switch e.Kind {
	case "count":
		return float64(matchedCount), nil
	case "sum":
		total := 0.0
		for _, v := range vals {
			total += v
		}
		return total, nil
	case "max":
		if len(vals) == 0 {
			return 0.0, nil
		}
		best := vals[0]
		for _, v := range vals[1:] {
			if v > best {
				best = v
			}
		}
		return best, nil
	case "min":
		if len(vals) == 0 {
			return 0.0, nil
		}
		best := vals[0]
		for _, v := range vals[1:] {
			if v < best {
				best = v
			}
		}
		return best, nil
	}
	return nil, fmt.Errorf("unknown aggregate %q", e.Kind)
}

func (c *logicEvalCtx) evalCodebaseQuant(q exprQuant, env map[string]any) (bool, *witnessTrace, error) {
	domains := make([][]*fileFact, len(q.Bindings))
	for i, b := range q.Bindings {
		if b.Target == "" {
			return false, nil, fmt.Errorf("mixed codebase and math bindings in single quantifier are not supported")
		}
		files, err := c.resolveFiles(b.Target)
		if err != nil {
			return false, nil, err
		}
		_, _ = c.ensureDepGraph(b.Target)
		facts := make([]*fileFact, 0, len(files))
		for _, rel := range files {
			ff, err := c.loadFile(rel)
			if err != nil {
				return false, nil, err
			}
			facts = append(facts, ff)
		}
		domains[i] = facts
	}

	var failedWitness *witnessTrace
	matchedAny := false
	foundTrue := false
	var evalErr error

	var walk func(idx int, curEnv map[string]any, bound []*fileFact) bool
	walk = func(idx int, curEnv map[string]any, bound []*fileFact) bool {
		if idx == len(q.Bindings) {
			if q.Where != nil {
				w, err := c.eval(q.Where, curEnv)
				if err != nil {
					evalErr = err
					return false
				}
				if !toBool(w) {
					return true
				}
			}
			matchedAny = true
			v, err := c.eval(q.Body, curEnv)
			if err != nil {
				evalErr = err
				return false
			}
			ok := toBool(v)
			if q.Kind == "forall" && !ok {
				bs := make([]string, len(bound))
				for i, ff := range bound {
					bs[i] = formatFileWitness(q.Bindings[i].Var, ff)
				}
				file := ""
				if len(bound) > 0 {
					file = bound[0].Path
				}
				failedWitness = &witnessTrace{
					Bindings: bs,
					File:     file,
					Reason:   c.explainFailure(q.Body, curEnv),
				}
				return false
			}
			if q.Kind == "exists" && ok {
				foundTrue = true
				return false
			}
			return true
		}

		for _, ff := range domains[idx] {
			curEnv[q.Bindings[idx].Var] = ff
			if !walk(idx+1, curEnv, append(bound, ff)) {
				return false
			}
		}
		return true
	}

	walk(0, copyEnv(env), nil)
	if evalErr != nil {
		return false, nil, evalErr
	}
	if q.Kind == "forall" {
		if failedWitness != nil {
			return false, failedWitness, nil
		}
		return true, nil, nil
	}

	if foundTrue {
		return true, nil, nil
	}
	msg := fmt.Sprintf("no witness satisfied %s", q.String())
	if !matchedAny {
		msg = fmt.Sprintf("no element in domain matched filter for %s", q.String())
	}
	return false, &witnessTrace{Reason: msg}, nil
}
