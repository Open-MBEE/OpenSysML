package passes

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Pilot KerMLValidator (2026-05) checkNamespace, INVALID_NAMESPACE_DISTINGUISHABILITY_MSG_2:
// an owned or inherited member name a type also inherits from elsewhere.
const msgW9CDuplicateInherited = "Duplicate of inherited member name"

// W9CInheritedNameConflictPass warns when a declaration reuses a member name a
// library definition it conforms to already supplies — `state start;` inside a
// state, against StatePerformances::StateAction::start — and when two such
// definitions each supply a feature of one name: `action a : ABlock` inherits
// `self`, `start` and `done` from both Actions::Action and Parts::Part. The
// resolver's own rule covers only the document's own supertypes.
type W9CInheritedNameConflictPass struct{}

func (W9CInheritedNameConflictPass) Level() PassLevel { return LevelType }

func (W9CInheritedNameConflictPass) Run(ctx *Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	rootScope := ctx.Index.DocumentRoot(name)
	if rootScope == nil {
		return nil
	}
	c := &w9cConflictChecker{
		model:    ctx.Model(),
		idx:      ctx.Index,
		resolver: ctx.Resolver(),
		severity: strictSeverity(ctx.Options.Conformance),
		members:  map[*symbols.Symbol]w9cContributor{},
		own:      map[*symbols.Symbol]w9cContributor{},
	}
	if c.model == nil {
		return nil
	}
	kit.WalkSymbols(ctx, rootScope, c.check)
	return c.diags
}

type w9cConflictChecker struct {
	model    *semantics.Model
	idx      *symbols.Index
	resolver *resolve.Resolver
	// severity is what the conformance mode makes of an indistinguishable name.
	severity diag.Severity
	// members memoizes the visible member of each library base, per name.
	members map[*symbols.Symbol]w9cContributor
	// own memoizes the own members of each type passed through, per name.
	own   map[*symbols.Symbol]w9cContributor
	diags []diag.Diagnostic
}

// w9cCandidate is one library base's contribution of a member name, with the
// type in that base's chain that declares it.
type w9cCandidate struct {
	declaredBy *symbols.Symbol
	member     *symbols.Symbol
}

func (c *w9cConflictChecker) check(sym *symbols.Symbol) {
	switch d := sym.Decl.(type) {
	case *ast.Usage:
		// A variant only references a member of its variation; it declares no
		// specialization of its own for a diamond to be drawn through.
		if d.IsVariant {
			return
		}
	case *ast.Definition:
	default:
		return
	}
	if c.idx.Library(sym) {
		return
	}
	reach := c.libraryBases(sym)
	if len(reach.bases) == 0 {
		return
	}
	contribs := c.contributors(reach)
	c.checkOwnedNames(sym, contribs)
	conflicts := c.inheritedTwice(sym, contribs)
	if len(conflicts) == 0 {
		return
	}
	spans := append([]source.Span{sym.DeclSpan}, c.chainSpans(sym)...)
	for _, conflict := range conflicts {
		for _, span := range spans {
			c.report(span, conflict.name, conflict.from)
		}
	}
}

// w9cConflict is one name sym inherits from the types named in from at once.
type w9cConflict struct {
	name string
	from []string
}

// inheritedTwice are the names sym declares no member of and its contributors supply twice, sorted.
func (c *w9cConflictChecker) inheritedTwice(sym *symbols.Symbol, contribs []w9cContributor) []w9cConflict {
	if len(contribs) < 2 {
		// One base contributes each name once, so no name is reached twice.
		return nil
	}
	var out []w9cConflict
	for _, name := range sharedNames(contribs) {
		if c.declares(sym, name) {
			continue
		}
		if from := c.conflictingBases(c.metaclassPartners(c.surviving(contributionsOf(contribs, name)))); len(from) > 1 {
			out = append(out, w9cConflict{name: name, from: from})
		}
	}
	return out
}

