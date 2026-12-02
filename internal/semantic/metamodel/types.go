package metamodel

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Membership identifies an element's membership without depending on an export format.
type Membership struct {
	Symbol  *symbols.Symbol
	Node    ast.Node
	Member  *symbols.Symbol
	Owner   *symbols.Symbol
	Feature bool
	Aspect  string
	kind    string
}

// Metaclass returns the membership metaclass when it is known.
func (m Membership) Metaclass() string { return m.kind }

// Element is a semantic element and the membership that owns it, when it has one.
type Element struct {
	Symbol       *symbols.Symbol
	Node         ast.Node
	Container    *symbols.Symbol
	Membership   Membership
	IsMembership bool
	Aspect       string
}

// MembershipKey identifies a membership independently of its feature flag.
type MembershipKey struct {
	symbol *symbols.Symbol
	member *symbols.Symbol
	node   ast.Node
	owner  *symbols.Symbol
	aspect string
	alias  bool
}

// ElementKey identifies an element independently of its container and embedded membership.
type ElementKey struct {
	symbol       *symbols.Symbol
	node         ast.Node
	aspect       string
	membership   MembershipKey
	isMembership bool
}

// Key returns the canonical identity of a membership.
func (m Membership) Key() MembershipKey {
	if m.Symbol != nil {
		if m.Symbol.Decl != nil {
			return MembershipKey{node: m.Symbol.Decl, owner: m.Owner, alias: true}
		}
		return MembershipKey{symbol: m.Symbol, owner: m.Owner, alias: true}
	}
	if m.Member != nil {
		if m.Member.Decl != nil {
			return MembershipKey{node: m.Member.Decl, owner: m.Owner}
		}
		return MembershipKey{member: m.Member, owner: m.Owner}
	}
	return MembershipKey{node: m.Node, owner: m.Owner, aspect: m.Aspect}
}

// Key returns the canonical identity of an element.
func (e Element) Key() ElementKey {
	if e.IsMembership {
		return ElementKey{membership: e.Membership.Key(), isMembership: true}
	}
	if e.Node != nil {
		return ElementKey{node: e.Node, aspect: e.Aspect}
	}
	if e.Symbol != nil {
		return ElementKey{symbol: e.Symbol, aspect: e.Aspect}
	}
	return ElementKey{aspect: e.Aspect}
}

// ValueKind identifies the semantic value stored in Value.
type ValueKind uint8

const (
	InvalidValue ValueKind = iota
	NullValue
	ElementValue
	MembershipValue
	StringValue
	BooleanValue
	IntegerValue
	RealValue
	EnumValue
	SequenceValue
)

// Value is a semantic value returned by a property derivation.
type Value struct {
	Kind       ValueKind
	Element    Element
	Membership Membership
	String     string
	Boolean    bool
	Integer    int64
	Real       float64
	Enum       string
	Values     []Value
	Success    bool
}

// Rule describes the basis for an evaluator-served property.
type Rule struct {
	DefiningClass string
	Property      string
	Constraint    string
	Basis         string
}

// Omission explains why a derived property has no faithful evaluator rule.
type Omission struct {
	DefiningClass string
	Property      string
	Reason        string
}

// ExtensionMetaclassPrefix marks a Structure metaclass outside the SysML vocabulary;
// the evaluator treats such an element's SysML metaclass as unknown.
const ExtensionMetaclassPrefix = "sysx:"

// Structure supplies graph-stated metaclass, relationship, endpoint, and
// attribute facts used when a property cannot be derived from resolved semantics.
type Structure interface {
	Metaclass(Element) (string, bool)
	Specializes(sub, super string) bool
	OwnedRelationships(Element) ([]Element, bool)
	OwningRelationship(Element) (Element, bool, bool)
	OwnedRelatedElements(Element) ([]Element, bool)
	OwningRelatedElement(Element) (Element, bool, bool)
	RelatedElements(rel Element, property string) ([]Element, bool)
	Attribute(el Element, property string) (Value, bool)
}

// StatedAttributeStructure distinguishes graph values from metamodel defaults.
type StatedAttributeStructure interface {
	StatedAttribute(el Element, property string) (Value, bool)
}

// LibraryMembershipResolver is the optional part of a Structure that names the library
// symbol a reference to a library membership stands for: the member that membership owns.
type LibraryMembershipResolver interface {
	LibraryMember(membership Element) (*symbols.Symbol, bool)
}

// AnnotationStructure lists the Annotation relationships whose annotatedElement is the
// element: the inverse an element filter needs to find metadata stated `about` it.
type AnnotationStructure interface {
	Annotations(Element) ([]Element, bool)
}

// TypeFeaturingStructure lists the TypeFeaturing relationships whose featureOfType is the
// element and that it does not own, each a `featuring f by T;` declaration of its own.
type TypeFeaturingStructure interface {
	StandaloneTypeFeaturings(Element) ([]Element, bool)
}

// ElementIdentityStructure optionally supplies stable API identities for
// elements whose derived values contain an ID rather than an element handle.
type ElementIdentityStructure interface {
	ElementIdentity(Element) (string, bool)
}

// QualifiedNameStructure supplies canonical names when graph containment is unavailable.
type QualifiedNameStructure interface {
	QualifiedName(Element) (string, bool)
}

