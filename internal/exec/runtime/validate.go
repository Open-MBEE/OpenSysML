package runtime

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ValidationStatus is what checking one assertion on one object decided.
type ValidationStatus int

const (
	// ValidationHolds is the assertion evaluating to true on the object.
	ValidationHolds ValidationStatus = iota
	// ValidationViolated is the model answering the assertion false.
	ValidationViolated
	// ValidationUndecided is an assertion that could not be evaluated.
	ValidationUndecided
)

// String names the status for a report a machine reads.
func (s ValidationStatus) String() string {
	switch s {
	case ValidationHolds:
		return "holds"
	case ValidationViolated:
		return "violated"
	default:
		return "undecided"
	}
}

// AssertionKind is the kind of assertion an object verdict is about.
type AssertionKind string

const (
	AssertionConstraint   AssertionKind = "constraint"
	AssertionRequirement  AssertionKind = "requirement"
	AssertionSatisfaction AssertionKind = "satisfaction"
	// AssertionBinding is a binding connector linking fewer values than its ends hold,
	// which identifies some value of one end with some value of the other.
	AssertionBinding AssertionKind = "binding"
)

// ObjectVerdict is one assertion checked on one object of a validated tree.
type ObjectVerdict struct {
	Kind AssertionKind
	// Element is the asserting element: the constraint, requirement or satisfy usage.
	Element *symbols.Symbol
	// Requirement is the requirement a requirement or satisfaction verdict is
	// about, whose verification cases a caller may report beside it.
	Requirement *symbols.Symbol
	// Text is the assertion as written, so an anonymous one can be named.
	Text string
	// Subject is the object evaluated against and Path the features walked to it
	// from the root, a collection element indexed as wheels[2]; empty for the root.
	Subject *Instance
	Path    []string
	Status  ValidationStatus
	// Err is the violation, or what left the assertion undecided; nil when it holds.
	Err error
}

// ValidationReport is what validating an object and the objects it holds found.
type ValidationReport struct {
	Root     *Instance
	Verdicts []ObjectVerdict
	// Bounded is true when the walk left nesting unreached — deeper than it
	// descends, or past its budget — so the unreached objects are unvalidated.
	Bounded bool
	// Unread are the feature values that could not be read, whose objects went unvalidated.
	Unread []error
}

// Valid reports whether the object is shown valid: it states at least one assertion,
// every assertion holds and every held object was reached.
func (r ValidationReport) Valid() bool {
	return len(r.Verdicts) > 0 && r.Status() == ValidationHolds && r.Complete()
}

// Complete reports whether the walk reached every object the root holds.
func (r ValidationReport) Complete() bool {
	return !r.Bounded && len(r.Unread) == 0
}

// Status is the status the report is judged by: one violation makes the object
// invalid whatever else is undecided, and one undecided assertion leaves it unshown.
func (r ValidationReport) Status() ValidationStatus {
	switch {
	case r.Count(ValidationViolated) > 0:
		return ValidationViolated
	case r.Count(ValidationUndecided) > 0:
		return ValidationUndecided
	}
	return ValidationHolds
}

// Count is how many verdicts have status.
func (r ValidationReport) Count(status ValidationStatus) int {
	n := 0
	for _, v := range r.Verdicts {
		if v.Status == status {
			n++
		}
	}
	return n
}

// validatedObject is one object the walk reached: its path from the root (a
// collection element indexed) the first time, and every feature it was read through.
type validatedObject struct {
	inst     *Instance
	path     []string
	holdings []holding
	// holdersFound records that holders of a root above the walk were found.
	holdersFound bool
}

// holding is one feature an object was read through, by name and declaration,
// on the object holding it; a shared object has one per feature.
type holding struct {
	parent  *validatedObject
	name    string
	through *symbols.Symbol
	owner   *symbols.Symbol
}

// validationWalk collects the objects an object holds, depth first, under the
// bounds a materialization walk uses.
type validationWalk struct {
	ctx     *Context
	onPath  map[*symbols.Symbol]bool
	visited map[int64]*validatedObject
	read    map[*FeatureValue]bool
	budget  int
	bounded bool
	unread  []error
	objects []*validatedObject
}

