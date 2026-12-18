package runtime

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// SatisfyAssertion is one satisfaction assertion an element states:
// `assert satisfy <requirement> by <subject>` (SysML v2 §8.4.17.3). The
// assertion is a requirement usage of its own — it reference-subsets the
// requirement it satisfies and binds that requirement's subject parameter to
// the feature named by `by` — so it carries a verdict the requirement alone
// does not: one about the values that feature actually holds.
type SatisfyAssertion struct {
	// Symbol is the satisfy usage itself, which is anonymous in the usual
	// `assert satisfy r by p;` form.
	Symbol *symbols.Symbol

	// Owner is the element stating the assertion (the enclosing part or
	// package), or nil at the root of a document.
	Owner *symbols.Symbol

	// Requirement is the requirement the assertion satisfies: the target of the
	// usage's reference subsetting. It is nil when the reference names nothing
	// resolvable, and when the assertion declares the requirement itself
	// (`satisfy requirement r by p { ... }`), which states its conditions.
	Requirement *symbols.Symbol

	// RequirementRef is the requirement reference as written, so an unresolved
	// one can be reported by name.
	RequirementRef string

	// Subject is the feature named by `by`, whose values the requirement is
	// evaluated against. It is nil when the assertion names no subject, and
	// when the name resolves to nothing. For a feature chain (`config.child`)
	// it is the chain's last feature.
	Subject *symbols.Symbol

	// SubjectRef is the `by` operand as written, a chain with its dots.
	SubjectRef string

	// SubjectChain is the `by` operand when it is a feature chain, whose object
	// is reached through the objects of the features before its last; nil for a
	// plain name.
	SubjectChain *ast.FeatureChainExpr

	// SubjectChainID is SubjectChain in the model's table, lowered in the scope of Symbol.
	SubjectChainID program.ExprID

	// SubjectExprID is the `by` operand, chain or plain name, in the model's table.
	SubjectExprID program.ExprID

	// SubjectRoot is the feature a chained `by` operand starts from (`config`),
	// and SubjectPath the features walked from its object to the subject's
	// (`child`). Both are empty for a plain name.
	SubjectRoot *symbols.Symbol
	SubjectPath []string

	// Negated is `assert not satisfy ...`: the assertion holds when the
	// requirement is not satisfied.
	Negated bool
}

// AssertedRequirement is the requirement the assertion is about: the one it
// references, or its own usage where the assertion declares the requirement
// (`satisfy requirement r by p { ... }`). It is nil for a reference naming
// nothing resolvable.
func (a *SatisfyAssertion) AssertedRequirement() *symbols.Symbol {
	if a.Requirement != nil {
		return a.Requirement
	}
	if a.Symbol == nil {
		return nil
	}
	if usage, ok := a.Symbol.Decl.(*ast.Usage); ok && usage.DeclaresRequirement {
		return a.Symbol
	}
	return nil
}

// StatingType is the type whose objects an assertion naming no `by` subject is
// about: the definition or usage stating it, each object of which satisfies the
// requirement (SysML v2 §7.20.1, a satisfy with no satisfying feature binds the
// subject to the owner). It is nil for an assertion naming its subject and for
// one stated by a package, which is about no object.
func (a *SatisfyAssertion) StatingType() *symbols.Symbol {
	if a == nil || a.SubjectRef != "" || a.Owner == nil {
		return nil
	}
	switch a.Owner.Decl.(type) {
	case *ast.Definition, *ast.Usage:
		return a.Owner
	}
	return nil
}

// Text writes the assertion as the notation does, each name quoted when it needs
// quoting, so an anonymous one can be named in a verdict. A `satisfy requirement r by p`
// form declares the requirement rather than referencing one, so it is named by the usage itself.
func (a *SatisfyAssertion) Text() string {
	var b strings.Builder
	if a.Negated {
		b.WriteString("not ")
	}
	b.WriteString("satisfy ")
	switch {
	case a.RequirementRef != "":
		b.WriteString(source.QualifiedNameText(a.RequirementRef))
	case a.Symbol != nil && a.Symbol.Named():
		b.WriteString(source.NameText(a.Symbol.Name))
	default:
		b.WriteString("?")
	}
	if a.SubjectRef != "" {
		b.WriteString(" by ")
		if a.SubjectChain != nil {
			b.WriteString(writtenChainText(a.SubjectChain))
		} else {
			b.WriteString(a.subjectText())
		}
	}
	return b.String()
}

