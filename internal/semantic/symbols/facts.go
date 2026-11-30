package symbols

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// LibraryFacts is the derived analysis of one library symbol: the semantic work
// whose derivation dominates a cold library load, held so that a later load can
// install it instead of repeating it.
//
// Every field is a memo of what the symbol's declaration yields, never a
// replacement for it — a library document is parsed and indexed on every load
// path, so a field left unset simply means "derive it from the declaration".
type LibraryFacts struct {
	// Supers are the fully-qualified names of the semantic direct supertypes,
	// in derivation order. Nil when an edge has no qualified name to restore it
	// by, which leaves the whole set to be derived from the declaration.
	Supers []ElementRef

	// ImpliedSupers are the entries of Supers the declaration's kind implies
	// rather than states: its base definition and the base usage it subsets.
	ImpliedSupers []ElementRef

	// Unit is the reduction of a measurement unit to base units. Nil for a
	// symbol that is not a measurement unit.
	Unit *UnitFacts

	// Dimension is the quantity dimension a measurement unit measures in. Nil
	// when the symbol is not a unit or its dimension is undetermined.
	Dimension *DimensionFacts

	// Abstract records that the declaration is abstract. False means concrete or
	// not recorded, which leaves the declaration to say.
	Abstract bool

	// LibraryPackage records that the declaration is a `library package` (or a
	// `standard library package`). False means a plain package or not recorded.
	LibraryPackage bool

	// Recorded marks the facts of an interface-record symbol, one installed with
	// no declaration at all (see DocumentRecord). Every field below is then
	// authoritative: a zero value is the answer, not "derive it".
	Recorded bool

	// Alias is the element an alias symbol's own target names, an alias itself
	// in a chain; zero when the target resolves to nothing.
	Alias ElementRef

	// Redefines are the fully-qualified names of the features the declaration
	// redefines by an explicit clause, in declaration order.
	Redefines []ElementRef

	// References is the fully-qualified name of the feature the declaration
	// reference-subsets (`references f`, `perform a`), or "".
	References ElementRef

	// ValueGeneral is the entry of Supers the declaration's feature value implies:
	// the result of the value expression (KerML 8.3.3.3.4), or zero.
	ValueGeneral ElementRef

	// Direction is the declared feature direction of a usage.
	Direction ast.FeatureDirection

	// Portion is the `snapshot` or `timeslice` prefix of a usage, or
	// PortionNone when the declaration has no portion keyword.
	Portion ast.PortionKind

	// Modifiers are the declaration's boolean modifiers (`end`, `derived`, ...).
	Modifiers Modifiers

	// Multiplicity is the declared multiplicity as evaluated, nil when the
	// declaration states none.
	Multiplicity *MultiplicityFacts

	// Annotations is the metadata annotating the element, inline on its own
	// declaration, as names and constants.
	Annotations []AnnotationFacts

	// About are the fully-qualified names of the elements a metadata usage
	// annotates through its `about` clause, and Annotation the annotation it
	// states on them: its type and the values it binds.
	About      []ElementRef
	Annotation *AnnotationFacts

	// Ends are the end features a connector owns, by position: the ends of
	// its `connect` clause, then its body's `end` features. A zero entry is
	// an end with no symbol of its own (`connect a to b`).
	Ends []ElementRef

	// RelatedFeatures are the features a connector's ends reference, by end position,
	// zero for an end referencing none; a chained end names the feature its chain
	// reaches, and RelatedChains the chain Feature it references.
	RelatedFeatures []ElementRef

	// RelatedChains are the features each chained end's chain is written as, by end
	// position and outermost first, zero from the first that resolves to nothing; empty for an unchained end.
	RelatedChains [][]ElementRef

	// EndPaths are the features each end of a connector object usage names in
	// order, outermost first (`connect a.b to c` has [a b] and [c]), in end
	// order; an end whose attachment resolves to nothing has an empty path.
	EndPaths [][]ElementRef

	// MetadataType is the type named by a prefix metadata usage, zero when it
	// does not resolve.
	MetadataType ElementRef

	// Node is the class of declaration the symbol was made from.
	Node NodeKind

	// Keyword is the keyword the declaration was written with (`part`,
	// `feature`, a user-defined keyword), "" when it states none; Notation is
	// the declaration's notation as Symbol.Notation reports it.
	Keyword  string
	Notation string

	// UsageKind and DefKind are the syntactic kind of a usage or definition.
	UsageKind ast.UsageKind
	DefKind   ast.DefinitionKind

	// Relationship is what a keyword-first relationship member declares
	// (`specialization S subtype A :> B;`), nil for any other declaration.
	Relationship *RelationshipDecl

	// Relationships are the relationships the declaration writes, in order,
	// each with the fully-qualified name of what it resolved to, or "" for one
	// that resolved to nothing.
	Relationships []RelationshipFacts

	// BaseType is the fully-qualified name of the type a metadata definition's
	// own body binds `baseType` to, "" for none (see ModBindsBaseType).
	BaseType ElementRef
	// Default is the values a feature of a metadata definition declares, one
	// per element of a sequence expression, which an annotation of the type that
	// leaves the feature unbound takes; nil for none.
	Default []FilterValue
}

