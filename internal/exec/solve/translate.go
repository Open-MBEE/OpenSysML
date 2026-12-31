package solve

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Subject is the element a query is about: what a verdict on it would name, and
// whether it asserts that its conditions do not hold.
type Subject struct {
	// Kind is the kind of element: "constraint", "requirement" or
	// "satisfaction".
	Kind string

	// Name is the element as a verdict about it would name it.
	Name string

	// Symbol is the element's declaration, used for provenance.
	Symbol *symbols.Symbol

	// Negated is set for `assert not …`, which denies the conjunction of the
	// required conditions rather than asserting each one.
	Negated bool

	// Violation is set for a query whose models are the assignments violating
	// the element's claim rather than meeting it: unsatisfiable proves the claim
	// holds for every assignment of the free features.
	Violation bool
}

// subject is the element's subject as the conditions sym states: kind, name,
// symbol and negation, with the violation mode the caller set.
func subjectOf(sym *symbols.Symbol, kind string, violation bool) Subject {
	return Subject{
		Kind:      kind,
		Name:      source.NameText(sym.Name),
		Symbol:    sym,
		Negated:   runtime.NegatedDecl(sym),
		Violation: violation,
	}
}

// Constraint translates the conditions sym states as a constraint, inherited ones
// included, in the order the evaluator checks them. scope stands in for sym's
// own scope when sym declares none.
func Constraint(ctx *runtime.Context, sym *symbols.Symbol, scope *symbols.Scope) (*Query, error) {
	return ConstraintWith(ctx, sym, scope, nil)
}

// ConstraintWith translates a constraint with values already fixed, so the solver
// synthesises only what the model leaves free. With no pins it is Constraint.
func ConstraintWith(ctx *runtime.Context, sym *symbols.Symbol, scope *symbols.Scope, pins []Pin) (*Query, error) {
	if err := runtime.RequireConstraint(sym); err != nil {
		return nil, err
	}
	return TranslateWith(ctx, subjectOf(sym, "constraint", false), ctx.ConditionsOf(sym, scope), pins)
}

// ConstraintViolation translates sym's conditions as a violation query: its
// models are the assignments violating the constraint's claim, so an
// unsatisfiable one proves the claim holds for every assignment of the free
// features.
func ConstraintViolation(ctx *runtime.Context, sym *symbols.Symbol, scope *symbols.Scope, pins []Pin) (*Query, error) {
	if err := runtime.RequireConstraint(sym); err != nil {
		return nil, err
	}
	return TranslateWith(ctx, subjectOf(sym, "constraint", true), ctx.ConditionsOf(sym, scope), pins)
}

// Requirement translates the conditions sym states as a requirement, its
// assumptions included as assumed rather than required.
func Requirement(ctx *runtime.Context, sym *symbols.Symbol, scope *symbols.Scope) (*Query, error) {
	return RequirementWith(ctx, sym, scope, nil)
}

// RequirementWith translates a requirement with values already fixed. With no
// pins it is Requirement.
func RequirementWith(ctx *runtime.Context, sym *symbols.Symbol, scope *symbols.Scope, pins []Pin) (*Query, error) {
	if err := runtime.RequireRequirement(sym); err != nil {
		return nil, err
	}
	return TranslateWith(ctx, subjectOf(sym, "requirement", false), ctx.ConditionsOf(sym, scope), pins)
}

// RequirementViolation translates sym's conditions as a violation query: its
// models are the assignments violating the requirement's claim, its assumptions
// kept as hypotheses of it, so an unsatisfiable one proves the claim holds for
// every assignment of the free features.
func RequirementViolation(ctx *runtime.Context, sym *symbols.Symbol, scope *symbols.Scope, pins []Pin) (*Query, error) {
	if err := runtime.RequireRequirement(sym); err != nil {
		return nil, err
	}
	return TranslateWith(ctx, subjectOf(sym, "requirement", true), ctx.ConditionsOf(sym, scope), pins)
}

// Satisfaction translates the conditions an `assert satisfy` checks: those of the
// requirement it names, read through that requirement's own parameters, since the
// query asks what they permit rather than what the subject holds.
func Satisfaction(ctx *runtime.Context, assertion *runtime.SatisfyAssertion) (*Query, error) {
	return SatisfactionWith(ctx, assertion, nil)
}

// SatisfactionWith translates an `assert satisfy` with values already fixed. With
// no pins it is Satisfaction.
func SatisfactionWith(ctx *runtime.Context, assertion *runtime.SatisfyAssertion, pins []Pin) (*Query, error) {
	if assertion == nil || assertion.Symbol == nil {
		return nil, fmt.Errorf("satisfaction: %w", runtime.ErrNoRequirement)
	}
	subject := Subject{
		Kind:    "satisfaction",
		Name:    assertion.Text(),
		Symbol:  assertion.Symbol,
		Negated: assertion.Negated,
	}
	conds, err := satisfiedConditions(ctx, assertion)
	if err != nil {
		return nil, err
	}
	return TranslateWith(ctx, subject, conds, pins)
}

// satisfiedConditions are the conditions a satisfaction asserts, refused as the
// evaluator refuses them: a reference naming no requirement, or an assertion that
// neither names nor declares one and states nothing, has no requirement to satisfy.
func satisfiedConditions(ctx *runtime.Context, assertion *runtime.SatisfyAssertion) ([]runtime.Condition, error) {
	if assertion.Requirement == nil && assertion.RequirementRef != "" {
		return nil, fmt.Errorf("%s: %w: %s", assertion.Text(), runtime.ErrNoRequirement, assertion.RequirementRef)
	}
	conds := ctx.ConditionsOf(assertion.Symbol, assertion.Symbol.OwnerScope)
	if len(conds) == 0 && assertion.Requirement == nil && assertion.AssertedRequirement() == nil {
		return nil, fmt.Errorf("%s: %w", assertion.Text(), runtime.ErrNoRequirement)
	}
	return conds, nil
}

// SatisfactionViolation translates an `assert satisfy` as a violation query:
// its models are the assignments violating the requirement's claim, so an
// unsatisfiable one proves satisfaction for every assignment of the free
// features.
func SatisfactionViolation(ctx *runtime.Context, assertion *runtime.SatisfyAssertion, pins []Pin) (*Query, error) {
	if assertion == nil || assertion.Symbol == nil {
		return nil, fmt.Errorf("satisfaction: %w", runtime.ErrNoRequirement)
	}
	subject := Subject{
		Kind:      "satisfaction",
		Name:      assertion.Text(),
		Symbol:    assertion.Symbol,
		Negated:   assertion.Negated,
		Violation: true,
	}
	conds, err := satisfiedConditions(ctx, assertion)
	if err != nil {
		return nil, err
	}
	return TranslateWith(ctx, subject, conds, pins)
}

// Asserted translates every assertion a part or definition states about its
// objects — asserted constraints, carried requirements and satisfactions, owned
// and inherited — as one conjunction: the collection validating one of its
// objects checks, so what the solver permits is what validation would accept.
func Asserted(ctx *runtime.Context, sym *symbols.Symbol, scope *symbols.Scope) (*Query, error) {
	return AssertedWith(ctx, sym, scope, nil)
}

// AssertedWith translates what a part or definition asserts with values already
// fixed. With no pins it is Asserted.
func AssertedWith(ctx *runtime.Context, sym *symbols.Symbol, scope *symbols.Scope, pins []Pin) (*Query, error) {
	return AssertedOn(ctx, sym, scope, pins, nil)
}

