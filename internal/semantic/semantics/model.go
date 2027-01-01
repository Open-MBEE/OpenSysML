// Package semantics provides the derived semantic model that validation
// depth-C constraint checks rely on: a specialization/typing graph (with cycle
// detection), and — in later increments — inherited-member resolution,
// multiplicity extraction, and a bounded model-level expression evaluator.
//
// All results are memoized in side tables keyed by *symbols.Symbol, consistent
// with the project rule that semantic information lives outside the immutable
// AST. A Model is built per resolution session over an existing symbol index
// and name resolver.
package semantics

import (
	"iter"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Model is the derived semantic model over a symbol index. It memoizes the
// specialization graph computed from resolved def/usage relationships.
type Model struct {
	// kermlDocs memoizes declaresKerML per document of no recorded kind.
	kermlDocs map[string]bool
	resolver  *resolve.Resolver

	// flagsRead is the feature-flag derivation a ReflectiveFeatureBooleans call in progress shares.
	flagsRead *featureFlagsRead

	directSupers map[*symbols.Symbol][]*symbols.Symbol
	allSupers    map[*symbols.Symbol][]*symbols.Symbol
	// provisionalSupers holds the symbols whose last DirectSupertypes answer was
	// incomplete, so neither it nor a closure over it may be memoized.
	provisionalSupers map[*symbols.Symbol]bool
	// computingSupers holds the resolver depth of each DirectSupertypes call on
	// the stack, so the re-entrancy guard answers nil for its symbol.
	computingSupers map[*symbols.Symbol]int
	// valuing holds the features whose typing value is being judged, so a value
	// that leads back to its own feature is not followed again.
	valuing       map[*symbols.Symbol]bool
	referenced    map[*symbols.Symbol]*symbols.Symbol
	resolvingRef  map[*symbols.Symbol]bool
	memberSources map[*symbols.Symbol][]*symbols.Symbol
	lookupOrder   map[*symbols.Symbol][]*symbols.Symbol // name-lookup order
	contributed   map[*symbols.Symbol][]*symbols.Symbol // memoized contributors
	metaclassFQNs map[[2]string]string                  // qualified metaclass names by prefix and simple name
	nestedRedefs  map[*symbols.Symbol][]NestedRedefinition
	allRedefined  map[*symbols.Symbol][]*symbols.Symbol // memoized redefinition closure
	// derivedFeaturing memoizes DerivedFeaturingTypes (see featuring.go).
	derivedFeaturing map[*symbols.Symbol][]FeaturingType
	// standaloneFeaturing indexes the standalone `featuring` declarations by the feature each
	// features, nil until read; featuringBuilding is the resolver depth of the build in progress.
	standaloneFeaturing *standaloneFeaturing
	featuringBuilding   int
	primTypes           map[*symbols.Symbol]PrimType
	scalars             map[*symbols.Symbol]PrimType // stdlib scalar symbols, resolved once
	params              map[*symbols.Symbol]behaviorParameters
	computingParams     map[*symbols.Symbol]int // lookup depth of a params entry being computed
	// messageParams holds the parameters of flows and messages; computingMessageParams the lookup depth of an entry being computed.
	messageParams          map[*symbols.Symbol][]*symbols.Symbol
	computingMessageParams map[*symbols.Symbol]int
	invocations            map[invocationKey]*InvocationSelection
	arguments              ArgumentTyper // the checker's argument typing, nil when no checker runs
	sourceText             source.Lookup // notation of the loaded documents, nil when unavailable
	sourceFile             source.Locate // the files the documents were read from, nil for source.FileNamed
	// typingArgs holds the calls whose arguments are being typed, so an argument
	// whose type leads back to its own call is not typed again.
	typingArgs map[*ast.InvocationExpr]bool
	composed   map[composedKey][]*symbols.Symbol
	ends       map[*symbols.Symbol][]connectorEnd
	// chainTargets memoizes the feature each relationship object's chain
	// target denotes.
	chainTargets map[*symbols.Symbol]*symbols.Symbol
	// flowEndChains memoizes the chain Feature each chained flow end references.
	flowEndChains map[flowEndKey]*symbols.Symbol
	// recordedEndChains memoizes the chain Feature each chained end of a recorded connector references.
	recordedEndChains map[flowEndKey]*symbols.Symbol
	// defaultMultiplicities memoizes the Multiplicity stating each usage's
	// implicit [1..1] (DefaultMultiplicityMember).
	defaultMultiplicities map[*symbols.Symbol]*symbols.Symbol
	// successionEnds memoizes the end features each `then` succession implies (SuccessionEndMembers).
	successionEnds map[*symbols.Symbol][]*symbols.Symbol
	// flowEnds memoizes the two FlowEnds each flow implies (FlowEndMembers); flowEndFeatures the
	// ReferenceUsage each of those ends owns (FlowEndFeatureMember).
	flowEnds        map[*symbols.Symbol][]*symbols.Symbol
	flowEndFeatures map[*symbols.Symbol]*symbols.Symbol
	// declaredMultiplicities caches, per usage, the MultiplicityRange its written range
	// declares (DeclaredMultiplicityMember).
	declaredMultiplicities map[*symbols.Symbol]*symbols.Symbol
	// subtracting memoizes whether a type reaches a difference (see cast.go).
	subtracting map[*symbols.Symbol]bool
	// referential memoizes a parameter's referentiality (see shape.go).
	referential map[*symbols.Symbol]bool
	// effectiveComposite memoizes EffectiveIsComposite, read for every feature a redefinition or restriction is checked against.
	effectiveComposite map[*symbols.Symbol]bool
	// implicitBase memoizes each declaration's kind bases once settled (see implicit.go).
	implicitBase map[*symbols.Symbol][]*symbols.Symbol
	// featureBaseTypes memoizes baseFeatureTypes: the types a base feature supplies, read for every usage of its kind.
	featureBaseTypes map[*symbols.Symbol][]*symbols.Symbol
	// impliedSupers holds the direct supertypes a symbol's kind implies; DirectSupertypes writes it as it appends them.
	impliedSupers map[*symbols.Symbol][]*symbols.Symbol
	// impliedSpecializations memoizes ImpliedSpecializations.
	impliedSpecializations map[*symbols.Symbol][]*symbols.Symbol
	// valueGenerals memoizes FeatureValueGeneral: the general a feature value implies, nil for none.
	valueGenerals map[*symbols.Symbol]*symbols.Symbol
	// operandValues memoizes operandValue: the compiled value of a feature a filter classifies.
	operandValues map[*symbols.Symbol]*symbols.FilterPredicate
	// allDeclaredSupers memoizes AllDeclaredSupertypes, which every variation-point query at run time reads.
	allDeclaredSupers map[*symbols.Symbol][]*symbols.Symbol
	// boundSubjects memoizes the declaration a case's subject binds, so a query
	// projecting it over many rows resolves each binding once (see bound_subject.go).
	boundSubjects map[*symbols.Symbol]boundSubjectResult
	// computingBoundSubjects guards a binding whose resolution reaches its own case.
	computingBoundSubjects map[*symbols.Symbol]bool
	// implicitSubsettings memoizes the owner feature each nested usage implicitly
	// subsets (see nested.go).
	implicitSubsettings map[*symbols.Symbol][]*symbols.Symbol
	// usageBase, kermlBase and thingsBase memoize the base feature a declaration's
	// kind implies, kermlStepBase the one a KerML step has beside its type's;
	// chainReachesBase whether a declared chain already reaches it.
	usageBase        map[*symbols.Symbol]*symbols.Symbol
	kermlBase        map[*symbols.Symbol]*symbols.Symbol
	kermlStepBase    map[*symbols.Symbol]*symbols.Symbol
	thingsBase       map[*symbols.Symbol]*symbols.Symbol
	multiplicityBase map[*symbols.Symbol]*symbols.Symbol
	chainReachesBase map[*symbols.Symbol]bool
	// computingUsageBase breaks implicitUsageBaseFeature ->
	// declaredGeneralizationReaches -> relationshipTarget/resolver lookup ->
	// collectContributors -> implicitUsageBaseFeature recursion.
	computingUsageBase map[*symbols.Symbol]bool

	superEdgeCache map[*symbols.Symbol][]superEdge      // generalization edges with conjugation
	conjSupers     map[*symbols.Symbol][]conjugatedType // supertypes with conjugation parity
	portFeatures   map[*symbols.Symbol][]PortFeature    // PortFeatures by port type

	unitTerms    map[*symbols.Symbol]UnitTerm // measurement units reduced to base units
	reducingUnit map[*symbols.Symbol]bool     // units being reduced, to detect a cycle

	dimensions    map[*symbols.Symbol]dimensionResult // units to the dimension they measure in
	dimensioning  map[*symbols.Symbol]bool            // units whose dimension is being derived, to detect a cycle
	referencing   map[*symbols.Symbol]bool            // logarithmic scales whose referenceQuantity is being measured, to detect a cycle
	libSymbols    map[string]*symbols.Symbol          // library elements resolved by qualified name
	baseUnits     map[*symbols.Symbol]*symbols.Symbol // base quantities to SI::si's base units, nil until read
	coherentUnits map[string][]coherentUnit           // declared coherent units by reduced factors, nil until indexed
	docRanks      map[string]int                      // documents ranked in index order, nil until read

	// Element-filter evaluation: conditions compiled once per expression, their
	// verdicts memoized per candidate, and the metadata annotating each candidate
	// collected once. A filter is evaluated on every import enumeration, so none
	// of this may be recomputed per candidate (KerML 8.2.4; see filter.go).
	filterPreds    map[ast.Node]*symbols.FilterPredicate
	filterVerdicts map[filterKey]filterVerdict
	filterTypes    map[string]*symbols.Symbol
	typeElements   map[string]*symbols.Symbol
	libraryTypes   map[string]*symbols.Symbol
	annotations    map[*symbols.Symbol][]annotation
	// metadataDefaults memoizes the values each metadata type declares for its features.
	metadataDefaults map[*symbols.Symbol]map[string][]symbols.FilterValue
	aboutAnnots      map[*symbols.Symbol][]annotation
	// aboutByDecl keys the same annotations by the declaration of the element
	// annotated, reaching them from a re-indexed twin of that symbol.
	aboutByDecl map[ast.Node][]annotation
	// aboutOrder lists aboutAnnots' targets in first-annotation order.
	aboutOrder []*symbols.Symbol
	// aboutUsages keys the `about` metadata usages themselves by what they annotate.
	aboutUsages aboutUsages
	// aboutBuilding is set while buildAbout runs, when the index is partial.
	aboutBuilding bool
	// aboutShared is the about index shared with other models, nil when m builds its own.
	aboutShared *AboutIndex
	// docGathers holds what the workspace-wide indexes are built from, per
	// document (gather.go); nil until first needed.
	docGathers map[string]*docGather
	// layoutSites memoizes the DiagramLayout annotations of each element, and
	// declSymbols the symbol each declaration under a scope registers (layout.go).
	layoutSites map[*symbols.Symbol][]*LayoutSite
	declSymbols map[*symbols.Scope]map[ast.Node]*symbols.Symbol

	// Redefinition masking (see masking.go): the features each declaration
	// redefines, and the elements each type does not inherit because of them.
	redefined map[*symbols.Symbol][]*symbols.Symbol
	// computingRedefined holds the resolver depth of each RedefinedFeatures call on
	// the stack, so a re-entrant query is cut short rather than memoized empty.
	computingRedefined map[*symbols.Symbol]int
	// computingDerivedFeaturing holds the resolver depth of each DerivedFeaturingTypes call on the stack.
	computingDerivedFeaturing map[*symbols.Symbol]int
	// redefLoss memoizes what each type does not inherit, redefOwn what its own
	// features redefine (inheritance_loss.go).
	redefLoss map[*symbols.Symbol]*inheritanceLoss
	redefOwn  map[*symbols.Symbol]*ownRedefinitions
	// walkingLoss holds the resolver depth of the walk deriving each loss in progress.
	walkingLoss  map[*symbols.Symbol]int
	redefClosure map[*symbols.Symbol]map[*symbols.Symbol]bool
	// restatesFrameRoot and restatesReferenceRoot memoize restatesRoot per symbol (shape.go).
	restatesFrameRoot          map[*symbols.Symbol]bool
	restatesReferenceRoot      map[*symbols.Symbol]bool
	computingRedefClosure      map[*symbols.Symbol]bool
	computingRedefinedFeatures int
	// unique memoizes each feature's effective uniqueness (see uniqueness.go).
	unique map[*symbols.Symbol]bool
	// readOnly memoizes FeatureReadOnly (see read_only.go).
	readOnly map[*symbols.Symbol]ReadOnly
	// paramRanges memoizes EffectiveParameterRange (see multiplicity.go).
	paramRanges map[*symbols.Symbol]Range
	// ctorSlots memoizes each type's constructible features (see shape.go).
	ctorSlots map[*symbols.Symbol]constructorSlots
	// members and shapes memoize MembersOf and ShapeFeatures once the member
	// sources they read are complete (see members.go).
	members map[memberKey][]*symbols.Symbol
	shapes  map[*symbols.Symbol][]ShapeFeature
	// bodyApplications is the operation each body expression is passed to, indexed per
	// document root on first query (see bodyparam.go).
	bodyApplications map[*ast.BodyExpr]bodyApplication
	// bodySymbols is the body Expression reflected for each `{ … }`, so a
	// parameter or member the body declares finds its owner.
	bodySymbols map[*ast.BodyExpr]*symbols.Symbol
	bodyIndexed map[*symbols.Scope]bool
	// constraintResults is the result expression element reflected for the
	// closing bare condition of each constraint body (see constraint_result.go).
	constraintResults map[*symbols.Symbol]*symbols.Symbol
	// bySpecification leaves out the types OpenSysML infers inside collection operations
	// and the specification does not give; see TypeBySpecification.
	bySpecification bool
	// inferredAnswers counts the answers by such a type; see InferredAnswers.
	inferredAnswers int
	// assumedSupers holds the supertypes a reducer's first parameter is judged under
	// while its reducer's result is typed (see bodyparam.go).
	assumedSupers map[*symbols.Symbol]assumedSupertypes
	// implicitRels memoizes each element's reflected relationship objects
	// (see reflective_relationships.go).
	implicitRels map[*symbols.Symbol][]*symbols.Symbol
	// memberships, ownedAnnotations, annotatingRels and ownedImports memoize
	// the Membership, Annotation and Import objects each element implies
	// (see reflective_memberships.go, reflective_annotations.go).
	memberships             map[*symbols.Symbol][]*symbols.Symbol
	synthesized             map[*symbols.Symbol][]*symbols.Symbol
	valueExpressions        map[*symbols.Symbol]*symbols.Symbol
	multiplicityBounds      map[*symbols.Symbol][]*symbols.Symbol
	statementSymbols        map[*symbols.Symbol][]*symbols.Symbol
	filterPackages          map[*symbols.Symbol]*symbols.Symbol
	filterPackageImports    map[*symbols.Symbol]*symbols.Symbol
	filterPackageMembers    map[*symbols.Symbol]filterPackageParts
	statementOwners         map[*symbols.Symbol]*symbols.Symbol
	statementScopes         map[*symbols.Scope]*symbols.Symbol
	statementOperandSymbols map[*symbols.Symbol][]*symbols.Symbol
	expressionParts         map[*symbols.Symbol]*expressionParts
	transitionParts         map[*symbols.Symbol]*transitionParts
	sendParts               map[*symbols.Symbol]*sendParts
	controlParts            map[*symbols.Symbol]*controlParts
	// impliedBindings, bindingOfConnector and impliedChains hold the elements implied binding connectors need.
	impliedBindings    map[*symbols.Symbol][]*impliedBinding
	bindingOfConnector map[*symbols.Symbol]*impliedBinding
	impliedChains      map[*symbols.Symbol]*impliedChain
	impliedFeatures    map[*symbols.Symbol]*impliedFeatures
	// includesImplied has reflection include the implied relationships as elements (IncludeImpliedRelationships).
	includesImplied bool
	// impliedRels memoizes ImpliedRelationships, snapshotsFeatures the snapshots feature held per variable feature.
	impliedRels map[*symbols.Symbol][]*symbols.Symbol
	// successionPaths memoizes qualifiedSuccessionPath.
	successionPaths   map[successionPathKey][]*symbols.Symbol
	snapshotsFeatures map[*symbols.Symbol]*symbols.Symbol
	// impliedMemberships memoizes ImpliedMemberships.
	impliedMemberships map[*symbols.Symbol][]*symbols.Symbol
	ownedAnnotations   map[*symbols.Symbol][]*symbols.Symbol
	annotatingRels     map[*symbols.Symbol][]*symbols.Symbol
	ownedImports       map[*symbols.Symbol][]*symbols.Symbol
	// rootNamespaces memoizes each document's reflected RootNamespace (see reflective_root.go).
	rootNamespaces map[string]*symbols.Symbol
}

// A reader of the index alone asks name lookup for a name the index left to it, with
// a model to judge the filters that decide it.
func init() {
	symbols.RegisterNameLookup(func(idx *symbols.Index) symbols.NameLookup {
		resolver := resolve.New(idx)
		NewModel(resolver)
		return resolver.LeftToLookup
	})
}

// NewModel creates a semantic model backed by the given name resolver. The
// resolver must already be associated with the index whose symbols will be
// queried. The model attaches itself to the resolver so name resolution sees
// inherited members, which a redefinition target may only be reachable through.
func NewModel(resolver *resolve.Resolver) *Model {
	m := &Model{
		kermlDocs:    make(map[string]bool),
		resolver:     resolver,
		directSupers: make(map[*symbols.Symbol][]*symbols.Symbol),
		allSupers:    make(map[*symbols.Symbol][]*symbols.Symbol),

		provisionalSupers:      make(map[*symbols.Symbol]bool),
		computingSupers:        make(map[*symbols.Symbol]int),
		valuing:                make(map[*symbols.Symbol]bool),
		referenced:             make(map[*symbols.Symbol]*symbols.Symbol),
		resolvingRef:           make(map[*symbols.Symbol]bool),
		memberSources:          make(map[*symbols.Symbol][]*symbols.Symbol),
		lookupOrder:            make(map[*symbols.Symbol][]*symbols.Symbol),
		contributed:            make(map[*symbols.Symbol][]*symbols.Symbol),
		metaclassFQNs:          make(map[[2]string]string),
		nestedRedefs:           make(map[*symbols.Symbol][]NestedRedefinition),
		allRedefined:           make(map[*symbols.Symbol][]*symbols.Symbol),
		derivedFeaturing:       make(map[*symbols.Symbol][]FeaturingType),
		primTypes:              make(map[*symbols.Symbol]PrimType),
		params:                 make(map[*symbols.Symbol]behaviorParameters),
		computingParams:        make(map[*symbols.Symbol]int),
		messageParams:          make(map[*symbols.Symbol][]*symbols.Symbol),
		computingMessageParams: make(map[*symbols.Symbol]int),
		invocations:            make(map[invocationKey]*InvocationSelection),
		typingArgs:             make(map[*ast.InvocationExpr]bool),
		composed:               make(map[composedKey][]*symbols.Symbol),
		ends:                   make(map[*symbols.Symbol][]connectorEnd),
		chainTargets:           make(map[*symbols.Symbol]*symbols.Symbol),
		flowEndChains:          make(map[flowEndKey]*symbols.Symbol),
		recordedEndChains:      make(map[flowEndKey]*symbols.Symbol),
		defaultMultiplicities:  make(map[*symbols.Symbol]*symbols.Symbol),
		successionEnds:         make(map[*symbols.Symbol][]*symbols.Symbol),
		flowEnds:               make(map[*symbols.Symbol][]*symbols.Symbol),
		flowEndFeatures:        make(map[*symbols.Symbol]*symbols.Symbol),
		declaredMultiplicities: make(map[*symbols.Symbol]*symbols.Symbol),
		multiplicityBase:       make(map[*symbols.Symbol]*symbols.Symbol),
		subtracting:            make(map[*symbols.Symbol]bool),
		referential:            make(map[*symbols.Symbol]bool),
		effectiveComposite:     make(map[*symbols.Symbol]bool),
		implicitBase:           make(map[*symbols.Symbol][]*symbols.Symbol),
		featureBaseTypes:       make(map[*symbols.Symbol][]*symbols.Symbol),
		impliedSupers:          make(map[*symbols.Symbol][]*symbols.Symbol),
		impliedSpecializations: make(map[*symbols.Symbol][]*symbols.Symbol),
		valueGenerals:          make(map[*symbols.Symbol]*symbols.Symbol),
		operandValues:          make(map[*symbols.Symbol]*symbols.FilterPredicate),
		allDeclaredSupers:      make(map[*symbols.Symbol][]*symbols.Symbol),
		boundSubjects:          make(map[*symbols.Symbol]boundSubjectResult),
		computingBoundSubjects: make(map[*symbols.Symbol]bool),
		implicitSubsettings:    make(map[*symbols.Symbol][]*symbols.Symbol),
		usageBase:              make(map[*symbols.Symbol]*symbols.Symbol),
		kermlBase:              make(map[*symbols.Symbol]*symbols.Symbol),
		kermlStepBase:          make(map[*symbols.Symbol]*symbols.Symbol),
		thingsBase:             make(map[*symbols.Symbol]*symbols.Symbol),
		chainReachesBase:       make(map[*symbols.Symbol]bool),
		computingUsageBase:     make(map[*symbols.Symbol]bool),

		superEdgeCache: make(map[*symbols.Symbol][]superEdge),
		conjSupers:     make(map[*symbols.Symbol][]conjugatedType),
		portFeatures:   make(map[*symbols.Symbol][]PortFeature),
		unitTerms:      make(map[*symbols.Symbol]UnitTerm),
		reducingUnit:   make(map[*symbols.Symbol]bool),

		dimensions:   make(map[*symbols.Symbol]dimensionResult),
		dimensioning: make(map[*symbols.Symbol]bool),
		referencing:  make(map[*symbols.Symbol]bool),
		libSymbols:   make(map[string]*symbols.Symbol),

		filterPreds:      make(map[ast.Node]*symbols.FilterPredicate),
		filterVerdicts:   make(map[filterKey]filterVerdict),
		filterTypes:      make(map[string]*symbols.Symbol),
		typeElements:     make(map[string]*symbols.Symbol),
		libraryTypes:     make(map[string]*symbols.Symbol),
		annotations:      make(map[*symbols.Symbol][]annotation),
		metadataDefaults: make(map[*symbols.Symbol]map[string][]symbols.FilterValue),
		layoutSites:      make(map[*symbols.Symbol][]*LayoutSite),
		declSymbols:      make(map[*symbols.Scope]map[ast.Node]*symbols.Symbol),

		redefined:                 make(map[*symbols.Symbol][]*symbols.Symbol),
		computingRedefined:        make(map[*symbols.Symbol]int),
		computingDerivedFeaturing: make(map[*symbols.Symbol]int),
		redefLoss:                 make(map[*symbols.Symbol]*inheritanceLoss),
		redefOwn:                  make(map[*symbols.Symbol]*ownRedefinitions),
		walkingLoss:               make(map[*symbols.Symbol]int),
		redefClosure:              make(map[*symbols.Symbol]map[*symbols.Symbol]bool),
		restatesFrameRoot:         make(map[*symbols.Symbol]bool),
		restatesReferenceRoot:     make(map[*symbols.Symbol]bool),
		computingRedefClosure:     make(map[*symbols.Symbol]bool),
		unique:                    make(map[*symbols.Symbol]bool),
		readOnly:                  make(map[*symbols.Symbol]ReadOnly),
		paramRanges:               make(map[*symbols.Symbol]Range),
		ctorSlots:                 make(map[*symbols.Symbol]constructorSlots),
		members:                   make(map[memberKey][]*symbols.Symbol),
		shapes:                    make(map[*symbols.Symbol][]ShapeFeature),
		bodyApplications:          make(map[*ast.BodyExpr]bodyApplication),
		bodyIndexed:               make(map[*symbols.Scope]bool),
		assumedSupers:             make(map[*symbols.Symbol]assumedSupertypes),
		implicitRels:              make(map[*symbols.Symbol][]*symbols.Symbol),
		memberships:               make(map[*symbols.Symbol][]*symbols.Symbol),
		synthesized:               make(map[*symbols.Symbol][]*symbols.Symbol),
		ownedAnnotations:          make(map[*symbols.Symbol][]*symbols.Symbol),
		annotatingRels:            make(map[*symbols.Symbol][]*symbols.Symbol),
		ownedImports:              make(map[*symbols.Symbol][]*symbols.Symbol),
		rootNamespaces:            make(map[string]*symbols.Symbol),
	}
	if resolver != nil {
		resolver.SetModel(m)
	}
	return m
}

// GeneralizationKind reports whether a relationship kind forms a conformance
// ("is-a" / "conforms-to") edge for the specialization graph: specialization on
// definitions, and subsetting/redefinition/typing on usages.
//
// Reference subsetting (`references`) is excluded even though KerML 8.3.3.3.9
// makes it a kind of Subsetting: it contributes members through MemberSources
// instead, so that a referencing feature does not silently acquire the
// referenced feature's type for conformance and implicit-typing purposes.
// crosses is a feature-value edge, not generalization, and is excluded too.
func GeneralizationKind(k ast.RelationshipKind) bool {
	switch k {
	case ast.RelSpecializes, ast.RelSubsets, ast.RelRedefines, ast.RelTyping:
		return true
	default:
		return false
	}
}

// UsageGeneralization is GeneralizationKind for a relationship a usage of the given kind owns:
// the ReferenceSubsetting of a satisfy or verify is the edge to the requirement it names.
func UsageGeneralization(kind ast.UsageKind, k ast.RelationshipKind) bool {
	return GeneralizationKind(k) || (k == ast.RelReferences && kind.ReferenceSubsettingSpecializes())
}

// Generalizes reports whether a relationship of kind k that sym owns is a conformance edge.
func Generalizes(sym *symbols.Symbol, k ast.RelationshipKind) bool {
	if kind, ok := sym.UsageKind(); ok {
		return UsageGeneralization(kind, k)
	}
	return GeneralizationKind(k)
}

// RelationshipsOf returns the declared relationships of a symbol's def/usage
// declaration, or nil for symbols that are not def/usage.
func RelationshipsOf(sym *symbols.Symbol) []*ast.Relationship {
	if sym == nil {
		return nil
	}
	if sym.Expr != nil && sym.Expr.Role == symbols.ExpressionTriggerAction {
		// A trigger's accept shares its payload's node, whose head states the payload (SysML.xtext TriggerAction).
		return nil
	}
	decl := sym.Decl
	if oc, ok := ast.OwnedConstraintOf(decl); ok {
		return oc.Relationships
	}
	switch d := decl.(type) {
	case *ast.Definition:
		return d.Relationships
	case *ast.Usage:
		return d.Relationships
	case *ast.ConnectorEnd:
		return d.Relationships
	case *ast.TransitionMember:
		return d.Relationships
	case *ast.CrossFeatureMember:
		return d.Relationships
	case *ast.BodyExpr:
		// A body parameter is not a node of its own, so its symbol declares the
		// body and names the parameter its typing is written on.
		return bodyParamRelationships(d, sym.Name)
	case *ast.SubjectMember:
		return subjectRelationships(d)
	case *ast.WhileLoopActionNode:
		// A `for` variable shares its loop's node, which states the variable's head.
		if IsLoopVariable(sym) {
			return d.VariableRelationships
		}
		return nil
	case *ast.AssumeMember:
		return d.Relationships
	case *ast.RequireMember:
		return d.Relationships
	case *ast.PrefixMetadata:
		return metadataRelationships(d)
	default:
		return nil
	}
}

// metadataRelationships returns a metadata usage's relationships: the typing its
// `@M` or `#M` states (SysML.xtext MetadataUsage), the one written relationship it has.
func metadataRelationships(n *ast.PrefixMetadata) []*ast.Relationship {
	if n.Type == nil {
		return nil
	}
	return []*ast.Relationship{{Kind: ast.RelTyping, Target: n.Type}}
}

// subjectRelationships returns a subject parameter's relationships, the typing
// it writes as `subject s : T` first.
func subjectRelationships(subj *ast.SubjectMember) []*ast.Relationship {
	if subj.TypeRef == nil {
		return subj.Relationships
	}
	out := make([]*ast.Relationship, 0, len(subj.Relationships)+1)
	out = append(out, &ast.Relationship{Kind: ast.RelTyping, Target: subj.TypeRef})
	return append(out, subj.Relationships...)
}

// bodyParamRelationships returns the relationships of the body parameter named
// name, its typing included.
func bodyParamRelationships(body *ast.BodyExpr, name string) []*ast.Relationship {
	for i := range body.Params {
		p := &body.Params[i]
		if p.Name != name {
			continue
		}
		if p.Type == nil {
			return p.Relationships
		}
		out := make([]*ast.Relationship, 0, len(p.Relationships)+1)
		out = append(out, &ast.Relationship{Kind: ast.RelTyping, Target: p.Type})
		return append(out, p.Relationships...)
	}
	return nil
}

// DirectSupertypes returns the immediate supertype symbols of sym: the resolved
// targets of its generalization relationships. Unresolved or non-def/usage
// targets are skipped. The result is memoized and deterministic (declaration
// order, duplicates removed).
func (m *Model) DirectSupertypes(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	if sym.Inclusion != nil {
		return m.inclusionSupertypes(sym)
	}
	defer m.own(sym).LeaveDoc()
	// An assumption answers every query under it, which it cuts short so nothing is memoized.
	if assumed, ok := m.assumedSupers[sym]; ok {
		m.resolver.CutShort(assumed.depth)
		return assumed.types
	}
	if cached, ok := m.directSupers[sym]; ok {
		// The seed answers a re-entrant query with nothing, cutting that query short.
		if depth := m.computingSupers[sym]; depth != 0 {
			m.resolver.CutShort(depth)
		}
		return cached
	}
	// Guard against re-entrancy on cyclic graphs: seed with an empty slice.
	journal(m, m.directSupers, sym, sym.Decl)
	m.directSupers[sym] = nil
	m.computingSupers[sym] = m.resolver.Enter()
	defer delete(m.computingSupers, sym)
	// A ConjugatedPortDefinition's only generalization is the port definition
	// that implies it, whose features it inherits reversed (SysML v2 8.3.12.3).
	if original := OriginalPortDefinitionOf(sym); original != nil {
		out := []*symbols.Symbol{original}
		m.directSupers[sym] = out
		m.resolver.Leave()
		return out
	}
	if sym.Facts != nil && (sym.Facts.Supers != nil || sym.Facts.Recorded) {
		out := m.recordedSupertypes(sym)
		m.directSupers[sym] = out
		m.resolver.Leave()
		return out
	}

	var out []*symbols.Symbol
	seen := make(map[*symbols.Symbol]bool)
	for _, rel := range RelationshipsOf(sym) {
		if rel == nil || rel.Target == nil || !Generalizes(sym, rel.Kind) {
			continue
		}
		target := m.GeneralizationTargetOf(sym, rel)
		if target == nil {
			continue
		}
		if seen[target] {
			continue
		}
		seen[target] = true
		out = append(out, target)
	}
	// A `#M` / `@M {…}` annotation is the MetadataUsage its metadata type M types.
	if types, isAnnotation := m.prefixMetadataTypes(sym); isAnnotation {
		for _, typ := range types {
			if typ != nil && typ != sym && !seen[typ] {
				seen[typ] = true
				out = append(out, typ)
			}
		}
	}
	// A multiplicity member's `subsets` is a Subsetting written on the declaration (KerML 8.3.3.3.1).
	if target := m.SubsettedMultiplicity(sym); target != nil && target != sym && !seen[target] {
		seen[target] = true
		out = append(out, target)
	}

	// A feature with a feature value and no declared specialization or direction
	// specializes the value's result (KerML 8.3.3.3.4 checkFeatureValuationSpecialization).
	if general := m.FeatureValueGeneral(sym); general != nil && !seen[general] {
		seen[general] = true
		out = append(out, general)
	}

	if variation := m.VariationPointOwning(sym); variation != nil && variation != sym && !seen[variation] {
		seen[variation] = true
		out = append(out, variation)
	}

	// Semantic metadata annotating this element — a `#keyword` prefix — adds the
	// implicit specialization of its baseType (SysML v2 §7.27.3, §7.27.4).
	fromMetadata := false
	for _, base := range m.semanticMetadataBases(sym) {
		if base == nil || base == sym || seen[base] {
			continue
		}
		fromMetadata = true
		seen[base] = true
		out = append(out, base)
	}

	// A parameter of a behavior or step implicitly redefines the corresponding
	// parameter of each behavior or step its owner specializes, and so takes
	// that parameter's type when it declares none (see redefinition.go).
	for _, redefined := range append(m.ImplicitParameterRedefinitions(sym), m.messageEventRedefinitions(sym)...) {
		if seen[redefined] {
			continue
		}
		seen[redefined] = true
		out = append(out, redefined)
	}

	// A constructor's named argument feature redefines the instantiated type's feature it names (KerML 8.3.4.8.3).
	if formal, named := m.constructorArgumentFormal(sym); named && formal != nil && !seen[formal] {
		seen[formal] = true
		out = append(out, formal)
	}

	// An untyped parameter of a body a collection function applies is bound to each
	// element of the collection, so it takes the elements' types (see bodyparam.go).
	for _, typ := range m.inferredBodyParameterTypes(sym) {
		if typ == nil || typ == sym || seen[typ] {
			continue
		}
		seen[typ] = true
		out = append(out, typ)
	}

	// An end of a connector implicitly redefines the end at its own position of
	// each connector its owner specializes, and so takes that end's type when it
	// declares none (see connector.go).
	ends := m.implicitEndRedefinitions(sym)
	for _, redefined := range ends {
		if seen[redefined] {
			continue
		}
		seen[redefined] = true
		out = append(out, redefined)
	}
	if p := m.implicitEndParticipant(sym, len(ends) > 0 || declaresRedefinition(sym)); p != nil && p != sym && !seen[p] {
		seen[p] = true
		out = append(out, p)
	}

	// The ReferenceUsage a flow's end owns redefines the feature the end names last, and so
	// takes that feature's type (see flow_ends.go).
	if redefined := m.flowEndFeatureRedefinition(sym); redefined != nil && redefined != sym && !seen[redefined] {
		seen[redefined] = true
		out = append(out, redefined)
	}

	// The cross feature an end owns is implicitly typed by the end's types and
	// subsets the cross feature of each end the end redefines (see crossing.go).
	for _, general := range m.implicitCrossFeatureGenerals(sym) {
		if general == sym || seen[general] {
			continue
		}
		seen[general] = true
		out = append(out, general)
	}

	// The subject, objective, actor or stakeholder of a case, requirement or their usages
	// implicitly redefines the same role of each general, so it takes that role's type
	// when it declares none (see roles.go).
	for _, redefined := range m.ImplicitRoleRedefinitions(sym) {
		if redefined == nil || redefined == sym || seen[redefined] {
			continue
		}
		seen[redefined] = true
		out = append(out, redefined)
	}

	// A parameter a control action's notation implies redefines the parameter of its role in
	// each general of the action (see reflective_control_parameters.go).
	for _, redefined := range m.controlParameterRedefinitions(sym) {
		if redefined != sym && !seen[redefined] {
			seen[redefined] = true
			out = append(out, redefined)
		}
	}

	// A declaration in a metadata body redefines the metadata type's feature of
	// its name (KerML 7.4.7), whose members its own body then redefines in turn.
	for _, redefined := range m.implicitMetadataBodyRedefinitions(sym) {
		if redefined == nil || redefined == sym || seen[redefined] {
			continue
		}
		seen[redefined] = true
		out = append(out, redefined)
	}

	// A type argument's parameter is typed by the type written. An expression is typed by its function,
	// its parameters redefine that function's, and its result specializes what it evaluates to.
	for _, general := range slices.Concat([]*symbols.Symbol{m.typeArgumentType(sym)}, m.expressionElementGenerals(sym),
		m.namedArgumentRedefinitions(sym), m.expressionParameterRedefinitions(sym)) {
		if general == nil || general == sym || seen[general] {
			continue
		}
		seen[general] = true
		out = append(out, general)
	}

	// What the declaration's kind implies comes last: the one derivation that resolution,
	// inheritance and ImpliedSpecializations read (KerML §8.4.2).
	implied := m.deriveImpliedGenerals(sym, out, fromMetadata)
	out = append(out, implied...)
	journal(m, m.impliedSupers, sym, sym.Decl)
	m.impliedSupers[sym] = implied

	// An answer derived while a guard cut a query short saw fewer members than
	// the finished model has, so it and the implied generals derived with it are
	// recomputed on the next query, not memoized.
	if !m.resolver.Leave() {
		delete(m.directSupers, sym)
		delete(m.impliedSupers, sym)
		journal(m, m.provisionalSupers, sym, sym.Decl)
		m.provisionalSupers[sym] = true
		return out
	}

	delete(m.provisionalSupers, sym)
	m.directSupers[sym] = out
	return out
}

// RecordedRelationshipTargets restores what the relationships of one kind a
// recorded symbol's declaration wrote resolved to, dropping those that resolved
// to nothing.
func (m *Model) RecordedRelationshipTargets(sym *symbols.Symbol, kind ast.RelationshipKind) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, ref := range sym.RecordedRelationships(kind) {
		if target := m.recordedElement(ref); target != nil {
			out = append(out, target)
		}
	}
	return out
}

