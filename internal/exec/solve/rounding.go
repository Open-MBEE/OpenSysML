package solve

import (
	"fmt"
	"math"
	"math/big"
)

// RoundingSound returns a new query over the same variables and sorts plus one
// fresh Real variable per rounding site, whose models over-approximate every
// evaluation the runtime evaluator's binary64 arithmetic performs, as replay.go
// models it; Integer and Rational arithmetic is exact and needs none. An unsatisfiable rounding-sound query therefore proves the exact
// query's unsat holds under the evaluator's arithmetic too; the query itself is
// never replayed — only its verdict is used. It returns nil if an arithmetic
// operation's selected operands could make it either exact or binary64: this
// rewrite cannot certify both evaluation paths.
//
// A rounding site is a `+`, `-`, `*` or `/` a Real takes part in, or an exact
// operand of one, which the evaluator rounds once to binary64; an exact literal
// operand is replaced by the exact rational of its nearest float64. Negation is
// exact and is not a site. Identical rewritten subterms share one site.
//
// Each site variable r is bounded by the doubles the exact value v lies
// between: for every double z the axioms state `(v <= z) => r <= z` and
// `(v >= z) => r >= z`, where z is every free Real variable, each rounded Real pin,
// the value 0 and every rewritten real literal (all always doubles), and every other site r'
// whose guard is the condition under which the evaluator computes it. No guard
// bounds a site by itself.
//
// Soundness: assign each evaluated site its actual float64 result and each
// unevaluated site its exact value v. Round-to-nearest is monotone and fixes
// doubles, so the float64 result lies between the same doubles v does, and z is
// a double whenever its guard holds at that point of the evaluation. Every
// assignment the evaluator can produce is then a model, so an unsat verdict
// refutes float64 arithmetic as surely as exact arithmetic. Relative-error
// bounds are deliberately omitted: fewer axioms is still sound, since
// over-approximating evaluation is the sound direction.
//
// Every arithmetic result in an evaluator verdict is finite, but an exact
// operand may convert to infinity. Such a conversion is not a double bound;
// finite Real division by an infinite divisor returns zero. All other
// operations with an infinite operand produce no finite result. Underflow
// to 0 is covered because 0 is a bound.
func (q *Query) RoundingSound() *Query {
	assertions := make([]Assertion, len(q.Assertions))
	for i, a := range q.Assertions {
		a.Term = pruneLiteralConditionals(a.Term)
		if !knownRoundingKind(a.Term) {
			return nil
		}
		assertions[i] = a
	}
	rw := &roundingRewrite{sites: map[string]*roundingSite{}, pins: map[*Var]*Term{}}
	// A pin can retain a fraction that binary64 does not hold. The pin and
	// comparisons still denote that fraction; only arithmetic uses its double.
	for _, a := range assertions {
		if a.From.Role != RolePinned || a.Term.Op != OpEq {
			continue
		}
		v, value := a.Term.Args[0], a.Term.Args[1]
		if v.Op != OpVar || !v.Var.Binary64 || value.Op != OpReal {
			continue
		}
		rw.pins[v.Var] = value
	}
	var earlier *Term
	for i, a := range assertions {
		e := earlier
		if !conditionRole(a.From.Role) {
			e = BoolTerm(false)
		}
		term := rw.rewrite(a.Term, e)
		assertions[i].Term = term
		if conditionRole(a.From.Role) {
			earlier = and(earlier, term)
		}
	}

	for _, guard := range rw.finite {
		assertions = append(assertions, Assertion{
			Term: guard,
			From: Provenance{Kind: q.Kind, Element: q.Element, Condition: "rounding", Role: RoleDefined},
		})
	}
	doubles := rw.doubles(q)
	for _, site := range rw.order {
		axioms := site.axioms(doubles, q)
		assertions = append(assertions, axioms...)
	}

	vars := make([]*Var, 0, len(q.Vars)+len(rw.order))
	vars = append(vars, q.Vars...)
	for _, site := range rw.order {
		vars = append(vars, site.variable)
	}
	sortVars(vars)

	sorts := append([]Sort(nil), q.Sorts...)
	sortSorts(sorts)
	return &Query{
		Kind:            q.Kind,
		Element:         q.Element,
		Negated:         q.Negated,
		Violation:       q.Violation,
		Sorts:           sorts,
		Vars:            vars,
		Assertions:      assertions,
		Nonlinear:       q.Nonlinear,
		IntegerDivision: q.IntegerDivision,
		Pinned:          q.Pinned,
		Unread:          q.Unread,
	}
}