// NodeKind classifies the declaring node of a recorded symbol.
type NodeKind uint8

const (
	NodeNone NodeKind = iota
	NodeDefinition
	NodeUsage
	NodeConnectorEnd
	NodeCrossFeature
	NodeSubject
	NodeAssume
	NodeRequire
	NodeBodyExpr
	NodeAlias
	NodeImport
	NodeRelationship
	NodePrefixMetadata
	NodeTransition
	NodeOther
	NodeFork
	NodeJoin
	NodeMerge
	NodeDecision
	// NodeConjugatedPortDef is the ConjugatedPortDefinition a port definition implies.
	NodeConjugatedPortDef
)

// NodeKindOf classifies a declaring node.
func NodeKindOf(decl ast.Node) NodeKind {
	switch d := decl.(type) {
	case nil:
		return NodeNone
	case *ast.Definition:
		return NodeDefinition
	case *ast.Usage:
		return NodeUsage
	case *ast.ConnectorEnd:
		return NodeConnectorEnd
	case *ast.CrossFeatureMember:
		return NodeCrossFeature
	case *ast.SubjectMember:
		return NodeSubject
	case *ast.Relationship:
		// The subject parameter a satisfy usage's `by` clause declares.
		if d.Kind == ast.RelSubject {
			return NodeSubject
		}
		return NodeOther
	case *ImpliedDecl:
		if d.Form == ImpliedConjugatedPortDefinition {
			return NodeConjugatedPortDef
		}
		return NodeOther
	case *ast.AssumeMember:
		return NodeAssume
	case *ast.RequireMember:
		return NodeRequire
	case *ast.BodyExpr:
		return NodeBodyExpr
	case *ast.Alias:
		return NodeAlias
	case *ast.Import:
		return NodeImport
	case *ast.RelationshipMember:
		return NodeRelationship
	case *ast.PrefixMetadata:
		return NodePrefixMetadata
	case *ast.TransitionMember:
		return NodeTransition
	case *ast.ForkNode:
		return NodeFork
	case *ast.JoinNode:
		return NodeJoin
	case *ast.MergeNode:
		return NodeMerge
	case *ast.DecisionNode:
		return NodeDecision
	}
	return NodeOther
}

// Clone returns a copy of f sharing no slice or pointer with it.
func (f LibraryFacts) Clone() LibraryFacts {
	f.Supers = cloneRefs(f.Supers)
	f.ImpliedSupers = cloneRefs(f.ImpliedSupers)
	f.Redefines = cloneRefs(f.Redefines)
	f.About = cloneRefs(f.About)
	f.Ends = cloneRefs(f.Ends)
	f.RelatedFeatures = cloneRefs(f.RelatedFeatures)
	f.RelatedChains = clonePaths(f.RelatedChains)
	f.EndPaths = clonePaths(f.EndPaths)
	f.Alias = f.Alias.Clone()
	f.References = f.References.Clone()
	f.ValueGeneral = f.ValueGeneral.Clone()
	f.BaseType = f.BaseType.Clone()
	f.MetadataType = f.MetadataType.Clone()
	f.Relationships = slices.Clone(f.Relationships)
	for i := range f.Relationships {
		f.Relationships[i].Target = f.Relationships[i].Target.Clone()
		f.Relationships[i].Path = cloneRefs(f.Relationships[i].Path)
	}
	f.Annotations = slices.Clone(f.Annotations)
	for i := range f.Annotations {
		f.Annotations[i] = f.Annotations[i].Clone()
	}
	if f.Annotation != nil {
		a := f.Annotation.Clone()
		f.Annotation = &a
	}
	if f.Unit != nil {
		u := *f.Unit
		u.Factors = slices.Clone(u.Factors)
		f.Unit = &u
	}
	if f.Dimension != nil {
		d := *f.Dimension
		d.Factors = slices.Clone(d.Factors)
		f.Dimension = &d
	}
	if f.Multiplicity != nil {
		m := *f.Multiplicity
		f.Multiplicity = &m
	}
	f.Default = slices.Clone(f.Default)
	if f.Relationship != nil {
		r := *f.Relationship
		r.Source = r.Source.Clone()
		r.Target = r.Target.Clone()
		f.Relationship = &r
	}
	return f
}

