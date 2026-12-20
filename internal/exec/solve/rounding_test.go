package solve

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"strings"
	"testing"
)

// realVars are named variables declared Real, held in binary64, for building
// queries by hand.
func realVars(names ...string) []*Var {
	vars := make([]*Var, len(names))
	for i, name := range names {
		vars[i] = &Var{Name: name, Sort: Real, Binary64: true}
	}
	return vars
}

// siteVars are the rounding-site variables a rounding-sound query declares, in
// declaration order.
func siteVars(q *Query) []*Var {
	var out []*Var
	for _, v := range q.Vars {
		if strings.HasPrefix(v.Name, "rounded!") {
			out = append(out, v)
		}
	}
	return out
}

// axioms are a rounding-sound query's axioms, the assertions it adds in role
// RoleDefined with condition "rounding".
func axioms(q *Query) []Assertion {
	var out []Assertion
	for _, a := range q.Assertions {
		if a.From.Role == RoleDefined && a.From.Condition == "rounding" {
			out = append(out, a)
		}
	}
	return out
}

// TestRoundingSoundRealOperationSites: each real-sorted arithmetic operation is
// a site, replaced by a variable bounded by the doubles the exact value lies
// between.
func TestRoundingSoundRealOperationSites(t *testing.T) {
	vars := realVars("x")
	site := Binary(OpAdd, Real, VarTerm(vars[0]), RealTerm(big.NewRat(1, 1)))
	q := &Query{Kind: "constraint", Element: "C", Vars: vars, Assertions: []Assertion{
		{Term: Binary(OpGt, Bool, site, RealTerm(big.NewRat(2, 1))), From: Provenance{Role: RoleRequired}},
	}}
	sound := q.RoundingSound()
	if got := writeTerm(sound.Assertions[0].Term); got != "(> |rounded!!0| 2.0)" {
		t.Fatalf("rewritten assertion is %s", got)
	}
	sites := siteVars(sound)
	if len(sites) != 1 {
		t.Fatalf("declared %d site variables, want 1: %+v", len(sites), sound.Vars)
	}
	// Z is {0, x, 1.0, 2.0}: two bounds per double, the site not bounding itself.
	if got := axioms(sound); len(got) != 8 {
		t.Fatalf("stated %d axioms, want 8:\n%s", len(got), Script(sound))
	}
	for _, a := range axioms(sound) {
		if !strings.HasPrefix(writeTerm(a.Term), "(=> ") {
			t.Errorf("axiom %s is not an implication", writeTerm(a.Term))
		}
	}
}

// TestRoundingSoundSharedSites: identical rewritten subterms share one site and
// one variable, so an operation written twice rounds once.
func TestRoundingSoundSharedSites(t *testing.T) {
	vars := realVars("x")
	site := Binary(OpAdd, Real, VarTerm(vars[0]), RealTerm(big.NewRat(1, 1)))
	q := &Query{Kind: "constraint", Element: "C", Vars: vars, Assertions: []Assertion{
		{Term: And(Binary(OpGt, Bool, site, RealTerm(new(big.Rat))), Binary(OpLt, Bool, site, RealTerm(big.NewRat(10, 1)))), From: Provenance{Role: RoleRequired}},
	}}
	sound := q.RoundingSound()
	if n := len(siteVars(sound)); n != 1 {
		t.Fatalf("declared %d site variables for one shared subterm, want 1", n)
	}
	if got := writeTerm(sound.Assertions[0].Term); got != "(and (> |rounded!!0| 0.0) (< |rounded!!0| 10.0))" {
		t.Errorf("rewritten assertion is %s", got)
	}
}

// TestRoundingSoundRatioIsExact: a whole-number quotient is the exact Rational,
// so it is no site at all.
func TestRoundingSoundRatioIsExact(t *testing.T) {
	a := &Var{Name: "a", Sort: Int}
	b := &Var{Name: "b", Sort: Int}
	q := &Query{Kind: "constraint", Element: "C", Vars: []*Var{a, b}, Assertions: []Assertion{
		{Term: Binary(OpGt, Bool, RatioDiv(VarTerm(a), VarTerm(b)), RealTerm(big.NewRat(1, 1))), From: Provenance{Role: RoleRequired}},
	}}
	sound := q.RoundingSound()
	if n := len(siteVars(sound)); n != 0 {
		t.Fatalf("declared %d site variables, want none: %v", n, sound.Vars)
	}
	if got := writeTerm(sound.Assertions[0].Term); got != "(> (/ (to_real a) (to_real b)) 1.0)" {
		t.Errorf("rewritten assertion is %s", got)
	}
}

