package semantics

import (
	"slices"
	"sort"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// The metadata annotating an element is what an element filter classifies it by
// (`@Safety`), and SysML v2 7.27 lets it be written in three ways, all of which
// count here:
//
//   - prefix metadata on the declaration, `#Safety part def P;` and the
//     `@Safety{...}` form written inside the element's body;
//   - a metadata usage in the element's body, `part p { metadata safety : Safety; }`;
//   - a metadata usage annotating the element from elsewhere,
//     `metadata safety : Safety about p;`.
//
// An element is also classified by its own metaclass — a part usage by
// SysML::PartUsage — which is what the reflective metadata types in the standard
// library name, and what the corpus filters on (`filter @SysML::PartUsage`).
// That is answered by metaclassOf rather than collected here, since it is not a
// declared annotation.

// annotation is one metadata annotation of an element: the metadata type
// annotating it and the values its body binds that type's features to.
type annotation struct {
	typ *symbols.Symbol
	// bound is what the body binds, each feature to the sequence of values its
	// expression lists; defaults is typ's declared values, one map shared by
	// every annotation of typ, read for what the body leaves unbound.
	bound    map[string][]symbols.FilterValue
	defaults map[string][]symbols.FilterValue
	// node states the annotation: the prefix-metadata node or metadata usage.
	node ast.Node
	// span locates node, or the node a recorded annotation was written from.
	span source.Span
	// scope is where the annotating node is declared.
	scope *symbols.Scope
	// about marks an annotation stated elsewhere with an `about` clause.
	about bool
	// via is the namespace an `about` clause named the element through
	// (`about Acquire::start` names start via Acquire); nil for an unqualified one.
	via *symbols.Symbol
	// through is every namespace that name passes, outermost first, via last.
	through []*symbols.Symbol
	// recorded marks an annotation read from an interface record: it has no
	// node, its document being held without its tree.
	recorded bool
}

// ownedBy reports whether sym owns the annotation: it is written on sym, or is an
// `about` usage that is sym's own member (KerML 8.3.4.8.15 reads ownedElement).
func (a annotation) ownedBy(sym *symbols.Symbol) bool {
	return !a.about || (a.scope != nil && a.scope.Owner() == sym)
}

// annotationsOf returns the metadata annotating sym, memoized: an element filter
// asks for it once per candidate and per import enumeration.
func (m *Model) annotationsOf(sym *symbols.Symbol) []annotation {
	if sym == nil {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.annotations[sym]; ok {
		return cached
	}
	// Recorded first so that a value that resolves back to this element cannot
	// re-enter the collection of its own annotations.
	journal(m, m.annotations, sym, sym.Decl)
	m.annotations[sym] = nil

	var out []annotation
	if sym.Recorded() {
		out = append(out, m.recordedAnnotations(sym)...)
		out = append(out, m.aboutAnnotations(sym)...)
	} else if sym.Decl != nil {
		out = append(out, m.declaredAnnotations(sym)...)
		out = append(out, m.aboutAnnotations(sym)...)
	}
	// Asked while the `about` index is still being built (a view's filter
	// resolving), the answer is partial: given, not kept.
	if m.aboutBuilding {
		delete(m.annotations, sym)
		return out
	}
	m.annotations[sym] = out
	return out
}

// recordedAnnotations restores the annotations a recorded symbol's own
// declaration stated, from the facts its record carries.
func (m *Model) recordedAnnotations(sym *symbols.Symbol) []annotation {
	var out []annotation
	for _, facts := range sym.Facts.Annotations {
		a, ok := m.annotationFromFacts(facts, sym.OwnerScope)
		if ok {
			out = append(out, a)
		}
	}
	return out
}

// annotationFromFacts is the annotation a fact states; the values it carries
// are the ones the declaration bound or its type defaulted, already evaluated.
func (m *Model) annotationFromFacts(facts symbols.AnnotationFacts, scope *symbols.Scope) (annotation, bool) {
	if facts.Type.IsZero() {
		return annotation{}, false
	}
	typ := m.recordedElement(facts.Type)
	if typ == nil {
		return annotation{}, false
	}
	bound := make(map[string][]symbols.FilterValue, len(facts.Values))
	for _, v := range facts.Values {
		bound[v.Feature] = v.Values
	}
	return annotation{typ: typ, bound: bound, span: facts.Span, scope: scope, recorded: true}, true
}

// DeclaredAnnotationFactsOf is AnnotationFactsOf over the annotations sym's own
// declaration states — what its interface record carries; an `about` annotation
// stated elsewhere travels with the document stating it.
func (m *Model) DeclaredAnnotationFactsOf(sym *symbols.Symbol) []symbols.AnnotationFacts {
	if sym == nil || sym.Decl == nil {
		return nil
	}
	return annotationFacts(m, m.declaredAnnotations(sym))
}

// AboutAnnotationFactsOf is the annotation a metadata usage with an `about`
// clause states on the elements it names — its type and bound values — as an
// interface record keeps it; nil for any other symbol.
func (m *Model) AboutAnnotationFactsOf(sym *symbols.Symbol) *symbols.AnnotationFacts {
	if sym == nil || sym.Kind != symbols.SymbolMetadataUsage || !symbols.AnnotatesOthers(sym.Decl) {
		return nil
	}
	a, ok := m.metadataAnnotation(sym.OwnerScope, sym.Decl)
	if !ok {
		return nil
	}
	facts := annotationFacts(m, []annotation{a})
	if len(facts) == 0 {
		return nil
	}
	return &facts[0]
}

// AnnotatedElementsOf returns the elements a metadata usage annotates through
// its `about` clause, resolved; nil for any other symbol.
func (m *Model) AnnotatedElementsOf(sym *symbols.Symbol) []*symbols.Symbol {
	if sym.Kind != symbols.SymbolMetadataUsage || !symbols.AnnotatesOthers(sym.Decl) {
		return nil
	}
	targets := m.annotatedElements(sym.OwnerScope, sym.Decl)
	out := make([]*symbols.Symbol, len(targets))
	for i, target := range targets {
		out[i] = target.sym
	}
	return out
}

// AnnotationFactsOf states the metadata annotating sym as names and constants,
// so that how an element filter classifies it can be compared across loads. The
// values an annotation binds are reported as read; a binding whose value is not
// constant is reported with an unknown value, which a condition reading it
// reports as unevaluable rather than silently treating as absent.
func (m *Model) AnnotationFactsOf(sym *symbols.Symbol) []symbols.AnnotationFacts {
	return annotationFacts(m, m.annotationsOf(sym))
}

// AnnotationValueSite is one annotation's direct and nested bindings in the
// order they were written.
type AnnotationValueSite struct {
	TypeFQN string
	// Doc is the document stating the annotation, which for an `about` site
	// need not be the annotated element's document.
	Doc    string
	Span   source.Span
	Values []symbols.AnnotationValueFacts
	Nested []symbols.AnnotationValueFacts
}

// AnnotationValueSitesOf returns sym's annotations in document and source
// order, including `about` sites and recorded values without a tree.
func (m *Model) AnnotationValueSitesOf(sym *symbols.Symbol) []AnnotationValueSite {
	if m == nil || sym == nil {
		return nil
	}
	var out []AnnotationValueSite
	for _, a := range m.annotationsOf(sym) {
		if a.typ == nil {
			continue
		}
		typeFQN := m.fqnOf(a.typ)
		if typeFQN == "" {
			continue
		}
		site := AnnotationValueSite{TypeFQN: typeFQN, Doc: symbols.DocNameOf(a.scope), Span: a.span}
		for _, feature := range a.featureNames() {
			_, bound := a.bound[feature]
			site.Values = append(site.Values, a.valueFacts(feature, bound))
		}
		if a.node != nil {
			site.Nested = nestedAnnotationValues(m, "", metadataBindings(valueScope(a.scope, a.node), metadataBody(a.node)))
		}
		out = append(out, site)
	}
	if len(out) < 2 {
		return out
	}
	rank := m.documentRanks()
	sort.SliceStable(out, func(i, j int) bool {
		if ri, rj := rank[out[i].Doc], rank[out[j].Doc]; ri != rj {
			return ri < rj
		}
		return out[i].Span.Offset < out[j].Span.Offset
	})
	return out
}

// nestedAnnotationValues states the bindings nested under an annotation body's
// own bindings, keyed by their path (`inner.label`).
func nestedAnnotationValues(m *Model, prefix string, bindings []MetadataBinding) []symbols.AnnotationValueFacts {
	var out []symbols.AnnotationValueFacts
	for _, binding := range bindings {
		name := prefix + binding.Feature
		if prefix != "" && binding.Value != nil {
			values := m.annotationSequence(binding.Scope, binding.Value)
			fact := symbols.AnnotationValueFacts{Feature: name, Values: values, Bound: true}
			if len(values) == 1 {
				fact.Value = values[0]
			}
			out = append(out, fact)
		}
		out = append(out, nestedAnnotationValues(m, name+".", binding.Nested)...)
	}
	return out
}

// annotationFacts states annotations as names and constants. Type is the
// reference that restores the metadata type, zero when none reaches it.
func annotationFacts(m *Model, annots []annotation) []symbols.AnnotationFacts {
	var out []symbols.AnnotationFacts
	for _, a := range annots {
		var typFQN string
		if a.typ != nil {
			typFQN = m.fqnOf(a.typ)
		}
		if typFQN == "" {
			continue
		}
		facts := symbols.AnnotationFacts{TypeFQN: typFQN, Span: a.span}
		if m.resolver != nil && m.resolver.Index() != nil {
			facts.Type, _ = m.resolver.Index().RefTo(a.typ)
		}
		for _, feature := range a.featureNames() {
			_, bound := a.bound[feature]
			facts.Values = append(facts.Values, a.valueFacts(feature, bound))
		}
		out = append(out, facts)
	}
	return out
}

// AnnotationSite is one metadata annotation of an element together with the
// node stating it — a prefix/body annotation of the element itself, or a
// metadata usage annotating it from elsewhere with an `about` clause.
type AnnotationSite struct {
	TypeFQN string
	Node    ast.Node
	// Span locates the node stating the annotation, also when the annotation
	// comes from a record and Node is nil.
	Span source.Span
	// Scope is where the annotating node is declared; for an `about`-form
	// annotation that may be another document than the annotated element's.
	Scope  *symbols.Scope
	About  bool
	Values []symbols.AnnotationValueFacts
}

// AnnotationSitesOf returns the metadata annotating sym with the nodes stating
// it, inline annotations first and `about`-form ones after, each in
// declaration order. An annotation a recorded document states, on its own
// declaration or `about` an element elsewhere, has no node: its record carries
// the type, values and span, not the tree.
func (m *Model) AnnotationSitesOf(sym *symbols.Symbol) []AnnotationSite {
	var out []AnnotationSite
	for _, a := range m.annotationsOf(sym) {
		var typFQN string
		if a.typ != nil {
			typFQN = m.fqnOf(a.typ)
		}
		if typFQN == "" || (a.node == nil && !a.recorded) {
			continue
		}
		site := AnnotationSite{TypeFQN: typFQN, Node: a.node, Span: a.span, Scope: a.scope, About: a.about}
		for _, feature := range a.featureNames() {
			_, bound := a.bound[feature]
			site.Values = append(site.Values, a.valueFacts(feature, bound))
		}
		out = append(out, site)
	}
	return out
}

// MetadataBinding is one feature an annotation body binds: the value it is bound
// to, if any, and the bindings its own body nests under it.
type MetadataBinding struct {
	Feature string
	Value   ast.Node
	// Node is the body member stating the binding.
	Node *ast.Usage
	// Scope is where the value resolves names: the body's own scope, which sees
	// the metadata type's members before those around the annotated element.
	Scope  *symbols.Scope
	Nested []MetadataBinding
}

// ElementMetadata is one metadata annotation of an element as `.metadata` reads
// it: the metadata type to materialize and the values its body binds. Values
// the body leaves unbound come from the type's own declarations.
type ElementMetadata struct {
	Type *symbols.Symbol
	Node ast.Node
	// Doc is the document stating the annotation, which an `about` form states
	// away from the element it annotates.
	Doc   string
	About bool
	// Owned is set for an annotation the element owns: one written on it, or an
	// `about` usage that is its own member.
	Owned    bool
	Bindings []MetadataBinding
}

// ElementMetadataOf returns the metadata annotating sym — the same side table
// an element filter classifies by — in textual order: by the document stating
// each annotation (in the index's document order), then by source position, so
// an `about` annotation written before an inline one comes first.
func (m *Model) ElementMetadataOf(sym *symbols.Symbol) []ElementMetadata {
	var out []ElementMetadata
	for _, a := range m.annotationsOf(sym) {
		if a.typ == nil || a.node == nil {
			continue
		}
		out = append(out, ElementMetadata{
			Type:     a.typ,
			Node:     a.node,
			Doc:      symbols.DocNameOf(a.scope),
			About:    a.about,
			Owned:    a.ownedBy(sym),
			Bindings: metadataBindings(valueScope(a.scope, a.node), metadataBody(a.node)),
		})
	}
	if len(out) < 2 {
		return out
	}
	rank := m.documentRanks()
	sort.SliceStable(out, func(i, j int) bool {
		if ri, rj := rank[out[i].Doc], rank[out[j].Doc]; ri != rj {
			return ri < rj
		}
		return out[i].Node.Span().Offset < out[j].Node.Span().Offset
	})
	return out
}

// documentRanks orders the documents of the index as Index.Documents lists
// them; a document the index does not hold sorts after every one it does.
func (m *Model) documentRanks() map[string]int {
	if m.resolver == nil || m.resolver.Index() == nil {
		return nil
	}
	m.shared(sharedDocs, func() bool { return m.docRanks != nil }, func() {
		docs := m.gatheredDocs()
		m.docRanks = make(map[string]int, len(docs))
		for i, doc := range docs {
			m.docRanks[doc] = i - len(docs)
		}
	}, func() { m.docRanks = nil })
	return m.docRanks
}

// metadataBody is the body an annotation node binds feature values in.
func metadataBody(node ast.Node) []ast.Node {
	switch n := node.(type) {
	case *ast.PrefixMetadata:
		return n.Body
	case *ast.Usage:
		return n.Members
	default:
		return nil
	}
}

// metadataBindings is the features an annotation body binds, in declaration
// order, each with the bindings its own body states under it.
func metadataBindings(scope *symbols.Scope, body []ast.Node) []MetadataBinding {
	var out []MetadataBinding
	for _, member := range body {
		usage := metadataBodyFeature(member)
		if usage == nil {
			continue
		}
		name := redefinedFeatureName(usage)
		if name == "" {
			continue
		}
		nested := metadataBindings(valueScope(scope, usage), usage.Members)
		if usage.Value == nil && len(nested) == 0 {
			continue
		}
		out = append(out, MetadataBinding{
			Feature: name,
			Value:   usage.Value,
			Node:    usage,
			Scope:   scope,
			Nested:  nested,
		})
	}
	return out
}

// values is what the annotation binds feature to: by its body, else by its
// type's default; a sequence expression binds each of its elements.
func (a annotation) values(feature string) ([]symbols.FilterValue, bool) {
	if v, ok := a.bound[feature]; ok {
		return v, true
	}
	v, ok := a.defaults[feature]
	return v, ok
}

// value is the one constant the annotation binds feature to; a sequence of
// several is not one constant and reads as unknown.
func (a annotation) value(feature string) (symbols.FilterValue, bool) {
	values, ok := a.values(feature)
	if !ok {
		return symbols.FilterValue{}, false
	}
	if len(values) != 1 {
		return symbols.FilterValue{}, true
	}
	return values[0], true
}

// valueFacts states what the annotation binds feature to, as one constant and
// as the sequence.
func (a annotation) valueFacts(feature string, bound bool) symbols.AnnotationValueFacts {
	value, _ := a.value(feature)
	values, _ := a.values(feature)
	return symbols.AnnotationValueFacts{Feature: feature, Value: value, Values: append([]symbols.FilterValue(nil), values...), Bound: bound}
}

// featureNames orders the annotation's valued features by name, so that what
// is reported does not depend on map iteration order.
func (a annotation) featureNames() []string {
	out := make([]string, 0, len(a.bound)+len(a.defaults))
	for name := range a.bound {
		out = append(out, name)
	}
	for name := range a.defaults {
		if _, bound := a.bound[name]; !bound {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// declaredAnnotations returns the annotations sym's own declaration states: its
// prefix metadata, the prefix metadata written among its members, and the
// metadata usages in its body.
func (m *Model) declaredAnnotations(sym *symbols.Symbol) []annotation {
	prefixes, members, ok := symbols.DeclaredMetadataOf(sym)
	if !ok {
		return nil
	}

	scope := sym.OwnerScope
	var out []annotation
	for _, p := range prefixes {
		if a, ok := m.prefixAnnotation(scope, p); ok {
			out = append(out, a)
		}
	}
	for _, member := range members {
		if mem, ok := member.(*ast.Membership); ok {
			member = mem.Member
		}
		// `part seatBelt {@Safety{isMandatory = true;}}`: a metadata usage written
		// as a member annotates the element owning the body, unless it states
		// what it annotates with an `about` clause.
		if !isMetadataUsage(member) || symbols.AnnotatesOthers(member) {
			continue
		}
		if a, ok := m.metadataAnnotation(memberScope(sym, scope), member); ok {
			out = append(out, a)
		}
	}
	return out
}

// memberScope is the scope the members of sym's body resolve names against,
// falling back to the scope sym itself was declared in.
func memberScope(sym *symbols.Symbol, outer *symbols.Scope) *symbols.Scope {
	if sym.Scope != nil {
		return sym.Scope
	}
	return outer
}

// isMetadataUsage reports whether node declares a metadata usage, in either
// spelling: `@M ...;` or `metadata m : M ...;`.
func isMetadataUsage(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.PrefixMetadata:
		return true
	case *ast.Usage:
		return n.Kind == ast.UsageMetadata
	default:
		return false
	}
}

// metadataAnnotation reads the annotation a metadata usage states, in either
// spelling, its names resolved in scope.
func (m *Model) metadataAnnotation(scope *symbols.Scope, decl ast.Node) (annotation, bool) {
	switch d := decl.(type) {
	case *ast.PrefixMetadata:
		return m.prefixAnnotation(scope, d)
	case *ast.Usage:
		return m.usageAnnotation(scope, d)
	default:
		return annotation{}, false
	}
}

// prefixAnnotation reads one prefix-metadata annotation.
func (m *Model) prefixAnnotation(scope *symbols.Scope, p *ast.PrefixMetadata) (annotation, bool) {
	if p == nil || p.Type == nil {
		return annotation{}, false
	}
	typ, ok := m.resolver.ResolveQualified(scope, p.Type)
	if !ok || typ == nil {
		return annotation{}, false
	}
	if resolved, aliasOK := m.resolver.ResolveAliasTarget(typ); aliasOK {
		typ = resolved
	} else {
		return annotation{}, false
	}
	a := m.annotationOfType(typ, scope, p.Body)
	a.node = p
	a.span = p.Span()
	a.scope = scope
	return a, true
}

// usageAnnotation reads one metadata-usage annotation, whose type is what the
// usage is typed by.
func (m *Model) usageAnnotation(scope *symbols.Scope, u *ast.Usage) (annotation, bool) {
	for _, rel := range u.Relationships {
		if rel == nil || rel.Kind != ast.RelTyping {
			continue
		}
		qn, ok := rel.Target.(*ast.QualifiedName)
		if !ok {
			continue
		}
		typ, ok := m.resolver.ResolveQualified(scope, qn)
		if !ok || typ == nil {
			continue
		}
		if resolved, aliasOK := m.resolver.ResolveAliasTarget(typ); aliasOK {
			typ = resolved
		} else {
			continue
		}
		a := m.annotationOfType(typ, bodyScope(u, scope), u.Members)
		a.node = u
		a.span = u.Span()
		a.scope = scope
		return a, true
	}
	return annotation{}, false
}

// annotationOfType is one annotation of metadata type typ, valued by what its
// body binds plus the defaults typ declares for what the body leaves unbound.
func (m *Model) annotationOfType(typ *symbols.Symbol, scope *symbols.Scope, body []ast.Node) annotation {
	return annotation{typ: typ, bound: m.annotationValues(scope, body), defaults: m.typeDefaults(typ)}
}

// typeDefaults is the value a metadata type declares for each of its features,
// memoized per type: an annotation inherits its type's values, and a workspace
// may annotate thousands of elements with one type.
func (m *Model) typeDefaults(typ *symbols.Symbol) map[string][]symbols.FilterValue {
	if typ == nil {
		return nil
	}
	defer m.own(typ).LeaveDoc()
	if cached, ok := m.metadataDefaults[typ]; ok {
		return cached
	}
	journal(m, m.metadataDefaults, typ, typ.Decl)
	m.metadataDefaults[typ] = nil
	var values map[string][]symbols.FilterValue
	for _, member := range m.MembersOf(typ) {
		value, ok := m.declaredDefault(member)
		if !ok {
			continue
		}
		name := SimpleSymbolName(member)
		if name == "" {
			continue
		}
		if _, valued := values[name]; valued {
			continue
		}
		if values == nil {
			values = make(map[string][]symbols.FilterValue)
		}
		values[name] = value
	}
	m.metadataDefaults[typ] = values
	return values
}

// declaredDefault returns the value member's declaration binds it to, read
// from its record when its document is recorded.
func (m *Model) declaredDefault(member *symbols.Symbol) ([]symbols.FilterValue, bool) {
	if member.Recorded() {
		if member.Facts.Default == nil && !member.Facts.Modifiers.Has(symbols.ModValued) {
			return nil, false
		}
		return member.Facts.Default, true
	}
	usage, ok := member.Decl.(*ast.Usage)
	if !ok || usage.Value == nil {
		return nil, false
	}
	return m.annotationSequence(member.OwnerScope, usage.Value), true
}

// MetadataDefaultOf returns the default a feature of a metadata definition or
// usage declares, one value per element of a sequence expression, as an
// annotation of that type reads it when it leaves the feature unbound; false
// for any other symbol.
func (m *Model) MetadataDefaultOf(sym *symbols.Symbol) ([]symbols.FilterValue, bool) {
	if m == nil || sym == nil || sym.OwnerScope == nil || !metadataTyped(sym.OwnerScope.Owner()) {
		return nil, false
	}
	return m.declaredDefault(sym)
}

// metadataTyped reports whether sym is a metadata definition or usage.
func metadataTyped(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if kind, ok := sym.DefinitionKind(); ok {
		return kind == ast.DefMetadata
	}
	kind, ok := sym.UsageKind()
	return ok && kind == ast.UsageMetadata
}

// bodyScope is the scope a metadata usage's body resolves names against. The
// usage's own scope is not reachable from its declaration, so the annotation's
// values are read against the scope the usage was declared in, which is the
// scope its type reference resolved in too.
func bodyScope(_ *ast.Usage, declared *symbols.Scope) *symbols.Scope { return declared }

// aboutAnnotations returns the annotations that `metadata m about sym;`
// declarations elsewhere in the workspace state about sym.
func (m *Model) aboutAnnotations(sym *symbols.Symbol) []annotation {
	about := m.annotationsAbout()
	// Usages may have resolved sym across re-indexed trees, to as many symbols
	// of one declaration; the declaration gathers what every one was told.
	if sym.Decl != nil {
		return m.aboutByDecl[sym.Decl]
	}
	return about[sym]
}

// AboutAnnotatedSymbols returns every element an `about` metadata usage
// annotates, in the deterministic order the index is built in — bundled
// library elements a workspace annotation targets included.
func (m *Model) AboutAnnotatedSymbols() []*symbols.Symbol {
	m.annotationsAbout()
	return m.aboutOrder
}

// annotationsAbout indexes every `about` metadata usage in the workspace by the
// element it annotates. It is built once: an `about` annotation is stated away
// from the element it applies to, so there is no way to it from the element
// itself.
func (m *Model) annotationsAbout() map[*symbols.Symbol][]annotation {
	if m.resolver == nil || m.resolver.Index() == nil {
		if m.aboutAnnots == nil {
			m.aboutAnnots = make(map[*symbols.Symbol][]annotation)
			m.aboutByDecl = make(map[ast.Node][]annotation)
		}
		return m.aboutAnnots
	}
	m.shared(sharedAbout, func() bool { return m.aboutAnnots != nil }, func() {
		if m.aboutShared == nil {
			m.buildAbout()
			return
		}
		m.aboutShared.once.Do(func() {
			m.buildAbout()
			m.aboutShared.annots, m.aboutShared.byDecl, m.aboutShared.order = m.aboutAnnots, m.aboutByDecl, m.aboutOrder
			m.aboutShared.usages = m.aboutUsages
		})
		m.aboutAnnots, m.aboutByDecl, m.aboutOrder = m.aboutShared.annots, m.aboutShared.byDecl, m.aboutShared.order
		m.aboutUsages = m.aboutShared.usages
	}, func() {
		m.aboutAnnots, m.aboutByDecl, m.aboutOrder, m.aboutShared = nil, nil, nil, nil
		m.aboutUsages = aboutUsages{}
	})
	return m.aboutAnnots
}

// AboutBuilding reports whether the `about` index is being built, when what the
// model answers about annotations — and the filters reading them — is partial.
func (m *Model) AboutBuilding() bool { return m.aboutBuilding }

// buildAbout indexes the `about` metadata usages of every gathered document.
func (m *Model) buildAbout() {
	m.aboutBuilding = true
	defer func() { m.aboutBuilding = false }()
	m.aboutAnnots = make(map[*symbols.Symbol][]annotation)
	m.aboutByDecl = make(map[ast.Node][]annotation)
	m.aboutUsages = aboutUsages{bySym: make(map[*symbols.Symbol][]*symbols.Symbol), byDecl: make(map[ast.Node][]*symbols.Symbol)}
	gathers := m.gathers()
	for _, doc := range m.gatheredDocs() {
		for _, sym := range gathers[doc].about {
			m.indexAboutUsage(sym)
		}
	}
}

// AboutIndex is the `about` annotation index built once and read by every model
// sharing it, so concurrent models over one index need not each build their own.
type AboutIndex struct {
	once   sync.Once
	annots map[*symbols.Symbol][]annotation
	byDecl map[ast.Node][]annotation
	order  []*symbols.Symbol
	usages aboutUsages
}

// NewAboutIndex is an about index no model has built yet.
func NewAboutIndex() *AboutIndex { return &AboutIndex{} }

// ShareAbout has m read its `about` annotations from shared, building it if m is
// the first to ask. The models sharing an index must be over one and the same
// symbol index, which must not change while they share it: a model whose index
// changes drops the shared one and indexes on its own from then on.
func (m *Model) ShareAbout(shared *AboutIndex) {
	if m == nil || shared == nil {
		return
	}
	m.aboutShared = shared
	m.aboutAnnots, m.aboutByDecl, m.aboutOrder = nil, nil, nil
	m.aboutUsages = aboutUsages{}
}

// indexAboutUsage records one `about` metadata usage against every element it
// annotates.
func (m *Model) indexAboutUsage(sym *symbols.Symbol) {
	if sym.Kind == symbols.SymbolMetadataUsage {
		for _, target := range m.aboutTargets(sym) {
			m.aboutUsages.add(target, sym)
		}
	}
	if sym.Recorded() {
		m.indexRecordedAboutUsage(sym)
		return
	}
	if !symbols.AnnotatesOthers(sym.Decl) {
		return
	}
	a, ok := m.metadataAnnotation(sym.OwnerScope, sym.Decl)
	if !ok {
		return
	}
	a.about = true
	m.indexAbout(a, m.annotatedElements(sym.OwnerScope, sym.Decl))
}

// indexRecordedAboutUsage indexes an `about` metadata usage a record carries:
// its one annotation, on the elements the record names.
func (m *Model) indexRecordedAboutUsage(sym *symbols.Symbol) {
	if sym.Facts.Annotation == nil || len(sym.Facts.About) == 0 {
		return
	}
	a, ok := m.annotationFromFacts(*sym.Facts.Annotation, sym.OwnerScope)
	if !ok {
		return
	}
	a.about = true
	var targets []aboutTarget
	for _, target := range m.recordedElements(nil, sym.Facts.About) {
		targets = append(targets, aboutTarget{sym: target})
	}
	m.indexAbout(a, targets)
}

// indexAbout files a as an annotation of each target, through the namespace
// the target was named by.
func (m *Model) indexAbout(a annotation, targets []aboutTarget) {
	for _, target := range targets {
		a.via, a.through = target.via, target.through
		if _, known := m.aboutAnnots[target.sym]; !known {
			m.aboutOrder = append(m.aboutOrder, target.sym)
		}
		m.aboutAnnots[target.sym] = append(m.aboutAnnots[target.sym], a)
		if target.sym.Decl != nil {
			m.aboutByDecl[target.sym.Decl] = append(m.aboutByDecl[target.sym.Decl], a)
		}
	}
}

// aboutUsages keys the `about` metadata usages by the element each annotates
// and by its declaration, whether or not the usage's type resolves.
type aboutUsages struct {
	bySym  map[*symbols.Symbol][]*symbols.Symbol
	byDecl map[ast.Node][]*symbols.Symbol
}

// add files usage as annotating target, once; an unresolved target is nil.
func (u aboutUsages) add(target, usage *symbols.Symbol) {
	if target == nil || slices.Contains(u.bySym[target], usage) {
		return
	}
	u.bySym[target] = append(u.bySym[target], usage)
	if target.Decl != nil && !slices.Contains(u.byDecl[target.Decl], usage) {
		u.byDecl[target.Decl] = append(u.byDecl[target.Decl], usage)
	}
}

// of is the usages annotating sym, gathered per declaration as aboutAnnotations is.
func (u aboutUsages) of(sym *symbols.Symbol) []*symbols.Symbol {
	if sym.Decl != nil {
		return u.byDecl[sym.Decl]
	}
	return u.bySym[sym]
}

// aboutTarget is one element an `about` clause names, with the namespace the
// clause reached it through when the name was qualified (nil otherwise, and
// for a recorded clause, whose site reads no layout).
type aboutTarget struct {
	sym, via *symbols.Symbol
	// through is every namespace the qualified name passes, outermost first, via last.
	through []*symbols.Symbol
}

// annotatedElements resolves the elements a metadata usage's `about` clause
// names.
func (m *Model) annotatedElements(scope *symbols.Scope, decl ast.Node) []aboutTarget {
	var out []aboutTarget
	for _, qn := range symbols.MetadataAboutRefs(decl) {
		target, ok := m.resolver.ResolveQualified(scope, qn)
		if !ok || target == nil {
			continue
		}
		var via *symbols.Symbol
		var through []*symbols.Symbol
		if n := len(qn.Parts); n > 1 {
			via, _ = m.resolver.PartSymbol(qn, n-2)
			for i := 0; i < n-1 && via != nil; i++ {
				if part, ok := m.resolver.PartSymbol(qn, i); ok && part != nil {
					through = append(through, part)
				}
			}
		}
		out = append(out, aboutTarget{sym: target, via: via, through: through})
	}
	return out
}

// annotationValues reads the feature values an annotation body binds, as in
// `@Safety{isMandatory = true;}`. A binding whose value is not a constant or an
// element reference is recorded with an unknown value, which a condition reading
// it reports as unevaluable rather than treating as absent.
func (m *Model) annotationValues(scope *symbols.Scope, body []ast.Node) map[string][]symbols.FilterValue {
	var values map[string][]symbols.FilterValue
	for _, member := range body {
		if mem, ok := member.(*ast.Membership); ok {
			member = mem.Member
		}
		usage, ok := member.(*ast.Usage)
		if !ok || usage.Value == nil {
			continue
		}
		name := boundFeatureName(usage)
		if name == "" {
			continue
		}
		if values == nil {
			values = make(map[string][]symbols.FilterValue)
		}
		values[name] = m.annotationSequence(scope, usage.Value)
	}
	return values
}

// annotationSequence evaluates the values an annotation binds a feature to: one
// per element of a sequence expression, else the one value the expression has.
func (m *Model) annotationSequence(scope *symbols.Scope, value ast.Node) []symbols.FilterValue {
	if seq, ok := value.(*ast.SequenceExpr); ok {
		out := make([]symbols.FilterValue, 0, len(seq.Elements))
		for _, element := range seq.Elements {
			out = append(out, m.annotationValue(scope, element))
		}
		return out
	}
	return []symbols.FilterValue{m.annotationValue(scope, value)}
}

// boundFeatureName is the annotation feature a body member binds: the name it
// declares, or the feature it redefines (`:>> isMandatory = true`).
func boundFeatureName(u *ast.Usage) string {
	if u.Ident.Name != "" {
		return u.Ident.Name
	}
	return redefinitionTargetName(u)
}

// redefinedFeatureName is the metadata feature a body member writes to: the one
// it redefines, which a name of its own renames rather than replaces.
func redefinedFeatureName(u *ast.Usage) string {
	if name := redefinitionTargetName(u); name != "" {
		return name
	}
	return u.Ident.Name
}

// redefinitionTargetName is the feature a `:>> f` clause names, or "".
func redefinitionTargetName(u *ast.Usage) string {
	for _, rel := range u.Relationships {
		if rel == nil || rel.Kind != ast.RelRedefines {
			continue
		}
		qn, ok := rel.Target.(*ast.QualifiedName)
		if !ok || len(qn.Parts) == 0 {
			continue
		}
		return qn.Parts[len(qn.Parts)-1].Text
	}
	return ""
}

// annotationValue evaluates one value an annotation binds: a constant, a
// quantity, or a reference to an element such as an enumeration literal, which
// is compared by identity.
func (m *Model) annotationValue(scope *symbols.Scope, value ast.Node) symbols.FilterValue {
	if v, ok := EvalConst(value); ok {
		return constValue(v)
	}
	if q, ok := m.EvalQuantity(scope, value); ok {
		return quantityValue(q)
	}
	switch e := value.(type) {
	case *ast.LiteralString:
		return symbols.FilterValue{Kind: symbols.FilterValueString, Str: source.StringValue(e.Value)}
	case *ast.FeatureReference:
		if sym, ok := m.resolver.ResolveQualified(scope, e.Name); ok && sym != nil {
			if fqn := m.fqnOf(sym); fqn != "" {
				return symbols.FilterValue{Kind: symbols.FilterValueRef, RefFQN: fqn}
			}
		}
	}
	return symbols.FilterValue{}
}

// ConstantFeatureValues returns a feature's ordered constant values. The error
// is a symbols.NeedsHydration when the value is written in a recorded document.
func (m *Model) ConstantFeatureValues(sym *symbols.Symbol, feature string) ([]symbols.FilterValue, bool, error) {
	if m == nil || sym == nil || feature == "" {
		return nil, false, nil
	}
	if values, ok := m.ReflectiveFeatureValues(sym, feature); ok {
		return values, true, nil
	}
	member, ok := m.LookupMember(sym, feature)
	if !ok || member == nil {
		return nil, false, nil
	}
	return m.constantFeatureValues(member, make(map[*symbols.Symbol]bool))
}

// ValuelessMemberYields reports whether feature names an inherited member or an owned connector end
// that states no value anywhere along its redefinitions.
func (m *Model) ValuelessMemberYields(sym *symbols.Symbol, feature string) bool {
	if m == nil || sym == nil || feature == "" {
		return false
	}
	member, ok := m.LookupMember(sym, feature)
	if !ok || member == nil {
		return false
	}
	if contributed, ok := m.LookupContributedMember(sym, feature); !(ok && contributed == member) && !declaresEnd(member) {
		return false
	}
	return m.statesNoValue(member, make(map[*symbols.Symbol]bool))
}

// statesNoValue mirrors constantFeatureValues' valueless path: member writes no value, and
// neither does any feature it redefines.
func (m *Model) statesNoValue(member *symbols.Symbol, seen map[*symbols.Symbol]bool) bool {
	if member == nil || seen[member] {
		return false
	}
	if _, implied := symbols.ImpliedFlowEndIndex(member); !implied && !member.DeclaresUsage() {
		return false
	}
	seen[member] = true
	defer delete(seen, member)
	if member.Recorded() && member.Facts.Modifiers.Has(symbols.ModValued) {
		return false
	}
	if usage, _ := member.Decl.(*ast.Usage); usage != nil && usage.Value != nil {
		return false
	}
	redefined := m.RedefinedFeatures(member)
	if len(redefined) == 0 {
		redefined = m.ImplicitParameterRedefinitions(member)
	}
	// An end's positional redefinitions hold beside an explicit `:>>` (KerML 8.3.3.3.4); one visit per general.
	generals := slices.Clone(redefined)
	for _, general := range m.implicitEndRedefinitions(member) {
		if !slices.Contains(generals, general) {
			generals = append(generals, general)
		}
	}
	redefined = generals
	for _, general := range redefined {
		if !m.statesNoValue(general, seen) {
			return false
		}
	}
	return true
}

// DeclaredFeatureValues returns a declared member feature's ordered constant
// values, never answering reflective metaclass features of the same name. The
// error is a symbols.NeedsHydration when the value is written in a recorded document.
func (m *Model) DeclaredFeatureValues(sym *symbols.Symbol, feature string) ([]symbols.FilterValue, bool, error) {
	if m == nil || sym == nil || feature == "" {
		return nil, false, nil
	}
	member, ok := m.LookupMember(sym, feature)
	if !ok || member == nil {
		return nil, false, nil
	}
	return m.constantFeatureValues(member, make(map[*symbols.Symbol]bool))
}

// DeclaredQuantityValueType is the quantity value type a declared member feature holds
// a quantity as, as evaluation holds it; nil when it declares none.
func (m *Model) DeclaredQuantityValueType(sym *symbols.Symbol, feature string) *symbols.Symbol {
	if m == nil || sym == nil || feature == "" {
		return nil
	}
	member, ok := m.LookupMember(sym, feature)
	if !ok || member == nil {
		return nil
	}
	types := m.FeatureTypes(member)
	if at := slices.IndexFunc(types, m.IsQuantityValueType); at >= 0 {
		return types[at]
	}
	return nil
}

// OwnFeatureValues returns the ordered constant values a feature's own
// valuation binds (KerML Feature::valuation): what its declaration writes, or
// what the features it redefines write when it writes none. Not a feature: ok
// is false. The error is a symbols.NeedsHydration for a recorded declaration.
func (m *Model) OwnFeatureValues(sym *symbols.Symbol) ([]symbols.FilterValue, bool, error) {
	if m == nil || sym == nil || !sym.IsFeature() {
		return nil, false, nil
	}
	return m.constantFeatureValues(sym, make(map[*symbols.Symbol]bool))
}

// constantFeatureValues reads the values member's declaration writes, or those
// of the features it redefines when it writes none. A recorded feature's record
// says whether it writes a value but not what: that reading needs its tree.
func (m *Model) constantFeatureValues(member *symbols.Symbol, seen map[*symbols.Symbol]bool) ([]symbols.FilterValue, bool, error) {
	if member == nil || seen[member] {
		return nil, false, nil
	}
	seen[member] = true
	defer delete(seen, member)
	if !member.DeclaresUsage() {
		return []symbols.FilterValue{{}}, true, nil
	}
	if member.Recorded() && member.Facts.Modifiers.Has(symbols.ModValued) {
		return nil, false, &symbols.NeedsHydration{Doc: member.DocName, Question: "the value " + symbols.FQNOf(member) + " declares"}
	}
	usage, _ := member.Decl.(*ast.Usage)
	if usage == nil || usage.Value == nil {
		var values []symbols.FilterValue
		found := false
		redefined := m.RedefinedFeatures(member)
		if len(redefined) == 0 {
			// A parameter redefines its general's parameter by position.
			redefined = m.ImplicitParameterRedefinitions(member)
		}
		for _, redefined := range redefined {
			inherited, ok, err := m.constantFeatureValues(redefined, seen)
			if err != nil {
				return nil, false, err
			}
			if !ok {
				continue
			}
			found = true
			values = append(values, inherited...)
		}
		if found {
			return values, true, nil
		}
		return nil, true, nil
	}
	if sequence, ok := usage.Value.(*ast.SequenceExpr); ok {
		values := make([]symbols.FilterValue, 0, len(sequence.Elements))
		for _, element := range sequence.Elements {
			if _, empty := element.(*ast.NullExpr); empty {
				continue
			}
			values = append(values, m.declaredValue(member.OwnerScope, element))
		}
		return m.heldAsDeclared(member, values), true, nil
	}
	if _, empty := usage.Value.(*ast.NullExpr); empty {
		return nil, true, nil
	}
	return m.heldAsDeclared(member, []symbols.FilterValue{m.declaredValue(member.OwnerScope, usage.Value)}), true, nil
}

// heldAsDeclared holds each exact Rational a Real-typed feature declares as its nearest
// binary64; one no binary64 holds stays undetermined, for evaluation to refuse.
func (m *Model) heldAsDeclared(member *symbols.Symbol, values []symbols.FilterValue) []symbols.FilterValue {
	isReal := false
	for _, typ := range m.FeatureTypes(member) {
		isReal = isReal || m.PrimTypeOf(typ) == PrimReal
	}
	if !isReal {
		return values
	}
	for i, value := range values {
		if value.Kind != symbols.FilterValueRational {
			continue
		}
		number, _ := FilterNumber(value)
		held, err := RealOf(number)
		if err != nil {
			values[i] = symbols.FilterValue{}
			continue
		}
		values[i] = symbols.FilterValue{Kind: symbols.FilterValueReal, Real: held.Real}
	}
	return values
}

// declaredValue is annotationValue for a feature's own value, where a reference
// to an attribute reads that attribute's value — as seen from the carrier when
// the attribute is one of its features — rather than naming it. A unit, an
// enumeration literal or a non-value element stays the element it names.
func (m *Model) declaredValue(scope *symbols.Scope, value ast.Node) symbols.FilterValue {
	result := m.annotationValue(scope, value)
	ref, ok := value.(*ast.FeatureReference)
	if result.Kind != symbols.FilterValueRef || !ok {
		return result
	}
	if sym, ok := m.resolver.ResolveQualified(scope, ref.Name); ok && m.readsValueOf(sym) {
		return symbols.FilterValue{}
	}
	return result
}

// readsValueOf reports whether a reference to sym denotes the value the attribute
// holds rather than the element sym itself: a unit and an enumeration literal are
// values by identity, a definition or an object feature is no value at all.
func (m *Model) readsValueOf(sym *symbols.Symbol) bool {
	if sym == nil || (!sym.Kind.IsAttributeLike() && sym.Kind != symbols.SymbolEnumerationUsage) {
		return false
	}
	return EnumerationOwning(sym) == nil && !m.IsMeasurementUnit(sym)
}

type metaclassLibrary uint8

const (
	kerMLMetaclass metaclassLibrary = iota
	sysMLMetaclass
	eitherMetaclass
)

func (m *Model) selectMetaclass(sym *symbols.Symbol, use func(string, metaclassLibrary) bool) {
	if sym == nil {
		return
	}
	// The feature a relationship's chain target denotes is a KerML Feature in
	// either language.
	if sym.Chain != nil {
		use("Feature", kerMLMetaclass)
		return
	}
	// An element held for an implied relationship: its connector, or a Feature.
	if sym.Inclusion != nil {
		if sym.Inclusion.Role == symbols.InclusionBindingConnector {
			use("BindingConnector", kerMLMetaclass)
		} else {
			use("Feature", kerMLMetaclass)
		}
		return
	}
	// A relationship written as notation is classified by the metaclass its
	// kind and owner's classification select.
	if sym.Implicit != nil {
		if m != nil {
			use(m.implicitMetaclassName(sym), eitherMetaclass)
		} else {
			use("Relationship", eitherMetaclass)
		}
		return
	}
	// `first x;` is the Membership of the member the body starts at (SysML.xtext InitialNodeMember), no feature.
	if symbols.IsFirstMarker(sym) {
		use("Membership", kerMLMetaclass)
		return
	}
	// A relationship written keyword-first is classified by its own kind in
	// either language, since no symbol kind distinguishes its forms.
	if rel, ok := sym.RelationshipDecl(); ok && use(relationshipMetaclassName(rel), kerMLMetaclass) {
		return
	}
	// A named multiplicity is a KerML element in either language, and a cached
	// one keeps the kind without the declaration.
	if sym.Kind == symbols.SymbolMultiplicity && use(MultiplicityMetaclassName(sym), kerMLMetaclass) {
		return
	}
	// A flow's declared payload is a KerML PayloadFeature in either language
	// (SysML v2.1 textual notation, FlowPayloadFeature: PayloadFeature : Feature).
	if m.IsFlowPayload(sym) && use("PayloadFeature", kerMLMetaclass) {
		return
	}
	isKerML := m.metaclassUsesKerML(sym)
	if isMetadataBodyFeature(sym) {
		if isKerML {
			use("Feature", kerMLMetaclass)
		} else {
			use(referenceUsageMetaclassName, sysMLMetaclass)
		}
		return
	}
	// Annotating elements and dependencies are KerML elements in either language.
	switch sym.Kind {
	case symbols.SymbolComment, symbols.SymbolDocumentation, symbols.SymbolTextualRepresentation,
		symbols.SymbolDependency, symbols.SymbolAlias:
		use(metaclassName(sym.Kind), kerMLMetaclass)
		return
	case symbols.SymbolPackage:
		// A `library package` is a KerML LibraryPackage in either language (KerML 1.0 §8.3.4.13.3).
		if symbols.IsLibraryPackage(sym) && use("LibraryPackage", kerMLMetaclass) {
			return
		}
	}
	if use(kermlMetaclassName(sym, isKerML), kerMLMetaclass) {
		return
	}
	// An extended definition (`#service def X`) is a SysML Definition however
	// its extension keywords name it (SysML.xtext).
	if sym.Kind == symbols.SymbolKerMLType && !isKerML && extendedDefinition(sym) && use("Definition", sysMLMetaclass) {
		return
	}
	use(sysmlMetaclassName(sym), sysMLMetaclass)
}

// isAssertedConstraint reports a constraint usage written `assert constraint c`
// or `assert c` (SysML.xtext AssertConstraintUsage), from its declaration or record.
// IsFlowPayload reports the payload a flow declares with `of p : T`; a recorded
// symbol carries it as ModPayloadFeature.
func (m *Model) IsFlowPayload(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Recorded() {
		return sym.Facts.Modifiers.Has(symbols.ModPayloadFeature)
	}
	if sym.Decl == nil || sym.OwnerScope == nil {
		return false
	}
	owner := sym.OwnerScope.Owner()
	if owner == nil {
		return false
	}
	flow, ok := owner.Decl.(*ast.Usage)
	return ok && flow.FlowEnds != nil && flow.FlowEnds.PayloadDecl != nil &&
		ast.Node(flow.FlowEnds.PayloadDecl) == sym.Decl
}

func isAssertedConstraint(sym *symbols.Symbol) bool {
	if sym.Kind != symbols.SymbolConstraintUsage {
		return false
	}
	if sym.Recorded() {
		return sym.Facts.Modifiers.Has(symbols.ModAssert)
	}
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usageAsserts(usage)
}

// usageAsserts is the `assert` of either spelling of an asserted constraint.
func usageAsserts(usage *ast.Usage) bool {
	return usage.Keyword == "assert" || usage.PrefixKeyword == "assert"
}

// UsageFormMetaclassName is the metaclass a usage's written form selects whatever
// its kind keyword (`event`, `exhibit`, `include`, prefix metadata alone), else "".
func UsageFormMetaclassName(sym *symbols.Symbol) string {
	var event, extended bool
	if sym.Recorded() {
		event, extended = sym.Facts.Modifiers.Has(symbols.ModEvent), sym.Facts.Modifiers.Has(symbols.ModExtendedUsage)
	} else if decl, ok := sym.Decl.(*ast.Usage); ok {
		event, extended = decl.IsEvent, decl.IsExtendedUsage()
	}
	switch {
	case event:
		return "EventOccurrenceUsage"
	case isExhibitedState(sym):
		return "ExhibitStateUsage"
	case isIncludedUseCase(sym):
		return "IncludeUseCaseUsage"
	case extended:
		return "Usage"
	}
	return ""
}

// sysmlMetaclassName is the SysML metaclass of sym's declaration: by its symbol
// kind, or by the declaration where the kind spans several (SysML.xtext).
func sysmlMetaclassName(sym *symbols.Symbol) string {
	if isVariantReferenceSymbol(sym) {
		return "ReferenceUsage"
	}
	if name := UsageFormMetaclassName(sym); name != "" && sym.Recorded() {
		return name
	}
	if isAssertedConstraint(sym) {
		return "AssertConstraintUsage"
	}
	if sym.IsConjugatedPortDefinition() {
		return "ConjugatedPortDefinition"
	}
	if sym.Expr != nil {
		if isExpressionParameterSymbol(sym) || sym.Expr.Role == symbols.ExpressionChainFeature {
			return "Feature"
		}
		return expressionElementMetaclassName(sym)
	}
	if isNamedTriggerPayload(sym) {
		// A trigger's payload parameter is a ReferenceUsage, named or not (SysML.xtext PayloadParameter).
		return "ReferenceUsage"
	}
	if name := declaredMetaclassName(sym); name != "" {
		return name
	}
	switch sym.Kind {
	case symbols.SymbolConnectorEnd:
		return ConnectorEndMetaclassName(sym)
	case symbols.SymbolUnknown:
		if kind, ok := sym.UsageKind(); ok {
			return usageMetaclassNames[kind]
		}
	case symbols.SymbolActionUsage:
		if sym.DeclaresTransition() {
			return usageMetaclassNames[ast.UsageTransition]
		}
	}
	if name := recordedNodeMetaclassName(sym); name != "" {
		return name
	}
	return metaclassName(sym.Kind)
}

// declaredMetaclassName is the metaclass sym's declaration node fixes, empty when its kind decides.
func declaredMetaclassName(sym *symbols.Symbol) string {
	switch decl := sym.Decl.(type) {
	case *ast.ForkNode:
		return "ForkNode"
	case *ast.JoinNode:
		return "JoinNode"
	case *ast.MergeNode:
		return "MergeNode"
	case *ast.DecisionNode:
		return "DecisionNode"
	case *ast.IfActionNode:
		return "IfActionUsage"
	case *ast.IfBranchNode:
		return "ActionUsage"
	case *ast.WhileLoopActionNode:
		if IsLoopVariable(sym) {
			// The loop variable shares the loop's node (SysML 8.3.16.7 loopVariable).
			return "ReferenceUsage"
		}
		if decl.Kind == ast.LoopFor {
			return "ForLoopActionUsage"
		}
		return "WhileLoopActionUsage"
	case *ast.AssignmentActionNode:
		return "AssignmentActionUsage"
	case *ast.TerminateStatement:
		return "TerminateActionUsage"
	case *ast.PerformActionNode, *ast.ActionExecutionNode:
		return "PerformActionUsage"
	case *ast.SendStatement:
		return "SendActionUsage"
	case *ast.ControlFlowEdge:
		return "TransitionUsage"
	case *ast.Usage:
		if IsFlowPayload(sym) {
			return "PayloadFeature"
		}
		if name := UsageFormMetaclassName(sym); name != "" {
			return name
		}
		if decl.IsExhibitedState() {
			return "ExhibitStateUsage"
		}
		if decl.IsIncludedUseCase() {
			return "IncludeUseCaseUsage"
		}
	}
	return ""
}

// recordedNodeMetaclassName is the control-node metaclass a recorded symbol's facts name, empty for any other symbol.
func recordedNodeMetaclassName(sym *symbols.Symbol) string {
	if !sym.Recorded() {
		return ""
	}
	switch sym.Facts.Node {
	case symbols.NodeFork:
		return "ForkNode"
	case symbols.NodeJoin:
		return "JoinNode"
	case symbols.NodeMerge:
		return "MergeNode"
	case symbols.NodeDecision:
		return "DecisionNode"
	}
	return ""
}

// extendedDefinition reports whether sym is an extended definition: a
// `#kw def X` declaration, parsed as a def-keyworded Definition with no kind
// keyword (SysML.xtext ExtendedDefinition).
func extendedDefinition(sym *symbols.Symbol) bool {
	if sym.Recorded() {
		return sym.Facts.Node == symbols.NodeDefinition &&
			sym.Facts.Keyword == "" && sym.Facts.DefKind == ast.DefClass
	}
	d, ok := sym.Decl.(*ast.Definition)
	return ok && d.Keyword == "" && d.HasDefKeyword
}

// isExhibitedState reports whether sym is an `exhibit state s : S;` or an
// `exhibit s;` (SysML.xtext ExhibitStateUsage).
func isExhibitedState(sym *symbols.Symbol) bool {
	if sym.Recorded() {
		return sym.Facts.UsageKind == ast.UsageState &&
			(sym.Facts.Keyword == "exhibit" || sym.Facts.Keyword == "exhibit state")
	}
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.IsExhibitedState()
}

// isIncludedUseCase reports whether sym is an `include use case u : U;` or an
// `include u;` (SysML.xtext IncludeUseCaseUsage).
func isIncludedUseCase(sym *symbols.Symbol) bool {
	if sym.Recorded() {
		return sym.Facts.Modifiers.Has(symbols.ModInclude)
	}
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.IsIncludedUseCase()
}

// ConnectorEndMetaclassName is the SysML metaclass of a connector end: a
// PortUsage as an interface's end, a ReferenceUsage otherwise (SysML.xtext).
func ConnectorEndMetaclassName(sym *symbols.Symbol) string {
	if _, ok := symbols.ImpliedFlowEndIndex(sym); ok {
		return "FlowEnd"
	}
	if sym.OwnerScope != nil {
		if kind, ok := connectorKind(sym.OwnerScope); ok && kind == ast.UsageInterface {
			return metaclassName(symbols.SymbolPortUsage)
		}
		if IsMessageEnd(sym) {
			// A message's ends are the event occurrences it relates (SysML.xtext MessageEventMember).
			return "EventOccurrenceUsage"
		}
		if _, ok := symbols.ImpliedFlowEndIndex(sym); ok {
			return "FlowEnd"
		}
	}
	return referenceUsageMetaclassName
}

// IsFlowPayload reports whether sym is the payload feature a flow's `of` clause
// gives it: declared there (`of p : T`), or implied by a payload type (`of T`).
func IsFlowPayload(sym *symbols.Symbol) bool {
	if sym == nil || sym.OwnerScope == nil {
		return false
	}
	decl, ok := sym.Decl.(*ast.Usage)
	if !ok {
		return false
	}
	flow, ok := sym.OwnerScope.Node().(*ast.Usage)
	if !ok || flow.Kind != ast.UsageFlow || flow.FlowEnds == nil {
		return false
	}
	if flow.FlowEnds.PayloadDecl == decl {
		return true
	}
	return flow.FlowEnds.PayloadDecl == nil && len(decl.Relationships) == 1 &&
		decl.Relationships[0].Kind == ast.RelTyping && decl.Relationships[0].Target == flow.FlowEnds.Payload
}

// MessageEndReference is the node a message's `from`/`to` end names: the event occurrence it relates.
func MessageEndReference(end *symbols.Symbol) ast.Node {
	if !IsMessageEnd(end) {
		return nil
	}
	return ast.EndTarget(end.Decl)
}

// IsMessageEnd reports whether sym is a `from`/`to` end of a message, declared by
// the node naming the event it relates (SysML.xtext MessageEventMember).
func IsMessageEnd(sym *symbols.Symbol) bool {
	if sym == nil || sym.Kind != symbols.SymbolConnectorEnd || sym.OwnerScope == nil {
		return false
	}
	if _, clause := sym.Decl.(*ast.ConnectorEnd); clause {
		return false
	}
	usage, ok := sym.OwnerScope.Node().(*ast.Usage)
	return ok && usage.Kind == ast.UsageFlow && usage.Keyword == "message" && usage.FlowEnds != nil
}

// usageMetaclassNames maps the usage kinds the symbol taxonomy keeps no kind
// of their own for to their SysML metaclasses (SysML.xtext).
var usageMetaclassNames = map[ast.UsageKind]string{
	ast.UsageBinding:    "BindingConnectorAsUsage",
	ast.UsageTransition: "TransitionUsage",
}

// isMetadataBodyFeature reports whether sym is a feature a metadata body declares,
// at any depth, other than a metadata feature annotating the body's owner.
func isMetadataBodyFeature(sym *symbols.Symbol) bool {
	kind, ok := sym.UsageKind()
	if !ok || kind == ast.UsageMetadata {
		return false
	}
	for scope := sym.OwnerScope; scope != nil; {
		if scope.BodyLocal() {
			_, prefix := scope.Node().(*ast.PrefixMetadata)
			return prefix
		}
		owner := scope.Owner()
		if owner == nil {
			return false
		}
		if owner.Kind == symbols.SymbolMetadataUsage {
			return true
		}
		if !owner.DeclaresUsage() {
			return false
		}
		scope = owner.OwnerScope
	}
	return false
}

// referenceUsageMetaclassName is the SysML metaclass of a usage written with no kind.
const referenceUsageMetaclassName = "ReferenceUsage"

// sysmlMetaclass is the library element declaring the named SysML metaclass,
// or nil for an unnamed or undeclared one.
func (m *Model) sysmlMetaclass(name string) *symbols.Symbol {
	if name == "" {
		return nil
	}
	if meta := m.libraryTypeByFQN(m.metaclassFQN(sysmlMetaclassPrefix, name)); meta != nil {
		return meta
	}
	return m.libraryTypeByFQN(name)
}

// metaclassFQN is prefix+name, kept per model so that classifying an element builds no name.
func (m *Model) metaclassFQN(prefix, name string) string {
	key := [2]string{prefix, name}
	if fqn, ok := m.metaclassFQNs[key]; ok {
		return fqn
	}
	fqn := prefix + name
	m.metaclassFQNs[key] = fqn
	return fqn
}

// kermlMetaclass is the library element declaring the named KerML metaclass,
// or nil for an unnamed or undeclared one.
func (m *Model) kermlMetaclass(name string) *symbols.Symbol {
	if name == "" {
		return nil
	}
	for _, prefix := range kermlMetaclassPrefixes {
		if meta := m.libraryTypeByFQN(m.metaclassFQN(prefix, name)); meta != nil {
			return meta
		}
	}
	return nil
}

// connectorKind is the usage kind of the connector whose scope owns an end,
// from the scope's node or, for a recorded connector, its owner's record.
func connectorKind(scope *symbols.Scope) (ast.UsageKind, bool) {
	if usage, ok := scope.Node().(*ast.Usage); ok {
		return usage.Kind, true
	}
	if owner := scope.Owner(); owner != nil && owner.Recorded() {
		return owner.UsageKind()
	}
	return 0, false
}

// relationshipMetaclassName is the metaclass of a keyword-first relationship,
// which conjugation writes as a form of its own (KerML §7.2).
func relationshipMetaclassName(rel symbols.RelationshipDecl) string {
	if rel.Conjugated {
		return "Conjugation"
	}
	return relationshipMetaclassNames[rel.Kind]
}

// MultiplicityMetaclassName is the metaclass of a named multiplicity: a range
// (`multiplicity m [1..2]`) is a MultiplicityRange, a subset a Multiplicity.
func MultiplicityMetaclassName(sym *symbols.Symbol) string {
	if decl, ok := symbols.ImpliedDeclOf(sym); ok {
		if decl.Form == symbols.ImpliedMultiplicityRange {
			return "MultiplicityRange"
		}
		return "Multiplicity"
	}
	if sym.Recorded() {
		// A multiplicity member's record carries bounds exactly when it declared a range.
		if sym.Facts.Multiplicity != nil {
			return "MultiplicityRange"
		}
		return "Multiplicity"
	}
	if mult, ok := sym.Decl.(*ast.MultiplicityDecl); ok && mult.Range != nil {
		return "MultiplicityRange"
	}
	return "Multiplicity"
}

// relationshipMetaclassNames maps the kind of a relationship written
// keyword-first to the KerML metaclass classifying it (KerML §7.2).
var relationshipMetaclassNames = map[ast.RelationshipKind]string{
	ast.RelSpecializes: "Specialization",
	ast.RelTyping:      "FeatureTyping",
	ast.RelSubsets:     "Subsetting",
	ast.RelRedefines:   "Redefinition",
	ast.RelInverseOf:   "FeatureInverting",
	ast.RelFeaturedBy:  "TypeFeaturing",
	ast.RelDisjoint:    "Disjoining",
}

// sysmlMetaclassPrefix qualifies the reflective metadata types of the SysML
// abstract syntax, which the standard library declares in SysML::Systems and
// re-exports through SysML.
const sysmlMetaclassPrefix = "SysML::Systems::"

// kermlMetaclassPrefixes qualify the KerML abstract syntax metaclasses, which
// the library declares across KerML's three packages.
var kermlMetaclassPrefixes = []string{"KerML::Kernel::", "KerML::Core::", "KerML::Root::"}

// kermlMetaclassNames maps a KerML declaration keyword to the metaclass it
// implies (KerML 1.1 §8.2, §9.2).
var kermlMetaclassNames = map[string]string{
	"type":         "Type",
	"classifier":   "Classifier",
	"class":        "Class",
	"struct":       "Structure",
	"assoc":        "Association",
	"association":  "Association",
	"assoc struct": "AssociationStructure",
	"datatype":     "DataType",
	"behavior":     "Behavior",
	"function":     "Function",
	"predicate":    "Predicate",
	"interaction":  "Interaction",
	"metaclass":    "Metaclass",
	"metadata":     "MetadataFeature",
	"feature":      "Feature",
	"step":         "Step",
	"expr":         "Expression",
	"bool":         "BooleanExpression",
	"inv":          "Invariant",
	"connector":    "Connector",
	"binding":      "BindingConnector",
	"bind":         "BindingConnector",
	"flow":         "Flow",
	"message":      "Flow",
	"succession":   "Succession",
	"multiplicity": "Multiplicity",
}

// kermlMetaclassName is the metaclass the keyword of sym's KerML declaration
// implies, or "" for a declaration written in SysML or restored from a cache,
// which is classified by its symbol kind instead.
func kermlMetaclassName(sym *symbols.Symbol, isKerML bool) string {
	if !isKerML {
		return ""
	}
	if sym.Kind == symbols.SymbolSuccessionFlowUsage {
		// A `succession flow` also orders its ends (KerML.xtext SuccessionFlow).
		return "SuccessionFlow"
	}
	if sym.Recorded() {
		switch sym.Facts.Node {
		case symbols.NodeDefinition, symbols.NodeUsage:
			if name := kermlMetaclassNames[sym.Facts.Keyword]; name != "" {
				return name
			}
			if sym.Facts.Node == symbols.NodeUsage {
				return "Feature"
			}
			return ""
		case symbols.NodePrefixMetadata:
			return kermlMetaclassNames["metadata"]
		case symbols.NodeConnectorEnd, symbols.NodeCrossFeature:
			return kermlMetaclassNames["feature"]
		}
		return ""
	}
	switch d := sym.Decl.(type) {
	case *ast.Definition:
		return kermlMetaclassNames[d.Keyword]
	case *ast.Usage:
		if name := kermlMetaclassNames[d.Keyword]; name != "" {
			return name
		}
		return "Feature"
	case *ast.BodyExpr:
		// Body-expression parameters are features but have no Usage declaration node.
		if sym.Kind.IsFeature() {
			return "Feature"
		}
	case *ast.PrefixMetadata:
		return kermlMetaclassNames["metadata"]
	case *ast.ConnectorEnd, *ast.CrossFeatureMember:
		return kermlMetaclassNames["feature"]
	}
	return ""
}

// Metaclass is the library element declaring the SysML or KerML metaclass of
// the simple name, or nil where the loaded libraries declare none.
func (m *Model) Metaclass(name string) *symbols.Symbol {
	if m == nil || name == "" {
		return nil
	}
	if meta := m.libraryTypeByFQN(m.metaclassFQN(sysmlMetaclassPrefix, name)); meta != nil {
		return meta
	}
	return m.kermlMetaclass(name)
}

// MetaclassOf is the reflective metaclass classifying sym's declaration — the
// library element `x meta T` yields an instance of — or nil where none is known.
func (m *Model) MetaclassOf(sym *symbols.Symbol) *symbols.Symbol {
	if m == nil || sym == nil {
		return nil
	}
	return m.metaclassOf(sym)
}

func (m *Model) metaclassOf(sym *symbols.Symbol) *symbols.Symbol {
	meta, _ := m.classifyMetaclass(sym)
	return meta
}

// MetaclassNameOf names the reflective metaclass, even when its library is not loaded.
func (m *Model) MetaclassNameOf(sym *symbols.Symbol) string {
	meta, name := m.classifyMetaclass(sym)
	if meta != nil {
		return meta.Name
	}
	if name == "" && sym != nil && sym.Kind == symbols.SymbolKerMLType {
		return kermlMetaclassNames[sym.Keyword()]
	}
	return name
}

func (m *Model) classifyMetaclass(sym *symbols.Symbol) (meta *symbols.Symbol, name string) {
	m.selectMetaclass(sym, func(candidate string, library metaclassLibrary) bool {
		if candidate == "" {
			return false
		}
		if name == "" {
			name = candidate
		}
		if m == nil {
			return true
		}
		switch library {
		case kerMLMetaclass:
			meta = m.kermlMetaclass(candidate)
		case sysMLMetaclass:
			meta = m.sysmlMetaclass(candidate)
		case eitherMetaclass:
			meta = m.Metaclass(candidate)
		}
		return meta != nil
	})
	return meta, name
}

func (m *Model) metaclassUsesKerML(sym *symbols.Symbol) bool {
	if m != nil && m.resolver != nil && m.resolver.Index() != nil {
		return m.isKerMLDoc(sym)
	}
	switch source.KindOf(sym.DocName) {
	case source.KindKerML:
		return true
	case source.KindSysML:
		return false
	}
	return kermlKeyword(keywordOf(sym))
}

// ReflectiveElements reads an element-valued metaclass feature of sym as the
// elements it holds, in model order; ok is false where the feature is not derived.
func (m *Model) ReflectiveElements(sym *symbols.Symbol, feature string) ([]*symbols.Symbol, bool) {
	if m == nil || sym == nil {
		return nil, false
	}
	// A reflected relationship object answers only the features its metaclass
	// owns; no generic Element path applies to a synthetic symbol.
	if sym.Implicit != nil {
		return m.implicitRelationshipElements(sym, feature)
	}
	if rel, ok := sym.RelationshipDecl(); ok {
		if elems, derived := m.relationshipMemberElements(sym, rel, feature); derived {
			return elems, true
		}
	}
	if elems, ok := m.implicitOwnerElements(sym, feature); ok {
		return elems, true
	}
	if sym.Kind == symbols.SymbolAlias {
		if elems, ok := m.aliasMembershipElements(sym, feature); ok {
			return elems, true
		}
	}
	if elems, ok := m.namespaceRelationshipElements(sym, feature); ok {
		return elems, true
	}
	if elems, ok := m.annotatingElementElements(sym, feature); ok {
		return elems, true
	}
	if elems, ok := m.requirementElements(sym, feature); ok {
		return elems, true
	}
	if elems, ok := m.parameterElements(sym, feature); ok {
		return elems, true
	}
	if elems, ok := m.transitionElements(sym, feature); ok {
		return elems, true
	}
	if elems, ok := m.sendElements(sym, feature); ok {
		return elems, true
	}
	if elems, ok, handled := m.featureChainElements(sym, feature); handled {
		return elems, ok
	}
	if elems, ok, handled := m.typeOperandElements(sym, feature); handled {
		return elems, ok
	}
	if elems, ok, handled := m.expressionElements(sym, feature); handled {
		return elems, ok
	}
	switch feature {
	case "owningNamespace":
		if !m.reflectiveMetaclassConforms(sym, "Element") {
			return nil, false
		}
		owner := m.ownerOf(sym)
		if owner == nil {
			owner = m.rootNamespaceOwner(sym)
		}
		if owner == nil || !m.reflectiveMetaclassConforms(owner, "Namespace") {
			return nil, true
		}
		return []*symbols.Symbol{owner}, true
	case "owningType":
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false
		}
		owner := m.ownerOf(sym)
		if owner == nil || !m.reflectiveMetaclassConforms(owner, "Type") || !m.ownedThroughFeatureMembership(owner, sym) {
			return nil, true
		}
		return []*symbols.Symbol{owner}, true
	case "owningUsage", "owningDefinition":
		// Usage::owningType when it is a Usage, respectively a Definition (SysML v2 §8.3.6.4).
		if !m.reflectiveMetaclassConforms(sym, "Usage") {
			return nil, false
		}
		owning := "Definition"
		if feature == "owningUsage" {
			owning = "Usage"
		}
		owner := m.ownerOf(sym)
		if owner == nil || !m.reflectiveMetaclassConforms(owner, owning) || !m.ownedThroughFeatureMembership(owner, sym) {
			return nil, true
		}
		return []*symbols.Symbol{owner}, true
	case "usage", "directedUsage":
		// The Usages among a Usage's or Definition's `feature`, respectively `directedFeature`.
		if !m.reflectiveMetaclassConforms(sym, "Usage") && !m.reflectiveMetaclassConforms(sym, "Definition") {
			return nil, false
		}
		base := "feature"
		if feature == "directedUsage" {
			base = "directedFeature"
		}
		features, ok := m.ReflectiveElements(sym, base)
		if !ok {
			return nil, false
		}
		usages := []*symbols.Symbol{}
		for _, member := range features {
			if m.reflectiveMetaclassConforms(member, "Usage") {
				usages = append(usages, member)
			}
		}
		return usages, true
	case "featuringType":
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false
		}
		var out []*symbols.Symbol
		if m.includesImplied {
			// A feature the derivation says nothing of answers as by default.
			if out = m.includedFeaturingTypes(sym); len(out) != 0 || sym.Inclusion != nil {
				return out, true
			}
		}
		// The declared types come first and the owning type after, as DerivedFeaturingTypes orders them.
		for _, target := range m.FeaturingTypes(sym) {
			if m.reflectiveMetaclassConforms(target, "Type") && !containsElement(out, target) {
				out = append(out, target)
			}
		}
		// A `member` feature has no FeatureMembership, so its holder does not feature it (KerML 8.3.3.3.4).
		if owner := m.ownerOf(sym); owner != nil && m.reflectiveMetaclassConforms(owner, "Type") && !m.IsTypeFeatureMember(sym) {
			for _, implied := range m.variantFeaturingTypes(sym, owner) {
				if !containsElement(out, implied) {
					out = append(out, implied)
				}
			}
		}
		return out, true
	case "individualDefinition":
		if !m.reflectiveMetaclassConforms(sym, "OccurrenceUsage") {
			return nil, false
		}
		for _, definition := range m.definitionTypedFeatures(sym, "occurrenceDefinition") {
			if value, ok := m.ReflectiveFeatureValue(definition, "isIndividual"); ok && value.Kind == symbols.FilterValueBool && value.Bool {
				return []*symbols.Symbol{definition}, true
			}
		}
		return nil, true
	case "metaclass":
		if !m.reflectiveMetaclassConforms(sym, "MetadataFeature") {
			return nil, false
		}
		return m.conformingTypes(sym, "Metaclass"), true
	case "endFeature", "ownedEndFeature", "connectorEnd":
		// Connector::connectorEnd redefines Type::endFeature.
		metaclass := "Type"
		if feature == "connectorEnd" {
			metaclass = "Connector"
		}
		if !m.reflectiveMetaclassConforms(sym, metaclass) {
			return nil, false
		}
		if held, _, ok := m.ImpliedBinding(sym); ok {
			// An implied binding connector owns the two ends held for it.
			return held[:], true
		}
		// An end with no symbol of its own holds its position as a nil entry.
		var ends []*symbols.Symbol
		for _, end := range m.EndFeatures(sym) {
			if end != nil && (feature != "ownedEndFeature" || m.ownerOf(end) == sym) {
				ends = append(ends, end)
			}
		}
		return ends, true
	case "ownedTypeFeaturing", "ownedFeatureInverting":
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false
		}
		if feature == "ownedTypeFeaturing" {
			return m.ownedImplicitRelationships(sym, typeFeaturingMetaclass), true
		}
		return m.ownedImplicitRelationships(sym, featureInvertingMetaclass), true
	case "owningFeatureMembership":
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false
		}
		if membership := m.OwningMembership(sym); membership != nil && m.reflectiveMetaclassConforms(membership, "FeatureMembership") {
			return []*symbols.Symbol{membership}, true
		}
		return []*symbols.Symbol{}, true
	case "endOwningType":
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false
		}
		isEnd, ok := m.ReflectiveFeatureValue(sym, "isEnd")
		if !ok {
			return nil, false
		}
		if isEnd.Kind != symbols.FilterValueBool || !isEnd.Bool {
			return []*symbols.Symbol{}, true
		}
		return m.ReflectiveElements(sym, "owningType")
	case "variantMembership", "variant":
		// The VariantMemberships a Usage or Definition owns, respectively their variant usages.
		if !m.reflectiveMetaclassConforms(sym, "Usage") && !m.reflectiveMetaclassConforms(sym, "Definition") {
			return nil, false
		}
		out := []*symbols.Symbol{}
		for _, membership := range m.OwnedMemberships(sym) {
			if !m.reflectiveMetaclassConforms(membership, "VariantMembership") {
				continue
			}
			if feature == "variantMembership" {
				out = append(out, membership)
			} else if membership.Implicit != nil && membership.Implicit.Member != nil {
				out = append(out, membership.Implicit.Member)
			}
		}
		return out, true
	case "owner":
		if _, marker := m.InitialNodeTarget(sym); marker {
			// A `first a;` marker is a Membership its namespace owns directly.
			return noRelationshipOwner()
		}
		if sym.Inclusion != nil {
			return []*symbols.Symbol{sym.Inclusion.Owner}, true
		}
		if parts := m.namedTriggerPayloadParts(sym); parts != nil {
			return []*symbols.Symbol{parts.accepter}, true
		}
		if owner := ownerSymbol(sym); owner != nil {
			return []*symbols.Symbol{owner}, true
		}
		if root := m.rootNamespaceOwner(sym); root != nil {
			return []*symbols.Symbol{root}, true
		}
		return nil, true
	case "ownedMember":
		return m.withHeldMembers(sym, m.owningMembershipMembers(sym), false), true
	case "multiplicity":
		if !m.reflectiveMetaclassConforms(sym, "Type") {
			return nil, false
		}
		return m.withDefaultMultiplicityMember(sym, m.multiplicityMembersOf(sym)), true
	case "ownedElement":
		return m.withHeldMembers(sym, m.ownedElementsOf(sym), false), true
	case "member":
		members := m.withDefaultMultiplicityMember(sym, leadWithPrefixMetadata(sym, m.leadWithNodeParameters(sym, m.withSynthesizedMembers(sym, m.withFlowEndFeature(sym, m.withConstraintResult(sym, m.withTransitionParts(sym, m.membersIncludingAnonymous(sym))))))))
		return m.withHeldMembers(sym, members, false), true
	case "feature":
		features := m.nodeParameters(sym)
		for _, member := range m.withSynthesizedMembers(sym, m.withFlowEndFeature(sym, m.withConstraintResult(sym, m.withTransitionParts(sym, m.membersIncludingAnonymous(sym))))) {
			if (member.IsFeature() || isExpressionSymbol(member)) && !slices.Contains(features, member) && m.ownedThroughFeatureMembership(m.ownerOf(member), member) {
				features = append(features, member)
			}
		}
		return m.withHeldMembers(sym, features, true), true
	case "documentation":
		return m.documentationSymbols(sym), true
	case "relatedFeature", "sourceFeature", "targetFeature":
		if feature == "targetFeature" && isExpressionSymbol(sym) {
			return m.expressionReferencedElements(sym, feature), true
		}
		if !m.reflectiveMetaclassConforms(sym, "Connector") || m.successionEndUnrepresented(sym) {
			return nil, false
		}
		return m.connectorRelatedFeatures(sym, feature), true
	case "relatedElement", "source", "target":
		if m.reflectiveMetaclassConforms(sym, "Association") {
			return m.AssociationRelatedTypes(sym, feature), true
		}
		return m.declaredRelationshipEnds(sym, feature)
	case "ownedRelatedElement", "owningRelatedElement":
		// A declared connector or association relates features and types it does not own;
		// its own owner is a membership's.
		if !m.reflectiveMetaclassConforms(sym, "Relationship") {
			return nil, false
		}
		return []*symbols.Symbol{}, true
	case "valuation":
		// KerML 8.3.3.3.5 Feature::valuation: the FeatureValue among the
		// feature's owned memberships, if its declaration has a value part.
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false
		}
		value := m.ValueExpression(sym)
		if value == nil {
			return []*symbols.Symbol{}, true
		}
		for _, membership := range m.OwnedMemberships(sym) {
			if membership.Implicit != nil && membership.Implicit.Member == value {
				return []*symbols.Symbol{membership}, true
			}
		}
		return []*symbols.Symbol{}, true
	case "ownedFeature":
		features := append([]*symbols.Symbol(nil), m.expressionOwnedParts(sym)...)
		for _, param := range m.nodeParameters(sym) {
			if !slices.Contains(features, param) {
				features = append(features, param)
			}
		}
		for _, member := range m.withSynthesizedMembers(sym, m.withFlowEndFeature(sym, m.withConstraintResult(sym, m.withTransitionParts(sym, ownedMembersOf(sym))))) {
			if (member.IsFeature() || isExpressionSymbol(member)) && !slices.Contains(features, member) && m.ownedThroughFeatureMembership(sym, member) {
				features = append(features, member)
			}
		}
		return m.withHeldMembers(sym, features, true), true
	case "type":
		if !sym.IsFeature() {
			return nil, false
		}
		return m.reflectiveFeatureTypes(sym), true
	case "client", "supplier":
		dep, ok := sym.Decl.(*ast.Dependency)
		if !ok {
			return nil, false
		}
		if feature == "client" {
			return m.dependencyEnds(sym, dep.Clients), true
		}
		return m.dependencyEnds(sym, dep.Suppliers), true
	case "representedElement":
		if _, ok := sym.Decl.(*ast.TextualRepresentation); !ok || sym.OwnerScope == nil || sym.OwnerScope.Owner() == nil {
			return nil, false
		}
		return []*symbols.Symbol{sym.OwnerScope.Owner()}, true
	}
	// A usage's `nested*` and a definition's `owned*` derive its owned usages of
	// the metaclass the suffix names (see reflective_usages.go).
	if elems, ok := m.reflectiveOwnedUsages(sym, feature); ok {
		return elems, true
	}
	if typed, ok := reflectiveDefinitionFeatures[feature]; ok {
		if !m.reflectiveMetaclassConforms(sym, typed.owner) {
			return nil, false
		}
		return m.definitionTypedFeatures(sym, feature), true
	}
	return nil, false
}