// recordedSupertypes resolves the supertype edges installed for a library
// symbol, which the same derivation over its declaration produced when they were
// recorded. An edge naming nothing in this index is dropped, as an unresolved
// declared target is.
func (m *Model) recordedSupertypes(sym *symbols.Symbol) []*symbols.Symbol {
	return m.recordedElements(sym, sym.Facts.Supers)
}

// recordedElements restores the elements a fact names by fully-qualified name,
// resolving aliases through and dropping sym itself and duplicates.
func (m *Model) recordedElements(sym *symbols.Symbol, refs []symbols.ElementRef) []*symbols.Symbol {
	var out []*symbols.Symbol
	seen := make(map[*symbols.Symbol]bool)
	for _, ref := range refs {
		target := m.recordedElement(ref)
		if target == nil || target == sym || seen[target] {
			continue
		}
		seen[target] = true
		out = append(out, target)
	}
	return out
}

func (m *Model) recordedSequence(refs []symbols.ElementRef) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, ref := range refs {
		if target := m.recordedElement(ref); target != nil {
			out = append(out, target)
		}
	}
	return out
}

// recordedPositions is recordedSequence keeping every position: nil where a fact
// names no element, or one the record no longer declares.
func (m *Model) recordedPositions(refs []symbols.ElementRef) []*symbols.Symbol {
	if len(refs) == 0 {
		return nil
	}
	out := make([]*symbols.Symbol, len(refs))
	for i, ref := range refs {
		if !ref.IsZero() {
			out[i] = m.recordedElement(ref)
		}
	}
	return out
}

