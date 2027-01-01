package solve

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// reference translates a name or a feature chain: an enumeration literal or a
// variant becomes a value of its finite sort, and a scalar-valued feature becomes
// a variable standing for the values it may take.
func (t *translator) reference(node *lower.ExprEntry, scope *symbols.Scope) (*Term, error) {
	segments, ok := node.Segments()
	if !ok || len(segments) == 0 {
		return nil, t.refuse(node, "reference", "it names nothing this translation can ground")
	}
	chain, err := t.resolvePath(node, scope, segments)
	if err != nil {
		return nil, err
	}
	target := chain[len(chain)-1]
	if sort, value, ok := t.valueOf(target); ok {
		return ValueTerm(sort, value), nil
	}
	return t.variableOf(node, scope, chain, segments)
}

// msgReferencePrefix names the reference a refusal is about.
const msgReferencePrefix = "reference `"

// resolvePath resolves the names a reference steps through, the same way the
// evaluator resolves them: the first as an effective feature of the element the
// conditions are stated by, else in scope, each further one as a member or a
// variant of what the previous named.
func (t *translator) resolvePath(node *lower.ExprEntry, scope *symbols.Scope, segments []string) ([]*symbols.Symbol, error) {
	if len(segments) == 0 {
		return nil, t.refuse(node, "reference", "it names nothing this translation can ground")
	}
	if scope == nil {
		return nil, t.refuse(node, msgReferencePrefix+joinPath(segments)+"`", "it is written in no scope")
	}
	resolver := t.ctx.Resolver()
	sym, chain, ok := t.resolveHead(scope, segments[0])
	if !ok {
		// A qualified name may name a package member or a library element.
		if whole, found := resolver.ResolveSegments(scope, segments...); found {
			return []*symbols.Symbol{whole}, nil
		}
		return nil, t.refuse(node, msgReferencePrefix+joinPath(segments)+"`", "it resolves to nothing")
	}
	if by, bound := t.subjects[sym]; bound {
		// A requirement's subject is the object `by` names (SysML v2 §7.21), or
		// the stating element's own object when there is no `by`.
		if len(by) == 0 {
			if len(segments) == 1 {
				return nil, t.refuse(node, msgReferencePrefix+joinPath(segments)+"`", "it names the object the requirement is about rather than a value of it")
			}
			if t.performer != nil {
				return t.performerPath(node, segments)
			}
			return t.resolvePath(node, scope, segments[1:])
		}
		chain = append(chain, by[:len(by)-1]...)
		sym = by[len(by)-1]
	}
	return t.memberPath(node, segments, append(chain, sym), segments[1:])
}

// resolveHead resolves the first name of a reference and the chain it is read
// through: a member of the objective being translated, then of its stage, then
// a feature of the stating element, then a name in scope.
func (t *translator) resolveHead(scope *symbols.Scope, name string) (*symbols.Symbol, []*symbols.Symbol, bool) {
	// A member the objective being translated owns or inherits shadows the case's
	// and is read through it, so two objectives' `best` are two values.
	if sym, ok := t.localTo(t.within, scope, name); ok {
		return sym, nil, true
	}
	if sym, ok := t.model.LookupMember(t.within, name); ok {
		// A nested objective's member is read through its stage too, as the
		// stage's own conditions read it (`goal.weight`), so it is one value.
		var chain []*symbols.Symbol
		if t.stage != nil {
			chain = append(chain, t.stage)
		}
		return sym, append(chain, t.within), true
	}
	// A member local to the stage is read as itself, like one local to the objective.
	if sym, ok := t.localTo(t.stage, scope, name); ok {
		return sym, nil, true
	}
	if sym, ok := t.model.LookupMember(t.stage, name); ok {
		return sym, []*symbols.Symbol{t.stage}, true
	}
	if sym, chain, ok := t.featureNamed(name); ok {
		return sym, chain, true
	}
	if sym, ok := t.ctx.Resolver().LookupName(scope, name); ok {
		sym, chain := t.enclosingHolding(sym)
		return sym, chain, true
	}
	return nil, nil, false
}