// subjectText writes the subject's reference as the notation does. A reference
// that is the subject's qualified name is written from its names, so one
// holding `::` is quoted whole rather than read as a path.
func (a *SatisfyAssertion) subjectText() string {
	if a.Subject != nil {
		if names := symbols.NameChain(a.Subject); strings.Join(names, "::") == a.SubjectRef {
			return source.QualifiedNameOf(names)
		}
	}
	return source.QualifiedNameText(a.SubjectRef)
}

// writtenChainText writes a feature chain as the notation does: each member quoted on
// its own, joined by the dots between members.
func writtenChainText(node ast.Node) string {
	switch n := node.(type) {
	case *ast.FeatureChainExpr:
		return writtenChainText(n.Operand) + "." + qualifiedNameText(n.Member)
	case *ast.FeatureReference:
		return qualifiedNameText(n.Name)
	case *ast.QualifiedName:
		return qualifiedNameText(n)
	}
	return ""
}

// SatisfyAssertionsIn returns the satisfaction assertions stated in scope and,
// recursively, in the scopes nested within it, in declaration order. An
// assertion is anonymous in its usual form, so it is reached through the
// element that states it rather than by name.
func (ctx *Context) SatisfyAssertionsIn(scope *symbols.Scope) []*SatisfyAssertion {
	if scope == nil {
		return nil
	}
	var out []*SatisfyAssertion
	for _, sym := range scopeMemberSymbols(scope) {
		if a := ctx.satisfyAssertionOf(sym); a != nil {
			out = append(out, a)
		}
	}
	for _, child := range scope.Children() {
		out = append(out, ctx.SatisfyAssertionsIn(child)...)
	}
	return out
}

// scopeMemberSymbols returns the symbols declared directly in scope, named ones
// in declaration order followed by the anonymous ones, which is where an
// `assert satisfy ...` lives.
func scopeMemberSymbols(scope *symbols.Scope) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, name := range scope.MemberNames() {
		out = append(out, scope.LookupLocalAll(name)...)
	}
	return append(out, scope.AnonymousMembers()...)
}

// SatisfyAssertionOf returns the assertion sym declares, or an error when sym is
// not a satisfaction assertion. It names the one a `satisfy requirement r by p`
// form declares under a name.
func (ctx *Context) SatisfyAssertionOf(sym *symbols.Symbol) (*SatisfyAssertion, error) {
	a := ctx.satisfyAssertionOf(sym)
	if a == nil {
		return nil, fmt.Errorf("%s: %w", symbolLabel(sym), ErrNotASatisfaction)
	}
	return a, nil
}

// satisfyAssertionOf resolves the assertion sym declares, or nil when sym is not
// a satisfy usage. An objective's `verify r;` is a requirement verification
// (SysML v2 RequirementVerificationMembership), not a satisfaction: the
// verification surfaces report it.
func (ctx *Context) satisfyAssertionOf(sym *symbols.Symbol) *SatisfyAssertion {
	if sym == nil {
		return nil
	}
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || usage.Kind != ast.UsageSatisfy || usage.IsVerifiedRequirement() {
		return nil
	}
	a := &SatisfyAssertion{Symbol: sym, Negated: usage.IsNegated}
	if sym.OwnerScope != nil {
		a.Owner = sym.OwnerScope.Owner()
	}
	for _, rel := range usage.Relationships {
		if rel == nil || rel.Target == nil {
			continue
		}
		switch rel.Kind {
		case ast.RelReferences:
			a.RequirementRef, a.Requirement = ctx.resolveRelationship(sym, rel)
		case ast.RelSubject:
			a.SubjectRef, a.Subject = ctx.resolveRelationship(sym, rel)
			a.SubjectExprID = ctx.model.exprs.Intern(rel.Target, sym.OwnerScope)
			if chain, ok := rel.Target.(*ast.FeatureChainExpr); ok {
				a.SubjectChain = chain
				a.SubjectChainID = a.SubjectExprID
				a.SubjectRoot, a.SubjectPath = ctx.chainRoot(sym, chain)
			}
		}
	}
	return a
}

// resolveRelationship resolves a relationship target of sym, returning the name
// as written and the symbol it denotes, which is nil when it denotes none. A
// feature chain denotes its last feature, resolved through the ones before it.
func (ctx *Context) resolveRelationship(sym *symbols.Symbol, rel *ast.Relationship) (string, *symbols.Symbol) {
	text := targetText(rel.Target)
	if text == "" {
		return "", nil
	}
	target, ok := ctx.resolveTarget(sym.OwnerScope, rel.Target)
	if !ok {
		target = nil
	}
	return text, target
}

