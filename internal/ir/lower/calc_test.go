package lower

import (
	"reflect"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// TestChainedAssignmentBindsNoCalcOutput locks that a chained target writing another
// object's feature does not count as the calc computing its own output of that name.
func TestChainedAssignmentBindsNoCalcOutput(t *testing.T) {
	outputs := []program.CalcOutput{{Name: "x"}}
	chained := []Statement{Assign{Target: "x", Chain: &AssignTarget{Text: "foo.x"}}}
	if assigned := assignedOutputs(chained, outputs, nil); len(assigned) != 0 {
		t.Errorf("assignedOutputs(chained) = %v; want none, since foo.x is another object's feature", assigned)
	}
	plain := []Statement{Assign{Target: "x"}}
	if assigned := assignedOutputs(plain, outputs, nil); !assigned["x"] {
		t.Errorf("assignedOutputs(plain) = %v; want x, which the body does bind", assigned)
	}
}

const calcIdentitySrc = `
	package P {
		calc def Base { in a : Real = 1.0; in b : Real; return : Real = a + b; }
		calc def Derived :> Base { in c : Real = 2.0; out d : Real = a * c; }
		analysis def Study { subject s = 3; in n = 4; return : Real = n; }
	}
`

// identityCalc lowers the member of P named name in src, with the environment a
// runtime would hand the lowering.
func identityCalc(t *testing.T, src, name string) (*program.Calc, *CalcTrees) {
	t.Helper()
	p := parser.New(source.New("calc.sysml", []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		t.Fatalf("parse errors: %v", p.Diagnostics)
	}
	idx := symbols.NewIndexFromDoc("calc.sysml", root)
	resolver := resolve.New(idx)
	sym, _ := idx.DocumentRoot("calc.sysml").ChildFor(root.Members[0].(*ast.Membership).Member).LookupLocal(name)
	if sym == nil {
		t.Fatalf("P::%s not indexed", name)
	}
	return ToCalc(sym, CalcEnv{Semantics: semantics.NewModel(resolver), Resolver: resolver})
}

// TestToCalcResolvesTheChain pins what ToCalc records for an inherited interface: parameters
// in signature order (KerML 7.4.7.2), redeclared outputs, the result and the body owner.
func TestToCalcResolvesTheChain(t *testing.T) {
	calc, trees := identityCalc(t, calcIdentitySrc, "Derived")
	if calc.Name != "P::Derived" || calc.Kind != "calc" || calc.Label != "calc P::Derived" {
		t.Fatalf("identity = %q %q %q", calc.Name, calc.Kind, calc.Label)
	}
	if calc.Origin.Path != "P::Derived" || calc.Origin.Doc != "calc.sysml" {
		t.Fatalf("origin = %+v", calc.Origin)
	}
	if got := calc.ParamNames; !reflect.DeepEqual(got, []string{"c", "b"}) {
		t.Fatalf("ParamNames = %v", got)
	}
	if len(calc.Chain) != 2 || calc.Chain[1] != calc.Sym {
		t.Fatalf("Chain = %v", calc.Chain)
	}
	if calc.Params[0].Default == 0 || calc.Params[1].Default != 0 {
		t.Fatalf("defaults = %v %v", calc.Params[0].Default, calc.Params[1].Default)
	}
	if calc.Params[0].Owner != calc.Sym || calc.Aliases["a"] != "c" {
		t.Fatalf("c stands for a: owner %v, aliases %v", calc.Params[0].Owner, calc.Aliases)
	}
	if trees.Expr(calc.Params[0].Default) == nil || trees.Expr(calc.Params[1].Default) != nil {
		t.Fatal("Expr does not answer the defaults' ids")
	}
	if len(calc.Params[0].Declarations) != 2 || calc.Params[0].Declarations[0].Owner != calc.Chain[0] {
		t.Fatalf("Declarations of c = %+v", calc.Params[0].Declarations)
	}
	if at := calc.ResultOutputIndex(); at < 0 || calc.Outputs[at].Value == 0 || calc.Outputs[at].Owner != calc.Chain[0] {
		t.Fatalf("result output = %d %+v", at, calc.Outputs)
	}
	// The `out d = a * c` binding is a return of the body, not a step the invocation runs.
	if !calc.Returns || calc.StepsReturn || calc.Result != 0 || calc.BodyOwner != calc.Sym {
		t.Fatalf("Returns=%v StepsReturn=%v Result=%v BodyOwner=%v", calc.Returns, calc.StepsReturn, calc.Result, calc.BodyOwner)
	}
}

// TestToCalcIDsDenseAndDeterministic pins the expression table: ids dense from 1
// in the order the record states them, the same across two lowerings.
func TestToCalcIDsDenseAndDeterministic(t *testing.T) {
	first, trees := identityCalc(t, calcIdentitySrc, "Study")
	second, _ := identityCalc(t, calcIdentitySrc, "Study")
	var ids []program.ExprID
	for _, p := range first.Params {
		ids = append(ids, p.Default)
	}
	for _, out := range first.Outputs {
		ids = append(ids, out.Value)
	}
	ids = append(ids, first.Result)
	seen := map[program.ExprID]bool{}
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if seen[id] || trees.Expr(id) == nil || trees.Exprs.At(id) == nil {
			t.Fatalf("id %d is not a distinct table index: %v", id, ids)
		}
		seen[id] = true
	}
	// Each of Study's three values is a literal or a name, so the table holds them alone.
	if len(seen) != 3 || trees.Exprs.At(program.ExprID(len(seen)+1)) != nil {
		t.Fatalf("%d ids, want the table's 3 expressions", len(seen))
	}
	if first.Kind != "analysis" || !first.Params[0].IsSubject || first.ParamNames[0] != "s" {
		t.Fatalf("subject not first: %+v", first.ParamNames)
	}
	first.Sym, second.Sym, first.Chain, second.Chain = nil, nil, nil, nil
	for i := range first.Params {
		first.Params[i].Sym, first.Params[i].Owner, first.Params[i].Declarations = nil, nil, nil
		second.Params[i].Sym, second.Params[i].Owner, second.Params[i].Declarations = nil, nil, nil
	}
	for i := range first.Outputs {
		first.Outputs[i].Owner, first.Outputs[i].Declarations = nil, nil
		second.Outputs[i].Owner, second.Outputs[i].Declarations = nil, nil
	}
	first.BodyOwner, second.BodyOwner = nil, nil
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("two lowerings differ:\n%+v\n%+v", first, second)
	}
}