// memberPath extends chain, whose last symbol the previous name found, by each
// further name as a member or a variant of what the name before it found.
func (t *translator) memberPath(node *lower.ExprEntry, segments []string, chain []*symbols.Symbol, rest []string) ([]*symbols.Symbol, error) {
	sym := chain[len(chain)-1]
	for _, segment := range rest {
		next, ok := t.model.LookupMember(sym, segment)
		if !ok {
			next, ok = t.model.VariantOf(sym, segment)
		}
		if !ok {
			return nil, t.refuse(node, msgReferencePrefix+joinPath(segments)+"`",
				"`"+segment+"` names no member of `"+sym.Name+"`")
		}
		sym = next
		chain = append(chain, sym)
	}
	return chain, nil
}

// performerPath resolves a path after a subject that is the performing object: first a
// feature that object holds, then members or variants of what the previous name found.
func (t *translator) performerPath(node *lower.ExprEntry, segments []string) ([]*symbols.Symbol, error) {
	sym := t.performer(segments[1])
	if sym == nil {
		return nil, t.refuse(node, msgReferencePrefix+joinPath(segments)+"`",
			"`"+segments[1]+"` names no feature of the performing object")
	}
	if other := t.subsetting(segments[1]); other != "" {
		return nil, t.refuse(node, msgReferencePrefix+joinPath(segments)+"`",
			"`"+segments[1]+"` and `"+other+"` of the performing object are related by subsetting, which the encoding does not carry")
	}
	return t.memberPath(node, segments, []*symbols.Symbol{sym}, segments[2:])
}

// localTo resolves name to a declaration nested inside owner (an objective or a
// nested analysis) or its types, other than owner's own members: a condition's parameter.
func (t *translator) localTo(owner *symbols.Symbol, scope *symbols.Scope, name string) (*symbols.Symbol, bool) {
	if owner == nil {
		return nil, false
	}
	sym, ok := t.ctx.Resolver().LookupName(scope, name)
	if !ok {
		return nil, false
	}
	if member, own := t.model.LookupMember(owner, name); own && member == sym {
		return nil, false
	}
	for s := sym.OwnerScope; s != nil; s = s.Parent() {
		o := s.Owner()
		if o == owner || (o != nil && t.model.Conforms(owner, o)) {
			return sym, true
		}
	}
	return nil, false
}

// joinPath renders a reference as it was written.
func joinPath(segments []string) string {
	out := ""
	for i, segment := range segments {
		if i > 0 {
			out += "."
		}
		out += segment
	}
	return out
}

// valueOf returns the finite sort and the value a reference to an enumeration
// literal or a variant stands for. An enumerated value is a variant of its
// enumeration, whose sort is the enumeration's rather than a variation point's.
func (t *translator) valueOf(sym *symbols.Symbol) (Sort, string, bool) {
	if enum := semantics.EnumerationOwning(sym); enum != nil {
		return t.datatype(enum, t.model.LiteralsOf(enum), false), t.fqn(sym), true
	}
	if variation := t.model.VariationPointOwning(sym); variation != nil {
		return t.datatype(variation, t.model.VariantsOf(variation), true), t.fqn(sym), true
	}
	return Sort{}, "", false
}

// datatype declares, once per definition, the finite sort its values range over;
// variation marks the sort of a variation point rather than of an enumeration.
func (t *translator) datatype(origin *symbols.Symbol, values []*symbols.Symbol, variation bool) Sort {
	name := t.fqn(origin)
	if sort, ok := t.sorts[name]; ok {
		return sort
	}
	sort := Sort{
		Kind:      SortDatatype,
		Name:      name,
		Origin:    t.fqn(origin),
		Variation: variation,
	}
	for _, value := range values {
		sort.Values = append(sort.Values, t.fqn(value))
	}
	t.sorts[name] = sort
	t.origins[name] = origin
	return sort
}

// variationDeclaring is the variation point whose variants these are: a usage
// redefining a variation selects among the variants the redefined one declares,
// so both read the same finite sort a variant's name stands for.
func (t *translator) variationDeclaring(sym *symbols.Symbol, variants []*symbols.Symbol) *symbols.Symbol {
	for _, variant := range variants {
		if owner := t.model.VariationPointOwning(variant); owner != nil {
			return owner
		}
	}
	return sym
}