// TestRoundingSoundNegationIsExact: negation is not a site — the float64
// negation is exact — while an Integer operand of Real arithmetic is one,
// rounding beyond 2^53, as is the sum.
func TestRoundingSoundNegationIsExact(t *testing.T) {
	vars := realVars("x")
	i := &Var{Name: "i", Sort: Int}
	q := &Query{Kind: "constraint", Element: "C", Vars: append(vars, i), Assertions: []Assertion{
		{Term: Binary(OpGt, Bool, Binary(OpAdd, Real, Unary(OpNeg, Real, VarTerm(vars[0])), ToReal(VarTerm(i))), RealTerm(new(big.Rat))), From: Provenance{Role: RoleRequired}},
	}}
	sound := q.RoundingSound()
	sites := siteVars(sound)
	if len(sites) != 2 {
		t.Fatalf("declared %d site variables, want the widened integer's and the sum's", len(sites))
	}
	if got := writeTerm(sound.Assertions[0].Term); got != "(> |rounded!!1| 0.0)" {
		t.Errorf("rewritten assertion is %s", got)
	}
}

// TestRoundingSoundLiteralIsTheFloat64: an exact literal binary64 arithmetic
// meets is the exact rational of its nearest float64 — 0.1 + x rounds 1/10.
func TestRoundingSoundLiteralIsTheFloat64(t *testing.T) {
	vars := realVars("x")
	tenth, _ := new(big.Rat).SetString("0.1")
	q := &Query{Kind: "constraint", Element: "C", Vars: vars, Assertions: []Assertion{
		{Term: Binary(OpGt, Bool, Binary(OpAdd, Real, VarTerm(vars[0]), RealTerm(tenth)), RealTerm(new(big.Rat))), From: Provenance{Role: RoleRequired}},
	}}
	sound := q.RoundingSound()
	var lit *Term
	for _, a := range axioms(sound) {
		walkTerms(a.Term, func(t *Term) {
			if t.Op == OpAdd && t.Args[1].Op == OpReal {
				lit = t.Args[1]
			}
		})
	}
	if lit == nil {
		t.Fatalf("no rewritten sum in:\n%s", Script(sound))
	}
	f, _ := tenth.Float64()
	exact := new(big.Rat).SetFloat64(f)
	if lit.Real.Cmp(exact) != 0 {
		t.Errorf("literal is %s, want the exact rational of the float64 %v", lit.Real, f)
	}
}

// TestRoundingSoundEvaluationGuards: a site another site bounds is guarded by
// the conditions under which the evaluator computes it — earlier conditions for
// the assertion order, and the operands deciding an `and`, `or`, `implies` or
// `ite` within a term.
func TestRoundingSoundEvaluationGuards(t *testing.T) {
	x := &Var{Name: "x", Sort: Real, Binary64: true}
	y := &Var{Name: "y", Sort: Real, Binary64: true}
	b := &Var{Name: "b", Sort: Bool}
	site0 := Binary(OpAdd, Real, VarTerm(x), RealTerm(big.NewRat(1, 1)))
	site1 := Binary(OpMul, Real, VarTerm(y), RealTerm(big.NewRat(2, 1)))
	// b; (x + 1.0 > 0.0) and (b implies y * 2.0 > 0.0):
	// site0 is computed when b holds, site1 when b ∧ x+1.0>0 ∧ b holds.
	q := &Query{Kind: "constraint", Element: "C", Vars: []*Var{x, y, b}, Assertions: []Assertion{
		{Term: VarTerm(b), From: Provenance{Role: RoleRequired, Condition: "b"}},
		{Term: And(
			Binary(OpGt, Bool, site0, RealTerm(new(big.Rat))),
			Binary(OpImplies, Bool, VarTerm(b), Binary(OpGt, Bool, site1, RealTerm(new(big.Rat)))),
		), From: Provenance{Role: RoleRequired}},
	}}
	sound := q.RoundingSound()
	if n := len(siteVars(sound)); n != 2 {
		t.Fatalf("declared %d site variables, want 2", n)
	}
	// site1's evaluation guard is `b ∧ x+1.0>0 ∧ b`; an axiom of site0 bounding
	// it is guarded by that, while an unconditional double needs no guard.
	var guarded, unguarded bool
	for _, a := range axioms(sound) {
		text := writeTerm(a.Term)
		if strings.Contains(text, "(=> (and (and (and b (> |rounded!!0| 0.0)) b) ") {
			guarded = true
		}
		if strings.HasPrefix(text, "(=> (<= ") || strings.HasPrefix(text, "(=> (>= ") {
			unguarded = true
		}
	}
	if !guarded {
		t.Error("no axiom guards a site by another site's evaluation condition:\n" + Script(sound))
	}
	if !unguarded {
		t.Error("no axiom bounds a site by an unconditional double:\n" + Script(sound))
	}
}