// RequireObject is ErrNotAnObject unless sym has objects to validate: a definition
// or usage that is neither a namespace nor a data value (attribute, enumeration).
func RequireObject(sym *symbols.Symbol) error {
	switch sym.Kind {
	case symbols.SymbolAttributeDef, symbols.SymbolAttributeUsage, symbols.SymbolReferenceUsage,
		symbols.SymbolEnumerationDef, symbols.SymbolEnumerationUsage,
		symbols.SymbolConnectorEnd, symbols.SymbolCrossFeature, symbols.SymbolMultiplicity:
		return notAnObject(sym)
	}
	if sym.Kind.IsDefinition() || sym.IsFeature() {
		return nil
	}
	return notAnObject(sym)
}

func notAnObject(sym *symbols.Symbol) error {
	kind := sym.Notation()
	return fmt.Errorf("%w: %s is %s %s, which has no object to validate", ErrNotAnObject, sym.Name, diag.IndefiniteArticle(kind), kind)
}

// ValidateObject checks every assertion about root and the objects it holds or references:
// asserted constraints, carried requirements, and satisfactions (in scopes or the types).
func (ctx *Context) ValidateObject(root *Instance, scopes []*symbols.Scope) (ValidationReport, error) {
	return ctx.validateObjectWithin(root, scopes, maxMaterializeBudget)
}

// validateObjectWithin is ValidateObject with room for budget feature reads and
// objects reached beyond the root.
func (ctx *Context) validateObjectWithin(root *Instance, scopes []*symbols.Scope, budget int) (ValidationReport, error) {
	if root == nil {
		return ValidationReport{}, errors.New("validate: no object")
	}
	if err := ctx.checkNotDestroyed(root); err != nil {
		return ValidationReport{Root: root}, err
	}
	w := ctx.walkHeldObjects(root, budget)
	report := ValidationReport{Root: root, Bounded: w.bounded, Unread: w.unread}
	// Objects of one shape reading only declared values share one verdict.
	defer ctx.ShareVerdicts()()
	// Every object's carried assertions are read first, since a satisfaction one
	// states may be about any object of the tree; verdicts then go out object by object.
	carried := make([][]ObjectVerdict, len(w.objects))
	position := make(map[int64]int, len(w.objects))
	var stated []*SatisfyAssertion
	for i, obj := range w.objects {
		var assertions []*SatisfyAssertion
		carried[i], assertions = ctx.carriedVerdicts(obj)
		stated = append(stated, assertions...)
		position[obj.inst.ID] = i
	}
	for _, scope := range scopes {
		stated = append(stated, ctx.SatisfyAssertionsIn(scope)...)
	}
	stated = distinctAssertions(stated)
	// A satisfaction resolving below the object `by` names is about that nested
	// object, so it is filed with the object it turned out to be about.
	satisfied := make([][]ObjectVerdict, len(w.objects))
	decided := map[satisfactionKey]bool{}
	for i, obj := range w.objects {
		for _, v := range ctx.satisfactionVerdicts(obj, stated) {
			key := satisfactionKey{declarationKeyOf(v.Element), v.Subject.ID}
			if decided[key] {
				continue
			}
			decided[key] = true
			at := i
			if j, ok := position[v.Subject.ID]; ok {
				at = j
			}
			satisfied[at] = append(satisfied[at], v)
		}
	}
	for i := range w.objects {
		report.Verdicts = append(report.Verdicts, carried[i]...)
		report.Verdicts = append(report.Verdicts, satisfied[i]...)
	}
	return report, nil
}

// satisfactionKey is one assertion decided about one object, so an assertion
// resolving to the same nested object from two holders is reported once.
type satisfactionKey struct {
	assertion declarationKey
	subject   int64
}

// distinctAssertions keeps the first of each assertion, so one stated by a type
// and again in a scope is checked once, whichever scope tree each symbol is from.
func distinctAssertions(assertions []*SatisfyAssertion) []*SatisfyAssertion {
	var out []*SatisfyAssertion
	seen := map[declarationKey]bool{}
	for _, a := range assertions {
		if a == nil || a.Symbol == nil {
			continue
		}
		key := declarationKeyOf(a.Symbol)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, a)
	}
	return out
}

// declarationKey identifies a declaration the way sameDeclaration compares
// symbols: by its node when it has one, otherwise by the symbol itself.
type declarationKey struct {
	decl   ast.Node
	symbol *symbols.Symbol
}

func declarationKeyOf(sym *symbols.Symbol) declarationKey {
	if sym.Decl != nil {
		return declarationKey{decl: sym.Decl}
	}
	return declarationKey{symbol: sym}
}