// pruneLiteralConditionals removes only branches that the evaluator cannot
// select. Kind classification and rounding rewriting must read the same term:
// a dead Real branch must not make exact arithmetic round, nor a dead exact
// branch make binary64 arithmetic appear to have a path-dependent kind.
func pruneLiteralConditionals(t *Term) *Term {
	if t.Op == OpIte {
		cond := pruneLiteralConditionals(t.Args[0])
		if cond.Op == OpBool {
			if cond.Bool {
				return pruneLiteralConditionals(t.Args[1])
			}
			return pruneLiteralConditionals(t.Args[2])
		}
		return Ite(cond, pruneLiteralConditionals(t.Args[1]), pruneLiteralConditionals(t.Args[2]))
	}
	if len(t.Args) == 0 {
		return t
	}
	out := *t
	out.Args = make([]*Term, len(t.Args))
	for i, arg := range t.Args {
		out.Args[i] = pruneLiteralConditionals(arg)
	}
	return &out
}

// knownRoundingKind checks that every arithmetic operation has a fixed numeric
// kind. A conditional itself may select a value of either kind; that is safe
// for comparisons, or when another operand guarantees binary64 arithmetic.
func knownRoundingKind(t *Term) bool {
	switch t.Op {
	case OpAdd, OpSub, OpMul, OpDiv:
		if t.Sort.Kind == SortReal && t.Binary64() && !alwaysBinary64(t) {
			return false
		}
	}
	for _, arg := range t.Args {
		if !knownRoundingKind(arg) {
			return false
		}
	}
	return true
}

// alwaysBinary64 is the universal counterpart to Binary64 (which reports
// possible participation). Both branches of a conditional must be binary64;
// one guaranteed binary64 operand suffices for an arithmetic operation.
func alwaysBinary64(t *Term) bool {
	switch t.Op {
	case OpVar:
		return t.Var.Binary64
	case OpNeg:
		return alwaysBinary64(t.Args[0])
	case OpIte:
		return alwaysBinary64(t.Args[1]) && alwaysBinary64(t.Args[2])
	case OpAdd, OpSub, OpMul, OpDiv:
		return alwaysBinary64(t.Args[0]) || alwaysBinary64(t.Args[1])
	}
	return false
}

// conditionRole reports whether the role is a condition the evaluator checks in
// order — required, assumed, denied or violated — as opposed to an assertion
// standing beside them: a domain, a pin, a definedness guard or an exclusion.
func conditionRole(role Role) bool {
	switch role {
	case RoleRequired, RoleAssumed, RoleDenied, RoleViolated:
		return true
	}
	return false
}

// roundingSite is one place the evaluator's arithmetic may round: the fresh
// variable approximating its result, the exact value the operation computes
// over the rewritten operands, and the conditions under which it is evaluated.
type roundingSite struct {
	// key is the rewritten term's S-expression, so identical subterms share one
	// site and one variable.
	key string

	// variable is the Real-sorted variable standing for the rounded result.
	variable *Var

	// value is the exact value the site computes over the rewritten operands.
	value *Term

	// evals are the conditions under which the evaluator reaches this site, one
	// term per occurrence; their disjunction is the site's evaluation guard.
	evals []*Term
}