// TestRoundingSoundLemmaIsProved: the design's worked example — unsat over
// exact reals, proved again over the evaluator's float64 arithmetic.
func TestRoundingSoundLemmaIsProved(t *testing.T) {
	solver := requireSolver(t)
	ctx, idx := fixture(t, "<test>", `
		package P {
			private import ScalarValues::*;
			part hg { attribute efficiency : Real; attribute power : Real; }
			attribute d : Real;
			assert constraint lemma {
				(hg.efficiency >= 0.0 and hg.efficiency <= 1.0 and hg.power >= 0.0 and d >= 0.0)
				implies (hg.power * d * hg.efficiency) <= hg.power * d
			}
		}
	`)
	q, err := ConstraintViolation(ctx, symbolNamed(t, idx, "P::lemma"), nil, nil)
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	result, err := solver.Solve(context.Background(), q)
	if err != nil {
		t.Fatalf("solve: %v", err)
	}
	if result.Status != StatusUnsat || !result.RoundingProved {
		t.Fatalf("result is %s proved=%v, want unsat proved", result.Status, result.RoundingProved)
	}
}

// TestRoundingSoundOverflowYieldsNoVerdict: an assignment whose evaluation
// overflows is no counterexample — the evaluator refuses the non-finite result,
// so neither does it confirm the solver's witness — and no false proof either:
// the same lemma still proves, and pinning the overflow values leaves it proved
// since the exact claim is true where the evaluator only errors.
func TestRoundingSoundOverflowYieldsNoVerdict(t *testing.T) {
	solver := requireSolver(t)
	ctx, idx := fixture(t, "<test>", `
		package P {
			private import ScalarValues::*;
			part hg { attribute efficiency : Real; attribute power : Real; }
			attribute d : Real;
			assert constraint lemma {
				(hg.efficiency >= 0.0 and hg.efficiency <= 1.0 and hg.power >= 0.0 and d >= 0.0)
				implies (hg.power * d * hg.efficiency) <= hg.power * d
			}
		}
	`)
	q, err := ConstraintViolation(ctx, symbolNamed(t, idx, "P::lemma"), nil, nil)
	if err != nil {
		t.Fatalf("translate lemma: %v", err)
	}
	varNamed := func(tail string) string {
		for _, v := range q.Vars {
			if v.Name == tail || strings.HasSuffix(v.Name, "."+tail) || strings.HasSuffix(v.Name, "::"+tail) {
				return v.Name
			}
		}
		t.Fatalf("no variable names %s: %+v", tail, q.Vars)
		return ""
	}
	overflow := ModelValue{Kind: SortReal, Number: new(big.Rat).SetFloat64(1e200)}
	ok, why := q.Confirm(map[string]ModelValue{
		varNamed("power"):      overflow,
		varNamed("d"):          overflow,
		varNamed("efficiency"): {Kind: SortReal, Number: new(big.Rat)},
	})
	if ok {
		t.Fatal("the evaluator confirmed a witness whose arithmetic overflows")
	}
	if !strings.Contains(why, "not a finite Real") {
		t.Errorf("the witness was refused for %q, want the non-finite result named", why)
	}
	result, err := solver.Solve(context.Background(), q)
	if err != nil {
		t.Fatalf("solve lemma: %v", err)
	}
	if result.Status != StatusUnsat || !result.RoundingProved {
		t.Fatalf("lemma's violation is %s proved=%v, want unsat proved", result.Status, result.RoundingProved)
	}

	ctx, idx = fixture(t, "<test>", `
		package P {
			private import ScalarValues::*;
			part def Big {
				attribute power : Real = 1.0e200;
				attribute d : Real = 1.0e200;
				attribute efficiency : Real = 0.0;
				assert constraint lemma {
					(efficiency >= 0.0 and efficiency <= 1.0 and power >= 0.0 and d >= 0.0)
					implies (power * d * efficiency) <= power * d
				}
			}
			part big : Big;
		}
	`)
	big := symbolNamed(t, idx, "P::Big")
	lemma := symbolNamed(t, idx, "P::Big::lemma")
	inst, err := ctx.Instantiate(big)
	if err != nil {
		t.Fatalf("instantiate P::big: %v", err)
	}
	pins, _ := FixedFor(ctx, Fixing{Element: lemma, Owner: big, Object: inst, ObjectType: big})
	pinned, err := ConstraintViolation(ctx, lemma, lemma.OwnerScope, pins)
	if err != nil {
		t.Fatalf("translate pinned lemma: %v", err)
	}
	result, err = solver.Solve(context.Background(), pinned)
	if err != nil {
		t.Fatalf("solve pinned lemma: %v", err)
	}
	if result.Status != StatusUnsat || !result.RoundingProved {
		t.Fatalf("the pinned lemma's violation is %s proved=%v, want unsat proved — the exact claim is true where the evaluator only errors", result.Status, result.RoundingProved)
	}
}