// featureChainElements reads a Feature's ownedFeatureChaining, featureTarget, crossFeature and
// chainingFeature; handled is false for other features and for a non-Feature's ownedFeatureChaining.
func (m *Model) featureChainElements(sym *symbols.Symbol, feature string) (elems []*symbols.Symbol, ok, handled bool) {
	switch feature {
	case "ownedFeatureChaining":
		if (sym.Expr != nil && sym.Expr.Role == symbols.ExpressionChainFeature) || sym.Chain != nil {
			return m.OwnedRelationships(sym), true, true
		}
		if written, _ := m.declaredChain(sym); written > 0 || m.impliedChainingFeatures(sym) != nil {
			// A held chain owns the implied relationships of a feature beside its chainings.
			return m.ownedImplicitRelationships(sym, featureChainingMetaclass), true, true
		}
		if m.reflectiveMetaclassConforms(sym, "Feature") {
			return []*symbols.Symbol{}, true, true
		}
		return nil, false, false
	case "featureTarget":
		// The last chaining feature of a chain, else the feature itself (KerML 1.1 §8.3.3.3.4).
		if sym.Expr != nil && sym.Expr.Role == symbols.ExpressionChainFeature {
			if chain := m.ChainingFeatures(sym); len(chain) > 0 {
				return []*symbols.Symbol{chain[len(chain)-1]}, true, true
			}
		}
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false, true
		}
		if chain := m.chainingFeaturesOf(sym); len(chain) > 0 {
			return []*symbols.Symbol{chain[len(chain)-1]}, true, true
		}
		return []*symbols.Symbol{sym}, true, true
	case "crossFeature":
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false, true
		}
		elems, ok = m.crossFeatureElements(sym)
		return elems, ok, true
	case "chainingFeature":
		if sym.Expr != nil && sym.Expr.Role == symbols.ExpressionChainFeature {
			return m.ChainingFeatures(sym), true, true
		}
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false, true
		}
		return m.chainingFeaturesOf(sym), true, true
	}
	return nil, false, false
}