// UsageTargets judges the features a usage may come to subset, redefine or reference by what the
// passes then report of it; one serves every candidate of the usage.
type UsageTargets struct {
	model    *semantics.Model
	resolver *resolve.Resolver
	usage    *symbols.Symbol
	names    *w9cConflictChecker
	// held are the names the usage inherits twice as written.
	held map[string]bool
	// named are the members the usage's owner inherits under the usage's own names.
	named []*symbols.Symbol
	// unwritten are the types the usage names in place of a feature.
	unwritten []*symbols.Symbol
}

// NewUsageTargets judges targets for usage, which may be nil where none is declared.
func NewUsageTargets(model *semantics.Model, idx *symbols.Index, resolver *resolve.Resolver, usage *symbols.Symbol, at int) *UsageTargets {
	t := &UsageTargets{model: model, resolver: resolver, usage: usage}
	if usage == nil || model == nil || idx == nil || idx.Library(usage) {
		return t
	}
	if _, ok := usage.Decl.(*ast.Usage); !ok {
		return t
	}
	t.names = &w9cConflictChecker{
		model:    model,
		idx:      idx,
		resolver: resolver,
		members:  map[*symbols.Symbol]w9cContributor{},
		own:      map[*symbols.Symbol]w9cContributor{},
	}
	// A type the usage names where a feature goes is the qualifier of a target still being written.
	for _, rel := range semantics.RelationshipsOf(usage) {
		if rel == nil || rel.Kind == ast.RelTyping {
			continue
		}
		general := model.GeneralizationTargetOf(usage, rel)
		if general == nil {
			continue
		}
		// So is the target written at the offset, which the one chosen replaces: the offset may be
		// that of any segment of it, a chain's being judged from where its path starts.
		if !general.IsFeature() || rel.Target != nil && rel.Target.Span().Offset <= at && at <= rel.Target.Span().End() {
			t.unwritten = append(t.unwritten, general)
		}
	}
	t.held = map[string]bool{}
	for _, conflict := range t.names.inheritedTwice(usage, t.names.contributors(t.names.libraryBasesBut(usage, t.unwritten))) {
		t.held[conflict.name] = true
	}
	t.named = resolver.InheritedNamesakes(usage)
	return t
}

// Takes reports whether the usage, subsetting or else redefining feature, names a kind of feature
// its own kind may, keeps types its kind takes and inherits no name twice that it does not already.
func (t *UsageTargets) Takes(feature *symbols.Symbol, redefining bool) bool {
	if t.usage == nil || feature == nil {
		return true
	}
	if u, ok := t.usage.Decl.(*ast.Usage); ok {
		decl := declKind{useKind: u.Kind, direction: u.Direction, keyword: u.Keyword, span: u.Span(), sym: t.usage}
		relKind := ast.RelSubsets
		if redefining {
			relKind = ast.RelRedefines
		}
		if targetKindMessage(decl, relKind, feature) != "" {
			return false
		}
		// The feature's types become the usage's, the one its kind implies included, as the pilot reads them.
		for _, typ := range t.model.FeatureTypes(feature) {
			if isDefKind(typ.Kind) && !usageTypeAllowed(t.model, t.resolver, decl, typ) {
				return false
			}
		}
	}
	if !UsageTakesTypesOf(t.model, t.resolver, t.usage, feature) {
		return false
	}
	if t.names == nil {
		return true
	}
	// Only redefining an inherited namesake frees the usage's name of it.
	for _, member := range t.named {
		if redefining && feature != member && !t.names.specializes(feature, member) {
			return false
		}
	}
	reach := t.names.libraryBasesBut(t.usage, t.unwritten, feature)
	for _, conflict := range t.names.inheritedTwice(t.usage, t.names.contributors(reach)) {
		if !t.held[conflict.name] {
			return false
		}
	}
	return true
}

// w9cContributor is one source of inherited members, by the name it supplies each under.
type w9cContributor map[string]w9cCandidate