// chainRoot resolves the feature a chain starts from in sym's scope, nil when
// it resolves to nothing, with the names of the members walked after it.
func (ctx *Context) chainRoot(sym *symbols.Symbol, chain *ast.FeatureChainExpr) (*symbols.Symbol, []string) {
	if chain.Member == nil {
		return nil, nil
	}
	base, parts := ast.FeatureChainBase(chain)
	path := make([]string, 0, len(parts))
	for _, part := range parts {
		path = append(path, part.Text)
	}
	root, ok := ctx.resolveTarget(sym.OwnerScope, base)
	if !ok {
		root = nil
	}
	return root, path
}

// targetText renders a relationship target as written: a qualified name with
// its `::`, a feature chain with its dots; "" for a node naming nothing.
func targetText(node ast.Node) string {
	chain, ok := node.(*ast.FeatureChainExpr)
	if !ok {
		return qualifiedNameToString(ast.AsQualifiedName(node))
	}
	operand := targetText(chain.Operand)
	member := qualifiedNameToString(chain.Member)
	if operand == "" || member == "" {
		return ""
	}
	return operand + "." + member
}

// EvaluateSatisfaction evaluates a satisfaction assertion against a fresh
// instance of its subject, so that the values the subject declares supply the
// requirement's own.
func (ctx *Context) EvaluateSatisfaction(a *SatisfyAssertion) (bool, error) {
	return ctx.evaluateSatisfactionOn(a, nil)
}

// evaluateSatisfactionOn evaluates a satisfaction assertion against a given
// object as its subject: the requirement's subject parameter is bound to that
// object, so a feature the requirement's conditions reach through the subject
// reads the value that object holds. A nil subject instantiates the feature the
// assertion names with `by`.
//
// A false verdict is returned as a *ViolationError, which unwraps to
// ErrViolated: it is an answer about the model, not a failure to evaluate.
func (ctx *Context) evaluateSatisfactionOn(a *SatisfyAssertion, subject *Instance) (bool, error) {
	result, err := ctx.CheckSatisfactionOn(a, subject)
	return result.Holds, err
}

// CheckSatisfactionOn evaluates a satisfaction assertion as
// evaluateSatisfactionOn does and also reports the object it turned out to be
// about.
func (ctx *Context) CheckSatisfactionOn(a *SatisfyAssertion, subject *Instance) (CheckResult, error) {
	defer ctx.beginRun()()

	if err := ctx.assertsRequirement(a); err != nil {
		return CheckResult{Subject: subject}, err
	}
	// The assertion is evaluated as the requirement usage it is: it inherits the
	// conditions of the requirement it references and the values that
	// requirement binds, plus any it rebinds itself.
	target := a.Symbol

	if subject == nil && a.StatingType() != nil {
		// A type's assertion is about the one object of the type this runtime
		// holds, as any condition the type declares is; several are ambiguous.
		reached, err := ctx.checkSubject("satisfaction", a.Text(), a.Symbol, nil)
		if err != nil {
			return CheckResult{}, err
		}
		subject = reached.instance
	}
	// A `by` denoting data values names no object: the subject is bound to the
	// values the operand evaluates to, read on the object carrying the requirement.
	by := satisfier{}
	if subject == nil && (a.SubjectRef != "" || a.StatingType() != nil) {
		inst, err := ctx.SatisfySubject(a)
		if err != nil {
			return CheckResult{}, err
		}
		subject, by.data = inst, inst == nil
	}
	// The requirement being satisfied chooses the object its conditions read the
	// same way `%requirement` does, so an object holding the carrier nested
	// answers about that nested object rather than about the declaration.
	// An assertion stating its own conditions has no requirement to resolve
	// against, so it resolves against itself.
	return ctx.checkOn(sharedElement(a), "satisfaction", a.Text(), ctx.carryingRequirement(a), subject, func(reached carrier) (CheckResult, error) {
		return ctx.checkSatisfactionOn(a, target, reached, by)
	})
}

// assertsRequirement reports why a asserts no requirement a check could judge, nil when it does.
func (ctx *Context) assertsRequirement(a *SatisfyAssertion) error {
	if a == nil || a.Symbol == nil {
		return ErrNotASatisfaction
	}
	if a.Requirement == nil && a.RequirementRef != "" {
		return fmt.Errorf("%s: %w: %s", a.Text(), ErrNoRequirement, a.RequirementRef)
	}
	if a.Requirement == nil && a.AssertedRequirement() == nil && !ctx.statesAnyCondition(a.Symbol) {
		return fmt.Errorf("%s: %w", a.Text(), ErrNoRequirement)
	}
	return nil
}