// walkHeldObjects reaches the objects root holds or references, directly or through them, with
// room for budget feature reads and objects reached beyond the root.
func (ctx *Context) walkHeldObjects(root *Instance, budget int) *validationWalk {
	obj := &validatedObject{inst: root}
	w := &validationWalk{
		ctx:     ctx,
		onPath:  map[*symbols.Symbol]bool{root.Type: true},
		visited: map[int64]*validatedObject{root.ID: obj},
		read:    map[*FeatureValue]bool{},
		budget:  budget,
	}
	w.walk(obj, 0)
	return w
}

func (w *validationWalk) walk(obj *validatedObject, depth int) {
	w.objects = append(w.objects, obj)
	inst := obj.inst
	if w.ctx.checkNotDestroyed(inst) != nil {
		return
	}
	w.unread = append(w.unread, w.unheldObjects(obj)...)
	for _, of := range w.ctx.FeaturesOfObject(inst) {
		feat := of.Feature
		if of.Name == "" || !w.ctx.reachesObjects(feat) {
			continue
		}
		// A part of a type being expanded above, or deeper than the walk descends,
		// is cut only where reading it would begin objects of its own.
		if w.cuts(inst, of, depth, map[string]bool{}) {
			w.bounded = true
			continue
		}
		if shared := inst.FeatureValues[of.Name]; shared != nil {
			if w.read[shared] {
				continue
			}
			w.read[shared] = true
		}
		// The budget is charged per read and per object reached, and checked only
		// where the walk would spend it, so what was reached is validated whole.
		if w.budget <= 0 {
			w.bounded = true
			return
		}
		w.budget--
		fv, err := inst.GetFeatureValue(w.ctx, of.Name)
		if err != nil {
			// Plain data is not read, so neither is a value that may be plain data and cannot be read.
			if !w.ctx.statesUnreadPlainData(inst, feat) {
				w.unread = append(w.unread, fmt.Errorf("%s: %w", strings.Join(append(obj.path, of.Name), "."), err))
			}
			continue
		}
		for _, child := range w.heldChildren(inst, of.Name, fv) {
			held := holding{parent: obj, name: of.Name, through: feat.Symbol, owner: feat.OwnerType}
			if !w.reach(obj, child, held, depth) {
				return
			}
		}
	}
	// A connector declared without a name is owned under no feature, and what its
	// type asserts holds of it all the same.
	for _, owned := range inst.ownedConnections(w.ctx) {
		at := strings.Join(append(append([]string(nil), obj.path...), "(unnamed "+owned.member.Notation()+")"), ".")
		count, open := w.unnamedCount(owned.member)
		switch {
		case open != "":
			w.unread = append(w.unread, fmt.Errorf("%s: %s", at, open))
			continue
		case count == 0:
			continue
		}
		// One nested in its own type, or deeper than the walk descends, is cut where
		// reaching it would make an object.
		if !owned.made() {
			if depth >= maxMaterializeDepth || w.expanding(owned.member) {
				w.bounded = true
				continue
			}
			if w.budget <= 0 {
				w.bounded = true
				return
			}
		}
		conn, err := owned.object(w.ctx)
		if err != nil {
			w.unread = append(w.unread, fmt.Errorf("%s: %w", at, err))
			continue
		}
		child := heldChild{&validatedObject{inst: conn}, "(unnamed " + owned.member.Notation() + ")"}
		if !w.reach(obj, child, holding{parent: obj, through: conn.Type, owner: inst.Type}, depth) {
			return
		}
	}
}

// expanding reports whether an object of member's declaration is being walked above.
func (w *validationWalk) expanding(member *symbols.Symbol) bool {
	for typ := range w.onPath {
		if sameDeclaration(typ, member) {
			return true
		}
	}
	return false
}