// AssertedOn is AssertedWith about one object of sym, whose held values the
// features read through its nested objects are fixed to.
func AssertedOn(ctx *runtime.Context, sym *symbols.Symbol, scope *symbols.Scope, pins []Pin, self *runtime.Instance) (*Query, error) {
	if err := runtime.RequireObject(sym); err != nil {
		return nil, err
	}
	if ctx == nil {
		return nil, fmt.Errorf("solve: no runtime context")
	}
	assertions := ctx.AssertionsOf(sym, scope)
	var conds []runtime.Condition
	var bound []map[*symbols.Symbol][]*symbols.Symbol
	var frames []frame
	for _, a := range assertions {
		group, negated, subjects, err := assertedConditions(ctx, a)
		if err != nil {
			return nil, err
		}
		if cond, states := assertedCondition(group, negated, a.Kind != runtime.AssertionConstraint); states {
			conds = append(conds, cond)
			bound = append(bound, subjects)
			frames = append(frames, frame{requirement: a.Kind != runtime.AssertionConstraint})
		}
	}
	subject := Subject{Kind: sym.Notation(), Name: source.NameText(sym.Name), Symbol: sym}
	// What the objects its parts hold assert is part of what validating an
	// object of sym checks, so the query states it too, each condition read
	// from the object stating it.
	groups, refused, err := heldGroups(ctx, sym, effectiveFeatures(ctx, sym))
	if err != nil {
		return nil, err
	}
	if len(assertions) == 0 && len(groups) == 0 && len(refused) == 0 {
		return nil, fmt.Errorf("%s %s: %w", subject.Kind, subject.Name, ErrNothingAsserted)
	}
	translate := func(pins []Pin) (*Query, error) {
		t := newTranslator(ctx, subject)
		t.bound, t.frames = bound, frames
		if err := t.translate(conds); err != nil {
			return nil, err
		}
		uncovered := append([]Refused(nil), refused...)
		var walked []AssumedOne
		for _, group := range groups {
			reason, err := t.refusalOf(group)
			if err != nil {
				return nil, err
			}
			if reason != "" {
				uncovered = append(uncovered, Refused{Feature: group.feature, Path: pathName(group.path), Reason: reason})
				continue
			}
			t.bound, t.frames = group.bound, group.frames
			if err := t.translate(group.conds); err != nil {
				return nil, err
			}
			walked = mergeAssumed(walked, group.assumed, true)
		}
		if err := t.fix(pins); err != nil {
			return nil, err
		}
		q := t.query()
		q.Uncovered = uncovered
		q.AssumedOne = mergeAssumed(walked, t.assumedOne, false)
		return q, nil
	}
	q, err := translate(pins)
	if err != nil {
		return nil, err
	}
	// A feature read through one object of sym (`lander.verticalSpeed`) holds the
	// value that object's declaration states, as the evaluator reads it; one whose
	// read fails is guarded or refused as a direct read is, never left to the solver.
	nested, unfixed := nestedDeclared(ctx, q, self)
	if len(nested) > 0 {
		if q, err = translate(append(pins, nested...)); err != nil {
			return nil, err
		}
	}
	if err := UnfixedRead(ctx, q, unfixed); err != nil {
		return nil, err
	}
	return q, nil
}

// assertedCondition is one assertion as a conjunct of the query, false for one
// requiring nothing. A requirement's required conditions apply only where its
// assumptions hold (SysML v2 §7.21.2), so an assertion stating both is the
// implication A ⇒ R, written ¬(A ∧ ¬R); `assert not` denies it as a whole. A
// requirement requiring nothing claims true, so its denial is the denial of the
// empty conjunction; a constraint requiring nothing has no claim to deny.
func assertedCondition(group []runtime.Condition, negated, requirement bool) (runtime.Condition, bool) {
	var assumed, required []runtime.Condition
	for _, cond := range group {
		if cond.Required {
			required = append(required, cond)
		} else {
			assumed = append(assumed, cond)
		}
	}
	if len(required) == 0 {
		if negated && requirement {
			return runtime.Condition{Group: []runtime.Condition{}, Negated: true, Required: true}, true
		}
		return runtime.Condition{}, false
	}
	if len(assumed) == 0 {
		return runtime.Condition{Group: required, Negated: negated, Required: true}, true
	}
	denied := runtime.Condition{Group: required, Negated: true, Required: true}
	return runtime.Condition{Group: append(assumed, denied), Negated: !negated, Required: true}, true
}

// unboundConstraintResult is why an asserted constraint's result binds no value (no
// condition, or only assumptions a denial has nothing to deny); empty when it binds.
func unboundConstraintResult(conds []runtime.Condition, negated bool) string {
	if len(conds) == 0 {
		return "the constraint declares no condition"
	}
	if negated && !requiresAny(conds) {
		return "the constraint declares no required condition to deny"
	}
	return ""
}

// assertedConditions are the conditions one assertion states, read as the
// evaluator reads them. A satisfaction's are its requirement's, each subject the
// requirement declares reading the feature `by` names (SysML v2 §7.21).
func assertedConditions(ctx *runtime.Context, a runtime.Asserted) ([]runtime.Condition, bool, map[*symbols.Symbol][]*symbols.Symbol, error) {
	if a.Kind != runtime.AssertionSatisfaction {
		conds, negated := ctx.ConditionsOf(a.Symbol, a.Scope), runtime.NegatedDecl(a.Symbol)
		if cause := unboundConstraintResult(conds, negated); a.Kind == runtime.AssertionConstraint && cause != "" {
			subject := Subject{Kind: "constraint", Name: source.NameText(a.Symbol.Name), Symbol: a.Symbol, Negated: negated}
			return nil, false, nil, subject.noResultValue(cause)
		}
		return conds, negated, nil, nil
	}
	sa, err := ctx.SatisfyAssertionOf(a.Symbol)
	if err != nil {
		return nil, false, nil, err
	}
	conds, err := satisfiedConditions(ctx, sa)
	if err != nil {
		return nil, false, nil, err
	}
	if len(conds) == 0 {
		return nil, sa.Negated, nil, nil
	}
	by, err := satisfiedBy(ctx, sa)
	if err != nil {
		return nil, false, nil, err
	}
	target := sa.Requirement
	if target == nil {
		target = sa.Symbol
	}
	subjects := map[*symbols.Symbol][]*symbols.Symbol{}
	for _, member := range ctx.SubjectMembersOf(target) {
		subjects[member] = by
	}
	return conds, sa.Negated, subjects, nil
}

// satisfiedBy is the feature chain `by` names, root first, which the requirement's
// subject stands for in the query; empty when there is no `by`, the subject then
// being the stating element's own object.
func satisfiedBy(ctx *runtime.Context, sa *runtime.SatisfyAssertion) ([]*symbols.Symbol, error) {
	if sa.SubjectRef == "" {
		return []*symbols.Symbol{}, nil
	}
	unread := fmt.Errorf("satisfaction %s: `by %s` names nothing the query can read", sa.Text(), sa.SubjectRef)
	if sa.Subject == nil {
		return nil, unread
	}
	if sa.SubjectRoot == nil {
		return []*symbols.Symbol{sa.Subject}, nil
	}
	chain := []*symbols.Symbol{sa.SubjectRoot}
	sym := sa.SubjectRoot
	model := ctx.Semantics()
	for _, name := range sa.SubjectPath {
		next, ok := model.LookupMember(sym, name)
		if !ok {
			next, ok = model.VariantOf(sym, name)
		}
		if !ok {
			return nil, unread
		}
		sym = next
		chain = append(chain, sym)
	}
	return chain, nil
}

