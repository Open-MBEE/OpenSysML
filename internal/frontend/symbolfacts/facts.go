package symbolfacts

import (
	"slices"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// fqnScalarQuantityValue is the library type every quantity value specializes.
const fqnScalarQuantityValue = "Quantities::ScalarQuantityValue"

// Context holds what converting a symbol to proto needs besides the
// symbol: its index, and the resolver and semantic model that answer what its
// declared names refer to. Their memoization is why it is shared per model.
//
// The resolver and semantic model memoize into plain maps, so a shared context
// must be used by one goroutine at a time; Lock serializes concurrent
// conversions of the same model.
type Context struct {
	mu sync.Mutex

	Index     *symbols.Index
	Resolver  *resolve.Resolver
	Semantics *semantics.Model
	// Positional names the symbols no qualified name identifies; nil when the
	// host derives none, which leaves such symbols without an id.
	Positional *Positional
	// ElementForm is the element form's ids, which name the elements the
	// semantic side tables synthesize; nil when the host converts no form.
	ElementForm func() ElementForm
	// LibraryName is the qualified name of the standard-library element whose normative id is
	// id, which no name can be decoded from; nil when the host links no library catalog.
	LibraryName func(id string) (name string, ok bool)

	// identifiedSyms keeps identified's answers, which the model fixes; the caller holds the lock.
	identifiedSyms map[*symbols.Symbol]bool
	// formFound keeps the elements formElements found for an id, read by lookups that hold no lock.
	formMu    sync.Mutex
	formFound map[string][]*symbols.Symbol
}

// NewContext builds a conversion context over a symbol index.
func NewContext(idx *symbols.Index) *Context {
	resolver := resolve.New(idx)
	sem := passes.NewTypedModel(resolver)
	resolver.SetModel(sem)
	return &Context{Index: idx, Resolver: resolver, Semantics: sem}
}

// Lock takes exclusive use of the context's resolver and semantic model, and
// returns the function releasing it.
func (sc *Context) Lock() func() {
	sc.mu.Lock()
	// Resolution during conversion is speculative: a name that does not resolve
	// is reported as unresolved type facts, not as a model diagnostic. Dropping
	// what it appended keeps the shared resolver's diagnostics from growing with
	// every request.
	diags := len(sc.Resolver.Diagnostics)
	return func() {
		if len(sc.Resolver.Diagnostics) > diags {
			sc.Resolver.Diagnostics = sc.Resolver.Diagnostics[:diags]
		}
		sc.mu.Unlock()
	}
}

// Info contains protobuf-independent facts about a symbol.
type Info struct {
	Id                        string
	Name                      string
	Kind                      string
	Metadata                  map[string]string
	ChildIds                  []string
	TypeInfo                  *TypeInfo
	Multiplicity              *Multiplicity
	Specializations           []*Specialization
	Attributes                []*Attribute
	WithheldLibraryAttributes int32
	// Members is every member the element has, own then inherited, with
	// library-inherited ones withheld and counted unless asked for.
	Members                []*Member
	WithheldLibraryMembers int32
	// AnnotatingMetadataIds are the metadata usages annotating the element,
	// its own prefix and body ones and those naming it with `about` elsewhere.
	AnnotatingMetadataIds []string
	// ShortName, OwnerId and Metaclass are Element::shortName, the id of Element::owner and the metaclass's name.
	ShortName string
	OwnerId   string
	Metaclass string
	// IsIndividual, IsComposite, IsReference and IsEnd are nil where the metaclass declares no such feature.
	IsIndividual *bool
	IsComposite  *bool
	IsReference  *bool
	IsEnd        *bool
	// Value is the value part the declaration writes, nil when it writes none.
	Value *FeatureValue
	// Documentation, Comments and TextualRepresentations are the annotating elements the element owns about itself.
	Documentation          []*Annotation
	Comments               []*Annotation
	TextualRepresentations []*Annotation
	// AnnotatedElementIds is what an annotating element annotates; Annotating tells an empty answer from none.
	AnnotatedElementIds []string
	Annotating          bool
	// AllSupertypes is the closure of supertypes, filled only when Options.AllSupertypes asks.
	AllSupertypes []*TypeRef
}

// Options select what Of reports beyond the facts every caller gets.
type Options struct {
	// IncludeLibraryMembers lists the members inherited from standard-library
	// content in Members, each marked Library, instead of counting them.
	IncludeLibraryMembers bool
	// MemberOf is the type the symbol is read as a feature of; the direction
	// reported is then the one relative to it (Type::directionOf).
	MemberOf *symbols.Symbol
	// AllSupertypes fills Info.AllSupertypes, which no caller gets unasked.
	AllSupertypes bool
}

// TypeInfo describes a symbol's written, derived and primitive type. Declared,
// ResolvedId and ResolvedKind are the typing the declaration writes; Types is
// the feature's semantic type (Feature::type), which subsetting, reference
// subsetting and redefinition contribute to.
type TypeInfo struct {
	Declared              string
	ResolvedId            string
	ResolvedQualifiedName string
	ResolvedKind          string
	Primitive             string
	PrimitiveSource       string
	Quantity              bool
	Unit                  string
	Types                 []*TypeRef
}

// TypeRef names one derived type of a feature.
type TypeRef struct {
	Id   string
	Kind string
}

// Multiplicity contains the lower and upper bounds of a symbol's multiplicity.
type Multiplicity struct {
	Lower string
	Upper string
}

// Specialization describes a declared generalization relationship.
type Specialization struct {
	Kind                string
	Declared            string
	TargetId            string
	TargetQualifiedName string
	TargetKind          string
}

// Attribute contains a symbol's attribute declaration facts.
type Attribute struct {
	Name  string
	Type  string
	Unit  string
	Value *Value
}

// Value contains either a string value or an evaluated semantic constant.
type Value struct {
	String *string
	Const  *semantics.Value
}

// Of derives the plain-Go facts associated with a symbol.
func Of(sym *symbols.Symbol, sc *Context) *Info {
	return OfWith(sym, sc, Options{})
}

// OfWith is Of with the options selecting what else is reported.
func OfWith(sym *symbols.Symbol, sc *Context, opts Options) *Info {
	defer sc.Lock()()
	info := &Info{
		Id:       sc.identityOrFQN(sym),
		Name:     sc.Semantics.EffectiveNameOf(sym),
		Kind:     sym.Kind.String(),
		Metadata: make(map[string]string),
	}
	// Extract metadata from AST node
	extractMetadata(sym, info.Metadata)
	sc.sendMetadata(sym, info.Metadata)
	sc.directionMetadata(sym, opts.MemberOf, info.Metadata)
	// Add visibility to metadata
	info.Metadata["visibility"] = visibilityToString(sym.Visibility)
	info.ChildIds = sc.symbolChildIDs(sym)
	// Static type facts: the resolved type, the declared multiplicity and every
	// generalization edge. These are what a client needs to reconstruct the
	// element's type without re-deriving it from the metadata strings.
	info.TypeInfo = sc.typeInfoOf(sym)
	info.Multiplicity = sc.multiplicityOf(sym)
	info.Specializations = sc.specializationsOf(sym)
	// The attributes the element has, own and inherited, with their resolved
	// types and constant default values.
	info.Attributes, info.WithheldLibraryAttributes = sc.attributesOf(sym)
	// Every member, own and inherited, with its provenance; child_ids above
	// stays the owned members only.
	info.Members, info.WithheldLibraryMembers = sc.membersOf(sym, opts.IncludeLibraryMembers)
	info.AnnotatingMetadataIds = sc.annotatingMetadataIDs(sym)
	sc.writtenFacts(sym, info)
	if opts.AllSupertypes {
		info.AllSupertypes = sc.allSupertypes(sym)
	}
	return info
}

// directionMetadata states sym's direction: relative to memberOf when one is
// given (Type::directionOf, KerML 8.3.3.1.10), else its own Feature::direction.
func (sc *Context) directionMetadata(sym, memberOf *symbols.Symbol, meta map[string]string) {
	if memberOf != nil {
		if dir := sc.Semantics.EffectiveDirection(memberOf, sym); dir != ast.DirNone {
			meta["direction"] = dir.String()
			return
		}
	}
	// A parameter whose direction its membership gives rather than its text,
	// such as a subject (`in`), reports that direction.
	if _, written := meta["direction"]; !written {
		if dir, ok := semantics.ReflectiveDirection(sym); ok && dir != ast.DirNone {
			meta["direction"] = dir.String()
		}
	}
}

// Root is one document's root namespace: the index's own root symbol for
// it, else the document's root scope described as one, which is what a document
// declaring no root symbol has.
func Root(sc *Context, rootScope *symbols.Scope) *Info {
	for _, sym := range sc.Index.LookupQualified("") { // Root has empty name
		if sym.Scope == rootScope {
			return Of(sym, sc)
		}
	}
	if rootScope == nil {
		return nil
	}
	info := &Info{
		Kind:     "RootNamespace",
		Metadata: make(map[string]string),
	}
	info.ChildIds = sc.collectChildIDs(rootScope.AllMembers())
	return info
}

// identityOrFQN is the id a symbol is reported under: the one LookupID answers,
// else the index's qualified name, so the report still says where it is.
func (sc *Context) identityOrFQN(sym *symbols.Symbol) string {
	id := sc.ownedIdentity(sym)
	if id == "" {
		id = sc.FormID(sym)
	}
	if id != "" {
		return id
	}
	return sc.Index.GetFQN(sym)
}

// annotatingMetadataIDs lists the ids of the metadata usages annotating sym,
// as the semantic model orders them; a usage no id reaches is left out.
func (sc *Context) annotatingMetadataIDs(sym *symbols.Symbol) []string {
	var ids []string
	for _, usage := range sc.Semantics.AnnotatingMetadataOf(sym) {
		if id := sc.Identity(usage); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// ownedIdentity is the id an owned member is listed under: Identity, else its ElementIdentity for an end a
// connector declares without a name (`connect a to b`) and for a part a transition owns undeclared.
func (sc *Context) ownedIdentity(sym *symbols.Symbol) string {
	if id := sc.Identity(sym); id != "" {
		return id
	}
	if sym.Kind != symbols.SymbolConnectorEnd {
		// A flow's payload stated by its type alone (`of T`) is declared by no name, as an expression's element
		// is, and neither is the feature a flow's end owns.
		if _, endFeature := symbols.ImpliedFlowEndFeatureIndex(sym); sym.Expr == nil && !semantics.IsFlowPayload(sym) && !endFeature {
			return ""
		}
		return sc.FormID(sym)
	}
	if sc.elementForm() == nil {
		return sc.composedEndID(sym)
	}
	return sc.FormID(sym)
}

// ownedEnds are the end features sym owns as a connector, the two a succession written without a
// `succession` keyword mints (`first a then b;`, `then b;`, a transition's) included.
func (sc *Context) ownedEnds(sym *symbols.Symbol) []*symbols.Symbol {
	if ends, ok := sc.Semantics.OwnedConnectorEnds(sym); ok {
		return ends
	}
	return sc.Semantics.SuccessionEndMembers(sym)
}

// ownsUndeclaredMembers reports whether sym's members are elements its scope declares no symbol for: a
// transition's trigger, guard and succession (SysML v2.1 §8.3.18.9), and what such a part owns in turn.
func ownsUndeclaredMembers(sym *symbols.Symbol) bool {
	return sym.Expr != nil && sym.Scope == nil || sym.Expr == nil && sym.Implicit == nil && sym.DeclaresTransition()
}

// ownedMembers are the members sym owns in declaration order: its scope's, then any end it owns
// (ownedEnds) that the scope does not hold; a transition's are its ownedMember (ownsUndeclaredMembers).
func (sc *Context) ownedMembers(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	// Without an element form the undeclared members have no id to be listed under, so the scope's are.
	if ownsUndeclaredMembers(sym) && sc.elementForm() != nil {
		owned, _ := sc.Semantics.ReflectiveElements(sym, "ownedMember")
		return owned
	}
	if sym.Scope == nil {
		// A flow's end declares no body and owns the feature it names.
		if feature := sc.Semantics.FlowEndFeatureMember(sym); feature != nil {
			return []*symbols.Symbol{feature}
		}
		return nil
	}
	members := sym.Scope.AllMembers()
	for _, end := range sc.ownedEnds(sym) {
		if end != nil && !slices.Contains(members, end) {
			members = append(slices.Clip(members), end)
		}
	}
	return members
}

// collectChildIDs lists the members' ids in declaration order, each one LookupID
// resolves to that member; a member no id reaches is left out.
func (sc *Context) collectChildIDs(members []*symbols.Symbol) []string {
	var ids []string
	for _, sym := range members {
		if id := sc.ownedIdentity(sym); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// symbolChildIDs is collectChildIDs over the owned members of every document fragment
// of a named namespace; a document root and any other symbol remain local.
func (sc *Context) symbolChildIDs(sym *symbols.Symbol) []string {
	idx := sc.Index
	if sym.Name == "" || sym.Kind != symbols.SymbolPackage && sym.Kind != symbols.SymbolNamespace {
		return sc.collectChildIDs(sc.ownedMembers(sym))
	}
	var fragments []*symbols.Symbol
	for _, other := range idx.LookupQualified(idx.GetFQN(sym)) {
		if other.Kind == sym.Kind && other.Scope != nil && idx.Library(other) == idx.Library(sym) {
			fragments = append(fragments, other)
		}
	}
	if len(fragments) <= 1 {
		return sc.collectChildIDs(sc.ownedMembers(sym))
	}
	seen := make(map[string]bool)
	var ids []string
	for _, fragment := range fragments {
		for _, id := range sc.collectChildIDs(sc.ownedMembers(fragment)) {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	slices.Sort(ids)
	return ids
}

// relationshipKindName maps a generalization relationship to the name the wire
// reports it under. A relationship that is not a generalization has none.
func relationshipKindName(k ast.RelationshipKind) string {
	switch k {
	case ast.RelSpecializes:
		return "specializes"
	case ast.RelSubsets:
		return "subsets"
	case ast.RelRedefines:
		return "redefines"
	case ast.RelTyping:
		return "typing"
	case ast.RelReferences, ast.RelIncludes:
		return "references"
	default:
		return ""
	}
}

// relationshipName returns the qualified name a relationship targets,
// unwrapping the feature reference a usage's typing may be written as.
func relationshipName(rel *ast.Relationship) *ast.QualifiedName {
	if rel == nil || rel.Target == nil {
		return nil
	}
	target := rel.Target
	if fr, ok := target.(*ast.FeatureReference); ok {
		target = fr.Name
	}
	qn, ok := target.(*ast.QualifiedName)
	if !ok {
		return nil
	}
	return qn
}

// specializationsOf reports every generalization edge a symbol declares, in declaration order,
// with each target resolved; its reference subsetting as referenceSpecializations reads it.
func (sc *Context) specializationsOf(sym *symbols.Symbol) []*Specialization {
	var out []*Specialization
	referenced := false
	for _, rel := range semantics.RelationshipsOf(sym) {
		kind := relationshipKindName(rel.Kind)
		if kind == "" {
			continue
		}
		if rel.Kind.ReferenceSubsets() {
			if !referenced {
				out = append(out, sc.referenceSpecializations(sym)...)
				referenced = true
			}
			continue
		}
		qn := relationshipName(rel)
		if qn == nil {
			continue
		}
		spec := &Specialization{Kind: kind, Declared: declaredText(rel, qn)}
		if target := sc.relationshipTarget(sym, rel, qn); target != nil {
			spec.TargetId = sc.referenceID(target)
			spec.TargetQualifiedName = sc.Index.GetFQN(target)
			spec.TargetKind = target.Kind.String()
		}
		out = append(out, spec)
	}
	if !referenced {
		// A connector end's attachment (`connect a to b`) is written outside the relationship list.
		out = append(out, sc.referenceSpecializations(sym)...)
	}
	return out
}

// referenceSpecializations reports sym's reference subsetting (KerML 8.3.3.3.9): one `references`
// entry for the feature named, one per chaining feature of a chain; no id where it does not resolve.
func (sc *Context) referenceSpecializations(sym *symbols.Symbol) []*Specialization {
	chain, written := sc.Semantics.ReferencedFeatureChain(sym)
	declared := sc.expressionText(sym, written)
	if len(chain) == 0 {
		if written == nil {
			return nil
		}
		return []*Specialization{{Kind: "references", Declared: declared}}
	}
	out := make([]*Specialization, 0, len(chain))
	_, minted := symbols.ImpliedConnectorEndIndex(sym)
	for _, feature := range chain {
		// A reference the notation implies (the source of `then b;`) is declared by no text.
		if declared == "" && !minted {
			declared = feature.Name
		}
		out = append(out, &Specialization{
			Kind:                "references",
			Declared:            declared,
			TargetId:            sc.referenceID(feature),
			TargetQualifiedName: sc.Index.GetFQN(feature),
			TargetKind:          feature.Kind.String(),
		})
	}
	return out
}

// referenceID is the id GetSymbol takes for a referenced feature: positional where an
// owner is unnamed, which the qualified name alone would skip.
func (sc *Context) referenceID(feature *symbols.Symbol) string {
	if id := sc.Identity(feature); id != "" {
		return id
	}
	return sc.Index.GetFQN(feature)
}

// declaredText is the relationship's target as written, with the `~` of a
// conjugated typing (SysML v2 8.3.12.3) the name alone does not carry.
func declaredText(rel *ast.Relationship, qn *ast.QualifiedName) string {
	if rel.Conjugated {
		return "~" + qn.Text()
	}
	return qn.Text()
}

// relationshipTarget resolves the element a relationship in sym's declaration
// names; a conjugated typing's is the ConjugatedPortDefinition its target implies.
func (sc *Context) relationshipTarget(sym *symbols.Symbol, rel *ast.Relationship, qn *ast.QualifiedName) *symbols.Symbol {
	// A part synthesized off a trigger declares its typing in no scope of its own.
	if rel.Kind == ast.RelTyping && (rel.Conjugated || sym.OwnerScope == nil) && sc.Semantics != nil {
		return sc.Semantics.TypingTarget(sym, rel)
	}
	return sc.resolveFrom(sym, qn)
}

// resolveFrom resolves a qualified name written in sym's declaration,
// following an alias to what it names.
func (sc *Context) resolveFrom(sym *symbols.Symbol, qn *ast.QualifiedName) *symbols.Symbol {
	target, ok := sc.Resolver.ResolveQualified(sym.OwnerScope, qn)
	if !ok || target == nil {
		return nil
	}
	if alias, ok := sc.Resolver.ResolveAliasTarget(target); ok {
		target = alias
	}
	return target
}

// multiplicityOf reports the multiplicity a symbol declares, or nil when it
// declares none. An unevaluable bound is reported empty rather than guessed at.
func (sc *Context) multiplicityOf(sym *symbols.Symbol) *Multiplicity {
	rng, ok := sc.Semantics.MultiplicityOf(sym)
	if !ok {
		return nil
	}
	return &Multiplicity{Lower: BoundText(rng.Lower), Upper: BoundText(rng.Upper)}
}

// typeInfoOf derives the static type facts of a def or usage. Anything the
// model cannot derive is left empty rather than guessed at.
func (sc *Context) typeInfoOf(sym *symbols.Symbol) *TypeInfo {
	switch decl := sym.Decl.(type) {
	case *ast.Usage:
		return sc.usageTypeInfo(sym, decl)
	case *ast.Definition:
		return sc.definitionTypeInfo(sym)
	case *ast.SubjectMember:
		return sc.subjectTypeInfo(sym, decl)
	case *ast.PrefixMetadata:
		return sc.annotationTypeInfo(sym, decl)
	default:
		return nil
	}
}

// annotationTypeInfo derives the type facts of a metadata usage written as an
// annotation (`@M`, `#M`): the metadata definition it names, resolved.
func (sc *Context) annotationTypeInfo(sym *symbols.Symbol, decl *ast.PrefixMetadata) *TypeInfo {
	if decl.Type == nil {
		return nil
	}
	info := &TypeInfo{Declared: decl.Type.Text()}
	if target := sc.resolveFrom(sym, decl.Type); target != nil {
		info.ResolvedId = sc.referenceID(target)
		info.ResolvedQualifiedName = sc.Index.GetFQN(target)
		info.ResolvedKind = target.Kind.String()
	}
	return info
}

// usageTypeInfo derives the type facts of a usage. An untyped usage still has a
// primitive when its default value determines one, reported as inferred.
// subjectTypeInfo is the type of a subject written in a requirement body
// (`subject s : T;`), which the declaration carries rather than a relationship.
func (sc *Context) subjectTypeInfo(sym *symbols.Symbol, decl *ast.SubjectMember) *TypeInfo {
	info := &TypeInfo{}
	if decl.TypeRef != nil {
		sc.declareType(sym, info, decl.TypeRef)
	}
	if prim := sc.Semantics.PrimTypeOf(sym); prim != semantics.PrimUnknown {
		info.Primitive = prim.String()
		info.PrimitiveSource = "declared"
	} else if prim, ok := primOfValue(sc.Semantics, decl.BindingExpr); ok {
		info.Primitive = prim
		info.PrimitiveSource = "value"
	}
	sc.markQuantity(sym, info, decl.BindingExpr)
	return info
}

func (sc *Context) declareType(sym *symbols.Symbol, info *TypeInfo, qn *ast.QualifiedName) {
	info.Declared = qn.Text()
	if target := sc.resolveFrom(sym, qn); target != nil {
		info.ResolvedId = sc.referenceID(target)
		info.ResolvedQualifiedName = sc.Index.GetFQN(target)
		info.ResolvedKind = target.Kind.String()
	}
}

func (sc *Context) usageTypeInfo(sym *symbols.Symbol, decl *ast.Usage) *TypeInfo {
	info := &TypeInfo{}

	// Declared type: the first typing relationship, which is the usage's own
	// type. Subsetting and redefinition are reported as specializations.
	for _, rel := range decl.Relationships {
		if rel.Kind != ast.RelTyping {
			continue
		}
		qn := relationshipName(rel)
		if qn == nil {
			continue
		}
		info.Declared = declaredText(rel, qn)
		if target := sc.relationshipTarget(sym, rel, qn); target != nil {
			info.ResolvedId = sc.referenceID(target)
			info.ResolvedQualifiedName = sc.Index.GetFQN(target)
			info.ResolvedKind = target.Kind.String()
		}
		break
	}

	info.Types = sc.derivedTypes(sym)

	// PrimTypeOf walks the generalization graph, so it covers a type inherited
	// through subsetting or redefinition as well as a declared one.
	if prim := sc.Semantics.PrimTypeOf(sym); prim != semantics.PrimUnknown {
		info.Primitive = prim.String()
		info.PrimitiveSource = "declared"
	} else if prim, ok := primOfValue(sc.Semantics, decl.Value); ok {
		info.Primitive = prim
		info.PrimitiveSource = "value"
	}
	sc.markQuantity(sym, info, decl.Value)
	return info
}

// derivedTypes reports Feature::type (KerML 8.3.3.3) as the semantic model
// derives it for the reflective layer, so GetElementProperties reads the same.
func (sc *Context) derivedTypes(sym *symbols.Symbol) []*TypeRef {
	types, ok := sc.Semantics.ReflectiveFeatureTypes(sym)
	if !ok {
		return nil
	}
	var out []*TypeRef
	for _, target := range types {
		if target == nil {
			continue
		}
		out = append(out, &TypeRef{Id: sc.Index.GetFQN(target), Kind: target.Kind.String()})
	}
	return out
}

// definitionTypeInfo derives the type facts of a definition: the library scalar
// it classifies as, and whether it is a quantity value type.
func (sc *Context) definitionTypeInfo(sym *symbols.Symbol) *TypeInfo {
	info := &TypeInfo{}
	if prim := sc.Semantics.PrimTypeOf(sym); prim != semantics.PrimUnknown {
		info.Primitive = prim.String()
		info.PrimitiveSource = "declared"
	}
	sc.markQuantity(sym, info, nil)
	return info
}

// markQuantity records that an element's values carry a measurement unit: its
// type is a quantity value type, or its default value names a unit.
func (sc *Context) markQuantity(sym *symbols.Symbol, info *TypeInfo, value ast.Node) {
	if idx, ok := value.(*ast.IndexExpr); ok && idx.Bracket {
		if _, err := sc.Semantics.UnitTermOfExpr(sym.OwnerScope, idx.Index); err == nil {
			info.Quantity = true
			info.Unit = semantics.UnitExprText(idx.Index)
		}
	}
	if info.Quantity {
		return
	}
	quantityValue := sc.libSymbol(fqnScalarQuantityValue)
	if quantityValue == nil {
		return
	}
	// Typing is a generalization edge, so a usage conforms to its type's
	// supertypes: the same check covers a def and a usage.
	if sc.Semantics.Conforms(sym, quantityValue) {
		info.Quantity = true
	}
}

// libSymbol looks up a library element by qualified name, uniquely or not at
// all: an ambiguous name is no evidence of the library's element.
func (sc *Context) libSymbol(fqn string) *symbols.Symbol {
	matches := sc.Index.LookupLibrary(fqn)
	if len(matches) != 1 {
		return nil
	}
	return matches[0]
}

// primOfValue classifies a default value expression. Only a constant-evaluable
// value or a string literal determines a type; anything else stays underivable.
func primOfValue(sem *semantics.Model, value ast.Node) (string, bool) {
	if value == nil {
		return "", false
	}
	if _, isStr := value.(*ast.LiteralString); isStr {
		return semantics.PrimString.String(), true
	}
	val, ok := sem.Eval(value)
	if !ok {
		return "", false
	}
	switch val.Kind {
	case semantics.ValInt:
		return semantics.PrimInteger.String(), true
	case semantics.ValRational:
		return semantics.PrimRational.String(), true
	case semantics.ValReal:
		return semantics.PrimReal.String(), true
	case semantics.ValBool:
		return semantics.PrimBoolean.String(), true
	default:
		return "", false
	}
}
