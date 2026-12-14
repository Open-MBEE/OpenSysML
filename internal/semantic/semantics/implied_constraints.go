package semantics

import (
	"slices"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Specification is the specification a semantic constraint is read from.
type Specification int

const (
	// KerML is the Kernel Modeling Language (its Tables 8 to 11 imply relationships).
	KerML Specification = iota
	// SysML is the Systems Modeling Language (its Tables 31 to 33 imply relationships).
	SysML
)

// Version is the version of the specification whose tables name the constraints (docs/project/constraint-manifest.json).
func (s Specification) Version() string {
	if s == SysML {
		return "2.1 Beta 2"
	}
	return "1.1 Beta 2"
}

// String is the short name of the specification.
func (s Specification) String() string {
	if s == SysML {
		return "SysML"
	}
	return "KerML"
}

// ImpliedConstraint names the semantic constraint that requires an implied relationship.
type ImpliedConstraint struct {
	Specification Specification
	Name          string
	// Clause is the clause of Specification that requires the relationship in prose where its
	// tables name no constraint for it; Name is then empty.
	Clause string
}

// SuccessionShorthandClause is where SysML requires the source of a `then` succession to be the
// occurrence usage lexically before it, a requirement no constraint of its tables states.
const SuccessionShorthandClause = "7.17.4 Succession Shorthands"

// libraryConstraint is a semantic constraint requiring a specialization or redefinition of one library element.
type libraryConstraint struct {
	specification Specification
	name          string
	target        string
}

// libraryConstraints are the constraints whose implied relationship targets a library element (KerML 8.3,
// SysML 8.3); a name the definition misspells or gives through an inheriting type is the declaring element.
var libraryConstraints = []libraryConstraint{
	{KerML, "checkAssociationBinarySpecialization", "Links::BinaryLink"},
	{KerML, "checkAssociationSpecialization", "Links::Link"},
	{KerML, "checkAssociationStructureBinarySpecialization", "Objects::BinaryLinkObject"},
	{KerML, "checkAssociationStructureSpecialization", "Objects::LinkObject"},
	{KerML, "checkBehaviorSpecialization", "Performances::Performance"},
	{KerML, "checkBindingConnectorSpecialization", "Links::selfLinks"},
	{KerML, "checkBooleanExpressionSpecialization", "Performances::booleanEvaluations"},
	{KerML, "checkClassSpecialization", "Occurrences::Occurrence"},
	{KerML, "checkConnectorBinaryObjectSpecialization", "Objects::binaryLinkObjects"},
	{KerML, "checkConnectorBinarySpecialization", "Links::binaryLinks"},
	{KerML, "checkConnectorObjectSpecialization", "Objects::linkObjects"},
	{KerML, "checkConnectorSpecialization", "Links::links"},
	{KerML, "checkConstructorExpressionSpecialization", "Performances::constructorEvaluations"},
	{KerML, "checkDataTypeSpecialization", "Base::DataValue"},
	{KerML, "checkExpressionSpecialization", "Performances::evaluations"},
	{KerML, "checkFeatureChainExpressionTargetRedefinition", "ControlFunctions::.::source::target"},
	{KerML, "checkFeatureDataValueSpecialization", "Base::dataValues"},
	{KerML, "checkFeatureEndSpecialization", "Links::Link::participant"},
	{KerML, "checkFeatureFlowFeatureRedefinition", "Transfers::Transfer::source::sourceOutput"},
	{KerML, "checkFeatureFlowFeatureRedefinition", "Transfers::Transfer::target::targetInput"},
	{KerML, "checkFeatureObjectSpecialization", "Objects::objects"},
	{KerML, "checkFeatureOccurrenceSpecialization", "Occurrences::occurrences"},
	{KerML, "checkFeaturePortionSpecialization", "Occurrences::Occurrence::portions"},
	{KerML, "checkFeatureSpecialization", "Base::things"},
	{KerML, "checkFeatureSubobjectSpecialization", "Objects::Object::subobjects"},
	{KerML, "checkFeatureSuboccurrenceSpecialization", "Occurrences::Occurrence::suboccurrences"},
	{KerML, "checkFeatureValueBindingConnector", "Base::things::that"},
	{KerML, "checkFeatureValueBindingConnector", "Occurrences::Occurrence::startShot"},
	{KerML, "checkFlowSpecialization", "Transfers::transfers"},
	{KerML, "checkFlowWithEndsSpecialization", "Transfers::flowTransfers"},
	{KerML, "checkFunctionSpecialization", "Performances::Evaluation"},
	{KerML, "checkIndexExpressionResultSpecialization", "Collections::Collection"},
	{KerML, "checkInvariantSpecialization", "Performances::falseEvaluations"},
	{KerML, "checkInvariantSpecialization", "Performances::trueEvaluations"},
	{KerML, "checkLiteralBooleanSpecialization", "Performances::literalBooleanEvaluations"},
	{KerML, "checkLiteralExpressionSpecialization", "Performances::literalEvaluations"},
	{KerML, "checkLiteralInfinitySpecialization", "Performances::literalIntegerEvaluations"},
	{KerML, "checkLiteralIntegerSpecialization", "Performances::literalIntegerEvaluations"},
	{KerML, "checkLiteralRationalSpecialization", "Performances::literalRationalEvaluations"},
	{KerML, "checkLiteralStringSpecialization", "Performances::literalStringEvaluations"},
	{KerML, "checkMetaclassSpecialization", "Metaobjects::Metaobject"},
	{KerML, "checkMetadataAccessExpressionSpecialization", "Performances::metadataAccessEvaluations"},
	{KerML, "checkMetadataFeatureSemanticSpecialization", "Metaobjects::SemanticMetadata::baseType"},
	{KerML, "checkMetadataFeatureSpecialization", "Metaobjects::metaobjects"},
	{KerML, "checkMultiplicitySpecialization", "Base::naturals"},
	{KerML, "checkNullExpressionSpecialization", "Performances::nullEvaluations"},
	{KerML, "checkPayloadFeatureRedefinition", "Transfers::Transfer::payload"},
	{KerML, "checkPredicateSpecialization", "Performances::BooleanEvaluation"},
	{KerML, "checkStepEnclosedPerformanceSpecialization", "Performances::Performance::enclosedPerformances"},
	{KerML, "checkStepOwnedPerformanceSpecialization", "Objects::Object::ownedPerformances"},
	{KerML, "checkStepSpecialization", "Performances::performances"},
	{KerML, "checkStepSubperformanceSpecialization", "Performances::Performance::subperformances"},
	{KerML, "checkStructureSpecialization", "Objects::Object"},
	{KerML, "checkSuccessionFlowSpecialization", "Transfers::flowTransfersBefore"},
	{KerML, "checkSuccessionSpecialization", "Occurrences::happensBeforeLinks"},
	{KerML, "checkTypeSpecialization", "Base::Anything"},
	{SysML, "checkAcceptActionUsageSpecialization", "Actions::acceptActions"},
	{SysML, "checkAcceptActionUsageSubactionSpecialization", "Actions::Action::acceptSubactions"},
	{SysML, "checkAcceptActionUsageTriggerActionSpecialization", "Actions::TransitionAction::accepter"},
	{SysML, "checkActionDefinitionSpecialization", "Actions::Action"},
	{SysML, "checkActionUsageOwnedActionSpecialization", "Parts::Part::ownedActions"},
	{SysML, "checkActionUsageSpecialization", "Actions::actions"},
	{SysML, "checkActionUsageStateActionRedefinition", "States::StateAction::entryAction"},
	{SysML, "checkActionUsageStateActionRedefinition", "States::StateAction::doAction"},
	{SysML, "checkActionUsageStateActionRedefinition", "States::StateAction::exitAction"},
	{SysML, "checkActionUsageSubactionSpecialization", "Actions::Action::subactions"},
	{SysML, "checkAllocationDefinitionSpecialization", "Allocations::Allocation"},
	{SysML, "checkAllocationUsageSpecialization", "Allocations::allocations"},
	{SysML, "checkAnalysisCaseDefinitionSpecialization", "AnalysisCases::AnalysisCase"},
	{SysML, "checkAnalysisCaseUsageSpecialization", "AnalysisCases::analysisCases"},
	{SysML, "checkAnalysisCaseUsageSubAnalysisCaseSpecialization", "AnalysisCases::AnalysisCase::subAnalysisCases"},
	{SysML, "checkAssertConstraintUsageSpecialization", "Constraints::negatedConstraintChecks"},
	{SysML, "checkAssertConstraintUsageSpecialization", "Constraints::assertedConstraintChecks"},
	{SysML, "checkAssignmentActionUsageAccessedFeatureRedefinition", "FeatureReferencingPerformances::FeatureAccessPerformance::onOccurrence::startingAt::accessedFeature"},
	{SysML, "checkAssignmentActionUsageSpecialization", "Actions::assignmentActions"},
	{SysML, "checkAssignmentActionUsageStartingAtRedefinition", "FeatureReferencingPerformances::FeatureAccessPerformance::onOccurrence::startingAt"},
	{SysML, "checkAssignmentActionUsageSubactionSpecialization", "Actions::Action::assignments"},
	{SysML, "checkAttributeUsageSpecialization", "Base::dataValues"},
	{SysML, "checkCalculationDefinitionSpecialization", "Calculations::Calculation"},
	{SysML, "checkCalculationUsageSpecialization", "Calculations::calculations"},
	{SysML, "checkCalculationUsageSubcalculationSpecialization", "Calculations::Calculation::subcalculations"},
	{SysML, "checkCaseDefinitionSpecialization", "Cases::Case"},
	{SysML, "checkCaseUsageSpecialization", "Cases::cases"},
	{SysML, "checkCaseUsageSubcaseSpecialization", "Cases::Case::subcases"},
	{SysML, "checkConcernDefinitionSpecialization", "Requirements::ConcernCheck"},
	{SysML, "checkConcernUsageFramedConcernSpecialization", "Requirements::RequirementCheck::concerns"},
	{SysML, "checkConcernUsageSpecialization", "Requirements::concernChecks"},
	{SysML, "checkConnectionDefinitionBinarySpecialization", "Connections::BinaryConnection"},
	{SysML, "checkConnectionDefinitionSpecializations", "Connections::Connection"},
	{SysML, "checkConnectionUsageBinarySpecialization", "Connections::binaryConnections"},
	{SysML, "checkConnectionUsageSpecialization", "Connections::connections"},
	{SysML, "checkConstraintDefinitionSpecialization", "Constraints::ConstraintCheck"},
	{SysML, "checkConstraintUsageCheckedConstraintSpecialization", "Items::Item::checkedConstraints"},
	{SysML, "checkConstraintUsageRequirementConstraintSpecialization", "Requirements::RequirementCheck::assumptions"},
	{SysML, "checkConstraintUsageRequirementConstraintSpecialization", "Requirements::RequirementCheck::constraints"},
	{SysML, "checkConstraintUsageSpecialization", "Constraints::constraintChecks"},
	{SysML, "checkControlNodeSpecialization", "Actions::Action::controls"},
	{SysML, "checkDecisionNodeOutgoingSuccessionSpecialization", "ControlPerformances::DecisionPerformance::outgoingHBLink"},
	{SysML, "checkDecisionNodeSpecialization", "Actions::Action::decisions"},
	{SysML, "checkEventOccurrenceUsageSpecialization", "Occurrences::Occurrence::timeEnclosedOccurrences"},
	{SysML, "checkExhibitStateUsageSpecialization", "Parts::Part::exhibitedStates"},
	{SysML, "checkFlowDefinitionBinarySpecialization", "Flows::Message"},
	{SysML, "checkFlowDefinitionSpecialization", "Flows::MessageAction"},
	{SysML, "checkFlowUsageFlowSpecialization", "Flows::flows"},
	{SysML, "checkFlowUsageSpecialization", "Flows::messages"},
	{SysML, "checkForLoopActionUsageSpecialization", "Actions::forLoopActions"},
	{SysML, "checkForLoopActionUsageSubactionSpecialization", "Actions::Action::forLoops"},
	{SysML, "checkForLoopActionUsageVarRedefinition", "Actions::ForLoopAction::var"},
	{SysML, "checkForkNodeSpecialization", "Actions::Action::forks"},
	{SysML, "checkIfActionUsageSpecialization", "Actions::ifThenActions"},
	{SysML, "checkIfActionUsageSpecialization", "Actions::ifThenElseActions"},
	{SysML, "checkIfActionUsageSubactionSpecialization", "Actions::Action::ifSubactions"},
	{SysML, "checkIncludeUseCaseUsageSpecialization", "UseCases::UseCase::includedUseCases"},
	{SysML, "checkInterfaceDefinitionBinarySpecialization", "Interfaces::BinaryInterface"},
	{SysML, "checkInterfaceDefinitionSpecialization", "Interfaces::Interface"},
	{SysML, "checkInterfaceUsageBinarySpecialization", "Interfaces::binaryInterfaces"},
	{SysML, "checkInterfaceUsageSpecialization", "Interfaces::interfaces"},
	{SysML, "checkItemDefinitionSpecialization", "Items::Item"},
	{SysML, "checkItemUsageSpecialization", "Items::items"},
	{SysML, "checkItemUsageSubitemSpecialization", "Items::Item::subitems"},
	{SysML, "checkJoinNodeSpecialization", "Actions::Action::joins"},
	{SysML, "checkMergeNodeIncomingSuccessionSpecialization", "ControlPerformances::MergePerformance::incomingHBLink"},
	{SysML, "checkMergeNodeSpecialization", "Actions::Action::merges"},
	{SysML, "checkMetadataDefinitionSpecialization", "Metadata::MetadataItem"},
	{SysML, "checkMetadataUsageSpecialization", "Metadata::metadataItems"},
	{SysML, "checkOccurrenceDefinitionIndividualSpecialization", "Occurrences::Life"},
	{SysML, "checkOccurrenceDefinitionMultiplicitySpecialization", "Base::zeroOrOne"},
	{SysML, "checkOccurrenceUsageSnapshotSpecialization", "Occurrences::Occurrence::snapshots"},
	{SysML, "checkOccurrenceUsageSpecialization", "Occurrences::occurrences"},
	{SysML, "checkOccurrenceUsageSuboccurrenceSpecialization", "Occurrences::Occurrence::suboccurrences"},
	{SysML, "checkOccurrenceUsageTimeSliceSpecialization", "Occurrences::Occurrence::timeSlices"},
	{SysML, "checkPartDefinitionSpecialization", "Parts::Part"},
	{SysML, "checkPartUsageActorSpecialization", "Requirements::RequirementCheck::actors"},
	{SysML, "checkPartUsageActorSpecialization", "Cases::Case::actors"},
	{SysML, "checkPartUsageSpecialization", "Parts::parts"},
	{SysML, "checkPartUsageStakeholderSpecialization", "Requirements::RequirementCheck::stakeholders"},
	{SysML, "checkPartUsageSubpartSpecialization", "Items::Item::subparts"},
	{SysML, "checkPerformActionUsageSpecialization", "Parts::Part::performedActions"},
	{SysML, "checkPortDefinitionSpecialization", "Ports::Port"},
	{SysML, "checkPortUsageOwnedPortSpecialization", "Parts::Part::ownedPorts"},
	{SysML, "checkPortUsageSpecialization", "Ports::ports"},
	{SysML, "checkPortUsageSubportSpecialization", "Ports::Port::subports"},
	{SysML, "checkRenderingDefinitionSpecialization", "Views::Rendering"},
	{SysML, "checkRenderingUsageRedefinition", "Views::View::viewRendering"},
	{SysML, "checkRenderingUsageSpecialization", "Views::renderings"},
	{SysML, "checkRenderingUsageSubrenderingSpecialization", "Views::Rendering::subrenderings"},
	{SysML, "checkRequirementDefinitionSpecialization", "Requirements::RequirementCheck"},
	{SysML, "checkRequirementUsageRequirementVerificationSpecialization", "VerificationCases::VerificationCase::obj::requirementVerifications"},
	{SysML, "checkRequirementUsageSpecialization", "Requirements::requirementChecks"},
	{SysML, "checkRequirementUsageSubrequirementSpecialization", "Requirements::RequirementCheck::subrequirements"},
	{SysML, "checkSatisfyRequirementUsageSpecialization", "Requirements::notSatisfiedRequirementChecks"},
	{SysML, "checkSatisfyRequirementUsageSpecialization", "Requirements::satisfiedRequirementChecks"},
	{SysML, "checkSendActionUsageSpecialization", "Actions::sendActions"},
	{SysML, "checkSendActionUsageSubactionSpecialization", "Actions::Action::sendSubactions"},
	{SysML, "checkStateDefinitionSpecialization", "States::StateAction"},
	{SysML, "checkStateUsageExclusiveStateSpecialization", "States::StateAction::exclusiveStates"},
	{SysML, "checkStateUsageOwnedStateSpecialization", "Parts::Part::ownedStates"},
	{SysML, "checkStateUsageSpecialization", "States::stateActions"},
	{SysML, "checkStateUsageSubstateSpecialization", "States::StateAction::substates"},
	{SysML, "checkSuccessionFlowUsageSpecialization", "Flows::successionFlows"},
	{SysML, "checkTerminateActionUsageSpecialization", "Actions::terminateActions"},
	{SysML, "checkTerminateActionUsageSubactionSpecialization", "Actions::Action::terminateSubactions"},
	{SysML, "checkTransitionUsageActionSpecialization", "Actions::Action::decisionTransitions"},
	{SysML, "checkTransitionUsageSpecialization", "Actions::transitionActions"},
	{SysML, "checkTransitionUsageStateSpecialization", "States::StateAction::stateTransitions"},
	{SysML, "checkTransitionUsageSuccessionBindingConnector", "TransitionPerformances::TransitionPerformance::transitionLink"},
	{SysML, "checkTransitionUsageTransitionFeatureSpecialization", "Actions::TransitionAction::accepter"},
	{SysML, "checkTransitionUsageTransitionFeatureSpecialization", "TransitionPerformances::TransitionPerformance::guard"},
	{SysML, "checkTransitionUsageTransitionFeatureSpecialization", "Actions::TransitionAction::effect"},
	{SysML, "checkUseCaseDefinitionSpecialization", "UseCases::UseCase"},
	{SysML, "checkUseCaseUsageSpecialization", "UseCases::useCases"},
	{SysML, "checkUseCaseUsageSubUseCaseSpecialization", "UseCases::UseCase::subUseCases"},
	{SysML, "checkVerificationCaseSpecialization", "VerificationCases::VerificationCase"},
	{SysML, "checkVerificationCaseUsageSpecialization", "VerificationCases::verificationCases"},
	{SysML, "checkVerificationCaseUsageSubVerificationCaseSpecialization", "VerificationCases::VerificationCase::subVerificationCases"},
	{SysML, "checkViewDefinitionSpecialization", "Views::View"},
	{SysML, "checkViewUsageSpecialization", "Views::views"},
	{SysML, "checkViewUsageSubviewSpecialization", "Views::View::subviews"},
	{SysML, "checkViewpointDefinitionSpecialization", "Views::ViewpointCheck"},
	{SysML, "checkViewpointUsageSpecialization", "Views::viewpointChecks"},
	{SysML, "checkViewpointUsageViewpointSatisfactionSpecialization", "Views::View::viewpointSatisfactions"},
	{SysML, "checkWhileLoopActionUsageSpecialization", "Actions::whileLoopActions"},
	{SysML, "checkWhileLoopActionUsageSubactionSpecialization", "Actions::Action::whileLoops"},
}

// sysmlConstraints are the constraints of SysML Table 33 that name no library element.
var sysmlConstraints = []string{
	"checkAssignmentActionUsageReferentRedefinition", "checkRequirementUsageObjectiveRedefinition",
	"checkTriggerInvocationExpressionSpecialization", "checkUsageVariationDefinitionSpecialization",
	"checkUsageVariationUsageSpecialization", "checkUsageVariationUsageTypeFeaturing",
}

// invocationMetaclasses are the metaclasses of the expressions that are InvocationExpressions (KerML 8.3.4.8).
var invocationMetaclasses = map[string]bool{
	"InvocationExpression": true, "OperatorExpression": true, "SelectExpression": true, "CollectExpression": true,
	"IndexExpression": true, "FeatureChainExpression": true, "TriggerInvocationExpression": true,
}

// specificationOf is the specification that states a constraint naming no library element.
func specificationOf(name string) Specification {
	if slices.Contains(sysmlConstraints, name) {
		return SysML
	}
	return KerML
}

// constraintsByTarget indexes libraryConstraints by the library element each names.
var constraintsByTarget = sync.OnceValue(func() map[string][]libraryConstraint {
	out := make(map[string][]libraryConstraint, len(libraryConstraints))
	for _, c := range libraryConstraints {
		out[c.target] = append(out[c.target], c)
	}
	return out
})

// ImpliedConstraint returns the semantic constraint that requires rel, an implied relationship or an
// element held for one or its membership, and the element the constraint is stated of (KerML 8.4.2).
func (m *Model) ImpliedConstraint(rel *symbols.Symbol) (ImpliedConstraint, *symbols.Symbol, bool) {
	if m == nil || rel == nil {
		return ImpliedConstraint{}, nil, false
	}
	if rel.Inclusion != nil {
		return m.heldConstraint(rel)
	}
	if !rel.ImpliedRelationship() {
		return ImpliedConstraint{}, nil, false
	}
	owner, target := rel.Implicit.Owner, rel.Implicit.Member
	if rel.Implicit.Form == symbols.ImplicitMembership {
		// The membership of a held element is required with the element.
		return m.heldConstraint(target)
	}
	if rel.Implicit.Form == symbols.ImplicitFeatureChaining {
		return m.heldConstraint(owner)
	}
	if target != nil && target.Inclusion != nil && m.ImpliedRelationshipOwning(target) == rel {
		// The relationship owning a chain or a snapshots feature is the one the feature is held for.
		return m.heldConstraint(target)
	}
	if owner.Inclusion != nil {
		return m.heldRelationshipConstraint(owner, rel)
	}
	if name := m.resultSpecializationConstraint(owner, target); name != "" && rel.Implicit.Kind != ast.RelRedefines && rel.Implicit.Kind != ast.RelFeaturedBy {
		// What a result specializes for its expression is required by the expression's rule, a library element included.
		return ImpliedConstraint{Specification: KerML, Name: name}, owner, true
	}
	if rel.Implicit.Kind != ast.RelFeaturedBy {
		// A library type that features an element is not specialized by it: only a type-featuring rule requires that.
		if c, ok := m.libraryTargetConstraint(owner, target); ok {
			if transition := m.transitionOf(owner); c.Name == transitionFeatureConstraint && transition != nil {
				return c, transition, true
			}
			return c, owner, true
		}
	}
	name := ""
	switch rel.Implicit.Kind {
	case ast.RelFeaturedBy:
		featureOwner := m.ownerOf(owner)
		if owner.Expr != nil {
			featureOwner = owner.Expr.Owner
		}
		name = "checkConnectorTypeFeaturing"
		if featureOwner != nil {
			name = m.typeFeaturingConstraint(owner, featureOwner)
		}
	case ast.RelRedefines:
		name = m.redefinitionConstraint(owner, target)
	case ast.RelSpecializes, ast.RelSubsets, ast.RelTyping:
		name = m.specializationConstraint(owner, target)
	case ast.RelCrosses:
		name = "checkFeatureCrossingSpecialization"
	case ast.RelReferences:
		return m.successionSourceConstraint(owner)
	}
	if name == "" {
		return ImpliedConstraint{}, nil, false
	}
	return ImpliedConstraint{Specification: specificationOf(name), Name: name}, owner, true
}

// transitionFeatureConstraint is the constraint a transition's trigger action, guard and effect subset its library features for.
const transitionFeatureConstraint = "checkTransitionUsageTransitionFeatureSpecialization"

// transitionOf is the transition feature is the trigger action, guard or effect of: that constraint is stated of it.
func (m *Model) transitionOf(feature *symbols.Symbol) *symbols.Symbol {
	if feature.Expr != nil {
		return feature.Expr.Owner
	}
	return m.ownerOf(feature)
}

// EntailedConstraint is a constraint a relationship satisfies beside the one requiring it, with the element it is stated of.
type EntailedConstraint struct {
	ImpliedConstraint
	Constrained *symbols.Symbol
}

// EntailedConstraints returns the constraints rel satisfies beside the one requiring it:
// checkControlNodeSpecialization through controls, and the transition's for a trigger's accepter.
func (m *Model) EntailedConstraints(rel *symbols.Symbol) []EntailedConstraint {
	if m == nil || rel == nil || !rel.ImpliedRelationship() || rel.Implicit.Form != symbols.ImplicitImplied || rel.Implicit.Kind != ast.RelSubsets {
		return nil
	}
	owner, target := rel.Implicit.Owner, rel.Implicit.Member
	if owner == nil || target == nil {
		return nil
	}
	if controls := m.libSymbol(controlsFQN); controls != nil && target != controls &&
		m.reflectiveMetaclassConforms(owner, "ControlNode") && m.Conforms(target, controls) {
		return []EntailedConstraint{{ImpliedConstraint{Specification: SysML, Name: "checkControlNodeSpecialization"}, owner}}
	}
	if owner.Expr != nil && owner.Expr.Role == symbols.ExpressionTriggerAction && target == m.libSymbol(TransitionAccepterFQN) {
		return []EntailedConstraint{{ImpliedConstraint{Specification: SysML, Name: transitionFeatureConstraint}, m.transitionOf(owner)}}
	}
	return nil
}

// successionSourceConstraint is what requires end, a succession's source end written without a reference,
// to refer to its source: the transition's rule, stated of the transition, or the `then` shorthand's clause.
func (m *Model) successionSourceConstraint(end *symbols.Symbol) (ImpliedConstraint, *symbols.Symbol, bool) {
	decl, ok := symbols.ImpliedDeclOf(end)
	succession := m.ownerOf(end)
	if !ok || succession == nil {
		return ImpliedConstraint{}, nil, false
	}
	switch decl.Form {
	case symbols.ImpliedTransitionSuccessionSourceEnd:
		if transitionSuccessionPart(succession) {
			return ImpliedConstraint{Specification: SysML, Name: "checkTransitionUsageSuccessionSourceSpecialization"}, succession.Expr.Owner, true
		}
	case symbols.ImpliedSuccessionSourceEnd:
		return ImpliedConstraint{Specification: SysML, Clause: SuccessionShorthandClause}, succession, true
	}
	return ImpliedConstraint{}, nil, false
}

// redefinitionConstraint names the constraint requiring sym to redefine target, a feature no constraint names.
func (m *Model) redefinitionConstraint(sym, target *symbols.Symbol) string {
	switch {
	case slices.Contains(m.implicitEndRedefinitions(sym), target):
		return "checkFeatureEndRedefinition"
	case slices.Contains(m.ImplicitParameterRedefinitions(sym), target), slices.Contains(m.expressionParameterRedefinitions(sym), target):
		if sym.Expr != nil && sym.Expr.Role != symbols.ExpressionResult && expressionElementMetaclassName(sym) == "ConstructorExpression" {
			// A feature of a constructor's result redefines the feature of the instantiated type it is given for.
			return "checkConstructorExpressionResultFeatureRedefinition"
		}
		if m.isResultParameter(sym) {
			return "checkFeatureResultRedefinition"
		}
		return "checkFeatureParameterRedefinition"
	case slices.Contains(m.caseRoleRedefinitions(sym), target):
		if IsObjectiveUsage(sym) {
			return "checkRequirementUsageObjectiveRedefinition"
		}
		// A subject, an actor and a stakeholder are parameters of the case or requirement that owns them.
		return "checkFeatureParameterRedefinition"
	case sym.Expr != nil && sym.Expr.Role == symbols.ExpressionAccess:
		return "checkAssignmentActionUsageReferentRedefinition"
	case slices.Contains(m.controlParameterRedefinitions(sym), target):
		// The parameters of an action usage redefine those of the library action at their positions.
		return "checkFeatureParameterRedefinition"
	case slices.Contains(m.messageEventRedefinitions(sym), target):
		// A message's events are its parameters, redefining those of Flows::Message at their positions.
		return "checkFeatureParameterRedefinition"
	}
	return ""
}

// specializationConstraint names the constraint requiring sym to specialize general, an element no constraint names.
func (m *Model) specializationConstraint(sym, general *symbols.Symbol) string {
	if sym.Expr != nil {
		expr := sym.Expr.Owner
		switch {
		case sym.Expr.Role == symbols.ExpressionResult && expr != nil:
			// A result is classified by the expression that owns it, whose node it may not share.
			metaclass := expressionElementMetaclassName(expr)
			switch metaclass {
			case "FeatureReferenceExpression", "IndexExpression", "SelectExpression", "ConstructorExpression":
				return "check" + metaclass + "ResultSpecialization"
			}
			switch {
			case !invocationMetaclasses[metaclass]:
				return ""
			case len(m.invocationBehaviors(expr)) > 0:
				return "checkInvocationExpressionBehaviorResultSpecialization"
			}
			return "checkInvocationExpressionResultSpecialization"
		case !isExpressionSymbol(sym):
		case expressionElementMetaclassName(sym) == "TriggerInvocationExpression":
			return "checkTriggerInvocationExpressionSpecialization"
		case invocationMetaclasses[expressionElementMetaclassName(sym)]:
			return "checkInvocationExpressionSpecialization"
		}
	}
	owner := m.ownerOf(sym)
	switch {
	case sym.Decl != nil && slices.Contains(m.semanticMetadataBases(sym), general):
		return "checkMetadataFeatureSemanticSpecialization"
	case m.owningEndOf(sym) != nil:
		if m.reflectiveMetaclassConforms(general, "Feature") {
			return "checkFeatureOwnedCrossFeatureRedefinitionSpecialization"
		}
		return "checkFeatureOwnedCrossFeatureSpecialization"
	case IsVariant(sym) && IsVariation(owner):
		if m.reflectiveMetaclassConforms(owner, "Usage") {
			return "checkUsageVariationUsageSpecialization"
		}
		return "checkUsageVariationDefinitionSpecialization"
	}
	return ""
}

// resultSpecializationConstraint names the constraint requiring result, the result parameter of an
// expression, to specialize general as what the expression refers to, instantiates or selects from.
func (m *Model) resultSpecializationConstraint(result, general *symbols.Symbol) string {
	if result == nil || result.Expr == nil || result.Expr.Role != symbols.ExpressionResult || result.Expr.Owner == nil {
		return ""
	}
	if general == nil || !slices.Contains(m.expressionElementGenerals(result), general) {
		return ""
	}
	switch metaclass := expressionElementMetaclassName(result.Expr.Owner); metaclass {
	case "FeatureReferenceExpression", "FeatureChainExpression", "ConstructorExpression", "SelectExpression", "IndexExpression":
		return "check" + metaclass + "ResultSpecialization"
	case "InvocationExpression":
		return "checkInvocationExpressionBehaviorResultSpecialization"
	}
	return ""
}

// heldConstraint returns the constraint an element held for an implied relationship exists for.
func (m *Model) heldConstraint(held *symbols.Symbol) (ImpliedConstraint, *symbols.Symbol, bool) {
	if held == nil || held.Inclusion == nil {
		return ImpliedConstraint{}, nil, false
	}
	owner := held.Inclusion.Owner
	switch held.Inclusion.Role {
	case symbols.InclusionBindingConnector:
		if binding := m.bindingOfConnector[held]; binding != nil {
			return binding.constraint, owner, true
		}
	case symbols.InclusionConnectorEnd:
		return m.heldConstraint(owner)
	case symbols.InclusionChainTarget:
		return ImpliedConstraint{Specification: KerML, Name: "checkFeatureChainExpressionTargetRedefinition"}, owner, true
	case symbols.InclusionSnapshots:
		return ImpliedConstraint{Specification: KerML, Name: "checkFeatureFeatureMembershipTypeFeaturing"}, owner, true
	case symbols.InclusionChain:
		if owner.Inclusion != nil {
			// The chain an end refers to, or the one featuring a connector that binds an initial value.
			return m.heldConstraint(owner)
		}
		features := m.impliedFeaturesOf(owner)
		switch {
		case features == nil:
		case held == features.crossing:
			return ImpliedConstraint{Specification: KerML, Name: "checkFeatureCrossingSpecialization"}, owner, true
		case held == features.valuation && owner.Expr != nil:
			return ImpliedConstraint{Specification: KerML, Name: "checkFeatureChainExpressionResultSpecialization"}, owner, true
		case held == features.valuation:
			return ImpliedConstraint{Specification: KerML, Name: "checkFeatureValuationSpecialization"}, owner, true
		}
		if features != nil {
			for _, positional := range features.positional {
				if held == positional.chain {
					return ImpliedConstraint{Specification: SysML, Name: positional.constraint}, positional.constrained, true
				}
			}
		}
	}
	return ImpliedConstraint{}, nil, false
}

// heldRelationshipConstraint returns the constraint requiring rel of held, an element held for an implied relationship.
func (m *Model) heldRelationshipConstraint(held, rel *symbols.Symbol) (ImpliedConstraint, *symbols.Symbol, bool) {
	kind, target := rel.Implicit.Kind, rel.Implicit.Member
	switch held.Inclusion.Role {
	case symbols.InclusionConnectorEnd:
		switch kind {
		case ast.RelReferences:
			return m.heldConstraint(held)
		case ast.RelRedefines:
			return ImpliedConstraint{Specification: KerML, Name: "checkFeatureEndRedefinition"}, held, true
		case ast.RelFeaturedBy:
			return ImpliedConstraint{Specification: KerML, Name: "checkFeatureFeatureMembershipTypeFeaturing"}, held, true
		}
	case symbols.InclusionBindingConnector:
		if kind != ast.RelFeaturedBy {
			break
		}
		binding := m.bindingOfConnector[held]
		switch {
		case binding == nil:
		case binding.valued != nil:
			return binding.constraint, held.Inclusion.Owner, true
		case binding.owned:
			return ImpliedConstraint{Specification: KerML, Name: "checkFeatureFeatureMembershipTypeFeaturing"}, held, true
		default:
			return ImpliedConstraint{Specification: KerML, Name: "checkConnectorTypeFeaturing"}, held, true
		}
	case symbols.InclusionChainTarget:
		switch kind {
		case ast.RelFeaturedBy:
			return ImpliedConstraint{Specification: KerML, Name: "checkFeatureFeatureMembershipTypeFeaturing"}, held, true
		case ast.RelRedefines:
			if c, ok := m.libraryTargetConstraint(held, target); ok {
				return c, held.Inclusion.Owner, true
			}
			return ImpliedConstraint{Specification: KerML, Name: "checkFeatureChainExpressionSourceTargetRedefinition"}, held.Inclusion.Owner, true
		}
	case symbols.InclusionSnapshots:
		// Feature::isFeaturingType asks for the feature of the owning type's snapshots.
		return ImpliedConstraint{Specification: KerML, Name: "checkFeatureFeatureMembershipTypeFeaturing"}, held.Inclusion.Owner, true
	case symbols.InclusionChain:
		if links := m.impliedChainingFeatures(held); len(links) > 0 && target == links[len(links)-1] {
			return m.heldConstraint(held)
		}
	}
	if kind == ast.RelFeaturedBy {
		return ImpliedConstraint{}, nil, false
	}
	if c, ok := m.libraryTargetConstraint(held, target); ok {
		return c, held, true
	}
	return ImpliedConstraint{}, nil, false
}

// libraryTargetConstraint returns the constraint that requires owner to specialize or redefine the library element target.
func (m *Model) libraryTargetConstraint(owner, target *symbols.Symbol) (ImpliedConstraint, bool) {
	idx := m.resolver.Index()
	if target == nil || idx == nil || !idx.Library(target) {
		return ImpliedConstraint{}, false
	}
	rows := constraintsByTarget()[idx.GetFQN(target)]
	if len(rows) == 0 {
		return ImpliedConstraint{}, false
	}
	row := rows[0]
	if len(rows) > 1 {
		// Two constraints name one library element: the one stated of owner's metaclass requires the relationship.
		prefer := ""
		switch {
		case m.reflectiveMetaclassConforms(owner, "AcceptActionUsage"):
			prefer = "checkAcceptActionUsageTriggerActionSpecialization"
		case m.reflectiveMetaclassConforms(owner, "AttributeUsage"):
			prefer = "checkAttributeUsageSpecialization"
		case m.reflectiveMetaclassConforms(owner, "OccurrenceUsage"):
			prefer = "checkOccurrenceUsage"
		case owner.Expr != nil:
			prefer = "check" + expressionElementMetaclassName(owner) + "Specialization"
		}
		at := slices.IndexFunc(rows, func(c libraryConstraint) bool {
			return prefer != "" && strings.HasPrefix(c.name, prefer)
		})
		if at < 0 {
			at = slices.IndexFunc(rows, func(c libraryConstraint) bool { return c.specification == KerML })
		}
		if at >= 0 {
			row = rows[at]
		}
	}
	return ImpliedConstraint{Specification: row.specification, Name: row.name}, true
}

// isResultParameter reports whether sym is the result parameter of the function or expression that owns it.
func (m *Model) isResultParameter(sym *symbols.Symbol) bool {
	if sym.Expr != nil {
		return sym.Expr.Role == symbols.ExpressionResult
	}
	owner := m.OwningType(sym)
	return owner != nil && m.ResultParameterOf(owner) == sym
}
