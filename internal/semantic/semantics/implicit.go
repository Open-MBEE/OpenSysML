package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// MessagesFQN is the base a flow usage owning no ends subsets, a message included
// (SysML v2 §8.4.12.2 checkFlowUsageSpecialization).
const MessagesFQN = "Flows::messages"

// Standard-library names the implicit-base tables state more than once.
const (
	partFQN          = "Parts::Part"
	anythingFQN      = "Base::Anything"
	dataValueFQN     = "Base::DataValue"
	occurrenceFQN    = "Occurrences::Occurrence"
	renderingFQN     = "Views::Rendering"
	concernCheckFQN  = "Requirements::ConcernCheck"
	linksFQN         = "Links::links"
	linkObjectsFQN   = "Objects::linkObjects"
	linkFQN          = "Links::Link"
	partsFQN         = "Parts::parts"
	dataValuesFQN    = "Base::dataValues"
	lifeFQN          = "Occurrences::Life"
	performancesFQN  = "Performances::performances"
	evaluationsFQN   = "Performances::evaluations"
	performanceFQN   = "Performances::Performance"
	flowsFQN         = "Flows::flows"
	forksFQN         = "Actions::Action::forks"
	joinsFQN         = "Actions::Action::joins"
	mergesFQN        = "Actions::Action::merges"
	decisionsFQN     = "Actions::Action::decisions"
	acceptActionsFQN = "Actions::acceptActions"
	sendActionsFQN   = "Actions::sendActions"
	assocStructKw    = "assoc struct"
)

// implicitUsageBases maps each usage kind to the standard-library base feature
// specified by SysML v2 §7 and the corresponding library package.
var implicitUsageBases = map[ast.UsageKind]string{
	ast.UsagePart:             partsFQN,
	ast.UsageAttribute:        dataValuesFQN,
	ast.UsageEnumeration:      dataValuesFQN,
	ast.UsageItem:             "Items::items",
	ast.UsageOccurrence:       occurrencesFQN,
	ast.UsageIndividual:       lifeFQN,
	ast.UsageMetadata:         "Metadata::metadataItems",
	ast.UsageView:             "Views::views",
	ast.UsageViewpoint:        "Views::viewpointChecks",
	ast.UsageRendering:        "Views::renderings",
	ast.UsageViewRendering:    "Views::renderings",
	ast.UsageConcern:          "Requirements::concernChecks",
	ast.UsageFramedConcern:    "Requirements::concernChecks",
	ast.UsageActor:            partsFQN,
	ast.UsageStakeholder:      partsFQN,
	ast.UsageConnection:       "Connections::connections",
	ast.UsageBinding:          "Links::selfLinks",
	ast.UsageSuccession:       "Occurrences::happensBeforeLinks",
	ast.UsagePort:             "Ports::ports",
	ast.UsageInterface:        "Interfaces::interfaces",
	ast.UsageAllocation:       "Allocations::allocations",
	ast.UsageAction:           "Actions::actions",
	ast.UsageState:            "States::stateActions",
	ast.UsageTransition:       "Actions::transitionActions",
	ast.UsageStep:             performancesFQN,
	ast.UsageCalc:             "Calculations::calculations",
	ast.UsageExpr:             evaluationsFQN,
	ast.UsageConstraint:       "Constraints::constraintChecks",
	ast.UsageRequirement:      "Requirements::requirementChecks",
	ast.UsageCase:             "Cases::cases",
	ast.UsageFlow:             flowsFQN,
	ast.UsageAnalysisCase:     "AnalysisCases::analysisCases",
	ast.UsageVerificationCase: "VerificationCases::verificationCases",
	ast.UsageUseCase:          "UseCases::useCases",
}

// impliedExpressionBases maps each expression metaclass to the evaluations feature it
// implicitly subsets (KerML 1.1 §8.4.4.7, §8.4.4.8): a literal's, constructor's, null's, …
var impliedExpressionBases = map[string]string{
	"Expression":                  evaluationsFQN,
	"OperatorExpression":          evaluationsFQN,
	"InvocationExpression":        evaluationsFQN,
	"FeatureReferenceExpression":  evaluationsFQN,
	"FeatureChainExpression":      evaluationsFQN,
	"IndexExpression":             evaluationsFQN,
	"CollectExpression":           evaluationsFQN,
	"SelectExpression":            evaluationsFQN,
	"TriggerInvocationExpression": evaluationsFQN,
	"InstantiationExpression":     evaluationsFQN,
	"ConstructorExpression":       "Performances::constructorEvaluations",
	"BooleanExpression":           booleanEvaluationsFQN,
	"Invariant":                   "Performances::trueEvaluations",
	"LiteralExpression":           "Performances::literalEvaluations",
	"LiteralInfinity":             "Performances::literalIntegerEvaluations", // `*` is an unbounded integer
	"LiteralBoolean":              "Performances::literalBooleanEvaluations",
	"LiteralInteger":              "Performances::literalIntegerEvaluations",
	"LiteralRational":             "Performances::literalRationalEvaluations",
	"LiteralString":               "Performances::literalStringEvaluations",
	"NullExpression":              "Performances::nullEvaluations",
	"MetadataAccessExpression":    "Performances::metadataAccessEvaluations",
}

// implicitDefinitionBases maps a definition kind to the qualified name of the
// standard library definition every definition of that kind implicitly
// specializes, so the members that base supplies resolve inside the
// definition's body: MetadataItem supplies `annotatedElement` from
// Metaobjects::Metaobject (SysML v2 §7.27.2, [KerML, 9.2.17]), and Parts::Part
// supplies `start` and `done` inside every `part def`.
var implicitDefinitionBases = map[ast.DefinitionKind]string{
	ast.DefPart:        partFQN,
	ast.DefAttribute:   dataValueFQN,
	ast.DefEnumeration: dataValueFQN,
	ast.DefItem:        "Items::Item",
	ast.DefOccurrence:  occurrenceFQN,
	ast.DefIndividual:  lifeFQN,
	ast.DefMetaclass:   "Metaobjects::Metaobject",
	ast.DefMetadata:    "Metadata::MetadataItem",
	ast.DefView:        "Views::View",
	ast.DefViewpoint:   "Views::ViewpointCheck",
	ast.DefRendering:   renderingFQN,
	ast.DefConcern:     concernCheckFQN,
	ast.DefConnection:  "Connections::Connection",
	ast.DefFlow:        "Flows::MessageAction",
	ast.DefPort:        "Ports::Port",
	ast.DefInterface:   "Interfaces::Interface",
	ast.DefAllocation:  "Allocations::Allocation",
	// A behavior definition specializes the base behavior of its kind, which is
	// what makes an occurrence's own features — `self`, `start`, `done` — visible
	// inside the definition's body the same way they are inside a usage's
	// (SysML v2 §7.16.2, §7.17.2).
	ast.DefAction:           "Actions::Action",
	ast.DefState:            "States::StateAction",
	ast.DefCalc:             "Calculations::Calculation",
	ast.DefConstraint:       "Constraints::ConstraintCheck",
	ast.DefRequirement:      "Requirements::RequirementCheck",
	ast.DefCase:             "Cases::Case",
	ast.DefAnalysisCase:     "AnalysisCases::AnalysisCase",
	ast.DefVerificationCase: "VerificationCases::VerificationCase",
	ast.DefUseCase:          "UseCases::UseCase",
}

// implicitKerMLBinaryBases maps a KerML association keyword to the base a
// declaration with exactly two ends specializes (KerML 1.1 §8.3.3.5): the binary
// link rather than the n-ary one of its kind.
var implicitKerMLBinaryBases = map[string]string{
	"assoc":       binaryConnectorBaseFQN,
	"association": binaryConnectorBaseFQN,
	assocStructKw: "Objects::BinaryLinkObject",
	"interaction": binaryConnectorBaseFQN,
}

