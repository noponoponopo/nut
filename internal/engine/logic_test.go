package engine

import "testing"

func TestParseLogicExprAndProgram(t *testing.T) {
	expr, err := ParseLogicExpr(`forall f in core: !f.in_cycle && f.lines <= 650 => f.name != ""`)
	if err != nil {
		t.Fatalf("ParseLogicExpr failed: %v", err)
	}
	if expr == nil {
		t.Fatal("expected non-nil expr")
	}

	if _, err := ParseLogicExpr("forall f in : f.lines > 0"); err == nil {
		t.Fatal("expected syntax error for incomplete quantifier")
	}

	prog, err := ParseLogicProgram(
		map[string][]string{
			"requires": {"amount <= balance"},
			"ensures":  {"balance - amount >= 0"},
		},
		[]string{
			"var balance: Nat",
			"var amount: Nat",
			"pred ok(f) := f.lines <= 100",
			"forall f in src: ok(f)",
		},
	)
	if err != nil {
		t.Fatalf("ParseLogicProgram failed: %v", err)
	}
	if len(prog.Vars) != 2 || len(prog.Preds) != 1 || len(prog.Requires) != 1 || len(prog.Ensures) != 1 || len(prog.Assertions) != 1 {
		t.Fatalf("unexpected parsed program: %+v", prog)
	}
}

func TestParseSMTModel(t *testing.T) {
	model := parseSMTModel("(model\n  (define-fun x () Int\n    (- 42))\n  (define-fun r () Real (/ 3 2))\n)", []string{"x", "r"})
	if model["x"] != "-42" || model["r"] != "3/2" {
		t.Fatalf("unexpected SMT model: %#v", model)
	}
}