// carryingRequirement is the element whose carrier a's conditions are read on: the
// requirement satisfied, or the assertion itself where it states its own conditions.
func (ctx *Context) carryingRequirement(a *SatisfyAssertion) *symbols.Symbol {
	if a.Requirement == nil || (a.SubjectRef == "" && declaringType(a.Symbol) != nil) {
		return a.Symbol
	}
	return a.Requirement
}

// satisfier says a check binds the subject to the data values `by` denotes, not to the
// object it is about: evaluated in the assertion's scope, or read from holder's feature.
type satisfier struct {
	data    bool
	holder  *Instance
	feature string
}

// object is the object the subject is bound to and chains overlay: subject, or none for data.
func (by satisfier) object(subject *Instance) *Instance {
	if by.data {
		return nil
	}
	return subject
}

// checkSatisfactionOfHeld evaluates a, whose `by` denotes data values, against the
// values holder's feature holds: holder is the object the verdict is about.
func (ctx *Context) checkSatisfactionOfHeld(a *SatisfyAssertion, holder *Instance, feature string) (CheckResult, error) {
	defer ctx.beginRun()()
	if err := ctx.assertsRequirement(a); err != nil {
		return CheckResult{Subject: holder}, err
	}
	reached, err := ctx.checkSubject("satisfaction", a.Text(), ctx.carryingRequirement(a), holder)
	if err != nil {
		return CheckResult{}, err
	}
	defer ctx.beginCheckObjects(false)()
	return ctx.checkSatisfactionOn(a, a.Symbol, reached, satisfier{data: true, holder: holder, feature: feature})
}

// ReadInSatisfaction evaluates ref, written in scope, as a's require conditions read it on subject:
// with the requirement's subject and other members bound as checkSatisfactionOn binds them.
func (ctx *Context) ReadInSatisfaction(a *SatisfyAssertion, subject *Instance, scope *symbols.Scope, ref ast.Node) (_ Value, retErr error) {
	return ctx.readInSatisfaction(a, subject, satisfier{}, scope, ref)
}

// readInSatisfaction is ReadInSatisfaction with the subject bound to the data values by names.
func (ctx *Context) readInSatisfaction(a *SatisfyAssertion, subject *Instance, by satisfier, scope *symbols.Scope, ref ast.Node) (_ Value, retErr error) {
	defer ctx.beginRun()()
	if a == nil || a.Symbol == nil {
		return Value{}, ErrNotASatisfaction
	}
	target := a.Symbol
	_, bindings, err := ctx.satisfactionBindings(a, target, subject, by)
	if err != nil {
		return Value{}, err
	}
	undo, err := ctx.overlaySatisfierChains(a, by.object(subject), bindings)
	if err != nil {
		return Value{}, err
	}
	defer func() {
		if undoErr := undo(); undoErr != nil && retErr == nil {
			retErr = undoErr
		}
	}()
	activation, endStep := ctx.beginStep()
	defer endStep()
	ec := NewEvalContextIn(ctx, scope, subject)
	ec.activation = activation
	ec.features = ctx.conditionFeatures(target)
	if f := mapFrame(bindings); f.vars != nil {
		ec.pushFrame(f)
	}
	return ec.Eval(ref)
}

// checkSatisfactionOn is CheckSatisfactionOn evaluated on the object it resolved
// to, named by where it was reached from.
func (ctx *Context) checkSatisfactionOn(a *SatisfyAssertion, target *symbols.Symbol, reached carrier, by satisfier) (_ CheckResult, retErr error) {
	subject := reached.instance

	// Every subject the chain declares names the object `by` supplies, which is
	// what satisfies the requirement (SysML v2 §8.4.17.3); the other values the
	// requirement binds by name are visible to its conditions here too, as they
	// are when the requirement is evaluated directly.
	members, bindings, err := ctx.satisfactionBindings(a, target, subject, by)
	if err != nil {
		return ctx.satisfactionResult(false, subject, reached), err
	}
	undo, err := ctx.overlaySatisfierChains(a, by.object(subject), bindings)
	if err != nil {
		return ctx.satisfactionResult(false, subject, reached), err
	}
	defer func() {
		if undoErr := undo(); undoErr != nil && retErr == nil {
			retErr = fmt.Errorf("%s: %w", a.Text(), undoErr)
		}
	}()

	conds := ctx.conditionsOf(target, members)
	check := conditionCheck{
		sym:  target,
		kind: "satisfaction",
		what: "require condition",
		// The object the assertion checks is the one `by` supplies, so a
		// requirement feature carrying no value of its own reads that object's,
		// the same way `%requirement` on an instance does.
		self:     subject,
		element:  a.Text(),
		bindings: mapFrame(bindings),
		negated:  a.Negated,
		about:    a.AssertedRequirement(),
	}
	verdict, err := ctx.judgeVerdict(check, conds)
	result := ctx.satisfactionResult(verdict.holds, subject, reached)
	result.Vacuous = verdict.vacuous
	return result, err
}