// axioms bounds the site between the doubles its exact value lies between, for
// every double in Z but the site itself: `(G(z) ∧ v <= z) => r <= z` and
// `(G(z) ∧ v >= z) => r >= z`, where a site double is guarded by its own
// evaluation condition and an unconditional double needs none.
func (s *roundingSite) axioms(doubles []roundingDouble, q *Query) []Assertion {
	r := VarTerm(s.variable)
	var out []Assertion
	for _, z := range doubles {
		if z.site == s {
			continue
		}
		for _, bound := range []struct{ op, arg Op }{{OpLe, OpLe}, {OpGe, OpGe}} {
			condition := Binary(bound.op, Bool, s.value, z.term)
			conclusion := Binary(bound.arg, Bool, r, z.term)
			term := Binary(OpImplies, Bool, and(z.guard, condition), conclusion)
			out = append(out, Assertion{
				Term: term,
				From: Provenance{Kind: q.Kind, Element: q.Element, Condition: "rounding", Role: RoleDefined},
			})
		}
	}
	return out
}

// roundingDouble is a value that is always a float64 in the evaluator: a Real
// variable, the value 0, a rewritten literal, or another site — which is one
// only under its own evaluation guard.
type roundingDouble struct {
	term  *Term
	guard *Term // nil for an unconditional double
	site  *roundingSite
}

// doubles is the set Z the site's bounds are taken over: every free Real variable,
// each rounded Real pin, the value 0, every rewritten real literal, and every site
// guarded by its evaluation condition, each once.
func (r *roundingRewrite) doubles(q *Query) []roundingDouble {
	var out []roundingDouble
	seen := map[string]bool{}
	add := func(term *Term, guard *Term, site *roundingSite) {
		key := writeTerm(term)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, roundingDouble{term: term, guard: guard, site: site})
	}
	add(RealTerm(new(big.Rat)), nil, nil)
	for _, v := range q.Vars {
		if v.Binary64 {
			if pin, ok := r.pins[v]; ok {
				f, _ := pin.Real.Float64()
				if !math.IsInf(f, 0) {
					add(RealTerm(new(big.Rat).SetFloat64(f)), nil, nil)
				}
			} else {
				add(VarTerm(v), nil, nil)
			}
		}
	}
	for _, lit := range r.literals {
		add(lit, nil, nil)
	}
	for _, site := range r.order {
		add(VarTerm(site.variable), site.guard(), site)
	}
	return out
}

// guard is the site's evaluation condition: nil — unconditional — when any
// occurrence lies on the unconstrained path of the first condition, else the
// disjunction of its occurrences' conditions.
func (s *roundingSite) guard() *Term {
	var evals []*Term
	for _, e := range s.evals {
		if e == nil {
			return nil
		}
		evals = append(evals, e)
	}
	return Or(evals...)
}

// roundingRewrite rewrites a query's terms into the rounding-sound form,
// collecting the sites and literals met.
type roundingRewrite struct {
	sites    map[string]*roundingSite
	pins     map[*Var]*Term
	order    []*roundingSite
	literals []*Term
	finite   []*Term
}

