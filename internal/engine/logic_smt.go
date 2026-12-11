package engine

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/noponoponopo/nut/internal/ir"
)

func VerifyContractViaSMT(prog *LogicProgram, preferredSolver string, timeout time.Duration) (ir.Status, []ir.Finding, string) {
	solverPath, solverArgs, err := detectSMTSolver(preferredSolver)
	if err != nil {
		return ir.StatusUnsupported, nil, err.Error()
	}

	lets := make(map[string]LogicExpr, len(prog.Lets))
	letNames := make(map[string]bool, len(prog.Lets))
	for _, ld := range prog.Lets {
		exp, err := expandPredsAndLets(ld.Expr, prog.Preds, lets, 0)
		if err != nil {
			return ir.StatusError, nil, err.Error()
		}
		lets[ld.Name] = exp
		letNames[ld.Name] = true
	}

	explicit := make(map[string]string, len(prog.Vars))
	for _, vd := range prog.Vars {
		explicit[vd.Name] = vd.Type
	}

	var expandedReqs []LogicFormula
	var allExprs []LogicExpr
	for _, r := range prog.Requires {
		exp, err := expandPredsAndLets(r.Expr, prog.Preds, lets, 0)
		if err != nil {
			return ir.StatusError, nil, err.Error()
		}
		expandedReqs = append(expandedReqs, LogicFormula{Raw: r.Raw, Expr: exp})
		allExprs = append(allExprs, exp)
	}

	var obligations []struct {
		kind string
		raw  string
		expr LogicExpr
	}
	for _, en := range prog.Ensures {
		exp, err := expandPredsAndLets(en.Expr, prog.Preds, lets, 0)
		if err != nil {
			return ir.StatusError, nil, err.Error()
		}
		obligations = append(obligations, struct {
			kind string
			raw  string
			expr LogicExpr
		}{"ensures", en.Raw, exp})
		allExprs = append(allExprs, exp)
	}
	for _, inv := range prog.Invariants {
		exp, err := expandPredsAndLets(inv.Expr, prog.Preds, lets, 0)
		if err != nil {
			return ir.StatusError, nil, err.Error()
		}
		obligations = append(obligations, struct {
			kind string
			raw  string
			expr LogicExpr
		}{"invariant", inv.Raw, exp})
		allExprs = append(allExprs, exp)
	}

	varTypes := inferSMTTypes(explicit, letNames, allExprs, prog.Preds)
	varNames := make([]string, 0, len(varTypes))
	for k := range varTypes {
		varNames = append(varNames, k)
	}
	sort.Strings(varNames)

	var findings []ir.Finding
	for _, ob := range obligations {
		var sb strings.Builder
		sb.WriteString("(set-option :produce-models true)\n")
		for _, v := range varNames {
			sb.WriteString(fmt.Sprintf("(declare-const %s %s)\n", v, smtSortFor(varTypes[v])))
			if varTypes[v] == "Nat" {
				sb.WriteString(fmt.Sprintf("(assert (>= %s 0))\n", v))
			}
		}
		for _, r := range expandedReqs {
			s, err := exprToSMT2(r.Expr, varTypes)
			if err != nil {
				return ir.StatusError, nil, fmt.Sprintf("SMT compile error in requires %q: %v", r.Raw, err)
			}
			sb.WriteString(fmt.Sprintf("(assert %s)\n", s))
		}
		goalSMT, err := exprToSMT2(ob.expr, varTypes)
		if err != nil {
			return ir.StatusError, nil, fmt.Sprintf("SMT compile error in %s %q: %v", ob.kind, ob.raw, err)
		}
		sb.WriteString(fmt.Sprintf("(assert (not %s))\n(check-sat)\n(get-model)\n", goalSMT))

		out, _, err := runSMTQuery(solverPath, solverArgs, sb.String(), timeout)
		if err != nil {
			return ir.StatusError, nil, err.Error()
		}
		firstLine := strings.SplitN(out, "\n", 2)[0]
		switch strings.TrimSpace(firstLine) {
		case "unsat":

		case "sat":
			model := parseSMTModel(out, varNames)
			ce := formatCounterexampleMap(model)
			premiseNote := "all premises satisfied"
			if len(expandedReqs) > 0 {
				reqRaws := make([]string, len(expandedReqs))
				for i, r := range expandedReqs {
					reqRaws[i] = r.Raw
				}
				premiseNote = fmt.Sprintf("requires (%s) is TRUE", strings.Join(reqRaws, " && "))
			}
			findings = append(findings, ir.Finding{
				Message: fmt.Sprintf("Counterexample [%s]: %s, but %s (%s) is FALSE", ce, premiseNote, ob.kind, ob.raw),
				Snippet: ob.raw,
			})
		default:
			return ir.StatusInconclusive, nil, fmt.Sprintf("SMT solver returned %q for %s %q", firstLine, ob.kind, ob.raw)
		}
	}

	if len(findings) > 0 {
		return ir.StatusFail, findings, ""
	}
	return ir.StatusPass, nil, ""
}