// recordedElement restores the element a fact names, or nil when the name no
// longer declares one.
func (m *Model) recordedElement(ref symbols.ElementRef) *symbols.Symbol {
	target := m.resolver.Index().Element(ref)
	if target == nil {
		return nil
	}
	resolved, aliasOK := m.resolver.ResolveAliasTarget(target)
	if !aliasOK {
		return nil
	}
	return resolved
}

// SupertypesProvisional reports whether sym's supertypes still derive short of a generalization
// target or metadata type, deriving anew an answer that a lookup since ended had cut short.
func (m *Model) SupertypesProvisional(sym *symbols.Symbol) bool {
	if m.provisionalSupers[sym] && m.computingSupers[sym] == 0 {
		m.DirectSupertypes(sym)
	}
	return m.provisionalSupers[sym]
}

// GeneralizationTargetOf is the supertype a generalization relationship of sym names,
// as DirectSupertypes reads it; nil when the target does not resolve or is sym itself.
func (m *Model) GeneralizationTargetOf(sym *symbols.Symbol, rel *ast.Relationship) *symbols.Symbol {
	if sym == nil || rel == nil || rel.Target == nil {
		return nil
	}
	targetNode := rel.Target
	if fr, ok := targetNode.(*ast.FeatureReference); ok {
		targetNode = fr.Name
	}
	qn, isQN := targetNode.(*ast.QualifiedName)
	if !isQN {
		// A chain target (`subsets b.f`) generalizes to the chain's final feature.
		if fc, isChain := targetNode.(*ast.FeatureChainExpr); isChain {
			if target, ok := m.chainTarget(sym, rel.Kind, fc); ok && target != nil && target != sym {
				return target
			}
		}
		return nil
	}
	target, ok := m.generalizationTarget(sym, rel.Kind, qn)
	if !ok || target == nil {
		return nil
	}
	resolved, aliasOK := m.resolver.ResolveAliasTarget(target)
	if !aliasOK {
		return nil
	}
	target = resolved
	switch rel.Kind {
	case ast.RelTyping:
		target, _ = m.conjugatedTypingTarget(target, rel.Conjugated)
	case ast.RelRedefines:
		target = m.statedMessageEvent(sym, qn, target)
	}
	// A subsetting name is not resolved again in the general types alone (KerML 1.1 §8.2.3.5.1):
	// one sym answers is no supertype, one from outside the owner yields to an inherited feature.
	if len(qn.Parts) == 1 && rel.Kind == ast.RelSubsets && !subsetsSibling(sym, target) {
		if target == sym {
			return nil
		}
		if inherited := m.inheritedFeature(sym, qn); inherited != nil {
			return inherited
		}
	}
	return target
}