// rewrite returns the term's rounding-sound form under evaluation condition e:
// sites replaced by their variables, exact literals binary64 arithmetic meets by
// their float64 values. A nil e
// is the unconstrained path of the first condition, and BoolTerm(false) the
// path of an assertion the evaluator does not check in order.
func (r *roundingRewrite) rewrite(t, e *Term) *Term {
	switch t.Op {
	case OpReal:
		// A literal binary64 holds exactly is a double the sites are bounded by.
		if _, exact := t.Real.Float64(); exact {
			r.literals = append(r.literals, t)
		}
		return t
	case OpNeg:
		return Unary(OpNeg, t.Sort, r.rewrite(t.Args[0], e))
	case OpAnd, OpOr:
		args := make([]*Term, len(t.Args))
		prefix := e
		for i, arg := range t.Args {
			args[i] = r.rewrite(arg, prefix)
			if t.Op == OpAnd {
				prefix = and(prefix, args[i])
			} else {
				prefix = and(prefix, Not(args[i]))
			}
		}
		if t.Op == OpAnd {
			return And(args...)
		}
		return Or(args...)
	case OpImplies:
		left := r.rewrite(t.Args[0], e)
		right := r.rewrite(t.Args[1], and(e, left))
		return Binary(OpImplies, t.Sort, left, right)
	case OpIte:
		cond := r.rewrite(t.Args[0], e)
		then := r.rewrite(t.Args[1], and(e, cond))
		otherwise := r.rewrite(t.Args[2], and(e, Not(cond)))
		return Ite(cond, then, otherwise)
	}
	if (t.Op == OpAdd || t.Op == OpSub || t.Op == OpMul || t.Op == OpDiv) && t.Sort.Kind == SortReal && t.Binary64() {
		left, right := r.double(t.Args[0], e), r.double(t.Args[1], e)
		r.requireFinite(left, e)
		if t.Op != OpDiv {
			r.requireFinite(right, e)
		}
		term := Binary(t.Op, Real, left.value, right.value)
		if t.Op == OpDiv && right.infinite != nil {
			// No other operation with an infinite operand yields a finite
			// result. Division by either sign of infinity yields zero if
			// the numerator is finite; a nonfinite numerator gives no verdict.
			zero := RealTerm(new(big.Rat))
			if right.infinite.Op == OpBool && right.infinite.Bool {
				return zero
			}
			return Ite(right.infinite, zero, r.site(term, and(e, Not(right.infinite))))
		}
		return r.site(term, e)
	}
	return r.rebuild(t, e)
}

// roundingOperand keeps the converted value distinct from the predicate that
// its conversion overflowed. A nil infinite predicate denotes a finite value.
// On an overflowing path value is only an SMT placeholder, never a double.
type roundingOperand struct {
	value, infinite *Term
}

// Only a divisor can convert to infinity and still yield a finite result.
// A skipped operation places no restriction on its operands.
func (r *roundingRewrite) requireFinite(arg roundingOperand, e *Term) {
	if arg.infinite != nil {
		r.finite = append(r.finite, Not(and(e, arg.infinite)))
	}
}

// double is an operand of binary64 arithmetic as the evaluator holds it: a
// binary64 value as it is, an exact literal as its nearest float64, and any
// other exact value rounded once at a site of its own.
func (r *roundingRewrite) double(t, e *Term) roundingOperand {
	if t.Binary64() {
		switch t.Op {
		case OpVar:
			if pin, ok := r.pins[t.Var]; ok {
				return r.literal(pin)
			}
		case OpNeg:
			arg := r.double(t.Args[0], e)
			arg.value = Unary(OpNeg, t.Sort, arg.value)
			return arg
		case OpIte:
			cond := r.rewrite(t.Args[0], e)
			left := r.double(t.Args[1], and(e, cond))
			right := r.double(t.Args[2], and(e, Not(cond)))
			value := Ite(cond, left.value, right.value)
			if left.infinite == nil && right.infinite == nil {
				return roundingOperand{value: value}
			}
			if left.infinite == nil {
				left.infinite = BoolTerm(false)
			}
			if right.infinite == nil {
				right.infinite = BoolTerm(false)
			}
			return roundingOperand{value: value, infinite: Ite(cond, left.infinite, right.infinite)}
		}
		return roundingOperand{value: r.rewrite(t, e)}
	}
	switch {
	case t.Op == OpReal:
		return r.literal(t)
	case t.Op == OpToReal && t.Args[0].Op == OpInt:
		return r.literal(RealTerm(new(big.Rat).SetInt(t.Args[0].IntBig())))
	}
	value := r.rewrite(t, e)
	infinite := conversionOverflow(value)
	// A conversion to infinity is not a finite double and may not bound
	// other sites, even if the operation using it does yield a finite result.
	rounded := r.site(value, and(e, Not(infinite)))
	if rounded.Op == OpReal {
		return roundingOperand{value: rounded}
	}
	return roundingOperand{value: rounded, infinite: infinite}
}