// variableOf returns the variable a reference to a feature reads, declaring it
// the first time the feature is read. A feature whose type determines no scalar
// sort, or that holds more than one value, refuses.
func (t *translator) variableOf(
	node *lower.ExprEntry,
	scope *symbols.Scope,
	chain []*symbols.Symbol,
	segments []string,
) (*Term, error) {
	target := chain[len(chain)-1]
	written := "feature `" + joinPath(segments) + "`"
	if !featureDecl(target) {
		return nil, t.refuse(node, written, "it names a definition rather than a value")
	}
	if target.Kind == symbols.SymbolCalcUsage {
		return nil, t.refuse(node, written, "a calc's result is computed rather than encoded")
	}
	// Every step a chain reads through must hold one value, since a variable
	// stands for one: `a.pressure` reads a pressure per `a` when `a` holds many.
	// A variation point stands for its one selection whatever it redefines.
	for _, step := range chain {
		if !featureDecl(step) || t.model.IsVariationFeature(step) {
			continue
		}
		if err := t.holdsOne(node, step, written, "value", step != target); err != nil {
			return nil, err
		}
	}
	sort, dimension, err := t.sortOf(node, scope, target, written)
	if err != nil {
		return nil, err
	}
	v := t.declare(variableName(t, chain), sort, target, dimension)
	t.read(v)
	if v.Root == nil && v.Steps == nil {
		for _, step := range chain {
			if featureDecl(step) {
				v.Steps = append(v.Steps, step)
			}
		}
		v.Ref, v.Scope = node, scope
		// Only a chain of exactly [object, feature] is a pin candidate: a longer
		// chain's root indexes into a sub-object, never the pinned object.
		if len(v.Steps) >= 1 && len(v.Steps) <= 2 {
			v.Root = v.Steps[0]
		}
	}
	return VarTerm(v), nil
}

// holdsOne refuses a read of a feature whose stated or implicit multiplicity admits
// several (what names what is read), and records one the default 0..* alone governs as assumed one.
func (t *translator) holdsOne(node *lower.ExprEntry, step *symbols.Symbol, written, what string, object bool) error {
	r := t.model.GoverningMultiplicityOf(step)
	if singleValued(r) {
		return nil
	}
	if _, stated := t.model.StatedMultiplicityOf(step); stated {
		return t.refuse(node, written, "it may hold more than one "+what)
	}
	t.assumeOne(AssumedOne{Feature: step, Name: t.fqn(step), Multiplicity: r, Object: object})
	return nil
}

// assumeOne records a feature read under the assumption that it holds one, once
// per feature however often and through whatever chain it is read.
func (t *translator) assumeOne(a AssumedOne) {
	if slices.ContainsFunc(t.assumedOne, func(h AssumedOne) bool { return h.Feature == a.Feature }) {
		return
	}
	t.assumedOne = append(t.assumedOne, a)
}

// singleValued reports whether a multiplicity admits exactly one value, which is
// what a variable stands for.
func singleValued(r semantics.Range) bool {
	if !r.Upper.Known || r.Upper.Infinite {
		return false
	}
	return r.Upper.Value <= 1
}

// sortOf decides the sort a feature's values range over, from the type facts the
// semantic model holds rather than from any value written for it.
func (t *translator) sortOf(
	node *lower.ExprEntry,
	scope *symbols.Scope,
	sym *symbols.Symbol,
	written string,
) (Sort, string, error) {
	if t.model.IsVariationFeature(sym) {
		variants := t.model.VariantsOf(sym)
		if len(variants) == 0 {
			return Sort{}, "", t.refuse(node, written, "the variation point offers no variant")
		}
		return t.datatype(t.variationDeclaring(sym, variants), variants, true), "", nil
	}
	if enum := t.enumerationTypeOf(sym); enum != nil {
		literals := t.model.LiteralsOf(enum)
		if len(literals) == 0 {
			return Sort{}, "", t.refuse(node, written, "its enumeration declares no literal")
		}
		return t.datatype(enum, literals, false), "", nil
	}
	switch t.model.PrimTypeOf(sym) {
	case semantics.PrimBoolean:
		return Bool, "", nil
	case semantics.PrimString:
		return String, "", nil
	case semantics.PrimNatural, semantics.PrimInteger:
		return Int, "", nil
	case semantics.PrimRational, semantics.PrimReal, semantics.PrimNumber:
		return Real, t.dimensionText(scope, node), nil
	case semantics.PrimComplex:
		return Sort{}, "", t.refuse(node, written, "a complex number has no sort here")
	}
	if dim, ok := node.Dimension(t.model, scope); ok {
		return Real, dimensionUnits(dim), nil
	}
	return Sort{}, "", t.refuse(node, written, "its type determines no scalar sort")
}