// supersUnstable reports whether sym's supertype answer may still change: it was
// provisional, or its own computation is on the stack and the re-entrancy guard
// is answering nil for it, or an assumption is answering for it.
func (m *Model) supersUnstable(sym *symbols.Symbol) bool {
	if _, assumed := m.assumedSupers[sym]; assumed {
		return true
	}
	return m.provisionalSupers[sym] || m.computingSupers[sym] != 0
}

// generalizationTarget resolves a relationship target as the document walk
// reads it: a redefinition or subsetting names what its owner inherits, past
// the masks the owner's own redefinitions cause and the name sym borrows.
func (m *Model) generalizationTarget(sym *symbols.Symbol, kind ast.RelationshipKind, qn *ast.QualifiedName) (*symbols.Symbol, bool) {
	scope := m.declaringScope(sym)
	ref := resolve.Reference{Scope: scope, QN: qn}
	switch {
	case kind == ast.RelRedefines:
		ref.Referrer, ref.Redefines = sym.Decl, true
	case kind == ast.RelSubsets:
		ref = resolve.Reference{Scope: scope, Subsetting: sym.Decl}.Spelled(qn)
	case kind.ReferenceSubsets():
		ref.Referrer = sym.Decl
	}
	return m.resolver.ResolveReference(ref)
}