func VerifyMathQuantViaSMT(prog *LogicProgram, q exprQuant, raw string, preferredSolver string, timeout time.Duration) (ir.Status, []ir.Finding, string) {
	solverPath, solverArgs, err := detectSMTSolver(preferredSolver)
	if err != nil {
		return ir.StatusUnsupported, nil, err.Error()
	}

	lets := make(map[string]LogicExpr, len(prog.Lets))
	letNames := make(map[string]bool, len(prog.Lets))
	for _, ld := range prog.Lets {
		exp, err := expandPredsAndLets(ld.Expr, prog.Preds, lets, 0)
		if err != nil {
			return ir.StatusError, nil, err.Error()
		}
		lets[ld.Name] = exp
		letNames[ld.Name] = true
	}

	explicit := make(map[string]string, len(q.Bindings))
	for _, b := range q.Bindings {
		explicit[b.Var] = b.Type
	}
	bodyExp, err := expandPredsAndLets(q.Body, prog.Preds, lets, 0)
	if err != nil {
		return ir.StatusError, nil, err.Error()
	}
	var whereExp LogicExpr
	if q.Where != nil {
		whereExp, err = expandPredsAndLets(q.Where, prog.Preds, lets, 0)
		if err != nil {
			return ir.StatusError, nil, err.Error()
		}
	}

	allExprs := []LogicExpr{bodyExp}
	if whereExp != nil {
		allExprs = append(allExprs, whereExp)
	}
	varTypes := inferSMTTypes(explicit, letNames, allExprs, prog.Preds)
	varNames := make([]string, 0, len(varTypes))
	for k := range varTypes {
		varNames = append(varNames, k)
	}
	sort.Strings(varNames)

	var sb strings.Builder
	sb.WriteString("(set-option :produce-models true)\n")
	for _, v := range varNames {
		sb.WriteString(fmt.Sprintf("(declare-const %s %s)\n", v, smtSortFor(varTypes[v])))
		if varTypes[v] == "Nat" {
			sb.WriteString(fmt.Sprintf("(assert (>= %s 0))\n", v))
		}
	}
	if whereExp != nil {
		ws, err := exprToSMT2(whereExp, varTypes)
		if err != nil {
			return ir.StatusError, nil, err.Error()
		}
		sb.WriteString(fmt.Sprintf("(assert %s)\n", ws))
	}
	bodySMT, err := exprToSMT2(bodyExp, varTypes)
	if err != nil {
		return ir.StatusError, nil, err.Error()
	}

	if q.Kind == "forall" {
		sb.WriteString(fmt.Sprintf("(assert (not %s))\n(check-sat)\n(get-model)\n", bodySMT))
	} else {
		sb.WriteString(fmt.Sprintf("(assert %s)\n(check-sat)\n(get-model)\n", bodySMT))
	}

	out, _, err := runSMTQuery(solverPath, solverArgs, sb.String(), timeout)
	if err != nil {
		return ir.StatusError, nil, err.Error()
	}
	firstLine := strings.TrimSpace(strings.SplitN(out, "\n", 2)[0])

	if q.Kind == "forall" {
		switch firstLine {
		case "unsat":
			return ir.StatusPass, nil, ""
		case "sat":
			model := parseSMTModel(out, varNames)
			ce := formatCounterexampleMap(model)
			msg := fmt.Sprintf("Counterexample [%s]: formula (%s) is FALSE", ce, q.Body.String())
			if imp, ok := q.Body.(exprBinary); ok && imp.Op == "=>" {
				msg = fmt.Sprintf("Counterexample [%s]: premise (%s) is TRUE, but conclusion (%s) is FALSE", ce, imp.Left.String(), imp.Right.String())
			}
			return ir.StatusFail, []ir.Finding{{Message: msg, Snippet: raw}}, ""
		default:
			return ir.StatusInconclusive, nil, fmt.Sprintf("SMT solver returned %q", firstLine)
		}
	}

	switch firstLine {
	case "sat":
		return ir.StatusPass, nil, ""
	case "unsat":
		return ir.StatusFail, []ir.Finding{{Message: fmt.Sprintf("No witness exists for %s", raw), Snippet: raw}}, ""
	default:
		return ir.StatusInconclusive, nil, fmt.Sprintf("SMT solver returned %q", firstLine)
	}
}

