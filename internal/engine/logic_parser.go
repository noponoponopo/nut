package engine

import (
	"fmt"
	"strconv"
	"strings"
)

type logicParser struct {
	toks []logicToken
	pos  int
}

func ParseLogicExpr(src string) (LogicExpr, error) {
	toks, err := lexLogic(src)
	if err != nil {
		return nil, err
	}
	p := &logicParser{toks: toks}
	expr, err := p.parseIff()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != ltEOF {
		return nil, fmt.Errorf("unexpected trailing token %q", p.peek().val)
	}
	return expr, nil
}

func ParseLogicProgram(fields map[string][]string, lines []string) (*LogicProgram, error) {
	prog := &LogicProgram{Preds: make(map[string]LogicPredDef)}

	parseVarLine := func(raw string) error {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if name, typ, ok := strings.Cut(part, ":"); ok {
				name = strings.TrimSpace(name)
				typ = strings.TrimSpace(typ)
				if !isKnownLogicType(typ) {
					return fmt.Errorf("unknown variable type %q for %q (supported: Int, Nat, Real, Bool, String)", typ, name)
				}
				prog.Vars = append(prog.Vars, LogicVarDecl{Name: name, Type: normalizeLogicType(typ)})
			} else {
				prog.Vars = append(prog.Vars, LogicVarDecl{Name: part})
			}
		}
		return nil
	}

	parseLetLine := func(raw string) error {
		sep := ":="
		if !strings.Contains(raw, ":=") {
			sep = "="
		}
		name, rhs, ok := strings.Cut(raw, sep)
		if !ok {
			return fmt.Errorf("invalid let declaration %q (expected `let x = expr`)", raw)
		}
		expr, err := ParseLogicExpr(strings.TrimSpace(rhs))
		if err != nil {
			return fmt.Errorf("in let %s: %w", strings.TrimSpace(name), err)
		}
		prog.Lets = append(prog.Lets, LogicLetDecl{Name: strings.TrimSpace(name), Expr: expr})
		return nil
	}

	parsePredLine := func(raw string) error {
		lhs, rhs, ok := strings.Cut(raw, ":=")
		if !ok {
			return fmt.Errorf("invalid pred definition %q (expected `pred name(p1, p2) := expr`)", raw)
		}
		lhs = strings.TrimSpace(lhs)
		lp := strings.IndexByte(lhs, '(')
		rp := strings.LastIndexByte(lhs, ')')
		if lp <= 0 || rp < lp {
			return fmt.Errorf("invalid pred header %q (expected `name(p1, p2)`)", lhs)
		}
		name := strings.TrimSpace(lhs[:lp])
		paramStr := strings.TrimSpace(lhs[lp+1 : rp])
		var params []string
		if paramStr != "" {
			for _, p := range strings.Split(paramStr, ",") {
				if ps := strings.TrimSpace(p); ps != "" {
					params = append(params, ps)
				}
			}
		}
		body, err := ParseLogicExpr(strings.TrimSpace(rhs))
		if err != nil {
			return fmt.Errorf("in pred %s: %w", name, err)
		}
		prog.Preds[name] = LogicPredDef{Name: name, Params: params, Body: body}
		return nil
	}

	for _, v := range fields["var"] {
		if err := parseVarLine(v); err != nil {
			return nil, err
		}
	}
	for _, l := range fields["let"] {
		if err := parseLetLine(l); err != nil {
			return nil, err
		}
	}
	for _, pr := range fields["pred"] {
		if err := parsePredLine(pr); err != nil {
			return nil, err
		}
	}
	for _, r := range fields["requires"] {
		e, err := ParseLogicExpr(r)
		if err != nil {
			return nil, fmt.Errorf("requires %q: %w", r, err)
		}
		prog.Requires = append(prog.Requires, LogicFormula{Raw: r, Expr: e})
	}
	for _, en := range fields["ensures"] {
		e, err := ParseLogicExpr(en)
		if err != nil {
			return nil, fmt.Errorf("ensures %q: %w", en, err)
		}
		prog.Ensures = append(prog.Ensures, LogicFormula{Raw: en, Expr: e})
	}
	for _, inv := range fields["invariant"] {
		e, err := ParseLogicExpr(inv)
		if err != nil {
			return nil, fmt.Errorf("invariant %q: %w", inv, err)
		}
		prog.Invariants = append(prog.Invariants, LogicFormula{Raw: inv, Expr: e})
	}
	for _, a := range fields["assert"] {
		e, err := ParseLogicExpr(a)
		if err != nil {
			return nil, fmt.Errorf("assert %q: %w", a, err)
		}
		prog.Assertions = append(prog.Assertions, LogicFormula{Raw: a, Expr: e})
	}

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "pred "):
			if err := parsePredLine(strings.TrimSpace(line[5:])); err != nil {
				return nil, err
			}
		case strings.HasPrefix(line, "var "):
			if err := parseVarLine(strings.TrimSpace(line[4:])); err != nil {
				return nil, err
			}
		case strings.HasPrefix(line, "let "):
			if err := parseLetLine(strings.TrimSpace(line[4:])); err != nil {
				return nil, err
			}
		default:
			e, err := ParseLogicExpr(line)
			if err != nil {
				return nil, fmt.Errorf("formula %q: %w", line, err)
			}
			prog.Assertions = append(prog.Assertions, LogicFormula{Raw: line, Expr: e})
		}
	}

	if len(prog.Assertions) == 0 && len(prog.Ensures) == 0 && len(prog.Invariants) == 0 {
		return nil, fmt.Errorf("logic block contains no assertions, ensures, or invariants to verify")
	}
	return prog, nil
}