// implicitKerMLBinaryFeatureBases maps a KerML connector keyword to the base
// feature a connector with exactly two ends subsets (KerML 1.1 §8.3.4.7).
var implicitKerMLBinaryFeatureBases = map[string]string{
	"connector": "Links::binaryLinks",
}

// flowDeclaresEnds reports whether a flow has end features (`from a to b` or owned `end`
// members), which makes it a flowTransfer rather than a bare transfer (KerML 1.1 §8.4).
func (m *Model) flowDeclaresEnds(sym *symbols.Symbol, d *ast.Usage) bool {
	if d.FlowEnds != nil && (d.FlowEnds.From != nil || d.FlowEnds.To != nil) {
		return true
	}
	return len(m.ownedEnds(sym)) > 0
}

// FlowOwnsNoEnds reports whether sym is a flow usage owning no ends, a message included: the kind
// that subsets Flows::messages alone (SysML v2 §8.4 checkFlowUsageSpecialization).
func (m *Model) FlowOwnsNoEnds(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	d, ok := sym.Decl.(*ast.Usage)
	if !ok || d.Kind != ast.UsageFlow || d.IsSuccessionFlow() {
		return false
	}
	return d.Keyword == "message" || !m.flowDeclaresEnds(sym, d)
}

// implicitKerMLBehaviorBases is the behavior base a kind that is also an
// association specializes: an interaction is a Performance and a Link (KerML 1.1 §7.4.10.2).
var implicitKerMLBehaviorBases = map[string]string{
	"interaction": performanceFQN,
}

var implicitKerMLBases = map[string]string{
	"classifier":  anythingFQN,
	"class":       occurrenceFQN,
	"struct":      "Objects::Object",
	"assoc":       linkFQN,
	"association": linkFQN,
	assocStructKw: "Objects::LinkObject",
	"behavior":    performanceFQN,
	"function":    "Performances::Evaluation",
	"predicate":   "Performances::BooleanEvaluation",
	"interaction": linkFQN,
	"metaclass":   "Metaobjects::Metaobject",
	"datatype":    dataValueFQN,
	"type":        anythingFQN,
}

// impliedKerMLClassifierKeywords maps a KerML classifier metaclass to the keyword
// implicitKerMLBases records its base under.
var impliedKerMLClassifierKeywords = map[string]string{
	"Type":                 "type",
	"Classifier":           "classifier",
	"Class":                "class",
	"Structure":            "struct",
	"Association":          "assoc",
	"AssociationStructure": assocStructKw,
	"Behavior":             "behavior",
	"Function":             "function",
	"Predicate":            "predicate",
	"Interaction":          "interaction",
	"Metaclass":            "metaclass",
	"DataType":             "datatype",
}

// KerMLClassifierConformanceBaseFQNs names the library types a KerML type of the metaclass conforms to
// by its kind (KerML 1.1 §8.4.2 checkTypeSpecialization); conformance, not the implied Subclassification.
func (m *Model) KerMLClassifierConformanceBaseFQNs(metaclass string) []string {
	keyword, ok := impliedKerMLClassifierKeywords[metaclass]
	if !ok {
		return nil
	}
	bases := []string{implicitKerMLBases[keyword]}
	if base, ok := implicitKerMLBehaviorBases[keyword]; ok {
		bases = append(bases, base)
	}
	return bases
}

// implicitKerMLFeatureBases maps a KerML feature keyword to the base feature
// every feature of that kind subsets (KerML 1.1 §8.4.2).
var implicitKerMLFeatureBases = map[string]string{
	"":            baseUsageFQN, // a member declared with no kind keyword (`end a;`) is a feature
	"type":        baseUsageFQN,
	"classifier":  baseUsageFQN,
	"feature":     baseUsageFQN,
	"class":       occurrencesFQN,
	"struct":      objectsFQN,
	"datatype":    dataValuesFQN,
	"assoc":       linksFQN,
	"association": linksFQN,
	assocStructKw: linkObjectsFQN,
	"connector":   linksFQN,
	"binding":     "Links::selfLinks",
	"bind":        "Links::selfLinks",
	"succession":  "Occurrences::happensBeforeLinks",
	"behavior":    performancesFQN,
	"step":        performancesFQN,
	"function":    evaluationsFQN,
	"expr":        evaluationsFQN,
	"predicate":   booleanEvaluationsFQN,
	"bool":        booleanEvaluationsFQN,
	"inv":         "Performances::trueEvaluations",
	"interaction": performancesFQN,
	"flow":        "Transfers::transfers",
	"metadata":    "Metaobjects::metaobjects",
	"metaclass":   objectsFQN, // a Metaclass is a Structure; only a MetadataFeature subsets metaobjects
}

// KindBaseFQNs returns the standard-library bases every declaration of sym's
// kind conforms to, implicitly or through its declared chain: one for most
// kinds, an association and a behavior base for an interaction.
func (m *Model) KindBaseFQNs(sym *symbols.Symbol, isKerML bool) []string {
	return m.kindBaseDefinitionFQNs(sym, isKerML)
}

// ImpliedBaseFQNs returns standard-library bases implied by an AST-backed
// declaration when its semantic symbol is unavailable.
func (m *Model) ImpliedBaseFQNs(node ast.Node, kind source.Kind) []string {
	var bases []string
	switch declaration := node.(type) {
	case *ast.Usage:
		if kind == source.KindKerML {
			if base, ok := implicitKerMLBases[declaration.Keyword]; ok {
				bases = append(bases, base)
			}
			if base, ok := implicitKerMLBehaviorBases[declaration.Keyword]; ok {
				bases = append(bases, base)
			}
			break
		}
		if base, ok := implicitUsageBases[declaration.Kind]; ok {
			bases = append(bases, base)
		}
	case *ast.Definition:
		if kind == source.KindKerML {
			if base, ok := implicitKerMLBases[declaration.Keyword]; ok {
				bases = append(bases, base)
			}
			if base, ok := implicitKerMLBehaviorBases[declaration.Keyword]; ok {
				bases = append(bases, base)
			}
			break
		}
		if declaration.IsIndividual {
			bases = append(bases, lifeFQN)
		} else if base, ok := implicitDefinitionBases[declaration.Kind]; ok {
			bases = append(bases, base)
		}
	case *ast.SubstateMember:
		if base, ok := implicitUsageBases[ast.UsageState]; ok {
			bases = append(bases, base)
		}
	case *ast.TransitionMember:
		if base, ok := implicitUsageBases[ast.UsageTransition]; ok {
			bases = append(bases, base)
		}
	}
	return slices.Compact(bases)
}

// ImpliedExpressionBaseFQN returns the evaluations feature an expression of the
// given metaclass implicitly subsets, if it is an expression metaclass.
func (m *Model) ImpliedExpressionBaseFQN(metaclass string) (string, bool) {
	fqn, ok := impliedExpressionBases[metaclass]
	return fqn, ok
}

// ImpliedBaseFQNsForMetaclass returns standard-library bases implied by a
// graph element's metaclass when its semantic symbol is unavailable.
func (m *Model) ImpliedBaseFQNsForMetaclass(metaclass string, kind source.Kind) []string {
	if base, ok := impliedMultiplicityBases[metaclass]; ok {
		return []string{base}
	}
	if (metaclass == "ReferenceUsage" || metaclass == "Usage") && kind != source.KindKerML {
		// A reference usage has no kind base: it subsets only Base::things (SysML v2 §7.6.2).
		return []string{baseUsageFQN}
	}
	if fqn, ok := impliedExpressionBases[metaclass]; ok {
		return []string{fqn}
	}
	if base, ok := impliedNodeUsageBases[metaclass]; ok && kind != source.KindKerML {
		return []string{base}
	}
	if usageKind, ok := impliedUsageKinds[metaclass]; ok {
		return m.ImpliedBaseFQNs(&ast.Usage{Kind: usageKind}, kind)
	}
	if definitionKind, ok := impliedDefinitionKinds[metaclass]; ok {
		return m.ImpliedBaseFQNs(&ast.Definition{Kind: definitionKind}, kind)
	}
	return nil
}