// contributors are the memoized member maps of each library base, then of each
// type passed on the way there; they are shared and looked up, never merged.
func (c *w9cConflictChecker) contributors(reach w9cReach) []w9cContributor {
	out := make([]w9cContributor, 0, len(reach.bases)+len(reach.through))
	for _, base := range reach.bases {
		out = append(out, c.baseMembers(base))
	}
	for _, via := range reach.through {
		out = append(out, c.throughMembers(via))
	}
	return out
}

// contributionsOf is each contributor's member of one name, in contributor order.
func contributionsOf(contribs []w9cContributor, name string) []w9cCandidate {
	var out []w9cCandidate
	for _, members := range contribs {
		if cand, ok := members[name]; ok {
			out = append(out, cand)
		}
	}
	return out
}

// sharedNames are the names two or more contributors supply, sorted; the
// largest map is only looked up, since a name it alone supplies is reached once.
func sharedNames(contribs []w9cContributor) []string {
	largest := 0
	for i, members := range contribs {
		if len(members) > len(contribs[largest]) {
			largest = i
		}
	}
	seen := map[string]bool{}
	var names []string
	for i, members := range contribs {
		if i == largest {
			continue
		}
		for name := range members {
			if seen[name] {
				continue
			}
			seen[name] = true
			if len(contributionsOf(contribs, name)) > 1 {
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	return names
}

// throughMembers are the own members of a type passed on the way to a library base. Memoized.
func (c *w9cConflictChecker) throughMembers(via *symbols.Symbol) w9cContributor {
	if cached, ok := c.own[via]; ok {
		return cached
	}
	out := w9cContributor{}
	for name, member := range c.ownMembers(via) {
		out[name] = w9cCandidate{declaredBy: via, member: member}
	}
	c.own[via] = out
	return out
}

// ownMembers is the visible member sym declares under each name, its short
// name included (KerML 7.2.2). A document that re-declares a library file
// shares its names, so only sym's copy counts.
func (c *w9cConflictChecker) ownMembers(sym *symbols.Symbol) map[string]*symbols.Symbol {
	out := map[string]*symbols.Symbol{}
	// The index carries a library type's nested names in both cache states;
	// its scope exists only when the library was parsed.
	for _, member := range c.idx.LookupDirectChildren(symbols.FQNOf(sym)) {
		name := symbols.LastSegment(member.Name)
		if !member.Named() || member.Visibility == ast.VisibilityPrivate ||
			c.idx.Library(member) != c.idx.Library(sym) {
			continue
		}
		out[name] = member
		if short, ok := shortNamed(member); ok && short != name {
			out[short] = member
		}
	}
	return out
}

// shortNamed is a symbol's short name and whether it has one, read from its
// declaration when the index did not record one.
func shortNamed(sym *symbols.Symbol) (string, bool) {
	if sym.HasShortName() {
		return sym.ShortName, true
	}
	id, _ := symbols.DeclIdent(sym.Decl)
	return id.ShortName, id.HasShortName()
}

// checkOwnedNames reports each member sym declares whose name a library base
// already contributes (KerML 8.4.3.2): the two are indistinguishable unless the
// declaration redefines or subsets the inherited feature.
func (c *w9cConflictChecker) checkOwnedNames(sym *symbols.Symbol, contribs []w9cContributor) {
	if sym.Scope == nil {
		return
	}
	owned, aliases := c.resolver.DistinguishableMembers(sym.Scope)
	for _, mems := range [2][]*symbols.Symbol{owned, aliases} {
		for _, mem := range mems {
			if resolve.ImplicitlyRedefined(mem) || c.hasUnresolvedRedefinition(mem) {
				continue
			}
			for _, key := range ownedKeysOf(mem) {
				cands := c.stillInherited(sym, contributionsOf(contribs, key.name))
				if len(cands) == 0 {
					continue
				}
				if from := c.conflictingBases(c.metaclassConformers(mem, c.notSpecializedBy(mem, c.surviving(cands)))); len(from) > 0 {
					c.report(key.span, key.name, from)
				}
			}
		}
	}
}

// stillInherited drops the candidates sym does not inherit because a feature of
// its own, or one it inherits, redefines them (KerML 8.3.3.1.10): their name is free.
func (c *w9cConflictChecker) stillInherited(sym *symbols.Symbol, cands []w9cCandidate) []w9cCandidate {
	out := make([]w9cCandidate, 0, len(cands))
	for _, cand := range cands {
		if !c.model.InheritanceMasked(sym, cand.member) {
			out = append(out, cand)
		}
	}
	return out
}

// ownedKeysOf is each identifier a member or alias binds, short name included,
// at the span it was written; a member naming itself another way binds its own name.
func ownedKeysOf(mem *symbols.Symbol) []w9cKey {
	id, ok := symbols.DeclIdent(mem.Decl)
	if !ok || !id.Declared() {
		return []w9cKey{{name: mem.Name, span: nameSpanOf(mem)}}
	}
	var keys []w9cKey
	if id.HasShortName() {
		keys = append(keys, w9cKey{name: id.ShortName, span: id.ShortNameSpan})
	}
	if id.HasName() && !(id.HasShortName() && id.Name == id.ShortName) {
		keys = append(keys, w9cKey{name: id.Name, span: id.NameSpan})
	}
	for i := range keys {
		if keys[i].span == (source.Span{}) {
			keys[i].span = nameSpanOf(mem)
		}
	}
	return keys
}

// metaclassConformers drops the candidates whose member's metaclass conforms
// to mem's in neither direction (KerML 8.3.2.4.3); a nil resolver keeps all.
func (c *w9cConflictChecker) metaclassConformers(mem *symbols.Symbol, cands []w9cCandidate) []w9cCandidate {
	if c.resolver == nil {
		return cands
	}
	out := cands[:0]
	for _, cand := range cands {
		if !c.resolver.DistinguishableByMetaclass(mem, cand.member) {
			out = append(out, cand)
		}
	}
	return out
}

// metaclassPartners keeps the candidates some other candidate is
// indistinguishable from; two candidates naming the same member are not
// partners (KerML 8.3.2.4.3).
func (c *w9cConflictChecker) metaclassPartners(cands []w9cCandidate) []w9cCandidate {
	if c.resolver == nil {
		return cands
	}
	out := make([]w9cCandidate, 0, len(cands))
	for _, cand := range cands {
		for _, other := range cands {
			if other.member != cand.member && !c.resolver.DistinguishableByMetaclass(cand.member, other.member) {
				out = append(out, cand)
				break
			}
		}
	}
	return out
}

// notSpecializedBy drops the inherited features mem redefines, subsets or is an
// alias for, which it is then free to reuse the name of.
func (c *w9cConflictChecker) notSpecializedBy(
	mem *symbols.Symbol,
	cands []w9cCandidate,
) []w9cCandidate {
	target := c.aliasTarget(mem)
	out := make([]w9cCandidate, 0, len(cands))
	for _, cand := range cands {
		if cand.member == mem || cand.member == target || c.specializes(mem, cand.member) {
			continue
		}
		out = append(out, cand)
	}
	return out
}

// aliasTarget is the element an alias names, or nil for any other member.
func (c *w9cConflictChecker) aliasTarget(mem *symbols.Symbol) *symbols.Symbol {
	if c.resolver == nil {
		return nil
	}
	if target, ok := c.resolver.ResolveAliasTarget(mem); ok {
		return target
	}
	return nil
}

// hasUnresolvedRedefinition reports whether sym declares a redefinition whose
// target we could not resolve: the reused name is then no evidence of a
// duplicate, since the unresolved target may be the feature it redefines.
func (c *w9cConflictChecker) hasUnresolvedRedefinition(sym *symbols.Symbol) bool {
	if c.resolver == nil {
		return false
	}
	for _, rel := range semantics.RelationshipsOf(sym) {
		if rel == nil || rel.Kind != ast.RelRedefines || rel.Target == nil {
			continue
		}
		if _, ok := c.resolver.ResolveTarget(sym.OwnerScope, rel.Target); !ok {
			return true
		}
	}
	return false
}

// nameSpanOf is where a member's name was written, or its declaration.
func nameSpanOf(sym *symbols.Symbol) source.Span {
	if sym.NameSpan != (source.Span{}) {
		return sym.NameSpan
	}
	return sym.DeclSpan
}

// chainSpans are the spans of the feature chains sym references. A chain is an
// owned feature of its own (KerML feature chaining), specialized as the
// referencing usage is, so it repeats that usage's conflicts.
func (c *w9cConflictChecker) chainSpans(sym *symbols.Symbol) []source.Span {
	var out []source.Span
	for _, rel := range semantics.RelationshipsOf(sym) {
		if rel == nil || rel.Kind != ast.RelReferences || rel.Target == nil {
			continue
		}
		if _, ok := rel.Target.(*ast.FeatureChainExpr); ok {
			out = append(out, rel.Target.Span())
			continue
		}
		qname := ast.AsQualifiedName(rel.Target)
		if qname == nil {
			continue
		}
		for _, part := range qname.Parts {
			if part.Chained {
				out = append(out, rel.Target.Span())
				break
			}
		}
	}
	return out
}

// w9cReach is the nearest library definitions a symbol conforms to and the
// types and features passed through on the way to them.
type w9cReach struct {
	bases   []*symbols.Symbol
	through []*symbols.Symbol
}

// libraryBases are the nearest library definitions sym conforms to through the document's own
// types and intervening features, and through the features in also as though it specialized them.
func (c *w9cConflictChecker) libraryBases(sym *symbols.Symbol, also ...*symbols.Symbol) w9cReach {
	return c.libraryBasesBut(sym, nil, also...)
}

// libraryBasesBut is libraryBases with the supertypes in but taken as not written.
func (c *w9cConflictChecker) libraryBasesBut(sym *symbols.Symbol, but []*symbols.Symbol, also ...*symbols.Symbol) w9cReach {
	w := &w9cReachWalk{c: c, sym: sym, but: but, seen: map[*symbols.Symbol]bool{sym: true}}
	w.walk(sym)
	if len(but) > 0 {
		w.impliedStandIns()
	}
	for _, general := range also {
		if general != nil && !w.seen[general] {
			w.seen[general] = true
			w.walk(general)
		}
	}
	if len(but) > 0 {
		w.kindBases()
	}
	return w.out
}

// w9cReachWalk gathers the reach of sym, with the supertypes in but taken as not written.
type w9cReachWalk struct {
	c    *w9cConflictChecker
	sym  *symbols.Symbol
	but  []*symbols.Symbol
	seen map[*symbols.Symbol]bool
	out  w9cReach
}

// walk follows cur's supertypes and reference subsettings up to the nearest library definitions.
func (w *w9cReachWalk) walk(cur *symbols.Symbol) {
	c := w.c
	if cur != w.sym {
		w.out.through = append(w.out.through, cur)
	}
	implied := c.model.ImplicitGenerals(cur)
	for _, sup := range c.model.DirectSupertypes(cur) {
		if sup == nil || w.seen[sup] || w.leftOut(cur, sup) || w.drawsNoDiamond(cur, sup, implied) {
			continue
		}
		w.seen[sup] = true
		// A feature contributes through the type that types it, not as a base.
		if c.idx.Library(sup) && (isDefKind(sup.Kind) || sup.Kind == symbols.SymbolKerMLType) {
			w.out.bases = append(w.out.bases, sup)
			continue
		}
		w.walk(sup)
	}
	// A reference subsetting (`::>`, `perform b.a`) is a subsetting, so the
	// referenced feature's type is a base of the referencing usage too.
	for _, ref := range c.referenceSubsettings(cur) {
		if w.seen[ref] || w.leftOut(cur, ref) {
			continue
		}
		w.seen[ref] = true
		w.walk(ref)
	}
}

// leftOut reports whether general is a supertype of sym itself that is taken as not written.
func (w *w9cReachWalk) leftOut(cur, general *symbols.Symbol) bool {
	return cur == w.sym && slices.Contains(w.but, general)
}

// drawsNoDiamond reports whether the supertype sup of cur, of whose implied generals implied
// are, is one the walk does not follow.
func (w *w9cReachWalk) drawsNoDiamond(cur, sup *symbols.Symbol, implied []*symbols.Symbol) bool {
	// The base usage a kind implies is typed by the kind's base definition,
	// reached on its own, so the library chain above it draws no diamond.
	if sup.IsFeature() && slices.Contains(implied, sup) {
		return true
	}
	// A feature's implicit value typing is only added when nothing else
	// classifies it: a definition it is typed by, a subsetting or a
	// redefinition supplies its type, and a feature it is typed by does
	// not, so only then is a diamond drawn through Base::DataValue.
	return symbols.HasFQN(sup, "Base::DataValue") && !isDefKind(cur.Kind) && !w.c.typedByFeatureOnly(cur)
}

// impliedStandIns adds the definition the usage's kind implies, which stands in the place of a
// written supertype left out.
func (w *w9cReachWalk) impliedStandIns() {
	for _, implied := range w.c.model.ImplicitGenerals(w.sym) {
		stands := []*symbols.Symbol{implied}
		if implied.IsFeature() {
			stands = w.c.model.FeatureTypes(implied)
		}
		for _, def := range stands {
			if isDefKind(def.Kind) && w.c.idx.Library(def) && !slices.Contains(w.out.bases, def) {
				w.seen[def] = true
				w.out.bases = append(w.out.bases, def)
			}
		}
	}
}

// kindBases adds the kind's own definition where the supertypes left reach it no more.
func (w *w9cReachWalk) kindBases() {
	for _, def := range w.c.model.KindBases(w.sym) {
		reaches := func(base *symbols.Symbol) bool { return base == def || w.c.model.Conforms(base, def) }
		if w.c.idx.Library(def) && !slices.ContainsFunc(w.out.bases, reaches) {
			w.out.bases = append(w.out.bases, def)
		}
	}
}

// referenceSubsettings are the features sym references (`::>` or the reference
// form of `perform`/`exhibit`/`include`).
func (c *w9cConflictChecker) referenceSubsettings(sym *symbols.Symbol) []*symbols.Symbol {
	if c.resolver == nil || sym == nil {
		return nil
	}
	var out []*symbols.Symbol
	for _, rel := range semantics.RelationshipsOf(sym) {
		if rel == nil || rel.Kind != ast.RelReferences || rel.Target == nil {
			continue
		}
		target, ok := c.resolver.ResolveTarget(sym.OwnerScope, rel.Target)
		if !ok || target == nil || target == sym {
			continue
		}
		out = append(out, target)
	}
	return out
}

// surviving drops the candidates another candidate redefines: they are not
// inherited, so the metaclass clause pairs them with nothing.
func (c *w9cConflictChecker) surviving(cands []w9cCandidate) []w9cCandidate {
	out := make([]w9cCandidate, 0, len(cands))
	for _, cand := range cands {
		if !c.redefinedByOther(cand.member, cands) {
			out = append(out, cand)
		}
	}
	return out
}

// conflictingBases names the types declaring the features one name reaches
// that survive: a feature another candidate redefines is not inherited, and
// two candidates naming the same feature are one member reached twice.
// Conflicts among the document's own members alone are the resolver's.
func (c *w9cConflictChecker) conflictingBases(cands []w9cCandidate) []string {
	seen := map[*symbols.Symbol]bool{}
	names := map[string]bool{}
	library := false
	for _, cand := range cands {
		if seen[cand.member] || c.redefinedByOther(cand.member, cands) ||
			c.declaredBySubtype(cand, cands) {
			continue
		}
		seen[cand.member] = true
		library = library || c.idx.Library(cand.member)
		names[symbols.LastSegment(symbols.FQNOf(cand.declaredBy))] = true
	}
	if !library {
		return nil
	}
	out := make([]string, 0, len(names))
	for name := range names {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// declaredBySubtype reports whether another candidate declares the name in a
// subtype of this one's declaring type, which supplies the nearer member.
func (c *w9cConflictChecker) declaredBySubtype(cand w9cCandidate, cands []w9cCandidate) bool {
	for _, other := range cands {
		if other.declaredBy != cand.declaredBy && c.specializes(other.declaredBy, cand.declaredBy) {
			return true
		}
	}
	return false
}

// redefinedByOther reports whether another candidate's feature specializes
// member, directly or transitively: a redefinition hides what it redefines.
func (c *w9cConflictChecker) redefinedByOther(member *symbols.Symbol, cands []w9cCandidate) bool {
	for _, other := range cands {
		if other.member != member && c.specializes(other.member, member) {
			return true
		}
	}
	return false
}

// specializes reports whether sub reaches sup through its supertypes, which for
// a feature includes the features it redefines and subsets.
func (c *w9cConflictChecker) specializes(sub, sup *symbols.Symbol) bool {
	seen := map[*symbols.Symbol]bool{sub: true}
	queue := c.model.DirectSupertypes(sub)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == nil || seen[cur] {
			continue
		}
		if cur == sup {
			return true
		}
		seen[cur] = true
		queue = append(queue, c.model.DirectSupertypes(cur)...)
	}
	return false
}

// baseMembers is the member a library base makes visible under each name, the
// closest one when several of its supertypes supply it. Memoized per base.
func (c *w9cConflictChecker) baseMembers(base *symbols.Symbol) w9cContributor {
	if cached, ok := c.members[base]; ok {
		return cached
	}
	out := w9cContributor{}
	c.members[base] = out
	seen := map[*symbols.Symbol]bool{}
	queue := []*symbols.Symbol{base}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == nil || seen[cur] {
			continue
		}
		seen[cur] = true
		for name, member := range c.ownMembers(cur) {
			if _, taken := out[name]; taken {
				continue
			}
			out[name] = w9cCandidate{declaredBy: cur, member: member}
		}
		queue = append(queue, c.model.DirectSupertypes(cur)...)
	}
	return out
}

// declares reports whether sym binds name itself, which masks what it inherits.
func (c *w9cConflictChecker) declares(sym *symbols.Symbol, name string) bool {
	if sym.Scope == nil {
		return false
	}
	_, ok := sym.Scope.LookupLocal(name)
	return ok
}

func (c *w9cConflictChecker) report(span source.Span, name string, from []string) {
	c.diags = append(c.diags, diag.Diagnostic{
		Severity: c.severity,
		Span:     span,
		Message:  fmt.Sprintf("%s '%s' from %s", msgW9CDuplicateInherited, name, strings.Join(from, ", ")),
		Code:     "name-conflict",
		Source:   "name-resolution",
	})
}

// typedByFeatureOnly reports whether sym is typed by at least one feature and
// classified by nothing else: no definition types it, and it neither subsets
// nor redefines another feature.
func (c *w9cConflictChecker) typedByFeatureOnly(sym *symbols.Symbol) bool {
	typedByFeature := false
	for _, rel := range semantics.RelationshipsOf(sym) {
		if rel == nil {
			continue
		}
		switch rel.Kind {
		case ast.RelSubsets, ast.RelRedefines, ast.RelReferences, ast.RelSpecializes:
			return false
		case ast.RelTyping:
			target, ok := c.resolver.ResolveTarget(sym.OwnerScope, rel.Target)
			if !ok || target == nil || isDefKind(target.Kind) {
				return false
			}
			typedByFeature = true
		}
	}
	return typedByFeature
}

// Unwritten are the types the usage names where the feature it specializes goes.
func (t *UsageTargets) Unwritten() []*symbols.Symbol {
	return t.unwritten
}