func (p *logicParser) peek() logicToken {
	if p.pos >= len(p.toks) {
		return logicToken{kind: ltEOF}
	}
	return p.toks[p.pos]
}

func (p *logicParser) peekN(n int) logicToken {
	if p.pos+n >= len(p.toks) {
		return logicToken{kind: ltEOF}
	}
	return p.toks[p.pos+n]
}

func (p *logicParser) next() logicToken {
	t := p.peek()
	if p.pos < len(p.toks) {
		p.pos++
	}
	return t
}

func (p *logicParser) expect(kind logicTokKind, val string) error {
	t := p.next()
	if t.kind != kind || (val != "" && t.val != val) {
		return fmt.Errorf("expected %q, got %q", val, t.val)
	}
	return nil
}

func (p *logicParser) parseIff() (LogicExpr, error) {
	left, err := p.parseImplies()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == ltOp && p.peek().val == "<=>" {
		p.next()
		right, err := p.parseImplies()
		if err != nil {
			return nil, err
		}
		left = exprBinary{Op: "<=>", Left: left, Right: right}
	}
	return left, nil
}

func (p *logicParser) parseImplies() (LogicExpr, error) {
	left, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	if p.peek().kind == ltOp && p.peek().val == "=>" {
		p.next()
		right, err := p.parseImplies()
		if err != nil {
			return nil, err
		}
		return exprBinary{Op: "=>", Left: left, Right: right}, nil
	}
	return left, nil
}

func (p *logicParser) parseOr() (LogicExpr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for (p.peek().kind == ltOp && p.peek().val == "||") || (p.peek().kind == ltIdent && strings.EqualFold(p.peek().val, "or")) {
		p.next()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = exprBinary{Op: "||", Left: left, Right: right}
	}
	return left, nil
}

func (p *logicParser) parseAnd() (LogicExpr, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for (p.peek().kind == ltOp && p.peek().val == "&&") || (p.peek().kind == ltIdent && strings.EqualFold(p.peek().val, "and")) {
		p.next()
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = exprBinary{Op: "&&", Left: left, Right: right}
	}
	return left, nil
}

func (p *logicParser) parseUnary() (LogicExpr, error) {
	t := p.peek()
	if (t.kind == ltOp && t.val == "!") || (t.kind == ltIdent && strings.EqualFold(t.val, "not")) {
		p.next()
		e, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return exprUnary{Op: "!", Expr: e}, nil
	}
	if t.kind == ltIdent && (t.val == "forall" || t.val == "exists") {
		return p.parseQuant()
	}
	return p.parseCompare()
}