// impliedDefinitionKinds maps the SysML definition metaclasses to the
// declaration kind whose implied base implicitDefinitionBases records.
var impliedDefinitionKinds = map[string]ast.DefinitionKind{
	"ActionDefinition":           ast.DefAction,
	"AllocationDefinition":       ast.DefAllocation,
	"AnalysisCaseDefinition":     ast.DefAnalysisCase,
	"AttributeDefinition":        ast.DefAttribute,
	"CalculationDefinition":      ast.DefCalc,
	"CaseDefinition":             ast.DefCase,
	"ConcernDefinition":          ast.DefConcern,
	"ConnectionDefinition":       ast.DefConnection,
	"ConstraintDefinition":       ast.DefConstraint,
	"EnumerationDefinition":      ast.DefEnumeration,
	"FlowDefinition":             ast.DefFlow,
	"InterfaceDefinition":        ast.DefInterface,
	"ItemDefinition":             ast.DefItem,
	"MetadataDefinition":         ast.DefMetadata,
	"OccurrenceDefinition":       ast.DefOccurrence,
	"PartDefinition":             ast.DefPart,
	"PortDefinition":             ast.DefPort,
	"RenderingDefinition":        ast.DefRendering,
	"RequirementDefinition":      ast.DefRequirement,
	"StateDefinition":            ast.DefState,
	"UseCaseDefinition":          ast.DefUseCase,
	"VerificationCaseDefinition": ast.DefVerificationCase,
	"ViewDefinition":             ast.DefView,
	"ViewpointDefinition":        ast.DefViewpoint,
}

// impliedMultiplicityBases is the base every Multiplicity subsets by its metaclass alone
// (KerML 1.1 §8.3.3.1.9); an individual OccurrenceDefinition's subsets Base::zeroOrOne
// instead (SysML v2 §8.3.9.3), which only its symbol tells (MultiplicityBaseFQN).
var impliedMultiplicityBases = map[string]string{
	"Multiplicity":      naturalsFQN,
	"MultiplicityRange": naturalsFQN,
}

// impliedNodeUsageBases are the bases a usage metaclass of its own subsets in
// place of its kind's, as usageBaseFeatureFQN reads them off the notation.
var impliedNodeUsageBases = map[string]string{
	"AcceptActionUsage":    acceptActionsFQN,
	"SendActionUsage":      sendActionsFQN,
	"SuccessionFlowUsage":  "Flows::successionFlows",
	"TerminateActionUsage": "Actions::terminateActions",
}

var impliedUsageKinds = map[string]ast.UsageKind{
	"AcceptActionUsage":       ast.UsageAction,
	"ActionUsage":             ast.UsageAction,
	"AssignmentActionUsage":   ast.UsageAction,
	"AllocationUsage":         ast.UsageAllocation,
	"AnalysisCaseUsage":       ast.UsageAnalysisCase,
	"AttributeUsage":          ast.UsageAttribute,
	"BindingConnectorAsUsage": ast.UsageBinding,
	"CalculationUsage":        ast.UsageCalc,
	"CaseUsage":               ast.UsageCase,
	"ConcernUsage":            ast.UsageConcern,
	"ConnectionUsage":         ast.UsageConnection,
	"ConstraintUsage":         ast.UsageConstraint,
	"EnumerationUsage":        ast.UsageEnumeration,
	"FlowUsage":               ast.UsageFlow,
	"ForLoopActionUsage":      ast.UsageAction,
	"IfActionUsage":           ast.UsageAction,
	"IndividualUsage":         ast.UsageIndividual,
	"InterfaceUsage":          ast.UsageInterface,
	"InteractionUsage":        ast.UsageInteraction,
	"ItemUsage":               ast.UsageItem,
	"MetadataUsage":           ast.UsageMetadata,
	"OccurrenceUsage":         ast.UsageOccurrence,
	"PartUsage":               ast.UsagePart,
	"PortUsage":               ast.UsagePort,
	"RenderingUsage":          ast.UsageRendering,
	"RequirementUsage":        ast.UsageRequirement,
	"StateUsage":              ast.UsageState,
	"Step":                    ast.UsageStep,
	"SuccessionAsUsage":       ast.UsageSuccession,
	"SuccessionFlowUsage":     ast.UsageFlow,
	"TerminateActionUsage":    ast.UsageAction,
	"TransitionUsage":         ast.UsageTransition,
	"WhileLoopActionUsage":    ast.UsageAction,
	"UseCaseUsage":            ast.UsageUseCase,
	"VerificationCaseUsage":   ast.UsageVerificationCase,
	"ViewUsage":               ast.UsageView,
	"ViewpointUsage":          ast.UsageViewpoint,
}

// DeclaresKerMLClassifier reports whether sym is a KerML classifier declaration
// the symbol table records as a usage, such as `datatype D;` or `function F;`.
func (m *Model) DeclaresKerMLClassifier(sym *symbols.Symbol) bool {
	if sym == nil || !m.isKerMLDoc(sym) {
		return false
	}
	if _, usage := sym.UsageKind(); !usage {
		return false
	}
	_, ok := implicitKerMLBases[sym.Keyword()]
	return ok
}

// FeatureBaseFQN returns the standard-library base feature a feature declaration
// or usage kind subsets when it declares none.
func (m *Model) FeatureBaseFQN(sym *symbols.Symbol) (string, bool) {
	if sym == nil {
		return "", false
	}
	if fqn, ok := m.MultiplicityBaseFQN(sym); ok {
		return fqn, true
	}
	if typed, ok := m.declaredTypeFeatureBase(sym); ok {
		return typed, true
	}
	if !m.isKerMLDoc(sym) {
		if fqn, ok := m.usageBaseFeatureFQN(sym); ok {
			return fqn, true
		}
		if usage, ok := sym.Decl.(*ast.Usage); !ok || usage.IsIndividual {
			return "", false
		}
		// A usage of no particular kind still subsets the base feature every
		// usage does, which is what types it (SysML v2 §7.3.2).
		return baseUsageFQN, true
	}
	return m.kermlFeatureBaseFQN(sym)
}

// kermlFeatureBaseFQN returns the base feature a KerML feature declaration
// subsets by its keyword, taking the binary base when it has two ends.
func (m *Model) kermlFeatureBaseFQN(sym *symbols.Symbol) (string, bool) {
	keyword := keywordOf(sym)
	if fqn, ok := implicitKerMLBinaryFeatureBases[keyword]; ok && m.declaredEndCount(sym) == 2 {
		return fqn, true
	}
	fqn, ok := implicitKerMLFeatureBases[keyword]
	return fqn, ok
}

// RelationshipTarget resolves the element rel names from sym's scope.
func (m *Model) RelationshipTarget(sym *symbols.Symbol, rel *ast.Relationship) *symbols.Symbol {
	return m.relationshipTarget(sym, rel)
}

func (m *Model) kindBaseFQNs(sym *symbols.Symbol, isKerML bool) []string {
	fqn, ok := m.kindBaseFQN(sym, isKerML)
	if !ok {
		return nil
	}
	out := []string{fqn}
	if isKerML {
		if behavior, ok := implicitKerMLBehaviorBases[keywordOf(sym)]; ok {
			out = append(out, behavior)
		}
	} else if def, ok := sym.Decl.(*ast.Definition); ok && def.IsIndividual && fqn != lifeFQN {
		// An individual definition is a Life beside what its kind makes it
		// (SysML v2 §8.4 Table 31, checkOccurrenceDefinitionIndividualSpecialization).
		out = append(out, lifeFQN)
	}
	return out
}