// Clone returns a copy sharing no slice with a.
func (a AnnotationFacts) Clone() AnnotationFacts {
	a.Type = a.Type.Clone()
	a.Values = slices.Clone(a.Values)
	for i := range a.Values {
		a.Values[i].Values = slices.Clone(a.Values[i].Values)
	}
	return a
}

// RelationshipFacts is one written relationship of a declaration.
type RelationshipFacts struct {
	Kind       ast.RelationshipKind
	Target     ElementRef
	Conjugated bool
	// Chain marks a target written as a feature chain (`subsets a.b`), whose
	// recorded reference reaches only the chain's final feature.
	Chain bool
	// Echo marks the `includes` the parser repeats of a use case's typing
	// target (`include use case uc : UC`), which declares no relationship.
	Echo bool
	// Path is the features a chain target is written as, outermost first;
	// empty when a feature of the chain resolves to nothing.
	Path []ElementRef
}

// RelationshipDecl is the relationship a keyword-first member declares, which
// conjugation writes as a form of its own (`conjugation C conjugate A ~ B;`).
// Source and Target are the ends the member names, zero when one resolved to
// nothing; a record carries them only.
type RelationshipDecl struct {
	Kind       ast.RelationshipKind
	Conjugated bool
	Source     ElementRef
	Target     ElementRef
}

// RelationshipDecl is the relationship the symbol's keyword-first member
// declares, from its declaration or its record; ok is false for any other symbol.
func (s *Symbol) RelationshipDecl() (RelationshipDecl, bool) {
	if s.Recorded() {
		if s.Facts.Relationship == nil {
			return RelationshipDecl{}, false
		}
		return *s.Facts.Relationship, true
	}
	if rel, ok := s.Decl.(*ast.RelationshipMember); ok {
		return RelationshipDecl{Kind: rel.Kind, Conjugated: rel.Conjugated}, true
	}
	return RelationshipDecl{}, false
}

// NodeKind classifies the symbol's declaring node, as a record keeps it: NodeKindOf its
// declaration, except that a state body's `then x;` after a state declares a transition.
func (s *Symbol) NodeKind() NodeKind {
	if s.Recorded() {
		return s.Facts.Node
	}
	if s.DeclaresTransition() {
		return NodeTransition
	}
	return NodeKindOf(s.Decl)
}

// DeclaresTransition reports whether the symbol was declared by a transition member (`transition t
// first a then b;`) or a state body's `then x;` after a state, from its declaration or its record.
func (s *Symbol) DeclaresTransition() bool {
	if s.Recorded() {
		return s.Facts.Node == NodeTransition
	}
	switch s.Decl.(type) {
	case *ast.TransitionMember:
		return true
	case *ast.SuccessionEdge:
		// A state body's `then x;` after a state is a TargetTransitionUsage (symbols.buildDecl).
		return s.Kind == SymbolActionUsage
	}
	return false
}

// SendStatementOf is the send statement decl declares: the statement itself,
// or the one an action node is written as (`action a send x to p;`, SysML v2
// §8.3.17.15 SendActionUsage); nil for any other declaration.
func SendStatementOf(decl ast.Node) *ast.SendStatement {
	switch d := decl.(type) {
	case *ast.SendStatement:
		return d
	case *ast.Usage:
		if d.Kind != ast.UsageAction || !d.IsActionNode || len(d.Members) != 1 {
			return nil
		}
		member := d.Members[0]
		if m, ok := member.(*ast.Membership); ok {
			member = m.Member
		}
		send, _ := member.(*ast.SendStatement)
		return send
	}
	return nil
}