// crossFeatureElements is the second chaining feature of the crossed feature chain
// (`g crosses f.sub` → sub), else the end's owned cross feature (KerML 1.1 §8.3.3.3.4).
func (m *Model) crossFeatureElements(sym *symbols.Symbol) ([]*symbols.Symbol, bool) {
	crossed := []*symbols.Symbol{}
	relationships := m.ownedImplicitRelationships(sym, crossSubsetting)
	for _, rel := range relationships {
		targets, ok := m.ReflectiveElements(rel, "crossedFeature")
		if !ok {
			return nil, false
		}
		for _, target := range targets {
			if chain, ok := m.ReflectiveElements(target, "chainingFeature"); ok && len(chain) >= 2 {
				crossed = append(crossed, chain[1])
			}
		}
	}
	if len(relationships) == 0 {
		if owned := m.OwnedCrossFeature(sym); owned != nil {
			crossed = append(crossed, owned)
		}
	}
	return crossed, true
}

// typeOperandElements reads a Type's unioningType, intersectingType and differencingType;
// handled is false for any other feature.
func (m *Model) typeOperandElements(sym *symbols.Symbol, feature string) (elems []*symbols.Symbol, ok, handled bool) {
	var operands func(*symbols.Symbol) []*symbols.Symbol
	switch feature {
	case "unioningType":
		operands = m.UnioningTypes
	case "intersectingType":
		operands = m.IntersectingTypes
	case "differencingType":
		operands = m.DifferencingTypes
	default:
		return nil, false, false
	}
	if !m.reflectiveMetaclassConforms(sym, "Type") {
		return nil, false, true
	}
	return operands(sym), true, true
}