// kindBaseDefinitionFQNs returns definition qualified names for sym's implicit
// kind bases, deriving definitions from feature bases when necessary.
func (m *Model) kindBaseDefinitionFQNs(sym *symbols.Symbol, isKerML bool) []string {
	names := m.kindBaseFQNs(sym, isKerML)
	if m.resolver == nil || m.resolver.Index() == nil {
		return names
	}
	var out []string
	for _, fqn := range names {
		found := false
		for _, base := range m.resolver.Index().LookupLibrary(fqn) {
			if base == nil {
				continue
			}
			found = true
			if base.IsFeature() {
				for _, typ := range m.baseFeatureTypes(base) {
					if typ != nil {
						out = append(out, m.resolver.Index().GetFQN(typ))
					}
				}
			} else {
				out = append(out, fqn)
			}
			break
		}
		if !found {
			out = append(out, fqn)
		}
	}
	return out
}

// kindBaseFQN returns the base a declaration of sym's kind specializes for the
// kind itself; kindBaseFQNs adds the further bases a kind with two facets has.
// A KerML association is binary by its effective ends, a SysML connection,
// interface or flow by its owned ones (KerML 1.1 §7.4.8, SysML v2 §7.13.2, §7.14.2).
func (m *Model) kindBaseFQN(sym *symbols.Symbol, isKerML bool) (string, bool) {
	if transitionSuccessionPart(sym) {
		// The succession a transition owns shares its declaration and is a succession all the same.
		fqn, ok := implicitUsageBases[ast.UsageSuccession]
		return fqn, ok
	}
	if sym == nil {
		return "", false
	}
	switch d := sym.Decl.(type) {
	case *ast.Usage:
		return m.usageKindBaseFQN(sym, d, isKerML)
	case *ast.Definition:
		return m.definitionKindBaseFQN(sym, d, isKerML)
	case *ast.SubstateMember:
		// `state s;` in a state body: a bodyless, always-untyped state usage.
		fqn, ok := implicitUsageBases[ast.UsageState]
		return fqn, ok
	case *ast.TransitionMember:
		// A textual transition is a TransitionUsage (SysML v2 §7.19.2), so it
		// gets the same base as `transition` written as a usage.
		fqn, ok := implicitUsageBases[ast.UsageTransition]
		return fqn, ok
	case *ast.SuccessionEdge:
		// A state body's `then x;` after a state is a TargetTransitionUsage (SysML.xtext:1866).
		if sym.DeclaresTransition() {
			fqn, ok := implicitUsageBases[ast.UsageTransition]
			return fqn, ok
		}
	case *ast.AssumeMember, *ast.RequireMember:
		// An assume/require member owns a ConstraintUsage (SysML v2
		// RequirementConstraintUsage), so it takes a constraint's base.
		fqn, ok := implicitUsageBases[ast.UsageConstraint]
		return fqn, ok
	// A control node is the action usage of its ControlAction (SysML v2 §8.3.17).
	case *ast.ForkNode:
		return forksFQN, true
	case *ast.JoinNode:
		return joinsFQN, true
	case *ast.MergeNode:
		return mergesFQN, true
	case *ast.DecisionNode:
		return decisionsFQN, true
	case *ast.SendStatement:
		return sendActionsFQN, true
	}
	if sym.Expr != nil && sym.Kind == symbols.SymbolExpression && assignmentTargetLinks(sym) == nil {
		fqn, ok := impliedExpressionBases[expressionMetaclassName(sym.Decl)]
		return fqn, ok
	}
	return "", false
}

// kerMLKindBaseFQN is the base of a KerML declaration written with keyword: the
// binary one when sym declares two ends.
func (m *Model) kerMLKindBaseFQN(sym *symbols.Symbol, keyword string) (string, bool) {
	if fqn, ok := implicitKerMLBinaryBases[keyword]; ok && m.declaredEndCount(sym) == 2 {
		return fqn, true
	}
	fqn, ok := implicitKerMLBases[keyword]
	return fqn, ok
}

// usageKindBaseFQN is kindBaseFQN for a usage.
func (m *Model) usageKindBaseFQN(sym *symbols.Symbol, d *ast.Usage, isKerML bool) (string, bool) {
	if isKerML {
		return m.kerMLKindBaseFQN(sym, d.Keyword)
	}
	// A usage with no kind keyword (`ref x`, `x;`, `#M x`) is a reference or plain
	// usage typed by Anything, not an attribute's DataValue (SysML v2 §7.6.2).
	if d.Keyword == "" && d.Kind == ast.UsageAttribute {
		return anythingFQN, true
	}
	// A bare `variant x;` is a ReferenceUsage of what it refers to, of no kind of its own.
	if d.IsVariantReference() {
		return "", false
	}
	if fqn, ok := m.usageBaseFeatureFQN(sym); ok {
		return fqn, true
	}
	fqn, ok := implicitUsageBases[d.Kind]
	return fqn, ok
}

// definitionKindBaseFQN is kindBaseFQN for a definition.
func (m *Model) definitionKindBaseFQN(sym *symbols.Symbol, d *ast.Definition, isKerML bool) (string, bool) {
	if isKerML {
		return m.kerMLKindBaseFQN(sym, d.Keyword)
	}
	if len(m.ownedEnds(sym)) == 2 {
		switch d.Kind {
		case ast.DefConnection:
			return "Connections::BinaryConnection", true
		case ast.DefInterface:
			return "Interfaces::BinaryInterface", true
		case ast.DefFlow:
			return "Flows::Message", true
		}
	}
	fqn, ok := implicitDefinitionBases[d.Kind]
	return fqn, ok
}

// TransitionAccepterFQN is the feature the accept a transition's trigger declares subsets (SysML 8.3.17.2).
const TransitionAccepterFQN = "Actions::TransitionAction::accepter"

// usageBaseFeatureFQN returns the SysML base feature selected by a usage kind,
// or false when the kind has no feature base or names a definition instead.
func (m *Model) usageBaseFeatureFQN(sym *symbols.Symbol) (string, bool) {
	if sym == nil || m.isKerMLDoc(sym) {
		return "", false
	}
	if transitionSuccessionPart(sym) {
		fqn, ok := implicitUsageBases[ast.UsageSuccession]
		return fqn, ok
	}
	if sym.Expr != nil && sym.Expr.Role == symbols.ExpressionTriggerAction {
		// checkAcceptActionUsageTriggerActionSpecialization (SysML 8.3.17.2).
		return TransitionAccepterFQN, true
	}
	switch d := sym.Decl.(type) {
	case *ast.Usage:
		// A usage with no kind keyword is a reference or plain usage, subsetting
		// only Base::things, not an attribute's dataValues (SysML v2 §7.6.2).
		if d.Keyword == "" && d.Kind == ast.UsageAttribute {
			return "", false
		}
		// A bare `variant x;` is a ReferenceUsage, which no kind's specialization constraint holds of.
		if d.IsVariantReference() {
			return "", false
		}
		if len(m.ownedEnds(sym)) == 2 {
			switch d.Kind {
			case ast.UsageConnection:
				return "Connections::binaryConnections", true
			case ast.UsageInterface:
				return "Interfaces::binaryInterfaces", true
			}
		}
		// Every flow usage subsets messages; one with owned ends subsets flows
		// (SysML v2 §8.4 checkFlowUsageSpecialization, checkFlowUsageFlowSpecialization).
		if d.Kind == ast.UsageFlow {
			switch {
			case d.IsSuccessionFlow():
				return "Flows::successionFlows", true
			case m.FlowOwnsNoEnds(sym):
				return MessagesFQN, true
			}
			return flowsFQN, true
		}
		if fqn, ok := usageRoleBaseFQN(d); ok {
			return fqn, true
		}
		fqn, ok := implicitUsageBases[d.Kind]
		if !ok {
			return "", false
		}
		// An individual occurrence is typed by Life yet remains an occurrence
		// usage, subsetting occurrences (SysML v2 §8.3.9.4).
		if fqn == lifeFQN {
			return implicitUsageBases[ast.UsageOccurrence], true
		}
		return fqn, true
	case *ast.PrefixMetadata:
		// A prefix is a MetadataUsage like the keyword form (SysML 8.3.25 checkMetadataUsageSpecialization).
		fqn, ok := implicitUsageBases[ast.UsageMetadata]
		return fqn, ok
	case *ast.SubstateMember:
		fqn, ok := implicitUsageBases[ast.UsageState]
		return fqn, ok
	case *ast.TransitionMember:
		fqn, ok := implicitUsageBases[ast.UsageTransition]
		return fqn, ok
	case *ast.AssumeMember, *ast.RequireMember:
		fqn, ok := implicitUsageBases[ast.UsageConstraint]
		return fqn, ok
	case *ast.SendStatement:
		return sendActionsFQN, true
	case *ast.AssignmentActionNode, *ast.IfActionNode, *ast.WhileLoopActionNode:
		if IsLoopVariable(sym) || isLoopBody(sym) {
			return "", false
		}
		fqn := controlBaseFQNs[controlFormOf(d)]
		return fqn, fqn != ""
	case *ast.ForkNode:
		return forksFQN, true
	case *ast.JoinNode:
		return joinsFQN, true
	case *ast.MergeNode:
		return mergesFQN, true
	case *ast.DecisionNode:
		return decisionsFQN, true
	default:
		return "", false
	}
}