// nestedDeclared fixes each variable reading a feature through one object of the
// element to the value self's nested object holds, else the one that object's
// declaration states, when there is one; a read that fails is an Unfixed naming
// the variable.
func nestedDeclared(ctx *runtime.Context, q *Query, self *runtime.Instance) ([]Pin, []Unfixed) {
	pinned := make(map[string]bool, len(q.Pinned))
	for _, p := range q.Pinned {
		pinned[p.Var.Name] = true
	}
	var out []Pin
	var unfixed []Unfixed
	for _, v := range q.Vars {
		if len(v.Steps) < 2 || v.Steps[len(v.Steps)-1] != v.Symbol || pinned[v.Name] {
			continue
		}
		holding := v.Steps[:len(v.Steps)-1]
		found, notRead := Fixed(ctx, holding[len(holding)-1], nestedObjectAt(ctx, self, holding))
		for _, p := range found {
			if p.Feature != v.Symbol && p.Name != v.Symbol.Name {
				continue
			}
			// A derived value is read through the object as the value it derives,
			// its equation being over that object's features, not the subject's.
			if p.Derived != nil && p.Value.Kind == runtime.ValInvalid {
				if p.Derived.Err != nil {
					unfixed = append(unfixed, Unfixed{Feature: v.Symbol, Name: v.Name, Var: v.Name, Reason: p.Derived.Err.Error(), Err: p.Derived.Err})
				}
				break
			}
			out = append(out, Pin{Feature: v.Symbol, Name: v.Name, Var: v.Name, Value: p.Value, Source: p.Source, Object: p.Object})
			break
		}
		for _, u := range notRead {
			if u.Feature == v.Symbol || u.Name == v.Symbol.Name {
				unfixed = append(unfixed, Unfixed{Feature: v.Symbol, Name: v.Name, Var: v.Name, Reason: u.Reason, Err: u.Err})
				break
			}
		}
	}
	return out, unfixed
}

// nestedObjectAt is the object self holds down a chain of features, nil when
// self is nil or a step of the chain holds none yet.
func nestedObjectAt(ctx *runtime.Context, self *runtime.Instance, chain []*symbols.Symbol) *runtime.Instance {
	for _, step := range chain {
		self = nestedObject(ctx, self, step.Name)
		if self == nil {
			return nil
		}
	}
	return self
}

// nestedObject is the object self holds for feature name, nil when self is nil or
// holds none yet.
func nestedObject(ctx *runtime.Context, self *runtime.Instance, name string) *runtime.Instance {
	if self == nil {
		return nil
	}
	fv, ok := self.FeatureValues[name]
	if !ok || fv == nil || !fv.Materialized {
		return nil
	}
	held := fv.HeldValue()
	if held.Kind != runtime.ValInstance {
		return nil
	}
	child, _ := ctx.Instance(held.Instance)
	return child
}

// TranslateWith builds a query whose pinned features are asserted equal to the
// values given, leaving the rest free. A value that cannot be fixed refuses, as
// an untranslatable condition does; a value no condition reads is reported in
// Query.Unread rather than dropped. One refusal fails the whole translation,
// since a query missing a conjunct would answer about conditions it does not
// hold.
func TranslateWith(ctx *runtime.Context, subject Subject, conds []runtime.Condition, pins []Pin) (*Query, error) {
	if ctx == nil {
		return nil, fmt.Errorf("solve: no runtime context")
	}
	if len(conds) == 0 && !requirementSubject(subject) {
		return nil, subject.noResultValue("the constraint declares no condition")
	}
	t := newTranslator(ctx, subject)
	if err := t.translate(conds); err != nil {
		return nil, err
	}
	if err := t.fix(pins); err != nil {
		return nil, err
	}
	return t.query(), nil
}

// requirementSubject reports a subject the Requirement rule judges (SysML v2 §9.2.14):
// over no required condition it holds vacuously, where a constraint binds no result.
func requirementSubject(subject Subject) bool {
	switch subject.Kind {
	case "requirement", "satisfaction", "objective":
		return true
	}
	return false
}

// noResultValue is the error for a constraint subject whose result nothing binds,
// reported as the evaluator reports it: no value, with the cause.
func (subject Subject) noResultValue(cause string) error {
	return fmt.Errorf("%s %s: %w: %s", subject.Kind, subject.Name, runtime.ErrNoValue, cause)
}

// translator holds the state of one translation: the variables and sorts the
// conditions turned out to need, the assertions built so far, and which
// condition is being translated, for a refusal's provenance.
type translator struct {
	ctx     *runtime.Context
	model   *semantics.Model
	subject Subject

	// features are the features a condition may name, as the evaluator sees them:
	// a redefinition masks what it redefines, so both read one value.
	features map[string]*symbols.Symbol

	vars  map[string]*Var
	sorts map[string]Sort
	// origins are the declarations the datatype sorts were declared for, by sort name.
	origins map[string]*symbols.Symbol
	domains []Assertion
	guards  []Assertion
	asserts []Assertion

	// pins are the equalities fixing values the model already holds, and pinned
	// records them for a report; unread holds the values no variable reads.
	pins   []Assertion
	pinned []PinnedValue
	unread []Unread
	// equations are the defining equations of derived declared values, and
	// derived records them; unreadables records the reads guarded for want of a
	// value, whose guards are among guards.
	equations   []Assertion
	derived     []DerivedValue
	unreadables []UnreadableRead
	// assumedOne records the features read as one value that only the default
	// multiplicity governs.
	assumedOne []AssumedOne

	// guarded remembers the divisors already asserted non-zero, by their term, so
	// a divisor read twice is guarded once.
	guarded map[string]bool

	// baseUnits names the base units magnitudes of a dimension are scaled to, as
	// the quantities written in the conditions reduce to them.
	baseUnits map[string]string

	// branched counts the enclosing contexts a subexpression may go unevaluated in,
	// where a definedness assertion over the whole query would not be equivalent.
	branched int

	// perExpression marks a translation whose consumer judges definedness itself,
	// state by state: a guard then holds where the evaluator reaches the read.
	perExpression bool

	// path is the condition under which the evaluator evaluates the expression
	// being translated — the operands a connective decided before reaching it,
	// the branch a conditional selected, the required conditions before this
	// one — or nil where it always does.
	path *Term

	// always marks the variables some reference reads unconditionally.
	always map[*Var]bool

	// objectives are the translated objectives, in the order they are optimized.
	objectives []Objective

	// within is the objective whose own conditions are being translated: a member
	// of its own it names (its `best`) is that objective's, not another's.
	within *symbols.Symbol

	// stage is the nested analysis whose conditions or objectives are being
	// translated, nil for the case itself: its members shadow the case's.
	stage *symbols.Symbol

	// subjects maps a requirement's subject member to the feature chain `by`
	// names in the satisfaction being translated: the subject reads that object;
	// an empty chain is the stating element's own object. bound holds one such
	// map per top-level condition, so each satisfaction reads its own subject.
	subjects map[*symbols.Symbol][]*symbols.Symbol
	bound    []map[*symbols.Symbol][]*symbols.Symbol
	// performer names a feature of the performing object a subject bound to no `by`
	// stands for; nil reads the subject's features in scope.
	performer func(name string) *symbols.Symbol
	// subsetting names the feature of the performer one it holds subsets or is subset by.
	subsetting func(name string) string

	// frame is where the condition being translated is read from — the held
	// object stating it and the selections it applies under — and frames holds
	// one per top-level condition; the zero frame is the element itself.
	frame  frame
	frames []frame
	// requirement holds while the condition being translated is read as a requirement's
	// check reads it, its assumptions implying what it requires: the subject's own
	// reading, or that of a requirement the subject asserts or nests.
	requirement bool
	// touched are the variables the condition being translated has read.
	touched map[*Var]bool

	nonlinear bool
	intDiv    bool

	condLabel string
	condFile  string
}

// newTranslator starts a translation of what subject states.
func newTranslator(ctx *runtime.Context, subject Subject) *translator {
	return &translator{
		ctx:         ctx,
		model:       ctx.Semantics(),
		subject:     subject,
		requirement: requirementSubject(subject),
		features:    effectiveFeatures(ctx, subject.Symbol),
		vars:        map[string]*Var{},
		sorts:       map[string]Sort{},
		origins:     map[string]*symbols.Symbol{},
		guarded:     map[string]bool{},
		baseUnits:   map[string]string{},
	}
}