// unnamedCount is how many objects an unnamed connection of an object is: one, none
// where it states [0] or takes the name of a feature it redefines, which holds it; open
// says why a multiplicity fixing any other count leaves objects the walk cannot reach.
func (w *validationWalk) unnamedCount(member *symbols.Symbol) (count int, open string) {
	sem := w.ctx.model.semantics
	usage := member.Decl.(*ast.Usage)
	named := false
	if member.OwnerScope != nil {
		member.OwnerScope.ForEachMember(func(declared *symbols.Symbol) bool {
			if declared.Decl != member.Decl {
				return true
			}
			_, named = sem.EffectiveNamed(declared)
			return false
		})
	}
	if named {
		return 0, ""
	}
	if usage.Multiplicity == nil {
		return 1, ""
	}
	mult, ok := sem.RangeIn(member.OwnerScope, usage.Multiplicity)
	if n, exact := mult.Exactly(); ok && exact && n <= 1 {
		return int(n), ""
	}
	return 0, "its multiplicity fixes no one object, and no feature of the object holds it"
}

// reach walks child, an object obj holds as held, unless the walk already reached it;
// false once the budget is spent.
func (w *validationWalk) reach(obj *validatedObject, child heldChild, held holding, depth int) bool {
	if reached, ok := w.visited[child.inst.ID]; ok {
		reached.holdings = append(reached.holdings, held)
		return true
	}
	if w.budget <= 0 {
		w.bounded = true
		return false
	}
	w.budget--
	reached := child.validatedObject
	w.visited[reached.inst.ID] = reached
	reached.holdings = []holding{held}
	reached.path = append(append([]string(nil), obj.path...), child.segment)
	w.onPath[reached.inst.Type] = true
	w.walk(reached, depth+1)
	delete(w.onPath, reached.inst.Type)
	return true
}

// unheldObjects are the unnamed parts, items, occurrences and ports obj's type declares
// or inherits: no feature of the object holds one, so what is asserted about it went
// unvalidated. An unnamed connector is no such object: the walk reaches it as owned.
func (w *validationWalk) unheldObjects(obj *validatedObject) []error {
	sem := w.ctx.model.semantics
	typ := obj.inst.Type
	var unheld []error
	for _, src := range append([]*symbols.Symbol{typ}, sem.MemberSources(typ)...) {
		if src == nil || src.Scope == nil {
			continue
		}
		src.Scope.ForEachAnonymousMember(func(member *symbols.Symbol) bool {
			usage, ok := member.Decl.(*ast.Usage)
			if _, named := sem.EffectiveNamed(member); ok && !named && !member.Implied() && heldUsage(usage.Kind) {
				at := strings.Join(append(append([]string(nil), obj.path...), "an unnamed "+member.Notation()), ".")
				unheld = append(unheld, fmt.Errorf("%s: no feature of the object holds it", at))
			}
			return true
		})
	}
	return unheld
}

// heldUsage reports whether kind declares objects a feature of their owner holds.
func heldUsage(kind ast.UsageKind) bool {
	switch kind {
	case ast.UsagePart, ast.UsageItem, ast.UsageOccurrence, ast.UsageIndividual, ast.UsagePort:
		return true
	}
	return false
}

// cuts reports whether reading of on inst would begin objects of a type being
// expanded above, or deeper than the walk descends: through of itself, or through a
// feature subsetting it, which a read of the collection reads in turn.
func (w *validationWalk) cuts(inst *Instance, of ObjectFeature, depth int, seen map[string]bool) bool {
	if seen[of.Name] {
		return false
	}
	seen[of.Name] = true
	if held := w.ctx.CompositeTypeOf(of.Feature); held != nil && (depth >= maxMaterializeDepth || w.onPath[held]) && w.makesObjects(inst, of) {
		return true
	}
	if fv := inst.FeatureValues[of.Name]; fv != nil && fv.Materialized {
		return false
	}
	for _, feat := range w.ctx.subsettingFeaturesOf(inst, of.Name) {
		sub := feat
		if w.ctx.reachesObjects(&sub) && w.cuts(inst, ObjectFeature{Name: sub.Name, Feature: &sub}, depth, seen) {
			return true
		}
	}
	return false
}

// makesObjects reports whether reading a composite feature would materialize
// objects of its own: it is unread, and its lower bound or its body demands one.
func (w *validationWalk) makesObjects(inst *Instance, of ObjectFeature) bool {
	if fv := inst.FeatureValues[of.Name]; fv != nil && fv.Materialized {
		return false
	}
	lower := of.Feature.Multiplicity.Lower
	return !lower.Known || lower.Infinite || lower.Value > 0 || w.ctx.bodyBindsAFeature(of.Feature)
}

// heldChild is an object a feature value holds and the segment naming it there:
// the feature's name, indexed for a collection's element.
type heldChild struct {
	*validatedObject
	segment string
}