// TestRoundingSoundKeepsACounterexample: `x + 1.0 > x` holds over exact reals
// but not over float64, so its violation's unsat must not be proved.
func TestRoundingSoundKeepsACounterexample(t *testing.T) {
	solver := requireSolver(t)
	q := violationQuery(t, constraintSource(`
		in x : Real;
		assert constraint { x + 1.0 > x }
	`), "test::C")
	result, err := solver.Solve(context.Background(), q)
	if err != nil {
		t.Fatalf("solve: %v", err)
	}
	if result.Status != StatusUnsat {
		t.Fatalf("violation is %s, want unsat over exact reals", result.Status)
	}
	if result.RoundingProved {
		t.Error("`x + 1.0 > x` was proved, but float64 has counterexamples — an unsound proof")
	}
}

// TestRoundingSoundDivergenceNotProved: associativity holds over exact reals
// and diverges in float64, so its violation's unsat must not be proved either.
func TestRoundingSoundDivergenceNotProved(t *testing.T) {
	solver := requireSolver(t)
	q := violationQuery(t, constraintSource(`
		in a : Real;
		in b : Real;
		in c : Real;
		assert constraint { (a + b) + c == a + (b + c) }
	`), "test::C")
	result, err := solver.Solve(context.Background(), q)
	if err != nil {
		t.Fatalf("solve: %v", err)
	}
	if result.Status != StatusUnsat {
		t.Fatalf("violation is %s, want unsat over exact reals", result.Status)
	}
	if result.RoundingProved {
		t.Error("float64 addition associativity was proved — an unsound proof")
	}
}

// TestRoundingSoundSharedSiteOnTheOpenPath: a site occurring twice in the first
// condition — once on the unconstrained path — is guarded by nothing: its
// evaluation condition is unconditional, and no term in the rewritten query
// carries a nil argument.
func TestRoundingSoundSharedSiteOnTheOpenPath(t *testing.T) {
	x := &Var{Name: "x", Sort: Real, Binary64: true}
	y := &Var{Name: "y", Sort: Real, Binary64: true}
	sum := Binary(OpAdd, Real, VarTerm(x), VarTerm(y))
	rw := &roundingRewrite{sites: map[string]*roundingSite{}}
	term := rw.rewrite(Or(
		Binary(OpGe, Bool, sum, RealTerm(big.NewRat(1, 1))),
		Binary(OpLt, Bool, sum, RealTerm(big.NewRat(1, 1))),
	), nil)
	if term.Op != OpOr || len(term.Args) != 2 {
		t.Fatalf("rewritten term is %s, want the disjunction", writeTerm(term))
	}
	if n := len(rw.order); n != 1 {
		t.Fatalf("the shared sum made %d sites, want 1", n)
	}
	if guard := rw.order[0].guard(); guard != nil {
		t.Errorf("the shared site's guard is %s, want unconditional", writeTerm(guard))
	}

	// With another site present the unconditional guard must still build: the
	// other site's axioms bound it and must contain no nil argument.
	second := Binary(OpMul, Real, VarTerm(x), VarTerm(y))
	q := &Query{Kind: "constraint", Element: "C", Vars: []*Var{x, y}, Assertions: []Assertion{
		{Term: Or(
			Binary(OpGe, Bool, sum, RealTerm(big.NewRat(1, 1))),
			And(Binary(OpLt, Bool, sum, RealTerm(big.NewRat(1, 1))), Binary(OpGt, Bool, second, RealTerm(new(big.Rat)))),
		), From: Provenance{Role: RoleRequired}},
	}}
	sound := q.RoundingSound()
	var checkNil func(term *Term, path string)
	checkNil = func(term *Term, path string) {
		if term == nil {
			t.Errorf("nil term at %s", path)
			return
		}
		for i, arg := range term.Args {
			checkNil(arg, path+"/"+string(rune('a'+i)))
		}
	}
	for i, a := range sound.Assertions {
		checkNil(a.Term, fmt.Sprintf("assertion %d", i))
	}
}