// conversionOverflow is the round-to-nearest-even overflow boundary. The
// midpoint between MaxFloat64 and 2^1024 is 2^1024 - 2^970; the tie rounds
// toward infinity. Use the exact source, not its rounding-site approximation.
func conversionOverflow(value *Term) *Term {
	threshold := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 1024), new(big.Int).Lsh(big.NewInt(1), 970))
	bound := new(big.Rat).SetInt(threshold)
	value = ToReal(value)
	return Or(Binary(OpGe, Bool, value, RealTerm(bound)), Binary(OpLe, Bool, value, RealTerm(new(big.Rat).Neg(bound))))
}

// literal rounds an exact literal to binary64. Conversion overflow stays
// explicit and the placeholder is not added to the unconditional doubles.
func (r *roundingRewrite) literal(t *Term) roundingOperand {
	f, _ := t.Real.Float64()
	if math.IsInf(f, 0) {
		return roundingOperand{value: t, infinite: BoolTerm(true)}
	}
	lit := RealTerm(new(big.Rat).SetFloat64(f))
	r.literals = append(r.literals, lit)
	return roundingOperand{value: lit}
}

// args rewrites a term's operands under the same evaluation condition.
func (r *roundingRewrite) args(t, e *Term) []*Term {
	args := make([]*Term, len(t.Args))
	for i, arg := range t.Args {
		args[i] = r.rewrite(arg, e)
	}
	return args
}

// roundedLiteral computes a rounding site with two known rational operands
// exactly, then rounds its result once. A zero divisor or nonfinite result
// is not folded: the ordinary site's soundness boundary excludes evaluations
// that do not produce a finite verdict.
func (r *roundingRewrite) roundedLiteral(t *Term) *Term {
	if len(t.Args) != 2 || t.Args[0].Op != OpReal || t.Args[1].Op != OpReal {
		return nil
	}
	a, b := t.Args[0].Real, t.Args[1].Real
	v := new(big.Rat)
	switch t.Op {
	case OpAdd:
		v.Add(a, b)
	case OpSub:
		v.Sub(a, b)
	case OpMul:
		v.Mul(a, b)
	case OpDiv:
		if b.Sign() == 0 {
			return nil
		}
		v.Quo(a, b)
	default:
		return nil
	}
	f, _ := v.Float64()
	if math.IsInf(f, 0) {
		return nil
	}
	lit := RealTerm(new(big.Rat).SetFloat64(f))
	r.literals = append(r.literals, lit)
	return lit
}

// site returns the literal or variable standing for the rewritten term's
// rounded result, recording the exact value and evaluation condition when the
// result is not already known; an already-seen subterm shares its site.
func (r *roundingRewrite) site(term, e *Term) *Term {
	if lit := r.roundedLiteral(term); lit != nil {
		return lit
	}
	key := writeTerm(term)
	s, ok := r.sites[key]
	if !ok {
		s = &roundingSite{
			key:      key,
			variable: &Var{Name: fmt.Sprintf("rounded!%d", len(r.order)), Sort: Real},
			value:    term,
		}
		r.sites[key] = s
		r.order = append(r.order, s)
	}
	s.evals = append(s.evals, e)
	return VarTerm(s.variable)
}

// rebuild copies a term that is no site and rewrites nothing else, its operands
// rewritten under the same evaluation condition.
func (r *roundingRewrite) rebuild(t, e *Term) *Term {
	if len(t.Args) == 0 {
		return t
	}
	out := *t
	out.Args = r.args(t, e)
	return &out
}

// and is the conjunction of e with term, where a nil e is no constraint and a
// nil term keeps e.
func and(e, term *Term) *Term {
	if e == nil {
		return term
	}
	if term == nil {
		return e
	}
	return And(e, term)
}