// overlaySatisfierChains installs the chain redefinitions the satisfaction declares on the
// objects it binds, for one check (SysML v2 §7.21.4); undo removes those installs alone.
func (ctx *Context) overlaySatisfierChains(a *SatisfyAssertion, subject *Instance, bindings map[string]Value) (undo func() error, err error) {
	chains := ctx.satisfierChains(a, subject, bindings)
	if len(chains) == 0 {
		return func() error { return nil }, nil
	}
	// The objects a chain walks exist before the overlay, as a condition reading
	// them would make them, so the installs reach them and undo can reinstall them.
	var overlaid []overlaidFeature
	for _, c := range chains {
		walked, err := ctx.materializeBelow(c.object, c.rest)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", a.Text(), err)
		}
		overlaid = append(overlaid, walked...)
	}
	mark := ctx.markJournal()
	ctx.journals++
	for _, c := range chains {
		if err := ctx.refineChildBelow(c.object, c.rest, c.sym); err != nil {
			ctx.journals--
			ctx.rollbackJournal(mark)
			return nil, fmt.Errorf("%s: %w", a.Text(), err)
		}
	}
	end := ctx.markJournal()
	return func() error { return ctx.removeOverlay(mark, end, overlaid) }, nil
}

// overlaidFeature is a feature value a satisfaction's chain walks or ends at, with the
// declaration it had before the overlay.
type overlaidFeature struct {
	inst    *Instance
	fv      *FeatureValue
	feature *EffectiveFeature
}

// removeOverlay reinstalls the declaration each overlaid feature value had, keeping a value
// written since, undoes the tails the overlay carried and closes its journal.
func (ctx *Context) removeOverlay(from, to journalMark, overlaid []overlaidFeature) error {
	var first error
	for i := to.undos - 1; i >= from.undos; i-- {
		ctx.journalUndos[i]()
	}
	for i := len(overlaid) - 1; i >= 0; i-- {
		o := overlaid[i]
		if o.fv.Feature == o.feature {
			continue
		}
		if err := ctx.installFeatureValue(o.inst, o.fv, o.feature); err != nil && first == nil {
			first = err
		}
	}
	ctx.journals--
	if ctx.journals == 0 {
		ctx.journalWrites, ctx.journalUndos = dropFrom(ctx.journalWrites, from.writes), dropFrom(ctx.journalUndos, from.undos)
	}
	return first
}

// materializeBelow reads the features path walks down from inst, so that the objects inst
// owns along it exist, and returns every feature value on the way with its declaration.
func (ctx *Context) materializeBelow(inst *Instance, path []string) ([]overlaidFeature, error) {
	fv := inst.FeatureValues[path[0]]
	if fv == nil || fv.Feature == nil {
		return nil, nil
	}
	walked := []overlaidFeature{{inst: inst, fv: fv, feature: fv.Feature}}
	if len(path) == 1 {
		return walked, nil
	}
	if _, err := inst.materializeFeatureValue(ctx, path[0], nil); err != nil {
		return nil, err
	}
	if !ctx.ownsHeld(fv.Feature) {
		return walked, nil
	}
	for _, el := range standingElements(fv.HeldValue()) {
		id, ok := el.Object()
		if !ok {
			continue
		}
		if child, ok := ctx.instances[id]; ok && child.owner == inst && inst.FeatureValues[child.ownerFeature] == fv {
			below, err := ctx.materializeBelow(child, path[1:])
			if err != nil {
				return nil, err
			}
			walked = append(walked, below...)
		}
	}
	return walked, nil
}

// satisfierChain is a nested redefinition reaching below an object a satisfaction
// check binds: rest is the chain under that object, sym the redefining member.
type satisfierChain struct {
	object *Instance
	rest   []string
	sym    *symbols.Symbol
}