// usageRoleBaseFQN is the base feature a usage's role picks ahead of its kind's
// (SysML v2 §8.4 checkAccept/Send/TerminateActionUsage, AssertConstraintUsage, SatisfyRequirementUsage).
// isSendNode reports an action node written as a send statement (`action a send x to y;`).
func isSendNode(d *ast.Usage) bool {
	_, ok := symbols.ActionNodeStatementOf(d).(*ast.SendStatement)
	return d.IsActionNode && ok
}

func usageRoleBaseFQN(d *ast.Usage) (string, bool) {
	switch d.Kind {
	case ast.UsageAction:
		switch {
		case d.IsTerminate:
			return "Actions::terminateActions", true
		case hasAcceptPayload(d):
			return acceptActionsFQN, true
		case isSendNode(d):
			return sendActionsFQN, true
		}
		if fqn := controlBaseFQNs[controlFormOf(d)]; fqn != "" {
			return fqn, true
		}
	case ast.UsageConstraint:
		if d.PrefixKeyword == "assert" || d.Keyword == "assert" {
			if d.IsNegated {
				return "Constraints::negatedConstraintChecks", true
			}
			return "Constraints::assertedConstraintChecks", true
		}
	case ast.UsageSatisfy:
		if d.IsVerifiedRequirement() {
			return implicitUsageBases[ast.UsageRequirement], true
		}
		if d.IsNegated {
			return "Requirements::notSatisfiedRequirementChecks", true
		}
		return "Requirements::satisfiedRequirementChecks", true
	}
	return "", false
}

// DeclaredInKerML reports whether sym is declared by a KerML document (see isKerMLDoc).
func (m *Model) DeclaredInKerML(sym *symbols.Symbol) bool {
	return m != nil && sym != nil && m.isKerMLDoc(sym)
}

// isKerMLDoc reports whether sym is declared by a KerML document, as recorded
// by the index rather than inferred from the document name.
func (m *Model) isKerMLDoc(sym *symbols.Symbol) bool {
	return m.isKerMLDocName(sym.DocName)
}

// isKerMLDocName reports whether doc is a KerML document: by its recorded kind,
// or by what it declares when it has none.
func (m *Model) isKerMLDocName(doc string) bool {
	if m.resolver == nil || m.resolver.Index() == nil {
		return false
	}
	switch m.resolver.Index().DocumentKind(doc) {
	case source.KindKerML:
		return true
	case source.KindUnknown:
		return m.declaresKerML(doc)
	}
	return false
}

// declaresKerML reports whether a document of no recorded kind is KerML text:
// it declares what only KerML's keywords spell (`class`, `function`, …) and
// nothing SysML alone spells (`part`, `requirement`, …); mixed text reads as SysML.
func (m *Model) declaresKerML(doc string) bool {
	if kerml, ok := m.kermlDocs[doc]; ok {
		return kerml
	}
	kerml, sysml := scopeDeclares(m.resolver.Index().DocumentRoot(doc))
	m.kermlDocs[doc] = kerml && !sysml
	return m.kermlDocs[doc]
}

// scopeDeclares reports whether scope declares a KerML-only and a SysML-only element.
func scopeDeclares(scope *symbols.Scope) (kerml, sysml bool) {
	if scope == nil {
		return false, false
	}
	for _, members := range [][]*symbols.Symbol{scope.AllMembers(), scope.AnonymousMembers()} {
		for _, sym := range members {
			kerml = kerml || kermlKeyword(keywordOf(sym))
			sysml = sysml || sysmlDeclaration(sym)
		}
	}
	for _, child := range scope.Children() {
		k, s := scopeDeclares(child)
		kerml, sysml = kerml || k, sysml || s
	}
	return kerml, sysml
}

// kermlKeyword reports a declaration keyword KerML alone spells.
func kermlKeyword(keyword string) bool {
	_, base := implicitKerMLBases[keyword]
	_, behavior := implicitKerMLBehaviorBases[keyword]
	return base || behavior
}

// sysmlDeclaration reports a usage or definition of a kind SysML alone spells.
func sysmlDeclaration(sym *symbols.Symbol) bool {
	switch d := sym.Decl.(type) {
	case *ast.Usage:
		_, sysml := implicitUsageBases[d.Kind]
		_, feature := implicitKerMLFeatureBases[d.Keyword]
		return sysml && !feature && !kermlKeyword(d.Keyword)
	case *ast.Definition:
		_, sysml := implicitDefinitionBases[d.Kind]
		return sysml && !kermlKeyword(d.Keyword)
	}
	return false
}