// mergeAssumed appends the assumptions of more not already in have, matched by
// feature and, when byPath, by path (`left.spare` and `right.spare` are two objects).
func mergeAssumed(have, more []AssumedOne, byPath bool) []AssumedOne {
	out := append([]AssumedOne(nil), have...)
	for _, a := range more {
		if !slices.ContainsFunc(have, func(h AssumedOne) bool { return h.Feature == a.Feature && (!byPath || h.Name == a.Name) }) {
			out = append(out, a)
		}
	}
	return out
}

// effectiveFeatures maps the name a condition may use to the feature it reads,
// from the same flattened schema the evaluator resolves a name through.
func effectiveFeatures(ctx *runtime.Context, sym *symbols.Symbol) map[string]*symbols.Symbol {
	features := ctx.FeaturesOf(sym)
	if len(features) == 0 {
		return nil
	}
	out := make(map[string]*symbols.Symbol, len(features))
	for _, feat := range features {
		if feat.Name == "" || feat.Symbol == nil {
			continue
		}
		out[feat.Name] = feat.Symbol
	}
	return out
}

// translate builds an assertion per condition, in the order the evaluator checks
// them. A negated element instead denies the conjunction of its required
// conditions, as evaluating it negates their verdict as a whole; a violation
// query denies the element's claim as a whole, its models the counterexamples.
func (t *translator) translate(conds []runtime.Condition) error {
	var required []*Term
	var labels []string
	// Assumptions are the antecedent of a requirement's claim, never asserted alone:
	// over no required condition it holds vacuously, even when denied or violated.
	vacuous := requirementSubject(t.subject) && !requiresAny(conds) && !conflicting(conds)
	// The evaluator stops at the first required condition that does not hold,
	// so a later condition is evaluated only where every earlier one held.
	var before []*Term
	for i, cond := range conds {
		if i < len(t.bound) {
			t.subjects = t.bound[i]
		}
		t.frame = frame{}
		if i < len(t.frames) {
			t.frame = t.frames[i]
		}
		t.requirement = requirementSubject(t.subject) || t.frame.requirement
		if vacuous {
			continue
		}
		owner, span := conditionOrigin(cond)
		t.condLabel = cond.Label()
		if sel := t.selectionLabel(); sel != "" {
			t.condLabel = sel + " implies " + t.condLabel
		}
		t.condFile = ""
		if owner != nil {
			t.condFile = owner.DocName
		}
		term, err := t.under(conjunction(before), func() (*Term, error) { return t.framed(cond) })
		if err != nil {
			return err
		}
		if cond.Required {
			before = append(before, term)
		}
		if (t.subject.Negated || t.subject.Violation) && cond.Required {
			required = append(required, term)
			labels = append(labels, cond.Label())
			continue
		}
		role := RoleAssumed
		if cond.Required {
			role = RoleRequired
		}
		t.asserts = append(t.asserts, Assertion{Term: term, From: t.provenance(role, owner, span)})
	}
	if t.subject.Violation {
		return t.violated(required, labels)
	}
	if !t.subject.Negated {
		return nil
	}
	if len(required) == 0 {
		if !requirementSubject(t.subject) {
			return t.subject.noResultValue("the constraint declares no required condition to deny")
		}
		// A requirement over no required condition holds vacuously, so its denial is false.
		required, labels = []*Term{BoolTerm(true)}, []string{"true"}
	}
	t.condLabel = "not (" + strings.Join(labels, " and ") + ")"
	from := t.provenance(RoleDenied, t.subject.Symbol, declSpan(t.subject.Symbol))
	if t.subject.Symbol != nil {
		from.File = t.subject.Symbol.DocName
		from.Location = t.ctx.SourceLocation(from.File, from.Span)
	}
	t.asserts = append(t.asserts, Assertion{Term: Not(And(required...)), From: from})
	return nil
}

// violated asserts the denial of the element's claim as a whole, which for a
// negated element is the denial of its denial: all of its required conditions.
// Assumed conditions stay assumptions — hypotheses of the claim, not of the
// violation. A requirement stating no required condition holds vacuously, so its
// violation is false; a constraint stating none binds no result to violate.
func (t *translator) violated(required []*Term, labels []string) error {
	if len(required) == 0 && !requirementSubject(t.subject) {
		return t.subject.noResultValue("the constraint declares no required condition to violate")
	}
	if len(required) == 0 {
		// A claim over no required condition holds vacuously, so nothing violates it.
		required, labels = []*Term{BoolTerm(true)}, []string{"true"}
	}
	claim := required
	claimLabels := labels
	if t.subject.Negated {
		claim = []*Term{Not(And(required...))}
		claimLabels = []string{"not (" + strings.Join(labels, " and ") + ")"}
	}
	t.condLabel = "not (" + strings.Join(claimLabels, " and ") + ")"
	from := t.provenance(RoleViolated, t.subject.Symbol, declSpan(t.subject.Symbol))
	if t.subject.Symbol != nil {
		from.File = t.subject.Symbol.DocName
		from.Location = t.ctx.SourceLocation(from.File, from.Span)
	}
	t.asserts = append(t.asserts, Assertion{Term: Not(And(claim...)), From: from})
	return nil
}

// query assembles the translated parts, declarations ordered by name and domain
// assertions before the conditions, which is what makes a script deterministic.
func (t *translator) query() *Query {
	q := &Query{
		Kind:            t.subject.Kind,
		Element:         t.subject.Name,
		Negated:         t.subject.Negated,
		Violation:       t.subject.Violation,
		Nonlinear:       t.nonlinear,
		IntegerDivision: t.intDiv,
	}
	for _, v := range t.vars {
		if v.Unit == "" {
			v.Unit = t.baseUnits[v.Dimension]
		}
		q.Vars = append(q.Vars, v)
	}
	sortVars(q.Vars)
	for _, s := range t.sorts {
		q.Sorts = append(q.Sorts, s)
	}
	sortSorts(q.Sorts)
	domains := append([]Assertion(nil), t.domains...)
	sortAssertions(domains)
	q.Assertions = append(domains, t.pinnedAssertions(len(domains))...)
	q.Assertions = append(q.Assertions, t.equations...)
	q.Assertions = append(q.Assertions, t.guards...)
	q.Assertions = append(q.Assertions, t.asserts...)
	q.Pinned = t.pinned
	q.Unread = t.unread
	q.Derived = t.derived
	q.Unreadable = t.unreadables
	q.AssumedOne = t.assumedOne
	for _, obj := range t.objectives {
		if obj.Unit == "" {
			obj.Unit = t.baseUnits[obj.Dimension]
		}
		q.Objectives = append(q.Objectives, obj)
	}
	return q
}

// pinnedAssertions orders the fixed values by the variable they fix, and records
// where each one's assertion sits, so a core naming it names the fixed value. The
// assertions and the records they come from are ordered as one, since the record
// is what an unsat core is read back through.
func (t *translator) pinnedAssertions(offset int) []Assertion {
	order := make([]int, len(t.pinned))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return t.pinned[order[i]].Var.Name < t.pinned[order[j]].Var.Name
	})
	assertions := make([]Assertion, 0, len(order))
	pinned := make([]PinnedValue, 0, len(order))
	for at, i := range order {
		assertions = append(assertions, t.pins[i])
		record := t.pinned[i]
		record.Index = offset + at
		pinned = append(pinned, record)
	}
	t.pinned = pinned
	return assertions
}