// TestCalcBindingEndsCarryIDsOfTheirOwnTable pins that the ends of a calculation's bindings are
// interned apart from the expressions its body reads, and what an end reports of what it states.
func TestCalcBindingEndsCarryIDsOfTheirOwnTable(t *testing.T) {
	_, trees := identityCalc(t, `package P {
		calc def Pick {
			in xs : ScalarValues::Integer[*];
			in y : ScalarValues::Integer;
			attribute held : ScalarValues::Integer;
			bind result = y;
			bind held = xs#(2);
			return : ScalarValues::Integer;
		}
	}`, "Pick")
	if len(trees.Bindings) != 2 {
		t.Fatalf("%d bindings, want 2", len(trees.Bindings))
	}
	stated, selecting := 0, 0
	for _, binding := range trees.Bindings {
		for _, end := range binding.Ends {
			if end.Stated() != (end.ExprID != 0) || end.Selects() != (end.IndexID != 0) {
				t.Errorf("end %q: stated %t with id %d, selects %t with id %d", end.Path, end.Stated(), end.ExprID, end.Selects(), end.IndexID)
			}
			if end.Stated() {
				stated++
				if entry := trees.BindingExprs.Entry(end.ExprID); entry == nil || entry.Tree != end.expr {
					t.Errorf("end %q: id %d is not its expression in the bindings' table", end.Path, end.ExprID)
				}
			}
			if end.Selects() {
				selecting++
				if entry := trees.BindingExprs.Entry(end.IndexID); entry == nil || entry.Tree != end.index {
					t.Errorf("end %q: id %d is not its index in the bindings' table", end.Path, end.IndexID)
				}
			}
		}
	}
	// What the body reads decides whether the calc closes over what is around it.
	trees.Exprs.Each(func(entry *ExprEntry) bool {
		for _, binding := range trees.Bindings {
			for _, end := range binding.Ends {
				if end.Selects() && (entry.Tree == end.expr || entry.Tree == end.index) {
					t.Errorf("the end %q is among the expressions the calc's body reads", end.Path)
				}
			}
		}
		return true
	})
	if stated == 0 || selecting != 1 {
		t.Fatalf("%d ends state an expression and %d select an element, want some and 1", stated, selecting)
	}
}