// implicitBases returns the stdlib definitions sym is implicitly typed by, or nil when sym
// is not a declaration of a kind with a known base; memoized once the chains it reads settle.
func (m *Model) implicitBases(sym *symbols.Symbol) []*symbols.Symbol {
	if m.resolver == nil || m.resolver.Index() == nil {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.implicitBase[sym]; ok {
		return cached
	}
	m.resolver.Enter()
	out := m.computeImplicitBases(sym)
	if m.resolver.Leave() {
		journal(m, m.implicitBase, sym, sym.Decl)
		m.implicitBase[sym] = out
	}
	return out
}

// ImplicitBases returns the implicit base types and features for sym.
func (m *Model) ImplicitBases(sym *symbols.Symbol) []*symbols.Symbol {
	if m == nil || sym == nil {
		return nil
	}
	return m.implicitBases(sym)
}

// KindBases returns the stdlib definitions sym's kind types it by where no declared chain reaches them.
func (m *Model) KindBases(sym *symbols.Symbol) []*symbols.Symbol {
	if m == nil || sym == nil || m.resolver == nil || m.resolver.Index() == nil || declaresConjugation(sym) {
		return nil
	}
	var out []*symbols.Symbol
	for _, fqn := range m.kindBaseDefinitionFQNs(sym, m.isKerMLDoc(sym)) {
		for _, base := range m.resolver.Index().LookupLibrary(fqn) {
			if base != nil && base != sym {
				out = append(out, base)
				break
			}
		}
	}
	return out
}

// computeImplicitBases derives implicitBases' answer.
func (m *Model) computeImplicitBases(sym *symbols.Symbol) []*symbols.Symbol {
	// A conjugated type takes its supertypes from what it conjugates rather than
	// from an implicit specialization of its kind's base (KerML §8.3.3.1.1).
	if declaresConjugation(sym) {
		return nil
	}
	var out []*symbols.Symbol
	for _, fqn := range m.kindBaseDefinitionFQNs(sym, m.isKerMLDoc(sym)) {
		// A declaration keeps its kind's base unless a declared chain already
		// reaches it — the same rule for a usage and in either language (KerML §8.4.2).
		if m.declaredGeneralizationReaches(sym, fqn, nil) {
			continue
		}
		for _, base := range m.resolver.Index().LookupLibrary(fqn) {
			if base != nil && base != sym {
				out = append(out, base)
				break
			}
		}
	}
	return out
}

// baseFeatureTypes returns the most specific definition types a feature and the bases it
// subsets supply, first seen first; memoized once settled and shared, so not to be edited.
func (m *Model) baseFeatureTypes(base *symbols.Symbol) []*symbols.Symbol {
	if base == nil {
		return nil
	}
	defer m.own(base).LeaveDoc()
	if cached, ok := m.featureBaseTypes[base]; ok {
		return cached
	}
	m.resolver.Enter()
	out := m.computeBaseFeatureTypes(base, nil)
	if m.resolver.Leave() {
		journal(m, m.featureBaseTypes, base, base.Decl)
		m.featureBaseTypes[base] = out
	}
	return out
}

// computeBaseFeatureTypes derives baseFeatureTypes' answer; visiting holds the
// features on the walk, so a subsetting cycle ends it.
func (m *Model) computeBaseFeatureTypes(base *symbols.Symbol, visiting map[*symbols.Symbol]bool) []*symbols.Symbol {
	if base == nil {
		return nil
	}
	if visiting == nil {
		visiting = make(map[*symbols.Symbol]bool)
	}
	if visiting[base] {
		return nil
	}
	visiting[base] = true
	defer delete(visiting, base)

	var types, features []*symbols.Symbol
	for _, sup := range m.DirectSupertypes(base) {
		if sup.IsFeature() {
			features = append(features, sup)
		} else {
			types = append(types, sup)
		}
	}
	for _, feature := range features {
		types = append(types, m.computeBaseFeatureTypes(feature, visiting)...)
	}

	var out []*symbols.Symbol
	for _, typ := range types {
		if typ == nil || slices.Contains(out, typ) {
			continue
		}
		out = append(out, typ)
	}
	pruned := out[:0]
	for i, typ := range out {
		redundant := false
		for j, other := range out {
			if i == j {
				continue
			}
			if m.Conforms(other, typ) && !m.Conforms(typ, other) {
				redundant = true
				break
			}
		}
		if !redundant {
			pruned = append(pruned, typ)
		}
	}
	return pruned
}

// declaresConjugation reports whether sym conjugates a type.
func declaresConjugation(sym *symbols.Symbol) bool {
	for _, rel := range RelationshipsOf(sym) {
		if rel != nil && rel.Conjugated {
			return true
		}
	}
	return false
}

func (m *Model) declaredGeneralizationReaches(sym *symbols.Symbol, want string, visiting map[*symbols.Symbol]bool) bool {
	if sym == nil {
		return false
	}
	if visiting == nil {
		visiting = make(map[*symbols.Symbol]bool)
	}
	if visiting[sym] {
		return false
	}
	visiting[sym] = true
	defer delete(visiting, sym)

	// A semantic metadata keyword specializes its baseType as a declared
	// generalization would (SysML v2 §7.27.3), so it displaces the base too.
	var targets []*symbols.Symbol
	for _, rel := range RelationshipsOf(sym) {
		if rel != nil && Generalizes(sym, rel.Kind) {
			targets = append(targets, m.relationshipTarget(sym, rel))
		}
	}
	targets = append(targets, m.semanticMetadataBases(sym)...)
	if sub := m.SubsettedMultiplicity(sym); sub != nil {
		targets = append(targets, sub)
	}
	for _, target := range targets {
		// A declaration on the path back to itself is a cycle, not a path to
		// the base, so it does not displace the implicit one.
		if target == nil || target == sym || visiting[target] {
			continue
		}
		sameBase := m.resolver.Index() != nil && symbols.HasFQN(target, want)
		if !sameBase && !visiting[target] {
			// A declaration conforms to its kind's base whether the edge is
			// declared or implicit, so reaching one of the same kind suffices —
			// except back through a cycle, which reaches nothing new, or a
			// conjugated one, whose supertypes come from what it conjugates.
			if (slices.Contains(m.kindBaseFQNs(target, m.isKerMLDoc(target)), want) ||
				slices.Contains(m.kindBaseDefinitionFQNs(target, m.isKerMLDoc(target)), want) ||
				m.multiplicityBaseIs(target, want)) &&
				!declaresConjugation(target) && !m.declaredReaches(target, sym) {
				sameBase = true
			}
		}
		if sameBase || m.declaredGeneralizationReaches(target, want, visiting) {
			return true
		}
	}
	return false
}

// declaredReaches reports whether want is on from's declared generalization
// chain: a cycle, when asked of a type's own supertype.
func (m *Model) declaredReaches(from, want *symbols.Symbol) bool {
	var visited reachSet
	return m.declaredReachesFrom(from, want, &visited)
}

// declaredReachesFrom is declaredReaches over the declarations visited has not seen.
func (m *Model) declaredReachesFrom(from, want *symbols.Symbol, visited *reachSet) bool {
	if from == nil || want == nil || !visited.add(from) {
		return false
	}
	var few [4]*symbols.Symbol
	targets := few[:0]
	for _, rel := range RelationshipsOf(from) {
		if rel != nil && Generalizes(from, rel.Kind) {
			targets = append(targets, m.relationshipTarget(from, rel))
		}
	}
	if sub := m.SubsettedMultiplicity(from); sub != nil {
		targets = append(targets, sub)
	}
	for _, target := range targets {
		if target == want || m.declaredReachesFrom(target, want, visited) {
			return true
		}
	}
	return false
}

// reachSet is the declarations a declaredReaches walk has visited: the first
// few held in place, so a short chain allocates nothing, the rest in a map.
type reachSet struct {
	few  [32]*symbols.Symbol
	n    int
	more map[*symbols.Symbol]bool
}

// add records sym as visited and reports whether it was not already.
func (s *reachSet) add(sym *symbols.Symbol) bool {
	if slices.Contains(s.few[:s.n], sym) || s.more[sym] {
		return false
	}
	if s.n < len(s.few) {
		s.few[s.n] = sym
		s.n++
		return true
	}
	if s.more == nil {
		s.more = make(map[*symbols.Symbol]bool)
	}
	s.more[sym] = true
	return true
}

// baseUsageFQN is the most general base usage every usage element subsets,
// directly or indirectly (SysML v2 §7.6, [KerML, 8.4.2]). Its only member is
// `that`, the featuring instance of a usage's value, so subsetting it is what
// makes an unqualified `that` resolve inside a usage body.
const baseUsageFQN = "Base::things"

// The library features several kinds of element subset by default.
const (
	occurrencesFQN        = "Occurrences::occurrences"
	objectsFQN            = "Objects::objects"
	booleanEvaluationsFQN = "Performances::booleanEvaluations"
)

// isKerMLTypeDecl reports whether sym declares a KerML type rather than a
// feature — `class`, `struct`, `assoc`, `behavior`, `predicate`, `interaction`,
// `datatype`, `function`, `metaclass` — which the parser may record as a usage
// node (KerML §8.3).
func isKerMLTypeDecl(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Kind == symbols.SymbolKerMLType || sym.Kind == symbols.SymbolMetaclass {
		return true
	}
	// A `datatype` or `function` is a type too, whatever kind the builder files
	// it under (KerML 1.1 §8.3.2, §9.2.9).
	_, ok := implicitKerMLBases[sym.Keyword()]
	return ok
}

// implicitKerMLFeatureBase returns the base feature a KerML feature declaration
// implicitly subsets (KerML §8.4.2), an implied general of the feature.
func (m *Model) implicitKerMLFeatureBase(sym *symbols.Symbol) *symbols.Symbol {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || m.resolver == nil || m.resolver.Index() == nil || !m.isKerMLDoc(sym) {
		return nil
	}
	// Only a feature subsets a base feature; a type specializes a base type.
	if isKerMLTypeDecl(sym) {
		return nil
	}
	return m.kindBaseSymbol(m.kermlBase, sym, func() *symbols.Symbol { return m.computeImplicitKerMLFeatureBase(sym, usage) })
}

// computeImplicitKerMLFeatureBase derives implicitKerMLFeatureBase for a KerML feature.
func (m *Model) computeImplicitKerMLFeatureBase(sym *symbols.Symbol, usage *ast.Usage) *symbols.Symbol {
	fqn, ok := implicitKerMLFeatureBases[usage.Keyword]
	// A typed feature subsets the base of its type's kind unless its own kind's base reaches it:
	// a step typed by a class is still a performance (KerML 8.3.4.6.3 checkStepSpecialization).
	if typed, tok := m.declaredTypeFeatureBase(sym); tok && !(ok && m.libraryFeatureReaches(fqn, typed)) {
		fqn, ok = typed, true
	}
	if binary, bok := implicitKerMLBinaryFeatureBases[usage.Keyword]; bok && m.declaredEndCount(sym) == 2 {
		if fqn == linkObjectsFQN {
			// A binary connector for an association structure is a binary link object (KerML 1.1 §8.4.4.6).
			binary = "Objects::binaryLinkObjects"
		}
		fqn, ok = binary, true
	}
	switch {
	case usage.IsSuccessionFlow():
		fqn, ok = "Transfers::flowTransfersBefore", true
	case usage.Keyword == "flow" && m.flowDeclaresEnds(sym, usage):
		fqn, ok = "Transfers::flowTransfers", true
	}
	if !ok {
		return nil
	}
	return m.undeclaredLibraryBase(sym, fqn)
}

// implicitKerMLStepBase returns Performances::performances for a KerML step whose type's base is
// apart from it: one typed by a structure is an object and a performance (KerML 8.3.4.6.3).
func (m *Model) implicitKerMLStepBase(sym *symbols.Symbol) *symbols.Symbol {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || usage.Keyword != "step" || m.resolver == nil || m.resolver.Index() == nil || !m.isKerMLDoc(sym) {
		return nil
	}
	return m.kindBaseSymbol(m.kermlStepBase, sym, func() *symbols.Symbol {
		typed, tok := m.declaredTypeFeatureBase(sym)
		if !tok || typed == performancesFQN || m.libraryFeatureReaches(performancesFQN, typed) || m.libraryFeatureReaches(typed, performancesFQN) {
			return nil
		}
		return m.undeclaredLibraryBase(sym, performancesFQN)
	})
}

// undeclaredLibraryBase is the library feature fqn names, nil when sym's declared chain reaches it.
func (m *Model) undeclaredLibraryBase(sym *symbols.Symbol, fqn string) *symbols.Symbol {
	if m.declaredGeneralizationReaches(sym, fqn, nil) {
		return nil
	}
	for _, base := range m.resolver.Index().LookupLibrary(fqn) {
		if base == nil || base == sym || enclosedBy(sym, base) {
			continue
		}
		return base
	}
	return nil
}

// libraryFeatureReaches reports whether the library feature from is, or its declared chain
// reaches, the library feature to.
func (m *Model) libraryFeatureReaches(from, to string) bool {
	if from == to {
		return true
	}
	for _, base := range m.resolver.Index().LookupLibrary(from) {
		if base != nil && m.declaredGeneralizationReaches(base, to, nil) {
			return true
		}
	}
	return false
}

// implicitUsageBaseFeature returns the standard-library base usage a SysML usage
// implicitly subsets (SysML v2 §7.6, e.g. §8.3.11.3 checkPartUsageSpecialization):
// an implied general beside the definition type its kind implies.
func (m *Model) implicitUsageBaseFeature(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil || m.resolver == nil || m.resolver.Index() == nil || m.isKerMLDoc(sym) {
		return nil
	}
	if declaresConjugation(sym) || m.computingUsageBase[sym] {
		return nil
	}
	return m.kindBaseSymbol(m.usageBase, sym, func() *symbols.Symbol {
		m.computingUsageBase[sym] = true
		defer delete(m.computingUsageBase, sym)
		return m.computeImplicitUsageBaseFeature(sym)
	})
}

// kindBaseSymbol memoizes one kind-base lookup of sym in table once the chains
// it reads settle, journaled against sym's declaration like its other generals.
func (m *Model) kindBaseSymbol(table map[*symbols.Symbol]*symbols.Symbol, sym *symbols.Symbol, compute func() *symbols.Symbol) *symbols.Symbol {
	defer m.own(sym).LeaveDoc()
	if cached, ok := table[sym]; ok {
		return cached
	}
	m.resolver.Enter()
	out := compute()
	if m.resolver.Leave() {
		journal(m, table, sym, sym.Decl)
		table[sym] = out
	}
	return out
}

// computeImplicitUsageBaseFeature derives implicitUsageBaseFeature for a usage.
func (m *Model) computeImplicitUsageBaseFeature(sym *symbols.Symbol) *symbols.Symbol {
	fqn, ok := m.usageBaseFeatureFQN(sym)
	if !ok {
		return nil
	}
	if fqn == "" || m.declaredGeneralizationReaches(sym, fqn, nil) {
		return nil
	}
	for _, base := range m.resolver.Index().LookupLibrary(fqn) {
		if base != nil && base != sym && !enclosedBy(sym, base) {
			return base
		}
	}
	return nil
}

// declaredTypeFeatureBase returns the base feature implied by the kind of the types sym is declared
// to have, the most specific of them wherever its type stands, if it declares one that is a KerML type.
func (m *Model) declaredTypeFeatureBase(sym *symbols.Symbol) (string, bool) {
	// A metadata feature subsets metaobjects whatever its type's kind (KerML 1.1 §8.4).
	if keywordOf(sym) == "metadata" {
		return "", false
	}
	base, found := "", false
	for _, rel := range RelationshipsOf(sym) {
		if rel == nil || rel.Kind != ast.RelTyping {
			continue
		}
		target := m.relationshipTarget(sym, rel)
		if target == nil || !isKerMLTypeDecl(target) {
			continue
		}
		fqn, ok := implicitKerMLFeatureBases[keywordOf(target)]
		if !ok {
			continue
		}
		if !found || (fqn != base && m.resolver != nil && m.resolver.Index() != nil && m.libraryFeatureReaches(fqn, base)) {
			base, found = fqn, true
		}
	}
	return base, found
}

// keywordOf returns the declaration keyword sym was written with.
func keywordOf(sym *symbols.Symbol) string {
	switch d := sym.Decl.(type) {
	case *ast.Usage:
		return d.Keyword
	case *ast.Definition:
		return d.Keyword
	}
	return ""
}

// implicitBaseUsage returns Base::things for a usage element, or nil when sym is
// not a usage, is that base usage, or is owned by it.
func (m *Model) implicitBaseUsage(sym *symbols.Symbol) *symbols.Symbol {
	if _, ok := sym.Decl.(*ast.Usage); !ok {
		return nil
	}
	// A KerML type declaration is a classifier, not a usage of one.
	if isKerMLTypeDecl(sym) {
		return nil
	}
	if m.resolver == nil || m.resolver.Index() == nil {
		return nil
	}
	return m.kindBaseSymbol(m.thingsBase, sym, func() *symbols.Symbol { return m.computeImplicitBaseUsage(sym) })
}

// computeImplicitBaseUsage derives implicitBaseUsage for a usage.
func (m *Model) computeImplicitBaseUsage(sym *symbols.Symbol) *symbols.Symbol {
	// A KerML feature typed by a kind with its own base subsets that base instead.
	if typed, ok := m.declaredTypeFeatureBase(sym); ok && typed != baseUsageFQN && m.isKerMLDoc(sym) {
		return nil
	}
	for _, base := range m.resolver.Index().LookupLibrary(baseUsageFQN) {
		if base == nil || base == sym || enclosedBy(sym, base) {
			continue
		}
		return base
	}
	return nil
}

// enclosedBy reports whether owner's own scope encloses sym.
func enclosedBy(sym, owner *symbols.Symbol) bool {
	if owner.Scope == nil {
		return false
	}
	for s := sym.OwnerScope; s != nil; s = s.Parent() {
		if s == owner.Scope {
			return true
		}
	}
	return false
}

// implicitBaseFeatures returns the library features sym implicitly subsets: the
// base feature of its kind, or Base::things when its kind names none (SysML v2
// §7.6, KerML §8.4.2). Each is an implied Subsetting, so a DirectSupertypes entry.
// declared holds the generals sym has otherwise: a chain that already reaches
// the base suppresses the edge, and any feature among them reaches Base::things.
// A conjugated feature takes its generals from what it conjugates instead.
func (m *Model) implicitBaseFeatures(sym *symbols.Symbol, declared []*symbols.Symbol) []*symbols.Symbol {
	if sym == nil || declaresConjugation(sym) {
		return nil
	}
	var out []*symbols.Symbol
	bases := append([]*symbols.Symbol{m.implicitUsageBaseFeature(sym), m.implicitKerMLFeatureBase(sym), m.implicitKerMLStepBase(sym), m.implicitMultiplicityBase(sym), m.implicitExpressionBase(sym)}, m.implicitTypedReferenceBases(sym)...)
	for _, base := range bases {
		if base != nil && base != sym && !slices.Contains(declared, base) {
			out = append(out, base)
		}
	}
	if len(out) > 0 || m.declaredChainReachesKindBase(sym) || slices.ContainsFunc(declared, (*symbols.Symbol).IsFeature) {
		return out
	}
	if base := m.implicitBaseUsage(sym); base != nil && base != sym && !slices.Contains(declared, base) {
		out = append(out, base)
	}
	return out
}

// implicitExpressionBase returns the evaluations feature an expression element subsets
// (KerML checkExpressionSpecialization and the rows of its subclasses), or nil.
func (m *Model) implicitExpressionBase(sym *symbols.Symbol) *symbols.Symbol {
	if !isExpressionSymbol(sym) || sym.Kind != symbols.SymbolExpression || assignmentTargetLinks(sym) != nil {
		// The chain Feature an assignment owns as its written target is no expression.
		return nil
	}
	fqn, ok := impliedExpressionBases[expressionMetaclassName(sym.Decl)]
	if !ok {
		return nil
	}
	return m.libraryTypeByFQN(fqn)
}

// ImpliedBaseFeatures returns the implied generals of sym that are features:
// the base usage of its kind, or Base::things when its kind names none.
func (m *Model) ImpliedBaseFeatures(sym *symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, base := range m.ImplicitGenerals(sym) {
		if base.IsFeature() {
			out = append(out, base)
		}
	}
	return out
}

// declaredChainReachesKindBase reports whether a declared specialization chain
// already reaches the base feature of sym's kind, so sym needs no implied one —
// not even Base::things, which that chain reaches too.
func (m *Model) declaredChainReachesKindBase(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.chainReachesBase[sym]; ok {
		return cached
	}
	m.resolver.Enter()
	out := m.computeDeclaredChainReachesKindBase(sym)
	if m.resolver.Leave() {
		journal(m, m.chainReachesBase, sym, sym.Decl)
		m.chainReachesBase[sym] = out
	}
	return out
}

// computeDeclaredChainReachesKindBase derives declaredChainReachesKindBase for a declaration.
func (m *Model) computeDeclaredChainReachesKindBase(sym *symbols.Symbol) bool {
	if fqn, ok := m.MultiplicityBaseFQN(sym); ok {
		return m.declaredGeneralizationReaches(sym, fqn, nil)
	}
	var fqn string
	var ok bool
	if m.isKerMLDoc(sym) {
		if fqn, ok = m.declaredTypeFeatureBase(sym); !ok {
			fqn, ok = m.kermlFeatureBaseFQN(sym)
		}
	} else {
		fqn, ok = m.usageBaseFeatureFQN(sym)
	}
	return ok && fqn != "" && m.declaredGeneralizationReaches(sym, fqn, nil)
}

// DeclaredSupertypes returns sym's direct supertypes without the generals its kind or
// its feature value implies: what a declaration states, directly or through a chain it names.
func (m *Model) DeclaredSupertypes(sym *symbols.Symbol) []*symbols.Symbol {
	implicit := m.generalsOutsideTyping(sym)
	var out []*symbols.Symbol
	for _, super := range m.DirectSupertypes(sym) {
		if !slices.Contains(implicit, super) {
			out = append(out, super)
		}
	}
	return out
}

// AllDeclaredSupertypes returns the transitive closure of DeclaredSupertypes,
// nearest first, leaving out every implied kind base along the way. The result is memoized.
func (m *Model) AllDeclaredSupertypes(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.allDeclaredSupers[sym]; ok {
		return cached
	}
	var out []*symbols.Symbol
	seen := map[*symbols.Symbol]bool{sym: true}
	queue := []*symbols.Symbol{sym}
	provisional := false
	m.resolver.Enter()
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, super := range m.DeclaredSupertypes(cur) {
			if super == nil || seen[super] {
				continue
			}
			seen[super] = true
			out = append(out, super)
			queue = append(queue, super)
		}
		provisional = provisional || m.supersUnstable(cur)
	}
	// A closure over a provisional or cut-short answer is provisional too.
	if m.resolver.Leave() && !provisional {
		journal(m, m.allDeclaredSupers, sym, sym.Decl)
		m.allDeclaredSupers[sym] = out
	}
	return out
}

