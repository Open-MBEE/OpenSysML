package ast

import (
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// DefinitionKind discriminates the concrete definition taxonomy element.
type DefinitionKind int

const (
	DefPart DefinitionKind = iota
	DefAttribute
	// Tier A — pure keyword-swaps of the part/attribute pattern.
	DefItem
	DefOccurrence
	DefIndividual
	DefMetaclass
	DefMetadata
	DefEnumeration
	DefView
	DefViewpoint
	DefRendering
	DefConcern
	// Tier B — distinctive declaration grammar.
	DefConnection
	DefFlow
	DefPort
	DefInterface
	DefAllocation
	DefBinding
	// Tier C — nested behavioral bodies (generic body this cycle).
	DefAction
	DefState
	DefCalc
	DefConstraint
	DefRequirement
	DefCase
	DefAnalysisCase
	DefVerificationCase
	DefUseCase
	// KerML structural kinds
	DefBehavior
	DefAssoc
	DefStruct
	DefClass
	DefPredicate
	DefBool
)

// definitionKindNames are the notations of the kinds, indexed by kind.
var definitionKindNames = [...]string{
	DefPart:             "part",
	DefAttribute:        "attribute",
	DefItem:             "item",
	DefOccurrence:       "occurrence",
	DefIndividual:       "individual",
	DefMetaclass:        "metaclass",
	DefMetadata:         "metadata",
	DefEnumeration:      "enum",
	DefView:             "view",
	DefViewpoint:        "viewpoint",
	DefRendering:        "rendering",
	DefConcern:          "concern",
	DefConnection:       "connection",
	DefFlow:             "flow",
	DefPort:             "port",
	DefInterface:        "interface",
	DefAllocation:       "allocation",
	DefBinding:          "binding",
	DefAction:           "action",
	DefState:            "state",
	DefCalc:             "calc",
	DefConstraint:       "constraint",
	DefRequirement:      "requirement",
	DefCase:             "case",
	DefAnalysisCase:     "analysis case",
	DefVerificationCase: "verification case",
	DefUseCase:          "use case",
	DefBehavior:         "behavior",
	DefAssoc:            "assoc",
	DefStruct:           "struct",
	DefClass:            "class",
	DefPredicate:        "predicate",
	DefBool:             "bool",
}

// IsAction reports whether a definition of the kind defines an action: an action
// definition, or a use case definition, which is a case, a calculation and so an
// action definition (SysML v2 §7.17, §7.19) whose body is an action body.
func (k DefinitionKind) IsAction() bool {
	return k == DefAction || k == DefUseCase
}

// HasActionBodyItems reports whether a definition of the kind owns ActionBodyItems, so a `then` among its members
// may carry a body: an action or occurrence body, and a calculation, constraint or case body, which carry them too.
func (k DefinitionKind) HasActionBodyItems() bool {
	switch k {
	case DefAction, DefOccurrence, DefCalc, DefConstraint, DefCase, DefAnalysisCase, DefVerificationCase, DefUseCase:
		return true
	}
	return false
}

func (k DefinitionKind) String() string {
	if int(k) < 0 || int(k) >= len(definitionKindNames) {
		return "unknown"
	}
	return definitionKindNames[k]
}

// PortionKind is the portion an occurrence usage declares of its type
// (OccurrenceUsage::portionKind, SysML v2 8.3.9.11).
type PortionKind int

const (
	PortionNone PortionKind = iota
	PortionSnapshot
	PortionTimeslice
)

// Keyword returns the notation for the portion kind, empty for PortionNone.
func (k PortionKind) Keyword() string {
	switch k {
	case PortionSnapshot:
		return "snapshot"
	case PortionTimeslice:
		return "timeslice"
	}
	return ""
}

// UsageKind discriminates the concrete usage taxonomy element.
type UsageKind int

const (
	UsagePart UsageKind = iota
	UsageAttribute
	// Tier A.
	UsageItem
	UsageOccurrence
	UsageIndividual
	UsageMetadata
	UsageEnumeration
	UsageView
	UsageViewpoint
	UsageRendering
	// UsageViewRendering is the rendering a view body names with `render`
	// (SysML.xtext ViewRenderingMember/ViewRenderingUsage, SysML v2 §8.3.26): a
	// RenderingUsage owned by a ViewRenderingMembership, which either references
	// an existing rendering (`render asTreeDiagram;`) or declares one
	// (`render rendering r : AsTree;`).
	UsageViewRendering
	UsageConcern
	// UsageFramedConcern is the concern a requirement, concern or viewpoint body
	// frames with `frame` (SysML.xtext FramedConcernMember/FramedConcernUsage,
	// SysML v2 §8.3.20): a ConcernUsage owned by a FramedConcernMembership,
	// either referencing an existing concern (`frame 'system breakdown';`) or
	// declaring one (`frame concern c : SafetyConcern;`).
	UsageFramedConcern
	// Tier B.
	UsageConnection
	UsageConnector
	UsageSuccession
	UsageFlow
	UsagePort
	UsageInterface
	UsageInteraction
	UsageAllocation
	UsageBinding
	// Tier C.
	UsageAction
	UsageState
	UsageTransition
	UsageStep
	UsageCalc
	UsageExpr
	UsageConstraint
	UsageRequirement
	UsageSatisfy // satisfy requirement ... by ...
	UsageSubject
	// UsageActor is an actor of a requirement, use case or viewpoint
	// (SysML.xtext ActorMember/ActorUsage, SysML v2 §8.3.19): a PartUsage owned
	// by an ActorMembership. The notation declares it; it has no reference form.
	UsageActor
	// UsageStakeholder is a stakeholder of a requirement, concern or viewpoint
	// (SysML.xtext StakeholderMember/StakeholderUsage, SysML v2 §8.3.19): a
	// PartUsage owned by a StakeholderMembership, declared like an actor.
	UsageStakeholder
	UsageObjective
	UsageCase
	UsageAnalysisCase
	UsageVerificationCase
	UsageUseCase
	// KerML structural kinds
	UsageBehavior
	UsageAssoc
	UsageStruct
	UsageClass
	UsagePredicate
	UsageBool
)

// usageKindNames are the notations of the kinds, indexed by kind.
var usageKindNames = [...]string{
	UsagePart:             "part",
	UsageAttribute:        "attribute",
	UsageItem:             "item",
	UsageOccurrence:       "occurrence",
	UsageIndividual:       "individual",
	UsageMetadata:         "metadata",
	UsageEnumeration:      "enum",
	UsageView:             "view",
	UsageViewpoint:        "viewpoint",
	UsageRendering:        "rendering",
	UsageViewRendering:    "render",
	UsageConcern:          "concern",
	UsageFramedConcern:    "frame",
	UsageConnection:       "connection",
	UsageConnector:        "connector",
	UsageSuccession:       "succession",
	UsageFlow:             "flow",
	UsagePort:             "port",
	UsageInterface:        "interface",
	UsageInteraction:      "interaction",
	UsageAllocation:       "allocation",
	UsageBinding:          "binding",
	UsageAction:           "action",
	UsageState:            "state",
	UsageTransition:       "transition",
	UsageStep:             "step",
	UsageCalc:             "calc",
	UsageExpr:             "expr",
	UsageConstraint:       "constraint",
	UsageRequirement:      "requirement",
	UsageSatisfy:          "satisfy",
	UsageSubject:          "subject",
	UsageActor:            "actor",
	UsageStakeholder:      "stakeholder",
	UsageObjective:        "objective",
	UsageCase:             "case",
	UsageAnalysisCase:     "analysis case",
	UsageVerificationCase: "verification case",
	UsageUseCase:          "use case",
	UsageBehavior:         "behavior",
	UsageAssoc:            "assoc",
	UsageStruct:           "struct",
	UsageClass:            "class",
	UsagePredicate:        "predicate",
	UsageBool:             "bool",
}

func (k UsageKind) String() string {
	if int(k) < 0 || int(k) >= len(usageKindNames) {
		return "unknown"
	}
	return usageKindNames[k]
}

// HasActionBodyItems reports whether a usage of the kind owns ActionBodyItems, as the parser reads its body: an action
// body, or a calculation, constraint or case body (SysML.xtext CalculationBodyItem, CaseBodyItem); a step's is a feature body.
func (k UsageKind) HasActionBodyItems() bool {
	switch k {
	case UsageAction, UsageCalc, UsageExpr, UsageConstraint, UsagePredicate, UsageBool,
		UsageCase, UsageAnalysisCase, UsageVerificationCase, UsageUseCase:
		return true
	}
	return false
}

// IsAction reports whether a usage of the kind is an action usage: an action, or a
// use case, which is a case, a calculation and so an action usage (SysML v2 §7.17,
// §7.19) whose body is an action body. An analysis or verification case is run as
// the calculation it is, not as an action.
func (k UsageKind) IsAction() bool {
	return k == UsageAction || k == UsageUseCase
}

// IsEdge reports whether a usage of the kind is a connector or transition relating
// other members rather than declaring one: a `then` stating no source sequences past it.
func (k UsageKind) IsEdge() bool {
	switch k {
	case UsageSuccession, UsageTransition, UsageConnector, UsageFlow, UsageBinding,
		UsageConnection, UsageInterface, UsageAllocation:
		return true
	}
	return false
}

// RelationshipKind discriminates a specialization/typing edge at a
// definition or usage declaration head.
type RelationshipKind int

const (
	RelTyping      RelationshipKind = iota // ':' / 'defined by'
	RelSpecializes                         // 'specializes' / ':>'
	RelSubsets                             // 'subsets' / ':>'
	RelRedefines                           // 'redefines' / ':>>'
	// RelReferences models a KerML ReferenceSubsetting: the single owned
	// subsetting a feature may syntactically distinguish with 'references' /
	// '::>' (KerML 8.3.3.3.9). The 'via', 'about' and 'by' clauses of accept
	// actions, metadata usages and satisfy usages name related elements
	// without subsetting them, so they carry their own kinds below.
	RelReferences // 'references' / '::>'
	RelCrosses    // 'crosses' / '=>'
	RelDisjoint   // 'disjoint from'
	RelIntersects // 'intersects'
	RelInverseOf  // 'inverse of'
	RelUnions     // 'unions'
	RelChains     // 'chains'
	RelIncludes   // 'includes' (use case inclusion)
	RelVia        // 'via' (accept action receiving port)
	RelAnnotates  // 'about' (metadata annotated element)
	RelSubject    // 'by' (satisfy/verify subject)
	// RelFeaturedBy models a KerML TypeFeaturing written in a feature
	// declaration: `featured by T` states a type the feature is a feature of
	// (KerML.xtext TypeFeaturingPart, 8.3.3.1.4). KerML notation only.
	RelFeaturedBy  // 'featured by'
	RelDifferences // 'differences'
)

// relationshipKeywords maps a spelled-out relationship keyword to its kind.
var relationshipKeywords = map[string]RelationshipKind{
	"specializes": RelSpecializes,
	"subsets":     RelSubsets,
	"redefines":   RelRedefines,
	"references":  RelReferences,
	"crosses":     RelCrosses,
	"intersects":  RelIntersects,
	"disjoint":    RelDisjoint, // followed by 'from' keyword
	"unions":      RelUnions,
	"differences": RelDifferences,
	"chains":      RelChains,
}

// RelationshipKeyword is the kind of relationship a keyword spells out after a declaration's name.
func RelationshipKeyword(kw string) (RelationshipKind, bool) {
	k, ok := relationshipKeywords[kw]
	return k, ok
}

// ReferenceSubsets reports whether k is a ReferenceSubsetting: `::>` or a use
// case inclusion, an OwnedReferenceSubsetting in SysML.xtext IncludeUseCaseUsage.
func (k RelationshipKind) ReferenceSubsets() bool {
	return k == RelReferences || k == RelIncludes
}

func (k RelationshipKind) String() string {
	switch k {
	case RelTyping:
		return "typing"
	case RelSpecializes:
		return "specializes"
	case RelSubsets:
		return "subsets"
	case RelRedefines:
		return "redefines"
	case RelReferences:
		return "references"
	case RelCrosses:
		return "crosses"
	case RelDisjoint:
		return "disjoint"
	case RelIntersects:
		return "intersects"
	case RelInverseOf:
		return "inverse"
	case RelUnions:
		return "unions"
	case RelChains:
		return "chains"
	case RelIncludes:
		return "includes"
	case RelVia:
		return "via"
	case RelAnnotates:
		return "about"
	case RelSubject:
		return "by"
	case RelFeaturedBy:
		return "featured by"
	case RelDifferences:
		return "differences"
	default:
		return "unknown"
	}
}

// FeatureDirection is the in/out/inout direction modifier on a usage.
type FeatureDirection int

const (
	DirNone FeatureDirection = iota
	DirIn
	DirOut
	DirInOut
)

func (d FeatureDirection) String() string {
	switch d {
	case DirIn:
		return "in"
	case DirOut:
		return "out"
	case DirInOut:
		return "inout"
	default:
		return "none"
	}
}

// Relationship is one specialization/typing edge: exactly one Target. A
// clause with multiple targets (`specializes A, B`) produces multiple
// Relationship entries sharing the same Kind.
type Relationship struct {
	NodeBase
	Kind   RelationshipKind
	Target Node // QualifiedName or Expression (e.g., FeatureChainExpr for interfacingPorts.incomingTransfers)
	// Conjugated records the `~` of a ConjugatedPortTyping (SysML v2
	// 8.3.12.3): the type is the conjugate of Target, which reverses the
	// directions of the target port definition's features.
	Conjugated bool
	// Multiplicity is the end multiplicity written ahead of a connector end this
	// relationship states: the `[0..1]` of `bind [0..1] a = b` (SysML.xtext:1020).
	Multiplicity *Multiplicity
	// TypedBy spans the `typed by` a typing was spelled with (KerML.xtext:600);
	// zero for `:` or `defined by`, and on later targets of the same clause.
	TypedBy source.Span
}

// Multiplicity is a `[n]` / `[lo..hi]` / `[*]` bound on a usage. Bounds are
// expression Nodes (reusing the expression AST); `*` becomes LiteralInfinity.
// For the single-bound form `[n]`, Upper holds n and IsRange is false.
type Multiplicity struct {
	NodeBase
	Lower   Node
	Upper   Node
	IsRange bool
}

// Definition is a `part def` / `attribute def` (and future kinds) node.
type Definition struct {
	NodeBase
	Prefixes []*PrefixMetadata
	Kind     DefinitionKind
	// Keyword is the kind keyword as written, kept for the same reason as
	// Usage.Keyword.
	Keyword string
	// HasDefKeyword records the `def` of a SysML `part def`, which a KerML
	// classifier declaration of the same kind is written without.
	HasDefKeyword bool
	IsAbstract    bool
	IsVariation   bool
	IsAll         bool // 'all' multiplicity propagation modifier
	IsConstant    bool // 'constant' feature modifier
	IsEvent       bool // 'event' modifier for event-driven occurrences
	IsIndividual  bool // 'individual' modifier: `individual part def` (SysML v2 8.3.9.11)
	// IndividualKeyword spans the `individual` written, zero when none was.
	IndividualKeyword source.Span
	// IsParallel is the `parallel` before a state body: the state's substates
	// are orthogonal (SysML v2 StateDefinition::isParallel).
	IsParallel    bool
	Visibility    Visibility
	Ident         Identification
	Multiplicity  *Multiplicity
	Relationships []*Relationship
	Members       []Node
	HasBody       bool
}

// Usage is a `part` / `attribute` usage node (and all other usage kinds).
type Usage struct {
	NodeBase
	Prefixes []*PrefixMetadata
	Kind     UsageKind
	// Keyword is the kind keyword as written. Several synonyms map to one Kind
	// (`datatype`, `feature` and `attribute` all give UsageAttribute), so it is
	// kept to tell those spellings apart. Empty where none was written: the
	// anonymous action of a braced `entry { … }` or transition `do { … }`.
	Keyword string
	// PrefixKeyword is the keyword written ahead of the kind keyword to qualify
	// it rather than to name the declaration: the `assert` of
	// `assert constraint c : C` (SysML.xtext AssertConstraintUsage).
	PrefixKeyword string
	IsAbstract    bool
	IsVariation   bool // 'variation' modifier: the usage is a variation point
	IsVariant     bool // declared with 'variant': a variant of the enclosing variation
	IsReference   bool
	IsVariable    bool // 'var' feature modifier
	IsAll         bool // 'all' multiplicity propagation modifier
	IsEnd         bool // 'end' feature modifier
	IsChain       bool // 'chain' feature modifier
	IsConstant    bool // 'constant' feature modifier
	IsEvent       bool // 'event' modifier for event-driven occurrences
	IsIndividual  bool // 'individual' modifier: OccurrenceUsage::isIndividual
	// IndividualKeyword spans the `individual` written, zero when none was.
	IndividualKeyword source.Span
	// Portion is the `snapshot` or `timeslice` prefix of an occurrence usage
	// (OccurrenceUsage::portionKind, SysML v2 8.3.9.11).
	Portion  PortionKind
	IsAccept bool // 'accept' action for message consumption
	// IsBodyParameter marks the `action [<name>] { … }` a loop or branch body is
	// written as (SysML.xtext ActionBodyParameter), not a nested action node.
	IsBodyParameter bool
	// IsActionNode marks an action written as one node with its statement
	// (`action s send x to r;`, SysML.xtext SendNode): Members hold that statement, not a body.
	IsActionNode bool
	// IsTerminate marks a terminate action usage (`action stop terminate;`,
	// SysML.xtext TerminateActionUsage): a token reaching it ends the containing performance.
	IsTerminate bool
	// Terminates is the occurrence a terminate action usage names after its
	// `terminate` (`action stop terminate process;`, SysML.xtext TerminateNode's
	// NodeParameterMember); nil when it terminates the occurrence containing it.
	Terminates *TerminateStatement
	IsResult   bool // declared with 'return': the result parameter of a calculation/expression
	// ReturnDirection is the direction written on a result parameter (`return in s`), DirNone
	// for none; Direction is `out` whatever was written, as its membership requires.
	ReturnDirection FeatureDirection
	// IsNegated is the `not` of `assert not constraint { … }` and
	// `assert not satisfy … by …`: the conditions are asserted to be false
	// (Invariant::isNegated, SysML v2 §8.3.21.10).
	IsNegated bool
	// DeclaresRequirement is the `requirement` of `satisfy requirement r by v`:
	// the satisfy/verify usage declares its requirement rather than referencing one.
	DeclaresRequirement bool
	Visibility          Visibility
	Direction           FeatureDirection
	IsComposite         bool
	// IsPortion is the `portion` of `portion feature p`: the feature's values
	// are portions of its featuring instances (KerML Feature::isPortion).
	IsPortion bool
	// IsParallel is the `parallel` before a state body (StateUsage::isParallel).
	IsParallel    bool
	IsDerived     bool
	IsOrdered     bool
	IsNonunique   bool
	Ident         Identification
	Relationships []*Relationship
	Multiplicity  *Multiplicity
	// CrossFeature is the cross feature an end declares inline ahead of its own
	// declaration (KerML.xtext OwnedCrossFeatureMember).
	CrossFeature      *CrossFeatureMember
	Value             Node
	ValueOperatorSpan source.Span
	// ValueIsDefault and ValueIsInitial are the `default` and `:=` of the value
	// part (KerML FeatureValue::isDefault, isInitial).
	ValueIsDefault bool
	ValueIsInitial bool
	Members        []Node
	HasBody        bool

	// Tier B connection/flow/port grammar. These are nil/zero for kinds
	// that do not use them.
	ConnectorEnds []*ConnectorEnd // connection / interface / allocation usage ends
	FlowEnds      *FlowEnds       // flow usage ends
}

// DeclMembers is the body of a definition or usage, and nil for any other node.
func DeclMembers(decl Node) []Node {
	switch n := decl.(type) {
	case *Definition:
		return n.Members
	case *Usage:
		return n.Members
	}
	return nil
}

// IsSuccessionFlow reports whether the usage is a `succession flow`: a flow that
// also orders its ends (SysML v2 SuccessionFlowUsage).
func (u *Usage) IsSuccessionFlow() bool {
	return u.Kind == UsageFlow && u.PrefixKeyword == "succession"
}

// IsEmptyAction reports the action a transition's bare `do` performs, which
// states nothing (SysML.xtext EmptyActionUsage).
func (u *Usage) IsEmptyAction() bool {
	return u.Kind == UsageAction && u.Keyword == "" && u.NodeSpan.Len == 0
}

// PerformKeywordImplied reports whether the usage is a perform that wrote no
// `perform`: a transition's `do notify`, which starts at the action it references.
func (u *Usage) PerformKeywordImplied() bool {
	if u.Kind != UsageAction || u.Keyword != "perform" || u.PrefixKeyword != "" || len(u.Relationships) == 0 {
		return false
	}
	rel := u.Relationships[0]
	return rel.Kind == RelReferences && rel.Target != nil && rel.Target.Span().Offset == u.Span().Offset
}

// IsPerformedAction reports whether the usage is a `perform action a : A;` or a
// `perform a;`: an action the owner performs (SysML v2 PerformActionUsage).
func (u *Usage) IsPerformedAction() bool {
	return u.Kind == UsageAction && (u.Keyword == "perform" || u.PrefixKeyword == "perform")
}

// IsVariantReference reports a bare `variant x;` (SysML.xtext VariantReference),
// a reference to an existing feature rather than a declaration of a new one.
// A VariantReference takes no usage prefix: `variant ref x;` declares the
// reference usage x (SysML-textual-bnf VariantUsageElement → ReferenceUsage).
func (u *Usage) IsVariantReference() bool {
	return u.IsVariant && u.Keyword == "variant" && !u.hasUsagePrefix()
}

// hasUsagePrefix reports a usage prefix written ahead of the declaration: a
// direction or one of the modifiers SysML-textual-bnf UsagePrefix spells.
func (u *Usage) hasUsagePrefix() bool {
	return u.Direction != DirNone || u.IsAbstract || u.IsVariation || u.IsReference ||
		u.IsVariable || u.IsEnd || u.IsChain || u.IsConstant || u.IsEvent || u.IsIndividual ||
		u.Portion != PortionNone || u.IsPortion || u.IsComposite || u.IsDerived
}

// IsStateAction reports whether the usage is a state's `entry a;`, `do a;` or
// `exit a;`, or the `entry action ...` form of one, each a performed action
// (SysML v2 StateSubactionMembership).
func (u *Usage) IsStateAction() bool {
	if u.Kind != UsageAction {
		return false
	}
	switch u.Keyword {
	case "entry", "do", "exit":
		return true
	}
	switch u.PrefixKeyword {
	case "entry", "do", "exit":
		return true
	}
	return false
}

// IsExhibitedState reports whether the usage is an `exhibit state s : S;` or an
// `exhibit s;`: a state the owner exhibits (SysML v2 ExhibitStateUsage).
func (u *Usage) IsExhibitedState() bool {
	return u.Kind == UsageState && (u.Keyword == "exhibit" || u.Keyword == "exhibit state")
}

// IsExtendedUsage reports a usage written by prefix metadata in place of a kind
// keyword (`#M x;`, SysML.xtext ExtendedUsage: a plain Usage, no ReferenceUsage).
func (u *Usage) IsExtendedUsage() bool {
	return u.Keyword == "" && len(u.Prefixes) > 0
}

// IsIncludedUseCase reports whether the usage is an `include use case u : U;` or
// an `include u;`: a use case the owner includes (SysML v2 IncludeUseCaseUsage).
func (u *Usage) IsIncludedUseCase() bool {
	if u.Kind != UsageUseCase {
		return false
	}
	if u.PrefixKeyword == "include" {
		return true
	}
	for _, rel := range u.Relationships {
		if rel != nil && rel.Kind == RelIncludes {
			return true
		}
	}
	return false
}

// IsVerifiedRequirement reports whether the usage is an objective's `verify r;`
// (SysML v2 RequirementVerificationMembership).
func (u *Usage) IsVerifiedRequirement() bool {
	return u.Kind == UsageSatisfy && u.Keyword == "verify"
}

// IsRequirementConstraint reports whether the usage is a requirement's
// `assume`/`require` constraint (SysML v2 RequirementConstraintMembership).
func (u *Usage) IsRequirementConstraint() bool {
	if u.Kind != UsageConstraint {
		return false
	}
	switch u.Keyword {
	case "require", "assume":
		return true
	}
	return u.PrefixKeyword == "require" || u.PrefixKeyword == "assume"
}

// IsAssumedConstraint reports whether the usage is a requirement's `assume`
// constraint (a RequirementConstraintMembership of kind assumption).
func (u *Usage) IsAssumedConstraint() bool {
	return u.IsRequirementConstraint() && (u.Keyword == "assume" || u.PrefixKeyword == "assume")
}

// ReferenceSubsettingSpecializes reports a satisfy or verify: its ReferenceSubsetting is the Subsetting
// that types it (KerML §8.3.3.3.9), and it is no EventOccurrenceUsage (§8.3.9.3), so it stays composite.
func (k UsageKind) ReferenceSubsettingSpecializes() bool {
	return k == UsageSatisfy
}

// ReferenceSubsetting returns the usage's OwnedReferenceSubsetting clause, or
// nil: a `::>` clause, or the feature a reference form names (`satisfy r;`).
func (u *Usage) ReferenceSubsetting() *Relationship {
	if u == nil {
		return nil
	}
	for _, rel := range u.Relationships {
		if rel == nil || rel.Target == nil {
			continue
		}
		if rel.Kind.ReferenceSubsets() {
			return rel
		}
	}
	return nil
}

// NamedByReference reports whether an unnamed usage takes its name from the
// feature it references: the members whose membership kind makes the reference
// their naming feature in SysML v2 (perform, exhibit, include, assume/require,
// verify, frame, render, variant), never a plain reference subsetting like
// `assert q;` or `satisfy r;`.
func (u *Usage) NamedByReference() bool {
	if u.IsVariant {
		return true
	}
	switch u.Kind {
	case UsageAction:
		return u.IsPerformedAction() || u.IsStateAction()
	case UsageState:
		return u.IsExhibitedState()
	case UsageUseCase:
		return u.IsIncludedUseCase()
	case UsageConstraint:
		return u.IsRequirementConstraint()
	case UsageSatisfy:
		return u.IsVerifiedRequirement()
	case UsageFramedConcern, UsageViewRendering:
		return true
	}
	return false
}

// HasConjugatedTyping reports whether the usage declares a `: ~P` typing.
func (u *Usage) HasConjugatedTyping() bool {
	_, ok := u.ConjugatedTyping()
	return ok
}

// ConjugatedTyping returns the usage's conjugated port typing (`: ~P`), if any.
func (u *Usage) ConjugatedTyping() (*Relationship, bool) {
	for _, r := range u.Relationships {
		if r != nil && r.Kind == RelTyping && r.Conjugated {
			return r, true
		}
	}
	return nil, false
}

// PerformedInvocation is the call an action usage performs as its value
// (`action a = tag(x);`); nil for any other usage or value.
func (u *Usage) PerformedInvocation() *InvocationExpr {
	if !u.Kind.IsAction() {
		return nil
	}
	if inv, ok := u.Value.(*InvocationExpr); ok && inv.Type != nil {
		return inv
	}
	return nil
}

// FlowEnds holds the ends of a flow usage: the `from`/`to` targets and an
// optional payload from the `of` clause. It embeds NodeBase (spannable) but is
// only ever reached through the *ast.Usage traversal case.
type FlowEnds struct {
	NodeBase
	From    Node // Flow source (qualified name or feature chain)
	To      Node // Flow target (qualified name or feature chain)
	Payload Node // optional; from the `of` clause (qualified name or feature chain)
	// PayloadDecl is the payload feature an `of` clause declares (`of p : T`), a member of the flow.
	// Payload names it, and is nil where the declaration states no name (`of :>> payload : T`).
	PayloadDecl *Usage
	// PayloadMultiplicity is the multiplicity stated with a payload type that
	// declares no feature of its own (`of Publish[1]`, `of [1] Publish`). Where
	// the payload is a declaration the multiplicity is that usage's own.
	PayloadMultiplicity *Multiplicity
}

// FlowEndSegments splits a flow end's name into the prefix the end references and the last segment its
// flow feature redefines (SysML.xtext FlowEnd): `a.p.fuel` is `a.p` and `fuel`; nil, nil when it names nothing.
func FlowEndSegments(target Node) (prefix Node, last *QualifiedName) {
	switch t := EndTarget(target).(type) {
	case *FeatureChainExpr:
		return t.Operand, t.Member
	case *FeatureReference:
		return nil, t.Name
	case *QualifiedName:
		return nil, t
	}
	return nil, nil
}

// ImpliedPayload is the payload feature an `of T` clause implies without declaring one: a usage carrying the
// clause's typing and multiplicity (SysML-textual-bnf PayloadFeature); nil for a declared or absent payload.
func (f *FlowEnds) ImpliedPayload() *Usage {
	if f == nil || f.Payload == nil || f.PayloadDecl != nil {
		return nil
	}
	span := f.Payload.Span()
	if f.PayloadMultiplicity != nil {
		other := f.PayloadMultiplicity.Span()
		start := min(span.Offset, other.Offset)
		end := max(span.Offset+span.Len, other.Offset+other.Len)
		span = source.Span{Offset: start, Len: end - start}
	}
	return &Usage{
		NodeBase:      NodeBase{NodeSpan: span},
		Kind:          UsageAttribute,
		Relationships: []*Relationship{{NodeBase: NodeBase{NodeSpan: f.Payload.Span()}, Kind: RelTyping, Target: f.Payload}},
		Multiplicity:  f.PayloadMultiplicity,
	}
}

// CrossFeatureMember is the cross feature declared inline by an end feature,
// the `x1 [0..1]` of `end x1 [0..1] feature x : C1` (KerML 8.3.4.5).
type CrossFeatureMember struct {
	NodeBase
	// The prefix after `end` is the cross feature's (KerML.xtext BasicFeaturePrefix).
	Direction     FeatureDirection
	IsDerived     bool
	IsAbstract    bool
	IsVariation   bool
	IsComposite   bool
	IsPortion     bool
	IsVariable    bool
	IsConstant    bool
	IsReference   bool
	Ident         Identification
	Multiplicity  *Multiplicity
	IsOrdered     bool
	IsNonunique   bool
	Relationships []*Relationship
}

// ConnectorEnd represents a single connector end with optional multiplicity.
type ConnectorEnd struct {
	NodeBase
	Target        Node // QualifiedName or Expression (e.g., FeatureChainExpr for occ.startShot)
	Multiplicity  *Multiplicity
	Reference     Node            // Optional "references X" clause - QualifiedName or FeatureChainExpr
	Relationships []*Relationship // Optional relationships (e.g., ::> for interface binding)
}

// ReferencedTarget returns the node naming the feature the end reference-subsets
// (`references x`, `::> x`), or nil when the end has no such clause.
func (c *ConnectorEnd) ReferencedTarget() Node {
	if c == nil {
		return nil
	}
	for _, rel := range c.Relationships {
		if rel != nil && rel.Kind == RelReferences && rel.Target != nil {
			return rel.Target
		}
	}
	return c.Reference
}

// AttachedTarget returns the node naming the feature this end attaches to: what
// it reference-subsets when it declares a name of its own (`connect bead
// references t.bead`), and the target it names otherwise (`connect a.p to b.q`).
// An indexed end (`connect s.y#(1) to k.u`) attaches to the feature it indexes,
// `s.y`; AttachedIndex is the index and AttachedSelection the end as written.
func (c *ConnectorEnd) AttachedTarget() Node {
	feature, _ := EndSelection(c.AttachedSelection())
	return feature
}

// AttachedIndex returns the index expression an indexed end selects one element
// of its feature with — the `1` of `connect s.y#(1) to k.u`, an OpenSysML
// extension — or nil for an end attaching to the feature as a whole.
func (c *ConnectorEnd) AttachedIndex() Node {
	_, index := EndSelection(c.AttachedSelection())
	return index
}

// AttachedSelection returns the node the end attaches as it was written: the
// IndexExpr of an indexed end, otherwise the same node as AttachedTarget.
func (c *ConnectorEnd) AttachedSelection() Node {
	if c == nil {
		return nil
	}
	if _, declaresName := c.DeclaredName(); declaresName {
		return c.ReferencedTarget()
	}
	if c.Target != nil {
		return c.Target
	}
	return c.Reference
}

// EndSelection splits an end's target into the feature it names and the index
// an indexed end selects one element of that feature with (`s.y#(1)`: the chain
// `s.y` and the expression `1`). A plain end is its own feature with a nil index.
func EndSelection(target Node) (feature, index Node) {
	if ix, ok := target.(*IndexExpr); ok && ix != nil && !ix.Bracket {
		return ix.Operand, ix.Index
	}
	return target, nil
}

// EndTarget is the feature a connector end's target names: the operand of an
// indexed end (`s.y` of `s.y#(1)`), else the target itself.
func EndTarget(target Node) Node {
	feature, _ := EndSelection(target)
	return feature
}

// FlowEndChainPrefix is the chain before the payload of a flow's end at position (0 its `from`, 1 its `to`) when
// more than one feature precedes it (`a.b` of `flow a.b.x to c.y`): the chain Feature the end references, else nil.
func FlowEndChainPrefix(usage *Usage, position int) *FeatureChainExpr {
	if usage == nil || usage.FlowEnds == nil || position < 0 || position > 1 {
		return nil
	}
	end := usage.FlowEnds.From
	if position == 1 {
		end = usage.FlowEnds.To
	}
	payload, ok := EndTarget(end).(*FeatureChainExpr)
	if !ok {
		return nil
	}
	prefix, _ := payload.Operand.(*FeatureChainExpr)
	return prefix
}

// SplitRedefinitions partitions rels into the redefinitions and the rest,
// which resolve in different scopes when owned by a connector end.
func SplitRedefinitions(rels []*Relationship) (redefines, others []*Relationship) {
	for _, rel := range rels {
		if rel != nil && rel.Kind == RelRedefines {
			redefines = append(redefines, rel)
			continue
		}
		others = append(others, rel)
	}
	return redefines, others
}

// DeclaredName returns the name the end declares for itself, and whether it
// declares one at all. A connector end names an end feature of the connector
// only when it also reference-subsets the feature that end attaches to
// (`connect bead references t.bead`, `connect supplierPort ::> a.p`); without
// that clause the end names an existing feature instead (`connect a to b`).
func (c *ConnectorEnd) DeclaredName() (Identification, bool) {
	if c == nil || c.ReferencedTarget() == nil {
		return Identification{}, false
	}
	qname := AsQualifiedName(c.Target)
	if qname == nil || len(qname.Parts) != 1 {
		return Identification{}, false
	}
	part := qname.Parts[0]
	return Identification{Name: part.Text, NameSpan: part.Span}, true
}