// relationshipTarget resolves the element rel names, as generalizationTarget
// reads it, following an alias to what it names; a chain target (`subsets
// b.f`) is its final feature.
func (m *Model) relationshipTarget(sym *symbols.Symbol, rel *ast.Relationship) *symbols.Symbol {
	if m.resolver == nil || rel == nil {
		return nil
	}
	node := rel.Target
	if fr, ok := node.(*ast.FeatureReference); ok {
		node = fr.Name
	}
	var (
		target *symbols.Symbol
		ok     bool
	)
	switch node := node.(type) {
	case *ast.FeatureChainExpr:
		target, ok = m.chainTarget(sym, rel.Kind, node)
	case *ast.QualifiedName:
		if rel.Kind == ast.RelFeaturedBy {
			scope := m.resolver.RelationshipScope(m.declaringScope(sym), sym.Scope, rel)
			target, ok = m.resolver.ResolveQualified(scope, node)
		} else {
			target, ok = m.generalizationTarget(sym, rel.Kind, node)
		}
	}
	if !ok || target == nil {
		return nil
	}
	resolved, aliasOK := m.resolver.ResolveAliasTarget(target)
	if !aliasOK {
		return nil
	}
	switch rel.Kind {
	case ast.RelTyping:
		resolved, _ = m.conjugatedTypingTarget(resolved, rel.Conjugated)
	case ast.RelRedefines:
		resolved = m.statedMessageEvent(sym, node, resolved)
	}
	return resolved
}

