package engine

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type LogicProgram struct {
	Preds      map[string]LogicPredDef
	Vars       []LogicVarDecl
	Lets       []LogicLetDecl
	Requires   []LogicFormula
	Ensures    []LogicFormula
	Invariants []LogicFormula
	Assertions []LogicFormula
}

type LogicPredDef struct {
	Name   string
	Params []string
	Body   LogicExpr
}

type LogicVarDecl struct {
	Name string
	Type string
}

type LogicLetDecl struct {
	Name string
	Expr LogicExpr
}

type LogicFormula struct {
	Raw  string
	Expr LogicExpr
}

type LogicExpr interface {
	logicExprNode()
	String() string
}

type exprBool struct{ Val bool }

type exprNum struct {
	Val     float64
	IsFloat bool
}

type exprStr struct{ Val string }

type exprIdent struct{ Name string }

type exprMember struct {
	Obj  LogicExpr
	Prop string
}

type exprCall struct {
	Obj  LogicExpr
	Name string
	Args []LogicExpr
}

type exprUnary struct {
	Op   string
	Expr LogicExpr
}

type exprBinary struct {
	Op    string
	Left  LogicExpr
	Right LogicExpr
}

type QuantBinding struct {
	Var    string
	Target string
	Type   string
}

type exprQuant struct {
	Kind     string
	Bindings []QuantBinding
	Where    LogicExpr
	Body     LogicExpr
}

type exprAggregate struct {
	Kind   string
	Var    string
	Target string
	Where  LogicExpr
	Value  LogicExpr
}

type logicTokKind int

type logicToken struct {
	kind    logicTokKind
	val     string
	isFloat bool
}

const (
	ltEOF logicTokKind = iota
	ltIdent
	ltNumber
	ltString
	ltLParen
	ltRParen
	ltComma
	ltDot
	ltColon
	ltAssign
	ltOp
)

func (e exprBool) String() string { return strconv.FormatBool(e.Val) }

func (e exprNum) String() string {
	if !e.IsFloat && e.Val == float64(int64(e.Val)) {
		return strconv.FormatInt(int64(e.Val), 10)
	}
	return strconv.FormatFloat(e.Val, 'f', -1, 64)
}

func (e exprStr) String() string { return strconv.Quote(e.Val) }

func (e exprIdent) String() string { return e.Name }

func (e exprMember) String() string { return e.Obj.String() + "." + e.Prop }

func (e exprCall) String() string {
	args := make([]string, len(e.Args))
	for i, a := range e.Args {
		args[i] = a.String()
	}
	if e.Obj != nil {
		return fmt.Sprintf("%s.%s(%s)", e.Obj.String(), e.Name, strings.Join(args, ", "))
	}
	return fmt.Sprintf("%s(%s)", e.Name, strings.Join(args, ", "))
}

func (e exprUnary) String() string { return e.Op + e.Expr.String() }

func (e exprBinary) String() string {
	return fmt.Sprintf("(%s %s %s)", e.Left.String(), e.Op, e.Right.String())
}

func (e exprQuant) String() string {
	parts := make([]string, len(e.Bindings))
	for i, b := range e.Bindings {
		if b.Target != "" {
			parts[i] = b.Var + " in " + b.Target
		} else if b.Type != "" {
			parts[i] = b.Var + ": " + b.Type
		} else {
			parts[i] = b.Var
		}
	}
	w := ""
	if e.Where != nil {
		w = " where " + e.Where.String()
	}
	return fmt.Sprintf("%s %s%s: %s", e.Kind, strings.Join(parts, ", "), w, e.Body.String())
}

func (e exprAggregate) String() string {
	if e.Var == "" {
		return fmt.Sprintf("%s(%s)", e.Kind, e.Target)
	}
	s := fmt.Sprintf("%s(%s in %s", e.Kind, e.Var, e.Target)
	if e.Where != nil {
		s += " where " + e.Where.String()
	}
	if e.Value != nil {
		s += " of " + e.Value.String()
	}
	return s + ")"
}

func (e exprQuant) IsCodebaseQuant() bool {
	for _, b := range e.Bindings {
		if b.Target != "" {
			return true
		}
	}
	return false
}