// satisfierChains are the chains the satisfy usage and its member sources declare from the
// satisfying feature or a bound parameter, with the objects they reach, most specific first.
func (ctx *Context) satisfierChains(a *SatisfyAssertion, subject *Instance, bindings map[string]Value) []satisfierChain {
	if a.Symbol == nil {
		return nil
	}
	roots := ctx.satisfierRoots(a, subject, bindings)
	var out []satisfierChain
	seen := make(map[*symbols.Symbol]bool)
	for _, src := range append([]*symbols.Symbol{a.Symbol}, ctx.model.semantics.MemberSources(a.Symbol)...) {
		if src == nil || seen[src] {
			continue
		}
		seen[src] = true
		for _, nr := range ctx.model.semantics.NestedRedefinitionsOf(src) {
			for _, root := range roots {
				if len(nr.Path) <= len(root.path) || !slices.Equal(nr.Path[:len(root.path)], root.path) {
					continue
				}
				for _, obj := range root.objects {
					out = append(out, satisfierChain{object: obj, rest: nr.Path[len(root.path):], sym: nr.Feature})
				}
			}
		}
	}
	return out
}

// satisfierRoot is a feature path a chain declared by the satisfaction can start
// with, and the objects it denotes under the check.
type satisfierRoot struct {
	path    []string
	objects []*Instance
}

// satisfierRoots are the paths a satisfaction's chains can start at: the `by` operand as
// written (`vehicle1`, or `config.child`) reaching the subject, and every bound name.
func (ctx *Context) satisfierRoots(a *SatisfyAssertion, subject *Instance, bindings map[string]Value) []satisfierRoot {
	var roots []satisfierRoot
	if subject == nil {
		// A check about no `by` object overlays only what its bound names reach.
	} else if a.SubjectRoot != nil {
		for _, name := range bindingNames(a.SubjectRoot.Name, a.SubjectRoot.ShortName) {
			roots = append(roots, satisfierRoot{path: append([]string{name}, a.SubjectPath...), objects: []*Instance{subject}})
		}
	} else if a.Subject != nil {
		for _, name := range bindingNames(a.Subject.Name, a.Subject.ShortName) {
			roots = append(roots, satisfierRoot{path: []string{name}, objects: []*Instance{subject}})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(bindings)) {
		var objects []*Instance
		for _, el := range elementsOf(bindings[name]) {
			if id, ok := el.Object(); ok {
				if inst, ok := ctx.instances[id]; ok {
					objects = append(objects, inst)
				}
			}
		}
		if len(objects) > 0 {
			roots = append(roots, satisfierRoot{path: []string{name}, objects: objects})
		}
	}
	return roots
}

// satisfactionBindings are the members of target's requirement chain and the values they
// bind on subject, every subject member naming subject itself, or the data values by names.
func (ctx *Context) satisfactionBindings(a *SatisfyAssertion, target *symbols.Symbol, subject *Instance, by satisfier) ([]scopedMember, map[string]Value, error) {
	members := ctx.chainMembers(target, target.OwnerScope)
	bindings, err := ctx.memberBindingsBy(target, "requirement", a.Text(), members, subject, by.object(subject), frame{}, by)
	return members, bindings, err
}

// satisfactionResult reports a verdict about subject, naming where a resolved
// nested one was reached from. An assertion whose requirement resolved nothing
// is still about the object `by` supplied.
func (ctx *Context) satisfactionResult(holds bool, subject *Instance, reached carrier) CheckResult {
	if reached.instance == nil {
		return CheckResult{Holds: holds, Subject: subject, SubjectRoot: subject}
	}
	return ctx.checkResultOf(holds, reached)
}

// SatisfySubject returns an object of the feature a satisfaction assertion names
// with `by`: the object its requirement is evaluated against when the caller
// supplies none. A plain name is instantiated afresh; a feature chain is read
// as the expression it is, so `config.child` materializes the occurrence
// `config` and answers the object its `child` holds. An assertion naming no
// subject is about the objects of the type stating it: one stated by a usage
// instantiates that usage, while one stated by a definition is about whichever
// objects of it exist (SatisfactionSubjects), so none is made up here.
func (ctx *Context) SatisfySubject(a *SatisfyAssertion) (*Instance, error) {
	if a == nil || a.Symbol == nil {
		return nil, ErrNotASatisfaction
	}
	if typ := a.StatingType(); typ != nil {
		if _, isUsage := typ.Decl.(*ast.Usage); !isUsage {
			return nil, fmt.Errorf("%s: %w: an object of %s is needed", a.Text(), errNoSubject, ctx.QualifiedName(typ))
		}
		inst, err := ctx.Instantiate(typ)
		if err != nil {
			return nil, fmt.Errorf("%s: %w: %w", a.Text(), errNoSubject, err)
		}
		return inst, nil
	}
	if a.Subject == nil {
		return nil, fmt.Errorf("%s: %w: %s", a.Text(), errNoSubject, a.SubjectRef)
	}
	if a.SubjectChain != nil {
		return ctx.chainSubject(a)
	}
	if ctx.holdsDataValues(a.Subject) {
		data, err := ctx.denotesData(a)
		if err != nil {
			return nil, fmt.Errorf("%s: %w: %w", a.Text(), errNoSubject, err)
		}
		if data {
			return nil, nil
		}
	}
	inst, err := ctx.Instantiate(a.Subject)
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %w", a.Text(), errNoSubject, err)
	}
	return inst, nil
}