// condition translates one condition, applying the negation it was written with.
// A group stands for the conjunction of its conditions, so negating a group
// negates that conjunction.
func (t *translator) condition(cond runtime.Condition) (*Term, error) {
	if cond.Steps != nil {
		return nil, t.refuseAt(cond.Steps.Written(), "constraint body steps", "not covered: the solver does not encode the steps a constraint body performs before its result expression")
	}
	if cond.Conflict != nil {
		return nil, t.refuseAt(cond.Conflict.Written(), "conflicting result expression", "only one owned or inherited result expression is allowed")
	}
	if cond.Circular != nil {
		return nil, t.refuse(nil, "require "+cond.Circular.Name, "it names the requirement being translated")
	}
	if cond.Bound != nil {
		return nil, t.refuse(t.ctx.ExprEntry(cond.Bound.DefaultValueID), "bound subrequirement "+cond.Subrequirement.Name, "not covered: the solver does not encode the values a bound subrequirement's binding yields, which its container's check ranges over")
	}
	if cond.Body && !t.requirement {
		return t.constraintBody(cond)
	}
	if cond.Subrequirement != nil || cond.Body {
		return t.requirementBody(cond)
	}
	if cond.Negated {
		t.branched++
		defer func() { t.branched-- }()
	}
	if cond.Group != nil {
		parts := make([]*Term, 0, len(cond.Group))
		for _, sub := range cond.Group {
			term, err := t.condition(sub)
			if err != nil {
				return nil, err
			}
			parts = append(parts, term)
		}
		return negate(And(parts...), cond.Negated), nil
	}
	written := t.ctx.ExprEntry(cond.ExprID)
	if written == nil {
		return nil, t.refuse(nil, "empty condition", "it states no expression")
	}
	term, err := t.expr(written, cond.Scope)
	if err != nil {
		return nil, err
	}
	if term.Sort.Kind != SortBool {
		return nil, t.refuse(written, "condition", "it yields "+term.Sort.Name+" rather than a boolean")
	}
	return negate(term, cond.Negated), nil
}

// requirementBody translates a subrequirement, or a body judged whole inside a
// requirement, as the evaluator reads it: its own check, its assumptions implying its
// required conditions (SysML v2 §7.21.2), true over none without reading them. The
// check reads the assumptions first and stops at the first condition that fails, so a
// later one is evaluated only where those before it hold; a body `assert not` denies
// reads every required condition once its assumptions hold.
func (t *translator) requirementBody(cond runtime.Condition) (*Term, error) {
	if !requiresAny(cond.Group) {
		return negate(BoolTerm(true), cond.Negated), nil
	}
	if cond.Negated {
		t.branched++
		defer func() { t.branched-- }()
	}
	outer := t.requirement
	t.requirement = true
	defer func() { t.requirement = outer }()
	var assumed, required []*Term
	for _, role := range []bool{false, true} {
		for _, sub := range cond.Group {
			if sub.Required != role {
				continue
			}
			before := assumed
			if !cond.Negated || cond.Subrequirement != nil {
				before = slices.Concat(assumed, required)
			}
			term, err := t.reached(conjunction(before), sub)
			if err != nil {
				return nil, err
			}
			if role {
				required = append(required, term)
			} else {
				assumed = append(assumed, term)
			}
		}
	}
	claim := And(required...)
	if len(assumed) > 0 {
		claim = Or(Not(And(assumed...)), claim)
	}
	return negate(claim, cond.Negated), nil
}

// constraintBody translates a body judged whole inside a constraint as the evaluator
// reads it there: its conditions in turn until a required one fails, or to its end where
// `assert not` denies it, the required ones its verdict. An assumption binds no result, yet
// is evaluated where it is reached, so what it needs to be evaluated at all still guards the body.
func (t *translator) constraintBody(cond runtime.Condition) (*Term, error) {
	if cond.Negated {
		t.branched++
		defer func() { t.branched-- }()
	}
	var required []*Term
	for _, sub := range cond.Group {
		var before *Term
		if !cond.Negated {
			before = conjunction(required)
		}
		term, err := t.reached(before, sub)
		if err != nil {
			return nil, err
		}
		if sub.Required {
			required = append(required, term)
		}
	}
	return negate(And(required...), cond.Negated), nil
}

// reached translates a condition of a body the evaluator reads only where the conditions
// before it left reach true. One so reached is not always evaluated, so nothing it needs to
// be defined is asserted over the whole query (hoistable). Where reach itself reads a
// variable only some path reads, the condition is translated as always reached instead: a
// variable's reads may not be conditional on its own value.
func (t *translator) reached(reach *Term, cond runtime.Condition) (*Term, error) {
	if reach == nil {
		return t.condition(cond)
	}
	t.branched++
	defer func() { t.branched-- }()
	conditional := false
	reach.walk(func(term *Term) {
		if term.Op == OpVar && !t.always[term.Var] {
			conditional = true
		}
	})
	if conditional {
		return t.condition(cond)
	}
	return t.under(reach, func() (*Term, error) { return t.condition(cond) })
}

// negate applies a written negation.
func negate(term *Term, negated bool) *Term {
	if negated {
		return Not(term)
	}
	return term
}

// expr translates an expression, resolving names in scope.
func (t *translator) expr(node *lower.ExprEntry, scope *symbols.Scope) (*Term, error) {
	if node == nil {
		return nil, t.refuse(node, describe(node), outsideSubset)
	}
	switch n := node; n.Kind {
	case program.ExprBool:
		return BoolTerm(n.Const.Bool), nil
	case program.ExprInt:
		val, ok := semantics.ParseInteger(n.Text)
		if !ok {
			return nil, t.refuse(n, "integer literal "+n.Text, "it is no Integer")
		}
		return BigIntTerm(val.BigInt()), nil
	case program.ExprReal:
		rat, ok := new(big.Rat).SetString(n.Text)
		if !ok {
			return nil, t.refuse(n, "real literal "+n.Text, "it is not an exact rational")
		}
		return RealTerm(rat), nil
	case program.ExprString:
		return StringTerm(n.Text), nil
	case program.ExprRef, program.ExprChain:
		if n.Reference() {
			return t.reference(node, scope)
		}
	case program.ExprIndex:
		if !n.Bracket {
			return nil, t.refuse(n, "index expression", "indexing a sequence is outside the subset")
		}
		return t.quantity(n, scope)
	case program.ExprOp:
		return t.operator(n, scope)
	case program.ExprInvoke:
		return t.quantified(n, scope)
	case program.ExprSequence:
		if len(n.Operands) == 1 {
			return t.expr(n.Operands[0], scope)
		}
		return nil, t.refuse(n, "sequence", "a collection is outside the subset")
	}
	return nil, t.refuse(node, describe(node), outsideSubset)
}

// operatorText is an operator as the notation writes it.
func operatorText(op program.Operator) string {
	return lower.OperatorKindOf(op).String()
}

// recordBaseUnits remembers the base units a dimension's magnitudes are scaled
// to, so a model reports one in the units it is expressed in rather than bare.
func (t *translator) recordBaseUnits(dim semantics.Dimension, unit semantics.UnitTerm) {
	key := dimensionUnits(dim)
	if key == "" || t.baseUnits[key] != "" {
		return
	}
	t.baseUnits[key] = baseUnitsText(unit)
}

// baseUnitsText names a reduced unit's base units as declared ("gram",
// "metre·second^-1"), its scale factor left out since a magnitude scaled to them
// carries none.
func baseUnitsText(unit semantics.UnitTerm) string {
	out := ""
	for _, f := range unit.Factors {
		if out != "" {
			out += "·"
		}
		out += symbols.LastSegment(f.Unit.Name)
		if f.Exponent != 1 {
			out += fmt.Sprintf("^%g", f.Exponent)
		}
	}
	return out
}