// heldChildren lists the objects a feature value holds, each under its segment.
func (w *validationWalk) heldChildren(holder *Instance, feature string, fv *FeatureValue) []heldChild {
	var out []heldChild
	named := w.ctx.segmenter(holder)
	reach := func(val Value, i int) {
		id, ok := val.Object()
		if !ok || w.ctx.HoldsNoValue(val) {
			return
		}
		if child, ok := w.ctx.Instance(id); ok {
			segment, _ := named.segment(feature, id, i)
			out = append(out, heldChild{&validatedObject{inst: child}, segment})
		}
	}
	if fv.Values.Kind == ValInvalid {
		reach(fv.Value, -1)
		return out
	}
	segment := source.NameText(feature)
	var elements []Value
	switch fv.Values.Kind {
	case ValSequence:
		if fv.Values.Sequence() != nil {
			// Plain data beside the objects is passed over, so it does not count against the budget.
			plain := 0
			for _, val := range listedElements(fv.Values) {
				if _, ok := val.Object(); !ok {
					plain++
				}
			}
			held, cut, err := w.ctx.heldUpTo(fv.Values, w.budget+1+plain)
			if err != nil {
				w.unread = append(w.unread, fmt.Errorf("%s: %w", segment, err))
			}
			w.bounded = w.bounded || cut
			elements = held
		}
	case ValSet:
		if fv.Values.Set() != nil {
			elements = fv.Values.Set().Elements()
		}
	}
	for i, val := range elements {
		reach(val, i)
	}
	return out
}

// carriedVerdicts checks each assertion declaration the object's types state about it once, inherited
// ones included and masked named ones left out; satisfaction assertions are returned for the subject search.
func (ctx *Context) carriedVerdicts(obj *validatedObject) ([]ObjectVerdict, []*SatisfyAssertion) {
	var verdicts []ObjectVerdict
	var stated []*SatisfyAssertion
	seen := map[*ast.Usage]bool{}
	for _, typ := range obj.inst.types() {
		typeVerdicts, typeStated := ctx.carriedVerdictsOf(typ, obj, seen)
		verdicts = append(verdicts, typeVerdicts...)
		stated = append(stated, typeStated...)
	}
	verdicts = append(verdicts, ctx.bindingVerdicts(obj)...)
	return verdicts, stated
}

// boundEnds identifies a binding by where it was written and the features it binds: one
// declaration a connector definition owns binds different features through each
// connector usage of the definition, and each is checked.
type boundEnds struct {
	doc  string
	at   source.Span
	ends string
}

func boundEndsOf(binding lower.Binding) boundEnds {
	paths := make([]string, len(binding.Ends))
	for i, end := range binding.Ends {
		for _, hop := range end.Via {
			paths[i] += fmt.Sprintf("%s%p.", hop.Feature, hop.Anonymous)
		}
		paths[i] += end.Path
	}
	return boundEnds{doc: binding.Origin.Doc, at: binding.Origin.Span, ends: strings.Join(paths, "\x00")}
}

// bindingVerdicts checks every constraining binding the object's types carry: one the
// runtime applies as an identity of its ends needs no verdict, one it cannot is checked.
func (ctx *Context) bindingVerdicts(obj *validatedObject) []ObjectVerdict {
	var verdicts []ObjectVerdict
	seen := map[boundEnds]bool{}
	for _, typ := range obj.inst.types() {
		for _, binding := range ctx.objectBindings(typ) {
			if !binding.Written() || ctx.bindingLinksNothing(binding) {
				continue
			}
			key := boundEndsOf(binding)
			if seen[key] {
				continue
			}
			seen[key] = true
			sym := binding.Sym
			// The library spells a check's assertion `binding result = trueValue`
			// (Performances::trueEvaluations); the verdict on the check itself decides it.
			if ctx.libraryDeclared(binding.Scope.Owner()) && bindsResult(binding) {
				continue
			}
			constrains, err := ctx.constrainingBinding(obj.inst, binding)
			if err == nil && !constrains {
				continue
			}
			var result CheckResult
			// A binding whose end the object cannot resolve is undecided, not absent.
			if err == nil {
				result, err = ctx.CheckBindingOn(binding, obj.inst)
			}
			verdicts = append(verdicts, ctx.objectVerdict(AssertionBinding, sym, ctx.bindingText(binding), obj, result, err))
		}
	}
	return verdicts
}