// SatisfactionSubject is one object a type's assertion is about, and where it was
// reached from: the root object holding it and the features walked down to it,
// the root itself with no path for an object standing on its own.
type SatisfactionSubject struct {
	Object *Instance
	Root   *Instance
	Path   []string
}

// SatisfactionSubjects returns the objects an assertion naming no `by` subject is
// about among roots, the objects the caller holds: every one of the type stating
// it — each object of a declaration instantiated more than once, the ones nested
// in a root, and ones classified by the type since they were made — as
// ValidateObject applies a type's `satisfy r;` to every object of the type. It is
// nil for an assertion naming its subject, or stated by no type.
func (ctx *Context) SatisfactionSubjects(a *SatisfyAssertion, roots []*Instance) []SatisfactionSubject {
	if a.StatingType() == nil {
		return nil
	}
	carriers := ctx.carriersWhere(roots, func(inst *Instance) bool { return ctx.statedOf(a, inst) })
	out := make([]SatisfactionSubject, 0, len(carriers))
	for _, c := range carriers {
		out = append(out, SatisfactionSubject{Object: c.instance, Root: c.root, Path: c.segments})
	}
	return out
}

// statedOf reports whether inst is an object of the type stating a, which names
// no `by` subject: the type itself, or one conforming to it.
func (ctx *Context) statedOf(a *SatisfyAssertion, inst *Instance) bool {
	typ := a.StatingType()
	return typ != nil && ctx.typedBy(inst, typ)
}

// typedBy reports whether inst is an object of typ: typed by it or by a type conforming to it.
func (ctx *Context) typedBy(inst *Instance, typ *symbols.Symbol) bool {
	return slices.ContainsFunc(inst.types(), func(t *symbols.Symbol) bool {
		return sameDeclaration(t, typ) || ctx.modelConforms(t, typ)
	})
}

// chainSubject evaluates a chained `by` operand and returns the one object it denotes,
// nil when it denotes data values, which the check binds the subject to itself.
func (ctx *Context) chainSubject(a *SatisfyAssertion) (*Instance, error) {
	value, err := ctx.satisfierValue(a)
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %w", a.Text(), errNoSubject, err)
	}
	id, ok := value.Object()
	if !ok {
		// Nothing held is no object of a part, and no value yet of a data feature.
		if holdsAnyObject(value) || (certainlyEmpty(value) && !ctx.holdsDataValues(a.Subject)) {
			return nil, fmt.Errorf("%s: %w: %s does not denote one object", a.Text(), errNoSubject, a.SubjectRef)
		}
		return nil, nil
	}
	inst, ok := ctx.Instance(id)
	if !ok {
		return nil, fmt.Errorf("%s: %w: %s denotes object #%d, which no longer exists", a.Text(), errNoSubject, a.SubjectRef, id)
	}
	return inst, nil
}

// satisfierValue evaluates the `by` operand in the assertion's scope, as one run
// bounded by the step budget.
func (ctx *Context) satisfierValue(a *SatisfyAssertion) (Value, error) {
	defer ctx.beginRun()()
	return newEvalContext(ctx, a.Symbol.OwnerScope).reading(ctx.model.exprs).evalPayload(a.SubjectExprID)
}

// holdsAnyObject reports whether val is an object or a collection holding one.
func holdsAnyObject(val Value) bool {
	if _, ok := val.Object(); ok {
		return true
	}
	return slices.ContainsFunc(standingElements(val), func(el Value) bool {
		_, ok := el.Object()
		return ok
	})
}