// quantity translates `magnitude [unit]`, scaling the magnitude to the base units
// its unit reduces to so that magnitudes of one dimension are comparable.
func (t *translator) quantity(n *lower.ExprEntry, scope *symbols.Scope) (*Term, error) {
	unit, err := operand(n, 1).UnitTerm(t.model, scope)
	if err != nil {
		return nil, t.refuse(n, "quantity", err.Error())
	}
	unit = unit.Normalized()
	dim, ok := n.Dimension(t.model, scope)
	if !ok {
		return nil, t.refuse(n, "quantity", "the dimension of its unit is not determined statically")
	}
	t.recordBaseUnits(dim, unit)
	scale, ok := ratOfScale(unit.Scale)
	if !ok {
		return nil, t.refuse(n, "quantity", "its unit reduces to a scale factor that is not an exact ratio")
	}
	magnitude, err := t.expr(operand(n, 0), scope)
	if err != nil {
		return nil, err
	}
	if !magnitude.Sort.Numeric() {
		return nil, t.refuse(n, "quantity", "its magnitude yields "+magnitude.Sort.Name+" rather than a number")
	}
	realMagnitude := ToReal(magnitude)
	if realMagnitude.Op == OpReal {
		return RealTerm(new(big.Rat).Mul(realMagnitude.Real, scale)), nil
	}
	if scale.Cmp(big.NewRat(1, 1)) == 0 {
		return realMagnitude, nil
	}
	return Binary(OpMul, Real, realMagnitude, RealTerm(scale)), nil
}

// ratOfScale converts a unit's scale factor to an exact ratio.
func ratOfScale(scale semantics.Scale) (*big.Rat, bool) {
	num, den := new(big.Rat), new(big.Rat)
	if math.IsInf(scale.Num, 0) || math.IsNaN(scale.Num) || num.SetFloat64(scale.Num) == nil {
		return nil, false
	}
	if math.IsInf(scale.Den, 0) || math.IsNaN(scale.Den) || den.SetFloat64(scale.Den) == nil || scale.Den == 0 {
		return nil, false
	}
	return num.Quo(num, den), true
}

// msgOperatorPrefix names the operator a refusal is about.
const msgOperatorPrefix = "operator `"

// outsideSubset is the reason given for a construct no narrower reason names.
const outsideSubset = "it is outside the subset"

// operator translates an operator application, refusing one whose meaning this
// term language does not carry.
func (t *translator) operator(n *lower.ExprEntry, scope *symbols.Scope) (*Term, error) {
	switch n.Op {
	case program.OpNot:
		return t.unaryBool(n, scope)
	case program.OpAnd, program.OpConditionalAnd:
		return t.binaryBool(n, scope, OpAnd)
	case program.OpOr, program.OpConditionalOr:
		return t.binaryBool(n, scope, OpOr)
	case program.OpXor:
		return t.binaryBool(n, scope, OpXor)
	case program.OpImplies:
		return t.binaryBool(n, scope, OpImplies)
	case program.OpEq:
		return t.equality(n, scope, OpEq)
	case program.OpNeq:
		return t.equality(n, scope, OpNe)
	case program.OpLt:
		return t.comparison(n, scope, OpLt)
	case program.OpLe:
		return t.comparison(n, scope, OpLe)
	case program.OpGt:
		return t.comparison(n, scope, OpGt)
	case program.OpGe:
		return t.comparison(n, scope, OpGe)
	case program.OpAdd:
		return t.additive(n, scope, OpAdd)
	case program.OpSub:
		return t.additive(n, scope, OpSub)
	case program.OpMul:
		return t.multiplicative(n, scope, OpMul)
	case program.OpDiv:
		return t.multiplicative(n, scope, OpDiv)
	case program.OpMod:
		return t.remainder(n, scope)
	case program.OpNeg, program.OpPos:
		return t.unaryNumber(n, scope)
	case program.OpConditional:
		return t.conditional(n, scope)
	}
	return nil, t.refuse(n, msgOperatorPrefix+operatorText(n.Op)+"`", operatorReason(n.Op))
}

// operatorReason says why an operator outside the subset is outside it.
func operatorReason(op program.Operator) string {
	switch op {
	case program.OpPow:
		return "exponentiation is outside the arithmetic encoded here"
	case program.OpRange:
		return "a range is a collection"
	case program.OpIndex, program.OpAll:
		return "a collection operation is outside the subset"
	case program.OpEqEqEq, program.OpNeqEqEq:
		return "identity compares objects rather than values"
	case program.OpHasType, program.OpIsType, program.OpAs, program.OpMeta, program.OpAt, program.OpMetaAt:
		return "classification and metadata are not encoded as terms"
	case program.OpNullCoalesce:
		return "a null value has no term"
	case program.OpBitNot:
		return "bitwise negation is outside the subset"
	}
	return outsideSubset
}

// unaryBool translates `not e`, whose operand is read in a negated position.
func (t *translator) unaryBool(n *lower.ExprEntry, scope *symbols.Scope) (*Term, error) {
	t.branched++
	defer func() { t.branched-- }()
	arg, err := t.operandOfSort(n, scope, 0, Bool)
	if err != nil {
		return nil, err
	}
	return Not(arg), nil
}

// binaryBool translates a boolean connective. Every connective but `and` may
// leave an operand unevaluated, or reads it negated, so its operands are branched.
func (t *translator) binaryBool(n *lower.ExprEntry, scope *symbols.Scope, op Op) (*Term, error) {
	if op != OpAnd {
		t.branched++
		defer func() { t.branched-- }()
	}
	left, err := t.operandOfSort(n, scope, 0, Bool)
	if err != nil {
		return nil, err
	}
	right, err := t.under(reaches(op, left), func() (*Term, error) { return t.operandOfSort(n, scope, 1, Bool) })
	if err != nil {
		return nil, err
	}
	switch op {
	case OpAnd:
		return And(left, right), nil
	case OpOr:
		return Or(left, right), nil
	}
	return Binary(op, Bool, left, right), nil
}

// reaches is the condition, given a connective's left operand, under which the
// evaluator evaluates its right one, as evalLogical short-circuits: `and` and
// `&` read it where the left holds, `or` and `|` where it does not, `implies`
// where it holds; `xor` reads it always, which nil says.
func reaches(op Op, left *Term) *Term {
	switch op {
	case OpAnd, OpImplies:
		return left
	case OpOr:
		return Not(left)
	}
	return nil
}

// under translates with the evaluation condition narrowed by cond, nil narrowing
// nothing — nor a literal true, an operand the evaluator always passes — and
// restores the enclosing one after.
func (t *translator) under(cond *Term, translate func() (*Term, error)) (*Term, error) {
	outer := t.path
	if cond != nil && cond.Op == OpBool && cond.Bool {
		cond = nil
	}
	t.path = and(outer, cond)
	defer func() { t.path = outer }()
	return translate()
}

// conjunction is the conjunction of terms as an evaluation condition: nil for
// none, which is no condition at all.
func conjunction(terms []*Term) *Term {
	if len(terms) == 0 {
		return nil
	}
	return And(terms...)
}

// read records that the condition being translated reads v where the evaluator
// reaches the reference: under the disjunction of the paths that reach one, or
// unconditionally once any reference reads it on every path. The guards hoisted
// so far are the ones the evaluator has checked by the first conditional
// reference, in its left-to-right, condition-by-condition order.
func (t *translator) read(v *Var) {
	if t.touched != nil {
		t.touched[v] = true
	}
	if t.always[v] {
		return
	}
	if t.path == nil {
		if t.always == nil {
			t.always = map[*Var]bool{}
		}
		t.always[v] = true
		v.Reached = nil
		return
	}
	if v.Reached == nil {
		v.Reached = t.path
		v.Preceding = make([]*Term, 0, len(t.guards))
		for _, g := range t.guards {
			v.Preceding = append(v.Preceding, g.Term)
		}
		return
	}
	v.Reached = Or(v.Reached, t.path)
}