// chainTarget resolves a chain target (`subsets b.f`) to its final feature, as
// the document walk reads it for a relationship of kind owned by sym.
func (m *Model) chainTarget(sym *symbols.Symbol, kind ast.RelationshipKind, fc *ast.FeatureChainExpr) (*symbols.Symbol, bool) {
	scope := m.declaringScope(sym)
	switch {
	case kind == ast.RelRedefines:
		return m.resolver.ResolveRedefinitionTarget(scope, sym.Decl, fc)
	case kind.ReferenceSubsets():
		return m.resolver.ResolveReferenceTarget(scope, sym.Decl, fc)
	}
	return m.resolver.ResolveTarget(scope, fc)
}

// declaringScope is the scope sym's written relationships resolve in: its own, or for a part
// synthesized off a trigger or an expression, the scope that notation is written in.
func (m *Model) declaringScope(sym *symbols.Symbol) *symbols.Scope {
	if sym.OwnerScope == nil && sym.Expr != nil {
		return m.expressionScopeOf(sym)
	}
	return sym.OwnerScope
}

// subsetsSibling reports whether sym's subsetting resolved to another member of
// its own type, which shadows the inherited feature of that name (KerML 7.3.4.5).
func subsetsSibling(sym, target *symbols.Symbol) bool {
	return target != sym && sym.OwnerScope != nil && target.OwnerScope == sym.OwnerScope
}

// inheritedFeature returns the feature that sym's owner inherits under the name
// qn denotes, skipping the owner's own members so a redefinition does not find
// itself. Only a single-segment name can denote an inherited feature this way;
// a qualified one names its owner explicitly.
func (m *Model) inheritedFeature(sym *symbols.Symbol, qn *ast.QualifiedName) *symbols.Symbol {
	if len(qn.Parts) != 1 {
		return nil
	}
	return m.inheritedFeatureNamed(sym, qn.Parts[0].Text)
}