// TestRoundingSoundSharedTautologyProves: `x + y >= 1.0 or x + y < 1.0` holds
// over every assignment — the shared site makes it a tautology of the rounded
// value, so the holds question proves it.
func TestRoundingSoundSharedTautologyProves(t *testing.T) {
	solver := requireSolver(t)
	q := violationQuery(t, constraintSource(`
		in x : Real;
		in y : Real;
		assert constraint c { x + y >= 1.0 or x + y < 1.0 }
	`), "test::C")
	result, err := solver.Solve(context.Background(), q)
	if err != nil {
		t.Fatalf("solve: %v", err)
	}
	if result.Status != StatusUnsat || !result.RoundingProved {
		t.Fatalf("result is %s proved=%v, want unsat proved", result.Status, result.RoundingProved)
	}
}

// walkTerms visits a term and every term beneath it.
func walkTerms(t *Term, visit func(*Term)) {
	visit(t)
	for _, arg := range t.Args {
		walkTerms(arg, visit)
	}
}

// The exact comparison value of a bound Real is not a double to use as an
// arithmetic operand or rounding bound (including under unary negation).
func TestRoundingSoundBoundRealArithmetic(t *testing.T) {
	ctx, idx := fixture(t, "bound.sysml", `package test {
		private import ScalarValues::*;
		part def P {
			attribute x : Real = 0.50000000000000001;
			assert constraint comparison { x > 0.5 and -x < -0.5 }
			assert constraint addition { x + 0 != 0.5 }
			assert constraint negation { -x + 0 != -0.5 }
			assert constraint correct { x + 0 == 0.5 }
		}
	}`)
	pins := declaredPins(t, ctx, idx, "test::P")
	solver := requireSolver(t)
	for _, tc := range []struct {
		name   string
		proved bool
	}{
		{"comparison", true}, {"addition", false}, {"negation", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sym := symbolNamed(t, idx, "test::P::"+tc.name)
			q, err := ConstraintViolation(ctx, sym, sym.OwnerScope, pins)
			if err != nil {
				t.Fatal(err)
			}
			result, err := solver.Solve(context.Background(), q)
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != StatusUnsat || (result.RoundingProved || !q.Rounded()) != tc.proved {
				t.Fatalf("%s: status=%s rounding proved=%v rounded=%v; want exact unsat, proved=%v", tc.name, result.Status, result.RoundingProved, q.Rounded(), tc.proved)
			}
		})
	}
	// The rounded arithmetic equality itself is satisfiable in the sound
	// recheck while its original exact query is not.
	sym := symbolNamed(t, idx, "test::P::correct")
	q, err := ConstraintWith(ctx, sym, sym.OwnerScope, pins)
	if err != nil {
		t.Fatal(err)
	}
	result, err := solver.Solve(context.Background(), q.RoundingSound())
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusSat {
		t.Fatalf("rounded equality: %s", result.Status)
	}
}