// ImpliedRedefinitionStructure optionally states the features an element redefines by its
// role (subject, objective, actor, stakeholder, rendering; SysML v2 §8.3.21-§8.3.26) unwritten.
type ImpliedRedefinitionStructure interface {
	ImpliedRedefinedFeatures(Element) ([]Element, bool)
}

// LibrarySymbolResolver optionally resolves a structure element that merely
// references a library element to that element's semantic symbol.
type LibrarySymbolResolver interface {
	LibrarySymbol(Element) (*symbols.Symbol, bool)
}

// Options supplies graph-stated structure used by the evaluator. When Structure
// is nil, the evaluator serves properties derivable from the semantic model.
type Options struct {
	Structure Structure
}

// ElementOf creates a handle for a declared symbol.
func ElementOf(sym *symbols.Symbol) Element {
	if sym == nil {
		return Element{}
	}
	var membership Membership
	owner := sym.Owner()
	if sym.Kind == symbols.SymbolAlias {
		membership = Membership{Symbol: sym, Node: sym.Decl, Member: sym, Owner: owner, kind: "Alias"}
		return Element{Symbol: sym, Node: sym.Decl, Membership: membership, IsMembership: true}
	} else if hasOwningMembership(sym, owner) {
		kind := membershipKind(sym)
		membership = Membership{
			Node: sym.Decl, Member: sym, Owner: owner,
			Feature: isFeatureMembership(sym, owner), kind: kind,
		}
	}
	return Element{Symbol: sym, Node: sym.Decl, Membership: membership}
}

// MembershipElement creates a handle for a membership that is itself an element.
func MembershipElement(membership Membership) Element {
	return Element{Membership: membership, IsMembership: true}
}

// NodeOf creates a handle for an AST-backed element without a symbol.
func NodeOf(node ast.Node) Element {
	if node == nil {
		return Element{}
	}
	return Element{Node: node}
}

func membershipKind(sym *symbols.Symbol) string {
	if sym == nil {
		return ""
	}
	if sym.Kind == symbols.SymbolAlias {
		return "Alias"
	}
	if _, ok := sym.Decl.(*ast.CrossFeatureMember); ok {
		return "OwningMembership"
	}
	if _, ok := sym.Decl.(*ast.IfBranchNode); ok {
		return "ParameterMembership"
	}
	if semantics.IsVariant(sym) {
		return "VariantMembership"
	}
	if usage, ok := sym.Decl.(*ast.Usage); ok {
		switch {
		case usage.IsResult:
			return "ReturnParameterMembership"
		case usage.IsBodyParameter:
			return "ParameterMembership"
		}
	}
	if sym.Kind == symbols.SymbolConnectorEnd {
		if semantics.IsMessageEnd(sym) {
			return "ParameterMembership"
		}
		return "EndFeatureMembership"
	}
	owner := sym.Owner()
	// A type owns its multiplicity through an OwningMembership (KerML 8.3.3.1.10 Type::multiplicity).
	// So does it a feature declared `member` (KerML.xtext TypeFeatureMember).
	if sym.IsFeature() && isType(owner) && !semantics.IsImpliedMultiplicity(sym) && !semantics.IsDeclaredTypeFeatureMember(sym) {
		if ownerUsage, ok := owner.Decl.(*ast.Usage); ok && ownerUsage.IsVariant {
			return "VariantMembership"
		}
		return "FeatureMembership"
	}
	return "OwningMembership"
}

func isFeatureMembership(sym, owner *symbols.Symbol) bool {
	if sym == nil || !sym.IsFeature() || !isType(owner) || semantics.IsImpliedMultiplicity(sym) ||
		semantics.IsDeclaredTypeFeatureMember(sym) {
		return false
	}
	// A variant, an enumerated value included, is held by a VariantMembership (SysML 8.3.6.5).
	return !semantics.IsVariant(sym)
}

func hasOwningMembership(sym, owner *symbols.Symbol) bool {
	if sym == nil || owner == nil || sym.Kind == symbols.SymbolAlias {
		return false
	}
	if sym.Kind == symbols.SymbolRelationship {
		return false
	}
	if _, ok := sym.Decl.(*ast.RelationshipMember); ok {
		return false
	}
	if owner.Kind == symbols.SymbolRelationship {
		return false
	}
	if _, ok := sym.Decl.(*ast.Usage); ok && owner.Kind == symbols.SymbolDependency {
		return false
	}
	return true
}

func elementValue(el Element) Value {
	return Value{Kind: ElementValue, Element: el, Success: true}
}

func membershipValue(m Membership) Value {
	return Value{Kind: MembershipValue, Membership: m, Success: true}
}

func sequence(values ...Value) Value {
	return Value{Kind: SequenceValue, Values: values, Success: true}
}

func nullValue() Value {
	return Value{Kind: NullValue, Success: true}
}

func stringValue(value string) Value {
	return Value{Kind: StringValue, String: value, Success: true}
}

func booleanValue(value bool) Value {
	return Value{Kind: BooleanValue, Boolean: value, Success: true}
}

func enumValue(value string) Value {
	return Value{Kind: EnumValue, Enum: value, Success: true}
}