// enumerationTypeOf returns the enumeration definition typing sym, or nil.
func (t *translator) enumerationTypeOf(sym *symbols.Symbol) *symbols.Symbol {
	for _, super := range t.model.AllSupertypes(sym) {
		if semantics.IsEnumeration(super) {
			return super
		}
	}
	return nil
}

// dimensionText names the dimension a reference's magnitudes are expressed in,
// empty for a plain number.
func (t *translator) dimensionText(scope *symbols.Scope, node *lower.ExprEntry) string {
	dim, ok := node.Dimension(t.model, scope)
	if !ok {
		return ""
	}
	return dimensionUnits(dim)
}

// dimensionUnits renders a dimension's base units, empty for a dimensionless one.
func dimensionUnits(dim semantics.Dimension) string {
	if dim.Term.Dimensionless() {
		return ""
	}
	return dim.String()
}

// declare returns the variable of the name given, declaring it and any bound its
// declaration puts on its values the first time it is read.
func (t *translator) declare(name string, sort Sort, sym *symbols.Symbol, dimension string) *Var {
	if v, ok := t.vars[name]; ok {
		return v
	}
	v := &Var{Name: name, Sort: sort, Symbol: sym, Dimension: dimension,
		Binary64: sort.Kind == SortReal && t.model.PrimTypeOf(sym) == semantics.PrimReal}
	if sym != nil {
		v.File = sym.DocName
		v.Span = sym.DeclSpan
		v.Location = t.ctx.SourceLocation(v.File, v.Span)
	}
	t.vars[name] = v
	if t.model.PrimTypeOf(sym) == semantics.PrimNatural {
		t.domains = append(t.domains, Assertion{
			Term: Binary(OpGe, Bool, VarTerm(v), IntTerm(0)),
			From: Provenance{
				Kind:      "declaration",
				Element:   NameText(name),
				Condition: "a Natural is not negative",
				Role:      RoleDomain,
				Declared:  sym,
				File:      v.File,
				Span:      v.Span,
				Location:  v.Location,
			},
		})
	}
	return v
}

// variableName names the variable a reference reads: the feature's own qualified
// name, extended by the features a chain steps through, since two objects hold
// two values.
func variableName(t *translator, chain []*symbols.Symbol) string {
	first := len(chain) - 1
	for i, sym := range chain {
		if featureDecl(sym) {
			first = i
			break
		}
	}
	name := t.fqn(chain[first])
	if !chain[first].Named() {
		// A satisfy's `by` subject shares the value of the requirement's subject
		// it redefines, so the variable is the one that subject names.
		if redefined := t.model.ImplicitRoleRedefinitions(chain[first]); len(redefined) > 0 {
			name = t.fqn(redefined[0])
		}
	}
	for _, sym := range chain[first+1:] {
		name += "." + sym.Name
	}
	return name
}

// featureDecl reports whether sym declares a feature holding a value.
func featureDecl(sym *symbols.Symbol) bool { return semantics.DeclaresFeature(sym) }

// subjectDecl reports whether sym declares a subject.
func subjectDecl(sym *symbols.Symbol) bool { return semantics.DeclaresSubject(sym) }

// fqn names a symbol as its qualified name, falling back to its own name for one
// no scope chain qualifies. A name holding `::` is one quoted segment
// (naming.DeclaredNames), so it is not the name of the path spelled alike.
func (t *translator) fqn(sym *symbols.Symbol) string {
	if sym == nil {
		return ""
	}
	if name := symbols.FQNOf(sym); name != "" {
		return naming.DeclaredNames(name, symbols.NameChain(sym))
	}
	return sym.Name
}

// NameSegments are the names a name the solver reports joins, outermost first.
func NameSegments(name string) []string {
	segments := naming.Segments(name)
	for i, segment := range segments {
		segments[i] = naming.Unquote(segment)
	}
	return segments
}

// NameText writes a name the solver reports as the notation does, each of the
// names it joins quoted on its own where it needs quoting.
func NameText(name string) string {
	if name == "" {
		return name
	}
	return source.QualifiedNameOf(NameSegments(name))
}

// lastName is the last of the names a name the solver reports joins.
func lastName(name string) string {
	segments := NameSegments(name)
	return segments[len(segments)-1]
}