func (p *logicParser) parseQuant() (LogicExpr, error) {
	kind := p.next().val
	var bindings []QuantBinding
	for {
		vTok := p.next()
		if vTok.kind != ltIdent {
			return nil, fmt.Errorf("expected variable name after %s, got %q", kind, vTok.val)
		}
		b := QuantBinding{Var: vTok.val}
		if p.peek().kind == ltIdent && p.peek().val == "in" {
			p.next()
			tTok := p.next()
			if tTok.kind != ltIdent && tTok.kind != ltString {
				return nil, fmt.Errorf("expected target name after 'in', got %q", tTok.val)
			}
			b.Target = tTok.val
		} else if p.peek().kind == ltColon {

			if p.peekN(1).kind == ltIdent && isKnownLogicType(p.peekN(1).val) &&
				(p.peekN(2).kind == ltColon || p.peekN(2).kind == ltComma || (p.peekN(2).kind == ltIdent && p.peekN(2).val == "where")) {
				p.next()
				b.Type = normalizeLogicType(p.next().val)
			}
		}
		bindings = append(bindings, b)
		if p.peek().kind == ltComma {
			p.next()
			continue
		}
		break
	}
	var where LogicExpr
	if p.peek().kind == ltIdent && p.peek().val == "where" {
		p.next()
		var err error
		where, err = p.parseIff()
		if err != nil {
			return nil, err
		}
	}
	if err := p.expect(ltColon, ":"); err != nil {
		return nil, fmt.Errorf("expected ':' before %s body: %w", kind, err)
	}
	body, err := p.parseIff()
	if err != nil {
		return nil, err
	}
	return exprQuant{Kind: kind, Bindings: bindings, Where: where, Body: body}, nil
}

func isKnownLogicType(s string) bool {
	switch strings.ToLower(s) {
	case "int", "nat", "real", "float", "bool", "string", "str":
		return true
	}
	return false
}

func normalizeLogicType(s string) string {
	switch strings.ToLower(s) {
	case "int":
		return "Int"
	case "nat":
		return "Nat"
	case "real", "float":
		return "Real"
	case "bool":
		return "Bool"
	case "string", "str":
		return "String"
	}
	return s
}

func (p *logicParser) parseCompare() (LogicExpr, error) {
	left, err := p.parseAdd()
	if err != nil {
		return nil, err
	}
	t := p.peek()
	if t.kind == ltOp && (t.val == "==" || t.val == "!=" || t.val == "<" || t.val == "<=" || t.val == ">" || t.val == ">=") {
		op := p.next().val
		right, err := p.parseAdd()
		if err != nil {
			return nil, err
		}
		return exprBinary{Op: op, Left: left, Right: right}, nil
	}
	if t.kind == ltIdent && (t.val == "in" || t.val == "matches" || t.val == "contains") {
		op := p.next().val
		right, err := p.parseAdd()
		if err != nil {
			return nil, err
		}
		return exprBinary{Op: op, Left: left, Right: right}, nil
	}
	return left, nil
}

func (p *logicParser) parseAdd() (LogicExpr, error) {
	left, err := p.parseMul()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == ltOp && (p.peek().val == "+" || p.peek().val == "-") {
		op := p.next().val
		right, err := p.parseMul()
		if err != nil {
			return nil, err
		}
		left = exprBinary{Op: op, Left: left, Right: right}
	}
	return left, nil
}

func (p *logicParser) parseMul() (LogicExpr, error) {
	left, err := p.parseNeg()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == ltOp && (p.peek().val == "*" || p.peek().val == "/" || p.peek().val == "%") {
		op := p.next().val
		right, err := p.parseNeg()
		if err != nil {
			return nil, err
		}
		left = exprBinary{Op: op, Left: left, Right: right}
	}
	return left, nil
}

func (p *logicParser) parseNeg() (LogicExpr, error) {
	if p.peek().kind == ltOp && p.peek().val == "-" {
		p.next()
		e, err := p.parseNeg()
		if err != nil {
			return nil, err
		}
		return exprUnary{Op: "-", Expr: e}, nil
	}
	return p.parsePostfix()
}