// bindsResult reports whether a binding has the holder's own `result` as an end.
func bindsResult(binding lower.Binding) bool {
	for _, end := range binding.Ends {
		if end.Path == "result" && len(end.Via) == 0 {
			return true
		}
	}
	return false
}

// Asserted is one assertion a type states about every object of it: an
// asserted or invariant constraint, a requirement it carries, or a satisfy usage.
type Asserted struct {
	Kind AssertionKind
	// Symbol is the asserting usage and Scope the scope its conditions resolve in.
	Symbol *symbols.Symbol
	Scope  *symbols.Scope
	// Text is the assertion as written, so an anonymous one can be named.
	Text  string
	usage *ast.Usage
}

// AssertionsOf lists the assertions typ states about its objects, inherited ones
// first, a named one a closer member shadows or redefines left out: the same
// collection validating an object of typ checks. scope stands in for typ's own.
func (ctx *Context) AssertionsOf(typ *symbols.Symbol, scope *symbols.Scope) []Asserted {
	if typ == nil {
		return nil
	}
	if scope == nil {
		scope = typ.OwnerScope
	}
	var out []Asserted
	var effective map[*symbols.Symbol]bool
	for _, member := range ctx.chainMembers(typ, scope) {
		usage, ok := member.node.(*ast.Usage)
		if !ok {
			continue
		}
		kind, asserted := assertionKindOf(usage)
		if !asserted {
			continue
		}
		sym := memberSymbol(member.scope, member.node)
		if sym == nil {
			continue
		}
		if sym.Named() {
			if effective == nil {
				effective = ctx.effectiveMembers(typ)
			}
			if !effective[sym] {
				continue
			}
		}
		out = append(out, Asserted{Kind: kind, Symbol: sym, Scope: member.scope, Text: assertionText(usage, sym), usage: usage})
	}
	return out
}

// carriedVerdictsOf checks the assertions one type of the object states about it,
// skipping those seen through an earlier type and recording the ones it checks.
func (ctx *Context) carriedVerdictsOf(typ *symbols.Symbol, obj *validatedObject, seen map[*ast.Usage]bool) ([]ObjectVerdict, []*SatisfyAssertion) {
	var verdicts []ObjectVerdict
	var stated []*SatisfyAssertion
	for _, a := range ctx.AssertionsOf(typ, typ.OwnerScope) {
		if seen[a.usage] {
			continue
		}
		seen[a.usage] = true
		switch a.Kind {
		case AssertionSatisfaction:
			if sa := ctx.satisfyAssertionOf(a.Symbol); sa != nil {
				stated = append(stated, sa)
			}
		case AssertionConstraint:
			result, err := ctx.CheckConstraintOn(a.Symbol, a.Scope, obj.inst)
			verdicts = append(verdicts, ctx.objectVerdict(a.Kind, a.Symbol, a.Text, obj, result, err))
		case AssertionRequirement:
			result, err := ctx.CheckRequirementOn(a.Symbol, a.Scope, obj.inst)
			v := ctx.objectVerdict(a.Kind, a.Symbol, a.Text, obj, result, err)
			v.Requirement = a.Symbol
			verdicts = append(verdicts, v)
		}
	}
	return verdicts, stated
}

// assertionKindOf classifies a member asserting something about the object carrying
// it; an unasserted constraint usage is checked by name only, an assumed one never.
func assertionKindOf(usage *ast.Usage) (AssertionKind, bool) {
	switch usage.Kind {
	case ast.UsageConstraint:
		keyword := usage.PrefixKeyword
		if keyword == "" {
			keyword = usage.Keyword
		}
		switch keyword {
		case "assert", "inv":
			return AssertionConstraint, true
		}
		return "", false
	case ast.UsageRequirement:
		return AssertionRequirement, true
	case ast.UsageSatisfy:
		return AssertionSatisfaction, true
	default:
		return "", false
	}
}

// assertionText spells an asserting usage as written: its keywords and any name.
func assertionText(usage *ast.Usage, sym *symbols.Symbol) string {
	var parts []string
	if usage.PrefixKeyword != "" {
		parts = append(parts, usage.PrefixKeyword)
	}
	if usage.IsNegated {
		parts = append(parts, "not")
	}
	if usage.Keyword != "" {
		parts = append(parts, usage.Keyword)
	}
	if sym != nil && sym.Named() {
		parts = append(parts, source.NameText(sym.Name))
	}
	return strings.Join(parts, " ")
}