// expressionElements reads an Expression's argument, referent, function and
// referencedElement; handled is false for any other feature.
func (m *Model) expressionElements(sym *symbols.Symbol, feature string) (elems []*symbols.Symbol, ok, handled bool) {
	switch feature {
	case "argument", "referent", "function", "referencedElement":
	default:
		return nil, false, false
	}
	if !isExpressionSymbol(sym) {
		return nil, false, true
	}
	switch feature {
	case "argument":
		return m.ExpressionArguments(sym), true, true
	case "function":
		// Only an instantiation expression has a function; a metadata
		// access files its referenced element at the same slot.
		switch sym.Decl.(type) {
		case *ast.InvocationExpr, *ast.ConstructorExpr:
		default:
			return nil, false, true
		}
	case "referencedElement":
		if _, isAccess := sym.Decl.(*ast.MetadataAccessExpr); !isAccess {
			return nil, false, true
		}
		feature = "function"
	}
	return m.expressionReferencedElements(sym, feature), true, true
}

type reflectiveDefinitionFeature struct {
	owner  string
	target string
}

var reflectiveDefinitionFeatures = map[string]reflectiveDefinitionFeature{
	"occurrenceDefinition":       {owner: "OccurrenceUsage", target: "Class"},
	"itemDefinition":             {owner: "ItemUsage", target: "Structure"},
	"partDefinition":             {owner: "PartUsage", target: "PartDefinition"},
	"portDefinition":             {owner: "PortUsage", target: "PortDefinition"},
	"actionDefinition":           {owner: "ActionUsage", target: "Behavior"},
	"attributeDefinition":        {owner: "AttributeUsage", target: "DataType"},
	"stateDefinition":            {owner: "StateUsage", target: "Behavior"},
	"constraintDefinition":       {owner: "ConstraintUsage", target: "Predicate"},
	"requirementDefinition":      {owner: "RequirementUsage", target: "RequirementDefinition"},
	"calculationDefinition":      {owner: "CalculationUsage", target: "Function"},
	"caseDefinition":             {owner: "CaseUsage", target: "CaseDefinition"},
	"analysisCaseDefinition":     {owner: "AnalysisCaseUsage", target: "AnalysisCaseDefinition"},
	"verificationCaseDefinition": {owner: "VerificationCaseUsage", target: "VerificationCaseDefinition"},
	"useCaseDefinition":          {owner: "UseCaseUsage", target: "UseCaseDefinition"},
	"viewDefinition":             {owner: "ViewUsage", target: "ViewDefinition"},
	"viewpointDefinition":        {owner: "ViewpointUsage", target: "ViewpointDefinition"},
	"renderingDefinition":        {owner: "RenderingUsage", target: "RenderingDefinition"},
	"metadataDefinition":         {owner: "MetadataUsage", target: "Metaclass"},
	"flowDefinition":             {owner: "FlowUsage", target: "Interaction"},
	"connectionDefinition":       {owner: "ConnectionUsage", target: "AssociationStructure"},
	"interfaceDefinition":        {owner: "InterfaceUsage", target: "InterfaceDefinition"},
	"allocationDefinition":       {owner: "AllocationUsage", target: "AllocationDefinition"},
	"enumerationDefinition":      {owner: "EnumerationUsage", target: "EnumerationDefinition"},
}

