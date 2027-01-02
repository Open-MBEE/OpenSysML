package program

// The kinds below name what a declaration is without its syntax tree. Each mirrors the
// syntax tree's enumeration by number; lowering converts, and its tests hold the two in step.

// DefinitionKind is the kind of a definition, by its keyword.
type DefinitionKind uint8

const (
	DefPart DefinitionKind = iota
	DefAttribute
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
	DefConnection
	DefFlow
	DefPort
	DefInterface
	DefAllocation
	DefBinding
	DefAction
	DefState
	DefCalc
	DefConstraint
	DefRequirement
	DefCase
	DefAnalysisCase
	DefVerificationCase
	DefUseCase
	DefBehavior
	DefAssoc
	DefStruct
	DefClass
	DefPredicate
	DefBool
)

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

// String is the notation of the kind.
func (k DefinitionKind) String() string {
	if int(k) >= len(definitionKindNames) {
		return "unknown"
	}
	return definitionKindNames[k]
}

// UsageKind is the kind of a usage, by its keyword or the membership that owns it.
type UsageKind uint8

const (
	UsagePart UsageKind = iota
	UsageAttribute
	UsageItem
	UsageOccurrence
	UsageIndividual
	UsageMetadata
	UsageEnumeration
	UsageView
	UsageViewpoint
	UsageRendering
	UsageViewRendering
	UsageConcern
	UsageFramedConcern
	UsageConnection
	UsageConnector
	UsageSuccession
	UsageFlow
	UsagePort
	UsageInterface
	UsageInteraction
	UsageAllocation
	UsageBinding
	UsageAction
	UsageState
	UsageTransition
	UsageStep
	UsageCalc
	UsageExpr
	UsageConstraint
	UsageRequirement
	UsageSatisfy
	UsageSubject
	UsageActor
	UsageStakeholder
	UsageObjective
	UsageCase
	UsageAnalysisCase
	UsageVerificationCase
	UsageUseCase
	UsageBehavior
	UsageAssoc
	UsageStruct
	UsageClass
	UsagePredicate
	UsageBool
)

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

// String is the notation of the kind.
func (k UsageKind) String() string {
	if int(k) >= len(usageKindNames) {
		return "unknown"
	}
	return usageKindNames[k]
}

// IsAction reports whether a definition of the kind is an action definition: an action or a use case.
func (k DefinitionKind) IsAction() bool {
	return k == DefAction || k == DefUseCase
}

// IsAction reports whether a usage of the kind is an action usage: an action or a use case.
func (k UsageKind) IsAction() bool {
	return k == UsageAction || k == UsageUseCase
}

// RelationshipKind is the kind of a specialization, typing or reference stated at a declaration's head.
type RelationshipKind uint8

const (
	RelTyping RelationshipKind = iota
	RelSpecializes
	RelSubsets
	RelRedefines
	RelReferences
	RelCrosses
	RelDisjoint
	RelIntersects
	RelInverseOf
	RelUnions
	RelChains
	RelIncludes
	RelVia
	RelAnnotates
	RelSubject
	RelFeaturedBy
	RelDifferences
)

var relationshipKindNames = [...]string{
	RelTyping:      "typing",
	RelSpecializes: "specializes",
	RelSubsets:     "subsets",
	RelRedefines:   "redefines",
	RelReferences:  "references",
	RelCrosses:     "crosses",
	RelDisjoint:    "disjoint",
	RelIntersects:  "intersects",
	RelInverseOf:   "inverse",
	RelUnions:      "unions",
	RelChains:      "chains",
	RelIncludes:    "includes",
	RelVia:         "via",
	RelAnnotates:   "about",
	RelSubject:     "by",
	RelFeaturedBy:  "featured by",
	RelDifferences: "differences",
}

// String is the word the kind is written with.
func (k RelationshipKind) String() string {
	if int(k) >= len(relationshipKindNames) {
		return "unknown"
	}
	return relationshipKindNames[k]
}

// ReferenceSubsets reports whether the kind is a reference subsetting: `::>` or a use case inclusion.
func (k RelationshipKind) ReferenceSubsets() bool {
	return k == RelReferences || k == RelIncludes
}

// Direction is the direction a feature is declared with.
type Direction uint8

const (
	DirNone Direction = iota
	DirIn
	DirOut
	DirInOut
)

var directionNames = [...]string{DirNone: "none", DirIn: "in", DirOut: "out", DirInOut: "inout"}

// String is the direction's keyword, "none" for a feature declared with no direction.
func (d Direction) String() string {
	if int(d) >= len(directionNames) {
		return "none"
	}
	return directionNames[d]
}

// PortionKind is the portion of a lifetime an occurrence is declared as.
type PortionKind uint8

const (
	PortionNone PortionKind = iota
	PortionSnapshot
	PortionTimeslice
)

// PseudostateKind is the kind of a pseudostate of a state machine.
type PseudostateKind uint8

const (
	// PseudostateChoice branches on its outgoing guards.
	PseudostateChoice PseudostateKind = iota
	// PseudostateJunction merges incoming transitions.
	PseudostateJunction
	// PseudostateFork splits into the regions of a parallel state.
	PseudostateFork
	// PseudostateJoin waits for the regions of a parallel state.
	PseudostateJoin
	// PseudostateShallowHistory re-enters the substate that was active when its composite state was last exited.
	PseudostateShallowHistory
	// PseudostateDeepHistory re-enters the innermost substate that was active when its composite state was last exited.
	PseudostateDeepHistory
)

var pseudostateKindNames = [...]string{
	PseudostateChoice: "choice", PseudostateJunction: "junction", PseudostateFork: "fork",
	PseudostateJoin: "join", PseudostateShallowHistory: "shallow history", PseudostateDeepHistory: "deep history",
}

// String is the kind as an error names it.
func (k PseudostateKind) String() string {
	if int(k) >= len(pseudostateKindNames) {
		return "unknown"
	}
	return pseudostateKindNames[k]
}