// satisfactionVerdicts checks each assertion obj is the subject of against it,
// in the order the assertions were stated.
func (ctx *Context) satisfactionVerdicts(obj *validatedObject, assertions []*SatisfyAssertion) []ObjectVerdict {
	var verdicts []ObjectVerdict
	for _, a := range assertions {
		var result CheckResult
		var err error
		if feature, ok := ctx.holdsSatisfier(a, obj); ok {
			result, err = ctx.checkSatisfactionOfHeld(a, obj.inst, feature)
		} else if ctx.subjectOf(a, obj) {
			result, err = ctx.CheckSatisfactionOn(a, obj.inst)
		} else {
			continue
		}
		v := ctx.objectVerdict(AssertionSatisfaction, a.Symbol, a.Text(), obj, result, err)
		v.Requirement = a.AssertedRequirement()
		verdicts = append(verdicts, v)
	}
	return verdicts
}

// holdsSatisfier reports the feature of obj whose data values an assertion's `by` names:
// an attribute of obj's type, or the last feature of a chain reaching obj from its root.
func (ctx *Context) holdsSatisfier(a *SatisfyAssertion, obj *validatedObject) (string, bool) {
	if a.Subject == nil || !ctx.holdsDataValues(a.Subject) {
		return "", false
	}
	feature := a.Subject.Name
	if a.SubjectChain == nil {
		owner := declaringType(a.Subject)
		if owner == nil || !ctx.typedBy(obj.inst, owner) {
			return "", false
		}
	} else {
		n := len(a.SubjectPath)
		if a.SubjectRoot == nil || n == 0 || !ctx.reachedBy(obj, a.SubjectPath[:n-1], a.SubjectRoot) {
			return "", false
		}
	}
	// A read that fails is the check's to report, on the holder.
	if fv, err := obj.inst.GetFeatureValue(ctx, feature); err == nil && holdsAnyObject(fv.HeldValue()) {
		return "", false
	}
	return feature, true
}

// subjectOf reports whether obj is what an assertion's `by` names — an object of that
// feature, or one a chain reaches from its root — or, with no `by`, an object of the type stating it.
func (ctx *Context) subjectOf(a *SatisfyAssertion, obj *validatedObject) bool {
	if a.SubjectRef == "" {
		return ctx.statedOf(a, obj.inst)
	}
	if a.Subject == nil {
		return false
	}
	if a.SubjectChain == nil {
		return ctx.occursAs(obj, a.Subject)
	}
	return a.SubjectRoot != nil && ctx.reachedBy(obj, a.SubjectPath, a.SubjectRoot)
}

// reachedBy reports whether some chain of holdings named path leads up from obj
// to an object of root, trying every feature a shared object is held through.
func (ctx *Context) reachedBy(obj *validatedObject, path []string, root *symbols.Symbol) bool {
	if len(path) == 0 {
		return ctx.occursAs(obj, root)
	}
	// A validated root is held from above the walk, whatever references reached it within;
	// until a holder is found, look again, as checking an assertion may have made one.
	if len(obj.path) == 0 && !obj.holdersFound {
		holders := ctx.holdersOf(obj.inst)
		obj.holdings = append(obj.holdings, holders...)
		obj.holdersFound = len(holders) > 0
	}
	last := path[len(path)-1]
	for _, h := range obj.holdings {
		if h.name == last && ctx.reachedBy(h.parent, path[:len(path)-1], root) {
			return true
		}
	}
	return false
}