func (m *Model) reflectiveMetaclassConforms(sym *symbols.Symbol, name string) bool {
	if sym == nil {
		return false
	}
	meta := m.MetaclassOf(sym)
	target := m.Metaclass(name)
	return meta != nil && target != nil && m.Conforms(meta, target)
}

// IsActionUsageButNoState reports whether sym's metaclass is a kind of ActionUsage and no
// kind of StateUsage; where no library declares the metaclasses, its symbol kind tells.
func (m *Model) IsActionUsageButNoState(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if m.Metaclass("ActionUsage") == nil {
		return sym.Kind.IsActionUsage()
	}
	return m.reflectiveMetaclassConforms(sym, "ActionUsage") && !m.reflectiveMetaclassConforms(sym, "StateUsage")
}

func (m *Model) ownsSubjectParameter(sym *symbols.Symbol) bool {
	return m.reflectiveMetaclassConforms(sym, "CaseDefinition") ||
		m.reflectiveMetaclassConforms(sym, "CaseUsage") ||
		m.reflectiveMetaclassConforms(sym, "RequirementDefinition") ||
		m.reflectiveMetaclassConforms(sym, "RequirementUsage")
}

func (m *Model) ownsObjectiveRequirement(sym *symbols.Symbol) bool {
	return m.reflectiveMetaclassConforms(sym, "CaseDefinition") ||
		m.reflectiveMetaclassConforms(sym, "CaseUsage")
}

func (m *Model) directedFeatures(sym *symbols.Symbol, directions ...ast.FeatureDirection) []*symbols.Symbol {
	allowed := make(map[ast.FeatureDirection]bool, len(directions))
	for _, direction := range directions {
		allowed[direction] = true
	}
	var out []*symbols.Symbol
	for _, member := range m.membersIncludingAnonymous(sym) {
		direction, ok := ReflectiveDirection(member)
		if ok && allowed[direction] {
			out = append(out, member)
		}
	}
	return out
}

func includeSubjectParameterInOrder(m *Model, owner *symbols.Symbol, values []*symbols.Symbol) []*symbols.Symbol {
	subject := m.SubjectParameterOf(owner)
	if subject == nil {
		return values
	}
	members := m.membersIncludingAnonymous(owner)
	subjectPosition := -1
	memberPositions := make(map[*symbols.Symbol]int, len(members))
	for i, member := range members {
		memberPositions[member] = i
		if member == subject {
			subjectPosition = i
		}
	}
	ordered := make([]*symbols.Symbol, 0, len(values)+1)
	for _, value := range values {
		if value != subject {
			ordered = append(ordered, value)
		}
	}
	position := len(ordered)
	if subjectPosition >= 0 {
		for i, value := range ordered {
			if valuePosition, ok := memberPositions[value]; ok && valuePosition > subjectPosition {
				position = i
				break
			}
		}
	} else if m.ownerOf(subject) == owner && subject.Decl != nil {
		for i, value := range ordered {
			if value != nil && value.OwnerScope == subject.OwnerScope &&
				subject.DeclSpan.Offset < value.DeclSpan.Offset {
				position = i
				break
			}
		}
	}
	out := make([]*symbols.Symbol, 0, len(ordered)+1)
	out = append(out, ordered[:position]...)
	out = append(out, subject)
	out = append(out, ordered[position:]...)
	return out
}

func (m *Model) reflectiveFeatureTypes(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	if types, isAnnotation := m.prefixMetadataTypes(sym); isAnnotation {
		return types
	}
	return m.FeatureTypeSetWithImplied(sym)
}

// prefixMetadataTypes is the metadata type a `#M` / `@M {…}` annotation names: the one
// FeatureTyping of the MetadataUsage it declares (SysML v2 8.3.15.3); isAnnotation is false for any other symbol.
func (m *Model) prefixMetadataTypes(sym *symbols.Symbol) (types []*symbols.Symbol, isAnnotation bool) {
	if sym.Recorded() && sym.Facts.Node == symbols.NodePrefixMetadata {
		if typ := m.recordedElement(sym.Facts.MetadataType); typ != nil {
			return []*symbols.Symbol{typ}, true
		}
		return nil, true
	}
	prefix, ok := sym.Decl.(*ast.PrefixMetadata)
	if !ok {
		return nil, false
	}
	if annot, resolved := m.prefixAnnotation(sym.OwnerScope, prefix); resolved && annot.typ != nil {
		return []*symbols.Symbol{annot.typ}, true
	}
	return nil, true
}

// FunctionTypes: the Functions among a feature's effective types (declared, inherited, or implied
// by its kind) — those typing an expression that instantiates it (KerML 8.3.4.7.3).
func (m *Model) FunctionTypes(sym *symbols.Symbol) []*symbols.Symbol {
	return m.conformingTypes(sym, "Function")
}

func (m *Model) conformingTypes(sym *symbols.Symbol, target string) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, typ := range m.reflectiveFeatureTypes(sym) {
		if m.reflectiveMetaclassConforms(typ, target) {
			out = append(out, typ)
		}
	}
	return out
}

func (m *Model) definitionTypedFeatures(sym *symbols.Symbol, feature string) []*symbols.Symbol {
	typed, ok := reflectiveDefinitionFeatures[feature]
	if !ok {
		return nil
	}
	return m.conformingTypes(sym, typed.target)
}

// dependencyEnds is the elements one side of a dependency names, in order; a
// name resolving to nothing is a resolver diagnostic, not an element.
func (m *Model) dependencyEnds(sym *symbols.Symbol, names []*ast.QualifiedName) []*symbols.Symbol {
	ends := make([]*symbols.Symbol, 0, len(names))
	for _, name := range names {
		if end, ok := m.resolver.ResolveQualified(sym.OwnerScope, name); ok && end != nil {
			ends = append(ends, m.resolver.AliasedElement(end))
		}
	}
	return ends
}

// ownedElementsOf is Element::ownedElement: the members sym's body declares,
// the named ones in declaration order and then those declared without a
// name, its documentation, and the chaining features its relationships own.
func (m *Model) ownedElementsOf(sym *symbols.Symbol) []*symbols.Symbol {
	var members []*symbols.Symbol
	if value := m.ValueExpression(sym); value != nil {
		// The value expression leads the body's elements, as its FeatureValue
		// leads the body's memberships.
		members = append(members, value)
	}
	members = append(members, m.expressionOwnedElements(sym)...)
	members = append(members, m.constructorResultFeatures(sym)...)
	members = append(members, m.accessFeatures(sym)...)
	members = leadWithPrefixMetadata(sym, append(members, m.leadWithNodeParameters(sym, m.withSynthesizedMembers(sym, m.withFlowEndFeature(sym, m.withConstraintResult(sym, m.withTransitionParts(sym, ownedMembersOf(sym))))))...))
	seen := make(map[*symbols.Symbol]bool, len(members))
	for _, member := range members {
		seen[member] = true
	}
	if sym.Scope != nil {
		sym.Scope.ForEachAnonymousMember(func(member *symbols.Symbol) bool {
			if member.Kind != symbols.SymbolAlias && !seen[member] {
				seen[member] = true
				members = append(members, member)
			}
			return true
		})
	}
	for _, doc := range m.documentationSymbols(sym) {
		if !seen[doc] {
			seen[doc] = true
			members = append(members, doc)
		}
	}
	// A relationship's chain target is an element the declaration owns through
	// the relationship (`::> a.b`), KerML 8.3.2.1.
	for _, rel := range m.ImplicitRelationships(sym) {
		if chain := m.chainTargetFeature(rel); chain != nil && !seen[chain] {
			seen[chain] = true
			members = append(members, chain)
		}
	}
	return m.withDefaultMultiplicityMember(sym, members)
}