func (e exprBool) logicExprNode() {}

func (e exprNum) logicExprNode() {}

func (e exprStr) logicExprNode() {}

func (e exprIdent) logicExprNode() {}

func (e exprMember) logicExprNode() {}

func (e exprCall) logicExprNode() {}

func (e exprUnary) logicExprNode() {}

func (e exprBinary) logicExprNode() {}

func (e exprQuant) logicExprNode() {}

func (e exprAggregate) logicExprNode() {}

func lexLogic(src string) ([]logicToken, error) {
	toks := make([]logicToken, 0, len(src)/3+4)
	n := len(src)
	i := 0
	for i < n {
		b := src[i]
		if b == ' ' || b == '\t' || b == '\n' || b == '\r' {
			i++
			continue
		}

		if b < utf8.RuneSelf {
			if b == '"' || b == '\'' {
				q := b
				i++
				start := i
				hasEscape := false
				closed := false
				for i < n {
					if src[i] == '\\' && i+1 < n {
						hasEscape = true
						i += 2
						continue
					}
					if src[i] == q {
						closed = true
						break
					}
					i++
				}
				if !closed {
					return nil, fmt.Errorf("unterminated string literal")
				}
				var val string
				if !hasEscape {
					val = src[start:i]
				} else {
					var sb strings.Builder
					sb.Grow(i - start)
					for j := start; j < i; j++ {
						if src[j] == '\\' && j+1 < i {
							j++
							switch src[j] {
							case 'n':
								sb.WriteByte('\n')
							case 't':
								sb.WriteByte('\t')
							default:
								sb.WriteByte(src[j])
							}
							continue
						}
						sb.WriteByte(src[j])
					}
					val = sb.String()
				}
				i++
				toks = append(toks, logicToken{kind: ltString, val: val})
				continue
			}

			if b >= '0' && b <= '9' {
				start := i
				hasDot := false
				for i < n {
					c := src[i]
					if c >= '0' && c <= '9' {
						i++
						continue
					}
					if c == '.' && !hasDot && i+1 < n && src[i+1] >= '0' && src[i+1] <= '9' {
						hasDot = true
						i++
						continue
					}
					break
				}
				toks = append(toks, logicToken{kind: ltNumber, val: src[start:i], isFloat: hasDot})
				continue
			}

			if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' {
				start := i
				for i < n {
					c := src[i]
					if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
						i++
						continue
					}
					if c == '-' {
						if i+1 < n && src[i+1] == '>' {
							break
						}
						if i+1 < n {
							nr, _ := utf8.DecodeRuneInString(src[i+1:])
							if unicode.IsLetter(nr) {
								i++
								continue
							}
						}
						break
					}
					if c >= utf8.RuneSelf {
						r, w := utf8.DecodeRuneInString(src[i:])
						if unicode.IsLetter(r) || unicode.IsDigit(r) {
							i += w
							continue
						}
					}
					break
				}
				toks = append(toks, logicToken{kind: ltIdent, val: src[start:i]})
				continue
			}

			if i+2 < n {
				if (b == '<' && src[i+1] == '=' && src[i+2] == '>') || (b == '<' && src[i+1] == '-' && src[i+2] == '>') {
					toks = append(toks, logicToken{kind: ltOp, val: "<=>"})
					i += 3
					continue
				}
			}
			if i+1 < n {
				b2 := src[i+1]
				switch {
				case b == ':' && b2 == '=':
					toks = append(toks, logicToken{kind: ltAssign, val: ":="})
					i += 2
					continue
				case (b == '=' && b2 == '>') || (b == '-' && b2 == '>'):
					toks = append(toks, logicToken{kind: ltOp, val: "=>"})
					i += 2
					continue
				case b == '&' && b2 == '&':
					toks = append(toks, logicToken{kind: ltOp, val: "&&"})
					i += 2
					continue
				case b == '|' && b2 == '|':
					toks = append(toks, logicToken{kind: ltOp, val: "||"})
					i += 2
					continue
				case b == '=' && b2 == '=':
					toks = append(toks, logicToken{kind: ltOp, val: "=="})
					i += 2
					continue
				case b == '!' && b2 == '=':
					toks = append(toks, logicToken{kind: ltOp, val: "!="})
					i += 2
					continue
				case b == '<' && b2 == '=':
					toks = append(toks, logicToken{kind: ltOp, val: "<="})
					i += 2
					continue
				case b == '>' && b2 == '=':
					toks = append(toks, logicToken{kind: ltOp, val: ">="})
					i += 2
					continue
				}
			}

			switch b {
			case '(':
				toks = append(toks, logicToken{kind: ltLParen, val: "("})
			case ')':
				toks = append(toks, logicToken{kind: ltRParen, val: ")"})
			case ',':
				toks = append(toks, logicToken{kind: ltComma, val: ","})
			case '.':
				toks = append(toks, logicToken{kind: ltDot, val: "."})
			case ':':
				toks = append(toks, logicToken{kind: ltColon, val: ":"})
			case '=':
				toks = append(toks, logicToken{kind: ltOp, val: "=="})
			case '!':
				toks = append(toks, logicToken{kind: ltOp, val: "!"})
			case '<':
				toks = append(toks, logicToken{kind: ltOp, val: "<"})
			case '>':
				toks = append(toks, logicToken{kind: ltOp, val: ">"})
			case '+':
				toks = append(toks, logicToken{kind: ltOp, val: "+"})
			case '-':
				toks = append(toks, logicToken{kind: ltOp, val: "-"})
			case '*':
				toks = append(toks, logicToken{kind: ltOp, val: "*"})
			case '/':
				toks = append(toks, logicToken{kind: ltOp, val: "/"})
			case '%':
				toks = append(toks, logicToken{kind: ltOp, val: "%"})
			default:
				return nil, fmt.Errorf("unexpected character %q in logic expression", string(b))
			}
			i++
			continue
		}

		r, w := utf8.DecodeRuneInString(src[i:])
		if unicode.IsSpace(r) {
			i += w
			continue
		}
		switch r {
		case '∀':
			toks = append(toks, logicToken{kind: ltIdent, val: "forall"})
			i += w
			continue
		case '∃':
			toks = append(toks, logicToken{kind: ltIdent, val: "exists"})
			i += w
			continue
		case '⇒', '→':
			toks = append(toks, logicToken{kind: ltOp, val: "=>"})
			i += w
			continue
		case '⇔', '↔':
			toks = append(toks, logicToken{kind: ltOp, val: "<=>"})
			i += w
			continue
		case '∧':
			toks = append(toks, logicToken{kind: ltOp, val: "&&"})
			i += w
			continue
		case '∨':
			toks = append(toks, logicToken{kind: ltOp, val: "||"})
			i += w
			continue
		case '¬':
			toks = append(toks, logicToken{kind: ltOp, val: "!"})
			i += w
			continue
		case '≤':
			toks = append(toks, logicToken{kind: ltOp, val: "<="})
			i += w
			continue
		case '≥':
			toks = append(toks, logicToken{kind: ltOp, val: ">="})
			i += w
			continue
		case '≠':
			toks = append(toks, logicToken{kind: ltOp, val: "!="})
			i += w
			continue
		}
		if unicode.IsLetter(r) {
			start := i
			i += w
			for i < n {
				nr, nw := utf8.DecodeRuneInString(src[i:])
				if unicode.IsLetter(nr) || unicode.IsDigit(nr) || nr == '_' {
					i += nw
					continue
				}
				if nr == '-' {
					if i+1 < n && src[i+1] == '>' {
						break
					}
					if i+1 < n {
						nnr, _ := utf8.DecodeRuneInString(src[i+1:])
						if unicode.IsLetter(nnr) {
							i++
							continue
						}
					}
				}
				break
			}
			toks = append(toks, logicToken{kind: ltIdent, val: src[start:i]})
			continue
		}
		return nil, fmt.Errorf("unexpected character %q in logic expression", string(r))
	}
	toks = append(toks, logicToken{kind: ltEOF})
	return toks, nil
}