// holdersOf finds the features whose values hold inst, so a chain can be walked
// above a nested validated root.
func (ctx *Context) holdersOf(inst *Instance) []holding {
	ids := make([]int64, 0, len(ctx.instances))
	for id := range ctx.instances {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var out []holding
	for _, id := range ids {
		candidate := ctx.instances[id]
		if candidate == nil || candidate == inst {
			continue
		}
		var holder *validatedObject
		for _, of := range ctx.FeaturesOfObject(candidate) {
			fv := candidate.FeatureValues[of.Name]
			if of.Name == "" || fv == nil || !slices.Contains(heldObjects(fv.HeldValue()), inst.ID) {
				continue
			}
			if holder == nil {
				holder = &validatedObject{inst: candidate}
			}
			out = append(out, holding{parent: holder, name: of.Name, through: of.Feature.Symbol, owner: of.Feature.OwnerType})
		}
	}
	return out
}

// occursAs reports whether obj is an object of sym: typed by it, or held by a
// feature declaring or redefining it.
func (ctx *Context) occursAs(obj *validatedObject, sym *symbols.Symbol) bool {
	declares := func(s *symbols.Symbol) bool { return sameDeclaration(s, sym) }
	if slices.ContainsFunc(obj.inst.types(), declares) {
		return true
	}
	for _, h := range obj.holdings {
		if declares(h.through) || slices.ContainsFunc(ctx.redefinedFeatures(h.through, h.owner), declares) {
			return true
		}
	}
	return false
}

// sameDeclaration reports whether two symbols stand for one declaration: one symbol,
// or the symbols two scope trees (an index's and a document's) built for one node.
func sameDeclaration(a, b *symbols.Symbol) bool {
	if a == b {
		return a != nil
	}
	return a != nil && b != nil && a.Decl != nil && a.Decl == b.Decl
}

// objectVerdict reports what a check on obj decided, about a nested object when
// the check resolved to one.
func (ctx *Context) objectVerdict(kind AssertionKind, sym *symbols.Symbol, text string, obj *validatedObject, result CheckResult, err error) ObjectVerdict {
	v := ObjectVerdict{Kind: kind, Element: sym, Text: text, Subject: obj.inst, Path: obj.path, Err: err}
	switch {
	case err == nil && result.Holds:
		v.Status = ValidationHolds
	case err == nil || isViolation(err):
		v.Status = ValidationViolated
	default:
		v.Status = ValidationUndecided
	}
	if result.Subject != nil && result.Subject != obj.inst && result.SubjectRoot == obj.inst {
		v.Subject = result.Subject
		v.Path = append(append([]string(nil), obj.path...), result.SubjectPath...)
	}
	return v
}

// isViolation reports whether err is the model answering false, not a failure to evaluate.
func isViolation(err error) bool {
	var violation *ViolationError
	return errors.As(err, &violation) || errors.Is(err, ErrViolated)
}

// SubjectMembersOf are the subject members requirement declares or inherits: what
// a satisfaction binds to the object `by` names.
func (ctx *Context) SubjectMembersOf(requirement *symbols.Symbol) []*symbols.Symbol {
	if requirement == nil {
		return nil
	}
	var out []*symbols.Symbol
	for _, member := range ctx.chainMembers(requirement, requirement.OwnerScope) {
		switch node := member.node.(type) {
		case *ast.SubjectMember:
		case *ast.Usage:
			if node.Kind != ast.UsageSubject {
				continue
			}
		default:
			continue
		}
		if sym := memberSymbol(member.scope, member.node); sym != nil {
			out = append(out, sym)
		}
	}
	return out
}

// HeldFeature is an object-holding feature the model declares on an element,
// with what else may state assertions its objects carry: the feature's composite
// type, and the variants of the feature or of that type, each applying only to
// an object of the variant the feature selects.
type HeldFeature struct {
	Feature   EffectiveFeature
	Composite *symbols.Symbol
	Variants  []*symbols.Symbol
}

// HeldObjectDepth is how many objects deep validating an object reaches: a
// feature held deeper is cut, as materializing it would be.
const HeldObjectDepth = maxMaterializeDepth

// HeldFeatures lists the object-holding features of typ the model declares,
// library-declared ones left out, each with the elements whose assertions an
// object it holds carries besides the feature's own: what validating an object
// of typ checks object by object (ValidateObject).
func (ctx *Context) HeldFeatures(typ *symbols.Symbol) []HeldFeature {
	var out []HeldFeature
	for _, feat := range ctx.FeaturesOf(typ) {
		feature := feat
		if feature.Name == "" || feature.Symbol == nil || !holdsObjects(&feature) || ctx.libraryDeclared(feature.Symbol) {
			continue
		}
		held := HeldFeature{Feature: feature, Composite: ctx.CompositeTypeOf(&feature)}
		held.Variants = append(held.Variants, ctx.model.semantics.VariantsOf(feature.Symbol)...)
		if held.Composite != nil {
			held.Variants = append(held.Variants, ctx.model.semantics.VariantsOf(held.Composite)...)
		}
		out = append(out, held)
	}
	return out
}