// ImplicitGenerals returns the generals sym has by its kind: the direct supertypes DirectSupertypes
// ends with. A scope reached through a recursive import does not traverse them (KerML 8.2.3.5).
func (m *Model) ImplicitGenerals(sym *symbols.Symbol) []*symbols.Symbol {
	return m.impliedGeneralsOf(sym)
}

// implicitTypedReferenceBases returns the base features a SysML reference usage or an owned cross
// feature subsets for the kind of each type it has (KerML Table 9 checkFeature{DataValue,Object,Occurrence}Specialization).
func (m *Model) implicitTypedReferenceBases(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	var types []*symbols.Symbol
	switch {
	case sym.Expr != nil:
		// The result of a constructor expression is typed by the type it instantiates.
		types = m.constructorResultTypes(sym)
	case m.owningEndOf(sym) != nil:
		types = m.DeclaredFeatureTypes(m.owningEndOf(sym))
	case sym.Kind == symbols.SymbolReferenceUsage && (!m.isKerMLDoc(sym) || isBodyParameter(sym)):
		for _, rel := range RelationshipsOf(sym) {
			if rel != nil && rel.Kind == ast.RelTyping {
				types = append(types, m.relationshipTarget(sym, rel))
			}
		}
	}
	var out []*symbols.Symbol
	for _, target := range types {
		for _, base := range [...]struct{ metaclass, fqn string }{
			{"DataType", "Base::dataValues"},
			{"Structure", objectsFQN},
			{"Class", occurrencesFQN},
		} {
			if m.reflectiveMetaclassConforms(target, base.metaclass) {
				if feature := m.libraryTypeByFQN(base.fqn); feature != nil && !slices.Contains(out, feature) {
					out = append(out, feature)
				}
				break
			}
		}
	}
	return out
}

// isBodyParameter reports whether sym is a parameter a `{ … }` body declares.
func isBodyParameter(sym *symbols.Symbol) bool {
	_, ok := sym.Decl.(*ast.BodyExpr)
	return ok && sym.Expr == nil
}