// DeclaresUsage reports whether the symbol was declared by a usage, from its
// declaration or its record.
func (s *Symbol) DeclaresUsage() bool {
	if s.Recorded() {
		return s.Facts.Node == NodeUsage
	}
	_, ok := s.Decl.(*ast.Usage)
	return ok
}

// DeclaresDefinition reports whether the symbol was declared by a definition.
func (s *Symbol) DeclaresDefinition() bool {
	if s.Recorded() {
		return s.Facts.Node == NodeDefinition
	}
	_, ok := s.Decl.(*ast.Definition)
	return ok
}

// UsageKind is the syntactic kind of the usage declaring the symbol.
func (s *Symbol) UsageKind() (ast.UsageKind, bool) {
	if s.Recorded() {
		return s.Facts.UsageKind, s.Facts.Node == NodeUsage
	}
	if u, ok := s.Decl.(*ast.Usage); ok {
		return u.Kind, true
	}
	return 0, false
}

// DefinitionKind is the syntactic kind of the definition declaring the symbol.
func (s *Symbol) DefinitionKind() (ast.DefinitionKind, bool) {
	if s.Recorded() {
		return s.Facts.DefKind, s.Facts.Node == NodeDefinition
	}
	if d, ok := s.Decl.(*ast.Definition); ok {
		return d.Kind, true
	}
	return 0, false
}

// Keyword is the keyword the symbol's definition or usage was written with.
func (s *Symbol) Keyword() string {
	if s.Recorded() {
		return s.Facts.Keyword
	}
	switch d := s.Decl.(type) {
	case *ast.Definition:
		return d.Keyword
	case *ast.Usage:
		return d.Keyword
	case *ast.EntryMember:
		return "entry"
	case *ast.DoMember:
		return "do"
	case *ast.ExitMember:
		return "exit"
	}
	return ""
}

// RecordedRelationships are the relationships a recorded symbol's declaration
// wrote of one kind, by target name.
func (s *Symbol) RecordedRelationships(kind ast.RelationshipKind) []ElementRef {
	if !s.Recorded() {
		return nil
	}
	var out []ElementRef
	for _, rel := range s.Facts.Relationships {
		if rel.Kind == kind {
			out = append(out, rel.Target)
		}
	}
	return out
}

// MultiplicityFacts is a declared multiplicity range as evaluated: a bound is
// either known, unbounded (`*`), or unknown when it names a value the record
// cannot carry.
type MultiplicityFacts struct {
	Lower, Upper BoundFacts
}

// BoundFacts is one evaluated multiplicity bound. A Named bound is written as
// a feature name; its value is the feature's in the declaring scope, which a
// reader that evaluates bounds without a scope does not see.
type BoundFacts struct {
	Value    int64
	Known    bool
	Infinite bool
	Named    bool
}

// Modifiers is the set of boolean modifiers a declaration states, as a
// recorded fact reads them.
type Modifiers uint64

// The modifiers a declaration can state (KerML 8.3.3, SysML v2 8.3.9).
const (
	ModEnd Modifiers = 1 << iota
	ModDerived
	ModInitial
	ModReference
	ModComposite
	ModPortion
	ModVariation
	ModVariant
	ModIndividual
	ModConjugated
	ModResult
	ModOrdered
	ModNonunique
	ModConstant
	ModVariable
	ModParallel
	ModDefault
	ModNegated
	ModDeclaresRequirement
	ModAll
	ModChain
	ModEvent
	// The traits below answer, for a recorded symbol, what the resolver asks
	// of a declaration (see resolve.DeclarationTraits).
	ModParameter
	ModImplicitlyRedefined
	ModContributesName
	ModUnresolvedRedefinition
	ModBindsBaseType
	ModAcceptPayload
	// ModNamesNothing marks a derived name its target did not supply: the
	// symbol binds no name (see resolve.Resolver.BindsName).
	ModNamesNothing
	// ModValued marks a usage whose declaration binds it a value (`= v`, `default v`).
	ModValued
	// ModAssert marks a constraint usage written `assert constraint c` or `assert c` (an AssertConstraintUsage).
	ModAssert
	// ModMayTimeVary marks a SysML usage whose derived Usage::mayTimeVary holds (SysML v2 §8.3.6.4).
	ModMayTimeVary
	// ModAnnotatesOthers marks a metadata usage written with an `about` clause,
	// whether or not the elements it names resolve (see AnnotatesOthers).
	ModAnnotatesOthers
	// ModFirstMarker marks a `first x;` start marker: a Membership of the member the
	// body starts at, declaring no feature of its own (see IsFirstMarker).
	ModFirstMarker
	// ModPayloadFeature marks the payload a flow declares with `of p : T`, a
	// KerML PayloadFeature whatever its symbol kind (SysML v2.1 textual notation).
	ModPayloadFeature
	// ModPrefixMetadata marks the metadata usage a `#M` prefix declares on the
	// element owning it (see Symbol.IsPrefixMetadata).
	ModPrefixMetadata
	// ModTypeFeatureMember marks a feature declared `member`, owned through an
	// OwningMembership rather than a FeatureMembership (KerML.xtext TypeFeatureMember).
	ModTypeFeatureMember
	// ModInclude marks a use case usage written `include use case u` or `include u` (an IncludeUseCaseUsage).
	ModInclude
	// ModExtendedUsage marks a usage declared by prefix metadata in place of a kind
	// keyword (`#M x;`, SysML.xtext ExtendedUsage): a plain Usage, not a ReferenceUsage.
	ModExtendedUsage
)