// AssociationRelatedTypes derives the Association::relatedType, sourceType and targetType that redefine
// relatedElement, source and target (KerML 8.3.4.4.2): its ends' types in order, the first the source.
func (m *Model) AssociationRelatedTypes(sym *symbols.Symbol, feature string) []*symbols.Symbol {
	related := []*symbols.Symbol{}
	for _, end := range m.EndFeatures(sym) {
		related = append(related, m.reflectiveFeatureTypes(end)...)
	}
	switch feature {
	case "source":
		return related[:min(len(related), 1)]
	case "target":
		if len(related) < 2 {
			return []*symbols.Symbol{}
		}
		return distinctSymbols(related[1:])
	}
	return related
}

// distinctSymbols keeps the first occurrence of each symbol in order: a relationship's target,
// unlike its relatedElement, is a unique list (KerML 8.3.2.1), as the pilot derives it.
func distinctSymbols(syms []*symbols.Symbol) []*symbols.Symbol {
	seen := make(map[*symbols.Symbol]bool, len(syms))
	out := make([]*symbols.Symbol, 0, len(syms))
	for _, sym := range syms {
		if seen[sym] {
			continue
		}
		seen[sym] = true
		out = append(out, sym)
	}
	return out
}

// connectorEndRedefinition names the Connector property that redefines each Relationship end property.
var connectorEndRedefinition = map[string]string{"relatedElement": "relatedFeature", "source": "sourceFeature", "target": "targetFeature"}

// connectorRelatedFeatures derives Connector::relatedFeature per KerML 8.3.4.5.3: each
// end's ownedReferenceSubsetting.subsettedFeature (the chain Feature for a chained end).
func (m *Model) connectorRelatedFeatures(sym *symbols.Symbol, feature string) []*symbols.Symbol {
	byEnd := m.ConnectorRelatedFeaturesByEnd(sym)
	ends := m.EndFeatures(sym)
	var paths []ConnectorEndPath
	if !sym.Recorded() {
		paths = m.reflectiveConnectorEndPaths(sym)
	}
	// An end written with no reference has no entry (KerML 8.3.4.5.3): the first end referencing one is the source.
	kept := make([]*symbols.Symbol, 0, len(byEnd))
	for i, target := range byEnd {
		if target != nil || !m.endWritesNoReference(sym, ends, paths, i) {
			kept = append(kept, target)
		}
	}
	byEnd = kept
	// An end whose reference names nothing leaves its own position unanswered: the ends after it stay targets.
	switch feature {
	case "sourceFeature":
		byEnd = byEnd[:min(len(byEnd), 1)]
	case "targetFeature":
		byEnd = byEnd[min(len(byEnd), 1):]
	}
	var related []*symbols.Symbol
	for _, target := range byEnd {
		if target != nil {
			related = append(related, target)
		}
	}
	if feature == "targetFeature" && len(related) > 0 {
		return distinctSymbols(related)
	}
	return related
}

// endWritesNoReference reports the end at position as written with no reference, not one naming nothing: a flow's
// bare end, or a declared `end e1;`, own or inherited. A record keeps no unresolved reference and reads the same.
func (m *Model) endWritesNoReference(connector *symbols.Symbol, ends []*symbols.Symbol, paths []ConnectorEndPath, position int) bool {
	if isFlowUsage(connector) {
		usage, written := connector.Decl.(*ast.Usage)
		if connector.Recorded() || !written || usage.FlowEnds == nil || position > 1 || usage.Keyword == "message" {
			return position >= len(paths) || len(paths[position].Features) > 0
		}
		end := usage.FlowEnds.From
		if position == 1 {
			end = usage.FlowEnds.To
		}
		// The bare end's name is the flow feature its own redefines, resolved or not (SysML.xtext FlowEnd).
		prefix, _ := ast.FlowEndSegments(end)
		return prefix == nil
	}
	if position >= len(ends) || position < len(paths) {
		return false
	}
	end := ends[position]
	if end == nil || end.Kind == symbols.SymbolConnectorEnd {
		return false
	}
	if _, minted := symbols.ImpliedConnectorEndIndex(end); minted {
		return false
	}
	return end.Recorded() || referenceSubsettingTarget(end) == nil
}

// ConnectorRelatedFeaturesByEnd is the feature each end of the connector sym
// references, by end position, nil for an end referencing none; relatedFeature
// is these without the nils, and a library record keeps them by position.
func (m *Model) ConnectorRelatedFeaturesByEnd(sym *symbols.Symbol) []*symbols.Symbol {
	if _, related, ok := m.ImpliedBinding(sym); ok {
		return related[:]
	}
	if m == nil || sym == nil || !m.reflectiveMetaclassConforms(sym, "Connector") {
		return nil
	}
	ends := m.EndFeatures(sym)
	var paths []ConnectorEndPath
	var successionEnds, recorded []*symbols.Symbol
	if sym.Recorded() {
		// A recorded end with no symbol of its own (`connect a to b`) answers the
		// feature its record names at its position; so do ends all inherited (a flow's).
		recorded = m.recordedPositions(sym.Facts.RelatedFeatures)
		for i := range recorded {
			if chain := m.recordedEndChainFeature(sym, i); chain != nil {
				recorded[i] = chain
			}
		}
	} else {
		paths = m.reflectiveConnectorEndPaths(sym)
		if len(ends) == 0 {
			// A succession owning no end feature (a succession flow's inherited ends) is read from what it sequences.
			successionEnds, _ = m.connectorSuccessionRelatedFeatures(sym)
		}
	}
	count := max(len(ends), len(paths), len(successionEnds), len(recorded))
	if count == 0 {
		return nil
	}
	related := make([]*symbols.Symbol, count)
	for i := range related {
		var target *symbols.Symbol
		if i < len(ends) {
			target = m.EndReferencedFeature(ends[i])
		}
		if target == nil && i < len(recorded) {
			target = recorded[i]
		}
		// A message's ends own no end feature of their own: the feature its
		// `from`/`to` path reaches stands in for the end's reference.
		if target == nil && i < len(paths) && len(paths[i].Features) > 0 {
			target = m.flowEndReferencedFeature(sym, i, paths[i].Features)
		}
		if target == nil && i < len(successionEnds) {
			target = successionEnds[i]
		}
		related[i] = target
	}
	return related
}

// flowEndReferencedFeature is the feature the end at position references: before the payload for a flow end (`flow a.x to b.y` relates
// a and b, SysML v2.1 §8.3.16.6; the chain a.b for `a.b.x`; none for a bare `a`), the one reached for a message's or connector's.
func (m *Model) flowEndReferencedFeature(sym *symbols.Symbol, position int, path []*symbols.Symbol) *symbols.Symbol {
	if usage, ok := sym.Decl.(*ast.Usage); ok && usage.Kind == ast.UsageFlow && usage.Keyword != "message" {
		switch {
		case len(path) == 2:
			return path[0]
		case len(path) > 2:
			return m.flowEndChainFeature(sym, position)
		}
		return nil
	}
	return path[len(path)-1]
}

// EndReferencedFeature is the subsettedFeature of end's ownedReferenceSubsetting: the
// chain Feature for a chained end, else the feature named; nil when unresolved.
func (m *Model) EndReferencedFeature(end *symbols.Symbol) *symbols.Symbol {
	if m == nil || end == nil {
		return nil
	}
	for _, rel := range m.ownedImplicitRelationships(end, referenceSubsetting) {
		if _, target, ok := m.implicitRelationshipEnds(rel); ok {
			return target
		}
	}
	if _, minted := symbols.ImpliedSuccessionEndIndex(end); minted {
		// A `then` succession's source end references the occurrence before it without owning the subsetting.
		target, _ := m.successionEndReference(end)
		return target
	}
	return m.ReferencedFeature(end)
}

func (m *Model) reflectiveConnectorEndPaths(sym *symbols.Symbol) []ConnectorEndPath {
	if usage, ok := sym.Decl.(*ast.Usage); ok &&
		usage.Kind == ast.UsageFlow && usage.Keyword == "message" && usage.FlowEnds != nil {
		return []ConnectorEndPath{
			{Name: "source", Features: m.attachmentPath(sym.OwnerScope, ast.EndTarget(usage.FlowEnds.From))},
			{Name: "target", Features: m.attachmentPath(sym.OwnerScope, ast.EndTarget(usage.FlowEnds.To))},
		}
	}
	return m.ConnectorEndPaths(sym)
}

func (m *Model) connectorSuccessionRelatedFeatures(sym *symbols.Symbol) (related []*symbols.Symbol, unrepresented bool) {
	related, unrepresented = m.successionEndFeatureTargets(sym)
	if len(related) == 0 {
		return related, unrepresented
	}
	for i, chained := range successionChainedEnds(sym.Decl) {
		if chained && i < len(related) {
			// A chained end references the chain Feature it owns, which no element stands for yet.
			related[i], unrepresented = nil, true
		}
	}
	return related, unrepresented
}

// successionEndFeatureTargets is the featureTarget of what each end of the succession sym references: the feature
// written, or the last step of a chain (KerML 1.1 §8.3.3.3.4 deriveFeatureFeatureTarget).
func (m *Model) successionEndFeatureTargets(sym *symbols.Symbol) (targets []*symbols.Symbol, unrepresented bool) {
	if sym == nil || sym.Recorded() || sym.Decl == nil || sym.OwnerScope == nil {
		return nil, false
	}
	switch decl := sym.Decl.(type) {
	case *ast.Usage:
		if decl.Kind != ast.UsageSuccession && !decl.IsSuccessionFlow() {
			return nil, false
		}
	case *ast.SuccessionEdge, *ast.InitialNode, *ast.ControlFlowEdge, *ast.TransitionMember:
	default:
		return nil, false
	}
	owner := m.ownerOf(sym)
	if owner == nil {
		return nil, false
	}
	for _, end := range m.successionEndsOf(sym, owner) {
		target, missing := m.successionEndTarget(sym, owner, end)
		unrepresented = unrepresented || missing
		targets = append(targets, target)
	}
	return targets, unrepresented
}

// successionEndsOf is the source and target of the succession sym declares in owner: none when no succession is.
func (m *Model) successionEndsOf(sym, owner *symbols.Symbol) []ActionSuccessionEnd {
	for _, succession := range m.ActionSuccessions(owner) {
		if succession.Decl == sym.Decl {
			return []ActionSuccessionEnd{succession.Source, succession.Target}
		}
	}
	members := []ast.Node{sym.Decl}
	if trans, ok := sym.Decl.(*ast.TransitionMember); ok && trans.Source == nil && owner.Decl == sym.Decl {
		// A sourceless transition's succession leaves a member of the body declaring the transition.
		if body := m.ownerOf(owner); body != nil {
			members = bodyMembers(body)
		}
	}
	for _, succession := range m.DeclaredSuccessions(sym.OwnerScope, owner, members) {
		if succession.Decl == sym.Decl {
			return []ActionSuccessionEnd{succession.Source, succession.Target}
		}
	}
	return nil
}

// successionEndTarget is the element an end of sym's succession targets; unrepresented reports a
// `then done;` or `first start;` end no element stands for yet, whose position stays nil.
func (m *Model) successionEndTarget(sym, owner *symbols.Symbol, end ActionSuccessionEnd) (target *symbols.Symbol, unrepresented bool) {
	if end.Symbol != nil || end.Node == nil {
		return end.Symbol, false
	}
	if target = memberSymbol(sym.OwnerScope, end.Node); target != nil {
		return target, false
	}
	// A state's `entry action e;` declares the action it performs, which a `then` after it leaves.
	if entry, ok := end.Node.(*ast.EntryMember); ok && len(entry.Actions) == 1 {
		if target = memberSymbol(sym.OwnerScope, memberDecl(entry.Actions[0])); target != nil {
			return target, false
		}
	}
	// `then assign x := 1;` sequences the statement itself, which the structure
	// reflects as a node of the owner's body (statementNodes); a decision's branch is a
	// transition owning its succession, which leaves a node of the body the branch is written in.
	for body := owner; body != nil; body = m.statementOwner(body) {
		for _, statement := range m.statementNodes(body) {
			if statement.Decl == end.Node {
				return statement, false
			}
		}
	}
	// `then done;` and `first start;` reach the library's done and start the
	// action inherits; a member no element stands for yet leaves its position nil.
	switch node := end.Node.(type) {
	case *ast.FinalNode:
		target = m.actionSymbolNamed(sym.OwnerScope, owner, "done")
	case *ast.InitialNode:
		target = m.actionSymbolNamed(sym.OwnerScope, owner, node.Name())
	}
	return target, target == nil
}

// successionEndNames are the names the succession decl writes for its source and target, nil for one it leaves out.
func successionEndNames(decl ast.Node) (names [2]*ast.QualifiedName) {
	switch d := decl.(type) {
	case *ast.InitialNode:
		names = [2]*ast.QualifiedName{d.First, d.Successor}
	case *ast.TransitionMember:
		names = [2]*ast.QualifiedName{d.Source, d.Target}
	case *ast.SuccessionEdge:
		names[1] = d.Target
	}
	return names
}

// successionChainedEnds reports which end of the succession decl is written as a feature chain (`first a.b then c.d;`).
func successionChainedEnds(decl ast.Node) (chained [2]bool) {
	for i, name := range successionEndNames(decl) {
		chained[i] = name != nil && slices.ContainsFunc(name.Parts, func(part ast.NameSegment) bool { return part.Chained })
	}
	return chained
}

// successionEndUnrepresented reports whether an end of the succession sym names a member the symbol
// model has no element for (a statement, an entry action), a zero position in a record: relatedFeature is unanswered.
func (m *Model) successionEndUnrepresented(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Recorded() {
		if sym.Kind != symbols.SymbolSuccessionUsage || sym.Facts == nil {
			return false
		}
		return slices.ContainsFunc(sym.Facts.RelatedFeatures, symbols.ElementRef.IsZero)
	}
	if _, unrepresented := m.connectorSuccessionRelatedFeatures(sym); unrepresented {
		return true
	}
	// So is an end the succession mints that references nothing though the name written for it, if any, resolves.
	for _, end := range m.EndFeatures(sym) {
		if written, ok := m.mintedSuccessionEnd(end); ok && !written.Unresolved && m.EndReferencedFeature(end) == nil {
			return true
		}
	}
	return false
}

// ownedMembersOf is every element sym's own body declares, in declaration order:
// an alias is a membership rather than an element, and a name registered twice
// (short and primary) is one element.
// withDefaultMultiplicityMember adds the Multiplicity sym states (MultiplicityMember):
// a written range at its clause, the implicit [1..1] last.
func (m *Model) withDefaultMultiplicityMember(sym *symbols.Symbol, members []*symbols.Symbol) []*symbols.Symbol {
	member := m.MultiplicityMember(sym)
	if member == nil {
		return members
	}
	offset := member.DeclSpan.Offset
	if IsDefaultMultiplicity(member) {
		if !defaultMultiplicityFirst(sym) {
			return append(members, member)
		}
		offset = sym.DeclSpan.Offset
	}
	at := clausePosition(members, offset)
	members = append(members, nil)
	copy(members[at+1:], members[at:])
	members[at] = member
	return members
}

// multiplicityMembersOf is the `multiplicity` members a type declares (KerML 8.3.3.1.10
// Type::multiplicity, an owned member that is a Multiplicity); a usage's own range or default
// follows them (withDefaultMultiplicityMember).
func (m *Model) multiplicityMembersOf(sym *symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, member := range ownedMembersOf(sym) {
		if member.Kind == symbols.SymbolMultiplicity {
			out = append(out, member)
		}
	}
	return out
}

// owningMembershipMembers is Namespace::ownedMember, the members of sym's owned
// OwningMemberships (KerML 8.3.2.4.5 deriveNamespaceOwnedMember) but its FeatureValue's.
func (m *Model) owningMembershipMembers(sym *symbols.Symbol) []*symbols.Symbol {
	var members []*symbols.Symbol
	value := m.ValueExpression(sym)
	seen := map[*symbols.Symbol]bool{value: true}
	for _, membership := range m.OwnedMemberships(sym) {
		if membership.Implicit == nil || membership.Implicit.Form != symbols.ImplicitMembership {
			continue
		}
		if member := membership.Implicit.Member; member != nil && !seen[member] {
			seen[member] = true
			members = append(members, member)
		}
	}
	return members
}

// leadWithNodeParameters are the parameters the accept, send or control action sym owns, then
// members without those parameters: one the action declares, as an accept's payload, stands once.
func (m *Model) leadWithNodeParameters(sym *symbols.Symbol, members []*symbols.Symbol) []*symbols.Symbol {
	params := m.nodeParameters(sym)
	if len(params) == 0 {
		return members
	}
	out := slices.Clone(params)
	for _, member := range members {
		if !slices.Contains(params, member) {
			out = append(out, member)
		}
	}
	return out
}

func ownedMembersOf(sym *symbols.Symbol) []*symbols.Symbol {
	if sym.Scope == nil {
		return nil
	}
	var members []*symbols.Symbol
	seen := make(map[*symbols.Symbol]bool)
	forEachMemberPrefixFirst(sym.Scope, func(member *symbols.Symbol) bool {
		if member.Kind != symbols.SymbolAlias && !seen[member] && !ownedThroughAnnotation(sym, member) && !symbols.IsFirstMarker(member) {
			seen[member] = true
			members = append(members, member)
		}
		return true
	})
	return members
}

// membersIncludingAnonymous is Namespace::member: the named and anonymous
// members Members reports, in declaration order, with inherited members that
// no feature of sym redefines and that are not private.
func (m *Model) membersIncludingAnonymous(sym *symbols.Symbol) []*symbols.Symbol {
	members := m.Members(sym)
	out := make([]*symbols.Symbol, 0, len(members))
	seen := make(map[*symbols.Symbol]bool, len(members))
	for _, member := range members {
		element := member.Symbol
		if symbols.IsFirstMarker(element) {
			// A `first x;` marker's Membership makes its start a member — once, as a
			// Namespace::member is a set — in place of the marker, which masks the start it names.
			element = m.firstMarkerStart(sym, element)
		}
		if element == nil || seen[element] {
			continue
		}
		seen[element] = true
		out = append(out, element)
	}
	return out
}

// isTriggerAcceptPayload reports the payload parameter synthesized for a transition's trigger accept,
// the first of the accept's parameters; its receiver is the second.
func isTriggerAcceptPayload(sym *symbols.Symbol) bool {
	owner := sym.Expr.Owner
	return sym.Expr.Role == symbols.ExpressionPayload && sym.Expr.Index == 0 &&
		owner != nil && owner.Expr != nil && owner.Expr.Role == symbols.ExpressionTriggerAction
}