// equality translates `==` or `!=` between two values of the same sort.
func (t *translator) equality(n *lower.ExprEntry, scope *symbols.Scope, op Op) (*Term, error) {
	left, right, err := t.operands(n, scope)
	if err != nil {
		return nil, err
	}
	return t.equalityOf(n, scope, msgOperatorPrefix+operatorText(n.Op)+"`", op, left, right)
}

// comparison translates an ordering comparison between two numbers.
func (t *translator) comparison(n *lower.ExprEntry, scope *symbols.Scope, op Op) (*Term, error) {
	left, right, err := t.numericOperands(n, scope)
	if err != nil {
		return nil, err
	}
	if err := t.sameDimension(n, scope); err != nil {
		return nil, err
	}
	return Binary(op, Bool, left, right), nil
}

// additive translates `+` or `-` between two numbers of the same dimension.
func (t *translator) additive(n *lower.ExprEntry, scope *symbols.Scope, op Op) (*Term, error) {
	left, right, err := t.numericOperands(n, scope)
	if err != nil {
		return nil, err
	}
	if err := t.sameDimension(n, scope); err != nil {
		return nil, err
	}
	return Binary(op, left.Sort, left, right), nil
}

// multiplicative translates `*` or `/`. A quotient is a Real whatever its
// operand sorts, as the evaluator's is, with a non-zero divisor asserted.
func (t *translator) multiplicative(n *lower.ExprEntry, scope *symbols.Scope, op Op) (*Term, error) {
	if op == OpDiv {
		if folded, ok := t.folded(n); ok {
			return folded, nil
		}
	}
	left, right, err := t.numericOperands(n, scope)
	if err != nil {
		return nil, err
	}
	if op == OpDiv {
		if err := t.divisor(n, right); err != nil {
			return nil, err
		}
		if left.Sort.Kind == SortInt && right.Sort.Kind == SortInt {
			return RatioDiv(left, right), nil
		}
		return Binary(OpDiv, Real, ToReal(left), ToReal(right)), nil
	}
	if !left.Literal() && !right.Literal() {
		t.nonlinear = true
	}
	return Binary(OpMul, left.Sort, left, right), nil
}

// remainder translates `%` on integers as the remainder truncating division
// leaves, which takes the sign of the dividend as the evaluator's does.
func (t *translator) remainder(n *lower.ExprEntry, scope *symbols.Scope) (*Term, error) {
	if folded, ok := t.folded(n); ok {
		return folded, nil
	}
	left, right, err := t.numericOperands(n, scope)
	if err != nil {
		return nil, err
	}
	if left.Sort.Kind != SortInt || right.Sort.Kind != SortInt {
		return nil, t.refuse(n, "operator `%` on real numbers",
			"the evaluator computes it in floating point, which this encoding does not model")
	}
	if err := t.divisor(n, right); err != nil {
		return nil, err
	}
	t.intDiv = true
	return TruncRem(left, right), nil
}

// divisor refuses a literal zero divisor, as the evaluator reports division by
// zero, and asserts a computed one to be non-zero: SMT-LIB's division is total,
// so a solver could otherwise satisfy a condition by dividing by zero. A divisor
// that is not a literal makes the arithmetic nonlinear.
func (t *translator) divisor(n *lower.ExprEntry, divisor *Term) error {
	if divisor.Literal() {
		if isZero(divisor) {
			return t.refuse(n, msgOperatorPrefix+operatorText(n.Op)+"` by zero",
				"the evaluator reports division by zero")
		}
		return nil
	}
	nonZero := Binary(OpNe, Bool, divisor, zeroOf(divisor.Sort))
	if t.perExpression {
		t.nonlinear = true
		if t.path != nil {
			nonZero = Or(Not(t.path), nonZero)
		}
		t.guard(nonZero, n)
		return nil
	}
	if !t.hoistable() {
		return t.refuse(n, msgOperatorPrefix+operatorText(n.Op)+"` by a computed divisor",
			"asserting the divisor non-zero would deny assignments the evaluator accepts, "+
				"as this division may go unevaluated")
	}
	t.nonlinear = true
	t.guard(nonZero, n)
	return nil
}

// hoistable reports whether a definedness assertion over the whole query says
// what the evaluator says: only where the expression is always evaluated and read
// unnegated, since a division the evaluator never performs cannot constrain it.
// A violation query hoists nothing: the evaluator stops at the first failing
// required condition, so a guard hoisted from a later one could exclude real
// counterexamples and yield a false proof.
func (t *translator) hoistable() bool {
	return t.branched == 0 && !t.subject.Negated && !t.subject.Violation
}

// guard asserts a side condition a translated condition needs to mean what the
// evaluator means, once per distinct term.
func (t *translator) guard(term *Term, node *lower.ExprEntry) {
	key := writeTerm(term)
	if t.guarded[key] {
		return
	}
	t.guarded[key] = true
	t.guards = append(t.guards, Assertion{Term: term, From: t.provenance(RoleDefined, nil, node.Origin.Span)})
}

// folded returns what the evaluator's constant folder answers for a constant
// expression: it keeps a constant `7 / 2` a real quotient rather than truncating
// it, so the encoding must answer the same.
func (t *translator) folded(n *lower.ExprEntry) (*Term, bool) {
	val, ok := n.Folded(t.model, semantics.DefaultMaxIntegerBits)
	if !ok {
		return nil, false
	}
	switch val.Kind {
	case semantics.ValInt:
		return BigIntTerm(val.BigInt()), true
	case semantics.ValRational:
		return RealTerm(val.Rat()), true
	case semantics.ValReal:
		rat := new(big.Rat).SetFloat64(val.Real)
		if rat == nil {
			return nil, false
		}
		return RealTerm(rat), true
	}
	return nil, false
}

// isZero reports whether a numeric literal is zero.
func isZero(term *Term) bool {
	switch term.Op {
	case OpInt:
		return term.Big == nil && term.Int == 0
	case OpReal:
		return term.Real.Sign() == 0
	}
	return false
}

// zeroOf is the zero of a numeric sort.
func zeroOf(sort Sort) *Term {
	if sort.Kind == SortInt {
		return IntTerm(0)
	}
	return RealTerm(new(big.Rat))
}

// unaryNumber translates unary `-` and `+`.
func (t *translator) unaryNumber(n *lower.ExprEntry, scope *symbols.Scope) (*Term, error) {
	if len(n.Operands) != 1 {
		return nil, t.refuse(n, msgOperatorPrefix+operatorText(n.Op)+"`", "it takes one operand")
	}
	arg, err := t.expr(n.Operands[0], scope)
	if err != nil {
		return nil, err
	}
	if !arg.Sort.Numeric() {
		return nil, t.refuse(n, msgOperatorPrefix+operatorText(n.Op)+"`",
			"its operand yields "+arg.Sort.Name+" rather than a number")
	}
	if n.Op == program.OpPos {
		return arg, nil
	}
	return negated(arg), nil
}

// negated is unary `-`, folded over a literal so a negative literal stays one:
// a literal divisor is what keeps a division linear.
func negated(arg *Term) *Term {
	switch arg.Op {
	case OpInt:
		return BigIntTerm(new(big.Int).Neg(arg.IntBig()))
	case OpReal:
		return RealTerm(new(big.Rat).Neg(arg.Real))
	}
	return Unary(OpNeg, arg.Sort, arg)
}