func detectSMTSolver(preferred string) (string, []string, error) {
	cands := []string{"z3", "cvc5"}
	if preferred != "" {
		cands = []string{strings.ToLower(preferred)}
	}
	for _, name := range cands {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		if name == "cvc5" {
			return path, []string{"--lang=smt2", "--produce-models", "-"}, nil
		}
		return path, []string{"-in", "-smt2"}, nil
	}
	return "", nil, fmt.Errorf("no SMT solver found on PATH (install `z3` or `cvc5` to prove typed contracts/math quantifiers)")
}

func inferSMTTypes(explicit map[string]string, letNames map[string]bool, exprs []LogicExpr, preds map[string]LogicPredDef) map[string]string {
	types := make(map[string]string, len(explicit))
	for k, v := range explicit {
		if v != "" {
			types[k] = v
		}
	}

	setIfUnset := func(name, typ string) {
		if letNames[name] {
			return
		}
		cur, ok := types[name]
		if !ok || cur == "" {
			types[name] = typ
			return
		}

		if cur == "Int" && typ == "Real" {
			types[name] = "Real"
		}
	}

	var exprType func(e LogicExpr) string
	exprType = func(e LogicExpr) string {
		switch x := e.(type) {
		case exprBool:
			return "Bool"
		case exprNum:
			if x.IsFloat {
				return "Real"
			}
			return "Int"
		case exprStr:
			return "String"
		case exprIdent:
			if t := types[x.Name]; t != "" {
				if t == "Nat" {
					return "Int"
				}
				return t
			}
			return ""
		case exprUnary:
			if x.Op == "!" {
				return "Bool"
			}
			if t := exprType(x.Expr); t != "" {
				return t
			}
			return "Int"
		case exprBinary:
			switch x.Op {
			case "&&", "||", "=>", "<=>", "==", "!=", "<", "<=", ">", ">=", "contains":
				return "Bool"
			case "+", "-", "*", "/", "%":
				lt, rt := exprType(x.Left), exprType(x.Right)
				if lt == "Real" || rt == "Real" {
					return "Real"
				}
				return "Int"
			}
		}
		return ""
	}

	var walk func(e LogicExpr, expected string)
	walk = func(e LogicExpr, expected string) {
		if e == nil {
			return
		}
		switch x := e.(type) {
		case exprIdent:
			if expected != "" {
				setIfUnset(x.Name, expected)
			} else if _, ok := types[x.Name]; !ok && !letNames[x.Name] {
				types[x.Name] = ""
			}
		case exprUnary:
			if x.Op == "!" {
				walk(x.Expr, "Bool")
			} else {
				walk(x.Expr, "Int")
			}
		case exprBinary:
			switch x.Op {
			case "&&", "||", "=>", "<=>":
				walk(x.Left, "Bool")
				walk(x.Right, "Bool")
			case "+", "-", "*", "/", "%", "<", "<=", ">", ">=":
				lt, rt := exprType(x.Left), exprType(x.Right)
				numT := "Int"
				if lt == "Real" || rt == "Real" {
					numT = "Real"
				}
				walk(x.Left, numT)
				walk(x.Right, numT)
			case "contains":
				walk(x.Left, "String")
				walk(x.Right, "String")
			case "==", "!=":
				lt, rt := exprType(x.Left), exprType(x.Right)
				walk(x.Left, rt)
				walk(x.Right, lt)
			}
		case exprCall:
			if pd, ok := preds[x.Name]; ok {
				for _, a := range x.Args {
					walk(a, "")
				}
				_ = pd
			} else {
				for _, a := range x.Args {
					walk(a, "")
				}
			}
		case exprQuant:
			walk(x.Where, "Bool")
			walk(x.Body, "Bool")
		}
	}

	for pass := 0; pass < 2; pass++ {
		for _, e := range exprs {
			walk(e, "Bool")
		}
	}

	for k, v := range types {
		if v == "" {
			types[k] = "Int"
		}
	}
	return types
}