// ReflectiveDirection is the direction sym's feature declaration states
// (Feature::direction); ok is false where sym declares no feature.
func ReflectiveDirection(sym *symbols.Symbol) (ast.FeatureDirection, bool) {
	if sym != nil && sym.Expr != nil {
		// An expression's synthesized parameters are directed as the
		// conversion writes them; the expression itself declares no direction.
		switch sym.Expr.Role {
		case symbols.ExpressionParameter:
			return ast.DirIn, true
		case symbols.ExpressionResult:
			return ast.DirOut, true
		case symbols.ExpressionPayload:
			if isTriggerAcceptPayload(sym) {
				return ast.DirInOut, true
			}
			return ast.DirIn, true
		case symbols.ExpressionTransitionLinkParameter, symbols.ExpressionLoopBody:
			return ast.DirIn, true
		}
		return ast.DirNone, true
	}
	if isWrittenLoopBody(sym) || isWrittenBranch(sym) {
		// A loop's body is its parameter (SysML.xtext ActionBodyParameterMember).
		return ast.DirIn, true
	}
	if IsMessageEnd(sym) {
		// A message's `from` and `to` events are its parameters (SysML.xtext MessageEventMember; KerML 8.3.4.6.4 parameterDirection).
		return ast.DirIn, true
	}
	if sym != nil && sym.Recorded() {
		if !sym.IsFeature() {
			return ast.DirNone, false
		}
		if sym.Facts.Direction == ast.DirNone && hasDefaultInputParameterDirection(sym) {
			return ast.DirIn, true
		}
		if sym.Facts.Modifiers.Has(symbols.ModAcceptPayload) {
			return ast.DirInOut, true
		}
		return sym.Facts.Direction, true
	}
	if sym == nil || !sym.IsFeature() {
		return ast.DirNone, false
	}
	if _, ok := sym.Decl.(*ast.SubjectMember); ok {
		return ast.DirIn, true
	}
	if usage, isUsage := sym.Decl.(*ast.Usage); isUsage && usage.IsAccept {
		// An accept's payload is inout, as the payload of Actions::AcceptAction it redefines is (SysML 8.4.13.6).
		return ast.DirInOut, true
	}
	traits, ok := featureTraitsOf(sym)
	if ok && traits.Direction == ast.DirNone && hasDefaultInputParameterDirection(sym) {
		// A subject, actor or stakeholder parameter is `in` without writing it.
		return ast.DirIn, true
	}
	if ok {
		return traits.Direction, true
	}
	return ast.DirNone, true
}

// ReflectiveFeatureValue reads a metaclass feature derived from the
// candidate's declaration; ok is false where none is derived.
func (m *Model) ReflectiveFeatureValue(sym *symbols.Symbol, feature string) (symbols.FilterValue, bool) {
	if m == nil || sym == nil {
		return symbols.FilterValue{}, false
	}
	return m.reflectiveFeatureValue(sym, feature)
}

// ReflectiveFeatureValues is ReflectiveFeatureValue for a feature that may hold
// several values: Element::documentation reads one per `doc` body, in order.
func (m *Model) ReflectiveFeatureValues(sym *symbols.Symbol, feature string) ([]symbols.FilterValue, bool) {
	if m == nil || sym == nil {
		return nil, false
	}
	if sym.Implicit != nil {
		return m.implicitRelationshipValues(sym, feature)
	}
	if feature == "documentation" {
		bodies := m.DocumentationOf(sym)
		values := make([]symbols.FilterValue, 0, len(bodies))
		for _, body := range bodies {
			values = append(values, symbols.FilterValue{Kind: symbols.FilterValueString, Str: body})
		}
		return values, true
	}
	if feature == "text" {
		if values, ok := m.requirementTexts(sym); ok {
			return values, true
		}
	}
	if elements, ok := m.ReflectiveElements(sym, feature); ok {
		values := make([]symbols.FilterValue, 0, len(elements))
		for _, element := range elements {
			if fqn := m.fqnOf(element); fqn != "" {
				values = append(values, symbols.FilterValue{Kind: symbols.FilterValueRef, RefFQN: fqn})
			}
		}
		return values, true
	}
	value, ok := m.reflectiveFeatureValue(sym, feature)
	if !ok {
		return nil, false
	}
	if value.Kind == symbols.FilterValueEmpty {
		return nil, true
	}
	return []symbols.FilterValue{value}, true
}

// reflectiveFeatureValue is what the candidate's declaration states for a
// metaclass feature of it, and whether that feature is derived here at all
// (KerML 1.1 §8.2.4); an underived one is unevaluable, not false.
func (m *Model) reflectiveFeatureValue(sym *symbols.Symbol, feature string) (symbols.FilterValue, bool) {
	if sym.Implicit != nil {
		return m.implicitRelationshipValue(sym, feature)
	}
	if sym.Kind == symbols.SymbolAlias {
		if value, ok := m.aliasMembershipValue(sym, feature); ok {
			return value, true
		}
	}
	if feature == "kind" && isExpressionSymbol(sym) && sym.Expr.Role != symbols.ExpressionChangeWrapper {
		if kind := TriggerKind(sym.Decl); kind != "" {
			return m.enumLiteralValue(m.sysmlMetaclass("TriggerKind"), kind)
		}
	}
	if sym.Expr != nil && !isExpressionParameterSymbol(sym) && sym.Expr.Role != symbols.ExpressionChangeWrapper &&
		sym.Expr.Role != symbols.ExpressionChainFeature {
		// A parameter shares its expression's node but states none of its values.
		if value, ok := expressionValue(sym, feature); ok {
			return value, true
		}
	}
	switch feature {
	case "isImplied":
		if sym.Inclusion != nil && sym.Inclusion.Role == symbols.InclusionBindingConnector {
			// A binding connector held for an implied relationship is itself the implied relationship.
			return boolValue(true), true
		}
		if _, ok := sym.RelationshipDecl(); ok || sym.Kind == symbols.SymbolAlias ||
			m.reflectiveMetaclassConforms(sym, "Relationship") {
			return boolValue(false), true
		}
	case "aliasIds":
		// No notation sets Element::aliasIds (KerML 1.1 §8.3.2.1): every element has none.
		return emptyValue(), true
	case "isImpliedIncluded":
		// Element::isImpliedIncluded: every element's implied relationships are included, or none's.
		return boolValue(m.includesImplied), true
	case "reqId":
		// RequirementDefinition/Usage::reqId redefines declaredShortName (SysML.sysml).
		if m.reflectiveMetaclassConforms(sym, "RequirementDefinition") ||
			m.reflectiveMetaclassConforms(sym, "RequirementUsage") {
			return stringIfPresent(sym.ShortName, sym.HasShortName()), true
		}
	case "isNegated":
		if m.reflectiveMetaclassConforms(sym, "Invariant") {
			return boolValue(isNegatedDeclaration(sym)), true
		}
	case "isConjugated":
		if !m.reflectiveMetaclassConforms(sym, "Type") {
			return symbols.FilterValue{}, false
		}
		return boolValue(len(m.ownedImplicitRelationships(sym, conjugationMetaclass)) > 0), true
	case "declaredName":
		return stringIfPresent(m.declaredSymbolNamed(sym)), true
	case "name":
		return stringIfPresent(m.reflectiveNamed(sym)), true
	case "shortName":
		return stringIfPresent(m.EffectiveShortNamed(sym)), true
	case "declaredShortName":
		return stringIfPresent(sym.ShortName, sym.HasShortName()), true
	case "qualifiedName":
		// Element::qualifiedName is null for an unnamed element (KerML 1.1 §8.3.2.1).
		name, named := m.reflectiveNamed(sym)
		if !named {
			return emptyValue(), true
		}
		// A `for` loop's variable is declared in the loop's body, where the index spells it bare.
		owner := ownerSymbol(sym)
		if IsLoopVariable(sym) {
			owner = m.ownerOf(sym)
		} else if sym.Named() {
			return stringIfPresent(m.fqnOf(sym), true), true
		}
		if owner == nil {
			return emptyValue(), true
		}
		// A derived name qualifies under the owner's qualified name, which the index does not spell.
		qualifier, ok := m.reflectiveFeatureValue(owner, "qualifiedName")
		if !ok || qualifier.Kind != symbols.FilterValueString || qualifier.Str == "" {
			return emptyValue(), true
		}
		return stringOrEmpty(qualifier.Str + "::" + name), true
	case "direction":
		direction, ok := m.flowEndFeatureDirection(sym)
		if !ok {
			direction, ok = ReflectiveDirection(sym)
		}
		if !ok {
			return symbols.FilterValue{}, false
		}
		if direction == ast.DirNone {
			return emptyValue(), true
		}
		return m.enumLiteralOrEmpty(m.kermlMetaclass("FeatureDirectionKind"), direction.String()), true
	case "portionKind":
		if !m.reflectiveMetaclassConforms(sym, "OccurrenceUsage") {
			return symbols.FilterValue{}, false
		}
		portion := ""
		if sym.Recorded() {
			portion = sym.Facts.Portion.Keyword()
		} else if usage, ok := sym.Decl.(*ast.Usage); ok {
			portion = usage.Portion.Keyword()
		}
		return m.enumLiteralOrEmpty(m.sysmlMetaclass("PortionKind"), portion), true
	}
	if feature == "isAbstract" && sym.Recorded() && sym.Kind.IsDefinition() {
		return boolValue(sym.Facts.Abstract || IsVariation(sym)), true
	}
	if feature == "isSufficient" && sym.Recorded() && m.reflectiveMetaclassConforms(sym, "Type") {
		return boolValue(sym.Facts.Modifiers.Has(symbols.ModAll) ||
			m.reflectiveMetaclassConforms(sym, "ConnectionDefinition")), true
	}
	if value, ok := m.reflectiveFeatureBoolean(sym, feature); ok {
		return value, true
	}
	switch feature {
	case "isVariation":
		isDefinition := sym.Kind.IsDefinition() &&
			sym.Kind != symbols.SymbolMetaclass &&
			(sym.Kind != symbols.SymbolKerMLType || extendedDefinition(sym)) &&
			!m.isKerMLDoc(sym)
		if !isDefinition &&
			!m.reflectiveMetaclassConforms(sym, "Usage") {
			return symbols.FilterValue{}, false
		}
		return boolValue(IsVariation(sym)), true
	case "isIndividual":
		if !m.reflectiveMetaclassConforms(sym, "OccurrenceDefinition") &&
			!m.reflectiveMetaclassConforms(sym, "OccurrenceUsage") {
			return symbols.FilterValue{}, false
		}
		hasIndividualModifier := sym.Facts != nil &&
			sym.Facts.Modifiers.Has(symbols.ModIndividual)
		if sym.Recorded() {
			return boolValue(hasIndividualModifier), true
		}
		switch d := sym.Decl.(type) {
		case *ast.Definition:
			return boolValue(d.IsIndividual), true
		case *ast.Usage:
			return boolValue(d.IsIndividual), true
		default:
			return boolValue(hasIndividualModifier), true
		}
	}
	switch d := sym.Decl.(type) {
	case *ast.Comment:
		switch feature {
		case "body":
			return m.reflectiveCommentBody(sym, d.BodySpan)
		case "locale":
			return stringOrEmpty(source.StringValue(d.Locale)), true
		}
	case *ast.Documentation:
		switch feature {
		case "body":
			return m.reflectiveCommentBody(sym, d.BodySpan)
		case "locale":
			return stringOrEmpty(source.StringValue(d.Locale)), true
		}
	case *ast.TextualRepresentation:
		switch feature {
		case "body":
			return m.reflectiveCommentBody(sym, d.BodySpan)
		case "language":
			return stringOrEmpty(source.StringValue(d.Language)), true
		}
	case *ast.Package:
		// `standard library package` states LibraryPackage::isStandard (KerML 8.3.4.13.3).
		if feature == "isStandard" && d.IsLibrary {
			return boolValue(d.IsStandard), true
		}
	case *symbols.ImpliedDecl:
		// The implied conjugated port definition (SysML v2 8.3.12.3) is declared by nothing,
		// so its plain Type attributes read their defaults.
		if sym.IsConjugatedPortDefinition() {
			switch feature {
			case "isAbstract", "isSufficient":
				return boolValue(false), true
			}
		}
	case *ast.Definition:
		switch feature {
		case "isAbstract":
			return boolValue(d.IsAbstract || IsVariation(sym)), true
		case "isSufficient":
			return boolValue(d.IsAll || m.reflectiveMetaclassConforms(sym, "ConnectionDefinition")), true
		case "isParallel":
			if m.reflectiveMetaclassConforms(sym, "StateDefinition") {
				return boolValue(d.IsParallel), true
			}
		}
	case *ast.Usage:
		switch feature {
		case "isAbstract":
			// A KerML type that is no feature is declared as a usage node too (a feature answered above).
			return boolValue(d.IsAbstract), true
		case "isSufficient":
			return boolValue(d.IsAll || m.reflectiveMetaclassConforms(sym, "ConnectionDefinition")), true
		case "isVariant":
			return boolValue(IsVariant(sym)), true
		case "isParallel":
			if m.reflectiveMetaclassConforms(sym, "StateUsage") {
				return boolValue(d.IsParallel), true
			}
		}
	case *ast.SubstateMember:
		// The `state s;` of a state body: no `all`, no `parallel`.
		switch feature {
		case "isSufficient", "isParallel":
			return boolValue(false), true
		case "isVariant":
			return boolValue(IsVariant(sym)), true
		}
	}
	if sym.Recorded() && feature == "isIndividual" {
		if sym.Facts.Node == symbols.NodeDefinition || sym.Facts.Node == symbols.NodeUsage {
			return boolValue(sym.Facts.Modifiers.Has(symbols.ModIndividual)), true
		}
	}
	if feature == "isSufficient" && m.reflectiveMetaclassConforms(sym, "Type") {
		// A Type declared without `all` (a connector end, a cross feature) is not sufficient.
		return boolValue(false), true
	}
	return symbols.FilterValue{}, false
}

// isNegatedDeclaration is the `not` of an invariant's declaration (`assert not …`).
func isNegatedDeclaration(sym *symbols.Symbol) bool {
	if sym.Recorded() {
		return sym.Facts.Modifiers.Has(symbols.ModNegated)
	}
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.IsNegated
}

type reflectiveFeatureFlags struct {
	isEnd       bool
	isPortion   bool
	isConstant  bool
	isVariable  bool
	isComposite bool
	isDerived   bool
	isAbstract  bool
	isOrdered   bool
	isUnique    bool
	isReference bool
}

// featureFlagsRead holds one symbol's feature flags for the span of a ReflectiveFeatureBooleans
// call, so the features it reads share one derivation.
type featureFlagsRead struct {
	sym       *symbols.Symbol
	derived   bool
	isFeature bool
	isUsage   bool
	flags     reflectiveFeatureFlags
}

// ReflectiveFeatureBooleans is ReflectiveFeatureValue for several Boolean features of one
// symbol, deriving its feature flags once; an entry is nil where the feature is not derived.
func (m *Model) ReflectiveFeatureBooleans(sym *symbols.Symbol, features ...string) []*bool {
	out := make([]*bool, len(features))
	if m == nil || sym == nil {
		return out
	}
	outer := m.flagsRead
	m.flagsRead = &featureFlagsRead{sym: sym}
	defer func() { m.flagsRead = outer }()
	for i, feature := range features {
		if value, ok := m.reflectiveFeatureValue(sym, feature); ok && value.Kind == symbols.FilterValueBool {
			out[i] = &value.Bool
		}
	}
	return out
}

// featureFlagsOf is sym's feature flags, whether it is a feature and whether it is a usage.
func (m *Model) featureFlagsOf(sym *symbols.Symbol) (flags reflectiveFeatureFlags, isFeature, isUsage bool) {
	read := m.flagsRead
	if read == nil || read.sym != sym {
		if !m.isReflectiveFeature(sym) {
			return flags, false, false
		}
		flags, isUsage = m.reflectiveFeatureFlags(sym)
		return flags, true, isUsage
	}
	if !read.derived {
		read.derived = true
		if read.isFeature = m.isReflectiveFeature(sym); read.isFeature {
			read.flags, read.isUsage = m.reflectiveFeatureFlags(sym)
		}
	}
	return read.flags, read.isFeature, read.isUsage
}

func (m *Model) reflectiveFeatureBoolean(sym *symbols.Symbol, feature string) (symbols.FilterValue, bool) {
	flags, isFeature, isUsage := m.featureFlagsOf(sym)
	if !isFeature {
		return symbols.FilterValue{}, false
	}
	switch feature {
	case "isEnd":
		_, impliedEnd := symbols.ImpliedConnectorEndIndex(sym)
		heldEnd := sym.Inclusion != nil && sym.Inclusion.Role == symbols.InclusionConnectorEnd
		return boolValue(flags.isEnd || impliedEnd || heldEnd), true
	case "isPortion":
		return boolValue(flags.isPortion), true
	case "isConstant":
		return boolValue(flags.isConstant), true
	case "isVariable":
		return boolValue(flags.isVariable), true
	case "isComposite":
		return boolValue(flags.isComposite), true
	case "isDerived":
		return boolValue(flags.isDerived), true
	case "isAbstract":
		return boolValue(flags.isAbstract), true
	case "isOrdered":
		return boolValue(flags.isOrdered), true
	case "isUnique":
		return boolValue(flags.isUnique), true
	case "isReference":
		if isUsage {
			return boolValue(flags.isReference), true
		}
	}
	return symbols.FilterValue{}, false
}

func (m *Model) isReflectiveFeature(sym *symbols.Symbol) bool {
	// A `first x;` marker is registered under a usage kind but is a Membership, no feature.
	if symbols.IsFirstMarker(sym) {
		return false
	}
	return sym.IsFeature() || m.metaclassConforms(sym, "KerML::Core::Feature")
}