// conditional translates `if c ? a else b`, whose branches must share a sort.
func (t *translator) conditional(n *lower.ExprEntry, scope *symbols.Scope) (*Term, error) {
	if len(n.Operands) != 3 {
		return nil, t.refuse(n, "conditional expression", "it takes a condition and two branches")
	}
	cond, err := t.operandOfSort(n, scope, 0, Bool)
	if err != nil {
		return nil, err
	}
	t.branched++
	defer func() { t.branched-- }()
	then, err := t.under(cond, func() (*Term, error) { return t.expr(n.Operands[1], scope) })
	if err != nil {
		return nil, err
	}
	otherwise, err := t.under(Not(cond), func() (*Term, error) { return t.expr(n.Operands[2], scope) })
	if err != nil {
		return nil, err
	}
	then, otherwise = promote(then, otherwise)
	if !then.Sort.Equal(otherwise.Sort) {
		return nil, t.refuse(n, "conditional expression",
			fmt.Sprintf("its branches yield %s and %s", then.Sort.Name, otherwise.Sort.Name))
	}
	return Ite(cond, then, otherwise), nil
}

// operands translates the two operands of a binary operator.
func (t *translator) operands(n *lower.ExprEntry, scope *symbols.Scope) (*Term, *Term, error) {
	if len(n.Operands) != 2 {
		return nil, nil, t.refuse(n, msgOperatorPrefix+operatorText(n.Op)+"`", "it takes two operands")
	}
	left, err := t.expr(n.Operands[0], scope)
	if err != nil {
		return nil, nil, err
	}
	right, err := t.expr(n.Operands[1], scope)
	if err != nil {
		return nil, nil, err
	}
	return left, right, nil
}

// numericOperands translates two operands that must both be numbers, widening an
// integer one when the other is real.
func (t *translator) numericOperands(n *lower.ExprEntry, scope *symbols.Scope) (*Term, *Term, error) {
	left, right, err := t.operands(n, scope)
	if err != nil {
		return nil, nil, err
	}
	if !left.Sort.Numeric() || !right.Sort.Numeric() {
		return nil, nil, t.refuse(n, msgOperatorPrefix+operatorText(n.Op)+"`",
			fmt.Sprintf("its operands yield %s and %s rather than numbers", left.Sort.Name, right.Sort.Name))
	}
	left, right = promote(left, right)
	return left, right, nil
}

// operandOfSort translates one operand and requires the sort given.
func (t *translator) operandOfSort(n *lower.ExprEntry, scope *symbols.Scope, i int, want Sort) (*Term, error) {
	if i >= len(n.Operands) {
		return nil, t.refuse(n, msgOperatorPrefix+operatorText(n.Op)+"`", "it is missing an operand")
	}
	term, err := t.expr(n.Operands[i], scope)
	if err != nil {
		return nil, err
	}
	if !term.Sort.Equal(want) {
		return nil, t.refuse(n.Operands[i], "operand of `"+operatorText(n.Op)+"`",
			"it yields "+term.Sort.Name+" rather than "+want.Name)
	}
	return term, nil
}

// promote widens an integer term to a real one when the other side is real.
func promote(left, right *Term) (*Term, *Term) {
	if left.Sort.Kind == SortInt && right.Sort.Kind == SortReal {
		return ToReal(left), right
	}
	if left.Sort.Kind == SortReal && right.Sort.Kind == SortInt {
		return left, ToReal(right)
	}
	return left, right
}

// sameDimension refuses an operator whose operands are magnitudes of different
// dimensions, which the evaluator reports as incommensurable units. A dimension
// that is not statically determined counts as dimensionless, as a bare number is.
func (t *translator) sameDimension(n *lower.ExprEntry, scope *symbols.Scope) error {
	left := t.dimensionOf(scope, n.Operands[0])
	right := t.dimensionOf(scope, n.Operands[1])
	if left.Term.Commensurable(right.Term) {
		return nil
	}
	return t.refuse(n, msgOperatorPrefix+operatorText(n.Op)+"`",
		fmt.Sprintf("incommensurable units: %s against %s", dimensionText(left), dimensionText(right)))
}

// dimensionOf returns the dimension of an expression, dimensionless when it is
// not statically determined.
func (t *translator) dimensionOf(scope *symbols.Scope, node *lower.ExprEntry) semantics.Dimension {
	if dim, ok := node.Dimension(t.model, scope); ok {
		return dim
	}
	return semantics.Dimension{Term: semantics.UnitTerm{Scale: semantics.UnitScale(1)}}
}

// dimensionText names a dimension for a message, naming a dimensionless one.
func dimensionText(dim semantics.Dimension) string {
	if dim.Term.Dimensionless() {
		return "a plain number"
	}
	return dim.String()
}

// describe names a node as the notation writes it, for a refusal.
func describe(node *lower.ExprEntry) string {
	if node == nil {
		return "empty expression"
	}
	switch node.Kind {
	case program.ExprNull:
		return "`null`"
	case program.ExprInfinity:
		return "`*`"
	case program.ExprInvoke:
		return "invocation"
	case program.ExprCollect:
		return "`->` collect expression"
	case program.ExprSelect:
		return "`->select` expression"
	case program.ExprBody:
		return "body expression"
	case program.ExprMetadata:
		return "metadata access"
	case program.ExprConstruct:
		return "constructor"
	}
	if written := node.Written(); written != "*ast.CastExpr" {
		return "expression " + written
	}
	return "cast"
}

// operand is the i-th operand of n, nil where it states none.
func operand(n *lower.ExprEntry, i int) *lower.ExprEntry {
	if i >= len(n.Operands) {
		return nil
	}
	return n.Operands[i]
}

// conditionOrigin returns the element that declared a condition and where it was
// written, descending into a group's first condition, which carries the scope a
// group has none of.
func conditionOrigin(cond runtime.Condition) (*symbols.Symbol, source.Span) {
	if cond.Group != nil {
		if len(cond.Group) == 0 {
			return nil, source.Span{}
		}
		return conditionOrigin(cond.Group[0])
	}
	owner := cond.Owner()
	span := declSpan(owner)
	if written, ok := cond.Written(); ok {
		span = written
	}
	if cond.Steps != nil {
		span = cond.Steps.Written()
	}
	if cond.Conflict != nil {
		span = cond.Conflict.Written()
	}
	return owner, span
}

// declSpan is where a symbol was declared, empty for none.
func declSpan(sym *symbols.Symbol) source.Span {
	if sym == nil {
		return source.Span{}
	}
	return sym.DeclSpan
}

// provenance records what the assertion being built came from.
func (t *translator) provenance(role Role, owner *symbols.Symbol, span source.Span) Provenance {
	return Provenance{
		Kind:      t.subject.Kind,
		Element:   t.subject.Name,
		Condition: t.condLabel,
		Role:      role,
		Declared:  owner,
		File:      t.condFile,
		Span:      span,
		Location:  t.ctx.SourceLocation(t.condFile, span),
	}
}

// refuse reports that a construct is outside the translatable subset, naming the
// condition it appeared in and where it was written.
func (t *translator) refuse(node *lower.ExprEntry, construct, reason string) error {
	span := source.Span{}
	if node != nil {
		span = node.Origin.Span
	}
	return t.refuseAt(span, construct, reason)
}

// refuseAt is refuse of a construct written at span.
func (t *translator) refuseAt(span source.Span, construct, reason string) error {
	return &NotTranslatableError{
		Construct: construct,
		Reason:    reason,
		Element:   t.subject.Kind + " " + t.subject.Name,
		Condition: t.condLabel,
		File:      t.condFile,
		Span:      span,
		Location:  t.ctx.SourceLocation(t.condFile, span),
	}
}

// requiresAny reports whether any of conds is required rather than assumed.
func requiresAny(conds []runtime.Condition) bool {
	for _, cond := range conds {
		if cond.Required {
			return true
		}
	}
	return false
}

// conflicting reports whether any of conds carries a conflicting result expression.
func conflicting(conds []runtime.Condition) bool {
	for _, cond := range conds {
		if cond.Conflict != nil {
			return true
		}
	}
	return false
}