func (p *logicParser) parsePostfix() (LogicExpr, error) {
	expr, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == ltDot {
		p.next()
		mem := p.next()
		if mem.kind != ltIdent {
			return nil, fmt.Errorf("expected property or method name after '.', got %q", mem.val)
		}
		if p.peek().kind == ltLParen {
			args, err := p.parseCallArgs()
			if err != nil {
				return nil, err
			}
			expr = exprCall{Obj: expr, Name: mem.val, Args: args}
		} else {
			expr = exprMember{Obj: expr, Prop: mem.val}
		}
	}
	return expr, nil
}

func (p *logicParser) parseCallArgs() ([]LogicExpr, error) {
	if err := p.expect(ltLParen, "("); err != nil {
		return nil, err
	}
	var args []LogicExpr
	if p.peek().kind != ltRParen {
		for {
			a, err := p.parseIff()
			if err != nil {
				return nil, err
			}
			args = append(args, a)
			if p.peek().kind == ltComma {
				p.next()
				continue
			}
			break
		}
	}
	if err := p.expect(ltRParen, ")"); err != nil {
		return nil, err
	}
	return args, nil
}

func (p *logicParser) parsePrimary() (LogicExpr, error) {
	t := p.peek()
	switch t.kind {
	case ltLParen:
		p.next()
		e, err := p.parseIff()
		if err != nil {
			return nil, err
		}
		if err := p.expect(ltRParen, ")"); err != nil {
			return nil, err
		}
		return e, nil
	case ltNumber:
		p.next()
		v, err := strconv.ParseFloat(t.val, 64)
		if err != nil {
			return nil, err
		}
		return exprNum{Val: v, IsFloat: t.isFloat}, nil
	case ltString:
		p.next()
		return exprStr{Val: t.val}, nil
	case ltIdent:
		p.next()
		if t.val == "true" {
			return exprBool{Val: true}, nil
		}
		if t.val == "false" {
			return exprBool{Val: false}, nil
		}

		if (t.val == "count" || t.val == "sum" || t.val == "max" || t.val == "min") && p.peek().kind == ltLParen {
			if p.looksLikeAggregate() {
				return p.parseAggregate(t.val)
			}
		}
		if p.peek().kind == ltLParen {
			args, err := p.parseCallArgs()
			if err != nil {
				return nil, err
			}
			return exprCall{Name: t.val, Args: args}, nil
		}
		return exprIdent{Name: t.val}, nil
	default:
		return nil, fmt.Errorf("unexpected token %q in logic expression", t.val)
	}
}

func (p *logicParser) looksLikeAggregate() bool {

	if p.peekN(1).kind == ltIdent && p.peekN(2).kind == ltIdent && p.peekN(2).val == "in" {
		return true
	}
	if p.peekN(1).kind == ltIdent && p.peekN(2).kind == ltRParen {

		return true
	}
	return false
}

func (p *logicParser) parseAggregate(kind string) (LogicExpr, error) {
	if err := p.expect(ltLParen, "("); err != nil {
		return nil, err
	}
	first := p.next()
	if p.peek().kind == ltRParen && kind == "count" {
		p.next()
		return exprAggregate{Kind: "count", Target: first.val}, nil
	}
	if err := p.expect(ltIdent, "in"); err != nil {
		return nil, err
	}
	targetTok := p.next()
	if targetTok.kind != ltIdent && targetTok.kind != ltString {
		return nil, fmt.Errorf("expected target after 'in' in %s()", kind)
	}
	var where LogicExpr
	if p.peek().kind == ltIdent && p.peek().val == "where" {
		p.next()
		var err error
		where, err = p.parseIff()
		if err != nil {
			return nil, err
		}
	}
	var valExpr LogicExpr
	if p.peek().kind == ltIdent && p.peek().val == "of" {
		p.next()
		var err error
		valExpr, err = p.parseIff()
		if err != nil {
			return nil, err
		}
	}
	if kind != "count" && valExpr == nil {
		return nil, fmt.Errorf("%s(...) requires 'of <expr>'", kind)
	}
	if err := p.expect(ltRParen, ")"); err != nil {
		return nil, err
	}
	return exprAggregate{Kind: kind, Var: first.val, Target: targetTok.val, Where: where, Value: valExpr}, nil
}