func expandPredsAndLets(e LogicExpr, preds map[string]LogicPredDef, lets map[string]LogicExpr, depth int) (LogicExpr, error) {
	if e == nil || depth > 20 {
		return e, nil
	}
	switch x := e.(type) {
	case exprIdent:
		if le, ok := lets[x.Name]; ok {
			return expandPredsAndLets(le, preds, lets, depth+1)
		}
		return x, nil
	case exprUnary:
		sub, err := expandPredsAndLets(x.Expr, preds, lets, depth+1)
		if err != nil {
			return nil, err
		}
		return exprUnary{Op: x.Op, Expr: sub}, nil
	case exprBinary:
		l, err := expandPredsAndLets(x.Left, preds, lets, depth+1)
		if err != nil {
			return nil, err
		}
		r, err := expandPredsAndLets(x.Right, preds, lets, depth+1)
		if err != nil {
			return nil, err
		}
		return exprBinary{Op: x.Op, Left: l, Right: r}, nil
	case exprCall:
		if x.Obj == nil {
			if pd, ok := preds[x.Name]; ok {
				if len(pd.Params) != len(x.Args) {
					return nil, fmt.Errorf("predicate %s expects %d args, got %d", x.Name, len(pd.Params), len(x.Args))
				}
				subLets := make(map[string]LogicExpr, len(lets)+len(pd.Params))
				for k, v := range lets {
					subLets[k] = v
				}
				for i, p := range pd.Params {
					argExp, err := expandPredsAndLets(x.Args[i], preds, lets, depth+1)
					if err != nil {
						return nil, err
					}
					subLets[p] = argExp
				}
				return expandPredsAndLets(pd.Body, preds, subLets, depth+1)
			}
		}
		return x, nil
	default:
		return e, nil
	}
}