// Has reports whether every modifier of mask is set.
func (m Modifiers) Has(mask Modifiers) bool { return m&mask == mask }

// Recorded reports whether sym is an interface-record symbol: one installed
// from a document's record, with no declaration to read. A reader that needs
// the declaration answers such a symbol with ErrNeedsHydration.
func (s *Symbol) Recorded() bool {
	return s != nil && s.Decl == nil && s.Facts != nil && s.Facts.Recorded
}

// IsLibraryPackage reports whether sym is declared `library package` (or
// `standard library package`), reading the installed facts for a symbol with no
// declaration and the declaration otherwise.
func IsLibraryPackage(sym *Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Facts != nil && sym.Facts.LibraryPackage {
		return true
	}
	pkg, ok := sym.Decl.(*ast.Package)
	return ok && (pkg.IsLibrary || pkg.IsStandard)
}

// IsAbstract reports whether sym is declared abstract, reading the installed
// fact when one memoizes it and the declaration otherwise.
func IsAbstract(sym *Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Facts != nil && sym.Facts.Abstract {
		return true
	}
	switch d := sym.Decl.(type) {
	case *ast.Definition:
		return d.IsAbstract
	case *ast.Usage:
		return d.IsAbstract
	case *ast.CrossFeatureMember:
		return d.IsAbstract
	}
	return false
}

// InstallLibraryFacts installs derived facts on the symbols the named document
// declares, keyed by the fully-qualified name they are declared under. A name
// the document does not declare is ignored: facts are a memo of that document's
// own declarations.
func (idx *Index) InstallLibraryFacts(name string, facts map[string]*LibraryFacts) {
	idx.mustBeWritable("InstallLibraryFacts")
	for _, e := range idx.contributions.at(name) {
		if idx.declaredAt.at(e.sym) != e.fqn {
			continue // a short-name key of a symbol declared under its primary one
		}
		if f, ok := facts[e.fqn]; ok {
			e.sym.Facts = f
		}
	}
}

// ActionNodeStatementOf is the statement an action usage is written as (`action a
// assign x := y;`, SysML v2 §8.2.2.17 ActionNode); nil for any other declaration.
func ActionNodeStatementOf(decl ast.Node) ast.Node {
	u, ok := decl.(*ast.Usage)
	if !ok || u.Kind != ast.UsageAction || !u.IsActionNode || len(u.Members) != 1 {
		return nil
	}
	statement := u.Members[0]
	if m, ok := statement.(*ast.Membership); ok {
		statement = m.Member
	}
	return statement
}

// AcceptPayloadOf is the payload parameter of an accept action (`action a accept
// p : T;`, SysML v2 §8.2.2.17 AcceptNode); nil for any other declaration.
func AcceptPayloadOf(decl ast.Node) *ast.Usage {
	u, ok := decl.(*ast.Usage)
	if !ok || u.Kind != ast.UsageAction || len(u.Members) == 0 {
		return nil
	}
	member := u.Members[0]
	if m, ok := member.(*ast.Membership); ok {
		member = m.Member
	}
	if payload, ok := member.(*ast.Usage); ok && payload.IsAccept {
		return payload
	}
	return nil
}