// inheritedFeatureNamed is inheritedFeature for an already-extracted name.
func (m *Model) inheritedFeatureNamed(sym *symbols.Symbol, name string) *symbols.Symbol {
	if sym.OwnerScope == nil {
		return nil
	}
	owner := sym.OwnerScope.Owner()
	if owner == nil {
		return nil
	}
	var candidates []*symbols.Symbol
	seen := make(map[*symbols.Symbol]bool)
	for _, sup := range m.AllSupertypes(owner) {
		if found, ok := m.LookupMember(sup, name); ok && found != sym {
			if !seen[found] {
				seen[found] = true
				candidates = append(candidates, found)
			}
		}
	}
	for _, candidate := range candidates {
		moreSpecificCandidateExists := false
		for _, other := range candidates {
			if other != candidate && m.Conforms(other, candidate) {
				moreSpecificCandidateExists = true
				break
			}
		}
		if !moreSpecificCandidateExists {
			// Unrelated ties use the breadth-first declaration order as a deterministic choice.
			return candidate
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	return candidates[0]
}

// eachSelfAndSupertype yields sym and then every type it specializes
// (AllSupertypes), without building the combined slice.
func (m *Model) eachSelfAndSupertype(sym *symbols.Symbol) iter.Seq[*symbols.Symbol] {
	return func(yield func(*symbols.Symbol) bool) {
		if !yield(sym) {
			return
		}
		for _, super := range m.AllSupertypes(sym) {
			if !yield(super) {
				return
			}
		}
	}
}

// AllSupertypes returns the transitive closure of DirectSupertypes, excluding
// sym itself, in a deterministic order (breadth-first over declaration order).
// It is safe on cyclic graphs. The result is memoized.
func (m *Model) AllSupertypes(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.allSupers[sym]; ok {
		return cached
	}

	var order []*symbols.Symbol
	visited := make(map[*symbols.Symbol]bool)
	queue := append([]*symbols.Symbol(nil), m.DirectSupertypes(sym)...)
	provisional := m.supersUnstable(sym)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == sym || visited[cur] {
			continue
		}
		visited[cur] = true
		order = append(order, cur)
		queue = append(queue, m.DirectSupertypes(cur)...)
		provisional = provisional || m.supersUnstable(cur)
	}
	// A closure over a provisional answer is provisional too.
	if provisional {
		delete(m.allSupers, sym)
		return order
	}
	journal(m, m.allSupers, sym, sym.Decl)
	m.allSupers[sym] = order
	return order
}

// Conforms reports whether a conforms to b: a == b, b is a (transitive)
// supertype of a, a is the union of types that all conform to b, or a intersects
// a type that does. Symbols
// are compared as elements, so one declaration reached through two scope
// trees (a document's and the index's) conforms to itself.
func (m *Model) Conforms(a, b *symbols.Symbol) bool {
	return m.conforms(a, b, nil)
}

// IsDataType reports whether sym is Base::DataValue or conforms to it, so its
// values are data (scalars, enumerations, attribute values) and never elements.
func (m *Model) IsDataType(sym *symbols.Symbol) bool {
	if m == nil || sym == nil || m.resolver == nil || m.resolver.Index() == nil {
		return false
	}
	for _, dataValue := range m.resolver.Index().LookupLibrary(dataValueFQN) {
		if dataValue != nil && m.Conforms(sym, dataValue) {
			return true
		}
	}
	return false
}

// LiteralConforms reports whether sym is an enumeration literal whose
// enumeration conforms to expected: a literal is a value of its enumeration.
func (m *Model) LiteralConforms(sym, expected *symbols.Symbol) bool {
	enum := EnumerationOwning(sym)
	return enum != nil && m.Conforms(enum, expected)
}

func (m *Model) conforms(a, b *symbols.Symbol, unioning map[*symbols.Symbol]bool) bool {
	return m.conformsBySpecializing(a, b) || (a != nil && b != nil &&
		(m.unionConforms(a, b, unioning) || m.intersectionConforms(a, b, unioning)))
}

// conformsBySpecializing reports whether a is b or b is a (transitive) supertype of a.
func (m *Model) conformsBySpecializing(a, b *symbols.Symbol) bool {
	if a == nil || b == nil {
		return false
	}
	if a == b || m.IsTopType(b) {
		return true
	}
	key := symbols.KeyOf(b)
	if symbols.KeyOf(a) == key {
		return true
	}
	for _, s := range m.AllSupertypes(a) {
		if s == b || (s != nil && symbols.KeyOf(s) == key) {
			return true
		}
	}
	return false
}

// IsTopType reports whether b is the library's Base::Anything, which every type
// conforms to (KerML 1.0 §9.2.2.2); a workspace namesake of it is an ordinary type.
func (m *Model) IsTopType(b *symbols.Symbol) bool {
	return IsAnything(b) && (m.resolver == nil || m.resolver.Index() == nil || m.isLibraryElement(b))
}

// unionConforms reports whether a is declared as the union of types that all
// conform to b. A union's instances are exactly those of its unioning types
// (KerML 1.0 §8.3.3), so `classifier MyWheel unions MyWheel1, MyWheel2`
// conforms to every type both of them conform to. unioning guards a cycle.
func (m *Model) unionConforms(a, b *symbols.Symbol, unioning map[*symbols.Symbol]bool) bool {
	unions := m.UnioningTypes(a)
	if len(unions) == 0 || unioning[a] {
		return false
	}
	if unioning == nil {
		unioning = make(map[*symbols.Symbol]bool)
	}
	unioning[a] = true
	defer delete(unioning, a)
	for _, u := range unions {
		if !m.conforms(u, b, unioning) {
			return false
		}
	}
	return true
}

// intersectionConforms reports whether a, or a type it specializes, intersects a type
// conforming to b: an intersection's values are values of every type it intersects
// (KerML 1.1 §8.4.3). composing guards a cycle.
func (m *Model) intersectionConforms(a, b *symbols.Symbol, composing map[*symbols.Symbol]bool) bool {
	if composing == nil {
		composing = make(map[*symbols.Symbol]bool)
	}
	return m.intersectsConforming(a, b, composing, map[*symbols.Symbol]bool{})
}

// intersectsConforming is intersectionConforms over read, the intersections already found
// to reach no type conforming to b, so one shared by many is read once.
func (m *Model) intersectsConforming(a, b *symbols.Symbol, composing, read map[*symbols.Symbol]bool) bool {
	for s := range m.eachSelfAndSupertype(a) {
		operands := m.IntersectingTypes(s)
		if len(operands) == 0 || composing[s] || read[s] {
			continue
		}
		composing[s], read[s] = true, true
		held := slices.ContainsFunc(operands, func(operand *symbols.Symbol) bool {
			return m.conformsBySpecializing(operand, b) || m.unionConforms(operand, b, composing) ||
				m.intersectsConforming(operand, b, composing, read)
		})
		delete(composing, s)
		if held {
			return true
		}
	}
	return false
}

// FeatureTypes returns a feature's effective types: those it declares, else those
// of the features it redefines or subsets (KerML §8.3.3.3), else its kind's base.
func (m *Model) FeatureTypes(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil || !sym.IsFeature() {
		return nil
	}
	if types := m.featureTypes(sym, make(map[*symbols.Symbol]bool)); len(types) > 0 {
		return types
	}
	return m.implicitBases(sym)
}

// FeatureTypeSet returns a feature's types as KerML §8.3.3.3 derives Feature::type:
// the declared types of the feature and of every feature it subsets, redefines or
// references, keeping only the most specific; a feature reaching none has the
// types of its kind's base feature, or that base itself when it is a definition.
func (m *Model) FeatureTypeSet(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil || !sym.IsFeature() {
		return nil
	}
	types, stated := m.specializedFeatureTypes(sym, true)
	if len(types) == 0 {
		return m.kindFeatureTypes(sym)
	}
	if !stated {
		// Only library features' kinds reached sym, so its own kind types it beside them.
		for _, typ := range m.kindFeatureTypes(sym) {
			if !containsElement(types, typ) {
				types = append(types, typ)
			}
		}
		types = m.mostSpecificTypes(types)
	}
	return m.withUntypedResultGenerals(sym, types)
}

// kindFeatureTypes is the types sym's kind gives it where no typing reaches it.
func (m *Model) kindFeatureTypes(sym *symbols.Symbol) []*symbols.Symbol {
	var types []*symbols.Symbol
	// The definition its kind implies types the usage before the base feature's
	// types stand in: an individual occurrence is a Life (SysML v2 §8.3.9.4).
	for _, base := range m.implicitBases(sym) {
		if !base.IsFeature() && !containsElement(types, base) {
			types = append(types, base)
		}
	}
	if len(types) > 0 {
		return m.mostSpecificTypes(types)
	}
	fqn, ok := m.FeatureBaseFQN(sym)
	if !ok || m.resolver == nil || m.resolver.Index() == nil {
		return nil
	}
	for _, base := range m.resolver.Index().LookupLibrary(fqn) {
		if base == nil || base == sym {
			continue
		}
		if base.IsFeature() {
			return m.FeatureTypeSet(base)
		}
		return []*symbols.Symbol{base}
	}
	return nil
}

// withUntypedResultGenerals narrows an expression result's types by those of each untyped feature
// it specializes: that feature's kind types it, which no typing the result reaches says.
func (m *Model) withUntypedResultGenerals(sym *symbols.Symbol, types []*symbols.Symbol) []*symbols.Symbol {
	if !isExpressionResult(sym) {
		return types
	}
	all := types
	for _, general := range m.expressionElementGenerals(sym) {
		if general == nil || general == sym || !general.IsFeature() {
			continue
		}
		// A typed general's types are already reached, but for an operand's result, which its
		// own untyped generals narrow in turn (`plain.inner#(1)`).
		if !isExpressionResult(general) && len(m.TypedFeatureTypes(general)) > 0 {
			continue
		}
		for _, typ := range m.FeatureTypeSet(general) {
			if !containsElement(all, typ) {
				all = append(slices.Clip(all), typ)
			}
		}
	}
	if len(all) == len(types) {
		return types
	}
	return m.mostSpecificTypes(all)
}

// isExpressionResult reports whether sym is the result parameter of an expression.
func isExpressionResult(sym *symbols.Symbol) bool {
	return sym.Expr != nil && sym.Expr.Role == symbols.ExpressionResult
}

// TypedFeatureTypes is FeatureTypeSet without any kind's base: the most specific types a
// typing gives sym or a feature it subsets, redefines or references; nil when none does.
func (m *Model) TypedFeatureTypes(sym *symbols.Symbol) []*symbols.Symbol {
	types, _ := m.specializedFeatureTypes(sym, false)
	return types
}

// specializedFeatureTypes is the most specific types a typing gives sym or a feature it specializes. With kinds, a
// library feature no typing reaches, which sym specializes as written, gives its kind's types; typing reports a typing.
func (m *Model) specializedFeatureTypes(sym *symbols.Symbol, kinds bool) (types []*symbols.Symbol, typing bool) {
	if sym == nil || !sym.IsFeature() {
		return nil, false
	}
	walk := featureTypeWalk{m: m, sym: sym, kinds: kinds}
	typing = walk.visit(make(map[*symbols.Symbol]bool), sym, true)
	return m.mostSpecificTypes(walk.types), typing
}

// featureTypeWalk collects the types a typing gives sym or a feature it specializes.
type featureTypeWalk struct {
	m     *Model
	sym   *symbols.Symbol
	kinds bool
	types []*symbols.Symbol
}

func (w *featureTypeWalk) add(types ...*symbols.Symbol) {
	for _, typ := range types {
		if !containsElement(w.types, typ) {
			w.types = append(w.types, typ)
		}
	}
}

// visit reports whether a typing reaches f, which sym specializes by written relationships alone when written.
func (w *featureTypeWalk) visit(reached map[*symbols.Symbol]bool, f *symbols.Symbol, written bool) (typed bool) {
	if f == nil {
		return false
	}
	if answer, seen := reached[f]; seen {
		return answer
	}
	reached[f] = false
	defer func() { reached[f] = typed }()
	typed = w.visitSupertypes(reached, f, written)
	typed = w.visitRelated(reached, f, written) || typed
	typed = w.visitChained(reached, f, written) || typed
	if typed || !w.kinds || !written || f == w.sym || !w.m.isLibraryElement(f) {
		return typed
	}
	w.add(w.m.kindFeatureTypes(f)...)
	return false
}

// visitSupertypes adds the types f's direct supertypes are and visits those that are features.
func (w *featureTypeWalk) visitSupertypes(reached map[*symbols.Symbol]bool, f *symbols.Symbol, written bool) (typed bool) {
	bases := w.m.generalsOutsideTyping(f)
	stated := w.m.writtenGenerals(f)
	for _, super := range w.m.DirectSupertypes(f) {
		switch {
		case containsElement(bases, super):
		case super.IsFeature():
			typed = w.visit(reached, super, written && containsElement(stated, super)) || typed
		default:
			typed = true
			w.add(super)
		}
	}
	return typed
}

// visitRelated visits the feature an end a flow or a succession mints references,
// which no declaration states.
func (w *featureTypeWalk) visitRelated(reached map[*symbols.Symbol]bool, f *symbols.Symbol, written bool) bool {
	chain, _ := w.m.ReferencedFeatureChain(f)
	if len(chain) == 0 {
		return false
	}
	related := chain[len(chain)-1]
	// A `first x;` marker is a Membership of the member it names, which is the feature related.
	if named, ok := w.m.InitialNodeTarget(related); ok {
		related = named
	}
	return w.visit(reached, related, written)
}

// visitChained gives the chain an expression owns its last chaining feature's types (KerML 8.3.3.3.4).
func (w *featureTypeWalk) visitChained(reached map[*symbols.Symbol]bool, f *symbols.Symbol, written bool) bool {
	if f.Expr == nil || f.Expr.Role != symbols.ExpressionChainFeature {
		return false
	}
	last, chained, ok := w.m.chainedTypeSource(f)
	if !ok || !chained {
		return false
	}
	if !w.visit(reached, last, written) {
		// An untyped last feature is typed by its kind, as it is where it is declared.
		w.add(w.m.kindFeatureTypes(last)...)
	}
	return true
}

// writtenGenerals lists what the generalizations sym writes name.
func (m *Model) writtenGenerals(sym *symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, rel := range RelationshipsOf(sym) {
		if rel == nil || rel.Target == nil || !GeneralizationKind(rel.Kind) {
			continue
		}
		if target := m.RelationshipTarget(sym, rel); target != nil {
			out = append(out, target)
		}
	}
	return out
}

// FeatureTypeSetWithImplied is FeatureTypeSet plus the types the implied specializations of
// sym's kind contribute (KerML §8.3.3.3.4 deriveFeatureType unions every subsetted feature's types).
func (m *Model) FeatureTypeSetWithImplied(sym *symbols.Symbol) []*symbols.Symbol {
	if isVariantReferenceSymbol(sym) {
		return m.FeatureTypeSet(sym)
	}
	types := append([]*symbols.Symbol(nil), m.FeatureTypeSet(sym)...)
	add := func(typ *symbols.Symbol) {
		if typ != nil && !containsElement(types, typ) {
			types = append(types, typ)
		}
	}
	bases := m.withUsageBases(sym, m.ImplicitGenerals(sym))
	for _, general := range bases {
		if general == nil {
			continue
		}
		if !general.IsFeature() {
			add(general)
			continue
		}
		for _, typ := range m.baseFeatureTypes(general) {
			add(typ)
		}
	}
	if len(types) == 0 {
		return nil
	}
	return m.mostSpecificTypes(types)
}

// withUsageBases adds a usage kind's base features to its implied generals, where a
// membership's own base (a case's subject) may stand in for the kind's (a part usage).
func (m *Model) withUsageBases(sym *symbols.Symbol, bases []*symbols.Symbol) []*symbols.Symbol {
	_, isUsage := sym.Decl.(*ast.Usage)
	if !(isUsage || sym.Kind == symbols.SymbolPartUsage) || m.isKerMLDoc(sym) || m.resolver == nil || m.resolver.Index() == nil {
		return bases
	}
	if isNamedTriggerPayload(sym) {
		// A trigger's payload is a ReferenceUsage whatever it is typed by, so it takes no usage kind's base.
		return bases
	}
	fqns := []string{}
	if fqn, ok := m.FeatureBaseFQN(sym); ok {
		fqns = append(fqns, fqn)
	}
	for kind, fqn := range implicitUsageBases {
		if fqn != lifeFQN && symbols.UsageSymbolKind(kind) == sym.Kind {
			fqns = append(fqns, fqn)
		}
	}
	for _, fqn := range fqns {
		for _, base := range m.resolver.Index().LookupLibrary(fqn) {
			if base != nil && base != sym && !containsElement(bases, base) {
				bases = append(bases, base)
			}
		}
	}
	return bases
}

// mostSpecificTypes drops every type another one in the list specializes.
func (m *Model) mostSpecificTypes(types []*symbols.Symbol) []*symbols.Symbol {
	if len(types) <= 1 {
		return types
	}
	var out []*symbols.Symbol
	for _, t := range types {
		redundant := false
		for _, other := range types {
			if !symbols.SameElement(other, t) && m.Conforms(other, t) {
				redundant = true
				break
			}
		}
		if !redundant {
			out = append(out, t)
		}
	}
	return out
}

func containsElement(list []*symbols.Symbol, sym *symbols.Symbol) bool {
	for _, s := range list {
		if symbols.SameElement(s, sym) {
			return true
		}
	}
	return false
}

// DeclaredFeatureTypes is FeatureTypes without the kind's base: the types a
// feature is written with, directly or through the features it specializes.
func (m *Model) DeclaredFeatureTypes(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil || !sym.IsFeature() {
		return nil
	}
	return m.featureTypes(sym, make(map[*symbols.Symbol]bool))
}

func (m *Model) featureTypes(sym *symbols.Symbol, visiting map[*symbols.Symbol]bool) []*symbols.Symbol {
	if visiting[sym] {
		return nil
	}
	visiting[sym] = true
	types, features := m.writtenFeatureTypes(sym)
	if len(types) > 0 {
		return types
	}
	seen := make(map[*symbols.Symbol]bool)
	for _, feature := range features {
		for _, t := range m.featureTypes(feature, visiting) {
			if !seen[t] {
				seen[t] = true
				types = append(types, t)
			}
		}
	}
	return types
}

// writtenFeatureTypes splits what sym specializes besides its kind's base into the types it is
// written with and the features it subsets, redefines or references.
func (m *Model) writtenFeatureTypes(sym *symbols.Symbol) (types, features []*symbols.Symbol) {
	bases := m.generalsOutsideTyping(sym)
	for _, super := range m.DirectSupertypes(sym) {
		switch {
		case slices.Contains(bases, super):
		case super.IsFeature():
			features = append(features, super)
		default:
			types = append(types, super)
		}
	}
	return types, features
}

// composedKey names one kind of type composition of one type, the key its
// resolved operands are memoized under.
type composedKey struct {
	sym  *symbols.Symbol
	kind ast.RelationshipKind
}

// UnioningTypes returns the resolved targets of sym's `unions` relationships:
// the types sym is declared to be the union of (KerML 1.0 §8.3.3). Unioning is
// not a generalization edge — a union is constrained by its members rather than
// inheriting from them — so it is resolved on its own. The result is memoized.
func (m *Model) UnioningTypes(sym *symbols.Symbol) []*symbols.Symbol {
	return m.composedOperands(sym, ast.RelUnions)
}

// IntersectingTypes returns the targets of sym's `intersects` relationships: the
// types whose common values are sym's (KerML 1.0 §8.3.3), memoized.
func (m *Model) IntersectingTypes(sym *symbols.Symbol) []*symbols.Symbol {
	return m.composedOperands(sym, ast.RelIntersects)
}

// DifferencingTypes returns the targets of sym's `differences` relationships: the
// values of the first that are none of the rest are sym's (KerML 1.0 §8.3.3).
func (m *Model) DifferencingTypes(sym *symbols.Symbol) []*symbols.Symbol {
	return m.composedOperands(sym, ast.RelDifferences)
}

// composedOperands resolves the targets of sym's relationships of one composition
// kind, in declaration order and without repetition. The result is memoized.
func (m *Model) composedOperands(
	sym *symbols.Symbol, kind ast.RelationshipKind,
) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	key := composedKey{sym: sym, kind: kind}
	if cached, ok := m.composed[key]; ok {
		return cached
	}
	journal(m, m.composed, key, sym.Decl)
	m.composed[key] = nil

	var out []*symbols.Symbol
	for _, target := range m.relationshipTargets(sym, kind) {
		if target != sym && !slices.Contains(out, target) {
			out = append(out, target)
		}
	}
	m.composed[key] = out
	return out
}

