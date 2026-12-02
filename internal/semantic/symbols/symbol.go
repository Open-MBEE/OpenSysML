// Package symbols builds an immutable per-document scope tree and a global
// qualified-name index over a parsed ast.RootNamespace.
package symbols

import (
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// SymbolKind classifies a declared name.
type SymbolKind int

const (
	SymbolUnknown SymbolKind = iota
	SymbolPackage
	SymbolNamespace
	SymbolAlias
	SymbolDependency
	SymbolComment
	SymbolDocumentation
	SymbolTextualRepresentation
	SymbolPartDef
	SymbolAttributeDef
	SymbolPartUsage
	SymbolAttributeUsage
	// Tier A definitions.
	SymbolItemDef
	SymbolOccurrenceDef
	SymbolIndividualDef
	SymbolMetadataDef
	SymbolMetaclass // KerML metaclass (similar to metadata def)
	SymbolEnumerationDef
	SymbolViewDef
	SymbolViewpointDef
	SymbolRenderingDef
	SymbolConcernDef
	// Tier B definitions.
	SymbolConnectionDef
	SymbolFlowDef
	SymbolPortDef
	SymbolInterfaceDef
	SymbolAllocationDef
	// Tier C definitions.
	SymbolActionDef
	SymbolStateDef
	SymbolCalcDef
	SymbolConstraintDef
	SymbolRequirementDef
	SymbolCaseDef
	SymbolAnalysisCaseDef
	SymbolVerificationCaseDef
	SymbolUseCaseDef
	// Tier A usages.
	SymbolItemUsage
	SymbolOccurrenceUsage
	SymbolIndividualUsage
	SymbolMetadataUsage
	SymbolEnumerationUsage
	SymbolViewUsage
	SymbolViewpointUsage
	SymbolRenderingUsage
	SymbolConcernUsage
	// Tier B usages.
	SymbolConnectionUsage
	// SymbolBindingUsage classifies a binding usage: a BindingConnectorAsUsage
	// (SysML v2 §8.3.13).
	SymbolBindingUsage
	// SymbolSuccessionUsage classifies a succession usage: a SuccessionAsUsage
	// (SysML v2 §8.3.13.7), a ConnectorAsUsage that is not a ConnectionUsage.
	SymbolSuccessionUsage
	SymbolFlowUsage
	// SymbolSuccessionFlowUsage classifies a `succession flow`: a flow usage that
	// is also a succession (SysML v2 §8.2.2.14 SuccessionFlowUsage).
	SymbolSuccessionFlowUsage
	SymbolPortUsage
	SymbolInterfaceUsage
	SymbolAllocationUsage
	// Tier C usages.
	SymbolActionUsage
	// An action node is an action usage of its own metaclass, classified by the
	// statement it is written with (SysML v2 §8.2.2.17 ActionNode).
	SymbolAcceptActionUsage
	SymbolAssignmentActionUsage
	SymbolPerformActionUsage
	SymbolIfActionUsage
	SymbolWhileLoopActionUsage
	SymbolForLoopActionUsage
	SymbolTerminateActionUsage
	SymbolStateUsage
	SymbolCalcUsage
	SymbolConstraintUsage
	SymbolRequirementUsage
	SymbolCaseUsage
	SymbolAnalysisCaseUsage
	SymbolVerificationCaseUsage
	SymbolUseCaseUsage
	// SymbolConnectorEnd is an end feature a connector usage declares in its
	// connect clause (`connect bead references t.bead`).
	SymbolConnectorEnd
	// SymbolCrossFeature is the cross feature an end feature declares inline
	// ahead of its own declaration (`end x1 [0..1] feature x : C1`).
	SymbolCrossFeature
	// SymbolKerMLType classifies a KerML type declaration — `class`,
	// `classifier`, `struct`, `assoc`, `behavior`, `predicate` — which the SysML
	// definition taxonomy has no counterpart for.
	SymbolKerMLType
	// SymbolSatisfyRequirementUsage classifies a `satisfy requirement` usage: a
	// RequirementUsage specialization (SysML v2 §8.3.19) with its own kind, since
	// only a satisfy usage may be an assertion of a requirement's satisfaction.
	SymbolSatisfyRequirementUsage
	// SymbolRelationship classifies a relationship written keyword-first as a
	// member of its own (`specialization Gen subtype A specializes B`), whose two
	// ends are ordered (KerML §7.2).
	SymbolRelationship
	// SymbolMultiplicity classifies a named multiplicity member, `multiplicity
	// exactlyOne [1..1]` or `multiplicity single subsets exactlyOne`.
	SymbolMultiplicity
	// SymbolReferenceUsage classifies a usage declared without a kind keyword:
	// a ReferenceUsage (SysML v2 §7.6.4), which a directed usage always is
	// (§7.6.3). It is an attribute usage for every purpose but the metaclass it
	// names.
	SymbolReferenceUsage
	// SymbolExpression classifies an expression the abstract syntax holds as an
	// element of its own (a feature's value, an operand, a result parameter),
	// which the reflective layer synthesizes from the notation's expression node.
	// It is last: the stdlib snapshot records kinds by number.
	SymbolExpression
	// SymbolKerMLFeature classifies a KerML Feature the reflective layer
	// synthesizes without a declaration: an expression's parameter.
	SymbolKerMLFeature
	// SymbolSendActionUsage classifies a send action (`send x via p;`,
	// `action a send x to q;`): an action usage whose payload, sender and
	// receiver are its parameters (SysML v2 §8.3.17.15 SendActionUsage).
	SymbolSendActionUsage
)

var symbolKindNames = map[SymbolKind]string{
	SymbolUnknown:                 "unknown",
	SymbolPackage:                 "package",
	SymbolNamespace:               "namespace",
	SymbolAlias:                   "alias",
	SymbolDependency:              "dependency",
	SymbolRelationship:            "relationship",
	SymbolExpression:              "expression",
	SymbolKerMLFeature:            "feature",
	SymbolMultiplicity:            "multiplicity",
	SymbolComment:                 "comment",
	SymbolDocumentation:           "documentation",
	SymbolTextualRepresentation:   "textualRepresentation",
	SymbolPartDef:                 "partDef",
	SymbolAttributeDef:            "attributeDef",
	SymbolPartUsage:               "partUsage",
	SymbolAttributeUsage:          "attributeUsage",
	SymbolItemDef:                 "itemDef",
	SymbolOccurrenceDef:           "occurrenceDef",
	SymbolIndividualDef:           "individualDef",
	SymbolMetadataDef:             "metadataDef",
	SymbolMetaclass:               "metaclass",
	SymbolEnumerationDef:          "enumDef",
	SymbolViewDef:                 "viewDef",
	SymbolViewpointDef:            "viewpointDef",
	SymbolRenderingDef:            "renderingDef",
	SymbolConcernDef:              "concernDef",
	SymbolConnectionDef:           "connectionDef",
	SymbolFlowDef:                 "flowDef",
	SymbolPortDef:                 "portDef",
	SymbolInterfaceDef:            "interfaceDef",
	SymbolAllocationDef:           "allocationDef",
	SymbolActionDef:               "actionDef",
	SymbolStateDef:                "stateDef",
	SymbolCalcDef:                 "calcDef",
	SymbolConstraintDef:           "constraintDef",
	SymbolRequirementDef:          "requirementDef",
	SymbolCaseDef:                 "caseDef",
	SymbolAnalysisCaseDef:         "analysisCaseDef",
	SymbolVerificationCaseDef:     "verificationCaseDef",
	SymbolUseCaseDef:              "useCaseDef",
	SymbolItemUsage:               "itemUsage",
	SymbolOccurrenceUsage:         "occurrenceUsage",
	SymbolIndividualUsage:         "individualUsage",
	SymbolMetadataUsage:           "metadataUsage",
	SymbolEnumerationUsage:        "enumUsage",
	SymbolViewUsage:               "viewUsage",
	SymbolViewpointUsage:          "viewpointUsage",
	SymbolRenderingUsage:          "renderingUsage",
	SymbolConcernUsage:            "concernUsage",
	SymbolConnectionUsage:         "connectionUsage",
	SymbolBindingUsage:            "bindingConnectorAsUsage",
	SymbolSuccessionUsage:         "successionAsUsage",
	SymbolFlowUsage:               "flowUsage",
	SymbolSuccessionFlowUsage:     "successionFlowUsage",
	SymbolPortUsage:               "portUsage",
	SymbolInterfaceUsage:          "interfaceUsage",
	SymbolAllocationUsage:         "allocationUsage",
	SymbolActionUsage:             "actionUsage",
	SymbolAcceptActionUsage:       "acceptActionUsage",
	SymbolAssignmentActionUsage:   "assignmentActionUsage",
	SymbolPerformActionUsage:      "performActionUsage",
	SymbolIfActionUsage:           "ifActionUsage",
	SymbolWhileLoopActionUsage:    "whileLoopActionUsage",
	SymbolForLoopActionUsage:      "forLoopActionUsage",
	SymbolTerminateActionUsage:    "terminateActionUsage",
	SymbolStateUsage:              "stateUsage",
	SymbolCalcUsage:               "calcUsage",
	SymbolConstraintUsage:         "constraintUsage",
	SymbolRequirementUsage:        "requirementUsage",
	SymbolSatisfyRequirementUsage: "satisfyRequirementUsage",
	SymbolCaseUsage:               "caseUsage",
	SymbolAnalysisCaseUsage:       "analysisCaseUsage",
	SymbolVerificationCaseUsage:   "verificationCaseUsage",
	SymbolUseCaseUsage:            "useCaseUsage",
	SymbolConnectorEnd:            "connectorEnd",
	SymbolCrossFeature:            "crossFeature",
	SymbolKerMLType:               "kermlType",
	SymbolReferenceUsage:          "referenceUsage",
	SymbolSendActionUsage:         "sendActionUsage",
}

// String returns the display name of the kind.
func (k SymbolKind) String() string {
	if s, ok := symbolKindNames[k]; ok {
		return s
	}
	return "unknown"
}

// Named reports whether the kind is a known one with a display name of its own.
func (k SymbolKind) Named() bool {
	_, ok := symbolKindNames[k]
	return ok && k != SymbolUnknown
}

// Family names the kind by its keyword, without the def/usage distinction: SymbolActionDef, SymbolActionUsage
// and every action-node kind are "action", SymbolUseCaseDef "use case", SymbolSuccessionFlowUsage "flow".
func (k SymbolKind) Family() string {
	switch {
	case k.IsActionUsage():
		return "action"
	case k == SymbolSuccessionFlowUsage:
		return "flow"
	case k == SymbolSuccessionUsage:
		return "succession"
	}
	name := k.String()
	name = strings.TrimSuffix(strings.TrimSuffix(name, "Def"), "Usage")
	return spacedWords(name)
}

// Phrase names the kind in words for a message: "part definition", "attribute usage", "package".
func (k SymbolKind) Phrase() string {
	family := k.Family()
	switch {
	case k.IsDefinition():
		return family + " definition"
	case k.IsFeature():
		return family + " usage"
	}
	return family
}

// IsFeature reports whether k classifies a KerML Feature (KerML 1.0 §8.3.3): a
// usage of any kind, a connector end or a multiplicity, never a type or a namespace.
func (k SymbolKind) IsFeature() bool {
	if k.IsActionUsage() {
		return true
	}
	switch k {
	case SymbolPartUsage, SymbolAttributeUsage, SymbolItemUsage, SymbolOccurrenceUsage,
		SymbolIndividualUsage, SymbolMetadataUsage, SymbolEnumerationUsage, SymbolViewUsage,
		SymbolViewpointUsage, SymbolRenderingUsage, SymbolConcernUsage, SymbolConnectionUsage,
		SymbolBindingUsage, SymbolSuccessionUsage, SymbolFlowUsage, SymbolSuccessionFlowUsage, SymbolPortUsage,
		SymbolInterfaceUsage, SymbolAllocationUsage, SymbolStateUsage, SymbolCalcUsage,
		SymbolConstraintUsage, SymbolRequirementUsage, SymbolSatisfyRequirementUsage,
		SymbolCaseUsage, SymbolAnalysisCaseUsage, SymbolVerificationCaseUsage, SymbolUseCaseUsage,
		SymbolConnectorEnd, SymbolCrossFeature, SymbolMultiplicity, SymbolReferenceUsage,
		SymbolKerMLFeature:
		return true
	}
	return false
}

// IsAction reports whether k classifies an action: an action definition or usage,
// or a use case definition or usage, which is a case, a calculation and so an action
// (SysML v2 §7.17, §7.19) and runs as one. An analysis or verification case runs as
// the calculation it is.
func (k SymbolKind) IsAction() bool {
	switch k {
	case SymbolActionDef, SymbolUseCaseDef, SymbolUseCaseUsage:
		return true
	}
	return k.IsActionUsage()
}

// IsActionUsage reports whether k classifies an action usage: a plain one or an action
// node (a send included), which is an ActionUsage of its own metaclass (SysML v2 §8.2.2.17).
func (k SymbolKind) IsActionUsage() bool {
	switch k {
	case SymbolActionUsage, SymbolSendActionUsage, SymbolAcceptActionUsage, SymbolAssignmentActionUsage, SymbolPerformActionUsage,
		SymbolIfActionUsage, SymbolWhileLoopActionUsage, SymbolForLoopActionUsage, SymbolTerminateActionUsage:
		return true
	}
	return false
}

// IsObject reports whether k declares an object: a part, item, occurrence or
// individual definition or usage, which performs the behaviors it owns.
func (k SymbolKind) IsObject() bool {
	switch k {
	case SymbolPartDef, SymbolPartUsage,
		SymbolItemDef, SymbolItemUsage,
		SymbolOccurrenceDef, SymbolOccurrenceUsage,
		SymbolIndividualDef, SymbolIndividualUsage:
		return true
	}
	return false
}

// IsBehaviorDef reports whether k is a behavior definition: an action, state,
// calc or case def, a run of which has an occurrence of its own.
func (k SymbolKind) IsBehaviorDef() bool {
	switch k {
	case SymbolActionDef, SymbolStateDef, SymbolCalcDef,
		SymbolCaseDef, SymbolAnalysisCaseDef,
		SymbolVerificationCaseDef, SymbolUseCaseDef:
		return true
	}
	return false
}

// IsBehaviorUsage reports whether k is a behavior usage: a performance that
// takes its `this` from what owns it.
func (k SymbolKind) IsBehaviorUsage() bool {
	switch k {
	case SymbolStateUsage, SymbolCalcUsage,
		SymbolCaseUsage, SymbolAnalysisCaseUsage,
		SymbolVerificationCaseUsage, SymbolUseCaseUsage,
		SymbolConstraintUsage, SymbolRequirementUsage:
		return true
	}
	return k.IsActionUsage()
}

// IsPerformance reports whether k declares a performance: a behavior
// definition or a behavior usage, whose instances are performances.
func (k SymbolKind) IsPerformance() bool {
	return k.IsBehaviorDef() || k.IsBehaviorUsage()
}

// IsFlowUsage reports whether k classifies a flow usage, a succession flow included.
func (k SymbolKind) IsFlowUsage() bool {
	return k == SymbolFlowUsage || k == SymbolSuccessionFlowUsage
}

// IsAttributeLike reports whether k classifies a usage carrying attribute
// features: an attribute usage, or a kindless reference usage, which is an
// attribute for every purpose but the metaclass it names.
func (k SymbolKind) IsAttributeLike() bool {
	return k == SymbolAttributeUsage || k == SymbolReferenceUsage
}

// IsFeature reports whether s declares a KerML Feature: by its kind, or by its
// usage declaration when the kind is unclassified (a named binding).
// Owner is the element s was declared in, and nil at the root of a document
// or for a nil symbol.
func (s *Symbol) Owner() *Symbol {
	if s == nil || s.OwnerScope == nil {
		return nil
	}
	return s.OwnerScope.Owner()
}

func (s *Symbol) IsFeature() bool {
	if s.Kind != SymbolUnknown {
		return s.Kind.IsFeature()
	}
	return s.DeclaresUsage()
}

// IsDefinition reports whether k classifies a definition — a SysML `def` or a
// KerML classifier — as opposed to a usage or a non-type member.
func (k SymbolKind) IsDefinition() bool {
	switch k {
	case SymbolPartDef, SymbolAttributeDef, SymbolItemDef, SymbolOccurrenceDef,
		SymbolIndividualDef, SymbolMetadataDef, SymbolMetaclass, SymbolEnumerationDef,
		SymbolViewDef, SymbolViewpointDef, SymbolRenderingDef, SymbolConcernDef,
		SymbolConnectionDef, SymbolFlowDef, SymbolPortDef, SymbolInterfaceDef,
		SymbolAllocationDef, SymbolActionDef, SymbolStateDef, SymbolCalcDef,
		SymbolConstraintDef, SymbolRequirementDef, SymbolCaseDef, SymbolAnalysisCaseDef,
		SymbolVerificationCaseDef, SymbolUseCaseDef, SymbolKerMLType:
		return true
	}
	return false
}

// Notation names a symbol the way the notation declares it — "part def",
// "state", "render" — rather than by its internal classification.
func (s *Symbol) Notation() string {
	if s.Recorded() && s.Facts.Notation != "" {
		return s.Facts.Notation
	}
	if n := ast.Notation(s.Decl); n != "" {
		return n
	}
	// A declaration the notation has no keyword of its own for — and a cached
	// library symbol, which carries no declaration at all — is named by its
	// classification.
	if s.Kind == SymbolSuccessionUsage {
		// The classification spells the metaclass, SuccessionAsUsage; the notation says no `as`.
		return "succession usage"
	}
	return spacedWords(s.Kind.String())
}

// spacedWords turns a camel-cased classification into lower-case words, so
// "partDef" reads as "part def".
func spacedWords(name string) string {
	var b strings.Builder
	for i, ch := range name {
		if ch >= 'A' && ch <= 'Z' {
			if i > 0 {
				b.WriteByte(' ')
			}
			ch += 'a' - 'A'
		}
		b.WriteRune(ch)
	}
	return b.String()
}

// UnitFacts is a measurement unit reduced to a scale factor over base units,
// each named by its qualified name, in the form a library index cache carries.
type UnitFacts struct {
	ScaleNum float64
	ScaleDen float64
	Factors  []UnitFactorFacts

	// Irreducible marks a measurement unit whose reduction is not derivable
	// from its declaration, so that it is still known to be a unit.
	Irreducible bool
}

// UnitFactorFacts is one base unit of a reduced measurement unit, named by its
// qualified name, and its exponent.
type UnitFactorFacts struct {
	FQN      string
	Exponent float64
}

// DimensionFacts is a quantity dimension in the form a library index cache
// carries: the base quantities it is a product of powers of, each named by its
// qualified name. No factors is the dimension of a count or of a like ratio.
type DimensionFacts struct {
	Factors []DimensionFactorFacts
}

// DimensionFactorFacts is one base quantity of a dimension, named by its
// qualified name, and its exponent.
type DimensionFactorFacts struct {
	FQN      string
	Exponent float64
}

// Symbol describes one declared name. The same declaration may be reachable
// through more than one Symbol only when it declares both a short and a
// primary name; in that case a single Symbol is registered under both keys.
type Symbol struct {
	Name       string         // the key this Symbol was primarily created for
	Kind       SymbolKind     // classification
	Decl       ast.Node       // the declaring AST node
	Visibility ast.Visibility // declared visibility
	DeclSpan   source.Span    // span of the declaration (for diagnostics)
	NameSpan   source.Span    // span of the declared identifier alone (for rename); zero when unknown
	Scope      *Scope         // the child scope this declaration owns, or nil for leaves
	OwnerScope *Scope         // the enclosing scope this declaration was declared in

	// LeadingTrivia is the comment/note trivia of the member wrapper preceding this
	// declaration, captured before unwrap since the inner Decl does not carry it.
	LeadingTrivia []ast.Trivia

	DocName string // name of the document that declares this symbol (stamped after Build)

	// Facts is the derived analysis installed for a library symbol, a memo of
	// work its declaration would otherwise repeat. Nil for everything else.
	Facts *LibraryFacts

	// Expr is set on a symbol the reflective layer synthesizes for an
	// expression element (SymbolExpression); nil for a declared symbol.
	Expr *ExpressionElement

	// ShortName is the short name from Identification (e.g., "kg" for "kilogram").
	// Empty if the declaration states none.
	ShortName string

	// EmptyNames tells which of Name and ShortName is the empty name `''`
	// rather than no name at all (KerML §8.2.2.3).
	EmptyNames EmptyNames

	// Naming records how the symbol came by its Name: declared, or derived
	// from its naming feature (KerML 7.3.4.5 Feature::effectiveName).
	Naming Naming

	// NamingTarget is the reference that named this symbol when Naming is
	// derived: the target of its reference subsetting or redefinition. Resolving
	// that reference must not see the name it gave away, or it would resolve to
	// the feature that borrowed it (KerML 7.3.4.5).
	NamingTarget ast.Node

	// Implicit is the written relationship this symbol reflects, or nil for
	// every ordinary symbol (see ImplicitRelationship).
	Implicit *ImplicitRelationship

	// Chain is the chain target this symbol denotes as a feature, or nil for
	// every ordinary symbol (see ChainingFeature).
	Chain *ChainingFeature

	// Inclusion is set on an element held for an implied relationship, or nil for
	// every other symbol (see InclusionElement).
	Inclusion *InclusionElement
}

// EmptyNames is the set of a symbol's identifiers that are the empty name.
type EmptyNames uint8

const (
	// EmptyName: Name is the empty name, by which the symbol is a named member.
	EmptyName EmptyNames = 1 << iota
	// EmptyShortName: ShortName is the empty name.
	EmptyShortName
)

// Named reports whether the symbol has a name, the empty unrestricted name included.
func (s *Symbol) Named() bool {
	return s.Name != "" || s.EmptyNames&EmptyName != 0
}

// HasShortName reports whether the symbol has a short name, the empty one included.
func (s *Symbol) HasShortName() bool {
	return s.ShortName != "" || s.EmptyNames&EmptyShortName != 0
}

// Naming tells where a symbol's Name comes from.
type Naming uint8

const (
	// NamedByDeclaration: Name is the declared name, or empty.
	NamedByDeclaration Naming = iota

	// NamedByReference: Name is the name of the feature the declaration
	// references (`perform a;`), an ordinary member name that hides nothing.
	NamedByReference

	// NamedByRedefinition: Name is the name of the feature the declaration
	// redefines (`part :>> p;`), which it replaces in its owner.
	NamedByRedefinition

	// NamedByRole: Name is the role the declaration takes under its owner (a
	// transition's `effect`), under which it resolves while declaring no identifier.
	NamedByRole
)

// EffectiveName reports whether Name was derived from a naming feature
// rather than declared.
func (s *Symbol) EffectiveName() bool {
	return s.Naming != NamedByDeclaration
}

// AnnotationFacts is one metadata annotation reduced to names and constants: the
// fully-qualified name of the metadata type annotating it, the reference that
// restores that type (zero when none reaches it), and the values the annotation
// body binds its features to, as written.
type AnnotationFacts struct {
	TypeFQN string
	Type    ElementRef
	// Span locates the node stating the annotation in its document.
	Span   source.Span
	Values []AnnotationValueFacts
}

// AnnotationValueFacts is one feature binding inside an annotation body
// (`@Safety{isMandatory = true;}`), holding the value already evaluated, so that
// a filter condition reading it decides the same way where the declaration it
// came from is gone. Values lists every value a sequence expression binds
// (`tags = ("a", "b");`); Value is the one constant when there is exactly one,
// and unknown otherwise.
type AnnotationValueFacts struct {
	Feature string
	Value   FilterValue
	Values  []FilterValue
	// Bound reports whether the annotation body writes this feature, as opposed
	// to its value coming from the metadata type's default.
	Bound bool
}