func exprToSMT2(e LogicExpr, varTypes map[string]string) (string, error) {
	switch x := e.(type) {
	case exprBool:
		if x.Val {
			return "true", nil
		}
		return "false", nil
	case exprNum:
		if !x.IsFloat && x.Val == float64(int64(x.Val)) {
			n := int64(x.Val)
			if n < 0 {
				return fmt.Sprintf("(- %d)", -n), nil
			}
			return fmt.Sprintf("%d", n), nil
		}
		if x.Val < 0 {
			return fmt.Sprintf("(- %g)", -x.Val), nil
		}
		return fmt.Sprintf("%g", x.Val), nil
	case exprStr:
		escaped := strings.ReplaceAll(x.Val, `"`, `""`)
		return `"` + escaped + `"`, nil
	case exprIdent:
		return x.Name, nil
	case exprUnary:
		sub, err := exprToSMT2(x.Expr, varTypes)
		if err != nil {
			return "", err
		}
		if x.Op == "!" {
			return fmt.Sprintf("(not %s)", sub), nil
		}
		if x.Op == "-" {
			return fmt.Sprintf("(- %s)", sub), nil
		}
		return "", fmt.Errorf("unsupported SMT unary op %q", x.Op)
	case exprBinary:
		l, err := exprToSMT2(x.Left, varTypes)
		if err != nil {
			return "", err
		}
		r, err := exprToSMT2(x.Right, varTypes)
		if err != nil {
			return "", err
		}
		switch x.Op {
		case "&&":
			return fmt.Sprintf("(and %s %s)", l, r), nil
		case "||":
			return fmt.Sprintf("(or %s %s)", l, r), nil
		case "=>":
			return fmt.Sprintf("(=> %s %s)", l, r), nil
		case "<=>":
			return fmt.Sprintf("(= %s %s)", l, r), nil
		case "==":
			return fmt.Sprintf("(= %s %s)", l, r), nil
		case "!=":
			return fmt.Sprintf("(distinct %s %s)", l, r), nil
		case "<", "<=", ">", ">=", "+", "-", "*":
			return fmt.Sprintf("(%s %s %s)", x.Op, l, r), nil
		case "/":
			return fmt.Sprintf("(div %s %s)", l, r), nil
		case "%":
			return fmt.Sprintf("(mod %s %s)", l, r), nil
		case "contains":
			return fmt.Sprintf("(str.contains %s %s)", l, r), nil
		default:
			return "", fmt.Errorf("unsupported SMT operator %q", x.Op)
		}
	case exprCall:
		if x.Obj == nil && (x.Name == "min" || x.Name == "max") && len(x.Args) == 2 {
			a, err := exprToSMT2(x.Args[0], varTypes)
			if err != nil {
				return "", err
			}
			b, err := exprToSMT2(x.Args[1], varTypes)
			if err != nil {
				return "", err
			}
			if x.Name == "min" {
				return fmt.Sprintf("(ite (<= %s %s) %s %s)", a, b, a, b), nil
			}
			return fmt.Sprintf("(ite (>= %s %s) %s %s)", a, b, a, b), nil
		}
		return "", fmt.Errorf("unsupported SMT call %q", x.Name)
	default:
		return "", fmt.Errorf("unsupported SMT expression %T", e)
	}
}

func smtSortFor(t string) string {
	switch t {
	case "Nat", "Int":
		return "Int"
	case "Real":
		return "Real"
	case "Bool":
		return "Bool"
	case "String":
		return "String"
	default:
		return "Int"
	}
}

func formatCounterexampleMap(vals map[string]string) string {
	if len(vals) == 0 {
		return "counterexample exists"
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s = %s", k, vals[k])
	}
	return strings.Join(parts, ", ")
}

func runSMTQuery(solverPath string, solverArgs []string, script string, timeout time.Duration) (string, string, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, solverPath, solverArgs...)
	cmd.Stdin = strings.NewReader(script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return "", "", fmt.Errorf("SMT solver timed out after %s", timeout)
	}
	outStr := strings.TrimSpace(stdout.String())
	if err != nil && outStr == "" {
		return "", stderr.String(), fmt.Errorf("SMT solver failed: %v (%s)", err, strings.TrimSpace(stderr.String()))
	}
	return outStr, stderr.String(), nil
}