// SubtractsItsFirstType reports a difference naming its first type again among the types it
// subtracts, which leaves it no value (KerML 1.1 §7.3.2.7).
func (m *Model) SubtractsItsFirstType(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	defer m.own(sym).LeaveDoc()
	targets := m.relationshipTargets(sym, ast.RelDifferences)
	return len(targets) > 1 && slices.Contains(targets[1:], targets[0])
}

// relationshipTargets resolves the targets of sym's relationships of one kind as declared,
// a repeated one repeated.
func (m *Model) relationshipTargets(sym *symbols.Symbol, kind ast.RelationshipKind) []*symbols.Symbol {
	if sym.Recorded() {
		return m.RecordedRelationshipTargets(sym, kind)
	}
	var out []*symbols.Symbol
	for _, rel := range RelationshipsOf(sym) {
		if rel == nil || rel.Target == nil || rel.Kind != kind {
			continue
		}
		targetNode := rel.Target
		if fr, ok := targetNode.(*ast.FeatureReference); ok {
			targetNode = fr.Name
		}
		qn, isQN := targetNode.(*ast.QualifiedName)
		if !isQN {
			continue
		}
		target, ok := m.resolver.ResolveQualified(sym.OwnerScope, qn)
		if !ok || target == nil {
			continue
		}
		if resolved, aliasOK := m.resolver.ResolveAliasTarget(target); aliasOK {
			out = append(out, resolved)
		}
	}
	return out
}

// IsCollection reports whether sym is a Kernel Data Type Library collection shape, which the
// runtime reads as its elements; a type elsewhere specializing one (a quantity value) is its own kind.
func IsCollection(sym *symbols.Symbol) bool {
	return sym != nil && strings.HasPrefix(symbols.FQNOf(sym), "Collections::")
}

// IsElementType reports whether sym is KerML::Root::Element, the metaclass every model
// element is an instance of, so a parameter it types takes the element any argument names.
func IsElementType(sym *symbols.Symbol) bool {
	return sym != nil && symbols.FQNOf(sym) == "KerML::Root::Element"
}

// IsAnything reports whether sym is Base::Anything, the classifier every type
// specializes (KerML 8.3.2.1), whether or not the chain to it is declared.
func IsAnything(sym *symbols.Symbol) bool {
	return sym != nil && (sym.Name == "Base::Anything" ||
		(sym.Name == "Anything" && sym.OwnerScope != nil && sym.OwnerScope.Owner() != nil &&
			sym.OwnerScope.Owner().Name == "Base"))
}

// IsDataValue reports whether sym is the library's Base::DataValue, the result
// every DataFunctions operator declares and so the type of nothing in particular.
func IsDataValue(sym *symbols.Symbol) bool {
	return sym != nil && (sym.Name == "Base::DataValue" ||
		(sym.Name == "DataValue" && sym.OwnerScope != nil && sym.OwnerScope.Owner() != nil &&
			sym.OwnerScope.Owner().Name == "Base"))
}

// HasSpecializationCycle reports whether sym participates in a specialization
// cycle: sym is reachable from itself through one or more generalization edges
// (including a direct self-specialization). AllSupertypes excludes its own
// starting node, so sym is detected via a back-edge from one of its supertypes.
func (m *Model) HasSpecializationCycle(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	for _, s := range m.DirectSupertypes(sym) {
		if s == sym {
			return true // direct self-specialization
		}
		for _, up := range m.AllSupertypes(s) {
			if up == sym {
				return true
			}
		}
	}
	return false
}

// HasModelSpecializationCycle reports a specialization cycle sym participates in that a model
// wrote. A cycle the standard library declares is the specification's own (thisThing and sameThing
// of Links::SelfLink subset each other, KerML 9.2.3.1), and what is derived through it is complete.
func (m *Model) HasModelSpecializationCycle(sym *symbols.Symbol) bool {
	return !m.isLibraryElement(sym) && m.HasSpecializationCycle(sym)
}

// hasAcceptPayload reports whether an action usage declares an accept payload
// parameter, which is what makes it an AcceptActionUsage (SysML v2 §8.3.17).
func hasAcceptPayload(usage *ast.Usage) bool {
	for _, member := range usage.Members {
		if payload, ok := unwrapUsage(member); ok && payload.IsAccept {
			return true
		}
	}
	return false
}