// A statically mixed conditional can select an exact Rational. Its arithmetic
// must not be certified by a recheck which only models binary64 operations.
func TestRoundingSoundConditionalArithmetic(t *testing.T) {
	ctx, idx := fixture(t, "conditional.sysml", `package test {
		private import ScalarValues::*;
		part def P {
			attribute x : Real = 0.25000000000000001;
			attribute flag : Boolean;
			assert constraint bad {
				flag or ((if flag ? x else 0.49999999999999999) + 0 == 0.5) or (x * 2 > 0.5)
			}
			assert constraint good {
				(if flag ? x else 0.5) + x >= 0.5
			}
		}
	}`)
	pins, _ := Fixed(ctx, symbolNamed(t, idx, "test::P"), nil)
	query := func(name string) *Query {
		t.Helper()
		sym := symbolNamed(t, idx, "test::P::"+name)
		q, err := ConstraintViolation(ctx, sym, sym.OwnerScope, pins)
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	q := query("bad")
	source, _ := new(big.Rat).SetString("0.25000000000000001")
	if ok, why := q.Confirm(map[string]ModelValue{
		"test::P::x":    {Kind: SortReal, Number: source},
		"test::P::flag": {Kind: SortBool, Bool: false},
	}); !ok {
		t.Fatalf("evaluator did not confirm the counterexample: %s\n%s", why, Script(q))
	}
	solver := requireSolver(t)
	result, err := solver.Solve(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusUnsat || result.RoundingProved {
		t.Fatalf("conditional counterexample: status=%s rounding proved=%v; want exact unsat without proof", result.Status, result.RoundingProved)
	}
	// When the other operand is always a Real, the conditional's selected
	// value must be projected to binary64 and the original proof remains sound.
	result, err = solver.Solve(context.Background(), query("good"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusUnsat || !result.RoundingProved {
		t.Fatalf("guaranteed Real operand: status=%s rounding proved=%v; want proved unsat", result.Status, result.RoundingProved)
	}
}

// The refusal is about arithmetic kind, not conditionals generally. A mixed
// branch beneath a further operation is still checked, even if the outer
// operation itself is guaranteed binary64.
func TestRoundingSoundConditionalKindBoundary(t *testing.T) {
	x := &Var{Name: "x", Sort: Real, Binary64: true}
	flag := &Var{Name: "flag", Sort: Bool}
	exact := RealTerm(big.NewRat(1, 3))
	mixed := Ite(VarTerm(flag), VarTerm(x), exact)
	negated := Unary(OpNeg, Real, mixed)
	realChoice := Ite(VarTerm(flag), VarTerm(x), Unary(OpNeg, Real, VarTerm(x)))
	exactChoice := Ite(VarTerm(flag), exact, RealTerm(big.NewRat(1, 2)))
	for _, tc := range []struct {
		name    string
		term    *Term
		covered bool
	}{
		{"comparison", mixed, true},
		{"mixed left", Binary(OpAdd, Real, mixed, exact), false},
		{"mixed right", Binary(OpSub, Real, exact, mixed), false},
		{"mixed negation", Binary(OpMul, Real, negated, exact), false},
		{"mixed denominator", Binary(OpDiv, Real, exact, mixed), false},
		{"definite real", Binary(OpAdd, Real, mixed, VarTerm(x)), true},
		{"both real branches", Binary(OpAdd, Real, realChoice, exact), true},
		{"both exact branches", Binary(OpAdd, Real, exactChoice, exact), true},
		{"nested mixed arithmetic", Binary(OpAdd, Real, Binary(OpAdd, Real, mixed, exact), VarTerm(x)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := &Query{Vars: []*Var{x, flag}, Assertions: []Assertion{{Term: Binary(OpGe, Bool, tc.term, exact), From: Provenance{Role: RoleRequired}}}}
			if (q.RoundingSound() != nil) != tc.covered {
				t.Fatalf("rounding coverage differs from guaranteed kind: %v", tc.covered)
			}
		})
	}
}

// Literal conditionals do not have a path-dependent kind: neither the kind
// precheck nor the rounding rewrite may inspect the unselected branch.
func TestRoundingSoundLiteralConditional(t *testing.T) {
	solver := requireSolver(t)
	for _, tc := range []struct{ name, condition string }{
		{"true selects Real", `(if true ? x else 0.5) + 0 < x`},
		{"false selects Real", `(if false ? 0.5 else x) + 0 < x`},
		{"true selects exact", `(if true ? 0.49999999999999999 else x) + 0 != 0.49999999999999999`},
		{"false selects exact", `(if false ? x else 0.49999999999999999) + 0 != 0.49999999999999999`},
		{"nested literal guard", `(if (if false ? false else true) ? x else 0.5) + 0 < x`},
		{"unreachable mixed arithmetic", `(if true ? x else ((if flag ? x else 0.5) + 0)) + 0 < x`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := constraintQuery(t, constraintSource(`in x : Real; in flag : Boolean; assert constraint { `+tc.condition+` }`), "test::C")
			result, err := solver.Solve(context.Background(), q)
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != StatusUnsat || !result.RoundingProved {
				t.Fatalf("status=%s rounding proved=%v; want proved unsat\n%s", result.Status, result.RoundingProved, Script(q))
			}
		})
	}
}

// Independently compute the binary64 sum and compare it with the exact bound
// cap. Every pair is exactly equal before rounding, so exact SMT arithmetic
// alone returns unsat for all 81. Preserve the 44 valid proofs without
// certifying any of the 37 evaluator-confirmed satisfying assignments.
func TestRoundingSoundPinnedDecimalSums(t *testing.T) {
	var src strings.Builder
	src.WriteString(`package test { private import ScalarValues::*; part def P {`)
	values := map[string]ModelValue{}
	for i := 1; i <= 18; i++ {
		fmt.Fprintf(&src, "attribute d%d : Real = %d.%d;\n", i, i/10, i%10)
		values[fmt.Sprintf("test::P::d%d", i)] = ModelValue{Kind: SortReal, Number: big.NewRat(int64(i), 10)}
	}
	for i := 1; i <= 9; i++ {
		for j := 1; j <= 9; j++ {
			fmt.Fprintf(&src, "assert constraint sum%dp%d { d%d + d%d > d%d }\n", i, j, i, j, i+j)
		}
	}
	src.WriteString("}}")
	ctx, idx := fixture(t, "decimal-sums.sysml", src.String())
	pins := declaredPins(t, ctx, idx, "test::P")
	solver := requireSolver(t)
	positives, validProofs, falseProofs := 0, 0, 0
	for i := 1; i <= 9; i++ {
		for j := 1; j <= 9; j++ {
			name := fmt.Sprintf("sum%dp%d", i, j)
			x, _ := big.NewRat(int64(i), 10).Float64()
			y, _ := big.NewRat(int64(j), 10).Float64()
			want := new(big.Rat).SetFloat64(x+y).Cmp(big.NewRat(int64(i+j), 10)) > 0
			sym := symbolNamed(t, idx, "test::P::"+name)
			q, err := ConstraintWith(ctx, sym, sym.OwnerScope, pins)
			if err != nil {
				t.Fatal(err)
			}
			if ok, why := q.Confirm(values); ok != want {
				t.Errorf("%s: independent arithmetic wants %v; evaluator confirms %v: %s", name, want, ok, why)
			}
			result, err := solver.Solve(context.Background(), q)
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != StatusUnsat {
				t.Fatalf("%s: exact SMT status %s, want unsat", name, result.Status)
			}
			if want {
				positives++
				if result.RoundingProved {
					falseProofs++
				}
			} else if result.RoundingProved {
				validProofs++
			}
		}
	}
	if positives != 37 || validProofs != 44 || falseProofs != 0 {
		t.Fatalf("81 pairs: %d witnessed positives, %d valid proofs, %d false proofs; want 37, 44, 0", positives, validProofs, falseProofs)
	}
}

// A folded rounding site must agree with hardware binary64 arithmetic,
// including ties, underflow, and refusal to fold an undefined result.
func TestRoundingSoundRoundedLiteral(t *testing.T) {
	for _, tc := range []struct {
		name       string
		op         Op
		a, b, want float64
	}{
		{"addition", OpAdd, 0.1, 0.2, 0.30000000000000004},
		{"subtraction", OpSub, 1, math.Ldexp(1, -54), 1},
		{"multiplication", OpMul, 0.1, 0.1, 0.010000000000000002},
		{"division", OpDiv, 1, 10, 0.1},
		{"underflow", OpMul, math.SmallestNonzeroFloat64, 0.5, 0},
		{"overflow", OpMul, math.MaxFloat64, 2, math.Inf(1)},
		{"zero divisor", OpDiv, 1, 0, math.Inf(1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &roundingRewrite{}
			term := Binary(tc.op, Real, RealTerm(new(big.Rat).SetFloat64(tc.a)), RealTerm(new(big.Rat).SetFloat64(tc.b)))
			got := r.roundedLiteral(term)
			if math.IsInf(tc.want, 0) {
				if got != nil || len(r.literals) != 0 {
					t.Fatal("undefined or nonfinite result folded")
				}
				return
			}
			if want := new(big.Rat).SetFloat64(tc.want); got == nil || got.Real.Cmp(want) != 0 || len(r.literals) != 1 {
				t.Fatalf("folded result %v; want %s", got, want)
			}
		})
	}
}

// A finite Real divided by an exact number that converts to infinity is zero.
// Exercise literals, exact subexpressions, an exact variable, and mixed-kind
// conditionals. Unbounded exact operands must not masquerade as finite doubles.
func TestRoundingSoundInfiniteDivisor(t *testing.T) {
	ctx, idx := fixture(t, "infinite-divisor.sysml", `package test {
        private import ScalarValues::*;
        part def P {
            attribute x : Real = 1.0;
            attribute i : Integer;
            attribute flag : Boolean;
            assert constraint products { x * i != i * x }
            assert constraint skipped { i > 0 and x / i == 0.0 and (i > 0 or x * 2.0e308 > 0.0) }
            assert constraint positive { x / 2.0e308 == 0.0 }
            assert constraint negative { x / -2.0e308 == 0.0 }
            assert constraint expression { x / (1.0e308 + 1.0e308) == 0.0 }
            assert constraint variable { i > 0 and x / i == 0.0 }
            assert constraint conditional { not flag and x / (if flag ? x else 2.0e308) == 0.0 }
            assert constraint finite { x / 1.0e308 == 0.0 }
            assert constraint exactFirst { x + (2.0e308 / 2.0e308) < 1.0 }
        }
    }`)
	pins := declaredPins(t, ctx, idx, "test::P")
	solver := requireSolver(t)
	huge := new(big.Int).Exp(big.NewInt(10), big.NewInt(309), nil)
	values := map[string]ModelValue{
		"test::P::x":    {Kind: SortReal, Number: big.NewRat(1, 1)},
		"test::P::i":    {Kind: SortInt, Number: new(big.Rat).SetInt(huge)},
		"test::P::flag": {Kind: SortBool, Bool: false},
	}
	for _, tc := range []struct {
		name            string
		witness, proved bool
	}{
		{"positive", true, false}, {"negative", true, false}, {"expression", true, false}, {"variable", true, false}, {"conditional", true, false},
		{"products", false, true}, {"skipped", true, false},
		{"finite", false, true}, {"exactFirst", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sym := symbolNamed(t, idx, "test::P::"+tc.name)
			q, err := ConstraintWith(ctx, sym, sym.OwnerScope, pins)
			if err != nil {
				t.Fatal(err)
			}
			if ok, why := q.Confirm(values); ok != tc.witness {
				t.Fatalf("witness=%v; want %v: %s", ok, tc.witness, why)
			}
			result, err := solver.Solve(context.Background(), q)
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != StatusUnsat || result.RoundingProved != tc.proved {
				t.Fatalf("status=%s, proved=%v; want unsat, proved=%v", result.Status, result.RoundingProved, tc.proved)
			}
		})
	}
}

// Check the exact midpoint against Go's binary64 conversion on both sides
// of the tie and both signs, independently of the SMT encoding.
func TestRoundingSoundConversionOverflowBoundary(t *testing.T) {
	max := new(big.Rat).SetFloat64(math.MaxFloat64)
	next := new(big.Rat).SetInt(new(big.Int).Lsh(big.NewInt(1), 1024))
	midpoint := new(big.Rat).Quo(new(big.Rat).Add(max, next), big.NewRat(2, 1))
	for _, sign := range []int64{-1, 1} {
		for _, delta := range []int64{-1, 0, 1} {
			source := new(big.Rat).Mul(new(big.Rat).Add(midpoint, big.NewRat(delta, 1)), big.NewRat(sign, 1))
			f, _ := source.Float64()
			want := math.IsInf(f, 0)
			if want != (delta >= 0) {
				t.Fatalf("unexpected IEEE conversion at sign=%d delta=%d: %v", sign, delta, f)
			}
			term := RealTerm(source)
			got, err := replayTerm(conversionOverflow(term), nil)
			if err != nil || got.b != want {
				t.Fatalf("overflow predicate at sign=%d delta=%d: %v, %v; want %v", sign, delta, got.b, err, want)
			}
			r := &roundingRewrite{}
			converted := r.literal(term)
			if (converted.infinite != nil) != want {
				t.Fatalf("literal overflow disagrees at sign=%d delta=%d", sign, delta)
			}
		}
	}
}

// A Real pinned to an Integer stays exact in the runtime, so RoundingSound
// must not round its arithmetic and fabricate an unsatisfiability proof.
func TestRoundingSoundIntegerPinnedReal(t *testing.T) {
	ctx, idx := fixture(t, "integer-pinned-real.sysml", `package test {
		private import ScalarValues::*;
		part def P {
			attribute x : Real = 9007199254740993;
			attribute z : Real = 0.1;
			assert constraint c { x + 1 == 9007199254740994 and z + 0.2 != 0.3 }
		}
	}`)
	pins := declaredPins(t, ctx, idx, "test::P")
	sym := symbolNamed(t, idx, "test::P::c")
	q, err := ConstraintWith(ctx, sym, sym.OwnerScope, pins)
	if err != nil {
		t.Fatal(err)
	}
	result, err := requireSolver(t).Solve(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if result.RoundingProved {
		t.Fatalf("integer-pinned Real got false rounding proof: status=%s", result.Status)
	}
}