// denotesData previews the `by` operand: whether it denotes determined values, none an
// object. An attribute holding none is instantiated; a value failing to evaluate is the error.
func (ctx *Context) denotesData(a *SatisfyAssertion) (data bool, err error) {
	_ = ctx.Probe(func() error {
		val, evalErr := ctx.satisfierValue(a)
		switch {
		case errors.Is(evalErr, ErrNoValue):
		case evalErr != nil:
			err = evalErr
		case val.Kind != ValInvalid && val.Kind != ValNull && val.Kind != ValUndetermined:
			data = !certainlyEmpty(val) && !holdsAnyObject(val)
		}
		return evalErr
	})
	return data, err
}

// holdsDataValues reports whether sym is a feature whose values are data, never
// objects: an attribute usage, or a feature (a `ref`) typed by a data type.
func (ctx *Context) holdsDataValues(sym *symbols.Symbol) bool {
	if usage, ok := sym.Decl.(*ast.Usage); ok && usage.Kind == ast.UsageAttribute {
		return true
	}
	model := ctx.model.semantics
	return slices.ContainsFunc(model.FeatureTypeSet(sym), model.IsDataType)
}

// CheckSatisfierBinding reports why the data values a's `by` denotes cannot be bound as
// the requirement's subject on self, as a check of a would; nil when they can.
func (ctx *Context) CheckSatisfierBinding(a *SatisfyAssertion, self *Instance) error {
	defer ctx.beginRun()()
	if a == nil || a.Symbol == nil {
		return ErrNotASatisfaction
	}
	_, _, err := ctx.satisfactionBindings(a, a.Symbol, self, satisfier{data: true})
	return err
}

// declaresConditions reports whether sym's own declaration states any condition,
// which is how a `satisfy requirement r by p { require ... }` form carries one
// without referencing another requirement.
func (ctx *Context) declaresConditions(sym *symbols.Symbol) bool {
	for _, node := range lower.UnwrappedDeclMembers(sym.Decl) {
		if len(ctx.appendConditions(nil, node, nil, true, false, nil)) > 0 {
			return true
		}
	}
	return false
}

// statesAnyCondition reports whether sym declares a condition itself or inherits
// one from a type it specializes (`satisfy requirement r : R by x;` states R's).
func (ctx *Context) statesAnyCondition(sym *symbols.Symbol) bool {
	if ctx.declaresConditions(sym) {
		return true
	}
	for _, sup := range ctx.model.semantics.AllSupertypes(sym) {
		if sup != nil && ctx.declaresConditions(sup) {
			return true
		}
	}
	return false
}

// satisfiedBy is the `by` operand of a satisfy usage, the expression binding its
// subject (SysML v2 §7.21.4); nil for any other element or a satisfy naming none.
func satisfiedBy(sym *symbols.Symbol) ast.Node {
	ends, ok := semantics.SatisfyEndsOf(sym)
	if !ok {
		return nil
	}
	return ends.Satisfier
}

// symbolLabel names a symbol in a message, falling back to its declaration kind
// for an anonymous one.
func symbolLabel(sym *symbols.Symbol) string {
	switch {
	case sym == nil:
		return "<nil>"
	case sym.Named():
		return sym.Name
	default:
		return fmt.Sprintf("anonymous %T", sym.Decl)
	}
}

// bindImplicitSatisfactionSubject holds, on the object of a satisfy usage stating no `by`,
// the owning object as the requirement's subject (SysML v2 §7.21.4), as its result reads it.
func (ctx *Context) bindImplicitSatisfactionSubject(inst, owner *Instance) {
	if owner == nil || implicitSatisfactionSubject(inst.Type, inst) == nil {
		return
	}
	for _, name := range ctx.subjectParameterNames(inst.Type) {
		fv := inst.FeatureValues[name]
		if fv == nil || fv.Value.Kind != ValInvalid || fv.Values.Kind != ValInvalid {
			continue
		}
		// An owner the subject's type or multiplicity refuses is left unbound; the
		// result read and the check report that refusal.
		val := Value{Kind: ValInstance, Instance: owner.ID}
		if ctx.checkDefault(inst, fv, name, &val, admitDeclared) != nil {
			continue
		}
		held, err := ctx.holdDeclared(inst, fv, val)
		if err != nil {
			continue
		}
		if fv.Feature.Scalar() {
			fv.Value = held
		} else {
			fv.Values = held
		}
		fv.Materialized = true
	}
}