func (m *Model) reflectiveFeatureFlags(sym *symbols.Symbol) (reflectiveFeatureFlags, bool) {
	flags := reflectiveFeatureFlags{isUnique: true}
	isUsage := !m.isKerMLDoc(sym) && m.metaclassConforms(sym, sysmlMetaclassPrefix+"Usage")

	if sym.Recorded() {
		mods := sym.Facts.Modifiers
		flags.isEnd = mods.Has(symbols.ModEnd)
		flags.isPortion = mods.Has(symbols.ModPortion)
		flags.isDerived = mods.Has(symbols.ModDerived)
		flags.isAbstract = sym.Facts.Abstract || IsVariation(sym)
		flags.isOrdered = mods.Has(symbols.ModOrdered)
		flags.isUnique = !mods.Has(symbols.ModNonunique)
		if isUsage {
			flags.isComposite = mods.Has(symbols.ModComposite) ||
				(!recordedUsageIsReferential(sym) && !hasDefaultInputParameterDirection(sym))
		} else {
			flags.isComposite = mods.Has(symbols.ModComposite)
		}
	} else {
		switch d := sym.Decl.(type) {
		case *ast.Usage:
			flags.isEnd = d.IsEnd
			// A portion kind is an occurrence usage's alone: `snapshot attribute` states no portion.
			flags.isPortion = d.IsPortion || (d.Portion != ast.PortionNone && m.reflectiveMetaclassConforms(sym, "OccurrenceUsage"))
			flags.isDerived = d.IsDerived
			flags.isAbstract = d.IsAbstract || IsVariation(sym)
			flags.isOrdered = d.IsOrdered
			flags.isUnique = !d.IsNonunique
			if isUsage {
				flags.isComposite = d.IsComposite ||
					(!usageIsReferential(d) && !hasDefaultInputParameterDirection(sym))
			} else {
				flags.isComposite = d.IsComposite
			}
		case *ast.CrossFeatureMember:
			// An end owns its cross feature through an OwningMembership, never an
			// EndFeatureMembership (KerML 8.3.3.3.4 ownedCrossFeature), so it is not an end.
			flags.isPortion = d.IsPortion
			flags.isDerived = d.IsDerived
			flags.isAbstract = d.IsAbstract
			flags.isOrdered = d.IsOrdered
			flags.isUnique = !d.IsNonunique
			flags.isComposite = d.IsComposite
		case *ast.ConnectorEnd:
			flags.isEnd = true
		case *ast.TransitionMember:
			flags.isOrdered = d.IsOrdered
			flags.isUnique = !d.IsNonunique
			if isUsage {
				flags.isComposite = defaultUsageComposite(sym.Kind)
			}
		default:
			// A flow's end is declared by the node naming what it attaches to; a
			// message's ends are the events it relates, parameters rather than ends.
			flags.isEnd = sym.Kind == symbols.SymbolConnectorEnd && !IsMessageEnd(sym)
			if isUsage {
				flags.isComposite = defaultUsageComposite(sym.Kind)
			}
		}
	}

	// A message is abstract whether or not it says so or names its events
	// (SysML v2 7.16.2; 8.2.2.16 Message, `{ isAbstract = true }`).
	if isUsage && reflectiveMessageFlowUsage(sym) {
		flags.isAbstract = true
	}

	flags.isVariable = m.FeatureIsVariable(sym)
	flags.isConstant = m.FeatureIsConstant(sym)

	owner := sym.Owner()
	// The census records pilot silence for attribute-composite members
	// (validateAttributeDefinitionFeatures, validateAttributeUsageFeatures; docs/project/validation-constraints.md).
	if m.reflectiveAttributeFeatureOwner(owner) {
		flags.isComposite = false
	}
	if isUsage && m.metaclassConforms(sym, sysmlMetaclassPrefix+"PortUsage") &&
		(owner == nil ||
			(!m.reflectiveMetaclassConforms(owner, "PortDefinition") &&
				!m.reflectiveMetaclassConforms(owner, "PortUsage"))) {
		flags.isComposite = false
	}
	// A succession, binding, perform, exhibit, include or event usage is a reference however it is
	// written (SysML § 7.6.3), as UsageIsComposite answers and the RDF writer states it.
	if isUsage && m.usageIsAlwaysReferential(sym) {
		flags.isComposite = false
	}
	if m.metaclassConforms(sym, sysmlMetaclassPrefix+"ControlNode") {
		flags.isComposite = true
	}
	if isUsage {
		direction, _ := ReflectiveDirection(sym)
		if flags.isEnd || direction != ast.DirNone || !m.reflectiveUsageHasFeaturingType(sym) {
			flags.isComposite = false
		}
	}
	// A framed concern, objective, assumed or required constraint is composite by its
	// membership however it is written (SysML.xtext FramedConcernMember), as EffectiveIsComposite answers.
	if isUsage && usageRequiredCompositeByMembership(sym) {
		flags.isComposite = true
	}
	flags.isReference = isUsage && !flags.isComposite
	return flags, isUsage
}

func reflectiveMessageFlowUsage(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	kind, ok := sym.UsageKind()
	return ok && kind == ast.UsageFlow && sym.Keyword() == "message"
}

// includedFeaturingTypes are sym's featuring types with the implied TypeFeaturings included: its declared ones,
// then those DerivedFeaturingTypes derives, a chain's first chaining feature's in their own order.
func (m *Model) includedFeaturingTypes(sym *symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	add := func(target *symbols.Symbol) {
		if target != nil && !containsElement(out, target) {
			out = append(out, target)
		}
	}
	// The derivation holds a declared Base::Anything as no type, so the declared ones are read here.
	for _, declared := range m.FeaturingTypes(sym) {
		if m.reflectiveMetaclassConforms(declared, "Type") {
			add(declared)
		}
	}
	for _, featuring := range m.ImpliedTypeFeaturings(sym) {
		add(m.featuringElement(featuring))
	}
	if chaining := m.ChainingFeatures(sym); len(chaining) > 0 {
		for _, target := range m.includedFeaturingTypes(chaining[0]) {
			add(target)
		}
	}
	for _, featuring := range m.DerivedFeaturingTypes(sym) {
		add(m.featuringElement(featuring))
	}
	return out
}

// variantFeaturingTypes are the featuringTypes a feature takes from its owner:
// the owner itself, except that a variant is an owned member but not an owned
// feature of its variation, so it shares the featuringTypes of a variation
// usage (SysML v2 checkUsageVariationUsageTypeFeaturing) and takes none from a
// variation definition.
func (m *Model) variantFeaturingTypes(sym, owner *symbols.Symbol) []*symbols.Symbol {
	if !IsVariant(sym) || !IsVariation(owner) {
		return []*symbols.Symbol{owner}
	}
	if !m.reflectiveMetaclassConforms(owner, "Usage") {
		return nil
	}
	featuring, _ := m.ReflectiveElements(owner, "featuringType")
	return featuring
}

func (m *Model) reflectiveUsageHasFeaturingType(sym *symbols.Symbol) bool {
	return m.reflectiveExpectedFeaturingType(sym) != nil
}

func defaultUsageComposite(kind symbols.SymbolKind) bool {
	switch kind {
	case symbols.SymbolAttributeUsage, symbols.SymbolReferenceUsage,
		symbols.SymbolEnumerationUsage, symbols.SymbolConnectorEnd,
		symbols.SymbolSuccessionUsage, symbols.SymbolBindingUsage:
		// A succession or binding is referential (usageIsAlwaysReferential).
		return false
	default:
		return true
	}
}

func recordedUsageIsReferential(sym *symbols.Symbol) bool {
	mods := sym.Facts.Modifiers
	// Prefix metadata in place of a kind keyword declares a plain Usage, composite
	// unless a modifier says otherwise (SysML.xtext ExtendedUsage).
	if sym.Kind == symbols.SymbolEnumerationUsage || sym.Kind == symbols.SymbolConnectorEnd ||
		(sym.Kind.IsAttributeLike() || sym.Kind == symbols.SymbolReferenceUsage) && !mods.Has(symbols.ModExtendedUsage) {
		return true
	}
	if mods.Has(symbols.ModReference) || mods.Has(symbols.ModEnd) || mods.Has(symbols.ModEvent) ||
		sym.Facts.Direction != ast.DirNone ||
		sym.Facts.UsageKind == ast.UsageEnumeration {
		return true
	}
	if isVariantReferenceSymbol(sym) {
		return true
	}
	if sym.Facts.UsageKind.ReferenceSubsettingSpecializes() {
		return false
	}
	for _, rel := range sym.Facts.Relationships {
		if rel.Kind == ast.RelReferences {
			return true
		}
	}
	return false
}

func isVariantReferenceSymbol(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if usage, ok := sym.Decl.(*ast.Usage); ok {
		return usage.IsVariantReference()
	}
	if !sym.Recorded() {
		return false
	}
	mods := sym.Facts.Modifiers
	prefixes := symbols.ModReference | symbols.ModVariable | symbols.ModConstant |
		symbols.ModEnd | symbols.ModDerived | symbols.ModComposite | symbols.ModPortion |
		symbols.ModVariation | symbols.ModChain | symbols.ModEvent | symbols.ModIndividual
	return sym.Facts.Keyword == "variant" && mods.Has(symbols.ModVariant) &&
		!sym.Facts.Abstract && mods&prefixes == 0 && sym.Facts.Direction == ast.DirNone
}

func (m *Model) reflectiveAttributeFeatureOwner(owner *symbols.Symbol) bool {
	return owner != nil &&
		(m.metaclassConforms(owner, sysmlMetaclassPrefix+"AttributeDefinition") ||
			m.metaclassConforms(owner, sysmlMetaclassPrefix+"AttributeUsage"))
}

// reflectiveCommentBody is Comment::body, String[1..1]: "" for a blank comment, and
// underived for a model whose notation was never given (SetSourceText).
func (m *Model) reflectiveCommentBody(sym *symbols.Symbol, span source.Span) (symbols.FilterValue, bool) {
	if m.sourceText == nil {
		return symbols.FilterValue{}, false
	}
	return symbols.FilterValue{Kind: symbols.FilterValueString, Str: m.commentBody(sym, span)}, true
}

// stringIfPresent is the string s where there is one, the empty string included.
func stringIfPresent(s string, present bool) symbols.FilterValue {
	if !present {
		return emptyValue()
	}
	return symbols.FilterValue{Kind: symbols.FilterValueString, Str: s}
}

// stringOrEmpty is a string value, or the empty sequence for a name the
// declaration does not have.
func stringOrEmpty(s string) symbols.FilterValue {
	if s == "" {
		return emptyValue()
	}
	return symbols.FilterValue{Kind: symbols.FilterValueString, Str: s}
}

// metaclassNames maps each declaration kind to its reflective SysML metadata
// type.
var metaclassNames = map[symbols.SymbolKind]string{
	symbols.SymbolPackage:                 "Package",
	symbols.SymbolNamespace:               "Namespace",
	symbols.SymbolAlias:                   "Membership",
	symbols.SymbolDependency:              "Dependency",
	symbols.SymbolRelationship:            "Relationship",
	symbols.SymbolMultiplicity:            "Multiplicity",
	symbols.SymbolComment:                 "Comment",
	symbols.SymbolDocumentation:           "Documentation",
	symbols.SymbolTextualRepresentation:   "TextualRepresentation",
	symbols.SymbolPartDef:                 "PartDefinition",
	symbols.SymbolPartUsage:               "PartUsage",
	symbols.SymbolAttributeDef:            "AttributeDefinition",
	symbols.SymbolAttributeUsage:          "AttributeUsage",
	symbols.SymbolReferenceUsage:          "ReferenceUsage",
	symbols.SymbolItemDef:                 "ItemDefinition",
	symbols.SymbolItemUsage:               "ItemUsage",
	symbols.SymbolOccurrenceDef:           "OccurrenceDefinition",
	symbols.SymbolOccurrenceUsage:         "OccurrenceUsage",
	symbols.SymbolIndividualUsage:         "OccurrenceUsage",
	symbols.SymbolIndividualDef:           "OccurrenceDefinition",
	symbols.SymbolMetadataDef:             "MetadataDefinition",
	symbols.SymbolMetadataUsage:           "MetadataUsage",
	symbols.SymbolMetaclass:               "Metaclass",
	symbols.SymbolEnumerationDef:          "EnumerationDefinition",
	symbols.SymbolEnumerationUsage:        "EnumerationUsage",
	symbols.SymbolViewDef:                 "ViewDefinition",
	symbols.SymbolViewUsage:               "ViewUsage",
	symbols.SymbolViewpointDef:            "ViewpointDefinition",
	symbols.SymbolViewpointUsage:          "ViewpointUsage",
	symbols.SymbolRenderingDef:            "RenderingDefinition",
	symbols.SymbolRenderingUsage:          "RenderingUsage",
	symbols.SymbolConcernDef:              "ConcernDefinition",
	symbols.SymbolConcernUsage:            "ConcernUsage",
	symbols.SymbolConnectionDef:           "ConnectionDefinition",
	symbols.SymbolConnectionUsage:         "ConnectionUsage",
	symbols.SymbolBindingUsage:            "BindingConnectorAsUsage",
	symbols.SymbolSuccessionUsage:         "SuccessionAsUsage",
	symbols.SymbolFlowDef:                 "FlowDefinition",
	symbols.SymbolFlowUsage:               "FlowUsage",
	symbols.SymbolSuccessionFlowUsage:     "SuccessionFlowUsage",
	symbols.SymbolPortDef:                 "PortDefinition",
	symbols.SymbolPortUsage:               "PortUsage",
	symbols.SymbolInterfaceDef:            "InterfaceDefinition",
	symbols.SymbolInterfaceUsage:          "InterfaceUsage",
	symbols.SymbolAllocationDef:           "AllocationDefinition",
	symbols.SymbolAllocationUsage:         "AllocationUsage",
	symbols.SymbolActionDef:               "ActionDefinition",
	symbols.SymbolActionUsage:             "ActionUsage",
	symbols.SymbolAcceptActionUsage:       "AcceptActionUsage",
	symbols.SymbolAssignmentActionUsage:   "AssignmentActionUsage",
	symbols.SymbolPerformActionUsage:      "PerformActionUsage",
	symbols.SymbolIfActionUsage:           "IfActionUsage",
	symbols.SymbolWhileLoopActionUsage:    "WhileLoopActionUsage",
	symbols.SymbolForLoopActionUsage:      "ForLoopActionUsage",
	symbols.SymbolTerminateActionUsage:    "TerminateActionUsage",
	symbols.SymbolSendActionUsage:         "SendActionUsage",
	symbols.SymbolStateDef:                "StateDefinition",
	symbols.SymbolStateUsage:              "StateUsage",
	symbols.SymbolCalcDef:                 "CalculationDefinition",
	symbols.SymbolCalcUsage:               "CalculationUsage",
	symbols.SymbolConstraintDef:           "ConstraintDefinition",
	symbols.SymbolConstraintUsage:         "ConstraintUsage",
	symbols.SymbolRequirementDef:          "RequirementDefinition",
	symbols.SymbolRequirementUsage:        "RequirementUsage",
	symbols.SymbolCaseDef:                 "CaseDefinition",
	symbols.SymbolCaseUsage:               "CaseUsage",
	symbols.SymbolAnalysisCaseDef:         "AnalysisCaseDefinition",
	symbols.SymbolAnalysisCaseUsage:       "AnalysisCaseUsage",
	symbols.SymbolVerificationCaseDef:     "VerificationCaseDefinition",
	symbols.SymbolVerificationCaseUsage:   "VerificationCaseUsage",
	symbols.SymbolUseCaseDef:              "UseCaseDefinition",
	symbols.SymbolUseCaseUsage:            "UseCaseUsage",
	symbols.SymbolSatisfyRequirementUsage: "SatisfyRequirementUsage",
	symbols.SymbolCrossFeature:            referenceUsageMetaclassName,
	symbols.SymbolConnectorEnd:            referenceUsageMetaclassName,
}

// metaclassName is the reflective SysML metadata type classifying a declaration
// of the given kind, or "" for a kind the abstract syntax has no metaclass for.
func metaclassName(kind symbols.SymbolKind) string {
	return metaclassNames[kind]
}

// MetaclassNameForKind names the default metaclass of a symbol kind.
func MetaclassNameForKind(kind symbols.SymbolKind) string {
	return metaclassName(kind)
}

var metaclassVocabulary = func() map[string]bool {
	names := map[string]bool{}
	addMetaclassNames(names, metaclassNames)
	addMetaclassNames(names, kermlMetaclassNames)
	addMetaclassNames(names, usageMetaclassNames)
	addMetaclassNames(names, relationshipMetaclassNames)
	addMetaclassNames(names, writtenRelationshipMetaclassNames)
	for _, name := range []string{
		"ActorMembership", "Annotation", "AssertConstraintUsage", "AssignmentActionUsage",
		"CollectExpression", "ConjugatedPortDefinition", "ConjugatedPortTyping", "Conjugation",
		"ConstructorExpression", "CrossSubsetting", "DecisionNode", "Definition",
		"ElementFilterMembership", "EndFeatureMembership", "EventOccurrenceUsage", "ExhibitStateUsage",
		"Expression", "FeatureChainExpression", "FeatureChaining", "FeatureMembership",
		"FeatureReferenceExpression", "FeatureValue", "FlowEnd", "ForkNode", "FramedConcernMembership",
		"IncludeUseCaseUsage", "IndexExpression", "InvocationExpression", "JoinNode", "LibraryPackage",
		"LiteralBoolean", "LiteralInfinity", "LiteralInteger", "LiteralRational", "LiteralString",
		"MembershipExpose", "MembershipImport", "MergeNode", "MetadataAccessExpression", "MultiplicityRange",
		"NamespaceExpose", "NamespaceImport", "NullExpression", "ObjectiveMembership", "OperatorExpression",
		"OwningMembership", "ParameterMembership", "PayloadFeature", "PortConjugation", "ReferenceSubsetting",
		"RequirementConstraintMembership", "RequirementVerificationMembership", "ResultExpressionMembership",
		"ReturnParameterMembership", "SelectExpression", "StakeholderMembership", "StateSubactionMembership",
		"Subclassification", "SubjectMembership", "SuccessionFlow", "TransitionFeatureMembership",
		"TriggerInvocationExpression", "Usage", "VariantMembership", "ViewRenderingMembership",
	} {
		names[name] = true
	}
	return names
}()

func addMetaclassNames[K comparable](names map[string]bool, byKind map[K]string) {
	for _, name := range byKind {
		names[name] = true
	}
}

// IsMetaclassName reports whether the metaclass classifier recognizes a name.
func IsMetaclassName(name string) bool {
	return metaclassVocabulary[name]
}

// reflectiveNamed is Element::name and whether there is one: the declared name, else the effective
// name a nameless feature takes from the feature it redefines (KerML 1.1 §8.3.3.3).
func (m *Model) reflectiveNamed(sym *symbols.Symbol) (string, bool) {
	if name, named := m.declaredSymbolNamed(sym); named {
		return name, true
	}
	if name, named := m.EffectiveNamed(sym); named {
		return name, true
	}
	if sym != nil && sym.Naming == symbols.NamedByRedefinition && sym.Named() {
		// The written `:>> x` names the feature even while x does not resolve.
		return sym.Name, true
	}
	return "", false
}

// declaredSymbolNamed is the name the declaration states, if any: not a role's (a transition's `effect`), the
// feature a metadata body's `mission = …` redefines, nor an implied conjugate's derived `~P` (SysML 8.3.12.2).
func (m *Model) declaredSymbolNamed(sym *symbols.Symbol) (string, bool) {
	// `:>> x` and a role name are derived, not declared (KerML 8.3.2.1 Element::declaredName).
	if sym == nil || sym.Naming == symbols.NamedByRole || sym.Naming == symbols.NamedByRedefinition ||
		sym.IsConjugatedPortDefinition() {
		return "", false
	}
	if m.RestatesMetadataBodyFeature(sym) {
		return "", false
	}
	return SimpleSymbolName(sym), sym.Named()
}
