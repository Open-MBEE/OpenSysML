package metamodel

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

type owningAnnotatingRelationshipStructure interface {
	OwningAnnotatingRelationship(Element) (Element, bool, bool)
}

type unresolvedRelatedElementStructure interface {
	HasUnresolvedRelatedElement(Element, string) bool
}

type statedRelatedElementStructure interface {
	HasStatedRelatedElement(Element, string) bool
}

type statedRelatedElementsStructure interface {
	StatedRelatedElements(Element, string) ([]Element, bool)
}

// Property names of the Element metaclass as recorded in a Reason.
const (
	elementMetaclassPrefix = "Element::"
	elementNameProperty    = elementMetaclassPrefix + "name"
)

type derivedNamer interface {
	DerivedName(Element) (string, bool)
}

func (e *Evaluator) hasUnresolvedRelatedElement(element Element, property string) bool {
	structure, ok := e.options.Structure.(unresolvedRelatedElementStructure)
	return ok && structure.HasUnresolvedRelatedElement(element, property)
}

func (e *Evaluator) statedRelatedElements(element Element, property string) ([]Element, bool) {
	if structure, ok := e.options.Structure.(statedRelatedElementsStructure); ok {
		return structure.StatedRelatedElements(element, property)
	}
	return e.options.Structure.RelatedElements(element, property)
}

func (e *Evaluator) hasStatedRelatedElement(element Element, property string) bool {
	structure, ok := e.options.Structure.(statedRelatedElementStructure)
	return ok && structure.HasStatedRelatedElement(element, property)
}

func (e *Evaluator) structureIdentityLabel(element Element) string {
	structure, ok := e.options.Structure.(ElementIdentityStructure)
	if !ok {
		return ""
	}
	identity, ok := structure.ElementIdentity(element)
	if !ok {
		return ""
	}
	return identity
}

func (e *Evaluator) structureProperty(element Element, class, name string) (Value, bool, bool) {
	structure := e.options.Structure
	if structure == nil {
		return Value{}, false, false
	}
	if class == "Type" && name == "input" && e.model != nil {
		typeSymbol := e.structureElementSymbol(element)
		if typeSymbol != nil {
			behavior, known := e.isMetaclass(element, "Behavior")
			if known && behavior {
				if !e.completeMembers(typeSymbol) {
					e.recordMemberCompletenessFailure(element, class, name, typeSymbol)
					return Value{}, true, false
				}
				return symbolSequence(e.model.InputParametersOf(typeSymbol)), true, true
			}
		}
	}
	if class == "Type" && oneOf(name, "feature", "input") && e.resolver != nil && e.resolver.Index() != nil {
		symbol := element.Symbol
		if symbol == nil && name == "feature" {
			// A structure names a library type by identity; its features are the catalogued symbol's.
			symbol = e.structureElementSymbol(element)
		}
		if symbol != nil {
			if _, library := identity.LibraryCatalog(e.resolver.Index()).ElementForSymbol(symbol); library {
				if e.model == nil || !e.completeMembers(symbol) {
					return Value{}, true, false
				}
				features, ok := e.model.ReflectiveElements(symbol, "feature")
				if !ok {
					return Value{}, true, false
				}
				return symbolSequence(features), true, true
			}
		}
	}
	if _, ok := structure.Metaclass(element); !ok {
		if element.Aspect == "api-root" {
			return Value{}, false, false
		}
		if element.Symbol == nil && element.Node == nil && element.Membership.Node == nil &&
			element.Membership.Symbol == nil && element.Membership.Member == nil {
			return Value{}, true, false
		}
		return Value{}, false, false
	}
	if name == "individualDefinition" {
		return e.structureIndividualDefinition(element)
	}
	if expected, ok := typedDefinitionMetaclasses[name]; ok &&
		!(class == "ConjugatedPortTyping" && name == "portDefinition") {
		return e.structureTypedDefinition(element, expected, typedDefinitionMany[name], class, name)
	}
	if class == "Usage" && name == "definition" {
		return e.structureTypedDefinition(element, "Classifier", true, class, name)
	}
	if class == "Import" && name == "importedElement" {
		value, ok := e.importProperty(element, name)
		return value, true, ok
	}
	if structure.Specializes(class, "InvocationExpression") && name == "operand" {
		return e.structureInvocationOperand(element)
	}
	if class == "Type" {
		switch name {
		case "feature":
			return e.structureEffectiveFeatures(element)
		case "input":
			return e.structureDirectedFeatures(element, "input")
		}
	}
	if class == "Relationship" && name == "isImplied" {
		return e.structureAttribute(element, name)
	}
	if structure.Specializes(class, "Membership") {
		return e.structureMembershipProperty(element, class, name)
	}
	switch class {
	case "Element":
		switch name {
		case "name", "shortName":
			return e.structureName(element, name)
		case "qualifiedName":
			return e.structureQualifiedName(element, make(map[ElementKey]bool))
		case "owner":
			return e.structureOwner(element)
		case "owningRelationship":
			return e.structureOptional(element)
		case "owningAnnotatingRelationship":
			return e.structureOwningAnnotatingRelationship(element)
		case "owningMembership":
			return e.structureOwningMembership(element)
		case "owningNamespace":
			return e.structureOwningNamespace(element)
		case "ownedElement":
			return e.structureOwnedElements(element)
		case "ownedRelationship":
			return e.structureOwnedRelationshipValues(element)
		case "ownedAnnotation":
			return e.structureOwnedFilter(element, "Annotation", false)
		case "documentation":
			return e.structureOwnedElementFilter(element, "Documentation")
		case "textualRepresentation":
			return e.structureOwnedElementFilter(element, "TextualRepresentation")
		case "isImpliedIncluded":
			return e.structureAttribute(element, name)
		}
	case "Namespace":
		switch name {
		case "ownedMembership":
			return e.structureOwnedFilter(element, "Membership", true)
		case "ownedMember":
			return e.structureOwnedMembers(element)
		case "ownedImport":
			return e.structureOwnedFilter(element, "Import", false)
		case "importedMembership":
			return e.structureImportedMemberships(element)
		case "membership":
			return e.structureNamespaceMemberships(element)
		case "member":
			return e.structureNamespaceMembers(element)
		}
	case "Type":
		switch name {
		case "ownedFeature":
			return e.structureOwnedFeatures(element)
		case "ownedFeatureMembership":
			return e.structureOwnedFilter(element, "FeatureMembership", true)
		case "featureMembership":
			return e.structureEffectiveFeatureMemberships(element)
		case "feature":
			return e.structureEffectiveFeatures(element)
		case "inheritedFeature":
			return e.structureInheritedFeatures(element)
		case "inheritedMembership":
			return e.structureInheritedMemberships(element)
		case "input", "output", "directedFeature":
			return e.structureDirectedFeatures(element, name)
		case "multiplicity":
			members, handled, ok := e.structureOwnedMembers(element)
			if !handled || !ok {
				return Value{}, true, false
			}
			var multiplicities []Value
			for _, member := range members.Values {
				if member.Kind != ElementValue {
					return Value{}, true, false
				}
				isMultiplicity, known := e.isMetaclass(member.Element, "Multiplicity")
				if !known {
					return Value{}, true, false
				}
				if isMultiplicity {
					multiplicities = append(multiplicities, member)
				}
			}
			return structurePropertyCardinality(multiplicities, true)
		case "ownedEndFeature":
			return e.structureOwnedEndFeatures(element)
		case "endFeature":
			return e.structureEffectiveEndFeatures(element, "Type", "endFeature")
		case "ownedConjugator":
			conjugators, handled, ok := e.structureOwnedFilter(element, "Conjugation", false)
			if !handled || !ok {
				return Value{}, true, false
			}
			if len(conjugators.Values) == 0 {
				return nullValue(), true, true
			}
			if len(conjugators.Values) != 1 {
				return Value{}, true, false
			}
			return conjugators.Values[0], true, true
		case "differencingType", "intersectingType", "unioningType":
			return e.structureTypeOperands(element, name)
		case "isConjugated":
			return e.structureIsConjugated(element)
		}
		if strings.HasPrefix(name, "owned") {
			if rangeClass, ok := structureRange(class, name); ok && rangeClass != "Feature" {
				return e.structureOwnedFilter(element, rangeClass, false)
			}
		}
	case "Feature":
		switch name {
		case "isEnd":
			return e.structureFeatureIsEnd(element)
		case "owningFeatureMembership":
			return e.structureOwningFeatureMembership(element)
		case "owningType":
			return e.structureOwningType(element)
		case "endOwningType":
			return e.structureEndOwningType(element)
		case "chainingFeature":
			return e.structureFeatureChaining(element)
		case "featureTarget":
			return e.structureFeatureTarget(element)
		case "type":
			return e.structureFeatureTypes(element)
		case "crossFeature":
			return e.structureCrossFeature(element)
		case "featuringType":
			isMultiplicity, known := e.isMetaclass(element, "Multiplicity")
			if !known {
				return Value{}, true, false
			}
			isMultiplicityRange, known := e.isMetaclass(element, "MultiplicityRange")
			if !known {
				return Value{}, true, false
			}
			if isMultiplicity || isMultiplicityRange {
				namespace, handled, ok := e.structureOwningNamespace(element)
				if !handled || !ok {
					return Value{}, true, false
				}
				if namespace.Kind != ElementValue {
					return sequence(), true, true
				}
				isFeature, known := e.isMetaclass(namespace.Element, "Feature")
				if !known {
					return Value{}, true, false
				}
				if !isFeature {
					return sequence(), true, true
				}
				value, ok := e.Property(namespace.Element, "Feature", "featuringType")
				return value, true, ok
			}
			return e.structureFeaturingTypes(
				element, make(map[ElementKey]bool), "Feature", "featuringType",
			)
		case "direction":
			if value, ok := structure.Attribute(element, name); ok {
				if value.Kind != NullValue {
					return value, true, true
				}
			}
			direction, ok := e.featureDirection(element)
			if !ok {
				return Value{}, true, false
			}
			if direction == ast.DirNone {
				return nullValue(), true, true
			}
			return enumValue(direction.String()), true, true
		case "isComposite":
			if controlNode, known := e.isMetaclass(element, "ControlNode"); known && controlNode {
				return booleanValue(true), true, true
			}
			isUsage, known := e.isMetaclass(element, "Usage")
			if !known {
				return Value{}, true, false
			}
			if isUsage {
				return e.semanticBooleanAttribute(element, name)
			}
			return e.structureAttribute(element, name)
		case "isConstant":
			if stated, supported := structure.(StatedAttributeStructure); supported {
				if value, ok := stated.StatedAttribute(element, name); ok && value.Kind == BooleanValue {
					return value, true, true
				}
			} else if value, ok := structure.Attribute(element, name); ok && value.Kind == BooleanValue {
				return value, true, true
			}
			if element.Symbol == nil || e.model == nil {
				return Value{}, true, false
			}
			if e.model.FeatureIsConstant(element.Symbol) {
				return booleanValue(true), true, true
			}
			isUsage, known := e.isMetaclass(element, "Usage")
			if !known {
				return Value{}, true, false
			}
			if !isUsage {
				return booleanValue(false), true, true
			}
			isEnd, ok := e.model.ReflectiveFeatureValue(element.Symbol, "isEnd")
			if !ok || isEnd.Kind != symbols.FilterValueBool {
				return Value{}, true, false
			}
			if !isEnd.Bool {
				return booleanValue(false), true, true
			}
			mayTimeVary, ok := e.Property(element, "Usage", "mayTimeVary")
			if !ok || mayTimeVary.Kind != BooleanValue {
				return Value{}, true, false
			}
			return booleanValue(mayTimeVary.Boolean), true, true
		case "isVariable":
			if element.Symbol != nil && e.model != nil && e.model.IsKerMLFeature(element.Symbol) {
				return booleanValue(e.model.FeatureIsVariable(element.Symbol)), true, true
			}
			isUsage, known := e.isMetaclass(element, "Usage")
			if !known {
				if element.Symbol == nil || e.model == nil {
					return Value{}, true, false
				}
				return booleanValue(e.model.FeatureIsVariable(element.Symbol)), true, true
			}
			if isUsage {
				if element.Symbol == nil {
					return Value{}, true, false
				}
				value, ok := e.Property(element, "Usage", "mayTimeVary")
				if !ok {
					e.recordUnsupportedReason(
						element, "Feature", "isVariable",
						Reason{Category: ReasonDependsOnUnsupported, Dependency: "Usage::mayTimeVary"},
					)
				}
				return value, true, ok
			}
			if value, ok := structure.Attribute(element, name); ok {
				if value.Kind == BooleanValue {
					return value, true, true
				}
				return Value{}, true, false
			}
			if element.Symbol == nil {
				return booleanValue(false), true, true
			}
			if e.model == nil {
				return Value{}, true, false
			}
			return booleanValue(e.model.FeatureIsVariable(element.Symbol)), true, true
		}
		if strings.HasPrefix(name, "owned") {
			if rangeClass, ok := structureRange(class, name); ok {
				return e.structureOwnedFilter(element, rangeClass, false)
			}
		}
	case "Documentation":
		if name == "documentedElement" {
			return e.structureOwnerAs(element, class, name)
		}
	case "TextualRepresentation":
		if name == "representedElement" {
			return e.structureOwnerAs(element, class, name)
		}
	case "AnnotatingElement":
		switch name {
		case "annotation":
			return e.structureAnnotation(element)
		case "annotatedElement":
			return e.structureAnnotatedElements(element)
		case "ownedAnnotatingRelationship":
			return e.structureOwnedAnnotatingRelationships(element)
		case "owningAnnotatingRelationship":
			return e.structureOwningAnnotatingRelationship(element)
		}
		if strings.HasPrefix(name, "owned") {
			if rangeClass, ok := structureRange(class, name); ok && rangeClass != "Feature" {
				return e.structureOwnedFilter(element, rangeClass, false)
			}
		}
	case "Annotation":
		switch name {
		case "annotatingElement":
			return e.structureAnnotationAnnotatingElement(element)
		case "ownedAnnotatingElement":
			return e.structureAnnotationOwnedAnnotatingElement(element)
		case "owningAnnotatingElement":
			return e.structureAnnotationOwningAnnotatingElement(element)
		}
	case "Usage":
		switch name {
		case "owningUsage":
			return e.structureOwningTypeOf(element, "Usage")
		case "owningDefinition":
			return e.structureOwningTypeOf(element, "Definition")
		case "usage":
			value, handled, ok := e.structureFilteredEffectiveFeatures(element, "Usage")
			if !handled || !ok {
				e.recordUnsupportedReason(
					element, "Usage", name,
					Reason{
						Category: ReasonUnrepresentedEndpoint,
						Detail:   "Usage::usage effective FeatureMembership memberElement endpoints are unavailable",
					},
				)
			}
			return value, handled, ok
		case "directedUsage":
			return e.structureDirectedUsages(element)
		case "variant", "variantMembership":
			return e.structureVariantProperty(element, class, name)
		case "isReference", "mayTimeVary":
			return e.semanticBooleanAttribute(element, name)
		}
		if strings.HasPrefix(name, "nested") {
			return e.structureFilteredOwnedFeatures(element, name, "nested")
		}
	case "AcceptActionUsage":
		switch name {
		case "payloadParameter":
			return e.structureFirstParameter(element)
		case "payloadArgument":
			return e.structureActionArgument(element, "payloadArgument", 1)
		case "receiverArgument":
			return e.structureActionArgument(element, "receiverArgument", 2)
		}
	case "AssignmentActionUsage":
		switch name {
		case "referent":
			return e.structureAssignmentReferent(element)
		case "targetArgument":
			return e.structureControlArgument(element, "target")
		case "valueExpression":
			return e.structureActionArgument(element, "valueExpression", 2)
		}
	case "TerminateActionUsage":
		if name == "terminatedOccurrenceArgument" {
			return e.structureControlArgument(element, "terminatedOccurrence")
		}
	case "IfActionUsage":
		switch name {
		case "ifArgument":
			return e.structureInputParameterOfKind(element, 1, "Expression")
		case "thenAction":
			return e.structureInputParameterOfKind(element, 2, "ActionUsage")
		case "elseAction":
			return e.structureInputParameterOfKind(element, 3, "ActionUsage")
		}
	case "LoopActionUsage":
		if name == "bodyAction" {
			return e.structureInputParameterOfKind(element, 2, "ActionUsage")
		}
	case "WhileLoopActionUsage":
		switch name {
		case "whileArgument":
			return e.structureInputParameterOfKind(element, 1, "Expression")
		case "untilArgument":
			return e.structureInputParameterOfKind(element, 3, "Expression")
		}
	case "SendActionUsage":
		switch name {
		case "payloadArgument":
			return e.structureActionArgument(element, "payloadArgument", 1)
		case "senderArgument":
			return e.structureActionArgument(element, "senderArgument", 2)
		case "receiverArgument":
			return e.structureActionArgument(element, "receiverArgument", 3)
		}
	case "ForLoopActionUsage":
		switch name {
		case "loopVariable":
			return e.structureLoopVariable(element)
		case "seqArgument":
			return e.structureActionArgument(element, "seqArgument", 1)
		}
	case "EventOccurrenceUsage":
		if name == "eventOccurrence" {
			return e.structureReferencedTarget(element, class, name, "OccurrenceUsage")
		}
	case "SatisfyRequirementUsage":
		switch name {
		case "satisfyingFeature":
			return e.structureSatisfyingFeature(element)
		case "satisfiedRequirement":
			return e.structureReferencedTarget(element, class, name, "RequirementUsage")
		}
	case "IncludeUseCaseUsage":
		if name == "useCaseIncluded" {
			return e.structureReferencedTarget(element, class, name, "UseCaseUsage")
		}
	case "ConnectionDefinition":
		if name == "connectionEnd" {
			return e.structureRedefinedEnds(element, class, name, "Usage")
		}
	case "InterfaceDefinition":
		if name == "interfaceEnd" {
			return e.structureRedefinedEnds(element, class, name, "PortUsage")
		}
	case "EnumerationDefinition":
		if name == "enumeratedValue" {
			return e.structureEnumeratedValues(element)
		}
	case "PerformActionUsage":
		if name == "performedAction" {
			return e.structureReferencedTarget(element, class, name, "ActionUsage")
		}
	case "ExhibitStateUsage":
		if name == "exhibitedState" {
			return e.structureReferencedTarget(element, class, name, "StateUsage")
		}
	case "AssertConstraintUsage":
		if name == "assertedConstraint" {
			return e.structureReferencedTarget(element, class, name, "ConstraintUsage")
		}
	case "Package":
		if name == "filterCondition" {
			return e.structureFilterConditions(element)
		}
	case "BooleanExpression":
		if name == "predicate" {
			return e.structurePredicate(element)
		}
	case "MetadataFeature":
		if name == "metaclass" {
			return e.structureMetaclass(element)
		}
	case "CalculationDefinition":
		if name == "calculation" {
			return e.structureFilteredEffectiveFeatures(element, "CalculationUsage")
		}
	case "Definition":
		switch name {
		case "usage":
			return e.structureFilteredEffectiveFeatures(element, "Usage")
		case "directedUsage":
			return e.structureDirectedUsages(element)
		case "variant", "variantMembership":
			return e.structureVariantProperty(element, class, name)
		}
		if _, supported := e.ownedUsageMetaclass(name); supported {
			return e.structureFilteredOwnedFeatures(element, name, "owned")
		}
	case "ActionDefinition":
		if name == "action" {
			return e.structureFilteredEffectiveFeatures(element, "ActionUsage")
		}
	case "AllocationDefinition":
		if name == "allocation" {
			return e.structureFilteredEffectiveFeatures(element, "AllocationUsage")
		}
	case "RenderingDefinition":
		if name == "rendering" {
			return e.structureFilteredEffectiveFeatures(element, "RenderingUsage")
		}
	case "Classifier":
		if name == "ownedSubclassification" {
			return e.structureOwnedFilter(element, "Subclassification", false)
		}
	case "Behavior":
		switch name {
		case "step":
			return e.structureFilteredEffectiveFeatures(element, "Step")
		case "parameter":
			return e.structureBehaviorParameters(element)
		}
	case "Step":
		switch name {
		case "behavior":
			return e.structureTypedFeatureTypes(element, "Behavior", false)
		case "parameter":
			return e.structureStepParameters(element)
		}
	case "CaseDefinition", "CaseUsage":
		return e.structureCaseProperty(element, name)
	case "RequirementDefinition", "RequirementUsage":
		return e.structureRequirementProperty(element, name)
	case "ViewDefinition", "ViewUsage":
		return e.structureViewProperty(element, class, name)
	case "StateDefinition", "StateUsage":
		return e.structureStateProperty(element, name)
	case "TransitionUsage":
		return e.structureTransitionProperty(element, name)
	case "Flow":
		return e.structureFlowProperty(element, name)
	case "FeatureReferenceExpression":
		if name == "referent" {
			return e.structureFeatureReferenceReferent(element)
		}
	case "UseCaseDefinition", "UseCaseUsage":
		if name == "includedUseCase" {
			return e.structureIncludedUseCases(element, class)
		}
	case "AnalysisCaseDefinition", "AnalysisCaseUsage":
		if name == "resultExpression" {
			return e.structureResultExpression(element, class)
		}
	case "VerificationCaseDefinition", "VerificationCaseUsage":
		if name == "verifiedRequirement" {
			return e.structureVerifiedRequirements(element, class)
		}
	case "ViewpointDefinition", "ViewpointUsage":
		if name == "viewpointStakeholder" {
			return e.structureViewpointStakeholders(element, class)
		}
	case "MetadataAccessExpression":
		if name == "referencedElement" {
			return e.structureMetadataAccessReferencedElement(element)
		}
	case "FeatureChainExpression":
		switch name {
		case "targetFeature":
			return e.structureFeatureReferenceReferent(element)
		case "operator":
			return stringValue("."), true, true
		}
	case "Association":
		switch name {
		case "relatedType", "sourceType", "targetType":
			return e.structureAssociationTypes(element, name)
		case "associationEnd":
			return e.structureRedefinedEnds(element, class, name, "Feature")
		}
	case "ConstructorExpression":
		if name == "argument" {
			return e.structureConstructorArguments(element)
		}
	case "LiteralExpression":
		if name == "isModelLevelEvaluable" {
			return e.structureLiteralModelLevelEvaluable(element)
		}
	case "Expression":
		switch name {
		case "function":
			expressionNode := expressionNodeOf(element)
			if operator, ok := expressionNode.(*ast.OperatorExpr); ok {
				if e.model == nil {
					e.recordUnsupportedReason(
						element, "Expression", name,
						Reason{
							Category: ReasonMissingSemanticModel,
							Detail:   "Expression::function operator resolution requires a semantic model",
						},
					)
					return Value{}, true, false
				}
				function := e.model.OperatorFunction(operator.Operator)
				if function == nil {
					e.recordUnsupportedReason(
						element, "Expression", name,
						Reason{
							Category: ReasonUnresolvedOperatorFunction,
							Detail:   "Expression::function operator has no resolved library function",
						},
					)
					return Value{}, true, false
				}
				return elementValue(ElementOf(function)), true, true
			}
			if index, ok := expressionNode.(*ast.IndexExpr); ok {
				if e.model == nil {
					e.recordUnsupportedReason(
						element, "Expression", name,
						Reason{
							Category: ReasonMissingSemanticModel,
							Detail:   "Expression::function operator resolution requires a semantic model",
						},
					)
					return Value{}, true, false
				}
				function := e.model.IndexFunction(index)
				if function == nil {
					e.recordUnsupportedReason(
						element, "Expression", name,
						Reason{
							Category: ReasonUnresolvedOperatorFunction,
							Detail:   fmt.Sprintf("Expression::function operator '%s' has no resolved library function", index.OperatorSpelling()),
						},
					)
					return Value{}, true, false
				}
				return elementValue(ElementOf(function)), true, true
			}
			if _, ok := expressionNode.(*ast.SequenceExpr); ok {
				if e.model == nil {
					e.recordUnsupportedReason(
						element, "Expression", name,
						Reason{
							Category: ReasonMissingSemanticModel,
							Detail:   "Expression::function operator resolution requires a semantic model",
						},
					)
					return Value{}, true, false
				}
				function := e.model.OperatorFunctionNamed(",")
				if function == nil {
					e.recordUnsupportedReason(
						element, "Expression", name,
						Reason{
							Category: ReasonUnresolvedOperatorFunction,
							Detail:   "Expression::function operator ',' has no resolved library function",
						},
					)
					return Value{}, true, false
				}
				return elementValue(ElementOf(function)), true, true
			}
			if _, ok := expressionNode.(*ast.FeatureChainExpr); ok {
				if e.model == nil {
					e.recordUnsupportedReason(
						element, "Expression", name,
						Reason{
							Category: ReasonMissingSemanticModel,
							Detail:   "Expression::function operator resolution requires a semantic model",
						},
					)
					return Value{}, true, false
				}
				function := e.model.OperatorFunctionNamed(".")
				if function == nil {
					e.recordUnsupportedReason(
						element, "Expression", name,
						Reason{
							Category: ReasonUnresolvedOperatorFunction,
							Detail:   "Expression::function operator '.' has no resolved library function",
						},
					)
					return Value{}, true, false
				}
				return elementValue(ElementOf(function)), true, true
			}
			function, handled, ok := e.structureTypedFeatureTypes(element, "Function", true)
			if !handled || !ok || function.Kind != NullValue {
				return function, handled, ok
			}
			instantiated, ok := e.instantiationExpressionProperty(element, "instantiatedType")
			if !ok {
				if _, invocation := expressionNode.(*ast.InvocationExpr); invocation {
					e.recordUnsupportedReason(
						element, "Expression", name,
						Reason{
							Category:   ReasonDependsOnUnsupported,
							Dependency: "InstantiationExpression::instantiatedType",
						},
					)
					return Value{}, true, false
				}
				return function, true, true
			}
			if instantiated.Kind != ElementValue {
				return function, true, true
			}
			isFunction, known := e.isMetaclass(instantiated.Element, "Function")
			if !known {
				e.recordUnsupportedReason(
					element, "Expression", name,
					Reason{
						Category: ReasonUnrepresentedElement,
						Detail:   "Expression::function instantiatedType has no represented metaclass",
					},
				)
				return Value{}, true, false
			}
			if isFunction {
				return instantiated, true, true
			}
			return function, true, true
		case "result":
			return e.structureResultFeatures(element, "Expression", "result")
		case "isModelLevelEvaluable":
			return e.structureExpressionModelLevelEvaluable(element)
		}
	case "InstantiationExpression":
		switch name {
		case "argument":
			value, handled, ok := e.structureInvocationArguments(element)
			if !handled || !ok {
				e.recordUnsupportedReason(
					element, "InstantiationExpression", name,
					Reason{
						Category: ReasonIncompleteStructure,
						Detail:   "InstantiationExpression::argument actual arguments cannot be bound to formal input Parameters",
					},
				)
			}
			return value, handled, ok
		case "instantiatedType":
			value, ok := e.instantiationExpressionProperty(element, name)
			return value, true, ok
		}
	case "Function":
		switch name {
		case "expression":
			return e.structureFilteredEffectiveFeatures(element, "Expression")
		case "result":
			return e.structureResultFeatures(element, "Function", "result")
		case "isModelLevelEvaluable":
			return e.structureFunctionModelLevelEvaluable(element)
		}
	case "Connector":
		switch name {
		case "connectorEnd":
			return e.structureEffectiveEndFeatures(element, "Connector", "connectorEnd")
		case "relatedFeature":
			return e.structureConnectorRelatedFeatures(element)
		case "sourceFeature":
			return e.structureConnectorEndpoint(element, "source")
		case "targetFeature":
			return e.structureConnectorEndpoint(element, "target")
		case "association":
			return e.structureTypedFeatureTypes(element, "Association", false)
		case "defaultFeaturingType":
			return e.structureFeaturingTypes(
				element, make(map[ElementKey]bool), "Connector", "defaultFeaturingType",
			)
		default:
			return e.structureRelationshipProperty(element, class, name)
		}
	case "ConjugatedPortDefinition":
		switch name {
		case "ownedPortConjugator":
			conjugators, handled, ok := e.structureOwnedFilter(element, "PortConjugation", false)
			if !handled || !ok {
				return Value{}, true, false
			}
			return structurePropertyCardinality(conjugators.Values, true)
		case "originalPortDefinition":
			namespace, handled, ok := e.structureOwningNamespace(element)
			if !handled || !ok || namespace.Kind != ElementValue {
				return namespace, true, ok
			}
			isPortDefinition, known := e.isMetaclass(namespace.Element, "PortDefinition")
			if !known {
				return Value{}, true, false
			}
			if !isPortDefinition {
				return nullValue(), true, true
			}
			return namespace, true, true
		}
	case "PortDefinition":
		if name == "conjugatedPortDefinition" {
			memberships, handled, ok := e.structureOwnedFilter(element, "Membership", true)
			if !handled || !ok {
				return Value{}, true, false
			}
			var members []Element
			for _, membership := range memberships.Values {
				if membership.Kind != MembershipValue {
					return Value{}, true, false
				}
				found, ok := e.structureMembershipMembers(MembershipElement(membership.Membership))
				if !ok {
					return Value{}, true, false
				}
				members = append(members, found...)
			}
			filtered, ok := e.structureFilterElements(members, "ConjugatedPortDefinition")
			if !ok {
				return Value{}, true, false
			}
			return structurePropertyCardinality(filtered, true)
		}
	case "ConjugatedPortTyping":
		switch name {
		case "conjugatedPortDefinition":
			return e.structureConjugatedPortTypingTarget(element)
		case "portDefinition":
			conjugated, handled, ok := e.structureConjugatedPortTypingTarget(element)
			if !handled || !ok || conjugated.Kind == NullValue {
				return conjugated, true, ok
			}
			if conjugated.Kind != ElementValue {
				return Value{}, true, false
			}
			value, ok := e.Property(conjugated.Element, "ConjugatedPortDefinition", "originalPortDefinition")
			return value, true, ok
		}
	case "PortConjugation":
		if name == "conjugatedPortDefinition" {
			return e.structureRelationshipOwner(element, "ConjugatedPortDefinition")
		}
	case "MultiplicityRange":
		switch name {
		case "bound":
			return e.structureMultiplicityBounds(element, name)
		case "lowerBound", "upperBound":
			return e.structureMultiplicityBounds(element, name)
		}
	}
	if structure.Specializes(class, "Relationship") {
		return e.structureRelationshipProperty(element, class, name)
	}
	if strings.HasPrefix(name, "owned") {
		if rangeClass, ok := structureRange(class, name); ok {
			return e.structureOwnedFilter(element, rangeClass, false)
		}
	}
	return Value{}, false, false
}

func (e *Evaluator) structureMembershipProperty(element Element, class, name string) (Value, bool, bool) {
	switch name {
	case "name":
		return e.structureName(element, "name")
	case "shortName":
		return e.structureName(element, "shortName")
	case "ownedMemberName":
		// ownedMemberName redefines memberName (KerML 8.3.2.4.8): a stated memberName is it.
		if stated, ok := e.options.Structure.Attribute(element, "memberName"); ok && stated.Kind == StringValue {
			return stated, true, true
		}
		value, handled, ok := e.structureMemberName(element, "", "name")
		if handled && !ok {
			e.recordUnsupportedReason(
				element, "OwningMembership", "ownedMemberName",
				Reason{Category: ReasonDependsOnUnsupported, Dependency: elementNameProperty},
			)
		}
		return value, handled, ok
	case "ownedMemberShortName":
		if stated, ok := e.options.Structure.Attribute(element, "memberShortName"); ok && stated.Kind == StringValue {
			return stated, true, true
		}
		value, handled, ok := e.structureMemberName(element, "", "shortName")
		if handled && !ok {
			e.recordUnsupportedReason(
				element, "OwningMembership", "ownedMemberShortName",
				Reason{Category: ReasonDependsOnUnsupported, Dependency: "Element::shortName"},
			)
		}
		return value, handled, ok
	case "memberName", "memberShortName":
		isOwningMembership, known := e.isMetaclass(element, "OwningMembership")
		if !known {
			return Value{}, true, false
		}
		if isOwningMembership {
			memberProperty := "name"
			redefiningProperty := "ownedMemberName"
			if name == "memberShortName" {
				memberProperty = "shortName"
				redefiningProperty = "ownedMemberShortName"
			}
			value, handled, ok := e.structureMemberName(element, "", memberProperty)
			if handled && !ok {
				e.recordUnsupportedReason(
					element, "Membership", name,
					Reason{
						Category:   ReasonDependsOnUnsupported,
						Dependency: "OwningMembership::" + redefiningProperty,
					},
				)
			}
			return value, handled, ok
		}
		return e.structureAttribute(element, name)
	case "featureWithValue":
		values, ok := e.relationshipEndpoints(element, "membershipOwningNamespace")
		if !ok {
			return Value{}, true, false
		}
		filtered, ok := e.structureFilterValues(values, "Feature")
		if !ok {
			return Value{}, true, false
		}
		return structurePropertyCardinality(filtered, true)
	case "value":
		values, ok := e.relationshipEndpoints(element, "memberElement")
		if !ok {
			return Value{}, true, false
		}
		filtered, ok := e.structureFilterValues(values, "Expression")
		if !ok {
			return Value{}, true, false
		}
		return structurePropertyCardinality(filtered, true)
	case "memberElementId", "ownedMemberElementId":
		members, ok := e.structureMembershipMembers(element)
		if !ok || len(members) != 1 {
			e.recordUnsupportedReason(
				element, class, name,
				Reason{
					Category: ReasonUnrepresentedEndpoint,
					Detail:   class + "::" + name + " requires exactly one represented memberElement",
				},
			)
			return Value{}, true, false
		}
		// memberElementId = memberElement.elementId (KerML 8.3.2.4.3): a stated elementId
		// is it; the subject's id stands in only where the graph states none.
		if stated, ok := e.options.Structure.Attribute(members[0], "elementId"); ok &&
			stated.Kind == StringValue && stated.String != "" {
			return stated, true, true
		}
		identity, ok := e.options.Structure.(ElementIdentityStructure)
		if !ok {
			e.recordUnsupportedReason(
				element, class, name,
				Reason{
					Category: ReasonUnrepresentedElement,
					Detail:   class + "::" + name + " Structure does not provide memberElement identity",
				},
			)
			return Value{}, true, false
		}
		id, ok := identity.ElementIdentity(members[0])
		if !ok || id == "" {
			e.recordUnsupportedReason(
				element, class, name,
				Reason{
					Category: ReasonUnrepresentedElement,
					Detail:   class + "::" + name + " memberElement has no stable identity",
				},
			)
			return Value{}, true, false
		}
		return stringValue(id), true, true
	case "verifiedRequirement", "referencedConstraint", "referencedConcern", "referencedRendering":
		return e.structureReferencedMember(element, map[string]string{
			"verifiedRequirement":  "RequirementUsage",
			"referencedConstraint": "ConstraintUsage",
			"referencedConcern":    "ConcernUsage",
			"referencedRendering":  "RenderingUsage",
		}[name])
	case "memberElement", "ownedMemberElement", "ownedMemberFeature",
		"ownedMemberParameter", "ownedActorParameter", "ownedSubjectParameter",
		"ownedStakeholderParameter", "ownedResultExpression",
		"ownedObjectiveRequirement", "ownedRequirement", "ownedVariantUsage",
		"ownedConstraint", "ownedConcern", "ownedRendering",
		"action", "transitionFeature", "condition":
		expected := map[string]string{
			"ownedMemberElement":        "",
			"ownedMemberFeature":        "Feature",
			"ownedMemberParameter":      "Feature",
			"ownedActorParameter":       "PartUsage",
			"ownedStakeholderParameter": "PartUsage",
			"ownedSubjectParameter":     "Usage",
			"ownedResultExpression":     "Expression",
			"ownedObjectiveRequirement": "RequirementUsage",
			"ownedRequirement":          "RequirementUsage",
			"ownedVariantUsage":         "Usage",
			"ownedConstraint":           "ConstraintUsage",
			"ownedConcern":              "ConcernUsage",
			"ownedRendering":            "RenderingUsage",
			"action":                    "ActionUsage",
			"transitionFeature":         "Step",
			"condition":                 "Expression",
		}[name]
		members, ok := e.structureMembershipMembers(element)
		if !ok {
			return Value{}, true, false
		}
		if expected == "" {
			return structureSingle(members), true, true
		}
		filtered, ok := e.structureFilterElements(members, expected)
		if !ok {
			return Value{}, true, false
		}
		return structurePropertyCardinality(filtered, true)
	case "owningType":
		return e.structureRelationshipOwner(element, "Type")
	}
	return e.structureRelationshipProperty(element, class, name)
}

func (e *Evaluator) structureFeatureChaining(element Element) (Value, bool, bool) {
	unsupported := func(reason Reason) (Value, bool, bool) {
		e.recordUnsupportedReason(element, "Feature", "chainingFeature", reason)
		return Value{}, true, false
	}
	relationships, handled, ok := e.structureOwnedFilter(element, "FeatureChaining", false)
	if !handled || !ok {
		return unsupported(Reason{
			Category: ReasonMissingStructure,
			Detail:   "Feature::chainingFeature owned FeatureChaining relationships are unavailable",
		})
	}
	var values []Value
	for _, relationship := range relationships.Values {
		if relationship.Kind != ElementValue {
			return unsupported(Reason{
				Category: ReasonUnrepresentedElement,
				Detail:   "Feature::chainingFeature FeatureChaining relationship is not represented as an Element",
			})
		}
		endpoints, ok := e.relationshipEndpoints(relationship.Element, "chainingFeature")
		if !ok {
			if e.hasUnresolvedRelatedElement(relationship.Element, "chainingFeature") {
				return unsupported(Reason{
					Category: ReasonUnresolvedReference,
					Detail:   "Feature::chainingFeature target reference is unresolved",
				})
			}
			return unsupported(Reason{
				Category: ReasonUnrepresentedEndpoint,
				Detail:   "Feature::chainingFeature target is unavailable in Structure",
			})
		}
		if len(endpoints) == 0 {
			return unsupported(Reason{
				Category: ReasonUnrepresentedEndpoint,
				Detail:   "Feature::chainingFeature has no represented target",
			})
		}
		filtered, ok := e.structureFilterValues(endpoints, "Feature")
		if !ok {
			return unsupported(Reason{
				Category: ReasonUnrepresentedElement,
				Detail:   "Feature::chainingFeature target metaclass is unavailable",
			})
		}
		values = append(values, filtered...)
	}
	return sequence(values...), true, true
}

func (e *Evaluator) structureCrossFeature(element Element) (Value, bool, bool) {
	relationships, handled, ok := e.structureOwnedFilter(element, "CrossSubsetting", false)
	if !handled || !ok {
		return Value{}, true, false
	}
	var values []Value
	for _, relationship := range relationships.Values {
		endpoints, ok := e.relationshipEndpoints(relationship.Element, "crossedFeature")
		if !ok {
			return Value{}, true, false
		}
		filtered, ok := e.structureFilterValues(endpoints, "Feature")
		if !ok {
			return Value{}, true, false
		}
		values = append(values, filtered...)
	}
	return structurePropertyCardinality(values, true)
}

func (e *Evaluator) structureCaseProperty(element Element, property string) (Value, bool, bool) {
	switch property {
	case "actorParameter":
		return e.structureEffectiveMembershipMembers(element, "ActorMembership", "ownedActorParameter", "PartUsage", false)
	case "subjectParameter":
		return e.structureEffectiveMembershipMembers(element, "SubjectMembership", "ownedSubjectParameter", "Usage", true)
	case "objectiveRequirement":
		return e.structureEffectiveMembershipMembers(element, "ObjectiveMembership", "ownedObjectiveRequirement", "RequirementUsage", true)
	}
	return Value{}, false, false
}

func (e *Evaluator) structureRequirementProperty(element Element, property string) (Value, bool, bool) {
	switch property {
	case "actorParameter":
		return e.structureEffectiveMembershipMembers(element, "ActorMembership", "ownedActorParameter", "PartUsage", false)
	case "stakeholderParameter":
		return e.structureEffectiveMembershipMembers(element, "StakeholderMembership", "ownedStakeholderParameter", "PartUsage", false)
	case "subjectParameter":
		value, handled, ok := e.structureEffectiveMembershipMembers(
			element, "SubjectMembership", "ownedSubjectParameter", "Usage", true,
		)
		if !handled || !ok {
			e.recordUnsupportedReason(
				element, "RequirementUsage", "subjectParameter",
				Reason{
					Category: ReasonUnrepresentedEndpoint,
					Detail:   "RequirementUsage::subjectParameter SubjectMembership ownedSubjectParameter endpoint is unavailable",
				},
			)
		}
		return value, handled, ok
	case "framedConcern":
		return e.structureOwnedMembershipMembers(element, "FramedConcernMembership", "ownedConcern", "ConcernUsage", false)
	case "assumedConstraint":
		return e.structureRequirementConstraints(element, "assumption")
	case "requiredConstraint":
		return e.structureRequirementConstraints(element, "requirement")
	case "text":
		return e.structureDocumentationText(element)
	}
	return Value{}, false, false
}

func (e *Evaluator) structureEffectiveMembershipMembers(element Element, membershipClass, property, expected string, single bool) (Value, bool, bool) {
	memberships, handled, ok := e.structureEffectiveFeatureMemberships(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	var values []Value
	for _, value := range memberships.Values {
		if value.Kind != MembershipValue {
			return Value{}, true, false
		}
		membership := MembershipElement(value.Membership)
		matches, known := e.isMetaclass(membership, membershipClass)
		if !known {
			return Value{}, true, false
		}
		if !matches {
			continue
		}
		related, ok := e.structureMembershipMembers(membership)
		if !ok {
			return Value{}, true, false
		}
		filtered, ok := e.structureFilterElements(related, expected)
		if !ok {
			return Value{}, true, false
		}
		values = append(values, filtered...)
	}
	return structurePropertyCardinality(values, single)
}

func (e *Evaluator) structureOwnedMembershipMembers(element Element, membershipClass, property, expected string, single bool) (Value, bool, bool) {
	memberships, handled, ok := e.structureOwnedFilter(element, membershipClass, true)
	if !handled || !ok {
		return Value{}, true, false
	}
	var values []Value
	for _, value := range memberships.Values {
		membership := MembershipElement(value.Membership)
		related, ok := e.structureMembershipMembers(membership)
		if !ok {
			return Value{}, true, false
		}
		filtered, ok := e.structureFilterElements(related, expected)
		if !ok {
			return Value{}, true, false
		}
		values = append(values, filtered...)
	}
	return structurePropertyCardinality(values, single)
}

func (e *Evaluator) structureRequirementConstraints(element Element, kind string) (Value, bool, bool) {
	memberships, handled, ok := e.structureOwnedFilter(element, "RequirementConstraintMembership", true)
	if !handled || !ok {
		return Value{}, true, false
	}
	var values []Value
	for _, value := range memberships.Values {
		membership := MembershipElement(value.Membership)
		memberKind, ok := e.options.Structure.Attribute(membership, "kind")
		if !ok || memberKind.Kind != StringValue {
			return Value{}, true, false
		}
		if memberKind.String != kind {
			continue
		}
		related, ok := e.structureMembershipMembers(membership)
		if !ok {
			return Value{}, true, false
		}
		filtered, ok := e.structureFilterElements(related, "ConstraintUsage")
		if !ok {
			return Value{}, true, false
		}
		values = append(values, filtered...)
	}
	return sequence(values...), true, true
}

func (e *Evaluator) structureDocumentationText(element Element) (Value, bool, bool) {
	documentation, handled, ok := e.structureOwnedElementFilter(element, "Documentation")
	if !handled || !ok {
		return Value{}, true, false
	}
	var values []Value
	for _, value := range documentation.Values {
		if value.Kind != ElementValue {
			return Value{}, true, false
		}
		body, ok := e.options.Structure.Attribute(value.Element, "body")
		if !ok {
			return Value{}, true, false
		}
		if body.Kind == SequenceValue {
			for _, item := range body.Values {
				if item.Kind != StringValue {
					return Value{}, true, false
				}
				values = append(values, item)
			}
		} else if body.Kind == StringValue {
			values = append(values, body)
		} else {
			return Value{}, true, false
		}
	}
	return sequence(values...), true, true
}

func (e *Evaluator) structureStateProperty(element Element, property string) (Value, bool, bool) {
	if property == "state" {
		return e.structureFilteredEffectiveFeatures(element, "StateUsage")
	}
	expectedKind := map[string]string{
		"doAction":    "do",
		"entryAction": "entry",
		"exitAction":  "exit",
	}[property]
	if expectedKind == "" {
		return Value{}, false, false
	}
	memberships, handled, ok := e.structureOwnedFilter(element, "StateSubactionMembership", true)
	if !handled || !ok {
		return Value{}, true, false
	}
	var actions []Value
	for _, value := range memberships.Values {
		membership := MembershipElement(value.Membership)
		kind, ok := e.options.Structure.Attribute(membership, "kind")
		if !ok || kind.Kind != StringValue {
			return Value{}, true, false
		}
		if kind.String != expectedKind {
			continue
		}
		related, ok := e.structureMembershipMembers(membership)
		if !ok {
			return Value{}, true, false
		}
		filtered, ok := e.structureFilterElements(related, "ActionUsage")
		if !ok {
			return Value{}, true, false
		}
		actions = append(actions, filtered...)
	}
	return structurePropertyCardinality(actions, true)
}

func (e *Evaluator) structureTransitionProperty(element Element, property string) (Value, bool, bool) {
	switch property {
	case "source", "target":
		return e.structureTransitionEndpoint(element, property)
	case "succession":
		return e.structureOwnedRelatedType(element, "Succession", true)
	case "triggerAction":
		return e.structureTransitionActions(element, "trigger", "AcceptActionUsage")
	case "effectAction":
		return e.structureTransitionActions(element, "effect", "ActionUsage")
	case "guardExpression":
		return e.structureTypedRelatedValues(element, property, "Expression", false)
	}
	return Value{}, false, false
}

func (e *Evaluator) structureInvocationOperand(element Element) (Value, bool, bool) {
	invocation, ok := element.Node.(*ast.InvocationExpr)
	if !ok {
		operands, known := e.options.Structure.RelatedElements(element, "operand")
		if !known {
			e.recordUnsupportedReason(
				element, "InvocationExpression", "operand",
				Reason{
					Category: ReasonMissingStructure,
					Detail:   "InvocationExpression::operand receiver is not represented in Structure",
				},
			)
			return Value{}, true, false
		}
		value, _, ok := e.structureFilterRelated(operands, "Expression", false)
		if !ok {
			e.recordUnsupportedReason(
				element, "InvocationExpression", "operand",
				Reason{
					Category: ReasonUnrepresentedEndpoint,
					Detail:   "InvocationExpression::operand does not resolve to Expression elements",
				},
			)
		}
		return value, true, ok
	}
	if invocation.Operand == nil {
		return sequence(), true, true
	}
	operand := Element{Node: invocation.Operand, Container: element.Container}
	isExpression, known := e.isMetaclass(operand, "Expression")
	if !known || !isExpression {
		return Value{}, true, false
	}
	return sequence(elementValue(operand)), true, true
}

func (e *Evaluator) structureTransitionEndpoint(element Element, endpoint string) (Value, bool, bool) {
	if e.hasUnresolvedRelatedElement(element, endpoint) {
		e.recordUnsupportedReason(element, "TransitionUsage", endpoint, Reason{
			Category: ReasonUnresolvedReference,
			Detail:   "compact transition endpoint is unresolved",
		})
		return Value{}, true, false
	}
	if e.hasStatedRelatedElement(element, endpoint) {
		related, ok := e.statedRelatedElements(element, endpoint)
		if !ok || len(related) == 0 {
			e.recordUnsupportedReason(element, "TransitionUsage", endpoint, Reason{
				Category: ReasonUnresolvedReference,
				Detail:   "stated compact transition endpoint is unresolved",
			})
			return Value{}, true, false
		}
		filtered, ok := e.structureFilterElements(related, "ActionUsage")
		if !ok {
			e.recordUnsupportedReason(element, "TransitionUsage", endpoint, Reason{
				Category: ReasonUnresolvedReference,
				Detail:   "stated compact transition endpoint has an unresolved range",
			})
			return Value{}, true, false
		}
		return structurePropertyCardinality(filtered, true)
	}
	node := e.structureNodeOf(element)
	owner, known := e.structureSemanticOwnerSymbol(element)
	if !known {
		e.recordUnsupportedReason(element, "TransitionUsage", endpoint, Reason{
			Category: ReasonUnresolvedReference,
			Detail:   "transition owner is unresolved",
		})
		return Value{}, true, false
	}
	for _, succession := range e.model.ActionSuccessions(owner) {
		if succession.Decl != node {
			continue
		}
		end := succession.Source
		if endpoint == "target" {
			end = succession.Target
		}
		target := end.Symbol
		if target == nil && end.Node != nil {
			if _, final := end.Node.(*ast.FinalNode); final {
				target, known = e.structureFinalNodeSymbol()
				if !known {
					e.recordUnsupportedReason(element, "TransitionUsage", endpoint, Reason{
						Category: ReasonUnresolvedReference,
						Detail:   "final transition endpoint is unresolved",
					})
					return Value{}, true, false
				}
			}
			for _, member := range e.model.MembersOf(owner) {
				if target == nil && member != nil && member.Decl == end.Node {
					target = member
					break
				}
			}
		}
		if target == nil {
			transition, isTransition := node.(*ast.TransitionMember)
			if endpoint == "source" && isTransition && transition.Source == nil {
				return elementValue(ElementOf(owner)), true, true
			}
			detail := "transition endpoint is unresolved"
			if e.hasStatedRelatedElement(element, endpoint) {
				detail += "; compact endpoint is graph-stated"
			}
			e.recordUnsupportedReason(element, "TransitionUsage", endpoint, Reason{
				Category: ReasonUnresolvedReference,
				Detail:   detail,
			})
			return Value{}, true, false
		}
		return elementValue(ElementOf(target)), true, true
	}
	e.recordUnsupportedReason(element, "TransitionUsage", endpoint, Reason{
		Category: ReasonIncompleteStructure,
		Detail:   "transition has no semantic action succession",
	})
	return Value{}, true, false
}

func (e *Evaluator) structureMemberCompletenessReason(sym *symbols.Symbol) Reason {
	if !e.completeRelationships(sym) {
		return Reason{
			Category: ReasonUnresolvedReference,
			Detail:   "specialization or reference subsetting target is unresolved",
		}
	}
	if e.model.SupertypesProvisional(sym) {
		return Reason{
			Category: ReasonIncompleteStructure,
			Detail:   "provisional supertypes leave inherited membership sources unknown",
		}
	}
	if e.model.HasModelSpecializationCycle(sym) {
		return Reason{
			Category: ReasonIncompleteStructure,
			Detail:   "specialization cycle prevents a complete inherited membership set",
		}
	}
	supers := append([]*symbols.Symbol{sym}, e.model.AllSupertypes(sym)...)
	for _, super := range supers {
		if e.model.SupertypesProvisional(super) {
			return Reason{
				Category: ReasonIncompleteStructure,
				Detail:   "supertype has provisional supertypes",
			}
		}
		if e.model.HasModelSpecializationCycle(super) {
			return Reason{
				Category: ReasonIncompleteStructure,
				Detail:   "supertype has a specialization cycle",
			}
		}
		for _, base := range e.model.KindBaseFQNs(super, e.model.DeclaredInKerML(super)) {
			if e.resolver == nil || e.resolver.Index() == nil ||
				len(e.resolver.Index().LookupLibrary(base)) == 0 {
				return Reason{
					Category: ReasonUnresolvedReference,
					Detail:   "cannot resolve supertype base " + base,
				}
			}
		}
	}
	e.model.MemberSources(sym)
	if !e.model.MemberSourcesStable(sym) {
		return Reason{
			Category: ReasonIncompleteStructure,
			Detail:   "inherited membership sources are unstable",
		}
	}
	return Reason{
		Category: ReasonIncompleteStructure,
		Detail:   "inherited membership source set is incomplete",
	}
}

func (e *Evaluator) recordMemberCompletenessFailure(
	element Element, class, property string, sym *symbols.Symbol,
) {
	e.recordUnsupportedReason(
		element, class, property,
		e.structureMemberCompletenessReason(sym),
	)
}

func (e *Evaluator) structureFinalNodeSymbol() (*symbols.Symbol, bool) {
	if e.resolver == nil || e.resolver.Index() == nil {
		return nil, false
	}
	index := e.resolver.Index()
	catalog := identity.LibraryCatalog(index)
	var target *symbols.Symbol
	for _, candidate := range index.LookupLibrary("Actions::Action::done") {
		if _, library := catalog.ElementForSymbol(candidate); !library {
			continue
		}
		if target != nil {
			return nil, false
		}
		target = candidate
	}
	return target, target != nil
}

func (e *Evaluator) structureActionSuccessionFeatures(element Element) (Value, bool, bool) {
	node := structureElementNode(element)
	switch succession := node.(type) {
	case *ast.Usage:
		if succession.Kind != ast.UsageSuccession && !succession.IsSuccessionFlow() ||
			succession.Kind == ast.UsageSuccession && len(succession.ConnectorEnds) != 2 {
			return Value{}, false, true
		}
	case *ast.InitialNode:
		if succession.Successor == nil {
			return Value{}, false, true
		}
	case *ast.SuccessionEdge, *ast.ControlFlowEdge:
	case *ast.TransitionMember:
		if succession.Target == nil {
			return Value{}, false, true
		}
	default:
		return Value{}, false, true
	}
	owners := make([]*symbols.Symbol, 0, 3)
	owner, ownerKnown := e.structureSemanticOwnerSymbol(element)
	if ownerKnown && owner != nil {
		owners = append(owners, owner)
	}
	if element.Container != nil {
		owners = append(owners, element.Container)
		if element.Container.Decl == node {
			if parent := element.Container.Owner(); parent != nil {
				owners = append(owners, parent)
			}
		}
	}
	if owner, found := e.structureActionSuccessionOwner(node); found && owner != nil {
		owners = append(owners, owner)
	}
	if len(owners) == 0 {
		return Value{}, false, false
	}
	seenOwners := make(map[*symbols.Symbol]bool, len(owners))
	for _, owner := range owners {
		if owner == nil || seenOwners[owner] {
			continue
		}
		seenOwners[owner] = true
		for _, succession := range e.model.ActionSuccessions(owner) {
			if succession.Decl != node {
				continue
			}
			values := make([]Value, 0, 2)
			for _, end := range []semantics.ActionSuccessionEnd{succession.Source, succession.Target} {
				target := end.Symbol
				if target == nil && end.Node != nil {
					if _, final := end.Node.(*ast.FinalNode); final {
						finalTarget, ok := e.structureFinalNodeSymbol()
						if !ok {
							return Value{}, true, false
						}
						target = finalTarget
					}
					for _, member := range e.model.MembersOf(owner) {
						if target == nil && member != nil && member.Decl == end.Node {
							target = member
							break
						}
					}
				}
				if target == nil {
					switch end.Node.(type) {
					case *ast.InitialNode, *ast.EntryMember:
						values = append(values, nullValue())
						continue
					}
					if end.Node == nil && end.Symbol == nil && end.Span.Len == 0 {
						switch succession := node.(type) {
						case *ast.InitialNode:
							if len(values) == 0 {
								target = owner
							}
						case *ast.TransitionMember:
							if len(values) == 0 && succession.Source == nil {
								target = owner
							}
						}
						if target == nil {
							values = append(values, nullValue())
							continue
						}
					} else {
						return Value{}, true, false
					}
				}
				values = append(values, elementValue(ElementOf(target)))
			}
			return sequence(values...), true, true
		}
	}
	if !ownerKnown {
		return Value{}, false, false
	}
	return Value{}, false, true
}

func (e *Evaluator) structureActionSuccessionOwner(node ast.Node) (*symbols.Symbol, bool) {
	if node == nil || e.model == nil || e.resolver == nil || e.resolver.Index() == nil {
		return nil, false
	}
	switch succession := node.(type) {
	case *ast.InitialNode, *ast.SuccessionEdge, *ast.ControlFlowEdge, *ast.TransitionMember:
	case *ast.Usage:
		if succession.Kind != ast.UsageSuccession && !succession.IsSuccessionFlow() {
			return nil, false
		}
	default:
		return nil, false
	}
	index := e.resolver.Index()
	visited := make(map[*symbols.Scope]bool)
	var find func(*symbols.Scope) (*symbols.Symbol, bool)
	find = func(scope *symbols.Scope) (*symbols.Symbol, bool) {
		if scope == nil || visited[scope] {
			return nil, false
		}
		visited[scope] = true
		for _, candidate := range scope.AllMembers() {
			if candidate == nil {
				continue
			}
			if semantics.ActionDeclaration(candidate.Decl) {
				for _, succession := range e.model.ActionSuccessions(candidate) {
					if succession.Decl == node && succession.Owner != nil {
						return succession.Owner, true
					}
				}
			}
			if owner, found := find(candidate.Scope); found {
				return owner, true
			}
		}
		for _, child := range scope.Children() {
			if owner, found := find(child); found {
				return owner, true
			}
		}
		return nil, false
	}
	for _, document := range index.WorkspaceDocuments() {
		if owner, found := find(index.DocumentRoot(document)); found {
			return owner, true
		}
	}
	return nil, false
}

// symbolBackedStructure is a Structure whose elements project symbols of the semantic
// model (SymbolStructure), so a rule can read the model's own derivation for them.
type symbolBackedStructure interface {
	SymbolOf(Element) (*symbols.Symbol, bool)
	ElementFor(*symbols.Symbol) Element
}

// structureSymbolOf is the symbol element projects, where the Structure is symbol-backed.
func (e *Evaluator) structureSymbolOf(element Element) (*symbols.Symbol, bool) {
	if element.Symbol != nil {
		return element.Symbol, true
	}
	if resolver, ok := e.options.Structure.(symbolBackedStructure); ok {
		if sym, found := resolver.SymbolOf(element); found && sym != nil {
			return sym, true
		}
	}
	return nil, false
}

func (e *Evaluator) structureSemanticOwnerSymbol(element Element) (*symbols.Symbol, bool) {
	owner, present, known := e.structureOwnerElement(element)
	if !known || !present || e.model == nil {
		return e.structureActionSuccessionOwner(structureElementNode(element))
	}
	if sym, ok := e.structureSymbolOf(owner); ok {
		return sym, true
	}
	if owner.Node == nil {
		return e.structureActionSuccessionOwner(structureElementNode(element))
	}
	var scope *symbols.Scope
	if owner.Container != nil {
		scope = owner.Container.Scope
	}
	symbol, found := e.model.SymbolDeclaring(scope, owner.Node)
	if found && symbol != nil {
		return symbol, true
	}
	return e.structureActionSuccessionOwner(structureElementNode(element))
}

// structureNodeOf is the notation node element stands for: its own, or its
// symbol's declaration where the Structure is symbol-backed.
func (e *Evaluator) structureNodeOf(element Element) ast.Node {
	if node := structureElementNode(element); node != nil {
		return node
	}
	if sym, ok := e.structureSymbolOf(element); ok {
		return sym.Decl
	}
	return nil
}

func structureElementNode(element Element) ast.Node {
	if element.Node != nil {
		return element.Node
	}
	if element.Symbol != nil {
		return element.Symbol.Decl
	}
	return nil
}

func (e *Evaluator) structureOwnedRelatedType(element Element, expected string, single bool) (Value, bool, bool) {
	members, handled, ok := e.structureOwnedMembers(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	var matches []Value
	for _, member := range members.Values {
		if member.Kind != ElementValue {
			return Value{}, true, false
		}
		isExpected, known := e.isMetaclass(member.Element, expected)
		if !known {
			return Value{}, true, false
		}
		if isExpected {
			matches = append(matches, member)
		}
	}
	return structurePropertyCardinality(matches, single)
}

func (e *Evaluator) structureTransitionActions(element Element, kind, expected string) (Value, bool, bool) {
	memberships, handled, ok := e.structureOwnedFilter(element, "TransitionFeatureMembership", true)
	if !handled || !ok {
		return Value{}, true, false
	}
	var actions []Value
	for _, value := range memberships.Values {
		if value.Kind != MembershipValue {
			return Value{}, true, false
		}
		membership := MembershipElement(value.Membership)
		memberKind, ok := e.options.Structure.Attribute(membership, "kind")
		if !ok || memberKind.Kind != StringValue {
			return Value{}, true, false
		}
		if memberKind.String != kind {
			continue
		}
		members, ok := e.structureMembershipMembers(membership)
		if !ok {
			return Value{}, true, false
		}
		filtered, ok := e.structureFilterElements(members, expected)
		if !ok {
			return Value{}, true, false
		}
		actions = append(actions, filtered...)
	}
	return sequence(actions...), true, true
}

func (e *Evaluator) structureFlowProperty(element Element, property string) (Value, bool, bool) {
	switch property {
	case "flowEnd":
		features, handled, ok := e.structureOwnedFeatures(element)
		if !handled || !ok {
			return Value{}, true, false
		}
		return e.structureFilterValuesAsSequence(features.Values, "FlowEnd")
	case "payloadFeature":
		features, handled, ok := e.structureOwnedFeatures(element)
		if !handled || !ok {
			return Value{}, true, false
		}
		return e.structureFilterValuesAsSequence(features.Values, "PayloadFeature")
	case "payloadType":
		features, handled, ok := e.structureFlowProperty(element, "payloadFeature")
		if !handled || !ok {
			return Value{}, true, false
		}
		var types []Value
		for _, feature := range features.Values {
			if feature.Kind != ElementValue {
				return Value{}, true, false
			}
			featureTypes, handled, ok := e.structureFeatureTypes(feature.Element)
			if !handled || !ok {
				return Value{}, true, false
			}
			filtered, ok := e.structureFilterValues(featureTypes.Values, "Classifier")
			if !ok {
				return Value{}, true, false
			}
			types = append(types, filtered...)
		}
		return sequence(uniqueValueSequence(types).Values...), true, true
	case "sourceOutputFeature":
		return e.structureFlowEndFeature(element, 0)
	case "targetInputFeature":
		return e.structureFlowEndFeature(element, 1)
	case "interaction":
		return e.structureTypedFeatureTypes(element, "Interaction", false)
	}
	return Value{}, false, false
}

// structureFlowEndFeature is the first ownedFeature of the flow's connectorEnd at index
// (KerML 8.3.4.9.2 deriveFlowSourceOutputFeature, deriveFlowTargetInputFeature).
func (e *Evaluator) structureFlowEndFeature(element Element, index int) (Value, bool, bool) {
	ends, handled, ok := e.structureEffectiveEndFeatures(element, "Connector", "connectorEnd")
	if !handled || !ok {
		return Value{}, true, false
	}
	if index >= len(ends.Values) {
		return nullValue(), true, true
	}
	if ends.Values[index].Kind != ElementValue {
		return Value{}, true, false
	}
	end := ends.Values[index].Element
	// An inherited library end is described by the semantic model, not the structure.
	if symbol := e.structureLibrarySymbol(end); symbol != nil && e.model != nil {
		owned, ok := e.model.ReflectiveElements(symbol, "ownedFeature")
		if !ok {
			return Value{}, true, false
		}
		if len(owned) == 0 {
			return nullValue(), true, true
		}
		return elementValue(ElementOf(owned[0])), true, true
	}
	features, handled, ok := e.structureOwnedFeatures(end)
	if !handled || !ok {
		return Value{}, true, false
	}
	if len(features.Values) == 0 {
		return nullValue(), true, true
	}
	return features.Values[0], true, true
}

func (e *Evaluator) structureFilterValuesAsSequence(values []Value, expected string) (Value, bool, bool) {
	filtered, ok := e.structureFilterValues(values, expected)
	if !ok {
		return Value{}, true, false
	}
	return sequence(filtered...), true, true
}

// structureRangeMetaclasses maps an owned-relationship collection to the
// metaclass of its members.
var structureRangeMetaclasses = map[string]string{
	"ownedAnnotation":          "Annotation",
	"ownedConjugator":          "Conjugation",
	"ownedCrossSubsetting":     "CrossSubsetting",
	"ownedDifferencing":        "Differencing",
	"ownedDisjoining":          "Disjoining",
	"ownedFeatureChaining":     "FeatureChaining",
	"ownedFeatureInverting":    "FeatureInverting",
	"ownedFeatureMembership":   "FeatureMembership",
	"ownedImport":              "Import",
	"ownedIntersecting":        "Intersecting",
	"ownedMembership":          "Membership",
	"ownedRedefinition":        "Redefinition",
	"ownedReferenceSubsetting": "ReferenceSubsetting",
	"ownedSpecialization":      "Specialization",
	"ownedSubclassification":   "Subclassification",
	"ownedSubsetting":          "Subsetting",
	"ownedTypeFeaturing":       "TypeFeaturing",
	"ownedTyping":              "FeatureTyping",
	"ownedUnioning":            "Unioning",
}

func structureRange(class, property string) (string, bool) {
	metaclass, ok := structureRangeMetaclasses[property]
	return metaclass, ok
}

func (e *Evaluator) structureAttribute(element Element, property string) (Value, bool, bool) {
	value, ok := e.options.Structure.Attribute(element, property)
	if !ok {
		return Value{}, true, false
	}
	return value, true, true
}

func (e *Evaluator) semanticBooleanAttribute(element Element, property string) (Value, bool, bool) {
	sym := e.structureUsageSymbol(element)
	var value bool
	switch property {
	case "isComposite", "isReference":
		composite, handled, ok := e.structureUsageComposite(element)
		if handled {
			if !ok {
				if property == "isReference" {
					reason := Reason{
						Category: ReasonIncompleteStructure,
						Detail:   "Usage::isReference owning Type classification is unavailable",
					}
					if sym == nil || e.model == nil {
						reason = Reason{
							Category: ReasonMissingSemanticModel,
							Detail:   "Usage::isReference has no semantic Usage symbol to determine referentiality",
						}
					}
					e.recordUnsupportedReason(element, "Usage", property, reason)
				}
				return Value{}, true, false
			}
			value = composite
		} else {
			if sym == nil || e.model == nil {
				return Value{}, true, false
			}
			value = e.model.EffectiveIsComposite(sym)
		}
		if property == "isReference" {
			value = !value
		}
	case "isVariable":
		if sym == nil || e.model == nil {
			return Value{}, true, false
		}
		value = e.model.FeatureIsVariable(sym)
	case "mayTimeVary":
		owningType, handled, ok := e.structureOwningType(element)
		if !handled || !ok {
			e.recordUnsupportedReason(
				element, "Usage", "mayTimeVary",
				Reason{
					Category: ReasonIncompleteStructure,
					Detail:   "Usage::mayTimeVary has no resolvable owning Type",
				},
			)
			return Value{}, true, false
		}
		if owningType.Kind != ElementValue {
			return booleanValue(false), true, true
		}
		if sym == nil || e.structureUsageSymbol(owningType.Element) == nil || e.model == nil {
			e.recordUnsupportedReason(
				element, "Usage", "mayTimeVary",
				Reason{
					Category: ReasonUnrepresentedElement,
					Detail:   "Usage::mayTimeVary requires semantic Usage and owning Type symbols",
				},
			)
			return Value{}, true, false
		}
		value = e.model.UsageMayTimeVaryForOwningType(sym, e.structureUsageSymbol(owningType.Element))
	default:
		reflective, ok := e.model.ReflectiveFeatureValue(sym, property)
		if !ok || reflective.Kind != symbols.FilterValueBool {
			return Value{}, true, false
		}
		value = reflective.Bool
	}
	return booleanValue(value), true, true
}

func (e *Evaluator) structureUsageComposite(element Element) (bool, bool, bool) {
	// Feature::isComposite is authored: a graph that states it answers it; a
	// declared symbol's is the semantic model's below.
	if stated, supported := e.options.Structure.(StatedAttributeStructure); supported && element.Symbol == nil {
		if composite, ok := stated.StatedAttribute(element, "isComposite"); ok && composite.Kind == BooleanValue {
			return composite.Boolean, true, true
		}
	}
	// A declared symbol's is the semantic model's, as the export states it.
	if element.Symbol != nil && e.model != nil {
		return e.model.EffectiveIsComposite(element.Symbol), true, true
	}
	controlNode, known := e.isMetaclass(element, "ControlNode")
	if !known {
		return false, true, false
	}
	if controlNode {
		return true, true, true
	}
	// These metaclasses have explicit reference rules in SysML.uml:
	// validateAttributeUsageIsReference (9670–9676),
	// validateEventOccurrenceUsageIsReference (12559–12565),
	// validatePerformActionUsageReference (11964–11973),
	// validateExhibitStateUsageReference (8641–8650),
	// validateIncludeUseCaseUsageReference (15601–15610), and
	// validateReferenceUsageIsReference (14735–14741).
	for _, nonComposite := range []string{
		"AttributeUsage",
		"EventOccurrenceUsage",
		"PerformActionUsage",
		"ExhibitStateUsage",
		"IncludeUseCaseUsage",
		"ReferenceUsage",
	} {
		matches, known := e.isMetaclass(element, nonComposite)
		if !known {
			return false, true, false
		}
		if matches {
			return false, true, true
		}
	}
	if e.options.Structure == nil {
		return false, true, false
	}
	membership, present, known := e.options.Structure.OwningRelationship(element)
	if !known {
		return false, true, false
	}
	if present {
		for _, requiredComposite := range []string{
			"ObjectiveMembership",
			"RequirementConstraintMembership",
		} {
			matches, known := e.isMetaclass(membership, requiredComposite)
			if !known {
				return false, true, false
			}
			if matches {
				return true, true, true
			}
		}
		for _, defaultInputMembership := range []string{
			"SubjectMembership",
			"ActorMembership",
			"StakeholderMembership",
		} {
			matches, known := e.isMetaclass(membership, defaultInputMembership)
			if !known {
				return false, true, false
			}
			if matches {
				return false, true, true
			}
		}
		endMembership, known := e.isMetaclass(membership, "EndFeatureMembership")
		if !known {
			return false, true, false
		}
		if endMembership {
			return false, true, true
		}
	}
	direction, known := e.options.Structure.Attribute(element, "direction")
	if !known {
		return false, true, false
	}
	if direction.Kind != NullValue {
		return false, true, true
	}
	isEnd, known := e.options.Structure.Attribute(element, "isEnd")
	if !known {
		return false, true, false
	}
	if isEnd.Kind == BooleanValue && isEnd.Boolean {
		return false, true, true
	}
	owningType, handled, known := e.structureOwningType(element)
	if !handled || !known {
		return false, true, false
	}
	if owningType.Kind == NullValue {
		if present {
			return false, true, true
		}
		return false, true, false
	}
	if owningType.Kind != ElementValue {
		return false, true, false
	}
	composite, known := e.options.Structure.Attribute(element, "isComposite")
	if !known || composite.Kind != BooleanValue {
		return false, true, false
	}
	return composite.Boolean, true, true
}

// structureName is the element's effective name or short name, computed once
// per element and property: the memberships and the owned collections ask again.
func (e *Evaluator) structureName(element Element, property string) (Value, bool, bool) {
	key := element.Key()
	if value, handled, ok, known := e.memoized(key, memoName, property); known {
		return value, handled, ok
	}
	value, handled, ok := e.structureNameWithSeen(element, property, make(map[ElementKey]bool))
	return e.memoize(key, memoName, property, value, handled, ok)
}

func (e *Evaluator) structureNameWithSeen(element Element, property string, seen map[ElementKey]bool) (Value, bool, bool) {
	effectiveProperty := property
	key := element.Key()
	if seen[key] {
		return nullValue(), true, true
	}
	seen[key] = true
	defer delete(seen, key)
	if property == "name" || property == "shortName" {
		names, declared := e.structureDeclaredIdentifiers(element)
		if !element.IsMembership && declared {
			if property == "name" {
				if names.hasName {
					return stringValue(names.name), true, true
				}
				return nullValue(), true, true
			}
			if names.hasShortName {
				return stringValue(names.shortName), true, true
			}
			return nullValue(), true, true
		}
	}
	if property == "name" {
		isExhibitStateUsage, known := e.isMetaclass(element, "ExhibitStateUsage")
		if known && isExhibitStateUsage {
			if _, handled, ok := e.structureReferencedFeature(element); handled && !ok {
				return nullValue(), true, true
			}
		}
		isConjugatedDefinition, known := e.isMetaclass(element, "ConjugatedPortDefinition")
		if known && isConjugatedDefinition {
			original, ok := e.Property(element, "ConjugatedPortDefinition", "originalPortDefinition")
			if !ok {
				return Value{}, true, false
			}
			if original.Kind != ElementValue {
				return nullValue(), true, true
			}
			name, ok := e.Property(original.Element, "Element", "name")
			if !ok {
				return Value{}, true, false
			}
			if name.Kind != StringValue {
				return nullValue(), true, true
			}
			return stringValue("~" + name.String), true, true
		}
		if !known {
			return Value{}, true, false
		}
	}
	if (property == "name" || property == "shortName") && e.options.Structure != nil {
		declaredProperty := "declaredName"
		otherDeclaredProperty := "declaredShortName"
		if property == "shortName" {
			declaredProperty, otherDeclaredProperty = otherDeclaredProperty, declaredProperty
		}
		if value, ok := e.options.Structure.Attribute(element, declaredProperty); ok &&
			value.Kind == StringValue {
			return value, true, true
		}
		if value, ok := e.options.Structure.Attribute(element, otherDeclaredProperty); ok &&
			value.Kind == StringValue &&
			!(property == "shortName" && element.Symbol != nil &&
				element.Symbol.Naming == symbols.NamedByRedefinition) {
			return nullValue(), true, true
		}
		if property == "name" {
			if structure, ok := e.options.Structure.(derivedNamer); ok {
				if name, present := structure.DerivedName(element); present && name != "" {
					return stringValue(name), true, true
				}
			}
		}
		if property == "name" && element.Symbol != nil && !element.IsMembership &&
			element.Symbol.Naming == symbols.NamedByDeclaration {
			if names, declared := symbolDeclaredNames(element.Symbol); declared && !names.any() {
				return nullValue(), true, true
			}
		}
		if value, handled, ok := e.structureUnmaterializedEndName(element, property); handled {
			return value, true, ok
		}
		if element.Symbol == nil && !element.IsMembership &&
			(property == "name" || property == "shortName") {
			// A library feature the structure only references is the model's to name.
			if element.Node == nil {
				if symbol := e.structureElementSymbol(element); symbol != nil {
					return e.structureNameWithSeen(ElementOf(symbol), effectiveProperty, seen)
				}
			}
			if target, handled, ok := e.structureNamingFeature(element); handled {
				if !ok {
					reason := Reason{
						Category: ReasonIncompleteStructure,
						Detail:   "unnamed feature's naming feature is unavailable",
					}
					if e.structureNamingReferenceUnresolved(element) {
						reason = Reason{
							Category: ReasonUnresolvedReference,
							Detail:   elementMetaclassPrefix + property + " naming reference target is unresolved",
						}
					} else if e.structureNamingRedefinitionUnresolved(element) {
						reason = Reason{
							Category: ReasonUnresolvedReference,
							Detail:   elementMetaclassPrefix + property + " naming Redefinition::redefinedFeature target is unresolved",
						}
					}
					e.recordUnsupportedReason(element, "Element", property, reason)
					return Value{}, true, false
				}
				if target.Symbol != nil || target.Node != nil || target.IsMembership || target.Aspect != "" {
					return e.structureNameWithSeen(target, effectiveProperty, seen)
				}
				return nullValue(), true, true
			}
		}
	}
	if element.Symbol != nil && !element.IsMembership {
		isFeature, known := e.isMetaclass(element, "Feature")
		if !known {
			return Value{}, true, false
		}
		if element.Node != nil && element.Node != element.Symbol.Decl {
			return nullValue(), true, true
		}
		if !isFeature {
			if element.Node != nil && element.Node != element.Symbol.Decl {
				return nullValue(), true, true
			}
			if _, alias := element.Symbol.Decl.(*ast.Alias); alias {
				return nullValue(), true, true
			}
			names, known := symbolDeclaredNames(element.Symbol)
			if !known {
				return nullValue(), true, true
			}
			switch property {
			case "name":
				if names.hasName {
					return stringValue(names.name), true, true
				}
			case "shortName":
				if names.hasShortName {
					return stringValue(names.shortName), true, true
				}
			}
		} else {
			switch property {
			case "name":
				names, declared := symbolDeclaredNames(element.Symbol)
				if declared && names.hasName {
					return stringValue(names.name), true, true
				}
				if declared && names.hasShortName {
					return nullValue(), true, true
				}
				if declared && element.Symbol.Naming == symbols.NamedByDeclaration {
					return nullValue(), true, true
				}
				if target, handled, ok := e.structureNamingFeature(element); handled {
					if !ok {
						e.recordUnresolvedNamingSource(element, property)
						return Value{}, true, false
					}
					if target.Symbol != nil || target.Node != nil || target.IsMembership {
						return e.structureNameWithSeen(target, effectiveProperty, seen)
					}
					if element.Symbol.Naming == symbols.NamedByRedefinition &&
						!e.symbolNamingSourceResolved(element.Symbol) {
						e.recordUnresolvedNamingSource(element, property)
						return Value{}, true, false
					}
					return nullValue(), true, true
				}
				if e.model != nil {
					if name, named := e.model.EffectiveNamed(element.Symbol); named {
						return stringValue(name), true, true
					}
				}
			case "shortName":
				names, declared := symbolDeclaredNames(element.Symbol)
				if declared && names.hasShortName {
					return stringValue(names.shortName), true, true
				}
				if target, handled, ok := e.structureNamingFeature(element); handled {
					if !ok {
						e.recordUnresolvedNamingSource(element, property)
						return Value{}, true, false
					}
					if target.Symbol != nil || target.Node != nil || target.IsMembership {
						return e.structureNameWithSeen(target, effectiveProperty, seen)
					}
					if element.Symbol.Naming == symbols.NamedByRedefinition &&
						!e.symbolNamingSourceResolved(element.Symbol) {
						e.recordUnresolvedNamingSource(element, property)
						return Value{}, true, false
					}
					return nullValue(), true, true
				}
				if element.Symbol.Naming == symbols.NamedByRedefinition &&
					!e.symbolNamingSourceResolved(element.Symbol) {
					e.recordUnresolvedNamingSource(element, property)
					return Value{}, true, false
				}
				if e.model != nil {
					if shortName, has := e.model.EffectiveShortNamed(element.Symbol); has {
						return stringValue(shortName), true, true
					}
				}
			}
			if e.options.Structure == nil && element.Symbol.Naming == symbols.NamedByRedefinition {
				if targets := e.model.RedefinedFeatures(element.Symbol); len(targets) > 0 && targets[0] != nil {
					return e.structureNameWithSeen(ElementOf(targets[0]), effectiveProperty, seen)
				}
				if !e.symbolNamingSourceResolved(element.Symbol) {
					e.recordUnsupportedReason(
						element, "Element", property,
						Reason{
							Category: ReasonUnresolvedReference,
							Detail:   elementMetaclassPrefix + property + " naming redefinition target is unresolved",
						},
					)
					return Value{}, true, false
				}
			}
			if e.options.Structure == nil && element.Symbol.Naming == symbols.NamedByReference {
				if target := e.model.NamingFeature(element.Symbol); target != nil {
					return e.structureNameWithSeen(ElementOf(target), effectiveProperty, seen)
				}
			}
		}
	}
	if element.Symbol == nil && !element.IsMembership &&
		(property == "name" || property == "shortName") && e.options.Structure != nil {
		isFeature, known := e.isMetaclass(element, "Feature")
		if !known {
			return Value{}, true, false
		}
		if isFeature {
			isPayloadFeature, known := e.isMetaclass(element, "PayloadFeature")
			if !known {
				return Value{}, true, false
			}
			isFeature = !isPayloadFeature
		}
		if isFeature {
			relationships, handled, ok := e.structureOwnedFilter(element, "Redefinition", false)
			if !handled || !ok {
				e.recordUnsupportedReason(element, "Element", property, Reason{
					Category: ReasonMissingStructure,
					Detail:   elementMetaclassPrefix + property + " cannot inspect owned Redefinition relationships",
				})
				return Value{}, true, false
			}
			for _, relationship := range relationships.Values {
				if relationship.Kind != ElementValue {
					e.recordUnsupportedReason(element, "Element", property, Reason{
						Category: ReasonUnrepresentedEndpoint,
						Detail:   elementMetaclassPrefix + property + " has a non-element Redefinition relationship",
					})
					return Value{}, true, false
				}
				targets, ok := e.relationshipEndpoints(relationship.Element, "redefinedFeature")
				if !ok {
					category := ReasonUnrepresentedEndpoint
					detail := elementMetaclassPrefix + property + " naming Redefinition::redefinedFeature target is unrepresented"
					if e.hasUnresolvedRelatedElement(relationship.Element, "redefinedFeature") {
						category = ReasonUnresolvedReference
						detail = elementMetaclassPrefix + property + " naming Redefinition::redefinedFeature target is unresolved"
					} else if e.hasStatedRelatedElement(relationship.Element, "redefinedFeature") {
						category = ReasonMissingStructure
						detail = elementMetaclassPrefix + property + " naming Redefinition::redefinedFeature target has no facts in Structure"
					}
					e.recordUnsupportedReason(element, "Element", property, Reason{
						Category: category,
						Detail:   detail,
					})
					return Value{}, true, false
				}
				if len(targets) == 0 {
					continue
				}
				if targets[0].Kind != ElementValue {
					e.recordUnsupportedReason(element, "Element", property, Reason{
						Category: ReasonUnrepresentedEndpoint,
						Detail:   elementMetaclassPrefix + property + " Redefinition target is not an element",
					})
					return Value{}, true, false
				}
				return e.structureNameWithSeen(targets[0].Element, property, seen)
			}
			return nullValue(), true, true
		}
	}
	if e.options.Structure == nil {
		return nullValue(), true, true
	}
	if property == "name" || property == "shortName" {
		isPayloadFeature, known := e.isMetaclass(element, "PayloadFeature")
		if !known {
			return Value{}, true, false
		}
		if isPayloadFeature {
			redefinitions, handled, ok := e.structureOwnedFilter(element, "Redefinition", false)
			if !handled || !ok {
				e.recordUnsupportedReason(element, "Element", effectiveProperty, Reason{
					Category: ReasonUnrepresentedEndpoint,
					Detail:   elementMetaclassPrefix + effectiveProperty + " cannot inspect owned Redefinition relationships",
				})
				return Value{}, true, false
			}
			if len(redefinitions.Values) == 0 {
				if name, ok := e.structurePayloadFeatureName(effectiveProperty); ok {
					return name, true, true
				}
				e.recordUnsupportedReason(element, "Element", effectiveProperty, Reason{
					Category: ReasonImpliedRelationshipNotMaterialized,
					Detail:   "PayloadFeature::" + effectiveProperty + " requires the implied Redefinition of Transfers::Transfer::payload",
				})
				return Value{}, true, false
			}
		}
	}
	if !element.IsMembership {
		isFeature, known := e.isMetaclass(element, "Feature")
		if !known {
			return Value{}, true, false
		}
		if isFeature {
			for _, naming := range []struct {
				metaclass string
				endpoint  string
			}{
				{metaclass: "Redefinition", endpoint: "redefinedFeature"},
			} {
				relationships, handled, ok := e.structureOwnedFilter(element, naming.metaclass, false)
				if !handled || !ok {
					e.recordUnsupportedReason(
						element, "Element", effectiveProperty,
						Reason{
							Category: ReasonUnrepresentedEndpoint,
							Detail:   elementMetaclassPrefix + effectiveProperty + " cannot inspect owned Redefinition relationships",
						},
					)
					return Value{}, true, false
				}
				for _, relationship := range relationships.Values {
					if relationship.Kind != ElementValue {
						e.recordUnsupportedReason(
							element, "Element", effectiveProperty,
							Reason{
								Category: ReasonUnrepresentedEndpoint,
								Detail:   elementMetaclassPrefix + effectiveProperty + " has a non-element Redefinition relationship",
							},
						)
						return Value{}, true, false
					}
					features, ok := e.relationshipEndpoints(relationship.Element, naming.endpoint)
					if !ok {
						category := ReasonUnrepresentedEndpoint
						detail := elementMetaclassPrefix + effectiveProperty + " naming Redefinition::" + naming.endpoint + " target is unrepresented"
						if e.hasUnresolvedRelatedElement(relationship.Element, naming.endpoint) {
							category = ReasonUnresolvedReference
							detail = elementMetaclassPrefix + effectiveProperty + " naming Redefinition::" + naming.endpoint + " target is unresolved"
						} else if e.hasStatedRelatedElement(relationship.Element, naming.endpoint) {
							category = ReasonMissingStructure
							detail = elementMetaclassPrefix + effectiveProperty + " naming Redefinition::" + naming.endpoint + " target has no facts in Structure"
						}
						e.recordUnsupportedReason(element, "Element", effectiveProperty, Reason{
							Category: category,
							Detail:   detail,
						})
						return Value{}, true, false
					}
					if len(features) == 0 {
						continue
					}
					if features[0].Kind != ElementValue {
						e.recordUnsupportedReason(
							element, "Element", effectiveProperty,
							Reason{
								Category: ReasonUnrepresentedEndpoint,
								Detail:   elementMetaclassPrefix + effectiveProperty + " naming Redefinition::" + naming.endpoint + " is not an element",
							},
						)
						return Value{}, true, false
					}
					value, handled, ok := e.structureNameWithSeen(
						features[0].Element, effectiveProperty, seen,
					)
					if handled && !ok {
						reason := Reason{
							Category:   ReasonDependsOnUnsupported,
							Dependency: elementMetaclassPrefix + effectiveProperty,
							Detail:     "naming redefinition target",
						}
						if targetReason, explained := e.Explain(
							features[0].Element, "Element", effectiveProperty,
						); explained {
							reason = targetReason
						}
						e.recordUnsupportedReason(
							element, "Element", effectiveProperty,
							reason,
						)
					}
					return value, handled, ok
				}
			}
			if element.Symbol != nil && element.Symbol.Naming == symbols.NamedByRedefinition &&
				e.model != nil && e.model.NamingFeature(element.Symbol) == nil {
				e.recordUnresolvedNamingSource(element, property)
				return Value{}, true, false
			}
			return nullValue(), true, true
		}
	}
	return nullValue(), true, true
}

func (e *Evaluator) recordUnresolvedNamingSource(element Element, property string) {
	if element.Symbol == nil || element.Symbol.Naming != symbols.NamedByRedefinition ||
		e.model == nil || e.model.NamingFeature(element.Symbol) != nil {
		return
	}
	e.recordUnsupportedReason(
		element, "Element", property,
		Reason{
			Category: ReasonUnresolvedReference,
			Detail:   elementMetaclassPrefix + property + " naming redefinition target is unresolved",
		},
	)
}

// declaredNames is the name and short name a declaration states, each told
// from none when it is the empty unrestricted name (KerML §8.2.2.3).
type declaredNames struct {
	name, shortName       string
	hasName, hasShortName bool
}

func (n declaredNames) any() bool { return n.hasName || n.hasShortName }

func identNames(id ast.Identification) declaredNames {
	return declaredNames{name: id.Name, shortName: id.ShortName, hasName: id.HasName(), hasShortName: id.HasShortName()}
}

// nameOnly is the names of a declaration that can state a name but no short name.
func nameOnly(name string, span source.Span) declaredNames {
	return declaredNames{name: name, hasName: name != "" || span.Len > 0}
}

func symbolDeclaredNames(symbol *symbols.Symbol) (declaredNames, bool) {
	if symbol == nil {
		return declaredNames{}, false
	}
	names, known := astDeclaredNames(symbol.Decl)
	if known {
		return names, true
	}
	if symbol.Naming == symbols.NamedByDeclaration {
		return declaredNames{
			name: symbol.Name, shortName: symbol.ShortName,
			hasName: symbol.Named(), hasShortName: symbol.HasShortName(),
		}, true
	}
	return names, known
}

func structureDeclaredNames(element Element) (declaredNames, bool) {
	if element.Aspect != "" {
		return declaredNames{}, false
	}
	if element.Symbol != nil {
		if element.Node != nil && element.Node != element.Symbol.Decl {
			return declaredNames{}, false
		}
		return symbolDeclaredNames(element.Symbol)
	}
	return astDeclaredNames(element.Node)
}

func (e *Evaluator) structureDeclaredIdentifiers(element Element) (declaredNames, bool) {
	names, known := structureDeclaredNames(element)
	if known && names.any() {
		return names, true
	}
	if e.options.Structure == nil || element.IsMembership {
		return names, false
	}
	if value, ok := e.options.Structure.Attribute(element, "declaredName"); ok && value.Kind == StringValue {
		names.name, names.hasName = value.String, true
	}
	if value, ok := e.options.Structure.Attribute(element, "declaredShortName"); ok && value.Kind == StringValue {
		names.shortName, names.hasShortName = value.String, true
	}
	return names, names.any()
}

func astDeclaredNames(node ast.Node) (declaredNames, bool) {
	switch declaration := node.(type) {
	case *ast.Usage:
		return identNames(declaration.Ident), true
	case *ast.Definition:
		return identNames(declaration.Ident), true
	case *ast.Package:
		return identNames(declaration.Ident), true
	case *ast.SubjectMember:
		return identNames(declaration.Ident), true
	case *ast.CrossFeatureMember:
		return identNames(declaration.Ident), true
	case *ast.ConnectorEnd:
		identification, ok := declaration.DeclaredName()
		if !ok {
			return declaredNames{}, true
		}
		return identNames(identification), true
	case *ast.AssumeMember, *ast.RequireMember:
		if constraint, ok := ast.OwnedConstraintOf(declaration); ok {
			return identNames(constraint.Ident), true
		}
		return declaredNames{}, true
	case *ast.InitialNode:
		if declaration.Successor != nil {
			return declaredNames{}, true
		}
		return nameOnly(declaration.Name(), source.Span{}), true
	case *ast.SendStatement, *ast.SuccessionEdge, *ast.ControlFlowEdge:
		return declaredNames{}, true
	case *ast.PseudostateNode:
		return nameOnly(declaration.Name, source.Span{}), true
	case *ast.SubstateMember:
		return nameOnly(declaration.Name, declaration.NameSpan), true
	case *ast.TransitionMember:
		return identNames(declaration.Identification()), true
	default:
		return declaredNames{}, false
	}
}

func (e *Evaluator) structureNamingFeature(element Element) (Element, bool, bool) {
	symbol := element.Symbol
	if symbol == nil || e.model == nil {
		if e.options.Structure == nil {
			return Element{}, true, false
		}
		isFeature, known := e.isMetaclass(element, "Feature")
		if !known {
			return Element{}, true, false
		}
		if !isFeature {
			return Element{}, false, false
		}
		if target, handled, ok := e.structureReferenceNamingFeature(element); handled {
			if !ok {
				return Element{}, true, false
			}
			return target, true, true
		}
		redefinitions, handled, ok := e.structureOwnedFilter(element, "Redefinition", false)
		if !handled || !ok {
			return Element{}, true, false
		}
		if len(redefinitions.Values) == 0 {
			return Element{}, false, true
		}
		redefinition := redefinitions.Values[0]
		if redefinition.Kind != ElementValue {
			return Element{}, true, false
		}
		targets, ok := e.relationshipEndpoints(redefinition.Element, "redefinedFeature")
		if !ok || len(targets) == 0 || targets[0].Kind != ElementValue {
			return Element{}, true, false
		}
		isFeatureChain, known := e.isMetaclass(targets[0].Element, "FeatureChainExpression")
		if !known {
			return Element{}, true, false
		}
		if isFeatureChain {
			return Element{}, true, true
		}
		return targets[0].Element, true, true
	}
	isPerformAction, known := e.isMetaclass(element, "PerformActionUsage")
	if !known {
		return Element{}, true, false
	}
	if isPerformAction {
		value, handled, ok := e.structurePerformedAction(element)
		if !handled || !ok {
			if e.model.ReferencedFeature(symbol) == nil && symbolNamingReferenceUnresolved(symbol) {
				return Element{}, true, true
			}
			return Element{}, true, false
		}
		if value.Kind == ElementValue {
			return value.Element, true, true
		}
		return Element{}, true, true
	}
	membershipKind := ""
	membership, handled, ok := e.structureOwningMembership(element)
	if handled && ok {
		switch membership.Kind {
		case ElementValue:
			membershipKind, known = e.options.Structure.Metaclass(membership.Element)
			if !known {
				return Element{}, true, false
			}
		case MembershipValue:
			membershipElement := MembershipElement(membership.Membership)
			membershipKind, known = e.options.Structure.Metaclass(membershipElement)
			if !known {
				membershipKind = membership.Membership.Metaclass()
			}
		case NullValue:
			membershipKind = element.Membership.Metaclass()
		default:
			return Element{}, true, false
		}
	}
	if membershipKind == "" {
		membershipKind = element.Membership.Metaclass()
	}
	if membershipKind == "VariantMembership" {
		target, handled, ok := e.structureReferencedFeature(element)
		if !handled || !ok {
			return Element{}, true, false
		}
		if target.Symbol != nil || target.Node != nil || target.IsMembership || target.Aspect != "" {
			return target, true, true
		}
		if target := e.model.ReferencedFeature(symbol); target != nil {
			return ElementOf(target), true, true
		}
		return Element{}, true, false
	}
	isConstraint, known := e.isMetaclass(element, "ConstraintUsage")
	if !known {
		return Element{}, true, false
	}
	if isConstraint && membershipKind == "RequirementConstraintMembership" {
		referenced, handled, ok := e.structureReferencedFeature(element)
		if !handled || !ok {
			return Element{}, true, false
		}
		if referenced.Symbol == nil && referenced.Node == nil && !referenced.IsMembership && referenced.Aspect == "" {
			if target := e.model.ReferencedFeature(symbol); target != nil {
				referenced = ElementOf(target)
			} else {
				return Element{}, true, false
			}
		}
		target, ok := e.Property(referenced, "Feature", "featureTarget")
		if !ok {
			return Element{}, true, false
		}
		if target.Kind != ElementValue {
			return Element{}, true, true
		}
		return target.Element, true, true
	}
	isReferenceUsage, known := e.isMetaclass(element, "ReferenceUsage")
	if !known {
		return Element{}, true, false
	}
	if isReferenceUsage {
		owningType, handled, ok := e.structureOwningType(element)
		if handled && ok && owningType.Kind == ElementValue {
			isTransition, known := e.isMetaclass(owningType.Element, "TransitionUsage")
			if !known {
				return Element{}, true, false
			}
			if isTransition {
				inputs, ok := e.Property(owningType.Element, "Type", "input")
				if !ok || inputs.Kind != SequenceValue {
					return Element{}, true, false
				}
				if len(inputs.Values) >= 2 && inputs.Values[1].Kind == ElementValue &&
					sameStructureElement(inputs.Values[1].Element, element, e.options.Structure) {
					actions, ok := e.Property(owningType.Element, "TransitionUsage", "triggerAction")
					if !ok || actions.Kind != SequenceValue {
						return Element{}, true, false
					}
					if len(actions.Values) == 0 || actions.Values[0].Kind != ElementValue {
						return Element{}, true, true
					}
					payload, ok := e.Property(actions.Values[0].Element, "AcceptActionUsage", "payloadParameter")
					if !ok {
						return Element{}, true, false
					}
					if payload.Kind != ElementValue {
						return Element{}, true, true
					}
					return payload.Element, true, true
				}
			}
		}
	}
	if e.options.Structure != nil {
		isFeature, known := e.isMetaclass(element, "Feature")
		if !known {
			return Element{}, true, false
		}
		if !isFeature {
			return Element{}, false, false
		}
		// A library feature's redefinitions are the model's to state, not the structure's.
		var relationships Value
		if !e.structureDefersToModel(element) {
			var handled, ok bool
			relationships, handled, ok = e.structureOwnedFilter(element, "Redefinition", false)
			if !handled || !ok {
				return Element{}, true, false
			}
		}
		for _, relationship := range relationships.Values {
			if relationship.Kind != ElementValue {
				return Element{}, true, false
			}
			features, ok := e.relationshipEndpoints(relationship.Element, "redefinedFeature")
			if !ok {
				return Element{}, true, false
			}
			if len(features) == 0 {
				continue
			}
			if features[0].Kind != ElementValue {
				return Element{}, true, false
			}
			return features[0].Element, true, true
		}
		if symbol.Naming == symbols.NamedByRedefinition &&
			!e.symbolNamingSourceResolved(symbol) {
			return Element{}, true, false
		}
		if target := e.model.NamingFeature(symbol); target != nil {
			return ElementOf(target), true, true
		}
		isPayloadFeature, known := e.isMetaclass(element, "PayloadFeature")
		if !known {
			return Element{}, true, false
		}
		if isPayloadFeature {
			if target, ok := e.structurePayloadFeatureNamingTarget(); ok {
				return target, true, true
			}
			return Element{}, false, false
		}
		return Element{}, true, true
	}
	if symbol.Naming == symbols.NamedByRedefinition && !e.symbolNamingSourceResolved(symbol) {
		return Element{}, true, false
	}
	if target := e.model.NamingFeature(symbol); target != nil {
		return ElementOf(target), true, true
	}
	switch symbol.Naming {
	case symbols.NamedByRedefinition:
		return Element{}, true, e.symbolNamingSourceResolved(symbol)
	case symbols.NamedByReference:
		return Element{}, true, true
	default:
		return Element{}, true, true
	}
}

func (e *Evaluator) structureReferenceNamingFeature(element Element) (Element, bool, bool) {
	for _, metaclass := range []string{
		"PerformActionUsage", "ExhibitStateUsage", "IncludeUseCaseUsage",
		"RenderingUsage",
	} {
		named, known := e.isMetaclass(element, metaclass)
		if !known {
			return Element{}, true, false
		}
		if named {
			target, handled, ok := e.structureReferencedFeature(element)
			if !handled || !ok {
				return Element{}, true, false
			}
			return e.structureReferenceNamingTarget(target)
		}
	}

	membership, handled, ok := e.structureOwningMembership(element)
	if !handled || !ok {
		return Element{}, true, false
	}
	membershipClass := ""
	switch membership.Kind {
	case ElementValue:
		membershipClass, ok = e.options.Structure.Metaclass(membership.Element)
		if !ok {
			return Element{}, true, false
		}
	case MembershipValue:
		membershipClass = membership.Membership.Metaclass()
		if membershipClass == "" {
			membershipClass, ok = e.options.Structure.Metaclass(MembershipElement(membership.Membership))
			if !ok {
				return Element{}, true, false
			}
		}
	case NullValue:
		membershipClass = element.Membership.Metaclass()
	default:
		return Element{}, true, false
	}
	switch membershipClass {
	case "FramedConcernMembership", "RequirementConstraintMembership",
		"RequirementVerificationMembership", "StateSubactionMembership", "VariantMembership",
		"ViewRenderingMembership":
		target, handled, ok := e.structureReferencedFeature(element)
		if !handled || !ok {
			return Element{}, true, false
		}
		return e.structureReferenceNamingTarget(target)
	default:
		return Element{}, false, true
	}
}

func (e *Evaluator) structureNamingReferenceUnresolved(element Element) bool {
	references, handled, ok := e.structureOwnedFilter(element, "ReferenceSubsetting", false)
	if !handled || !ok {
		return false
	}
	for _, reference := range references.Values {
		if reference.Kind != ElementValue {
			continue
		}
		targets, represented := e.relationshipEndpoints(reference.Element, "referencedFeature")
		if represented && len(targets) == 1 && targets[0].Kind == ElementValue {
			continue
		}
		if e.hasUnresolvedRelatedElement(reference.Element, "referencedFeature") ||
			e.hasStatedRelatedElement(reference.Element, "referencedFeature") {
			return true
		}
	}
	return false
}

func (e *Evaluator) structureNamingRedefinitionUnresolved(element Element) bool {
	redefinitions, handled, ok := e.structureOwnedFilter(element, "Redefinition", false)
	if !handled || !ok || len(redefinitions.Values) == 0 ||
		redefinitions.Values[0].Kind != ElementValue {
		return false
	}
	return e.hasUnresolvedRelatedElement(redefinitions.Values[0].Element, "redefinedFeature")
}

func (e *Evaluator) structureReferenceNamingTarget(target Element) (Element, bool, bool) {
	if target.Symbol == nil && target.Node == nil && !target.IsMembership && target.Aspect == "" {
		return Element{}, false, true
	}
	isChain, known := e.isMetaclass(target, "FeatureChainExpression")
	if !known {
		return Element{}, true, false
	}
	if !isChain {
		return target, true, true
	}
	chains, handled, ok := e.structureOwnedFilter(target, "FeatureChaining", false)
	if !handled || !ok {
		return Element{}, true, false
	}
	if len(chains.Values) == 0 {
		return Element{}, true, true
	}
	last := chains.Values[len(chains.Values)-1]
	if last.Kind != ElementValue {
		return Element{}, true, false
	}
	features, ok := e.relationshipEndpoints(last.Element, "chainingFeature")
	if !ok || len(features) == 0 || features[len(features)-1].Kind != ElementValue {
		return Element{}, true, false
	}
	return features[len(features)-1].Element, true, true
}

func (e *Evaluator) structurePayloadFeatureNamingTarget() (Element, bool) {
	if e.resolver == nil || e.resolver.Index() == nil {
		return Element{}, false
	}
	index := e.resolver.Index()
	catalog := identity.LibraryCatalog(index)
	var target *symbols.Symbol
	for _, candidate := range index.LookupLibrary("Transfers::Transfer::payload") {
		if _, library := catalog.ElementForSymbol(candidate); !library {
			continue
		}
		if target != nil {
			return Element{}, false
		}
		target = candidate
	}
	if target == nil {
		return Element{}, false
	}
	return ElementOf(target), true
}

func (e *Evaluator) structurePayloadFeatureName(property string) (Value, bool) {
	target, ok := e.structurePayloadFeatureNamingTarget()
	if !ok || target.Symbol == nil {
		return Value{}, false
	}
	name := target.Symbol.Name
	if e.model != nil {
		name = e.model.EffectiveNameOf(target.Symbol)
	}
	if property == "shortName" {
		name = target.Symbol.ShortName
		if e.model != nil {
			name = e.model.EffectiveShortNameOf(target.Symbol)
		}
	}
	if name == "" {
		return nullValue(), true
	}
	return stringValue(name), true
}

func symbolNamingReferenceUnresolved(symbol *symbols.Symbol) bool {
	return symbol != nil && symbol.Naming == symbols.NamedByReference && symbol.NamingTarget != nil
}

func (e *Evaluator) symbolNamingSourceResolved(symbol *symbols.Symbol) bool {
	if symbol == nil || symbol.Naming == symbols.NamedByDeclaration {
		return true
	}
	if e.model == nil {
		return false
	}
	switch symbol.Naming {
	case symbols.NamedByReference:
		return e.model.ReferencedFeature(symbol) != nil
	case symbols.NamedByRedefinition:
		return len(e.model.RedefinedFeatures(symbol)) > 0
	default:
		return false
	}
}

func (e *Evaluator) structureAnnotatedElements(element Element) (Value, bool, bool) {
	if comment, ok := element.Node.(*ast.Comment); ok && len(comment.About) > 0 {
		value, resolved := e.structureAboutTargets(element, comment.About)
		return value, true, resolved
	}
	if metadata, ok := element.Node.(*ast.PrefixMetadata); ok && len(metadata.About) > 0 {
		value, resolved := e.structureAboutTargets(element, metadata.About)
		return value, true, resolved
	}
	if usage, ok := element.Node.(*ast.Usage); ok && symbols.AnnotatesOthers(usage) {
		about := symbols.MetadataAboutRefs(usage)
		if len(about) == 0 {
			return Value{}, true, false
		}
		value, resolved := e.structureAboutTargets(element, about)
		return value, true, resolved
	}
	if e.hasStatedRelatedElement(element, "annotatedElement") {
		targets, ok := e.statedRelatedElements(element, "annotatedElement")
		if !ok {
			return Value{}, true, false
		}
		values := make([]Value, 0, len(targets))
		for _, target := range targets {
			values = append(values, elementValue(target))
		}
		return uniqueStructureValueSequence(values, e.options.Structure), true, true
	}
	annotations, handled, ok := e.structureAnnotation(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	values := make([]Value, 0, len(annotations.Values))
	for _, annotation := range annotations.Values {
		if annotation.Kind != ElementValue {
			return Value{}, true, false
		}
		targets, ok := e.relationshipEndpoints(annotation.Element, "annotatedElement")
		if !ok || len(targets) == 0 {
			return Value{}, true, false
		}
		values = append(values, targets...)
	}
	if len(annotations.Values) > 0 {
		return uniqueStructureValueSequence(values, e.options.Structure), true, true
	}
	namespace, handled, ok := e.structureOwningNamespace(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	return sequence(namespace), true, true
}

func (e *Evaluator) structureAboutTargets(element Element, about []*ast.QualifiedName) (Value, bool) {
	if e.resolver == nil {
		return Value{}, false
	}
	var scope *symbols.Scope
	if element.Symbol != nil {
		scope = element.Symbol.OwnerScope
	}
	if scope == nil && element.Container != nil {
		scope = element.Container.Scope
	}
	if scope == nil {
		return Value{}, false
	}
	values := make([]Value, 0, len(about))
	for _, name := range about {
		target, ok := e.resolver.ResolveQualified(scope, name)
		if !ok || target == nil {
			return Value{}, false
		}
		values = append(values, elementValue(ElementOf(target)))
	}
	return sequence(values...), true
}

func (e *Evaluator) structureAnnotation(element Element) (Value, bool, bool) {
	if comment, ok := element.Node.(*ast.Comment); ok && len(comment.About) > 0 {
		return Value{}, true, false
	}
	owned, handled, ok := e.structureOwnedAnnotatingRelationships(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	owning, handled, ok := e.structureOwningAnnotatingRelationship(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	if owning.Kind != ElementValue {
		return owned, true, true
	}
	values := make([]Value, 0, len(owned.Values)+1)
	values = append(values, owning)
	values = append(values, owned.Values...)
	return uniqueStructureValueSequence(values, e.options.Structure), true, true
}

func (e *Evaluator) structureOwnedAnnotatingRelationships(element Element) (Value, bool, bool) {
	if comment, ok := element.Node.(*ast.Comment); ok && len(comment.About) > 0 {
		return Value{}, true, false
	}
	owned, handled, ok := e.structureOwnedFilter(element, "Annotation", false)
	if !handled || !ok {
		return Value{}, true, false
	}
	values := make([]Value, 0, len(owned.Values))
	for _, annotation := range owned.Values {
		if annotation.Kind != ElementValue {
			return Value{}, true, false
		}
		targets, ok := e.relationshipEndpoints(annotation.Element, "annotatedElement")
		if !ok || len(targets) == 0 {
			return Value{}, true, false
		}
		annotatesSelf := false
		for _, target := range targets {
			if target.Kind != ElementValue {
				return Value{}, true, false
			}
			if sameStructureElement(target.Element, element, e.options.Structure) {
				annotatesSelf = true
				break
			}
		}
		if !annotatesSelf {
			values = append(values, annotation)
		}
	}
	return sequence(values...), true, true
}

func (e *Evaluator) structureOwningAnnotatingRelationship(element Element) (Value, bool, bool) {
	var relationship Element
	var present, known bool
	if structure, ok := e.options.Structure.(owningAnnotatingRelationshipStructure); ok {
		relationship, present, known = structure.OwningAnnotatingRelationship(element)
	} else {
		relationship, present, known = e.options.Structure.OwningRelationship(element)
	}
	if !known {
		return Value{}, true, false
	}
	if !present {
		return nullValue(), true, true
	}
	matches, known := e.isMetaclass(relationship, "Annotation")
	if !known {
		return Value{}, true, false
	}
	if !matches {
		return nullValue(), true, true
	}
	return elementValue(relationship), true, true
}

func (e *Evaluator) structureAnnotationOwnedAnnotatingElement(annotation Element) (Value, bool, bool) {
	related, ok := e.options.Structure.OwnedRelatedElements(annotation)
	if !ok {
		return Value{}, true, false
	}
	filtered, ok := e.structureFilterValues(structureSequence(related).Values, "AnnotatingElement")
	if !ok {
		return Value{}, true, false
	}
	if len(filtered) == 0 {
		return nullValue(), true, true
	}
	return filtered[0], true, true
}

func (e *Evaluator) structureAnnotationOwningAnnotatingElement(annotation Element) (Value, bool, bool) {
	related, present, ok := e.options.Structure.OwningRelatedElement(annotation)
	if !ok {
		return Value{}, true, false
	}
	if !present {
		return nullValue(), true, true
	}
	filtered, ok := e.structureFilterValues([]Value{elementValue(related)}, "AnnotatingElement")
	if !ok {
		return Value{}, true, false
	}
	if len(filtered) == 0 {
		return nullValue(), true, true
	}
	if len(filtered) > 1 {
		return Value{}, true, false
	}
	return filtered[0], true, true
}

func (e *Evaluator) structureAnnotationAnnotatingElement(annotation Element) (Value, bool, bool) {
	owned, handled, ok := e.structureAnnotationOwnedAnnotatingElement(annotation)
	if !handled || !ok {
		return Value{}, true, false
	}
	if owned.Kind == ElementValue {
		return owned, true, true
	}
	return e.structureAnnotationOwningAnnotatingElement(annotation)
}

type structureQualifiedNameSiblingNames struct {
	computed  bool
	supported bool
	members   []Element
	reason    Reason
	scan      *structureQualifiedNameSiblingScan
}

// structureQualifiedNameSiblingScan reads a namespace's member names once, in
// order, so each member's earlier-name check is a lookup instead of a rescan.
type structureQualifiedNameSiblingScan struct {
	mu          sync.Mutex
	positions   map[ElementKey]int
	scanned     int
	firstByName map[string]int
	stop        int
	stopReason  Reason
}

type structureQualifiedNameNamespaceCache struct {
	ownedMembers     structureQualifiedNameSiblingNames
	ownedMemberships structureQualifiedNameSiblingNames
	ownerComputed    bool
	ownerValue       Value
	ownerHandled     bool
	ownerOK          bool
}

// structureQualifiedName is Element::qualifiedName, memoized per element: the
// members of a namespace each build on it.
func (e *Evaluator) structureQualifiedName(element Element, seen map[ElementKey]bool) (Value, bool, bool) {
	key := element.Key()
	if value, handled, ok, known := e.memoized(key, memoQualifiedName, ""); known {
		return value, handled, ok
	}
	if seen[key] {
		e.recordUnsupportedReason(element, "Element", "qualifiedName", Reason{
			Category: ReasonIncompleteStructure,
			Detail:   "owning namespace qualified-name cycle",
		})
		return Value{}, true, false
	}
	seen[key] = true
	value, handled, ok := e.deriveStructureQualifiedNameBase(element, seen)
	delete(seen, key)
	if !handled {
		return value, false, ok
	}
	return e.memoize(key, memoQualifiedName, "", value, handled, ok)
}

func (e *Evaluator) deriveStructureQualifiedNameBase(element Element, seen map[ElementKey]bool) (Value, bool, bool) {
	if structure, ok := e.options.Structure.(QualifiedNameStructure); ok {
		if qualifiedName, known := structure.QualifiedName(element); known {
			return stringValue(qualifiedName), true, true
		}
	}
	var name Value
	name, handled, ok := e.structureName(element, "name")
	if !handled || !ok {
		reason := Reason{
			Category:   ReasonDependsOnUnsupported,
			Dependency: elementNameProperty,
		}
		if explanation, explained := e.Explain(element, "Element", "name"); explained {
			reason = explanation
		}
		e.recordUnsupportedReason(element, "Element", "qualifiedName", reason)
		return Value{}, true, false
	}
	if name.Kind == NullValue {
		shortName, handled, ok := e.structureName(element, "shortName")
		if !handled || !ok {
			reason := Reason{
				Category:   ReasonDependsOnUnsupported,
				Dependency: "Element::shortName",
			}
			if explanation, explained := e.Explain(element, "Element", "shortName"); explained {
				reason = explanation
			}
			e.recordUnsupportedReason(element, "Element", "qualifiedName", reason)
			return Value{}, true, false
		}
		if shortName.Kind == NullValue {
			return nullValue(), true, true
		}
		if shortName.Kind != StringValue {
			e.recordUnsupportedReason(element, "Element", "qualifiedName", Reason{
				Category: ReasonUnrepresentedElement,
				Detail:   "Element::shortName has an unsupported value",
			})
			return Value{}, true, false
		}
	}
	if name.Kind != StringValue && name.Kind != NullValue {
		e.recordUnsupportedReason(element, "Element", "qualifiedName", Reason{
			Category: ReasonUnrepresentedElement,
			Detail:   "Element::name has an unsupported value",
		})
		return Value{}, true, false
	}
	namespace, handled, ok := e.structureOwningNamespace(element)
	if !handled || !ok {
		reason := Reason{
			Category:   ReasonDependsOnUnsupported,
			Dependency: "Element::owningNamespace",
		}
		if e.hasUnresolvedRelatedElement(element, "owningRelationship") {
			reason = Reason{
				Category: ReasonMissingStructure,
				Detail:   "qualified name's owning relationship is not represented in the graph",
			}
		}
		e.recordUnsupportedReason(element, "Element", "qualifiedName", reason)
		return Value{}, true, false
	}
	if namespace.Kind != ElementValue {
		return nullValue(), true, true
	}
	escapedName := nullValue()
	if name.Kind == StringValue {
		escapedName = stringValue(identity.EscapeName(name.String))
		duplicate, reason, supported := e.structureQualifiedNameHasEarlierName(
			namespace.Element, element, name.String, element.IsMembership,
		)
		if !supported {
			e.recordUnsupportedReason(element, "Element", "qualifiedName", reason)
			return Value{}, true, false
		}
		if duplicate {
			return nullValue(), true, true
		}
	}
	if name.Kind == NullValue {
		shortName, handled, ok := e.structureName(element, "shortName")
		if !handled || !ok {
			e.recordUnsupportedReason(element, "Element", "qualifiedName", Reason{
				Category:   ReasonDependsOnUnsupported,
				Dependency: "Element::shortName",
			})
			return Value{}, true, false
		}
		if shortName.Kind != StringValue && shortName.Kind != NullValue {
			e.recordUnsupportedReason(element, "Element", "qualifiedName", Reason{
				Category: ReasonUnrepresentedElement,
				Detail:   "Element::shortName has an unsupported value",
			})
			return Value{}, true, false
		}
		if shortName.Kind == StringValue {
			escapedName = stringValue(identity.EscapeName(shortName.String))
		}
	}
	namespaceOwner, handled, ok := e.structureQualifiedNameNamespaceOwner(namespace.Element)
	if !handled || !ok {
		e.recordUnsupportedReason(element, "Element", "qualifiedName", Reason{
			Category:   ReasonDependsOnUnsupported,
			Dependency: "Element::owner",
			Detail:     "owning namespace owner is unavailable",
		})
		return Value{}, true, false
	}
	if namespaceOwner.Kind != ElementValue {
		return escapedName, true, true
	}
	if escapedName.Kind == NullValue {
		return nullValue(), true, true
	}
	parent, handled, ok := e.structureQualifiedName(namespace.Element, seen)
	if !handled || !ok {
		e.recordUnsupportedReason(element, "Element", "qualifiedName", Reason{
			Category:   ReasonDependsOnUnsupported,
			Dependency: "Element::qualifiedName",
		})
		return Value{}, true, false
	}
	if parent.Kind != StringValue {
		return nullValue(), true, true
	}
	return stringValue(parent.String + "::" + escapedName.String), true, true
}

func (e *Evaluator) structureQualifiedNameNamespaceOwner(namespace Element) (Value, bool, bool) {
	key := namespace.Key()
	e.mu.Lock()
	cached := e.qualifiedNameNamespaceCaches[key]
	e.mu.Unlock()
	if cached.ownerComputed {
		return cloneValue(cached.ownerValue), cached.ownerHandled, cached.ownerOK
	}
	value, handled, ok := e.structureOwner(namespace)
	e.mu.Lock()
	if e.qualifiedNameNamespaceCaches == nil {
		e.qualifiedNameNamespaceCaches = make(map[ElementKey]structureQualifiedNameNamespaceCache)
	}
	cached = e.qualifiedNameNamespaceCaches[key]
	if !cached.ownerComputed {
		cached.ownerComputed = true
		cached.ownerValue = cloneValue(value)
		cached.ownerHandled = handled
		cached.ownerOK = ok
		e.qualifiedNameNamespaceCaches[key] = cached
	} else {
		value, handled, ok = cloneValue(cached.ownerValue), cached.ownerHandled, cached.ownerOK
	}
	e.mu.Unlock()
	return value, handled, ok
}

func (e *Evaluator) structureQualifiedNameHasEarlierName(
	namespace, element Element,
	name string,
	memberships bool,
) (bool, Reason, bool) {
	members, scan, reason, supported := e.structureQualifiedNameMembers(namespace, memberships)
	if !supported {
		return false, reason, false
	}
	target, found := scan.position(structureElementKey(element, e.options.Structure), members, e.options.Structure)
	limit := len(members)
	if found {
		limit = target
	}
	stop, stopReason, first, named := e.scanStructureQualifiedNameSiblings(scan, members, limit, name)
	switch {
	case stop >= 0 && stop < limit && (!named || stop < first):
		return false, stopReason, false
	case named && first < limit:
		return true, Reason{}, true
	case found:
		return false, Reason{}, true
	}
	return false, Reason{
		Category: ReasonMissingStructure,
		Detail:   "Element is not present in its owning namespace membership order",
	}, false
}

func (scan *structureQualifiedNameSiblingScan) position(key ElementKey, members []Element, structure Structure) (int, bool) {
	scan.mu.Lock()
	defer scan.mu.Unlock()
	if scan.positions == nil {
		scan.positions = make(map[ElementKey]int, len(members))
		for i, member := range members {
			memberKey := structureElementKey(member, structure)
			if _, seen := scan.positions[memberKey]; !seen {
				scan.positions[memberKey] = i
			}
		}
	}
	position, ok := scan.positions[key]
	return position, ok
}

// scanStructureQualifiedNameSiblings reads member names up to limit, stopping at
// the first member whose name is unavailable, and reports where name first occurs.
func (e *Evaluator) scanStructureQualifiedNameSiblings(
	scan *structureQualifiedNameSiblingScan,
	members []Element,
	limit int,
	name string,
) (int, Reason, int, bool) {
	for {
		scan.mu.Lock()
		next := scan.scanned
		if scan.stop >= 0 || next >= limit {
			first, named := scan.firstByName[name]
			stop, stopReason := scan.stop, scan.stopReason
			scan.mu.Unlock()
			return stop, stopReason, first, named
		}
		scan.mu.Unlock()
		memberName, reason, ok := e.structureQualifiedNameSiblingName(members[next])
		scan.mu.Lock()
		if scan.scanned == next && scan.stop < 0 {
			switch {
			case !ok:
				scan.stop, scan.stopReason = next, reason
			case memberName.Kind == StringValue:
				if _, seen := scan.firstByName[memberName.String]; !seen {
					if scan.firstByName == nil {
						scan.firstByName = make(map[string]int)
					}
					scan.firstByName[memberName.String] = next
				}
				scan.scanned++
			default:
				scan.scanned++
			}
		}
		scan.mu.Unlock()
	}
}

func (e *Evaluator) structureQualifiedNameSiblingName(member Element) (Value, Reason, bool) {
	memberName, handled, ok := e.structureName(member, "name")
	if !handled || !ok {
		label := e.structureIdentityLabel(member)
		if metaclass, known := e.options.Structure.Metaclass(member); known {
			label = metaclass + " " + label
		}
		if label == "" && member.Symbol != nil {
			label = member.Symbol.Name
		}
		if label == "" {
			label = member.Aspect
		}
		if label == "" {
			label = "unnamed member"
		}
		return Value{}, Reason{
			Category:   ReasonDependsOnUnsupported,
			Dependency: elementNameProperty,
			Detail:     "Namespace::ownedMember for " + label,
		}, false
	}
	if memberName.Kind != NullValue && memberName.Kind != StringValue {
		return Value{}, Reason{
			Category: ReasonUnrepresentedElement,
			Detail:   "Namespace::ownedMember Element::name has an unsupported value",
		}, false
	}
	return memberName, Reason{}, true
}

func (e *Evaluator) structureQualifiedNameMembers(
	namespace Element,
	memberships bool,
) ([]Element, *structureQualifiedNameSiblingScan, Reason, bool) {
	key := namespace.Key()
	e.mu.Lock()
	namespaceCache := e.qualifiedNameNamespaceCaches[key]
	cached := namespaceCache.ownedMembers
	if memberships {
		cached = namespaceCache.ownedMemberships
	}
	e.mu.Unlock()
	if cached.computed {
		return cached.members, cached.scan, cached.reason, cached.supported
	}

	computed := e.deriveStructureQualifiedNameMembers(namespace, memberships)
	e.mu.Lock()
	if e.qualifiedNameNamespaceCaches == nil {
		e.qualifiedNameNamespaceCaches = make(map[ElementKey]structureQualifiedNameNamespaceCache)
	}
	namespaceCache = e.qualifiedNameNamespaceCaches[key]
	cached = namespaceCache.ownedMembers
	if memberships {
		cached = namespaceCache.ownedMemberships
	}
	if !cached.computed {
		cached = computed
		cached.scan = &structureQualifiedNameSiblingScan{stop: -1}
		if memberships {
			namespaceCache.ownedMemberships = cached
		} else {
			namespaceCache.ownedMembers = cached
		}
		e.qualifiedNameNamespaceCaches[key] = namespaceCache
	}
	e.mu.Unlock()
	return cached.members, cached.scan, cached.reason, cached.supported
}

func (e *Evaluator) deriveStructureQualifiedNameMembers(
	namespace Element,
	memberships bool,
) structureQualifiedNameSiblingNames {
	result := structureQualifiedNameSiblingNames{computed: true}
	var members []Element
	if memberships {
		ownedMemberships, handled, ok := e.structureOwnedFilter(namespace, "Membership", true)
		if !handled || !ok || ownedMemberships.Kind != SequenceValue {
			result.reason = Reason{
				Category:   ReasonDependsOnUnsupported,
				Dependency: "Namespace::ownedMembership",
			}
			return result
		}
		members = make([]Element, 0, len(ownedMemberships.Values))
		for _, membership := range ownedMemberships.Values {
			if membership.Kind != MembershipValue {
				result.reason = Reason{
					Category: ReasonUnrepresentedElement,
					Detail:   "Namespace::ownedMembership contains a non-membership",
				}
				return result
			}
			members = append(members, MembershipElement(membership.Membership))
		}
	} else {
		ownedMembers, handled, ok := e.structureOwnedMembers(namespace)
		if !handled || !ok || ownedMembers.Kind != SequenceValue {
			result.reason = Reason{
				Category:   ReasonDependsOnUnsupported,
				Dependency: "Namespace::ownedMember",
			}
			return result
		}
		members = make([]Element, 0, len(ownedMembers.Values))
		for _, member := range ownedMembers.Values {
			if member.Kind != ElementValue {
				result.reason = Reason{
					Category: ReasonUnrepresentedElement,
					Detail:   "Namespace::ownedMember contains a non-element",
				}
				return result
			}
			members = append(members, member.Element)
		}
	}
	result.members = members
	result.supported = true
	return result
}

func (e *Evaluator) structureOwnerElement(element Element) (Element, bool, bool) {
	owner, present, known := e.options.Structure.OwningRelationship(element)
	if !known {
		return Element{}, false, false
	}
	if present {
		owner, ownerPresent, ownerKnown := e.options.Structure.OwningRelatedElement(owner)
		return owner, ownerPresent, ownerKnown
	}
	return e.options.Structure.OwningRelatedElement(element)
}

func (e *Evaluator) structureOwner(element Element) (Value, bool, bool) {
	relationship, present, known := e.options.Structure.OwningRelationship(element)
	if !known {
		return Value{}, true, false
	}
	if !present {
		return nullValue(), true, true
	}
	owner, present, known := e.options.Structure.OwningRelatedElement(relationship)
	if !known {
		return Value{}, true, false
	}
	if !present {
		return nullValue(), true, true
	}
	return elementValue(owner), true, true
}

func (e *Evaluator) structureOwningTypeOf(element Element, expected string) (Value, bool, bool) {
	owningType, handled, ok := e.structureOwningType(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	if owningType.Kind != ElementValue {
		return nullValue(), true, true
	}
	matches, known := e.isMetaclass(owningType.Element, expected)
	if !known {
		return Value{}, true, false
	}
	if !matches {
		return nullValue(), true, true
	}
	return owningType, true, true
}

func (e *Evaluator) structureOwningMembership(element Element) (Value, bool, bool) {
	if element.IsMembership {
		return nullValue(), true, true
	}
	relationship, present, known := e.options.Structure.OwningRelationship(element)
	if !known {
		return Value{}, true, false
	}
	if !present {
		return nullValue(), true, true
	}
	isMembership, known := e.isMetaclass(relationship, "OwningMembership")
	if !known {
		return Value{}, true, false
	}
	if !isMembership {
		return nullValue(), true, true
	}
	if !relationship.IsMembership {
		return elementValue(relationship), true, true
	}
	return membershipValue(relationship.Membership), true, true
}

func (e *Evaluator) structureOwningNamespace(element Element) (Value, bool, bool) {
	membership, handled, ok := e.structureOwningMembership(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	var membershipElement Element
	switch membership.Kind {
	case MembershipValue:
		membershipElement = MembershipElement(membership.Membership)
	case ElementValue:
		membershipElement = membership.Element
	default:
		return nullValue(), true, true
	}
	namespaces, known := e.relationshipEndpoints(membershipElement, "membershipOwningNamespace")
	if !known {
		return Value{}, true, false
	}
	if len(namespaces) == 0 {
		return nullValue(), true, true
	}
	if len(namespaces) != 1 || namespaces[0].Kind != ElementValue {
		return Value{}, true, false
	}
	namespace := namespaces[0].Element
	isNamespace, known := e.isMetaclass(namespace, "Namespace")
	if !known {
		return Value{}, true, false
	}
	if !isNamespace {
		return nullValue(), true, true
	}
	return elementValue(namespace), true, true
}

func (e *Evaluator) structureOptional(element Element) (Value, bool, bool) {
	value, present, known := e.options.Structure.OwningRelationship(element)
	if !known {
		return Value{}, true, false
	}
	if !present {
		return nullValue(), true, true
	}
	return elementValue(value), true, true
}

func (e *Evaluator) structureOwnedRelationshipValues(element Element) (Value, bool, bool) {
	relationships, ok := e.options.Structure.OwnedRelationships(element)
	if !ok {
		return Value{}, true, false
	}
	values := make([]Value, 0, len(relationships))
	for _, relationship := range relationships {
		values = append(values, elementValue(relationship))
	}
	return uniqueStructureValueSequence(values, e.options.Structure), true, true
}

func (e *Evaluator) structureOwnedElements(element Element) (Value, bool, bool) {
	relationships, ok := e.options.Structure.OwnedRelationships(element)
	if !ok {
		return Value{}, true, false
	}
	var values []Element
	for _, relationship := range relationships {
		related, ok := e.options.Structure.OwnedRelatedElements(relationship)
		if !ok {
			return Value{}, true, false
		}
		values = append(values, related...)
	}
	return uniqueStructureValueSequence(structureSequence(values).Values, e.options.Structure), true, true
}

func (e *Evaluator) structureOwnedElementFilter(element Element, expected string) (Value, bool, bool) {
	owned, handled, ok := e.structureOwnedElements(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	values, ok := e.structureFilterValues(owned.Values, expected)
	if !ok {
		return Value{}, true, false
	}
	return sequence(values...), true, true
}

// structureOwnedFilter is the element's owned relationships of the expected
// metaclass, computed once per element and metaclass for every collection over it.
func (e *Evaluator) structureOwnedFilter(element Element, expected string, memberships bool) (Value, bool, bool) {
	key, kind := element.Key(), memoOwnedFilter
	if memberships {
		kind = memoOwnedMembershipFilter
	}
	if value, handled, ok, known := e.memoized(key, kind, expected); known {
		return value, handled, ok
	}
	value, handled, ok := e.computeStructureOwnedFilter(element, expected, memberships)
	value.Values = sharedValueList(value.Values)
	return e.memoize(key, kind, expected, value, handled, ok)
}

func (e *Evaluator) computeStructureOwnedFilter(element Element, expected string, memberships bool) (Value, bool, bool) {
	relationships, ok := e.options.Structure.OwnedRelationships(element)
	if !ok {
		return Value{}, true, false
	}
	values := make([]Element, 0, len(relationships))
	for _, relationship := range relationships {
		matches, known := e.isMetaclass(relationship, expected)
		if !known {
			return Value{}, true, false
		}
		if matches {
			values = append(values, relationship)
		}
	}
	if memberships {
		sequence, ok := structureMembershipSequence(values)
		if !ok {
			return Value{}, true, false
		}
		return uniqueStructureValueSequence(sequence.Values, e.options.Structure), true, true
	}
	return uniqueStructureValueSequence(structureSequence(values).Values, e.options.Structure), true, true
}

// structureOwnedFeatures is Type::ownedFeature, computed once per element.
func (e *Evaluator) structureOwnedFeatures(element Element) (Value, bool, bool) {
	return e.memoizedStructureValue(memoOwnedFeatures, element, e.computeStructureOwnedFeatures)
}

func (e *Evaluator) computeStructureOwnedFeatures(element Element) (Value, bool, bool) {
	memberships, handled, ok := e.structureOwnedFilter(element, "FeatureMembership", true)
	if !handled || !ok {
		return Value{}, true, false
	}
	var features []Value
	for _, membership := range memberships.Values {
		handle := Element{Membership: membership.Membership, IsMembership: true}
		members, ok := e.structureMembershipMembers(handle)
		if !ok {
			return Value{}, true, false
		}
		for _, member := range members {
			if member.IsMembership {
				continue
			}
			isFeature, known := e.isMetaclass(member, "Feature")
			if !known {
				return Value{}, true, false
			}
			if isFeature {
				features = append(features, elementValue(member))
			}
		}
	}
	return uniqueStructureValueSequence(features, e.options.Structure), true, true
}

// structureOwnedMembers is Namespace::ownedMember, computed once per element.
func (e *Evaluator) structureOwnedMembers(element Element) (Value, bool, bool) {
	return e.memoizedStructureValue(memoOwnedMembers, element, e.computeStructureOwnedMembers)
}

func (e *Evaluator) computeStructureOwnedMembers(element Element) (Value, bool, bool) {
	memberships, handled, ok := e.structureOwnedFilter(element, "OwningMembership", true)
	if !handled || !ok {
		return Value{}, true, false
	}
	var members []Element
	for _, membership := range memberships.Values {
		handle := Element{Membership: membership.Membership, IsMembership: true}
		values, ok := e.structureMembershipMembers(handle)
		if !ok {
			return Value{}, true, false
		}
		members = append(members, values...)
	}
	return uniqueStructureValueSequence(structureSequence(members).Values, e.options.Structure), true, true
}

// structureEffectiveFeatures memoizes Type::feature per element: directedFeature,
// input, output and the filtered features all project from it.
func (e *Evaluator) structureEffectiveFeatures(element Element) (Value, bool, bool) {
	return e.memoizedStructureValue(memoEffectiveFeatures, element, e.computeStructureEffectiveFeatures)
}

func (e *Evaluator) computeStructureEffectiveFeatures(element Element) (Value, bool, bool) {
	if element.Symbol != nil && e.model != nil {
		portUsage, known := e.isMetaclass(element, "PortUsage")
		if known && portUsage {
			return e.structurePortUsageFeatures(element)
		}
	}
	isConjugatedPortDefinition, known := e.isMetaclass(element, "ConjugatedPortDefinition")
	if !known {
		return Value{}, true, false
	}
	if isConjugatedPortDefinition {
		return e.structureConjugatedPortDefinitionFeatures(element)
	}
	owned, handled, ok := e.structureOwnedFeatures(element)
	if !handled || !ok {
		e.recordUnsupportedReason(element, "Type", "feature", Reason{
			Category:   ReasonDependsOnUnsupported,
			Dependency: "Type::ownedFeature",
		})
		return Value{}, true, false
	}
	if element.Symbol == nil {
		inherited, handled, ok := e.structureInheritedFeatures(element)
		if !handled || !ok {
			e.recordUnsupportedReason(element, "Type", "feature", Reason{
				Category:   ReasonDependsOnUnsupported,
				Dependency: "Type::inheritedFeature",
			})
			return Value{}, true, false
		}
		return sequence(e.mergeMembershipProjections(owned.Values, inherited.Values, nil)...), true, true
	}
	if !e.completeMembers(element.Symbol) {
		e.recordMemberCompletenessFailure(element, "Type", "feature", element.Symbol)
		return Value{}, true, false
	}
	all, ok := e.model.ReflectiveElements(element.Symbol, "feature")
	if !ok {
		e.recordUnsupportedReason(element, "Type", "feature", Reason{
			Category: ReasonIncompleteStructure,
			Detail:   "Type::feature has unavailable semantic membership sources",
		})
		return Value{}, true, false
	}
	inherited, ok := e.structureInheritedSymbols(element, all)
	if !ok {
		e.recordUnsupportedReason(element, "Type", "feature", Reason{
			Category: ReasonUnrepresentedEndpoint,
			Detail:   "Type::feature owned specialization endpoints are unavailable",
		})
		return Value{}, true, false
	}
	values := append(slicesClone(owned.Values), symbolSequence(inherited).Values...)
	return uniqueStructureValueSequence(values, e.options.Structure), true, true
}

// structurePortUsageFeatures is Type::feature of a port usage: those of the port definition
// its ConjugatedPortTyping names, else its own port features, else those of its types.
func (e *Evaluator) structurePortUsageFeatures(element Element) (Value, bool, bool) {
	definition, conjugated, ok := e.structureConjugatedPortTypingDefinition(element)
	if !ok {
		return Value{}, true, false
	}
	if conjugated {
		return e.structureEffectiveFeatures(definition)
	}
	features, ok := e.portFeatureSymbols(element.Symbol)
	if !ok {
		return Value{}, true, false
	}
	if len(features) != 0 {
		return symbolSequence(features), true, true
	}
	types, handled, ok := e.structureFeatureTypes(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	var inherited []Value
	for _, typ := range types.Values {
		if typ.Kind != ElementValue {
			return Value{}, true, false
		}
		features, handled, ok := e.structureEffectiveFeatures(typ.Element)
		if !handled || !ok {
			return Value{}, true, false
		}
		inherited = append(inherited, features.Values...)
	}
	return uniqueStructureValueSequence(inherited, e.options.Structure), true, true
}

// structureConjugatedPortTypingDefinition is the ConjugatedPortDefinition a port usage's
// ConjugatedPortTyping names; found is false for a usage typed some other way.
func (e *Evaluator) structureConjugatedPortTypingDefinition(element Element) (definition Element, found, ok bool) {
	relationships, known := e.options.Structure.OwnedRelationships(element)
	if !known {
		return Element{}, false, false
	}
	for _, relationship := range relationships {
		isConjugatedTyping, known := e.isMetaclass(relationship, "ConjugatedPortTyping")
		if !known {
			return Element{}, false, false
		}
		if !isConjugatedTyping {
			continue
		}
		definitions, known := e.relationshipEndpoints(relationship, "conjugatedPortDefinition")
		if !known {
			return Element{}, false, false
		}
		definitions, known = e.structureFilterValues(definitions, "ConjugatedPortDefinition")
		if !known || len(definitions) != 1 || definitions[0].Kind != ElementValue {
			return Element{}, false, false
		}
		return definitions[0].Element, true, true
	}
	return Element{}, false, true
}

// portFeatureSymbols lists the semantic model's port features of port; false when one has no symbol.
func (e *Evaluator) portFeatureSymbols(port *symbols.Symbol) ([]*symbols.Symbol, bool) {
	var features []*symbols.Symbol
	for _, feature := range e.model.PortFeatures(port) {
		if feature.Symbol == nil {
			return nil, false
		}
		features = append(features, feature.Symbol)
	}
	return features, true
}

// structureConjugatedPortDefinitionFeatures is Type::feature of a conjugated port
// definition: the features of the port definition it conjugates.
func (e *Evaluator) structureConjugatedPortDefinitionFeatures(element Element) (Value, bool, bool) {
	original, ok := e.Property(element, "ConjugatedPortDefinition", "originalPortDefinition")
	if !ok || original.Kind != ElementValue {
		return Value{}, true, false
	}
	isPortDefinition, known := e.isMetaclass(original.Element, "PortDefinition")
	if !known {
		return Value{}, true, false
	}
	if isPortDefinition && original.Element.Symbol != nil && e.model != nil {
		features, ok := e.portFeatureSymbols(original.Element.Symbol)
		if !ok {
			return Value{}, true, false
		}
		return symbolSequence(features), true, true
	}
	owned, handled, ok := e.structureOwnedFeatures(original.Element)
	if !handled || !ok {
		return Value{}, true, false
	}
	inherited, ok := e.structureInheritedValues(original.Element, "feature")
	if !ok {
		e.recordUnsupportedReason(original.Element, "Type", "feature", Reason{
			Category: ReasonUnresolvedReference,
			Detail:   "ConjugatedPortDefinition::feature has unresolved specialization references",
		})
		return Value{}, true, false
	}
	values := append(slicesClone(owned.Values), inherited...)
	return uniqueStructureValueSequence(values, e.options.Structure), true, true
}

func (e *Evaluator) structureDirectedFeatures(element Element, property string) (Value, bool, bool) {
	unsupported := func(reason Reason) (Value, bool, bool) {
		e.recordUnsupportedReason(element, "Type", property, reason)
		return Value{}, true, false
	}
	ownedFeatures, ownedHandled, ownedOK := e.structureOwnedFeatures(element)
	if !ownedHandled || !ownedOK {
		return unsupported(Reason{
			Category: ReasonUnrepresentedEndpoint,
			Detail:   "Type::" + property + " owned feature memberships are unavailable",
		})
	}
	owned := make(map[ElementKey]bool, len(ownedFeatures.Values))
	for _, feature := range ownedFeatures.Values {
		if feature.Kind != ElementValue {
			return unsupported(Reason{
				Category: ReasonUnrepresentedEndpoint,
				Detail:   "Type::" + property + " owned feature is not an element",
			})
		}
		owned[feature.Element.Key()] = true
	}
	features, handled, ok := e.structureEffectiveFeatures(element)
	if !handled || !ok {
		return unsupported(Reason{
			Category:   ReasonDependsOnUnsupported,
			Dependency: "Type::feature",
		})
	}
	directions := e.structureFeatureDirections(element, features.Values)
	var directed []Value
	for i, feature := range features.Values {
		if feature.Kind != ElementValue {
			return unsupported(Reason{
				Category: ReasonUnrepresentedEndpoint,
				Detail:   "Type::" + property + " effective feature is not an element",
			})
		}
		// A feature list longer than the one the directions were derived from is read directly.
		direction, known := ast.DirNone, false
		if i >= len(directions) {
			direction, known = e.structureEffectiveDirection(element, feature.Element)
		} else if directions[i].Kind == IntegerValue {
			direction, known = ast.FeatureDirection(directions[i].Integer), true
		}
		if !known {
			reason := Reason{
				Category: ReasonIncompleteStructure,
				Detail:   "Type::" + property + " effective direction is unavailable",
			}
			if featureSymbol := e.structureElementSymbol(feature.Element); featureSymbol != nil {
				reason.Detail += " for " + symbols.FQNOf(featureSymbol)
				if e.resolver != nil && e.resolver.Index() != nil && e.resolver.Index().Library(featureSymbol) {
					if _, ok := identity.LibraryCatalog(e.resolver.Index()).ElementForSymbol(featureSymbol); ok {
						reason.Category = ReasonMissingStructure
						reason.Detail += " (catalogued library feature has no direction in the minimal stub)"
					} else {
						reason.Category = ReasonLibraryTargetWithoutCatalogIdentity
						reason.Detail = symbols.FQNOf(featureSymbol)
					}
				}
			} else if id := e.structureIdentityLabel(feature.Element); id != "" {
				reason.Detail += " for " + id
			} else if feature.Element.Aspect != "" {
				reason.Detail += " for " + feature.Element.Aspect
			} else {
				reason.Detail += " because its semantic symbol is unavailable"
			}
			return unsupported(reason)
		}
		if property == "directedFeature" {
			if direction == ast.DirNone {
				continue
			}
		} else {
			if property == "input" && direction != ast.DirIn && direction != ast.DirInOut {
				continue
			}
			if property == "output" && direction != ast.DirOut && direction != ast.DirInOut {
				continue
			}
		}
		directed = append(directed, feature)
	}
	return sequence(directed...), true, true
}

func (e *Evaluator) structureEffectiveDirection(owner, feature Element) (ast.FeatureDirection, bool) {
	return e.structureDirectionThrough(owner, feature, map[ElementKey]bool{})
}

// structureFeatureDirections holds the direction the element gives each of its effective
// features, in their order, up to the first that is not an element or has none (held as null).
func (e *Evaluator) structureFeatureDirections(element Element, features []Value) []Value {
	directions, _, _ := e.memoizedStructureValue(memoFeatureDirections, element, func(Element) (Value, bool, bool) {
		found := make([]ast.FeatureDirection, 0, len(features))
		unknownLast := false
		visited := map[ElementKey]bool{}
		for _, feature := range features {
			if feature.Kind != ElementValue {
				break
			}
			clear(visited)
			direction, known := e.structureDirectionThrough(element, feature.Element, visited)
			if !known {
				unknownLast = true
				break
			}
			found = append(found, direction)
		}
		return sequence(e.structureSharedDirections(found, unknownLast)...), true, true
	})
	return directions.Values
}

// directionSpellings spells each direction, and unknownDirectionSpelling one that is not known.
var directionSpellings = [...]byte{ast.DirNone: 'n', ast.DirIn: 'i', ast.DirOut: 'o', ast.DirInOut: 'b'}

// featureChainingFeature names the property a chain-dependent derivation declines over.
const featureChainingFeature = "Feature::chainingFeature"

const unknownDirectionSpelling = '?'

// structureSharedDirections is the list of direction values, a null last when unknownLast:
// types whose directions spell the same share one list, which readers only read.
func (e *Evaluator) structureSharedDirections(found []ast.FeatureDirection, unknownLast bool) []Value {
	spelling := make([]byte, 0, len(found)+1)
	for _, direction := range found {
		if direction < 0 || int(direction) >= len(directionSpellings) {
			return directionValues(found, unknownLast)
		}
		spelling = append(spelling, directionSpellings[direction])
	}
	if unknownLast {
		spelling = append(spelling, unknownDirectionSpelling)
	}
	e.mu.RLock()
	shared, known := e.structureDirectionLists[string(spelling)]
	e.mu.RUnlock()
	if known {
		return shared
	}
	directions := directionValues(found, unknownLast)
	e.mu.Lock()
	defer e.mu.Unlock()
	if shared, known := e.structureDirectionLists[string(spelling)]; known {
		return shared
	}
	if e.structureDirectionLists == nil {
		e.structureDirectionLists = make(map[string][]Value)
	}
	e.structureDirectionLists[string(spelling)] = directions
	return directions
}

func directionValues(found []ast.FeatureDirection, unknownLast bool) []Value {
	directions := make([]Value, 0, len(found)+1)
	for _, direction := range found {
		directions = append(directions, Value{Kind: IntegerValue, Integer: int64(direction), Success: true})
	}
	if unknownLast {
		directions = append(directions, nullValue())
	}
	return slices.Clip(directions)
}

// structureDirectionThrough reads feature's direction from owner; visited holds the types
// already read on the way here, so types that specialize or conjugate each other end the walk.
func (e *Evaluator) structureDirectionThrough(
	owner, feature Element, visited map[ElementKey]bool,
) (ast.FeatureDirection, bool) {
	if visited[owner.Key()] {
		return ast.DirNone, false
	}
	visited[owner.Key()] = true
	if direction, ok, settled := e.structureConjugatedDirection(owner, feature, visited); settled {
		return direction, ok
	}

	featureSymbol := e.structureElementSymbol(feature)
	ownerSymbol := e.structureElementSymbol(owner)
	if ownerSymbol == nil {
		// An inheritance the graph leaves unstated keeps the feature's own direction.
		if general, found, known := e.structureGeneralWithFeature(owner, feature, visited); known && found {
			return e.structureDirectionThrough(general, feature, visited)
		}
	}
	if ownerSymbol != nil && featureSymbol != nil {
		if direction, settled := e.structureModelDirection(owner, ownerSymbol, featureSymbol); settled {
			return direction, true
		}
	}
	if direction, ok, settled := e.structureStatedDirection(feature); settled {
		return direction, ok
	}
	if featureSymbol != nil && e.model != nil {
		if direction, settled := e.structureDeclaredDirection(ownerSymbol, featureSymbol); settled {
			return direction, true
		}
	}
	return e.structureMembershipDirection(feature)
}

// structureConjugatedDirection is the direction of feature read through a conjugation of owner: a
// conjugated port definition, or a port usage's conjugated typing of a feature it does not own,
// reverses the direction the original definition gives. settled is false when owner conjugates nothing.
func (e *Evaluator) structureConjugatedDirection(
	owner, feature Element, visited map[ElementKey]bool,
) (direction ast.FeatureDirection, ok, settled bool) {
	if isConjugatedPortDefinition, known := e.isMetaclass(owner, "ConjugatedPortDefinition"); known &&
		isConjugatedPortDefinition {
		original, ok := e.Property(owner, "ConjugatedPortDefinition", "originalPortDefinition")
		if !ok || original.Kind != ElementValue {
			return ast.DirNone, false, true
		}
		direction, ok := e.structureDirectionThrough(original.Element, feature, visited)
		if !ok {
			return ast.DirNone, false, true
		}
		return semantics.ConjugateDirection(direction), true, true
	}
	// A feature the port owns keeps its own direction; a typing reverses only what it inherits.
	if isPortUsage, known := e.isMetaclass(owner, "PortUsage"); known && isPortUsage && !e.structureKnownToOwnFeature(owner, feature) {
		relationships, known := e.options.Structure.OwnedRelationships(owner)
		if !known {
			return ast.DirNone, false, true
		}
		for _, relationship := range relationships {
			isConjugatedTyping, known := e.isMetaclass(relationship, "ConjugatedPortTyping")
			if !known {
				return ast.DirNone, false, true
			}
			if !isConjugatedTyping {
				continue
			}
			conjugated, known := e.relationshipEndpoints(relationship, "conjugatedPortDefinition")
			if !known || len(conjugated) != 1 || conjugated[0].Kind != ElementValue {
				return ast.DirNone, false, true
			}
			original, ok := e.Property(
				conjugated[0].Element, "ConjugatedPortDefinition", "originalPortDefinition",
			)
			if !ok || original.Kind != ElementValue {
				return ast.DirNone, false, true
			}
			direction, ok := e.structureDirectionThrough(original.Element, feature, visited)
			if !ok {
				return ast.DirNone, false, true
			}
			return semantics.ConjugateDirection(direction), true, true
		}
	}
	return ast.DirNone, false, false
}

// structureModelDirection is the direction the model gives featureSymbol within ownerSymbol: a
// port's own feature direction, else the effective one. settled is false when the model gives none.
func (e *Evaluator) structureModelDirection(
	owner Element, ownerSymbol, featureSymbol *symbols.Symbol,
) (ast.FeatureDirection, bool) {
	portUsage, portUsageKnown := e.isMetaclass(owner, "PortUsage")
	portDefinition, portDefinitionKnown := e.isMetaclass(owner, "PortDefinition")
	if e.model != nil && (portUsageKnown && portUsage || portDefinitionKnown && portDefinition) {
		for _, portFeature := range e.model.PortFeatures(ownerSymbol) {
			if portFeature.Symbol == featureSymbol {
				return portFeature.Direction, true
			}
		}
	}
	direction := e.model.EffectiveDirection(ownerSymbol, featureSymbol)
	if direction != ast.DirNone {
		return direction, true
	}
	return ast.DirNone, false
}

// structureStatedDirection is the direction the graph states on feature. settled is false when it states none.
func (e *Evaluator) structureStatedDirection(feature Element) (parsed ast.FeatureDirection, ok, settled bool) {
	value, ok := e.options.Structure.Attribute(feature, "direction")
	var direction string
	if ok {
		switch value.Kind {
		case EnumValue:
			direction = value.Enum
		case StringValue:
			direction = value.String
		case NullValue:
		default:
			return ast.DirNone, false, true
		}
	}
	switch direction {
	case ast.DirIn.String():
		return ast.DirIn, true, true
	case ast.DirOut.String():
		return ast.DirOut, true, true
	case ast.DirInOut.String():
		return ast.DirInOut, true, true
	case ast.DirNone.String():
		return ast.DirNone, true, true
	}
	return ast.DirNone, false, false
}

// structureDeclaredDirection is the direction featureSymbol's declaration gives it. settled is false when it gives none.
func (e *Evaluator) structureDeclaredDirection(ownerSymbol, featureSymbol *symbols.Symbol) (ast.FeatureDirection, bool) {
	if ownerSymbol == nil {
		if declaringOwner := featureSymbol.Owner(); declaringOwner != nil {
			if direction := e.model.EffectiveDirection(declaringOwner, featureSymbol); direction != ast.DirNone {
				return direction, true
			}
		}
	}
	if direction := e.model.DeclaredDirection(featureSymbol); direction != ast.DirNone {
		return direction, true
	}
	// A parameter takes its membership's parameterDirection(): out for a return, else in (KerML 8.3.4.6.4).
	kind := e.structureOwningMembershipMetaclass(featureSymbol)
	switch {
	case kind == "ReturnParameterMembership" || e.options.Structure.Specializes(kind, "ReturnParameterMembership"):
		return ast.DirOut, true
	case kind == "ParameterMembership" || e.options.Structure.Specializes(kind, "ParameterMembership"):
		return ast.DirIn, true
	}
	if ownerSymbol == nil && featureSymbol.Owner() != nil {
		return ast.DirNone, true
	}
	return ast.DirNone, false
}

// structureOwningMembershipMetaclass is the metaclass of the membership through which a
// symbol's owner owns it, read from the model once per symbol.
func (e *Evaluator) structureOwningMembershipMetaclass(symbol *symbols.Symbol) string {
	e.mu.RLock()
	kind, found := e.structureOwningMembershipMetaclasses[symbol]
	e.mu.RUnlock()
	if found {
		return kind
	}
	kind = e.model.MembershipMetaclassOf(symbol.Owner(), symbol)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.structureOwningMembershipMetaclasses == nil {
		e.structureOwningMembershipMetaclasses = make(map[*symbols.Symbol]string)
	}
	e.structureOwningMembershipMetaclasses[symbol] = kind
	return kind
}

// structureMembershipDirection is the parameterDirection() of feature's owning membership: out for a
// return parameter, in for a parameter, none otherwise.
func (e *Evaluator) structureMembershipDirection(feature Element) (ast.FeatureDirection, bool) {
	membership, handled, known := e.structureOwningMembership(feature)
	if !handled || !known {
		return ast.DirNone, false
	}
	var membershipElement Element
	switch membership.Kind {
	case MembershipValue:
		membershipElement = MembershipElement(membership.Membership)
	case ElementValue:
		membershipElement = membership.Element
	case NullValue:
		return ast.DirNone, true
	default:
		return ast.DirNone, false
	}
	isReturn, known := e.isMetaclass(membershipElement, "ReturnParameterMembership")
	if !known {
		return ast.DirNone, false
	}
	if isReturn {
		return ast.DirOut, true
	}
	isParameter, known := e.isMetaclass(membershipElement, "ParameterMembership")
	if !known {
		return ast.DirNone, false
	}
	if isParameter {
		return ast.DirIn, true
	}
	return ast.DirNone, true
}

// structureUsageSymbol is the symbol behind an element on either structure: a
// graph element's declaration, or the symbol a symbol-backed structure projects.
func (e *Evaluator) structureUsageSymbol(element Element) *symbols.Symbol {
	if sym := e.structureElementSymbol(element); sym != nil {
		return sym
	}
	sym, _ := e.structureSymbolOf(element)
	return sym
}

// structureGeneralWithFeature is the general type a graph owner inherits feature from, whose view
// Type::directionOf takes (KerML 8.3.3.1.10); none when owner owns it or only visited types reach it.
func (e *Evaluator) structureGeneralWithFeature(
	owner, feature Element, visited map[ElementKey]bool,
) (Element, bool, bool) {
	owns, known := e.structureOwnsFeature(owner, feature)
	if !known || owns {
		return Element{}, false, known
	}
	generals, known := e.sharedGeneralTypes(owner)
	if !known {
		return Element{}, false, false
	}
	// Each general is searched from the types visited on the way here, on one reused copy.
	searched := visitedSetPool.Get().(map[ElementKey]bool)
	defer func() {
		clear(searched)
		visitedSetPool.Put(searched)
	}()
	for _, general := range generals {
		clear(searched)
		maps.Copy(searched, visited)
		has, known := e.structureHasFeature(general.Element, feature, searched)
		if !known {
			return Element{}, false, false
		}
		if has {
			return general.Element, true, true
		}
	}
	return Element{}, false, true
}

// visitedSetPool lends the visited sets a search holds only while it runs.
var visitedSetPool = sync.Pool{New: func() any { return map[ElementKey]bool{} }}

func (e *Evaluator) structureKnownToOwnFeature(owner, feature Element) bool {
	owns, known := e.structureOwnsFeature(owner, feature)
	return known && owns
}

// structureOwnsFeature reports whether feature is an owned feature of owner.
func (e *Evaluator) structureOwnsFeature(owner, feature Element) (bool, bool) {
	owned, handled, ok := e.structureOwnedFeatures(owner)
	if !handled || !ok {
		return false, false
	}
	if len(owned.Values) == 0 {
		return false, true
	}
	return e.structureOwnedFeatureSet(owner, owned.Values).holds(feature, e.options.Structure), true
}

// ownedFeatureSet answers sameStructureElement against each of a type's owned features at
// once: by the structure's identity where both elements have one, else by key.
type ownedFeatureSet struct {
	identities   map[string]bool
	unidentified map[ElementKey]bool
	keys         map[ElementKey]bool
}

func newOwnedFeatureSet(features []Value, structure Structure) *ownedFeatureSet {
	set := &ownedFeatureSet{keys: make(map[ElementKey]bool, len(features))}
	identity, _ := structure.(ElementIdentityStructure)
	for _, value := range features {
		if value.Kind != ElementValue {
			continue
		}
		key := value.Element.Key()
		set.keys[key] = true
		if identity == nil {
			continue
		}
		if id, ok := identity.ElementIdentity(value.Element); ok {
			if set.identities == nil {
				set.identities = make(map[string]bool, len(features))
			}
			set.identities[id] = true
		} else {
			if set.unidentified == nil {
				set.unidentified = make(map[ElementKey]bool)
			}
			set.unidentified[key] = true
		}
	}
	return set
}

func (set *ownedFeatureSet) holds(feature Element, structure Structure) bool {
	if identity, ok := structure.(ElementIdentityStructure); ok {
		if id, ok := identity.ElementIdentity(feature); ok {
			return set.identities[id] || set.unidentified[feature.Key()]
		}
	}
	return set.keys[feature.Key()]
}

// structureOwnedFeatureSet is the set of owner's owned features, built once per owner.
func (e *Evaluator) structureOwnedFeatureSet(owner Element, features []Value) *ownedFeatureSet {
	key := owner.Key()
	e.mu.RLock()
	set, found := e.structureOwnedFeatureSets[key]
	e.mu.RUnlock()
	if found {
		return set
	}
	set = newOwnedFeatureSet(features, e.options.Structure)
	e.mu.Lock()
	defer e.mu.Unlock()
	if shared, found := e.structureOwnedFeatureSets[key]; found {
		return shared
	}
	if e.structureOwnedFeatureSets == nil {
		e.structureOwnedFeatureSets = make(map[ElementKey]*ownedFeatureSet)
	}
	e.structureOwnedFeatureSets[key] = set
	return set
}

// structureHasFeature reports whether typ owns feature or reaches it through
// the types it specializes or conjugates.
func (e *Evaluator) structureHasFeature(typ, feature Element, visited map[ElementKey]bool) (bool, bool) {
	if visited[typ.Key()] {
		return false, true
	}
	visited[typ.Key()] = true
	owns, known := e.structureOwnsFeature(typ, feature)
	if !known || owns {
		return owns, known
	}
	supertypes, known := e.structureOwnedSupertypes(typ)
	if !known {
		return false, false
	}
	for _, supertype := range supertypes {
		has, known := e.structureHasFeature(supertype, feature, visited)
		if !known || has {
			return has, known
		}
	}
	return false, true
}

func (e *Evaluator) structureElementSymbol(element Element) *symbols.Symbol {
	if element.Symbol != nil {
		return element.Symbol
	}
	if element.Node == nil {
		if structure, ok := e.options.Structure.(LibrarySymbolResolver); ok {
			if symbol, found := structure.LibrarySymbol(element); found {
				return symbol
			}
		}
		return nil
	}
	if e.model == nil {
		return nil
	}
	var scope *symbols.Scope
	if element.Container != nil {
		scope = element.Container.Scope
	}
	symbol, found := e.model.SymbolDeclaring(scope, element.Node)
	if !found {
		return nil
	}
	return symbol
}

func (e *Evaluator) structureDirectedUsages(element Element) (Value, bool, bool) {
	directed, handled, ok := e.structureDirectedFeatures(element, "directedFeature")
	if !handled || !ok {
		definingClass := "Usage"
		if isDefinition, known := e.isMetaclass(element, "Definition"); known && isDefinition {
			definingClass = "Definition"
		}
		e.recordUnsupportedReason(
			element, definingClass, "directedUsage",
			Reason{Category: ReasonDependsOnUnsupported, Dependency: "Type::directedFeature"},
		)
		return Value{}, true, false
	}
	var usages []Value
	for _, feature := range directed.Values {
		if feature.Kind != ElementValue {
			return Value{}, true, false
		}
		matches, known := e.isMetaclass(feature.Element, "Usage")
		if !known {
			return Value{}, true, false
		}
		if matches {
			usages = append(usages, feature)
		}
	}
	return sequence(usages...), true, true
}

func (e *Evaluator) structureInheritedFeatures(element Element) (Value, bool, bool) {
	if element.Symbol == nil {
		values, ok := e.structureInheritedValues(element, "feature")
		if !ok {
			e.recordUnsupportedReason(element, "Type", "inheritedFeature", Reason{
				Category: ReasonUnresolvedReference,
				Detail:   "Type::inheritedFeature has unresolved specialization references",
			})
			return Value{}, true, false
		}
		return sequence(values...), true, true
	}
	if !e.completeMembers(element.Symbol) {
		e.recordMemberCompletenessFailure(element, "Type", "inheritedFeature", element.Symbol)
		return Value{}, true, false
	}
	all, ok := e.model.ReflectiveElements(element.Symbol, "feature")
	if !ok {
		e.recordUnsupportedReason(element, "Type", "inheritedFeature", Reason{
			Category: ReasonIncompleteStructure,
			Detail:   "Type::inheritedFeature has unavailable semantic membership sources",
		})
		return Value{}, true, false
	}
	inherited, ok := e.structureInheritedSymbols(element, all)
	if !ok {
		e.recordUnsupportedReason(element, "Type", "inheritedFeature", Reason{
			Category: ReasonUnrepresentedEndpoint,
			Detail:   "Type::inheritedFeature owned specialization endpoints are unavailable",
		})
		return Value{}, true, false
	}
	return symbolSequence(inherited), true, true
}

func (e *Evaluator) structureEffectiveFeatureMemberships(element Element) (Value, bool, bool) {
	owned, handled, ok := e.structureOwnedFilter(element, "FeatureMembership", true)
	if !handled || !ok {
		e.recordUnsupportedReason(element, "Type", "featureMembership", Reason{
			Category: ReasonUnrepresentedEndpoint,
			Detail:   "Type::featureMembership has an unrepresented owned FeatureMembership endpoint",
		})
		return Value{}, true, false
	}
	if element.Symbol == nil {
		inherited, ok := e.structureInheritedValues(element, "featureMembership")
		if !ok {
			e.recordUnsupportedReason(element, "Type", "featureMembership", Reason{
				Category: ReasonUnresolvedReference,
				Detail:   "Type::featureMembership has unresolved specialization references",
			})
			return Value{}, true, false
		}
		return sequence(e.mergeMembershipProjections(owned.Values, inherited, nil)...), true, true
	}
	if !e.completeMembers(element.Symbol) {
		e.recordMemberCompletenessFailure(element, "Type", "featureMembership", element.Symbol)
		return Value{}, true, false
	}
	all, ok := e.model.ReflectiveElements(element.Symbol, "feature")
	if !ok {
		e.recordUnsupportedReason(element, "Type", "featureMembership", Reason{
			Category: ReasonIncompleteStructure,
			Detail:   "Type::featureMembership has unavailable semantic membership sources",
		})
		return Value{}, true, false
	}
	inheritedSymbols, ok := e.structureInheritedSymbols(element, all)
	if !ok {
		e.recordUnsupportedReason(element, "Type", "featureMembership", Reason{
			Category: ReasonUnrepresentedEndpoint,
			Detail:   "Type::featureMembership owned specialization endpoints are unavailable",
		})
		return Value{}, true, false
	}
	inherited, ok := e.structureFeatureMemberships(inheritedSymbols)
	if !ok {
		e.recordUnsupportedReason(element, "Type", "featureMembership", Reason{
			Category:   ReasonDependsOnUnsupported,
			Dependency: "Type::inheritedFeature",
			Detail:     "inherited features could not be classified as FeatureMemberships",
		})
		return Value{}, true, false
	}
	values := append(slicesClone(owned.Values), membershipSequence(inherited).Values...)
	return uniqueStructureValueSequence(values, e.options.Structure), true, true
}

func (e *Evaluator) structureFeatureMemberships(members []*symbols.Symbol) ([]Membership, bool) {
	all := memberships(members)
	features := make([]Membership, 0, len(all))
	for _, membership := range all {
		isFeatureMembership, known := e.isMetaclass(MembershipElement(membership), "FeatureMembership")
		if !known {
			return nil, false
		}
		if isFeatureMembership {
			features = append(features, membership)
		}
	}
	return features, true
}

func (e *Evaluator) structureInheritedMemberships(element Element) (Value, bool, bool) {
	if element.Symbol == nil {
		values, ok := e.structureInheritedValues(element, "membership")
		if !ok {
			e.recordUnsupportedReason(element, "Type", "inheritedMembership", Reason{
				Category: ReasonUnresolvedReference,
				Detail:   "Type::inheritedMembership has unresolved specialization references",
			})
			return Value{}, true, false
		}
		return sequence(values...), true, true
	}
	if !e.completeMembers(element.Symbol) {
		e.recordMemberCompletenessFailure(element, "Type", "inheritedMembership", element.Symbol)
		return Value{}, true, false
	}
	all, ok := e.model.ReflectiveElements(element.Symbol, "member")
	if !ok {
		e.recordUnsupportedReason(element, "Type", "inheritedMembership", Reason{
			Category: ReasonIncompleteStructure,
			Detail:   "Type::inheritedMembership has unavailable semantic membership sources",
		})
		return Value{}, true, false
	}
	inherited, ok := e.structureInheritedSymbols(element, all)
	if !ok {
		e.recordUnsupportedReason(element, "Type", "inheritedMembership", Reason{
			Category: ReasonUnrepresentedEndpoint,
			Detail:   "Type::inheritedMembership owned specialization endpoints are unavailable",
		})
		return Value{}, true, false
	}
	return membershipSequence(memberships(inherited)), true, true
}

func (e *Evaluator) structureInheritedSymbols(element Element, members []*symbols.Symbol) ([]*symbols.Symbol, bool) {
	owner := e.structureElementSymbol(element)
	if owner == nil {
		return nil, false
	}
	supertypes := make(map[*symbols.Symbol]bool)
	visited := make(map[ElementKey]bool)
	var visit func(Element) bool
	visit = func(current Element) bool {
		if visited[current.Key()] {
			return true
		}
		visited[current.Key()] = true
		bases, ok := e.structureOwnedSupertypes(current)
		if !ok {
			return false
		}
		for _, base := range bases {
			symbol := e.structureElementSymbol(base)
			if symbol == nil {
				return false
			}
			supertypes[symbol] = true
			if !visit(base) {
				return false
			}
		}
		return true
	}
	if !visit(element) {
		return nil, false
	}
	inherited := make([]*symbols.Symbol, 0, len(members))
	for _, member := range members {
		if member == nil || member.Owner() == owner || !supertypes[member.Owner()] {
			continue
		}
		if e.resolver != nil && !e.resolver.InheritedMemberVisible(owner, member) {
			continue
		}
		inherited = append(inherited, member)
	}
	return inherited, true
}

// structureOwnedSupertypes lists the type an element conjugates, else the types it
// specializes by clause or by implication, computed once per element.
func (e *Evaluator) structureOwnedSupertypes(element Element) ([]Element, bool) {
	values, ok := e.memoizedValueList(structureValueListKey{element.Key(), "ownedSupertypes"}, func() ([]Value, bool) {
		supertypes, ok := e.computeStructureOwnedSupertypes(element)
		return structureSequence(supertypes).Values, ok
	})
	if !ok {
		return nil, false
	}
	supertypes := make([]Element, len(values))
	for i, value := range values {
		supertypes[i] = value.Element
	}
	return supertypes, true
}

func (e *Evaluator) computeStructureOwnedSupertypes(element Element) ([]Element, bool) {
	conjugators, handled, ok := e.structureOwnedFilter(element, "Conjugation", false)
	if !handled || !ok {
		return nil, false
	}
	if len(conjugators.Values) > 1 {
		return nil, false
	}
	if len(conjugators.Values) == 1 {
		if conjugators.Values[0].Kind != ElementValue {
			return nil, false
		}
		originals, ok := e.relationshipEndpoints(conjugators.Values[0].Element, "originalType")
		if !ok {
			return nil, false
		}
		bases := make([]Element, 0, len(originals))
		for _, original := range originals {
			if original.Kind != ElementValue {
				return nil, false
			}
			isType, known := e.isMetaclass(original.Element, "Type")
			if !known {
				return nil, false
			}
			if isType {
				bases = append(bases, original.Element)
			}
		}
		return uniqueStructureElements(bases, e.options.Structure), true
	}
	return e.structureGeneralTypes(element)
}

func (e *Evaluator) structureInheritedValues(element Element, property string) ([]Value, bool) {
	if e.options.Structure == nil || e.model == nil {
		return nil, false
	}
	return e.memoizedValueList(structureValueListKey{element.Key(), "inherited:" + property}, func() ([]Value, bool) {
		inherited, ok := e.structureInheritedMembershipList(element)
		if !ok {
			return nil, false
		}
		return e.structureSharedMembershipsProperty(inherited, property)
	})
}

// structureValueListKey names a memoized list: a type's non-private memberships, a
// library base's members, or one property's projection of an element's inherited memberships.
type structureValueListKey struct {
	element  ElementKey
	property string
}

// memoizedValueList reads cache under the evaluator mutex and computes outside it. The list
// is served as stored and clipped: its readers only read it or append it to lists of their own.
func (e *Evaluator) memoizedValueList(key structureValueListKey, compute func() ([]Value, bool)) ([]Value, bool) {
	return e.memoizedValueListIf(key, func() ([]Value, bool, bool) {
		values, ok := compute()
		return values, ok, true
	})
}

// memoizedValueListIf is memoizedValueList for a computation that may answer for its
// caller's walk alone (store false): such a result is served but never stored.
func (e *Evaluator) memoizedValueListIf(key structureValueListKey, compute func() ([]Value, bool, bool)) ([]Value, bool) {
	if value, _, ok, known := e.memoized(key.element, memoValueList, key.property); known {
		return value.Values, ok
	}
	values, ok, store := compute()
	values = sharedValueList(values)
	if store {
		value, _, ok := e.memoize(key.element, memoValueList, key.property, Value{Values: values}, true, ok)
		return value.Values, ok
	}
	return values, ok
}

// sharedValueList readies a list for a memo its readers share: an append to it copies
// it, and a list holding a quarter more room than values is stored at its own size.
func sharedValueList(values []Value) []Value {
	if cap(values)-len(values) > len(values)/4 {
		values = slicesClone(values)
	}
	return slices.Clip(values)
}

// structureVisitCut marks a visited set whose walk skipped a type already on it: a
// result computed past such a cut lists only what the entry type had not yet seen.
var structureVisitCut = ElementKey{aspect: "\x00visited-cut"}

// walkMemoized runs compute for key over visited, storing its result only when the walk
// cut nothing, and keeps any cut on record for the enclosing walk.
func (e *Evaluator) walkMemoized(key structureValueListKey, visited map[ElementKey]bool, compute func() ([]Value, bool)) ([]Value, bool) {
	if visited[key.element] {
		visited[structureVisitCut] = true
		return nil, true
	}
	visited[key.element] = true
	cutBefore := visited[structureVisitCut]
	delete(visited, structureVisitCut)
	values, ok := e.memoizedValueListIf(key, func() ([]Value, bool, bool) {
		values, ok := compute()
		return values, ok, !visited[structureVisitCut]
	})
	if cutBefore {
		visited[structureVisitCut] = true
	}
	return values, ok
}

// memoizedStructureValue reads cache under the evaluator mutex and computes outside it. The
// value is served as stored, its list clipped: the properties projecting from it only read it.
func (e *Evaluator) memoizedStructureValue(
	kind memoKind, element Element, compute func(Element) (Value, bool, bool),
) (Value, bool, bool) {
	key := element.Key()
	if value, handled, ok, known := e.memoized(key, kind, ""); known {
		return value, handled, ok
	}
	value, handled, ok := compute(element)
	value.Values = sharedValueList(value.Values)
	return e.memoize(key, kind, "", value, handled, ok)
}

// memoizedElementValues is memoizedStructureValue for a list of elements, served as the
// stored element values: a reader only reads them.
func (e *Evaluator) memoizedElementValues(
	kind memoKind, element Element, compute func(Element) ([]Element, bool),
) ([]Value, bool) {
	value, _, ok := e.memoizedStructureValue(kind, element, func(element Element) (Value, bool, bool) {
		elements, ok := compute(element)
		values := make([]Value, len(elements))
		for i, member := range elements {
			values[i] = elementValue(member)
		}
		return sequence(values...), true, ok
	})
	return value.Values, ok
}

// elementsOfValues copies the elements out of element values, so the caller may edit its list.
func elementsOfValues(values []Value, ok bool) ([]Element, bool) {
	if !ok {
		return nil, false
	}
	elements := make([]Element, len(values))
	for i, value := range values {
		elements[i] = value.Element
	}
	return elements, true
}

// structureInheritedMembershipList is Type::inheritedMembership (KerML 8.3.3.1.10):
// the supertypes' non-private memberships with the redefined features removed.
func (e *Evaluator) structureInheritedMembershipList(element Element) ([]Value, bool) {
	key := element.Key()
	if value, _, ok, known := e.memoized(key, memoInheritedMemberships, ""); known {
		return value.Values, ok
	}
	values, ok := e.computeStructureInheritedMemberships(element)
	value, _, ok := e.memoize(key, memoInheritedMemberships, "", Value{Values: sharedValueList(values)}, true, ok)
	return value.Values, ok
}

func (e *Evaluator) computeStructureInheritedMemberships(element Element) ([]Value, bool) {
	bases, ok := e.structureOwnedSupertypes(element)
	if !ok {
		return nil, false
	}
	key, keyed := e.inheritedSupertypesKey(bases)
	if keyed {
		if candidates, found := e.sharedInheritedCandidates(key); found {
			return e.structureRemoveOwnedRedefinitions(element, candidates)
		}
	}
	var inherited []Value
	visited := map[ElementKey]bool{element.Key(): true}
	for _, base := range bases {
		memberships, ok := e.structureTypeMembers(base, "membership", visited)
		if !ok {
			return nil, false
		}
		inherited = append(inherited, memberships...)
	}
	inherited = uniqueOwnedStructureValues(inherited, e.options.Structure)
	candidates, ok := e.structureRedefinitionCandidates(inherited)
	if !ok {
		return nil, false
	}
	// A walk that cut a type already visited answers for this element alone.
	if keyed && !visited[structureVisitCut] {
		candidates = e.shareInheritedCandidates(key, candidates)
	}
	return e.structureRemoveOwnedRedefinitions(element, candidates)
}

// inheritedSupertypesKey identifies a list of supertypes by the order the evaluator first
// met each in; a list longer than the key holds has none.
func (e *Evaluator) inheritedSupertypesKey(bases []Element) (inheritedSupertypesKey, bool) {
	var key inheritedSupertypesKey
	if len(bases) > len(key.supertypes) {
		return key, false
	}
	e.mu.RLock()
	met := 0
	for ; met < len(bases); met++ {
		ordinal, known := e.structureSupertypeOrdinals[bases[met].Key()]
		if !known {
			break
		}
		key.supertypes[met] = ordinal
	}
	e.mu.RUnlock()
	if met == len(bases) {
		return key, true
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.structureSupertypeOrdinals == nil {
		e.structureSupertypeOrdinals = make(map[ElementKey]int)
	}
	for i := met; i < len(bases); i++ {
		baseKey := bases[i].Key()
		ordinal, known := e.structureSupertypeOrdinals[baseKey]
		if !known {
			ordinal = len(e.structureSupertypeOrdinals) + 1
			e.structureSupertypeOrdinals[baseKey] = ordinal
		}
		key.supertypes[i] = ordinal
	}
	return key, true
}

func (e *Evaluator) sharedInheritedCandidates(key inheritedSupertypesKey) (*redefinitionCandidates, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	candidates, found := e.structureInheritedCandidates[key]
	return candidates, found
}

// shareInheritedCandidates records what the types specializing one list of supertypes
// inherit and returns the record on file: the first stays, so every such type shares one list.
func (e *Evaluator) shareInheritedCandidates(key inheritedSupertypesKey, candidates *redefinitionCandidates) *redefinitionCandidates {
	e.mu.Lock()
	defer e.mu.Unlock()
	if shared, found := e.structureInheritedCandidates[key]; found {
		return shared
	}
	if e.structureInheritedCandidates == nil {
		e.structureInheritedCandidates = make(map[inheritedSupertypesKey]*redefinitionCandidates)
	}
	e.structureInheritedCandidates[key] = candidates
	return candidates
}

// structureGeneralTypes lists the types the element specializes by clause, by role, by
// chaining and by implication, computed once per element.
func (e *Evaluator) structureGeneralTypes(element Element) ([]Element, bool) {
	return elementsOfValues(e.sharedGeneralTypes(element))
}

func (e *Evaluator) sharedGeneralTypes(element Element) ([]Value, bool) {
	return e.memoizedElementValues(memoGeneralTypes, element, e.computeStructureGeneralTypes)
}

func (e *Evaluator) computeStructureGeneralTypes(element Element) ([]Element, bool) {
	bases, ok := e.structureSpecializedGeneralTypes(element)
	if !ok {
		return nil, false
	}
	roles, ok := e.structureRoleGenerals(element)
	if !ok {
		return nil, false
	}
	bases = append(bases, roles...)
	metadataBases, ok := e.structureSemanticMetadataBases(element)
	if !ok {
		return nil, false
	}
	bases = append(bases, metadataBases...)
	target, ok := e.structureChainTarget(element)
	if !ok {
		return nil, false
	}
	bases = append(bases, target...)
	impliedBases, ok := e.structureImpliedBaseFQNs(element)
	if !ok {
		return nil, false
	}
	for _, fqn := range impliedBases {
		symbols := e.resolver.Index().LookupLibrary(fqn)
		if len(symbols) == 0 {
			// Without the standard library there is no implied base to inherit from.
			if !e.resolver.Index().HasLibrary() {
				continue
			}
			return nil, false
		}
		base := ElementOf(symbols[0])
		isType, known := e.isMetaclass(base, "Type")
		if !known {
			return nil, false
		}
		if isType {
			bases = append(bases, base)
		}
	}
	return uniqueStructureElements(bases, e.options.Structure), true
}

// structureChainTarget is the last feature a feature chain names, a supertype of the chain
// after its generals (KerML 8.3.3.3.4 Feature::supertypes appends featureTarget).
func (e *Evaluator) structureChainTarget(element Element) ([]Element, bool) {
	if element.IsMembership || !e.structureKnows(element) {
		return nil, true
	}
	isFeature, known := e.isMetaclass(element, "Feature")
	if !known {
		return nil, false
	}
	if !isFeature {
		return nil, true
	}
	if symbol := e.structureLibrarySymbol(element); symbol != nil && e.model != nil {
		// The semantic model, not the structure, holds a library feature's chainings.
		links := e.model.ChainingFeatures(symbol)
		if len(links) == 0 {
			return nil, true
		}
		return []Element{ElementOf(links[len(links)-1])}, true
	}
	target, handled, ok := e.structureFeatureTarget(element)
	if !handled || !ok || target.Kind != ElementValue {
		return nil, false
	}
	if target.Element.Key() == element.Key() {
		return nil, true
	}
	return []Element{target.Element}, true
}

// structureRoleGenerals is what a subject or objective redefines by its role, a general as
// any redefined feature is (KerML 8.3.3.3.8 Redefinition).
func (e *Evaluator) structureRoleGenerals(element Element) ([]Element, bool) {
	if element.IsMembership || !e.structureKnows(element) || e.structureLibrarySymbol(element) != nil {
		return nil, true
	}
	role, ok := e.structureCaseRole(element)
	if !ok {
		return nil, false
	}
	if role == "" {
		return nil, true
	}
	owner, handled, ok := e.structureOwningType(element)
	if !handled || !ok {
		return nil, false
	}
	if owner.Kind != ElementValue {
		return nil, true
	}
	return e.structureRoleRedefinitions(owner.Element, element, role)
}

// structureImpliedBaseFQNs names the library types the element implicitly specializes
// by its metaclass, by its syntax and, outside KerML, by nesting in its owning type.
func (e *Evaluator) structureImpliedBaseFQNs(element Element) ([]string, bool) {
	kind := source.KindSysML
	if documentKind, known := e.elementDocumentKind(element); known {
		kind = documentKind
	}
	var impliedBases []string
	if metaclass, known := e.options.Structure.Metaclass(element); known {
		trigger, ok := e.structureIsTriggerAccept(element, metaclass)
		if !ok {
			return nil, false
		}
		if trigger && kind != source.KindKerML {
			// A trigger's accept is no subaction either: it subsets neither acceptActions nor acceptSubactions.
			return []string{semantics.TransitionAccepterFQN}, true
		}
		impliedBases = e.model.ImpliedBaseFQNsForMetaclass(metaclass, kind)
		if metaclass == "FlowUsage" && kind != source.KindKerML {
			// A flow usage subsets flows only when it owns ends; a message owns none
			// (SysML v2 §8.4.12.2 checkFlowUsageSpecialization, checkFlowUsageFlowSpecialization).
			ends, handled, ok := e.structureOwnedEndFeatures(element)
			if !handled || !ok {
				return nil, false
			}
			if len(ends.Values) == 0 {
				impliedBases = []string{semantics.MessagesFQN}
			}
		}
	}
	if len(impliedBases) == 0 && element.Node != nil {
		impliedBases = e.model.ImpliedBaseFQNs(element.Node, kind)
	}
	if kind == source.KindKerML {
		return impliedBases, true
	}
	// A control action subsets the feature of its form in place of Actions::actions (SysML v2
	// 8.3.17 check*ActionUsageSpecialization): a while without `until` inherits untilTest.
	form, ok := e.structureImpliedControlForm(element)
	if !ok {
		return nil, false
	}
	if base := semantics.ControlBaseFQN(form); base != "" {
		impliedBases = []string{base}
	}
	nested, ok := e.structureNestedSubsettingFQN(element)
	if !ok {
		return nil, false
	}
	if nested != "" {
		impliedBases = append(impliedBases, nested)
	}
	if suboccurrences := semantics.PortionSuboccurrenceFQN(nested); suboccurrences != "" {
		impliedBases = append(impliedBases, suboccurrences)
	}
	// A portion subsets `snapshots` or `timeSlices` by its portionKind alone (SysML 8.3.9).
	if portion := semantics.PortionFQN(e.structurePortionKind(element)); portion != "" && !slices.Contains(impliedBases, portion) {
		impliedBases = append(impliedBases, portion)
	}
	return impliedBases, true
}

// structureImpliedControlForm is the element's control form, none when a stated general already
// specializes the form's feature: the specialization is then indirect and nothing is implied.
func (e *Evaluator) structureImpliedControlForm(element Element) (semantics.ControlForm, bool) {
	form := e.structureControlForm(element)
	base := semantics.ControlBaseFQN(form)
	if base == "" || e.resolver == nil {
		return form, true
	}
	symbols := e.resolver.Index().LookupQualified(base)
	if len(symbols) == 0 {
		return form, true
	}
	generals, ok := e.structureSpecializedGeneralTypes(element)
	if !ok {
		return form, false
	}
	target := e.structureFeatureKey(ElementOf(symbols[0]))
	visited := map[ElementKey]bool{e.structureFeatureKey(element): true}
	for _, general := range generals {
		conforms, ok := e.structureConformsThrough(general, target, visited, e.structureStatedControlGenerals)
		if !ok {
			return form, false
		}
		if conforms {
			return semantics.ControlNone, true
		}
	}
	return form, true
}

// structureStatedControlGenerals is the element's stated generals, the last step of its chain
// and its own form's feature, which it specializes directly or through one of them. Reading them
// in place of its general types keeps the walk from deriving another action's implied bases, so
// it ends on a cycle.
func (e *Evaluator) structureStatedControlGenerals(element Element) ([]Element, bool) {
	generals, ok := e.structureSpecializedGeneralTypes(element)
	if !ok {
		return nil, false
	}
	target, ok := e.structureChainTarget(element)
	if !ok {
		return nil, false
	}
	generals = append(slices.Clone(generals), target...)
	if symbol := e.librarySymbol(semantics.ControlBaseFQN(e.structureControlForm(element))); symbol != nil {
		generals = append(generals, ElementOf(symbol))
	}
	return generals, true
}

// structureControlForm is the control form the element's metaclass states; a conditional has an
// else when it owns a third parameter (SysML v2 8.3.17.10 deriveIfActionUsageElseAction).
func (e *Evaluator) structureControlForm(element Element) semantics.ControlForm {
	metaclass, known := e.options.Structure.Metaclass(element)
	if !known {
		return semantics.ControlNone
	}
	switch metaclass {
	case "AssignmentActionUsage":
		return semantics.ControlAssignment
	case "WhileLoopActionUsage":
		return semantics.ControlWhileLoop
	case "ForLoopActionUsage":
		return semantics.ControlForLoop
	case "IfActionUsage":
		parameters, handled, ok := e.structureOwnedFilter(element, "ParameterMembership", true)
		if handled && ok && len(parameters.Values) > 2 {
			return semantics.ControlIfThenElse
		}
		return semantics.ControlIfThen
	}
	return semantics.ControlNone
}

// structureIsTriggerAccept reports an accept a transition owns as its trigger, which subsets
// TransitionAction::accepter in place of a standalone accept's acceptActions (SysML 8.3.17.2).
func (e *Evaluator) structureIsTriggerAccept(element Element, metaclass string) (bool, bool) {
	if metaclass != "AcceptActionUsage" {
		return false, true
	}
	membership, _, ok := e.structureOwningFeatureMembership(element)
	if !ok || membership.Kind == NullValue {
		return false, ok
	}
	handle := MembershipElement(membership.Membership)
	if owning, known := e.options.Structure.Metaclass(handle); !known || owning != "TransitionFeatureMembership" {
		return false, true
	}
	kind, known := e.options.Structure.Attribute(handle, "kind")
	return known && kind.String+kind.Enum == "trigger", true
}

// structureSpecializedGeneralTypes lists the types the element's owned specializations name as general.
func (e *Evaluator) structureSpecializedGeneralTypes(element Element) ([]Element, bool) {
	return elementsOfValues(e.sharedSpecializedGeneralTypes(element))
}

func (e *Evaluator) sharedSpecializedGeneralTypes(element Element) ([]Value, bool) {
	return e.memoizedElementValues(memoSpecializedGeneralTypes, element, e.computeStructureSpecializedGeneralTypes)
}

func (e *Evaluator) computeStructureSpecializedGeneralTypes(element Element) ([]Element, bool) {
	specializations, handled, ok := e.structureOwnedFilter(element, "Specialization", false)
	if !handled || !ok {
		return nil, false
	}
	var bases []Element
	for _, specialization := range specializations.Values {
		if specialization.Kind != ElementValue {
			return nil, false
		}
		general, ok := e.relationshipEndpoints(specialization.Element, "general")
		if !ok {
			return nil, false
		}
		for _, value := range general {
			if value.Kind != ElementValue {
				return nil, false
			}
			isType, known := e.isMetaclass(value.Element, "Type")
			if !known {
				return nil, false
			}
			if isType {
				bases = append(bases, value.Element)
			}
		}
	}
	return bases, true
}

// structurePortionKind is the portionKind the graph states of an occurrence usage, none where it states none.
func (e *Evaluator) structurePortionKind(element Element) ast.PortionKind {
	// portionKind is a property of OccurrenceUsage alone.
	if occurrence, known := e.isMetaclass(element, "OccurrenceUsage"); !known || !occurrence {
		return ast.PortionNone
	}
	if value, known := e.options.Structure.Attribute(element, "portionKind"); known {
		switch value.String + value.Enum {
		case "snapshot":
			return ast.PortionSnapshot
		case "timeslice":
			return ast.PortionTimeslice
		}
	}
	return ast.PortionNone
}

// structureNestedSubsettingFQN is the library feature a graph usage implicitly subsets by
// nesting in its owning type (SysML v2 §8.3.6.4, by the metaclasses and attributes the graph states).
func (e *Evaluator) structureNestedSubsettingFQN(element Element) (string, bool) {
	if e.model == nil {
		return "", true
	}
	metaclass, known := e.options.Structure.Metaclass(element)
	if !known {
		return "", true
	}
	owningType, _, ok := e.structureOwningType(element)
	if !ok {
		return "", false
	}
	if owningType.Kind != ElementValue {
		return "", true
	}
	ownerMetaclass, known := e.options.Structure.Metaclass(owningType.Element)
	if !known {
		return "", true
	}
	membership, _, ok := e.structureOwningFeatureMembership(element)
	if !ok || membership.Kind == NullValue {
		return "", ok
	}
	handle := Element{Membership: membership.Membership, IsMembership: true}
	membershipMetaclass, known := e.options.Structure.Metaclass(handle)
	if !known {
		return "", true
	}
	var membershipKind string
	if value, known := e.options.Structure.Attribute(handle, "kind"); known {
		membershipKind = value.String + value.Enum
	}
	composite, known := e.options.Structure.Attribute(element, "isComposite")
	if !known || composite.Kind != BooleanValue {
		return "", true
	}
	portion := e.structurePortionKind(element)
	form, ok := e.structureImpliedControlForm(element)
	if !ok {
		return "", false
	}
	nested := semantics.NestedMetaclasses{
		Metaclass: metaclass, OwnerMetaclass: ownerMetaclass,
		MembershipMetaclass: membershipMetaclass, MembershipKind: membershipKind,
		Composite: composite.Boolean, Portion: portion,
		Control: form,
	}
	if value, known := e.options.Structure.Attribute(owningType.Element, "isParallel"); known && value.Kind == BooleanValue {
		nested.OwnerParallel = value.Boolean
	}
	if ownerMembership, _, ok := e.structureOwningFeatureMembership(owningType.Element); ok && ownerMembership.Kind != NullValue {
		handle := Element{Membership: ownerMembership.Membership, IsMembership: true}
		nested.OwnerMembershipMetaclass, _ = e.options.Structure.Metaclass(handle)
	}
	return e.model.ImpliedSubsettingFQNForMetaclass(nested, owningType.Element.Symbol), true
}

func (e *Evaluator) elementDocumentKind(element Element) (source.Kind, bool) {
	symbol := element.Symbol
	if symbol == nil {
		symbol = element.Container
	}
	if symbol == nil {
		symbol = element.Membership.Owner
	}
	if symbol == nil || e.resolver == nil {
		return 0, false
	}
	kind := e.resolver.Index().DocumentKind(symbol.DocName)
	return kind, kind != 0
}

func (e *Evaluator) structureTypeMembers(element Element, property string, visited map[ElementKey]bool) ([]Value, bool) {
	return e.walkMemoized(structureValueListKey{element.Key(), "type:" + property}, visited, func() ([]Value, bool) {
		return e.computeStructureTypeMembers(element, property, visited)
	})
}

func (e *Evaluator) computeStructureTypeMembers(element Element, property string, visited map[ElementKey]bool) ([]Value, bool) {
	if base, ok := e.structureLibraryBase(element); ok {
		return e.structureLibraryTypeMembers(base, property)
	}
	owned, handled, ok := e.structureOwnedFilter(element, "Membership", true)
	if !handled || !ok {
		return nil, false
	}
	var public, protected []Value
	for _, membershipValue := range owned.Values {
		if membershipValue.Kind != MembershipValue {
			return nil, false
		}
		membership := Element{Membership: membershipValue.Membership, IsMembership: true}
		visibility, known := e.structureMembershipVisibility(membership)
		if !known {
			return nil, false
		}
		if !visibility.public && !visibility.protected {
			continue
		}
		if visibility.public {
			public = append(public, membershipValue)
		} else {
			protected = append(protected, membershipValue)
		}
	}
	imported, ok := e.structureNonPrivateImported(element)
	if !ok {
		return nil, false
	}
	for _, list := range imported {
		public = append(public, list.public...)
		protected = append(protected, list.protected...)
	}
	inherited := make([]Value, 0)
	bases, ok := e.structureOwnedSupertypes(element)
	if !ok {
		return nil, false
	}
	for _, base := range bases {
		members, ok := e.structureNonPrivateMemberships(base, visited)
		if !ok {
			return nil, false
		}
		inherited = append(inherited, members...)
	}
	inherited, ok = e.structureRemoveRedefinedMemberships(element, inherited)
	if !ok {
		return nil, false
	}
	memberships := uniqueOwnedStructureValues(
		append(append(public, protected...), inherited...), e.options.Structure,
	)
	return e.structureMembershipsProperty(memberships, property)
}

// structureLibraryBase is the one decision both member walks make: a type the structure only
// references and a feature it leaves to the semantic model read their members through the recovered symbol.
func (e *Evaluator) structureLibraryBase(element Element) (Element, bool) {
	if element.Symbol != nil && !e.structureKnows(element) {
		return element, true
	}
	if element.IsMembership || e.model == nil {
		return Element{}, false
	}
	symbol := e.structureElementSymbol(element)
	if symbol == nil || (e.structureKnows(element) && !e.structureDefersToModel(element)) {
		return Element{}, false
	}
	return ElementOf(symbol), true
}

// structureLibrarySymbol is the symbol of an element the structure has no rows for, or only
// a library reference row: the semantic model describes it, the structure does not.
func (e *Evaluator) structureLibrarySymbol(element Element) *symbols.Symbol {
	symbol := e.structureElementSymbol(element)
	if symbol == nil || !e.structureKnows(element) {
		return symbol
	}
	if base, ok := e.structureLibraryBase(element); ok && base.Symbol == symbol {
		return symbol
	}
	return nil
}

// structureLibraryTypeMembers reads a library base's non-private memberships, anonymous ones
// included, from the semantic inheritance table (KerML 8.3.3.1.10 nonPrivateMemberships).
func (e *Evaluator) structureLibraryTypeMembers(base Element, property string) ([]Value, bool) {
	return e.memoizedValueList(structureValueListKey{base.Key(), "library:" + property}, func() ([]Value, bool) {
		return e.computeStructureLibraryTypeMembers(base, property)
	})
}

func (e *Evaluator) computeStructureLibraryTypeMembers(base Element, property string) ([]Value, bool) {
	if e.model == nil || !e.completeMembers(base.Symbol) {
		return nil, false
	}
	members, ok := e.structureLibraryMembers(base.Symbol)
	if !ok {
		return nil, false
	}
	var public, protected, inherited []Value
	for _, member := range members {
		if member == nil || (e.resolver != nil && !e.resolver.InheritedMemberVisible(nil, member)) {
			continue
		}
		membership := ElementOf(member).Membership
		if !hasMembership(membership) {
			continue
		}
		var value Value
		switch property {
		case "membership":
			value = membershipValue(membership)
		case "featureMembership":
			if !membership.Feature {
				continue
			}
			value = membershipValue(membership)
		case "feature":
			if !membership.Feature {
				continue
			}
			value = elementValue(ElementOf(member))
		default:
			value = elementValue(ElementOf(member))
		}
		switch {
		case member.Owner() != base.Symbol:
			inherited = append(inherited, value)
		case member.Visibility == ast.VisibilityProtected:
			protected = append(protected, value)
		default:
			public = append(public, value)
		}
	}
	return append(append(public, protected...), inherited...), true
}

// structureLibraryMembers is a library type's members with those it inherits by position: a
// composite nested library usage, and any it specializes, subsets a feature of its owning type (SysML
// 8.3.6.4), whose members replace the ones they redefine, as `subactions::this` does `this`.
func (e *Evaluator) structureLibraryMembers(base *symbols.Symbol) ([]*symbols.Symbol, bool) {
	members, ok := e.model.ReflectiveElements(base, "member")
	if !ok {
		return nil, false
	}
	seen := map[*symbols.Symbol]bool{base: true}
	pending := []*symbols.Symbol{base}
	var positional []*symbols.Symbol
	for len(pending) > 0 {
		current := pending[0]
		pending = pending[1:]
		for _, super := range e.model.AllSupertypes(current) {
			if !seen[super] {
				seen[super] = true
				pending = append(pending, super)
			}
		}
		// A referential usage, as a state's `do` action is, is no part of its owner and takes no place.
		if !e.model.UsageIsComposite(current) {
			continue
		}
		for _, subsetted := range e.model.ImplicitSubsettings(current) {
			if !seen[subsetted] {
				seen[subsetted] = true
				pending = append(pending, subsetted)
				positional = append(positional, subsetted)
			}
		}
	}
	if len(positional) == 0 {
		return members, true
	}
	members = slices.Clone(members)
	for _, subsetted := range positional {
		if !e.completeMembers(subsetted) {
			return nil, false
		}
		inherited, ok := e.model.ReflectiveElements(subsetted, "member")
		if !ok {
			return nil, false
		}
		for _, member := range inherited {
			if !slices.Contains(members, member) {
				members = append(members, member)
			}
		}
	}
	redefined := map[*symbols.Symbol]bool{}
	for _, member := range members {
		for _, target := range e.model.AllRedefinedFeatures(member) {
			redefined[target] = true
		}
	}
	return slices.DeleteFunc(members, func(member *symbols.Symbol) bool { return redefined[member] }), true
}

// structureMembershipMemberElements is structureMembershipMembers for a membership the
// graph may not state: a semantic membership answers the element its member symbol names.
func (e *Evaluator) structureMembershipMemberElements(membership Element) ([]Element, bool) {
	if member := membership.Membership.Member; member != nil && !e.structureKnows(membership) {
		if member.Kind == symbols.SymbolAlias {
			// An alias is a Membership of the element it names (KerML 8.2.3.4.1).
			if e.resolver == nil {
				return nil, false
			}
			target, ok := e.resolver.ResolveAliasTarget(member)
			if !ok || target == nil {
				return nil, false
			}
			member = target
		}
		return []Element{ElementOf(member)}, true
	}
	return e.structureMembershipMembers(membership)
}

// structureKnows reports whether the structure represents element itself; a
// semantic symbol it only references, or never states, it does not.
func (e *Evaluator) structureKnows(element Element) bool {
	_, known := e.options.Structure.Metaclass(element)
	return known
}

// structureDefersToModel reports an element whose relationships the semantic model serves
// rather than the structure: one the structure does not represent, or a library element it only names.
func (e *Evaluator) structureDefersToModel(element Element) bool {
	if !e.structureKnows(element) {
		return true
	}
	_, served := e.options.Structure.OwnedRelationships(element)
	return !served
}

// structureFeatureKey identifies a feature the same way whether the graph states it,
// references it in a library or the semantic model supplies it, so redefinitions match.
func (e *Evaluator) structureFeatureKey(feature Element) ElementKey {
	if !feature.IsMembership {
		if symbol := e.structureElementSymbol(feature); symbol != nil {
			return ElementOf(symbol).Key()
		}
	}
	return feature.Key()
}

// membershipProjectionKey names a property of a memoized membership list: the list by its
// storage, which the memo keeps and nothing edits.
type membershipProjectionKey struct {
	first    *Value
	length   int
	property string
}

const namespaceMemberProjection = "namespaceMember"

// structureSharedMembershipsProperty is structureMembershipsProperty of a memoized list,
// projected once for every type the list is shared by.
func (e *Evaluator) structureSharedMembershipsProperty(memberships []Value, property string) ([]Value, bool) {
	if len(memberships) == 0 || property == "membership" {
		return e.structureMembershipsProperty(memberships, property)
	}
	key := membershipProjectionKey{first: &memberships[0], length: len(memberships), property: property}
	e.mu.RLock()
	values, found := e.structureMembershipProjections[key]
	e.mu.RUnlock()
	if found {
		return values, true
	}
	values, ok := e.structureMembershipsProperty(memberships, property)
	if !ok {
		return nil, false
	}
	values = sharedValueList(values)
	e.mu.Lock()
	defer e.mu.Unlock()
	if shared, found := e.structureMembershipProjections[key]; found {
		return shared, true
	}
	if e.structureMembershipProjections == nil {
		e.structureMembershipProjections = make(map[membershipProjectionKey][]Value)
	}
	e.structureMembershipProjections[key] = values
	return values, true
}

// structureMembershipsProperty projects memberships onto a Type property:
// the memberships, the feature memberships, the features or every member.
func (e *Evaluator) structureMembershipsProperty(memberships []Value, property string) ([]Value, bool) {
	if property == "membership" {
		return memberships, true
	}
	values := make([]Value, 0, len(memberships))
	for _, membershipValue := range memberships {
		if membershipValue.Kind != MembershipValue {
			return nil, false
		}
		membership := Element{Membership: membershipValue.Membership, IsMembership: true}
		if property != namespaceMemberProjection {
			isFeature, known := membershipValue.Membership.Feature, true
			if e.structureKnows(membership) {
				isFeature, known = e.isMetaclass(membership, "FeatureMembership")
			}
			if !known {
				return nil, false
			}
			if !isFeature {
				continue
			}
		}
		if property == "featureMembership" {
			values = append(values, membershipValue)
			continue
		}
		members, ok := e.structureMembershipMemberElements(membership)
		if !ok {
			return nil, false
		}
		values, ok = e.appendMembershipMembers(values, members, property)
		if !ok {
			return nil, false
		}
	}
	return uniqueOwnedStructureValues(values, e.options.Structure), true
}

// appendMembershipMembers adds the members a membership projection keeps: every one, or the features alone.
func (e *Evaluator) appendMembershipMembers(values []Value, members []Element, property string) ([]Value, bool) {
	for _, member := range members {
		if property == "feature" {
			isFeature, known := e.isMetaclass(member, "Feature")
			if !known {
				return nil, false
			}
			if !isFeature {
				continue
			}
		}
		values = append(values, elementValue(member))
	}
	return values, true
}

func (e *Evaluator) structureNonPrivateMemberships(
	element Element,
	visited map[ElementKey]bool,
) ([]Value, bool) {
	return e.walkMemoized(structureValueListKey{element.Key(), "nonPrivate"}, visited, func() ([]Value, bool) {
		return e.computeStructureNonPrivateMemberships(element, visited)
	})
}

func (e *Evaluator) computeStructureNonPrivateMemberships(
	element Element,
	visited map[ElementKey]bool,
) ([]Value, bool) {
	if base, ok := e.structureLibraryBase(element); ok {
		return e.structureLibraryTypeMembers(base, "membership")
	}
	owned, handled, ok := e.structureOwnedFilter(element, "Membership", true)
	if !handled || !ok {
		return nil, false
	}
	var public, protected []Value
	for _, membershipValue := range owned.Values {
		if membershipValue.Kind != MembershipValue {
			return nil, false
		}
		membership := Element{Membership: membershipValue.Membership, IsMembership: true}
		visibility, known := e.structureMembershipVisibility(membership)
		if !known {
			return nil, false
		}
		if visibility.public {
			public = append(public, membershipValue)
		} else if visibility.protected {
			protected = append(protected, membershipValue)
		}
	}
	imported, ok := e.structureNonPrivateImported(element)
	if !ok {
		return nil, false
	}
	for _, list := range imported {
		public = append(public, list.public...)
		protected = append(protected, list.protected...)
	}
	inherited := make([]Value, 0)
	bases, ok := e.structureOwnedSupertypes(element)
	if !ok {
		return nil, false
	}
	for _, base := range bases {
		members, ok := e.structureNonPrivateMemberships(base, visited)
		if !ok {
			return nil, false
		}
		inherited = append(inherited, members...)
	}
	inherited, ok = e.structureRemoveRedefinedMemberships(element, inherited)
	if !ok {
		return nil, false
	}
	return uniqueStructureValueSequence(
		append(append(public, protected...), inherited...), e.options.Structure,
	).Values, true
}

func (e *Evaluator) structureMembershipVisibility(
	membership Element,
) (struct {
	public    bool
	protected bool
}, bool) {
	value, ok := e.options.Structure.Attribute(membership, "visibility")
	if !ok {
		return struct {
			public    bool
			protected bool
		}{}, false
	}
	switch value.Kind {
	case EnumValue:
		return struct {
			public    bool
			protected bool
		}{public: value.Enum == "public", protected: value.Enum == "protected"}, true
	case StringValue:
		return struct {
			public    bool
			protected bool
		}{public: value.String == "public", protected: value.String == "protected"}, true
	default:
		return struct {
			public    bool
			protected bool
		}{}, false
	}
}

// inheritedSupertypesKey is a list of supertypes, each by its ordinal, zero past the last.
type inheritedSupertypesKey struct {
	supertypes [8]int
}

// redefinitionCandidate is the feature a membership brings and the features that one redefines.
type redefinitionCandidate struct {
	own       ElementKey
	isFeature bool
	redefined []ElementKey
}

// redefinitionCandidates is a list of memberships with what each redefines, read-only once
// built and naming no owner: all any owner needs to remove the redefined features from it.
type redefinitionCandidates struct {
	memberships       []Value
	entries           []redefinitionCandidate
	redefinedByOthers map[ElementKey]bool
	// unredefined is memberships without the features another of them redefines.
	unredefined []Value
}

func (e *Evaluator) structureRemoveRedefinedMemberships(
	owner Element,
	memberships []Value,
) ([]Value, bool) {
	candidates, ok := e.structureRedefinitionCandidates(memberships)
	if !ok {
		return nil, false
	}
	return e.structureRemoveOwnedRedefinitions(owner, candidates)
}

func (e *Evaluator) structureRedefinitionCandidates(memberships []Value) (*redefinitionCandidates, bool) {
	candidates := &redefinitionCandidates{
		memberships: sharedValueList(memberships),
		entries:     make([]redefinitionCandidate, 0, len(memberships)),
	}
	for _, membershipValue := range memberships {
		if membershipValue.Kind != MembershipValue {
			return nil, false
		}
		membership := Element{Membership: membershipValue.Membership, IsMembership: true}
		members, ok := e.structureMembershipMemberElements(membership)
		if !ok {
			return nil, false
		}
		entry, ok := e.structureRedefinitionCandidate(candidates, members)
		if !ok {
			return nil, false
		}
		candidates.entries = append(candidates.entries, entry)
	}
	candidates.unredefined = sharedValueList(candidates.without(nil))
	return candidates, true
}

// structureRedefinitionCandidate is the candidate a membership bringing members is, noting on
// candidates what its feature redefines; not ok when a feature is not the only member or is unknown.
func (e *Evaluator) structureRedefinitionCandidate(candidates *redefinitionCandidates, members []Element) (entry redefinitionCandidate, ok bool) {
	for _, member := range members {
		isFeature, known := e.isMetaclass(member, "Feature")
		if !known {
			return entry, false
		}
		if !isFeature {
			continue
		}
		if len(members) != 1 {
			return entry, false
		}
		entry.own = e.structureFeatureKey(member)
		entry.isFeature = true
		redefined, ok := e.structureAllRedefinedFeatures(member)
		if !ok {
			return entry, false
		}
		for _, feature := range redefined {
			key := e.structureFeatureKey(feature)
			if key == entry.own {
				continue
			}
			entry.redefined = append(entry.redefined, key)
			if candidates.redefinedByOthers == nil {
				candidates.redefinedByOthers = make(map[ElementKey]bool)
			}
			candidates.redefinedByOthers[key] = true
		}
	}
	return entry, true
}

// without is the memberships less the features one of them or ownedRedefined redefines; a
// list losing none is the memberships' own.
func (c *redefinitionCandidates) without(ownedRedefined map[ElementKey]bool) []Value {
	if len(c.redefinedByOthers) == 0 && len(ownedRedefined) == 0 {
		return c.memberships
	}
	// result stays nil until a membership is removed: a list losing none is the one the
	// supertypes share, and is not copied.
	var result []Value
	for index, entry := range c.entries {
		if entry.isFeature {
			removed := c.redefinedByOthers[entry.own] || ownedRedefined[entry.own]
			for i := 0; !removed && i < len(entry.redefined); i++ {
				removed = ownedRedefined[entry.redefined[i]]
			}
			if removed {
				if result == nil {
					result = make([]Value, index, len(c.memberships)-1)
					copy(result, c.memberships[:index])
				}
				continue
			}
		}
		if result != nil {
			result = append(result, c.memberships[index])
		}
	}
	if result == nil {
		return c.memberships
	}
	return result
}

// structureRemoveOwnedRedefinitions is the candidates' memberships without the features one
// of them or one of owner's own features redefines; a list losing none is the candidates' own.
func (e *Evaluator) structureRemoveOwnedRedefinitions(owner Element, candidates *redefinitionCandidates) ([]Value, bool) {
	generalEnds, _, _, ok := e.structureGeneralEndFeatures(owner, map[ElementKey]bool{owner.Key(): true})
	if !ok {
		return nil, false
	}
	ownedRedefined, ok := e.structureOwnedRedefinedFeatureKeys(owner, generalEnds)
	if !ok {
		return nil, false
	}
	if len(ownedRedefined) == 0 {
		return candidates.unredefined, true
	}
	return candidates.without(ownedRedefined), true
}

// structureAllRedefinedFeatures memoizes a feature's redefinition closure; callers only read it.
func (e *Evaluator) structureAllRedefinedFeatures(feature Element) ([]Element, bool) {
	key := feature.Key()
	e.mu.Lock()
	entry, done := e.structureRedefined[key]
	e.mu.Unlock()
	if done {
		return entry.elements, entry.ok
	}
	elements, ok := e.computeStructureAllRedefinedFeatures(feature)
	e.mu.Lock()
	e.structureRedefined[key] = structureElementsCacheEntry{elements: elements, ok: ok}
	e.mu.Unlock()
	return elements, ok
}

// structureElementsCacheEntry memoizes an element list its readers never edit.
type structureElementsCacheEntry struct {
	elements []Element
	ok       bool
}

func (e *Evaluator) computeStructureAllRedefinedFeatures(feature Element) ([]Element, bool) {
	if symbol := e.structureLibrarySymbol(feature); symbol != nil && e.model != nil {
		result := []Element{feature}
		for _, redefined := range e.model.AllRedefinedFeatures(symbol) {
			result = append(result, ElementOf(redefined))
		}
		return result, true
	}
	seen := map[ElementKey]bool{feature.Key(): true}
	queue := []Element{feature}
	result := []Element{feature}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if symbol := e.structureElementSymbol(current); symbol != nil && e.model != nil && e.structureDefersToModel(current) {
			for _, redefined := range e.model.AllRedefinedFeatures(symbol) {
				if target := ElementOf(redefined); !seen[target.Key()] {
					seen[target.Key()] = true
					result = append(result, target)
				}
			}
			continue
		}
		targets, ok := e.structureRedefinitionTargets(current)
		if !ok {
			return nil, false
		}
		if len(targets) == 0 {
			// A parameter with no clause redefines by position (KerML 8.4.4.6).
			if targets, ok = e.structureImplicitParameterRedefinitions(current, true); !ok {
				return nil, false
			}
		}
		for _, target := range targets {
			if seen[target.Key()] {
				continue
			}
			seen[target.Key()] = true
			result = append(result, target)
			queue = append(queue, target)
		}
	}
	return result, true
}

func uniqueStructureElements(elements []Element, structure Structure) []Element {
	values := uniqueStructureValueSequence(structureSequence(elements).Values, structure).Values
	unique := make([]Element, 0, len(values))
	for _, value := range values {
		if value.Kind == ElementValue {
			unique = append(unique, value.Element)
		}
	}
	return unique
}

func (e *Evaluator) structureVariantProperty(element Element, class, property string) (Value, bool, bool) {
	owned, handled, ok := e.structureOwnedFilter(element, "VariantMembership", true)
	if !handled || !ok {
		e.recordUnsupportedReason(
			element, class, property,
			Reason{
				Category: ReasonUnrepresentedEndpoint,
				Detail:   class + "::" + property + " owned Membership elements are unavailable",
			},
		)
		return Value{}, true, false
	}
	var variants []Value
	for _, value := range owned.Values {
		if value.Kind != MembershipValue {
			e.recordUnsupportedReason(
				element, class, property,
				Reason{
					Category: ReasonUnrepresentedElement,
					Detail:   class + "::" + property + " effective member is not a Membership",
				},
			)
			return Value{}, true, false
		}
		membership := Element{Membership: value.Membership, IsMembership: true}
		isVariant, known := e.isMetaclass(membership, "VariantMembership")
		if !known {
			e.recordUnsupportedReason(
				element, class, property,
				Reason{
					Category: ReasonUnrepresentedElement,
					Detail:   class + "::" + property + " effective membership has no represented metaclass",
				},
			)
			return Value{}, true, false
		}
		if !isVariant {
			continue
		}
		if property == "variantMembership" {
			variants = append(variants, value)
			continue
		}
		members, ok := e.structureMembershipMembers(membership)
		if !ok {
			e.recordUnsupportedReason(
				element, class, property,
				Reason{
					Category: ReasonUnrepresentedEndpoint,
					Detail:   class + "::" + property + " VariantMembership memberElement is unavailable",
				},
			)
			return Value{}, true, false
		}
		filtered, ok := e.structureFilterValues(structureSequence(members).Values, "Usage")
		if !ok {
			e.recordUnsupportedReason(
				element, class, property,
				Reason{
					Category: ReasonUnrepresentedEndpoint,
					Detail:   class + "::" + property + " VariantMembership memberElement is not a represented Usage",
				},
			)
			return Value{}, true, false
		}
		variants = append(variants, filtered...)
	}
	return sequence(variants...), true, true
}

func (e *Evaluator) structureOwnedEndFeatures(element Element) (Value, bool, bool) {
	features, handled, ok := e.structureOwnedFeatures(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	var ends []Value
	for _, feature := range features.Values {
		if feature.Kind != ElementValue {
			return Value{}, true, false
		}
		isEnd, ok := e.Property(feature.Element, "Feature", "isEnd")
		if !ok || isEnd.Kind != BooleanValue {
			return Value{}, true, false
		}
		if isEnd.Boolean {
			ends = append(ends, feature)
		}
	}
	return sequence(ends...), true, true
}

func (e *Evaluator) structureEffectiveEndFeatures(
	element Element,
	class, property string,
) (Value, bool, bool) {
	unsupported := func(reason Reason) (Value, bool, bool) {
		e.recordUnsupportedReason(element, class, property, reason)
		return Value{}, true, false
	}
	owned, handled, ok := e.structureOwnedEndFeatures(element)
	if !handled || !ok {
		return unsupported(
			Reason{Category: ReasonUnrepresentedEndpoint, Detail: "Type::endFeature owned end-feature memberships are unresolved"},
		)
	}
	if e.hasUnresolvedRelatedElement(element, "connectorEnd") {
		return unsupported(
			Reason{Category: ReasonUnrepresentedEndpoint, Detail: "Type::endFeature declared ends are not represented"},
		)
	}
	if element.Node != nil {
		isSuccession, known := e.isMetaclass(element, "SuccessionAsUsage")
		if !known {
			return unsupported(Reason{Category: ReasonMissingStructure, Detail: "Type::endFeature succession metaclass is unavailable"})
		}
		if isSuccession {
			if len(owned.Values) != 2 {
				return unsupported(
					Reason{Category: ReasonIncompleteStructure, Detail: "Type::endFeature succession requires two positional owned ends"},
				)
			}
			return sequence(owned.Values...), true, true
		}
		if _, found, known := e.structureActionSuccessionFeatures(element); !known {
			return unsupported(
				Reason{Category: ReasonUnrepresentedEndpoint, Detail: "Type::endFeature positional transition ends are unresolved"},
			)
		} else if found {
			if len(owned.Values) != 2 {
				return unsupported(
					Reason{Category: ReasonIncompleteStructure, Detail: "Type::endFeature transition requires two positional owned ends"},
				)
			}
			return sequence(owned.Values...), true, true
		}
	}
	if element.Symbol != nil && e.model != nil {
		features := e.model.EndFeatures(element.Symbol)
		if len(features) == 0 {
			return sequence(owned.Values...), true, true
		}
		values := make([]Value, 0, len(features))
		for index, feature := range features {
			if index < len(owned.Values) {
				values = append(values, owned.Values[index])
				continue
			}
			if feature != nil {
				values = append(values, elementValue(ElementOf(feature)))
				continue
			}
			return unsupported(Reason{Category: ReasonUnresolvedReference, Detail: "Type::endFeature contains an unresolved end"})
		}
		return sequence(values...), true, true
	}
	values, _, ok := e.structureTypeEndFeatures(element, map[ElementKey]bool{element.Key(): true})
	if !ok {
		return unsupported(Reason{Category: ReasonUnresolvedReference, Detail: "Type::endFeature has unresolved specialization references"})
	}
	return sequence(values...), true, true
}

// structureOwnedRedefinedFeatureKeys is what owner's own features redefine, which it does not inherit: by
// clause, by parameter position (KerML 8.4.4.6) or, for an end, by end position (KerML 8.3.3.3.4).
func (e *Evaluator) structureOwnedRedefinedFeatureKeys(owner Element, generalEnds [][]Value) (map[ElementKey]bool, bool) {
	ownedFeatures, handled, ok := e.structureOwnedFeatures(owner)
	if !handled || !ok {
		return nil, false
	}
	redefined := make(map[ElementKey]bool)
	for _, value := range ownedFeatures.Values {
		if value.Kind != ElementValue {
			return nil, false
		}
		targets, ok := e.structureRedefinitionTargets(value.Element)
		if !ok {
			return nil, false
		}
		masked, ok := e.structureMaskedParameterRedefinitions(value.Element)
		if !ok {
			return nil, false
		}
		for _, target := range append(targets, masked...) {
			redefined[e.structureFeatureKey(target)] = true
		}
	}
	ownedEnds, handled, ok := e.structureOwnedEndFeatures(owner)
	if !handled || !ok {
		return nil, false
	}
	for _, ends := range generalEnds {
		for index, end := range ends {
			if index >= len(ownedEnds.Values) {
				break
			}
			if end.Kind != ElementValue {
				return nil, false
			}
			closure, ok := e.structureAllRedefinedFeatures(end.Element)
			if !ok {
				return nil, false
			}
			for _, target := range closure {
				redefined[e.structureFeatureKey(target)] = true
			}
		}
	}
	return redefined, true
}

// structureTypeEndFeatures is Type::endFeature (KerML 8.3.3.1.10): the type's own ends, then the ends of
// its general types no feature of the type redefines; it also returns what the type's features redefine.
func (e *Evaluator) structureTypeEndFeatures(element Element, visited map[ElementKey]bool) ([]Value, map[ElementKey]bool, bool) {
	owned, handled, ok := e.structureOwnedEndFeatures(element)
	if !handled || !ok {
		return nil, nil, false
	}
	generalEnds, inheritableEnds, redefinedByOthers, ok := e.structureGeneralEndFeatures(element, visited)
	if !ok {
		return nil, nil, false
	}
	values := append([]Value(nil), owned.Values...)
	ownedRedefined, ok := e.structureOwnedRedefinedFeatureKeys(element, generalEnds)
	if !ok {
		return nil, nil, false
	}
	candidates, ok := e.structureInheritableEndCandidates(inheritableEnds, redefinedByOthers)
	if !ok {
		return nil, nil, false
	}
	for _, entry := range candidates {
		removed := redefinedByOthers[entry.own] || ownedRedefined[entry.own]
		for i := 0; !removed && i < len(entry.redefined); i++ {
			removed = ownedRedefined[entry.redefined[i]]
		}
		if !removed {
			values = append(values, entry.value)
		}
	}
	for key := range ownedRedefined {
		redefinedByOthers[key] = true
	}
	return values, redefinedByOthers, true
}

// endFeatureCandidate is an inherited end feature with its key and the keys of the features it redefines.
type endFeatureCandidate struct {
	value     Value
	own       ElementKey
	redefined []ElementKey
}

// structureInheritableEndCandidates is the distinct end features among inheritableEnds, in order; it
// records in redefinedByOthers every feature one of them redefines.
func (e *Evaluator) structureInheritableEndCandidates(
	inheritableEnds [][]Value, redefinedByOthers map[ElementKey]bool,
) ([]endFeatureCandidate, bool) {
	var candidates []endFeatureCandidate
	seen := make(map[ElementKey]bool)
	for _, ends := range inheritableEnds {
		for _, end := range ends {
			if end.Kind != ElementValue {
				return nil, false
			}
			entry := endFeatureCandidate{value: end, own: e.structureFeatureKey(end.Element)}
			if seen[entry.own] {
				continue
			}
			seen[entry.own] = true
			closure, ok := e.structureAllRedefinedFeatures(end.Element)
			if !ok {
				return nil, false
			}
			for _, feature := range closure {
				if key := e.structureFeatureKey(feature); key != entry.own {
					entry.redefined = append(entry.redefined, key)
					redefinedByOthers[key] = true
				}
			}
			candidates = append(candidates, entry)
		}
	}
	return candidates, true
}

// structureGeneralEndFeatures lists each supertype's Type::endFeature, the non-private ones of them
// that element inherits, and what the supertypes' features redefine (KerML 8.3.3.1.10 supertypes).
func (e *Evaluator) structureGeneralEndFeatures(
	element Element,
	visited map[ElementKey]bool,
) (all, inheritable [][]Value, redefined map[ElementKey]bool, ok bool) {
	generals, ok := e.structureOwnedSupertypes(element)
	if !ok {
		return nil, nil, nil, false
	}
	redefined = make(map[ElementKey]bool)
	for _, general := range generals {
		if base, library := e.structureLibraryBase(general); library {
			if e.model == nil || !e.completeMembers(base.Symbol) {
				return nil, nil, nil, false
			}
			ends := e.model.EndFeatures(base.Symbol)
			all = append(all, symbolSequence(ends).Values)
			inheritable = append(inheritable, symbolSequence(e.inheritedVisible(ends)).Values)
			continue
		}
		if visited[general.Key()] {
			continue
		}
		visited[general.Key()] = true
		ends, generalRedefined, ok := e.structureTypeEndFeatures(general, visited)
		delete(visited, general.Key())
		if !ok {
			return nil, nil, nil, false
		}
		visible, ok := e.structureNonPrivateEnds(general, ends)
		if !ok {
			return nil, nil, nil, false
		}
		all = append(all, ends)
		inheritable = append(inheritable, visible)
		for key := range generalRedefined {
			redefined[key] = true
		}
	}
	return all, inheritable, redefined, true
}

// inheritedVisible is the library end features among ends that a specializing type inherits.
func (e *Evaluator) inheritedVisible(ends []*symbols.Symbol) []*symbols.Symbol {
	visible := make([]*symbols.Symbol, 0, len(ends))
	for _, end := range ends {
		if end != nil && (e.resolver == nil || e.resolver.InheritedMemberVisible(nil, end)) {
			visible = append(visible, end)
		}
	}
	return visible
}

// structureNonPrivateEnds is the end features among ends that general does not own privately.
func (e *Evaluator) structureNonPrivateEnds(general Element, ends []Value) ([]Value, bool) {
	private, ok := e.structurePrivateOwnedFeatureKeys(general)
	if !ok {
		return nil, false
	}
	visible := make([]Value, 0, len(ends))
	for _, end := range ends {
		if end.Kind != ElementValue {
			return nil, false
		}
		if !private[e.structureFeatureKey(end.Element)] {
			visible = append(visible, end)
		}
	}
	return visible, true
}

// structurePrivateOwnedFeatureKeys is the features element owns through a private FeatureMembership,
// which no subtype inherits whatever aliases them (KerML 8.3.3.1.10 nonPrivateMemberships, feature).
func (e *Evaluator) structurePrivateOwnedFeatureKeys(element Element) (map[ElementKey]bool, bool) {
	owned, handled, ok := e.structureOwnedFilter(element, "FeatureMembership", true)
	if !handled || !ok {
		return nil, false
	}
	private := make(map[ElementKey]bool)
	for _, value := range owned.Values {
		if value.Kind != MembershipValue {
			return nil, false
		}
		membership := Element{Membership: value.Membership, IsMembership: true}
		visibility, known := e.structureMembershipVisibility(membership)
		if !known {
			return nil, false
		}
		if visibility.public || visibility.protected {
			continue
		}
		members, ok := e.structureMembershipMemberElements(membership)
		if !ok {
			return nil, false
		}
		for _, member := range members {
			private[e.structureFeatureKey(member)] = true
		}
	}
	return private, true
}

func (e *Evaluator) structureFeatureTypes(element Element) (Value, bool, bool) {
	return e.structureFeatureTypesAfter(element, make(map[ElementKey]bool))
}

// structureFeatureTypesAfter is structureFeatureTypes reached through the chains in
// followed, so that chains ending at each other are declined rather than followed forever.
func (e *Evaluator) structureFeatureTypesAfter(element Element, followed map[ElementKey]bool) (Value, bool, bool) {
	unsupported := func(reason Reason) (Value, bool, bool) {
		e.recordUnsupportedReason(element, "Feature", "type", reason)
		return Value{}, true, false
	}
	if value, ok := e.symbolFeatureTypes(element); ok {
		return value, true, true
	}
	walk := &featureTypeWalk{visiting: make(map[ElementKey]bool)}
	value, handled, ok := e.structureFeatureTypesFrom(element, walk)
	if !handled || !ok {
		return unsupported(
			Reason{Category: ReasonUnrepresentedEndpoint, Detail: "Feature::type a FeatureTyping, Subsetting, or FeatureChaining target is unavailable in Structure"},
		)
	}
	if len(value.Values) != 0 {
		return value, handled, ok
	}
	if walk.cyclic {
		// A specialization cycle that states no type decides none, as FeatureTypeInputsComplete declines it.
		return unsupported(Reason{Category: ReasonUnrepresentedEndpoint, Detail: "Feature::type is read through a specialization cycle"})
	}
	chaining, handled, ok := e.structureFeatureChaining(element)
	if !handled || !ok {
		return unsupported(Reason{Category: ReasonUnrepresentedEndpoint, Detail: "Feature::type FeatureChaining endpoints are unavailable"})
	}
	if len(chaining.Values) != 0 {
		declined := Reason{Category: ReasonDependsOnUnsupported, Dependency: featureChainingFeature}
		// A chain declaring no type answers as its last chaining feature does (KerML 8.3.3.3.4).
		last := chaining.Values[len(chaining.Values)-1]
		if last.Kind != ElementValue {
			return unsupported(declined)
		}
		key := structureElementKey(element, e.options.Structure)
		if followed[key] {
			return unsupported(declined)
		}
		followed[key] = true
		types, handled, ok := e.structureFeatureTypesAfter(last.Element, followed)
		if !handled || !ok {
			return unsupported(declined)
		}
		return types, true, true
	}
	// An enumerated value is typed by the EnumerationDefinition owning it, which it specializes as a
	// variant of that variation (SysML 8.3.6.4 checkUsageVariationDefinitionSpecialization).
	if enumerated, known := e.isMetaclass(element, "EnumerationUsage"); known && enumerated {
		if owner, handled, ok := e.structureOwner(element); handled && ok && owner.Kind == ElementValue {
			if definition, known := e.isMetaclass(owner.Element, "EnumerationDefinition"); known && definition {
				return sequence(owner), true, true
			}
		}
	}
	return value, true, true
}

// symbolFeatureTypes answers Feature::type from the semantic model for an element a symbol backs
// and that declares its types; ok is false when the structural derivation must answer instead.
func (e *Evaluator) symbolFeatureTypes(element Element) (Value, bool) {
	if resolver, ok := e.options.Structure.(symbolBackedStructure); ok && e.model != nil {
		// One derivation for every surface: the Symbol facts answer Feature::type
		// from the semantic model, so the structure reads the same answer.
		if sym, found := resolver.SymbolOf(element); found && sym != nil {
			// An expression declaring no type is typed by the function it invokes or the evaluations
			// feature its metaclass implies, which only the structural derivation reads (structureImpliedFeatureTypes).
			if types, supported := e.featureTypes(sym); supported && len(types) > 0 {
				values := make([]Value, 0, len(types))
				for _, typ := range types {
					values = append(values, Value{Kind: ElementValue, Element: resolver.ElementFor(typ), Success: true})
				}
				return Value{Kind: SequenceValue, Values: values, Success: true}, true
			}
		}
	}
	return Value{}, false
}

// featureTypeWalk is one derivation of Feature::type: the features being read and whether one was reached again.
type featureTypeWalk struct {
	visiting map[ElementKey]bool
	cyclic   bool
}

func (e *Evaluator) structureFeatureTypesFrom(element Element, walk *featureTypeWalk) (Value, bool, bool) {
	if element.Symbol == nil {
		// A library feature the structure only names is typed by the semantic model, through its symbol.
		if base, library := e.structureLibraryBase(element); library {
			element = base
		}
	}
	key := structureElementKey(element, e.options.Structure)
	if walk.visiting[key] {
		walk.cyclic = true
		return sequence(), true, true
	}
	walk.visiting[key] = true
	defer delete(walk.visiting, key)

	conjugators, conjugatorsHandled, conjugatorsOK := e.structureOwnedFilter(element, "Conjugation", false)
	if conjugatorsHandled && conjugatorsOK && len(conjugators.Values) != 0 {
		return e.conjugatedFeatureTypes(conjugators, walk)
	}
	if conjugatorsHandled && !conjugatorsOK && element.Symbol == nil {
		return Value{}, true, false
	}

	relationships, ok := e.options.Structure.OwnedRelationships(element)
	if !ok {
		return e.unownedFeatureTypes(element)
	}
	values, hasConjugatedPortTyping, ok := e.relationshipFeatureTypes(relationships, walk)
	if !ok {
		return Value{}, true, false
	}

	chaining, handled, ok := e.structureFeatureChaining(element)
	if !handled || !ok {
		return Value{}, true, false
	}

	typeSources := e.featureTypeSources(element)
	if !hasConjugatedPortTyping {
		if values, ok = e.inheritedFeatureTypes(values, typeSources, len(chaining.Values) > 0); !ok {
			return Value{}, true, false
		}
	}
	if len(values) == 0 && len(typeSources) == 0 && len(chaining.Values) == 0 {
		implied, ok := e.structureImpliedFeatureTypes(element)
		if !ok {
			return Value{}, true, false
		}
		values = append(values, implied...)
	}

	if values, ok = e.metadataFeatureTypes(element, values, walk); !ok {
		return Value{}, true, false
	}

	chained, ok := e.chainedFeatureTypes(chaining, walk)
	if !ok {
		return Value{}, true, false
	}
	return e.mostSpecificFeatureTypes(append(values, chained...))
}

// unownedFeatureTypes are the semantic model's types of a feature whose owned relationships the structure does not give.
func (e *Evaluator) unownedFeatureTypes(element Element) (Value, bool, bool) {
	if element.Symbol != nil {
		if types, supported := e.featureTypes(element.Symbol); supported {
			return symbolSequence(types), true, true
		}
	}
	return Value{}, true, false
}

// relationshipFeatureTypes are the types a feature's typings name and those of the features it subsets.
func (e *Evaluator) relationshipFeatureTypes(relationships []Element, walk *featureTypeWalk) ([]Value, bool, bool) {
	values, hasConjugatedPortTyping, ok := e.statedFeatureTypings(relationships)
	if !ok {
		return nil, false, false
	}
	subsetted, ok := e.subsettedFeatureTypes(relationships, walk)
	if !ok {
		return nil, false, false
	}
	return append(values, subsetted...), hasConjugatedPortTyping, true
}

// chainedFeatureTypes are the types of the last feature of a chain, or none where the feature chains nothing.
func (e *Evaluator) chainedFeatureTypes(chaining Value, walk *featureTypeWalk) ([]Value, bool) {
	if len(chaining.Values) == 0 {
		return nil, true
	}
	return e.featureTypesOfEach(chaining.Values[len(chaining.Values)-1:], walk)
}

// conjugatedFeatureTypes are the types of the features a conjugated feature's one conjugation names as original.
func (e *Evaluator) conjugatedFeatureTypes(conjugators Value, walk *featureTypeWalk) (Value, bool, bool) {
	if len(conjugators.Values) != 1 || conjugators.Values[0].Kind != ElementValue {
		return Value{}, true, false
	}
	originalTypes, ok := e.relationshipEndpoints(conjugators.Values[0].Element, "originalType")
	if !ok {
		return Value{}, true, false
	}
	originalFeatures, ok := e.structureFilterValues(originalTypes, "Feature")
	if !ok {
		return Value{}, true, false
	}
	values, ok := e.featureTypesOfEach(originalFeatures, walk)
	if !ok {
		return Value{}, true, false
	}
	return e.mostSpecificFeatureTypes(values)
}

// featureTypesOfEach are the types of each feature of a list, in order.
func (e *Evaluator) featureTypesOfEach(features []Value, walk *featureTypeWalk) ([]Value, bool) {
	var values []Value
	for _, feature := range features {
		if feature.Kind != ElementValue {
			return nil, false
		}
		types, handled, ok := e.structureFeatureTypesFrom(feature.Element, walk)
		if !handled || !ok {
			return nil, false
		}
		values = append(values, types.Values...)
	}
	return values, true
}

// statedFeatureTypings are the types a feature's owned typings name, and whether one is a conjugated port typing.
func (e *Evaluator) statedFeatureTypings(relationships []Element) ([]Value, bool, bool) {
	values := make([]Value, 0)
	hasConjugatedPortTyping := false
	for _, relationship := range relationships {
		conjugatedPortTyping, known := e.isMetaclass(relationship, "ConjugatedPortTyping")
		if !known {
			return nil, false, false
		}
		if conjugatedPortTyping {
			hasConjugatedPortTyping = true
			targets, known := e.relationshipEndpoints(relationship, "conjugatedPortDefinition")
			if !known {
				return nil, false, false
			}
			filtered, known := e.structureFilterValues(targets, "Type")
			if !known || len(filtered) == 0 {
				return nil, false, false
			}
			values = append(values, filtered...)
			continue
		}
		matches, known := e.isMetaclass(relationship, "FeatureTyping")
		if !known {
			return nil, false, false
		}
		if !matches {
			continue
		}
		targets, known := e.featureTypingTargets(relationship)
		if !known || len(targets) == 0 {
			return nil, false, false
		}
		values = append(values, targets...)
	}
	return values, hasConjugatedPortTyping, true
}

// featureTypingTargets are the types a FeatureTyping names, read from its stated element when it has one.
func (e *Evaluator) featureTypingTargets(relationship Element) ([]Value, bool) {
	if e.hasStatedRelatedElement(relationship, "type") {
		stated, known := e.statedRelatedElements(relationship, "type")
		if !known {
			return nil, false
		}
		return e.structureFilterElements(stated, "Type")
	}
	targets, known := e.relationshipEndpoints(relationship, "type")
	if !known {
		return nil, false
	}
	return e.structureFilterValues(targets, "Type")
}

// subsettedFeatureTypes are the types of the features a feature subsets, redefines or references.
func (e *Evaluator) subsettedFeatureTypes(relationships []Element, walk *featureTypeWalk) ([]Value, bool) {
	var values []Value
	for _, relationship := range relationships {
		targetProperty, known := e.subsettingTargetProperty(relationship)
		if !known {
			return nil, false
		}
		if targetProperty == "" {
			continue
		}
		targets, ok := e.relationshipEndpoints(relationship, targetProperty)
		if !ok {
			return nil, false
		}
		targets, ok = e.structureFilterValues(targets, "Feature")
		if !ok || len(targets) == 0 {
			return nil, false
		}
		types, ok := e.featureTypesOfEach(targets, walk)
		if !ok {
			return nil, false
		}
		values = append(values, types...)
	}
	return values, true
}

// subsettingTargetProperty names the end a Subsetting other than a CrossSubsetting gives its type through, or nothing.
func (e *Evaluator) subsettingTargetProperty(relationship Element) (string, bool) {
	subsetting, known := e.isMetaclass(relationship, "Subsetting")
	if !known {
		return "", false
	}
	if !subsetting {
		return "", true
	}
	crossSubsetting, known := e.isMetaclass(relationship, "CrossSubsetting")
	if !known {
		return "", false
	}
	if crossSubsetting {
		return "", true
	}
	metaclass, known := e.options.Structure.Metaclass(relationship)
	if !known {
		return "", false
	}
	targetProperty := "subsettedFeature"
	switch {
	case e.options.Structure.Specializes(metaclass, "Redefinition"):
		targetProperty = "redefinedFeature"
	case e.options.Structure.Specializes(metaclass, "ReferenceSubsetting"):
		targetProperty = "referencedFeature"
	}
	return targetProperty, true
}

// featureTypeSources are the feature symbols whose semantic types a feature inherits: its own and the one it instantiates.
func (e *Evaluator) featureTypeSources(element Element) []*symbols.Symbol {
	typeSources := make([]*symbols.Symbol, 0, 2)
	if element.Symbol != nil && element.Symbol.IsFeature() {
		typeSources = append(typeSources, element.Symbol)
	}
	if instantiated, ok := e.instantiationExpressionProperty(element, "instantiatedType"); ok &&
		instantiated.Kind == ElementValue && instantiated.Element.Symbol != nil &&
		instantiated.Element.Symbol.IsFeature() {
		typeSource := instantiated.Element.Symbol
		if len(typeSources) == 0 || typeSources[0] != typeSource {
			typeSources = append(typeSources, typeSource)
		}
	}
	return typeSources
}

// inheritedFeatureTypes adds the types the semantic model gives each source that the values do not hold yet.
func (e *Evaluator) inheritedFeatureTypes(values []Value, typeSources []*symbols.Symbol, chained bool) ([]Value, bool) {
	for _, typeSource := range typeSources {
		if !e.completeFeatureTypeInputs(typeSource) {
			return nil, false
		}
		inherited := e.model.FeatureTypeSet(typeSource)
		if len(inherited) == 0 {
			if _, hasBase := e.model.FeatureBaseFQN(typeSource); hasBase &&
				len(values) == 0 && !chained {
				return nil, false
			}
			continue
		}
		for _, target := range inherited {
			if target == nil {
				return nil, false
			}
			value := elementValue(ElementOf(target))
			if !e.containsStructureElement(values, value.Element) {
				values = append(values, value)
			}
		}
	}
	return values, true
}

// metadataFeatureTypes adds the types of the baseTypes a feature's semantic metadata names (KerML 8.3.4.12.3).
func (e *Evaluator) metadataFeatureTypes(element Element, values []Value, walk *featureTypeWalk) ([]Value, bool) {
	var metadataTypes []Value
	metadataBases, ok := e.structureSemanticMetadataBases(element)
	if !ok {
		return nil, false
	}
	for _, base := range metadataBases {
		if isFeature, known := e.isMetaclass(base, "Feature"); !known {
			return nil, false
		} else if !isFeature {
			continue
		}
		types, handled, ok := e.structureFeatureTypesFrom(base, walk)
		if !handled || !ok {
			return nil, false
		}
		metadataTypes = append(metadataTypes, types.Values...)
	}
	for _, typ := range metadataTypes {
		if typ.Kind != ElementValue {
			return nil, false
		}
		if !e.containsStructureElement(values, typ.Element) {
			values = append(values, typ)
		}
	}
	return values, true
}

// containsStructureElement reports whether values holds element, in the form the structure gave it or as its symbol.
func (e *Evaluator) containsStructureElement(values []Value, element Element) bool {
	symbol := e.structureElementSymbol(element)
	for _, value := range values {
		if value.Kind != ElementValue {
			continue
		}
		if sameStructureElement(value.Element, element, e.options.Structure) ||
			symbol != nil && e.structureElementSymbol(value.Element) == symbol {
			return true
		}
	}
	return false
}

func (e *Evaluator) mostSpecificFeatureTypes(values []Value) (Value, bool, bool) {
	// One type reached twice, as the structure's element and as its symbol, is one candidate.
	unique := make([]Value, 0, len(values))
	for _, value := range values {
		if value.Kind != ElementValue || !e.containsStructureElement(unique, value.Element) {
			unique = append(unique, value)
		}
	}
	values = unique
	if len(values) < 2 {
		return sequence(values...), true, true
	}
	types := make([]Value, 0, len(values))
	for i, candidate := range values {
		if candidate.Kind != ElementValue {
			return Value{}, true, false
		}
		redundant := false
		for j, other := range values {
			if i == j {
				continue
			}
			if other.Kind != ElementValue {
				return Value{}, true, false
			}
			specializes, known := e.featureTypeConforms(other.Element, candidate.Element)
			if !known {
				return Value{}, true, false
			}
			if specializes {
				redundant = true
				break
			}
		}
		if !redundant {
			types = append(types, candidate)
		}
	}
	return sequence(types...), true, true
}

// featureTypeConforms reports whether specific is general or specializes it, by the
// semantic model where both are symbols and by the Structure's specializations otherwise.
func (e *Evaluator) featureTypeConforms(specific, general Element) (bool, bool) {
	generalSymbol := e.structureElementSymbol(general)
	visited := make(map[ElementKey]bool)
	queue := []Element{specific}
	for len(queue) > 0 {
		candidate := queue[0]
		queue = queue[1:]
		if sameStructureElement(candidate, general, e.options.Structure) {
			return true, true
		}
		key := structureElementKey(candidate, e.options.Structure)
		if visited[key] {
			continue
		}
		visited[key] = true
		if symbol := e.structureElementSymbol(candidate); symbol != nil {
			supertypes, conforms, known := e.symbolTypeConforms(symbol, generalSymbol)
			if !known || conforms {
				return conforms, known
			}
			queue = append(queue, supertypes...)
			continue
		}
		generals, ok := e.structureTypeGenerals(candidate)
		if !ok {
			return false, false
		}
		queue = append(queue, generals...)
	}
	return false, true
}

// symbolTypeConforms reports whether symbol conforms to general by the model's supertypes; with
// no general symbol to ask the model about, supertypes are the ones still to compare.
func (e *Evaluator) symbolTypeConforms(symbol, general *symbols.Symbol) (supertypes []Element, conforms, known bool) {
	if e.model == nil || !e.completeSupertypes(symbol) {
		return nil, false, false
	}
	if general == nil {
		for _, super := range e.model.DirectSupertypes(symbol) {
			supertypes = append(supertypes, ElementOf(super))
		}
		return supertypes, false, true
	}
	if !e.completeSupertypes(general) {
		return nil, false, false
	}
	return nil, e.model.Conforms(symbol, general), true
}

// structureTypeGenerals lists what a type no symbol stands for conforms to directly: the library
// types it specializes by implication and by its kind, then its owned supertypes.
func (e *Evaluator) structureTypeGenerals(candidate Element) ([]Element, bool) {
	if e.options.Structure == nil {
		return nil, false
	}
	supertypes, ok := e.structureOwnedSupertypes(candidate)
	if !ok {
		return nil, false
	}
	if e.model == nil || e.resolver == nil || e.resolver.Index() == nil {
		return supertypes, true
	}
	implied, ok := e.structureImpliedBaseFQNs(candidate)
	if !ok {
		return nil, false
	}
	if metaclass, known := e.options.Structure.Metaclass(candidate); known {
		implied = append(implied, e.model.KerMLClassifierConformanceBaseFQNs(metaclass)...)
	}
	var generals []Element
	for _, fqn := range implied {
		for _, base := range e.resolver.Index().LookupQualified(fqn) {
			generals = append(generals, ElementOf(base))
		}
	}
	return append(generals, supertypes...), true
}

func (e *Evaluator) structureTypedDefinition(
	element Element,
	expected string,
	many bool,
	class, property string,
) (Value, bool, bool) {
	types, handled, ok := e.structureFeatureTypes(element)
	if !handled || !ok {
		e.recordUnsupportedReason(
			element, class, property,
			Reason{Category: ReasonDependsOnUnsupported, Dependency: "Feature::type"},
		)
		return Value{}, true, false
	}
	var definitions []Value
	for _, typ := range types.Values {
		matches, known := e.isMetaclass(typ.Element, expected)
		if !known {
			e.recordUnsupportedReason(
				element, class, property,
				Reason{
					Category: ReasonUnrepresentedElement,
					Detail:   class + "::" + property + " type target has no represented metaclass",
				},
			)
			return Value{}, true, false
		}
		if matches {
			definitions = append(definitions, typ)
		}
	}
	if many {
		return sequence(definitions...), true, true
	}
	return firstOfRange(definitions), true, true
}

func (e *Evaluator) structureIndividualDefinition(element Element) (Value, bool, bool) {
	definitions, handled, ok := e.structureTypedDefinition(
		element, "OccurrenceDefinition", true, "OccurrenceUsage", "individualDefinition",
	)
	if !handled || !ok {
		return Value{}, true, false
	}
	var individuals []Value
	for _, definition := range definitions.Values {
		if definition.Kind != ElementValue {
			e.recordUnsupportedReason(
				element, "OccurrenceUsage", "individualDefinition",
				Reason{
					Category: ReasonUnrepresentedElement,
					Detail:   "OccurrenceUsage::individualDefinition typed definition is not represented as an Element",
				},
			)
			return Value{}, true, false
		}
		isIndividual, known := e.options.Structure.Attribute(definition.Element, "isIndividual")
		if !known {
			// A library definition is read through its symbol: the structure states no attribute of it.
			if symbol := e.structureLibrarySymbol(definition.Element); symbol != nil {
				isIndividual, known = booleanValue(semantics.IsIndividualDefinition(symbol)), true
			}
		}
		if !known || isIndividual.Kind != BooleanValue {
			e.recordUnsupportedReason(
				element, "OccurrenceUsage", "individualDefinition",
				Reason{
					Category: ReasonMissingStructure,
					Detail:   "OccurrenceUsage::individualDefinition target OccurrenceDefinition has no isIndividual attribute",
				},
			)
			return Value{}, true, false
		}
		if isIndividual.Boolean {
			individuals = append(individuals, definition)
		}
	}
	if len(individuals) == 0 {
		return nullValue(), true, true
	}
	return individuals[0], true, true
}

func (e *Evaluator) structureTypeOperands(element Element, property string) (Value, bool, bool) {
	relationshipClass := map[string]string{
		"differencingType": "Differencing",
		"intersectingType": "Intersecting",
		"unioningType":     "Unioning",
	}[property]
	relationships, handled, ok := e.structureOwnedFilter(element, relationshipClass, false)
	if !handled || !ok {
		return Value{}, true, false
	}
	var values []Value
	for _, relationship := range relationships.Values {
		operands, ok := e.relationshipEndpoints(relationship.Element, "target")
		if !ok {
			return Value{}, true, false
		}
		operands, ok = e.structureFilterValues(operands, "Type")
		if !ok {
			return Value{}, true, false
		}
		values = append(values, operands...)
	}
	return sequence(values...), true, true
}

func (e *Evaluator) structureIsConjugated(element Element) (Value, bool, bool) {
	conjugators, handled, ok := e.structureOwnedFilter(element, "Conjugation", false)
	if !handled || !ok {
		return Value{}, true, false
	}
	return booleanValue(len(conjugators.Values) != 0), true, true
}

func (e *Evaluator) structureOwningFeatureMembership(element Element) (Value, bool, bool) {
	relationship, present, known := e.options.Structure.OwningRelationship(element)
	if !known {
		return Value{}, true, false
	}
	if !present {
		return nullValue(), true, true
	}
	isFeatureMembership, known := e.isMetaclass(relationship, "FeatureMembership")
	if !known {
		return Value{}, true, false
	}
	if !isFeatureMembership || !relationship.IsMembership {
		return nullValue(), true, true
	}
	return membershipValue(relationship.Membership), true, true
}

func (e *Evaluator) structureOwningType(element Element) (Value, bool, bool) {
	membership, handled, ok := e.structureOwningFeatureMembership(element)
	if !handled || !ok || membership.Kind == NullValue {
		return nullValue(), true, ok
	}
	handle := Element{Membership: membership.Membership, IsMembership: true}
	owner, present, known := e.options.Structure.OwningRelatedElement(handle)
	if !known {
		return Value{}, true, false
	}
	if !present {
		return nullValue(), true, true
	}
	isType, known := e.isMetaclass(owner, "Type")
	if !known {
		return Value{}, true, false
	}
	if !isType {
		return nullValue(), true, true
	}
	return elementValue(owner), true, true
}

func (e *Evaluator) structureEndOwningType(element Element) (Value, bool, bool) {
	isEnd, ok := e.Property(element, "Feature", "isEnd")
	if !ok {
		return Value{}, true, false
	}
	if isEnd.Kind != BooleanValue || !isEnd.Boolean {
		return nullValue(), true, true
	}
	return e.structureOwningType(element)
}

func (e *Evaluator) structureFeatureIsEnd(element Element) (Value, bool, bool) {
	if structure, ok := e.options.Structure.(StatedAttributeStructure); ok {
		if value, stated := structure.StatedAttribute(element, "isEnd"); stated &&
			value.Kind == BooleanValue {
			return value, true, true
		}
	}
	isFlowEnd, known := e.isMetaclass(element, "FlowEnd")
	if !known {
		return Value{}, true, false
	}
	if isFlowEnd {
		return booleanValue(true), true, true
	}
	if element.Symbol != nil && e.model != nil {
		value, ok := e.model.ReflectiveFeatureValue(element.Symbol, "isEnd")
		if !ok || value.Kind != symbols.FilterValueBool {
			return Value{}, true, false
		}
		return booleanValue(value.Bool), true, true
	}
	if e.options.Structure != nil {
		if value, ok := e.options.Structure.Attribute(element, "isEnd"); ok &&
			value.Kind == BooleanValue {
			return value, true, true
		}
	}
	return booleanValue(false), true, true
}

func (e *Evaluator) structureUnmaterializedEndName(element Element, property string) (Value, bool, bool) {
	isEnd, ok := e.Property(element, "Feature", "isEnd")
	if !ok || isEnd.Kind != BooleanValue || !isEnd.Boolean {
		return Value{}, false, false
	}
	owningType, handled, ok := e.structureOwningType(element)
	if !handled || !ok || owningType.Kind != ElementValue {
		return Value{}, handled, ok
	}
	if name, handled, ok, settled := e.structureFlowEndImpliedName(element, owningType.Element, property); settled {
		return name, handled, ok
	}
	isSuccession, known := e.isMetaclass(owningType.Element, "SuccessionAsUsage")
	if !known {
		return Value{}, true, false
	}
	if !isSuccession {
		return Value{}, false, false
	}
	redefinitions, handled, ok := e.structureOwnedFilter(element, "Redefinition", false)
	if !handled || !ok {
		return Value{}, true, false
	}
	if len(redefinitions.Values) > 0 {
		return Value{}, false, false
	}
	// A succession's implied end is named by the HappensBefore end it redefines
	// (SysML v2 §8.3.16.5 SuccessionAsUsage), as the conversion writes it.
	if property == "name" && e.model != nil {
		if sym, ok := e.structureSymbolOf(element); ok && sym.Expr != nil && sym.Expr.Role == symbols.ExpressionConnectorEnd {
			if name := e.model.ImpliedEndName(ast.UsageSuccession, sym.Expr.Index); name != "" {
				return stringValue(name), true, true
			}
		}
	}
	return nullValue(), true, true
}

// structureFlowEndImpliedName names the end of a flow usage that owns no redefinition by the flow
// end it implies. settled is false when element is not the flow end of a flow usage.
func (e *Evaluator) structureFlowEndImpliedName(element, owningType Element, property string) (name Value, handled, ok, settled bool) {
	isFlowEnd, known := e.isMetaclass(element, "FlowEnd")
	if !known {
		return Value{}, true, false, true
	}
	if !isFlowEnd {
		return Value{}, false, false, false
	}
	isFlowUsage, known := e.isMetaclass(owningType, "FlowUsage")
	if !known {
		return Value{}, true, false, true
	}
	if !isFlowUsage {
		return Value{}, false, false, false
	}
	redefinitions, handled, ok := e.structureOwnedFilter(element, "Redefinition", false)
	if !handled || !ok {
		return Value{}, true, false, true
	}
	if len(redefinitions.Values) != 0 {
		return Value{}, false, false, true
	}
	if name, ok := e.structureFlowEndName(owningType, element, property); ok {
		return name, true, true, true
	}
	e.recordUnsupportedReason(
		element,
		"Element",
		property,
		Reason{
			Category: ReasonImpliedRelationshipNotMaterialized,
			Detail:   "FlowEnd::" + property + " requires its implied Redefinition",
		},
	)
	return Value{}, true, false, true
}

func (e *Evaluator) structureFlowEndName(flow, flowEnd Element, property string) (Value, bool) {
	flowEnds, handled, ok := e.structureFlowProperty(flow, "flowEnd")
	if !handled || !ok {
		return Value{}, false
	}
	position := -1
	for index, value := range flowEnds.Values {
		if value.Kind == ElementValue &&
			sameStructureElement(value.Element, flowEnd, e.options.Structure) {
			position = index
			break
		}
	}
	if position < 0 {
		return Value{}, false
	}

	types, ok := e.structureFlowEndTypes(flow)
	if !ok || len(types) == 0 {
		return Value{}, false
	}
	var result Value
	for _, typ := range types {
		name, ok := e.structureTypedEndName(typ, position, property)
		if !ok {
			return Value{}, false
		}
		if result.Kind == 0 {
			result = name
			continue
		}
		if result.Kind != name.Kind || result.String != name.String {
			return Value{}, false
		}
	}
	return result, result.Kind != 0
}

func (e *Evaluator) structureFlowEndTypes(flow Element) ([]Element, bool) {
	typings, handled, ok := e.structureOwnedFilter(flow, "FeatureTyping", false)
	if !handled || !ok {
		return nil, false
	}
	types, stated, ok := e.structureStatedFlowEndTypes(typings.Values)
	if !ok {
		return nil, false
	}
	if stated {
		return uniqueStructureElements(types, e.options.Structure), true
	}
	return e.structureImpliedFlowEndTypes(flow)
}

// structureStatedFlowEndTypes collects the types a flow end's own typings name;
// stated is false when none of them names a Type.
func (e *Evaluator) structureStatedFlowEndTypes(typings []Value) ([]Element, bool, bool) {
	var types []Element
	stated := false
	for _, typing := range typings {
		if typing.Kind != ElementValue {
			return nil, false, false
		}
		targets, ok := e.relationshipEndpoints(typing.Element, "type")
		if !ok && e.hasUnresolvedRelatedElement(typing.Element, "type") {
			return nil, false, false
		}
		if len(targets) == 0 {
			if e.hasUnresolvedRelatedElement(typing.Element, "type") {
				return nil, false, false
			}
			continue
		}
		filtered, ok := e.structureFilterValues(targets, "Type")
		if !ok || len(filtered) == 0 {
			return nil, false, false
		}
		stated = true
		for _, target := range filtered {
			if target.Kind != ElementValue {
				return nil, false, false
			}
			types = append(types, target.Element)
		}
	}
	return types, stated, true
}

// structureImpliedFlowEndTypes reads the types of the features the flow end's
// metaclass implies as its bases.
func (e *Evaluator) structureImpliedFlowEndTypes(flow Element) ([]Element, bool) {
	if e.model == nil || e.resolver == nil || e.resolver.Index() == nil {
		return nil, false
	}
	metaclass, known := e.options.Structure.Metaclass(flow)
	if !known {
		return nil, false
	}
	kind := source.KindSysML
	if documentKind, known := e.elementDocumentKind(flow); known {
		kind = documentKind
	}
	bases := e.model.ImpliedBaseFQNsForMetaclass(metaclass, kind)
	var types []Element
	for _, fqn := range bases {
		for _, base := range e.resolver.Index().LookupLibrary(fqn) {
			if base == nil || !base.IsFeature() {
				continue
			}
			for _, typ := range e.model.FeatureTypes(base) {
				if typ != nil {
					types = append(types, ElementOf(typ))
				}
			}
			break
		}
	}
	return uniqueStructureElements(types, e.options.Structure), len(types) > 0
}

func (e *Evaluator) structureTypedEndName(typ Element, position int, property string) (Value, bool) {
	if symbol := e.structureFlowTypeSymbol(typ); symbol != nil && e.model != nil {
		ends := e.model.EndFeatures(symbol)
		if position >= len(ends) || ends[position] == nil {
			return Value{}, false
		}
		end := ends[position]
		name, named := e.model.EffectiveNamed(end)
		if property == "shortName" {
			name, named = e.model.EffectiveShortNamed(end)
		}
		if !named {
			return nullValue(), true
		}
		return stringValue(name), true
	}

	ends, handled, ok := e.structureProperty(typ, "Type", "endFeature")
	if !handled || !ok || ends.Kind != SequenceValue || position >= len(ends.Values) {
		return Value{}, false
	}
	end := ends.Values[position]
	if end.Kind != ElementValue {
		return Value{}, false
	}
	name, handled, ok := e.structureName(end.Element, property)
	return name, handled && ok
}

func (e *Evaluator) structureFlowTypeSymbol(element Element) *symbols.Symbol {
	if element.Symbol != nil {
		return element.Symbol
	}
	if e.options.Structure == nil || e.resolver == nil || e.resolver.Index() == nil {
		return nil
	}
	structure, ok := e.options.Structure.(ElementIdentityStructure)
	if !ok {
		return nil
	}
	id, ok := structure.ElementIdentity(element)
	if !ok {
		return nil
	}
	library, ok := identity.LibraryCatalog(e.resolver.Index()).Element(id)
	if !ok {
		return nil
	}
	return library.Symbol
}

func (e *Evaluator) structureFeatureTarget(element Element) (Value, bool, bool) {
	chains, handled, ok := e.structureFeatureChaining(element)
	if !handled || !ok {
		e.recordUnsupportedReason(
			element, "Feature", "featureTarget",
			Reason{Category: ReasonDependsOnUnsupported, Dependency: featureChainingFeature},
		)
		return Value{}, true, false
	}
	if len(chains.Values) == 0 {
		return elementValue(element), true, true
	}
	last := chains.Values[len(chains.Values)-1]
	if last.Kind != ElementValue {
		e.recordUnsupportedReason(
			element, "Feature", "featureTarget",
			Reason{Category: ReasonUnrepresentedEndpoint, Detail: "Feature::featureTarget final FeatureChaining target is not represented as an Element"},
		)
		return Value{}, true, false
	}
	return last, true, true
}

func (e *Evaluator) structureFeaturingTypes(
	element Element,
	seen map[ElementKey]bool,
	class, property string,
) (Value, bool, bool) {
	unsupported := func(reason Reason) (Value, bool, bool) {
		e.recordUnsupportedReason(element, class, property, reason)
		return Value{}, true, false
	}
	key := element.Key()
	if seen[key] {
		return unsupported(Reason{
			Category: ReasonIncompleteStructure,
			Detail:   class + "::" + property + " has a recursive featuring type",
		})
	}
	seen[key] = true
	relations, handled, ok := e.structureOwnedFilter(element, "TypeFeaturing", false)
	if !handled || !ok {
		return unsupported(Reason{
			Category: ReasonUnrepresentedEndpoint,
			Detail:   class + "::" + property + " owned TypeFeaturing relationships are unavailable",
		})
	}
	featurings := make([]Element, 0, len(relations.Values))
	for _, relation := range relations.Values {
		featurings = append(featurings, relation.Element)
	}
	// Feature::featuringType reads every TypeFeaturing of the feature, not its owned ones alone (KerML 8.3.3.3.4).
	if standalone, ok := e.options.Structure.(TypeFeaturingStructure); ok {
		others, ok := standalone.StandaloneTypeFeaturings(element)
		if !ok {
			return unsupported(Reason{
				Category: ReasonUnrepresentedEndpoint,
				Detail:   class + "::" + property + " standalone TypeFeaturing relationships are unavailable",
			})
		}
		featurings = append(featurings, others...)
	}
	values := make([]Value, 0)
	for _, relation := range featurings {
		types, ok := e.relationshipEndpoints(relation, "featuringType")
		if !ok {
			return unsupported(Reason{Category: ReasonUnrepresentedEndpoint, Detail: "TypeFeaturing::featuringType"})
		}
		types, ok = e.structureFilterValues(types, "Type")
		if !ok {
			return unsupported(Reason{Category: ReasonUnresolvedReference, Detail: "TypeFeaturing::featuringType has an unresolved range"})
		}
		values = append(values, types...)
	}
	implied, reason, ok := e.structureImpliedFeaturingTypes(element, seen, class, property)
	if !ok {
		return unsupported(reason)
	}
	return uniqueStructureValueSequence(append(values, implied...), e.options.Structure), true, true
}

// structureImpliedFeaturingTypes are the featuring types no TypeFeaturing of the feature states:
// its owning type, then those of its first chaining feature (KerML 8.3.3.3.4).
func (e *Evaluator) structureImpliedFeaturingTypes(
	element Element,
	seen map[ElementKey]bool,
	class, property string,
) ([]Value, Reason, bool) {
	var values []Value
	owningMembership, handled, ok := e.structureOwningFeatureMembership(element)
	if !handled || !ok {
		return nil, Reason{Category: ReasonUnrepresentedEndpoint, Detail: "Feature::owningFeatureMembership"}, false
	}
	if owningMembership.Kind == MembershipValue {
		owningType, handled, ok := e.structureOwningType(element)
		if !handled || !ok {
			return nil, Reason{Category: ReasonDependsOnUnsupported, Dependency: "Feature::owningType"}, false
		}
		if owningType.Kind == ElementValue {
			values = append(values, owningType)
		}
	}
	chains, handled, ok := e.structureFeatureChaining(element)
	if !handled || !ok {
		return nil, Reason{Category: ReasonDependsOnUnsupported, Dependency: featureChainingFeature}, false
	}
	if len(chains.Values) > 0 {
		if chains.Values[0].Kind != ElementValue {
			return nil, Reason{Category: ReasonUnrepresentedEndpoint, Detail: featureChainingFeature}, false
		}
		features, handled, ok := e.structureFeaturingTypes(
			chains.Values[0].Element, seen, class, property,
		)
		if !handled || !ok {
			return nil, Reason{Category: ReasonDependsOnUnsupported, Dependency: class + "::" + property}, false
		}
		values = append(values, features.Values...)
	}
	return values, Reason{}, true
}

// ImpliedFeaturingTypes returns the featuring types of a feature that none of its TypeFeaturings
// states, for a reader that spells the stated ones itself; false when they cannot be derived.
func (e *Evaluator) ImpliedFeaturingTypes(feature Element) ([]Value, bool) {
	if e == nil || e.options.Structure == nil {
		return nil, false
	}
	values, _, ok := e.structureImpliedFeaturingTypes(feature, map[ElementKey]bool{feature.Key(): true}, "Feature", "featuringType")
	return values, ok
}

func (e *Evaluator) structureMemberName(element Element, memberProperty, nameProperty string) (Value, bool, bool) {
	if memberProperty != "" {
		if value, ok := e.options.Structure.Attribute(element, memberProperty); ok && value.Kind == StringValue {
			return value, true, true
		}
	}
	members, ok := e.structureMembershipMembers(element)
	if !ok {
		return Value{}, true, false
	}
	if len(members) == 0 {
		return nullValue(), true, true
	}
	if len(members) != 1 {
		return Value{}, true, false
	}
	if nameProperty == "name" || nameProperty == "shortName" {
		return e.structureName(members[0], nameProperty)
	}
	name, ok := e.options.Structure.Attribute(members[0], nameProperty)
	if !ok {
		return Value{}, true, false
	}
	if name.Kind == StringValue {
		return name, true, true
	}
	return nullValue(), true, true
}

// structureNamespaceMemberships memoizes Namespace::membership per element; member projects from it.
func (e *Evaluator) structureNamespaceMemberships(element Element) (Value, bool, bool) {
	return e.memoizedStructureValue(memoNamespaceMemberships, element, e.computeStructureNamespaceMemberships)
}

func (e *Evaluator) computeStructureNamespaceMemberships(element Element) (Value, bool, bool) {
	owned, handled, ok := e.structureOwnedFilter(element, "Membership", true)
	if !handled || !ok {
		if handled {
			e.recordUnsupportedReason(element, "Namespace", "membership", Reason{
				Category: ReasonUnrepresentedEndpoint,
				Detail:   "Namespace::membership has an unrepresented owned Membership endpoint",
			})
		}
		return Value{}, handled, false
	}
	if element.Symbol == nil {
		return e.structureGraphNamespaceMemberships(element, owned)
	}
	if !e.completeMembers(element.Symbol) {
		e.recordMemberCompletenessFailure(element, "Namespace", "membership", element.Symbol)
		return Value{}, true, false
	}
	members, ok := e.model.ReflectiveElements(element.Symbol, "member")
	if !ok {
		e.recordUnsupportedReason(element, "Namespace", "membership", Reason{
			Category: ReasonIncompleteStructure,
			Detail:   "Namespace::membership has unavailable semantic membership sources",
		})
		return Value{}, true, false
	}
	inherited := memberships(e.inheritedSymbols(element.Symbol, members))
	imported, handled, ok := e.structureImportedMemberships(element)
	if !handled || !ok {
		e.recordUnsupportedReason(element, "Namespace", "membership", Reason{
			Category: ReasonUnresolvedReference,
			Detail:   "Namespace::membership contains an unresolved imported reference",
		})
		return Value{}, true, false
	}
	values := append(append(slicesClone(owned.Values), membershipSequence(inherited).Values...), imported.Values...)
	return uniqueStructureValueSequence(values, e.options.Structure), true, true
}

func (e *Evaluator) structureImportedMemberships(element Element) (Value, bool, bool) {
	imports, handled, ok := e.structureOwnedFilter(element, "Import", false)
	if !handled || !ok {
		return Value{}, handled, false
	}
	if len(imports.Values) == 0 {
		return sequence(), true, true
	}
	if element.Symbol == nil && element.Node == nil && !element.IsMembership {
		return e.structureGraphImportedMemberships(element)
	}
	if element.Symbol == nil || element.Symbol.Scope == nil || e.resolver == nil {
		return Value{}, true, false
	}
	memberships := make([]Element, 0)
	seen := make(map[MembershipKey]bool)
	for _, imported := range imports.Values {
		imp, ok := imported.Element.Node.(*ast.Import)
		if !ok || imp == nil {
			return Value{}, true, false
		}
		target, ok := e.resolver.ImportTarget(element.Symbol.Scope, imp)
		if !ok || target == nil || !e.importTreeComplete(target, imp, make(map[*symbols.Scope]bool)) {
			return Value{}, true, false
		}
		for _, symbol := range e.resolver.ImportedElements(element.Symbol.Scope, imp) {
			if symbol == nil {
				return Value{}, true, false
			}
			if symbol == target && (imp.Kind == ast.ImportNamespace || imp.IsRecursive) {
				continue
			}
			membership := ElementOf(symbol).Membership
			if !hasMembership(membership) {
				return Value{}, true, false
			}
			if seen[membership.Key()] {
				continue
			}
			seen[membership.Key()] = true
			memberships = append(memberships, MembershipElement(membership))
		}
	}
	value, ok := structureMembershipSequence(memberships)
	return value, true, ok
}

// structureGraphNamespaceMemberships derives Namespace::membership for a graph namespace
// (KerML 8.3.2.4.5): owned, then a type's inherited (8.3.3.1.10), then imported memberships.
func (e *Evaluator) structureGraphNamespaceMemberships(element Element, owned Value) (Value, bool, bool) {
	isType, known := e.isMetaclass(element, "Type")
	if !known {
		e.recordUnsupportedReason(element, "Namespace", "membership", Reason{
			Category: ReasonUnrepresentedElement,
			Detail:   "Namespace::membership has no represented metaclass",
		})
		return Value{}, true, false
	}
	var inherited []Value
	if isType {
		var ok bool
		inherited, ok = e.structureInheritedValues(element, "membership")
		if !ok {
			e.recordUnsupportedReason(element, "Namespace", "membership", Reason{
				Category: ReasonUnresolvedReference,
				Detail:   "Namespace::membership has unresolved specialization references",
			})
			return Value{}, true, false
		}
	}
	imported, handled, ok := e.structureImportedMemberships(element)
	if !handled || !ok {
		e.recordUnsupportedReason(element, "Namespace", "membership", Reason{
			Category: ReasonUnresolvedReference,
			Detail:   "Namespace::membership contains an unresolved imported reference",
		})
		return Value{}, true, false
	}
	return sequence(e.mergeMembershipProjections(owned.Values, inherited, imported.Values)...), true, true
}

func (e *Evaluator) mergeMembershipProjections(owned, inherited, imported []Value) []Value {
	if len(owned) == 0 && len(imported) == 0 {
		return inherited
	}
	values := make([]Value, 0, len(owned)+len(inherited)+len(imported))
	values = append(values, owned...)
	values = append(values, inherited...)
	values = append(values, imported...)
	return uniqueOwnedStructureValues(values, e.options.Structure)
}

func (e *Evaluator) structureNamespaceMembers(element Element) (Value, bool, bool) {
	memberships, handled, ok := e.structureNamespaceMemberships(element)
	if !handled || !ok {
		e.recordUnsupportedReason(element, "Namespace", "member", Reason{
			Category:   ReasonDependsOnUnsupported,
			Dependency: "Namespace::membership",
		})
		return Value{}, true, false
	}
	values, ok := e.structureSharedMembershipsProperty(memberships.Values, namespaceMemberProjection)
	if !ok {
		e.recordUnsupportedReason(element, "Namespace", "member", Reason{
			Category: ReasonUnrepresentedEndpoint,
			Detail:   "Namespace::member has an unrepresented membership memberElement endpoint",
		})
		return Value{}, true, false
	}
	return sequence(values...), true, true
}

func (e *Evaluator) structureFilteredOwnedFeatures(element Element, property, _ string) (Value, bool, bool) {
	rangeClass, ok := e.ownedUsageMetaclass(property)
	if !ok {
		return Value{}, true, false
	}
	// ownedMetadata and nestedMetadata select from ownedMember, the other collections from
	// ownedFeature (deriveUsageNestedMetadata, deriveUsageNestedUsage and the Definition pair).
	source := e.structureOwnedFeatures
	if rangeClass == "MetadataUsage" {
		source = e.structureOwnedMembers
	}
	members, handled, ok := source(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	var values []Value
	for _, member := range members.Values {
		var candidate Element
		switch member.Kind {
		case ElementValue:
			candidate = member.Element
		case MembershipValue:
			candidate = MembershipElement(member.Membership)
		default:
			return Value{}, true, false
		}
		matches, known := e.isMetaclass(candidate, rangeClass)
		if !known {
			return Value{}, true, false
		}
		if matches {
			values = append(values, member)
		}
	}
	return sequence(values...), true, true
}

func (e *Evaluator) structureFilteredEffectiveFeatures(element Element, expected string) (Value, bool, bool) {
	features, handled, ok := e.structureEffectiveFeatures(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	var values []Value
	for _, feature := range features.Values {
		matches, known := e.isMetaclass(feature.Element, expected)
		if !known {
			return Value{}, true, false
		}
		if matches {
			values = append(values, feature)
		}
	}
	return sequence(values...), true, true
}

func (e *Evaluator) structureTypedFeatureTypes(element Element, expected string, single bool) (Value, bool, bool) {
	types, handled, ok := e.structureFeatureTypes(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	values := make([]Value, 0, len(types.Values))
	for _, typ := range types.Values {
		matches, known := e.isMetaclass(typ.Element, expected)
		if !known {
			return Value{}, true, false
		}
		if matches {
			values = append(values, typ)
		}
	}
	if single {
		return firstOfRange(values), true, true
	}
	return sequence(values...), true, true
}

// firstOfRange is the value of a single-valued property that reads the feature's types of its
// range (Expression::function, CalculationUsage::calculationDefinition): the first of them, or
// null. Feature::type is ordered (KerML 8.3.3.3.4), the types the feature's own typings name
// before those of what it specializes, and the specification gives the property no derivation
// that picks among several. An implied relationship adds one: `x != null` as the test of an
// `if` is typed by BaseFunctions::'!=' and redefines Actions::IfThenAction::ifTest, a
// BooleanEvaluation, and its function is still '!='.
func firstOfRange(types []Value) Value {
	if len(types) == 0 {
		return nullValue()
	}
	return types[0]
}

func (e *Evaluator) structureFirstParameter(element Element) (Value, bool, bool) {
	parameters, handled, ok := e.structureStepParameters(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	if len(parameters.Values) == 0 {
		return nullValue(), true, true
	}
	return parameters.Values[0], true, true
}

// structureLoopVariable derives ForLoopActionUsage::loopVariable: the first owned feature
// when it is a ReferenceUsage, else null (SysML 8.3.17.9 deriveForLoopActionUsageLoopVariable).
func (e *Evaluator) structureLoopVariable(element Element) (Value, bool, bool) {
	features, handled, ok := e.structureOwnedFeatures(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	if len(features.Values) == 0 || features.Values[0].Kind != ElementValue {
		return nullValue(), true, true
	}
	first := features.Values[0]
	matches, known := e.isMetaclass(first.Element, "ReferenceUsage")
	if !known {
		return Value{}, true, false
	}
	if !matches {
		return nullValue(), true, true
	}
	return first, true, true
}

// structureAssignmentReferent derives AssignmentActionUsage::referent: the feature the assignment
// names after its target, else null (SysML 8.3.17.5 deriveAssignmentActionUsageReferent).
func (e *Evaluator) structureAssignmentReferent(element Element) (Value, bool, bool) {
	sym, ok := e.structureSymbolOf(element)
	structure, backed := e.options.Structure.(symbolBackedStructure)
	if !ok || !backed || e.model == nil {
		return e.structureStatedAssignmentReferent(element)
	}
	referent := e.model.AssignmentReferent(sym)
	if referent == nil {
		return nullValue(), true, true
	}
	return elementValue(structure.ElementFor(referent)), true, true
}

// structureSatisfyingFeature derives SatisfyRequirementUsage::satisfyingFeature: the feature the subject
// is bound to, else null (SysML 8.3.21.10 deriveSatisfyRequirementUsageSatisfyingFeature).
func (e *Evaluator) structureSatisfyingFeature(element Element) (Value, bool, bool) {
	sym, ok := e.structureSymbolOf(element)
	structure, backed := e.options.Structure.(symbolBackedStructure)
	if !ok || !backed || e.model == nil {
		return Value{}, true, false
	}
	satisfying := e.model.SatisfyingFeature(sym)
	if satisfying == nil {
		return nullValue(), true, true
	}
	return elementValue(structure.ElementFor(satisfying)), true, true
}

// structureControlArgument derives terminatedOccurrenceArgument and targetArgument: the expression
// the action states for its parameter of that name, else null (SysML 8.3.17.16, 8.3.17.5).
func (e *Evaluator) structureControlArgument(element Element, parameter string) (Value, bool, bool) {
	sym, ok := e.structureSymbolOf(element)
	structure, backed := e.options.Structure.(symbolBackedStructure)
	if !ok || !backed || e.model == nil {
		return e.structureStatedControlArgument(element, parameter+"Argument")
	}
	argument := e.model.ControlArgument(sym, parameter)
	if argument == nil {
		return nullValue(), true, true
	}
	return elementValue(structure.ElementFor(argument)), true, true
}

func (e *Evaluator) structurePerformedAction(element Element) (Value, bool, bool) {
	target, handled, ok := e.structureReferencedFeature(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	if target.Symbol == nil && target.Node == nil && !target.IsMembership && target.Aspect == "" {
		return elementValue(element), true, true
	}
	targetValue, ok := e.Property(target, "Feature", "featureTarget")
	if !ok {
		return Value{}, true, false
	}
	return targetValue, true, true
}

func (e *Evaluator) structureReferencedFeature(element Element) (Element, bool, bool) {
	references, handled, ok := e.structureOwnedFilter(element, "ReferenceSubsetting", false)
	if !handled || !ok {
		return Element{}, true, false
	}
	if len(references.Values) == 0 {
		return Element{}, true, true
	}
	if len(references.Values) != 1 || references.Values[0].Kind != ElementValue {
		return Element{}, true, false
	}
	targets, ok := e.relationshipEndpoints(references.Values[0].Element, "referencedFeature")
	if !ok || len(targets) != 1 || targets[0].Kind != ElementValue {
		return Element{}, true, false
	}
	return targets[0].Element, true, true
}

// structureReferenceUnresolved reports whether element's one reference subsetting names nothing that resolved.
func (e *Evaluator) structureReferenceUnresolved(element Element) bool {
	references, handled, ok := e.structureOwnedFilter(element, "ReferenceSubsetting", false)
	if !handled || !ok || len(references.Values) != 1 || references.Values[0].Kind != ElementValue {
		return false
	}
	return e.hasUnresolvedRelatedElement(references.Values[0].Element, "referencedFeature")
}

// structureChainUnresolved reports whether one of feature's chainings names nothing that resolved:
// its name is unresolved, or the structure holds no feature for it.
func (e *Evaluator) structureChainUnresolved(feature Element) bool {
	chainings, handled, ok := e.structureOwnedFilter(feature, "FeatureChaining", false)
	if !handled || !ok {
		return false
	}
	for _, chaining := range chainings.Values {
		if chaining.Kind != ElementValue {
			continue
		}
		if e.hasUnresolvedRelatedElement(chaining.Element, "chainingFeature") {
			return true
		}
		if endpoints, ok := e.relationshipEndpoints(chaining.Element, "chainingFeature"); ok && len(endpoints) == 0 {
			return true
		}
	}
	return false
}

// structureReferencedMember is the featureTarget of the feature a membership's owned member
// references when it is of the expected class, else null; the owned member when it references no
// feature: no reference, one that does not resolve, or one naming an element that is no Feature.
func (e *Evaluator) structureReferencedMember(membership Element, expected string) (Value, bool, bool) {
	members, ok := e.structureMembershipMembers(membership)
	if !ok {
		return Value{}, true, false
	}
	owned, ok := e.structureFilterElements(members, expected)
	if !ok || len(owned) != 1 {
		return Value{}, true, false
	}
	symbol, found := e.structureSymbolOf(owned[0].Element)
	var chain []*symbols.Symbol
	var written ast.Node
	if found && e.model != nil {
		chain, written = e.model.ReferencedFeatureChain(symbol)
	}
	var target Value
	var reading referenceReading
	referenced, handled, ok := e.structureReferencedFeature(owned[0].Element)
	switch {
	case !handled || !ok:
		target, reading = e.structureWrittenChainTarget(owned[0].Element, chain, written)
	case referenced.Symbol == nil && referenced.Node == nil && !referenced.IsMembership && referenced.Aspect == "":
		// No reference, or one that did not resolve: no feature is referenced.
		reading = referenceNamesNoFeature
	default:
		target, reading = e.structureFeatureTargetOf(referenced, chain, written)
	}
	switch reading {
	case referenceNamesNoFeature:
		return owned[0], true, true
	case referenceUnknown:
		return Value{}, true, false
	}
	matches, known := e.isMetaclass(target.Element, expected)
	if !known {
		return Value{}, true, false
	}
	if !matches {
		return nullValue(), true, true
	}
	return target, true, true
}

// referenceReading is what a member's reference was read as.
type referenceReading int

const (
	// referenceTargets: the reference names a feature whose featureTarget was read.
	referenceTargets referenceReading = iota
	// referenceNamesNoFeature: the member references no feature.
	referenceNamesNoFeature
	// referenceUnknown: the structure does not say what the reference names.
	referenceUnknown
)

// structureWrittenChainTarget is the featureTarget of a reference the structure holds no
// single feature for: the last feature of the chain it writes.
func (e *Evaluator) structureWrittenChainTarget(owned Element, chain []*symbols.Symbol, written ast.Node) (Value, referenceReading) {
	if !referenceWritesChain(written) || len(chain) == 0 {
		// A written reference that resolves to nothing references no feature.
		if referenceWritesChain(written) || e.structureReferenceUnresolved(owned) {
			return Value{}, referenceNamesNoFeature
		}
		return Value{}, referenceUnknown
	}
	last := chain[len(chain)-1]
	if structure, ok := e.options.Structure.(symbolBackedStructure); ok {
		return elementValue(structure.ElementFor(last)), referenceTargets
	}
	return elementValue(ElementOf(last)), referenceTargets
}

// structureFeatureTargetOf is the featureTarget of the element a reference resolved to.
func (e *Evaluator) structureFeatureTargetOf(referenced Element, chain []*symbols.Symbol, written ast.Node) (Value, referenceReading) {
	// A reference naming an element that is no Feature references no feature either.
	isFeature, known := e.isMetaclass(referenced, "Feature")
	if !known {
		return Value{}, referenceUnknown
	}
	if !isFeature {
		return Value{}, referenceNamesNoFeature
	}
	target, ok := e.Property(referenced, "Feature", "featureTarget")
	if !ok && e.structureLibraryFeatureUnchained(referenced) {
		target, ok = elementValue(referenced), true
	}
	if !ok && (written != nil && len(chain) == 0 || e.structureChainUnresolved(referenced)) {
		// A chain with a feature that did not resolve names no feature.
		return Value{}, referenceNamesNoFeature
	}
	if !ok || target.Kind != ElementValue {
		return Value{}, referenceUnknown
	}
	return target, referenceTargets
}

// referenceWritesChain reports a reference written as a feature chain (`a.b`).
func referenceWritesChain(written ast.Node) bool {
	switch node := written.(type) {
	case *ast.FeatureChainExpr:
		return true
	case *ast.QualifiedName:
		for _, part := range node.Parts {
			if part.Chained {
				return true
			}
		}
	}
	return false
}

// structureLibraryFeatureUnchained reports a library feature declared with no feature chain,
// which is its own featureTarget though the structure holds none of its relationships.
func (e *Evaluator) structureLibraryFeatureUnchained(feature Element) bool {
	symbol := e.structureElementSymbol(feature)
	if symbol == nil || e.resolver == nil || e.resolver.Index() == nil || !e.resolver.Index().Library(symbol) {
		return false
	}
	if symbol.Recorded() {
		return len(symbol.RecordedRelationships(ast.RelChains)) == 0
	}
	usage, ok := symbol.Decl.(*ast.Usage)
	if !ok {
		return false
	}
	for _, relationship := range usage.Relationships {
		if relationship != nil && relationship.Kind == ast.RelChains {
			return false
		}
	}
	return true
}

// structureIncludedUseCases derives UseCaseDefinition::includedUseCase and
// UseCaseUsage::includedUseCase (SysML 8.3.25.3, 8.3.25.4): the
// useCaseIncluded of each owned IncludeUseCaseUsage — the use case it references, else itself.
func (e *Evaluator) structureIncludedUseCases(element Element, class string) (Value, bool, bool) {
	unsupported := func(category ReasonCategory, detail string) (Value, bool, bool) {
		e.recordUnsupportedReason(element, class, "includedUseCase", Reason{Category: category, Detail: class + "::includedUseCase " + detail})
		return Value{}, true, false
	}
	features, handled, ok := e.structureOwnedFeatures(element)
	if !handled || !ok {
		return unsupported(ReasonUnrepresentedEndpoint, "owned features are unavailable")
	}
	includes, ok := e.structureFilterValues(features.Values, "IncludeUseCaseUsage")
	if !ok {
		return unsupported(ReasonUnrepresentedElement, "an owned feature has no represented metaclass")
	}
	included := make([]Value, 0, len(includes))
	for _, include := range includes {
		if include.Kind != ElementValue {
			return unsupported(ReasonUnrepresentedElement, "owned include is not an element")
		}
		referenced, handled, ok := e.structureReferencedFeature(include.Element)
		if !handled || !ok {
			return unsupported(ReasonUnresolvedReference, "an include's referenced use case is unresolved")
		}
		useCase := include.Element
		if referenced != (Element{}) {
			isUseCase, known := e.isMetaclass(referenced, "UseCaseUsage")
			if !known {
				return unsupported(ReasonUnrepresentedElement, "an include's referenced feature has no represented metaclass")
			}
			if isUseCase {
				useCase = referenced
			}
		}
		included = append(included, elementValue(useCase))
	}
	return sequence(included...), true, true
}

func (e *Evaluator) structureActionArgument(element Element, property string, oneBasedIndex int) (Value, bool, bool) {
	arguments, ok := e.structureInputParameters(element)
	if !ok {
		return Value{}, true, false
	}
	if oneBasedIndex > len(arguments) {
		return nullValue(), true, true
	}
	valuations, handled, ok := e.structureOwnedFilter(arguments[oneBasedIndex-1], "FeatureValue", false)
	if !handled || !ok {
		return Value{}, true, false
	}
	if len(valuations.Values) == 0 {
		return nullValue(), true, true
	}
	var valuation Element
	switch valuations.Values[0].Kind {
	case ElementValue:
		valuation = valuations.Values[0].Element
	case MembershipValue:
		valuation = MembershipElement(valuations.Values[0].Membership)
	default:
		return Value{}, true, false
	}
	values, ok := e.relationshipEndpoints(valuation, "value")
	if !ok {
		return Value{}, true, false
	}
	expressions, ok := e.structureFilterValues(values, "Expression")
	if !ok {
		return Value{}, true, false
	}
	return structurePropertyCardinality(expressions, true)
}

// structureInputParameters are the features the element's owned ParameterMemberships state, in
// order (SysML 8.3.17.4 ActionUsage::inputParameters).
func (e *Evaluator) structureInputParameters(element Element) ([]Element, bool) {
	parameters, handled, ok := e.structureOwnedFilter(element, "ParameterMembership", true)
	if !handled || !ok {
		return nil, false
	}
	var features []Element
	for _, parameter := range parameters.Values {
		if parameter.Kind != MembershipValue {
			return nil, false
		}
		members, ok := e.structureMembershipMembers(MembershipElement(parameter.Membership))
		if !ok {
			return nil, false
		}
		for _, member := range members {
			if member.IsMembership {
				continue
			}
			isFeature, known := e.isMetaclass(member, "Feature")
			if !known {
				return nil, false
			}
			if isFeature {
				features = append(features, member)
			}
		}
	}
	return features, true
}

// structureInputParameterOfKind derives the properties the document states as the i-th input
// parameter when it is of the metaclass, else null (SysML 8.3.17.10, 8.3.17.12, 8.3.17.19).
func (e *Evaluator) structureInputParameterOfKind(element Element, oneBasedIndex int, metaclass string) (Value, bool, bool) {
	parameters, ok := e.structureInputParameters(element)
	if !ok {
		return Value{}, true, false
	}
	if oneBasedIndex > len(parameters) {
		return nullValue(), true, true
	}
	parameter := parameters[oneBasedIndex-1]
	matches, known := e.isMetaclass(parameter, metaclass)
	if !known {
		return Value{}, true, false
	}
	if !matches {
		return nullValue(), true, true
	}
	return elementValue(parameter), true, true
}

func (e *Evaluator) structureBehaviorParameters(element Element) (Value, bool, bool) {
	return e.structureParametersAsDirectedFeatures(element, "Behavior")
}

func (e *Evaluator) structureStepParameters(element Element) (Value, bool, bool) {
	return e.structureParametersAsDirectedFeatures(element, "Step")
}

// structureParametersAsDirectedFeatures derives Behavior::parameter and Step::parameter, which
// redefine Type::directedFeature (KerML 8.3.5.1.2, 8.3.5.1.4): a parameter member or a directed feature.
func (e *Evaluator) structureParametersAsDirectedFeatures(element Element, definingClass string) (Value, bool, bool) {
	unsupported := func(detail string) (Value, bool, bool) {
		e.recordUnsupportedReason(element, definingClass, "parameter",
			Reason{Category: ReasonUnrepresentedEndpoint, Detail: definingClass + "::parameter " + detail})
		return Value{}, true, false
	}
	// A step's parameters are its owned ones; a behavior's include the inherited.
	var memberships Value
	var handled, ok bool
	if definingClass == "Step" {
		memberships, handled, ok = e.structureOwnedFilter(element, "FeatureMembership", true)
	} else {
		memberships, handled, ok = e.structureEffectiveFeatureMemberships(element)
	}
	if !handled || !ok {
		return unsupported("FeatureMembership endpoints are unavailable")
	}
	var parameters []Value
	for _, value := range memberships.Values {
		if value.Kind != MembershipValue {
			return unsupported("membership is not a Membership")
		}
		membership := Element{Membership: value.Membership, IsMembership: true}
		isParameter, known := e.isMetaclass(membership, "ParameterMembership")
		if !known {
			return unsupported("effective membership has no represented metaclass")
		}
		members, ok := e.structureMembershipMembers(membership)
		if !ok {
			return unsupported("effective membership memberElement is unavailable")
		}
		filtered, handled, ok := e.structureFilterRelated(members, "Feature", false)
		if !handled || !ok {
			return unsupported("effective membership member is not a represented Feature")
		}
		for _, feature := range filtered.Values {
			if !isParameter && feature.Kind == ElementValue {
				direction, known := e.structureEffectiveDirection(element, feature.Element)
				if !known {
					e.recordUnsupportedReason(element, definingClass, "parameter", Reason{
						Category: ReasonIncompleteStructure,
						Detail:   definingClass + "::parameter effective direction is unavailable",
					})
					return Value{}, true, false
				}
				if direction == ast.DirNone {
					continue
				}
			}
			parameters = append(parameters, feature)
		}
	}
	return sequence(parameters...), true, true
}

func (e *Evaluator) structureRelationshipProperty(element Element, class, name string) (Value, bool, bool) {
	switch name {
	case "ownedRelatedElement":
		related, ok := e.options.Structure.OwnedRelatedElements(element)
		if !ok {
			return Value{}, true, false
		}
		return structureSequence(related), true, true
	case "owningRelatedElement":
		owner, present, known := e.options.Structure.OwningRelatedElement(element)
		if !known {
			return Value{}, true, false
		}
		if !present {
			return nullValue(), true, true
		}
		return elementValue(owner), true, true
	case "relatedElement":
		isConnector, known := e.isMetaclass(element, "Connector")
		if !known {
			return Value{}, true, false
		}
		if isConnector {
			related, ok := e.Property(element, "Connector", "relatedFeature")
			return related, true, ok
		}
		var endpoints []Value
		for _, name := range []string{"source", "target"} {
			value, ok := e.Property(element, "Relationship", name)
			if !ok {
				return Value{}, true, false
			}
			switch value.Kind {
			case NullValue:
			case ElementValue:
				endpoints = append(endpoints, value)
			case SequenceValue:
				endpoints = append(endpoints, value.Values...)
			default:
				return Value{}, true, false
			}
		}
		return sequence(endpoints...), true, true
	case "owningType":
		return e.structureRelationshipOwner(element, "Type")
	case "owningFeature":
		return e.structureRelationshipOwner(element, "Feature")
	case "importOwningNamespace":
		return e.structureRelationshipOwner(element, "Namespace")
	case "owningAnnotatedElement":
		endpoints, ok := e.relationshipEndpoints(element, "annotatedElement")
		if !ok {
			return Value{}, true, false
		}
		return structureRelationshipValues(endpoints, class, name), true, true
	case "documentedElement":
		return e.structureOwnerAs(element, "Documentation", name)
	case "owningClassifier":
		return e.structureRelationshipOwner(element, "Classifier")
	case "owningFeatureOfType":
		return e.structureRelationshipOwner(element, "Feature")
	case "source", "target", "special", "general", "specific", "typedFeature", "type",
		"subsettingFeature", "subsettedFeature", "redefiningFeature", "redefinedFeature",
		"client", "supplier", "importedElement",
		"membershipOwningNamespace", "memberElement", "ownedMemberElement",
		"referencingFeature",
		"annotatedElement", "annotation", "annotatingElement", "owningAnnotatingElement",
		"ownedAnnotatingElement",
		"featureWithValue", "value",
		"conjugatedType", "originalType", "typeDisjoined", "disjoiningType",
		"differencingType", "typeDifferenced", "intersectingType", "typeIntersected",
		"typeUnioned", "unioningType", "featureOfType", "featuringType",
		"crossingFeature", "crossedFeature", "featureChained", "chainingFeature",
		"featureInverted", "invertingFeature", "subclassifier", "superclassifier":
		values, ok := e.relationshipEndpoints(element, name)
		if !ok {
			return Value{}, true, false
		}
		if expected := relationshipEndpointRange(class, name); expected != "" {
			values, ok = e.structureFilterValues(values, expected)
			if !ok {
				return Value{}, true, false
			}
		}
		return structureRelationshipValues(values, class, name), true, true
	}
	return Value{}, false, false
}

func (e *Evaluator) structureFeatureReferenceReferent(element Element) (Value, bool, bool) {
	class, property := "FeatureReferenceExpression", "referent"
	if metaclass, known := e.options.Structure.Metaclass(element); known && metaclass == "FeatureChainExpression" {
		class, property = metaclass, "targetFeature"
	}
	unsupported := func(reason Reason) (Value, bool, bool) {
		e.recordUnsupportedReason(element, class, property, reason)
		return Value{}, true, false
	}
	if e.hasUnresolvedRelatedElement(element, property) {
		return unsupported(Reason{Category: ReasonUnresolvedReference, Detail: "compact reference endpoint is unresolved"})
	}
	if e.hasStatedRelatedElement(element, property) {
		targets, ok := e.statedRelatedElements(element, property)
		if !ok || len(targets) == 0 {
			return unsupported(Reason{Category: ReasonUnresolvedReference, Detail: "stated compact reference endpoint is unresolved"})
		}
		filtered, ok := e.structureFilterElements(targets, "Feature")
		if !ok {
			return unsupported(Reason{Category: ReasonUnresolvedReference, Detail: "stated compact reference endpoint has an unresolved range"})
		}
		return structurePropertyCardinality(filtered, true)
	}
	memberships, handled, ok := e.structureOwnedFilter(element, "Membership", true)
	if !handled || !ok {
		return unsupported(Reason{Category: ReasonUnrepresentedEndpoint, Detail: "owned membership elements are unavailable"})
	}
	if len(memberships.Values) == 0 {
		if _, reference := element.Node.(*ast.FeatureReference); reference {
			return unsupported(Reason{Category: ReasonUnresolvedReference, Detail: "feature reference has no resolved owned membership"})
		}
		return nullValue(), true, true
	}
	for _, value := range memberships.Values {
		if value.Kind != MembershipValue {
			return unsupported(Reason{Category: ReasonUnrepresentedElement, Detail: "owned membership is not a Membership"})
		}
		membership := MembershipElement(value.Membership)
		isParameter, known := e.isMetaclass(membership, "ParameterMembership")
		if !known {
			return unsupported(Reason{Category: ReasonUnrepresentedElement, Detail: "owned membership metaclass is unavailable"})
		}
		if isParameter {
			continue
		}
		members, ok := e.structureMembershipMembers(membership)
		if !ok {
			detail := "owned membership member is unresolved"
			if id := e.structureIdentityLabel(membership); id != "" {
				detail += ": " + id
			}
			return unsupported(Reason{Category: ReasonUnresolvedReference, Detail: detail})
		}
		if len(members) == 0 {
			return unsupported(Reason{Category: ReasonUnrepresentedEndpoint, Detail: "owned membership has no member"})
		}
		for _, member := range members {
			if sameStructureElement(member, element, e.options.Structure) {
				return unsupported(Reason{Category: ReasonNotApplicable, Detail: "owned membership resolves to the expression itself"})
			}
		}
		isFeature, known := e.isMetaclass(members[0], "Feature")
		if !known {
			return unsupported(Reason{Category: ReasonUnrepresentedElement, Detail: "owned membership member metaclass is unavailable"})
		}
		if !isFeature {
			return unsupported(Reason{Category: ReasonUnrepresentedEndpoint, Detail: "first non-parameter owned member is not a Feature"})
		}
		return elementValue(members[0]), true, true
	}
	return nullValue(), true, true
}

// structureOwnerAs derives a property that subsets Element::owner and redefines annotatedElement:
// Documentation::documentedElement and TextualRepresentation::representedElement (KerML 8.3.2.3.5, 8.3.2.3.6).
func (e *Evaluator) structureOwnerAs(element Element, class, name string) (Value, bool, bool) {
	owner, handled, ok := e.structureOwner(element)
	if !handled || !ok {
		e.recordUnsupportedReason(element, class, name,
			Reason{Category: ReasonUnrepresentedEndpoint, Detail: class + "::" + name + " has no represented owner"})
		return Value{}, true, false
	}
	return owner, true, true
}

// structureMetadataAccessReferencedElement derives MetadataAccessExpression::referencedElement
// (KerML 1.1 §8.3.4.8.15): the first non-FeatureMembership owned membership's memberElement.
func (e *Evaluator) structureMetadataAccessReferencedElement(element Element) (Value, bool, bool) {
	unsupported := func(reason Reason) (Value, bool, bool) {
		e.recordUnsupportedReason(element, "MetadataAccessExpression", "referencedElement", reason)
		return Value{}, true, false
	}
	memberships, handled, ok := e.structureOwnedFilter(element, "Membership", true)
	if !handled || !ok {
		return unsupported(Reason{Category: ReasonUnrepresentedEndpoint, Detail: "owned membership elements are unavailable"})
	}
	for _, value := range memberships.Values {
		if value.Kind != MembershipValue {
			return unsupported(Reason{Category: ReasonUnrepresentedElement, Detail: "owned membership is not a Membership"})
		}
		membership := MembershipElement(value.Membership)
		isFeatureMembership, known := e.isMetaclass(membership, "FeatureMembership")
		if !known {
			return unsupported(Reason{Category: ReasonUnrepresentedElement, Detail: "owned membership metaclass is unavailable"})
		}
		if isFeatureMembership {
			continue
		}
		members, ok := e.structureMembershipMembers(membership)
		if !ok {
			return unsupported(Reason{Category: ReasonUnresolvedReference, Detail: "owned membership member is unresolved"})
		}
		if len(members) == 0 {
			return unsupported(Reason{Category: ReasonUnrepresentedEndpoint, Detail: "owned membership has no member"})
		}
		return elementValue(members[0]), true, true
	}
	return nullValue(), true, true
}

// structureConnectorRelatedFeatures derives Connector::relatedFeature: the features the ends reference, in end order,
// short of an end whose reference names nothing (KerML 8.3.4.5.3).
func (e *Evaluator) structureConnectorRelatedFeatures(element Element) (Value, bool, bool) {
	byEnd, handled, ok := e.structureConnectorEndReferences(element)
	if !handled || !ok {
		return Value{}, handled, ok
	}
	return sequence(slices.Concat(byEnd...)...), true, true
}

// structureConnectorEndReferences is the features each end of the connector references, in end order: none for an end
// whose reference names nothing, so the ends after it keep their position. An end written with no reference has no entry.
func (e *Evaluator) structureConnectorEndReferences(element Element) ([][]Value, bool, bool) {
	unsupported := func(reason Reason) ([][]Value, bool, bool) {
		e.recordUnsupportedReason(element, "Connector", "relatedFeature", reason)
		return nil, true, false
	}
	ends, handled, ok := e.structureOwnedEndFeatures(element)
	if !handled || !ok {
		return unsupported(Reason{
			Category: ReasonMissingStructure,
			Detail:   "Connector::relatedFeature effective end features are unavailable",
		})
	}
	if len(ends.Values) == 0 {
		return unsupported(Reason{
			Category: ReasonMissingStructure,
			Detail:   "Connector::relatedFeature has no owned end features",
		})
	}
	var byEnd [][]Value
	for _, end := range ends.Values {
		if end.Kind != ElementValue {
			return unsupported(Reason{
				Category: ReasonUnrepresentedElement,
				Detail:   "Connector::relatedFeature end feature is not represented as an Element",
			})
		}
		references, handled, ok := e.structureOwnedFilter(end.Element, "ReferenceSubsetting", false)
		if !handled || !ok {
			return unsupported(Reason{
				Category: ReasonMissingStructure,
				Detail:   "Connector::relatedFeature end ReferenceSubsetting relationships are unavailable",
			})
		}
		if len(references.Values) == 0 {
			implied, found := e.structureImpliedEndReference(end.Element)
			minted, unresolved, _ := e.structureMintedSuccessionEnd(end.Element)
			switch {
			case found:
				byEnd = append(byEnd, []Value{implied})
			case unresolved:
				// A name resolving to nothing holds its position: the end after it stays the target.
				byEnd = append(byEnd, nil)
			case minted:
				return unsupported(unrepresentedConnectorEnd())
			}
			continue
		}
		referenced, failure := e.structureEndReferenced(end.Element, references.Values)
		if failure != nil {
			return unsupported(*failure)
		}
		byEnd = append(byEnd, referenced)
	}
	return byEnd, true, true
}

// unrepresentedConnectorEnd is why a connector is unanswered when an end is attached to a
// member no element stands for: the end references a feature, not nothing.
func unrepresentedConnectorEnd() Reason {
	return Reason{
		Category: ReasonUnrepresentedEndpoint,
		Detail:   "Connector::relatedFeature end references a member no element stands for",
	}
}

// structureEndReferenced lists the features the ReferenceSubsetting relationships of a
// connector's end name; failure is why they are unavailable.
func (e *Evaluator) structureEndReferenced(end Element, references []Value) (referenced []Value, failure *Reason) {
	for _, reference := range references {
		if reference.Kind != ElementValue {
			return nil, &Reason{
				Category: ReasonUnrepresentedElement,
				Detail:   "Connector::relatedFeature ReferenceSubsetting is not represented as an Element",
			}
		}
		// An end whose reference names nothing relates nothing; the other ends still do.
		if e.hasUnresolvedRelatedElement(reference.Element, "referencedFeature") {
			if _, _, unrepresented := e.structureMintedSuccessionEnd(end); unrepresented {
				reason := unrepresentedConnectorEnd()
				return nil, &reason
			}
			continue
		}
		targets, ok := e.relationshipEndpoints(reference.Element, "referencedFeature")
		if !ok {
			return nil, &Reason{
				Category: ReasonUnrepresentedEndpoint,
				Detail:   "Connector::relatedFeature ReferenceSubsetting target is unavailable",
			}
		}
		filtered, ok := e.structureFilterValues(targets, "Feature")
		if !ok {
			return nil, &Reason{
				Category: ReasonUnrepresentedElement,
				Detail:   "Connector::relatedFeature target metaclass is unavailable",
			}
		}
		referenced = append(referenced, filtered...)
	}
	return referenced, nil
}

// structureImpliedEndReference is the feature a succession's minted end references without owning the subsetting
// (EndReferencedFeature).
func (e *Evaluator) structureImpliedEndReference(end Element) (Value, bool) {
	sym, ok := e.structureSymbolOf(end)
	if !ok || e.model == nil {
		return Value{}, false
	}
	if _, minted := symbols.ImpliedConnectorEndIndex(sym); !minted {
		return Value{}, false
	}
	structure, ok := e.options.Structure.(symbolBackedStructure)
	if !ok {
		return Value{}, false
	}
	target := e.model.EndReferencedFeature(sym)
	if target == nil {
		return Value{}, false
	}
	return Value{Kind: ElementValue, Element: structure.ElementFor(target), Success: true}, true
}

// structureMintedSuccessionEnd reports an end a succession mints for itself: whether it is written as a name that
// resolves to nothing, or attached to a member no element stands for.
func (e *Evaluator) structureMintedSuccessionEnd(end Element) (minted, unresolved, unrepresented bool) {
	sym, ok := e.structureSymbolOf(end)
	if !ok || e.model == nil {
		return false, false, false
	}
	if _, minted = symbols.ImpliedSuccessionEndIndex(sym); !minted {
		return false, false, false
	}
	return true, e.model.SuccessionEndUnresolved(sym), e.model.SuccessionEndUnrepresented(sym)
}

// structureConnectorEndpoint derives sourceFeature as the feature the first end references and targetFeature as those
// the later ends do: an end referencing nothing leaves its own position unanswered and the others where they are.
func (e *Evaluator) structureConnectorEndpoint(element Element, endpoint string) (Value, bool, bool) {
	property := "targetFeature"
	if endpoint == "source" {
		property = "sourceFeature"
	}
	byEnd, handled, ok := e.structureConnectorEndReferences(element)
	if !handled || !ok {
		e.recordUnsupportedReason(element, "Connector", property, Reason{
			Category: ReasonUnresolvedReference,
			Detail:   "connector related features are unresolved",
		})
		return Value{}, true, false
	}
	if endpoint == "source" {
		if len(byEnd) == 0 || len(byEnd[0]) == 0 {
			return nullValue(), true, true
		}
		return byEnd[0][0], true, true
	}
	if len(byEnd) < 2 {
		return sequence(), true, true
	}
	// A connector's target is a unique list where relatedFeature keeps repeats (KerML 8.3.2.1):
	// `connect (a, b, b)` targets b once, as the semantic model and the pilot answer.
	seen := make(map[Element]bool)
	targets := []Value{}
	for _, value := range slices.Concat(byEnd[1:]...) {
		if seen[value.Element] {
			continue
		}
		seen[value.Element] = true
		targets = append(targets, value)
	}
	return sequence(targets...), true, true
}

func relationshipEndpointRange(class, property string) string {
	switch class {
	case "Specialization":
		if oneOf(property, "source", "target", "specific", "special", "general") {
			return "Type"
		}
	case "FeatureTyping":
		if oneOf(property, "source", "typedFeature") {
			return "Feature"
		}
		if oneOf(property, "target", "type") {
			return "Type"
		}
	case "Subsetting":
		if oneOf(property, "source", "subsettingFeature", "target", "subsettedFeature") {
			return "Feature"
		}
	case "Redefinition":
		if oneOf(property, "source", "redefiningFeature", "target", "redefinedFeature") {
			return "Feature"
		}
	case "Membership":
		if oneOf(property, "source", "membershipOwningNamespace") {
			return "Namespace"
		}
	case "Import":
		if oneOf(property, "source", "importOwningNamespace") {
			return "Namespace"
		}
	case "FeatureValue":
		if oneOf(property, "source", "featureWithValue") {
			return "Feature"
		}
		if oneOf(property, "target", "value") {
			return "Expression"
		}
	case "Annotation":
		if oneOf(property, "source", "annotatingElement", "owningAnnotatingElement", "ownedAnnotatingElement") {
			return "AnnotatingElement"
		}
		if oneOf(property, "target", "annotatedElement") {
			return "Element"
		}
	case "Conjugation":
		return "Type"
	case "Disjoining":
		return "Type"
	case "Differencing":
		return "Type"
	case "Intersecting":
		return "Type"
	case "Unioning":
		return "Type"
	case "TypeFeaturing":
		if oneOf(property, "source", "featureOfType", "owningFeatureOfType") {
			return "Feature"
		}
		if oneOf(property, "target", "featuringType") {
			return "Type"
		}
	case "Connector":
		if oneOf(property, "source", "sourceFeature", "target", "targetFeature", "relatedElement") {
			return "Feature"
		}
	case "CrossSubsetting":
		return "Feature"
	case "FeatureChaining":
		return "Feature"
	case "FeatureInverting":
		return "Feature"
	case "Subclassification":
		return "Classifier"
	}
	return ""
}

func oneOf(value string, candidates ...string) bool {
	for _, candidate := range candidates {
		if value == candidate {
			return true
		}
	}
	return false
}

func (e *Evaluator) structureRelationshipOwner(element Element, expected string) (Value, bool, bool) {
	owner, present, known := e.options.Structure.OwningRelatedElement(element)
	if !known {
		return Value{}, true, false
	}
	if !present {
		return nullValue(), true, true
	}
	if expected != "" {
		matches, known := e.isMetaclass(owner, expected)
		if !known {
			return Value{}, true, false
		}
		if !matches {
			return nullValue(), true, true
		}
	}
	return elementValue(owner), true, true
}

// structureConjugatedPortTypingTarget is the ConjugatedPortDefinition a ConjugatedPortTyping
// types its feature by: its target (SysML v2 8.3.12.3, conjugatedPortDefinition redefines type).
func (e *Evaluator) structureConjugatedPortTypingTarget(element Element) (Value, bool, bool) {
	targets, ok := e.relationshipEndpoints(element, "conjugatedPortDefinition")
	if !ok {
		return Value{}, true, false
	}
	filtered, ok := e.structureFilterValues(targets, "ConjugatedPortDefinition")
	if !ok {
		return Value{}, true, false
	}
	return structurePropertyCardinality(filtered, true)
}

func (e *Evaluator) relationshipEndpoints(element Element, property string) ([]Value, bool) {
	actual, known := e.options.Structure.Metaclass(element)
	if !known {
		return nil, false
	}
	if e.hasUnresolvedRelatedElement(element, property) {
		return nil, false
	}
	if (actual == "FeatureValue" || e.options.Structure.Specializes(actual, "FeatureValue")) && property == "value" {
		members, ok := e.structureMembershipMembers(element)
		if !ok || len(members) != 1 {
			return nil, false
		}
		return []Value{elementValue(members[0])}, true
	}
	isConnector := e.options.Structure.Specializes(actual, "Connector")
	if isConnector && oneOf(property, "source", "target", "relatedElement", "sourceFeature", "targetFeature", "relatedFeature") {
		if property == "target" || property == "targetFeature" {
			value, handled, ok := e.structureConnectorEndpoint(element, "target")
			return value.Values, handled && ok
		}
		if property == "source" || property == "sourceFeature" {
			value, handled, ok := e.structureConnectorEndpoint(element, "source")
			if value.Kind == ElementValue {
				// The source end is one feature; the target ends are a sequence.
				return []Value{value}, handled && ok
			}
			return value.Values, handled && ok
		}
		value, handled, ok := e.structureConnectorRelatedFeatures(element)
		return value.Values, handled && ok
	}
	if property == "relatedElement" {
		source, sourceOK := e.relationshipEndpoints(element, "source")
		target, targetOK := e.relationshipEndpoints(element, "target")
		if !sourceOK || !targetOK {
			return nil, false
		}
		return sequence(append(source, target...)...).Values, true
	}
	if related, ok := e.options.Structure.RelatedElements(element, property); ok && len(related) > 0 {
		values := make([]Value, 0, len(related))
		for _, target := range related {
			values = append(values, elementValue(target))
		}
		return values, true
	}
	if e.hasStatedRelatedElement(element, property) {
		return nil, false
	}
	endpoint := ""
	setEndpoint := func(name string) {
		endpoint = name
	}
	specializes := func(expected string) bool {
		return actual == expected || e.options.Structure.Specializes(actual, expected)
	}
	switch {
	case specializes("Subclassification"):
		if property == "source" || property == "subclassifier" {
			setEndpoint("owning")
		} else if property == "target" || property == "superclassifier" {
			setEndpoint("owned")
		}
	case specializes("FeatureTyping"):
		if property == "source" || property == "typedFeature" {
			setEndpoint("owning")
		} else if property == "target" || property == "type" {
			setEndpoint("owned")
		}
	case specializes("ReferenceSubsetting"):
		if property == "source" || property == "referencingFeature" {
			setEndpoint("owning")
		} else if property == "target" || property == "referencedFeature" || property == "subsettedFeature" {
			setEndpoint("owned")
		}
	case specializes("Redefinition"):
		if property == "source" || property == "redefiningFeature" {
			setEndpoint("owning")
		} else if property == "target" || property == "redefinedFeature" {
			setEndpoint("owned")
		}
	case specializes("TypeFeaturing"):
		if property == "source" || property == "featureOfType" || property == "owningFeatureOfType" {
			setEndpoint("owning")
		} else if property == "target" || property == "featuringType" {
			setEndpoint("owned")
		}
	case specializes("FeatureChaining"):
		if property == "source" || property == "featureChained" {
			setEndpoint("owning")
		} else if property == "target" || property == "chainingFeature" {
			setEndpoint("chainingFeature")
		}
	case specializes("CrossSubsetting"):
		if property == "source" || property == "crossingFeature" {
			setEndpoint("owning")
		} else if property == "target" || property == "crossedFeature" {
			setEndpoint("owned")
		}
	case specializes("FeatureInverting"):
		if property == "source" || property == "featureInverted" {
			setEndpoint("owning")
		} else if property == "target" || property == "invertingFeature" {
			setEndpoint("owned")
		}
	case specializes("Subsetting"):
		if property == "source" || property == "subsettingFeature" {
			setEndpoint("owning")
		} else if property == "target" || property == "subsettedFeature" {
			setEndpoint("owned")
		}
	case specializes("Specialization"):
		if property == "source" || property == "specific" || property == "special" {
			setEndpoint("owning")
		} else if property == "target" || property == "general" {
			setEndpoint("owned")
		} else if property == "referencingFeature" {
			setEndpoint("owning")
		}
	case specializes("Membership"):
		if property == "source" || property == "membershipOwningNamespace" {
			setEndpoint("owning")
		} else if property == "target" || property == "memberElement" {
			setEndpoint("owned")
		}
	case specializes("Import"):
		if property == "source" || property == "importOwningNamespace" {
			setEndpoint("owning")
		} else if property == "target" || property == "importedElement" {
			setEndpoint("importedElement")
		}
	case specializes("FeatureValue"):
		if property == "source" || property == "featureWithValue" ||
			property == "membershipOwningNamespace" {
			setEndpoint("owning")
		} else if property == "target" || property == "value" {
			setEndpoint("owned")
		}
	case specializes("Annotation"):
		if property == "source" || property == "annotatingElement" ||
			property == "owningAnnotatingElement" || property == "ownedAnnotatingElement" {
			setEndpoint("owning")
		} else if property == "target" || property == "annotatedElement" {
			setEndpoint("owned")
		}
	case specializes("Dependency"):
		if property == "source" || property == "client" {
			setEndpoint("owning")
		} else if property == "target" || property == "supplier" {
			setEndpoint("owned")
		}
	case specializes("Conjugation"):
		if property == "source" || property == "conjugatedType" {
			setEndpoint("owning")
		} else if property == "target" || property == "originalType" {
			setEndpoint("owned")
		}
	case specializes("Disjoining"):
		if property == "source" || property == "typeDisjoined" {
			setEndpoint("owning")
		} else if property == "target" || property == "disjoiningType" {
			setEndpoint("owned")
		}
	case specializes("Differencing"):
		if property == "source" || property == "typeDifferenced" {
			setEndpoint("owning")
		} else if property == "target" || property == "differencingType" {
			setEndpoint("owned")
		}
	case specializes("Intersecting"):
		if property == "source" || property == "typeIntersected" {
			setEndpoint("owning")
		} else if property == "target" || property == "intersectingType" {
			setEndpoint("owned")
		}
	case specializes("Unioning"):
		if property == "source" || property == "typeUnioned" {
			setEndpoint("owning")
		} else if property == "target" || property == "unioningType" {
			setEndpoint("owned")
		}
	case specializes("Connector"):
		if property == "source" || property == "sourceFeature" {
			setEndpoint("sourceFeature")
		} else if property == "target" || property == "targetFeature" {
			setEndpoint("targetFeature")
		}
	default:
		if property == "source" {
			setEndpoint("owning")
		} else if property == "target" {
			setEndpoint("owned")
		}
	}
	if endpoint == "" && property == "specific" && specializes("Specialization") {
		setEndpoint("owning")
	}
	if endpoint == "" && property == "general" && specializes("Specialization") {
		setEndpoint("owned")
	}
	if endpoint == "" {
		return nil, false
	}
	if endpoint == "chainingFeature" {
		related, known := e.options.Structure.RelatedElements(element, "chainingFeature")
		if !known {
			return nil, false
		}
		values := make([]Value, 0, len(related))
		for _, target := range related {
			values = append(values, elementValue(target))
		}
		return values, true
	}
	if endpoint == "owning" {
		alias := property
		if property == "source" || property == "specific" {
			alias = e.relationshipEndpointAlias(actual, endpoint)
		}
		if specializes("Dependency") {
			// A dependency's source is its clients (KerML 8.3.2.2.2), whichever element owns it.
			if clients, stated := e.options.Structure.RelatedElements(element, alias); stated && len(clients) > 0 {
				values := make([]Value, 0, len(clients))
				for _, client := range clients {
					values = append(values, elementValue(client))
				}
				return values, true
			}
		}
		owner, present, known := e.options.Structure.OwningRelatedElement(element)
		if !known {
			related, known := e.options.Structure.RelatedElements(element, alias)
			if !known {
				return nil, false
			}
			values := make([]Value, 0, len(related))
			for _, target := range related {
				values = append(values, elementValue(target))
			}
			return values, true
		}
		if present {
			return []Value{elementValue(owner)}, true
		}
		related, relatedKnown := e.options.Structure.RelatedElements(element, alias)
		if relatedKnown && len(related) > 0 {
			values := make([]Value, 0, len(related))
			for _, target := range related {
				values = append(values, elementValue(target))
			}
			return values, true
		}
		return []Value{}, true
	}
	if endpoint == "owned" {
		alias := property
		if property == "target" || property == "general" {
			alias = e.relationshipEndpointAlias(actual, endpoint)
		}
		related, ok := e.options.Structure.OwnedRelatedElements(element)
		if endpoints, aliasKnown := e.options.Structure.RelatedElements(element, alias); aliasKnown && len(endpoints) > 0 {
			related, ok = endpoints, true
		}
		if !ok {
			return nil, false
		}
		if len(related) == 0 {
			if relationship, isRelationship := element.Node.(*ast.Relationship); isRelationship &&
				relationship != nil && relationship.Target != nil {
				return nil, false
			}
		}
		values := make([]Value, 0, len(related))
		for _, target := range related {
			values = append(values, elementValue(target))
		}
		return values, true
	}
	if endpoint == "importedElement" {
		if property == "target" {
			// An import's target is the namespace or membership it imports (KerML 8.3.2.4.4, 8.3.2.4.6).
			end := e.relationshipEndpointAlias(actual, "owned")
			if imported, stated := e.options.Structure.RelatedElements(element, end); stated && len(imported) > 0 {
				values := make([]Value, 0, len(imported))
				for _, target := range imported {
					values = append(values, elementValue(target))
				}
				return values, true
			}
		}
		related, ok := e.options.Structure.RelatedElements(element, endpoint)
		if ok {
			values := make([]Value, 0, len(related))
			for _, target := range related {
				values = append(values, elementValue(target))
			}
			return values, true
		}
		if imp, ok := element.Node.(*ast.Import); ok && imp != nil && element.Container != nil && element.Container.Scope != nil && e.resolver != nil {
			target, ok := e.resolver.ImportTarget(element.Container.Scope, imp)
			if !ok || target == nil {
				return nil, false
			}
			return []Value{elementValue(ElementOf(target))}, true
		}
	}
	related, ok := e.options.Structure.RelatedElements(element, endpoint)
	if (!ok || len(related) == 0) &&
		oneOf(endpoint, "featureChained", "referencingFeature", "crossingFeature", "redefiningFeature", "featureOfType") {
		owner, present, known := e.options.Structure.OwningRelatedElement(element)
		if !known {
			return nil, false
		}
		if present {
			return []Value{elementValue(owner)}, true
		}
	}
	if !ok && endpoint == "referencingFeature" {
		related, ok = e.options.Structure.RelatedElements(element, "subsettingFeature")
	}
	if !ok && endpoint == "value" {
		related, ok = e.options.Structure.OwnedRelatedElements(element)
	}
	if !ok {
		return nil, false
	}
	values := make([]Value, 0, len(related))
	for _, target := range related {
		values = append(values, elementValue(target))
	}
	return values, true
}

func (e *Evaluator) relationshipEndpointAlias(actual, endpoint string) string {
	type endpointNames struct {
		class  string
		owning string
		owned  string
	}
	names := []endpointNames{
		{class: "NamespaceImport", owning: "importOwningNamespace", owned: "importedNamespace"},
		{class: "MembershipImport", owning: "importOwningNamespace", owned: "importedMembership"},
		{class: "ReferenceSubsetting", owning: "referencingFeature", owned: "referencedFeature"},
		{class: "Redefinition", owning: "redefiningFeature", owned: "redefinedFeature"},
		{class: "FeatureTyping", owning: "typedFeature", owned: "type"},
		{class: "CrossSubsetting", owning: "crossingFeature", owned: "crossedFeature"},
		{class: "FeatureInverting", owning: "featureInverted", owned: "invertingFeature"},
		{class: "FeatureChaining", owning: "featureChained", owned: "chainingFeature"},
		{class: "Subsetting", owning: "subsettingFeature", owned: "subsettedFeature"},
		{class: "Subclassification", owning: "subclassifier", owned: "superclassifier"},
		{class: "Specialization", owning: "specific", owned: "general"},
		{class: "Membership", owning: "membershipOwningNamespace", owned: "memberElement"},
		{class: "FeatureValue", owning: "featureWithValue", owned: "value"},
		{class: "Annotation", owning: "annotatingElement", owned: "annotatedElement"},
		{class: "Import", owning: "importOwningNamespace", owned: "importedElement"},
		{class: "Dependency", owning: "client", owned: "supplier"},
		{class: "Conjugation", owning: "conjugatedType", owned: "originalType"},
		{class: "Disjoining", owning: "typeDisjoined", owned: "disjoiningType"},
		{class: "Differencing", owning: "typeDifferenced", owned: "differencingType"},
		{class: "Intersecting", owning: "typeIntersected", owned: "intersectingType"},
		{class: "Unioning", owning: "typeUnioned", owned: "unioningType"},
		{class: "TypeFeaturing", owning: "featureOfType", owned: "featuringType"},
		{class: "Connector", owning: "sourceFeature", owned: "targetFeature"},
	}
	for _, candidate := range names {
		if actual != candidate.class && !e.options.Structure.Specializes(actual, candidate.class) {
			continue
		}
		if endpoint == "owning" {
			return candidate.owning
		}
		if endpoint == "owned" {
			return candidate.owned
		}
	}
	if endpoint == "owning" {
		return "source"
	}
	if endpoint == "owned" {
		return "target"
	}
	return endpoint
}

func (e *Evaluator) structureTypedRelatedValues(element Element, property, expected string, single bool) (Value, bool, bool) {
	values, ok := e.structureRelatedElements(element, property)
	if !ok {
		return Value{}, true, false
	}
	return e.structureFilterRelated(values, expected, single)
}

func (e *Evaluator) structureResultFeatures(element Element, class, property string) (Value, bool, bool) {
	memberships, handled, ok := e.structureOwnedFilter(element, "ReturnParameterMembership", true)
	if !handled || !ok {
		e.recordUnsupportedReason(
			element, class, property,
			Reason{
				Category: ReasonUnrepresentedEndpoint,
				Detail:   class + "::" + property + " return-parameter memberships are unavailable",
			},
		)
		return Value{}, true, false
	}
	var features []Value
	for _, value := range memberships.Values {
		if value.Kind != MembershipValue {
			e.recordUnsupportedReason(
				element, class, property,
				Reason{
					Category: ReasonUnrepresentedEndpoint,
					Detail:   class + "::" + property + " return parameter is not a membership",
				},
			)
			return Value{}, true, false
		}
		members, ok := e.structureMembershipMembers(MembershipElement(value.Membership))
		if !ok {
			e.recordUnsupportedReason(
				element, class, property,
				Reason{
					Category: ReasonUnresolvedReference,
					Detail:   class + "::" + property + " return parameter member is unresolved",
				},
			)
			return Value{}, true, false
		}
		filtered, ok := e.structureFilterElements(members, "Feature")
		if !ok {
			e.recordUnsupportedReason(
				element, class, property,
				Reason{
					Category: ReasonUnrepresentedElement,
					Detail:   class + "::" + property + " return parameter member is not a Feature",
				},
			)
			return Value{}, true, false
		}
		features = append(features, filtered...)
	}
	if len(features) == 0 {
		outputs, handled, ok := e.structureDirectedFeatures(element, "output")
		if !handled || !ok {
			e.recordUnsupportedReason(
				element, class, property,
				Reason{Category: ReasonDependsOnUnsupported, Dependency: "Type::output"},
			)
			return Value{}, true, false
		}
		features = outputs.Values
	}
	if len(features) == 0 {
		e.recordUnsupportedReason(
			element, class, property,
			Reason{
				Category: ReasonIncompleteStructure,
				Detail:   class + "::" + property + " has no represented return parameter or output Feature",
			},
		)
		return Value{}, true, false
	}
	return structurePropertyCardinality(features, true)
}

func (e *Evaluator) structureMultiplicityBounds(element Element, property string) (Value, bool, bool) {
	members, handled, ok := e.structureOwnedMembers(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	var expressions []Value
	for _, member := range members.Values {
		if member.Kind != ElementValue {
			continue
		}
		isExpression, known := e.isMetaclass(member.Element, "Expression")
		if !known {
			return Value{}, true, false
		}
		if isExpression {
			expressions = append(expressions, member)
		}
	}
	var lower, upper Value
	if len(expressions) >= 2 {
		lower = expressions[0]
	}
	if len(expressions) == 1 {
		upper = expressions[0]
	} else if len(expressions) >= 2 {
		upper = expressions[1]
	}
	switch property {
	case "lowerBound":
		if lower.Kind == 0 {
			return nullValue(), true, true
		}
		return lower, true, true
	case "upperBound":
		if upper.Kind == 0 {
			return nullValue(), true, true
		}
		return upper, true, true
	case "bound":
		values := make([]Value, 0, 2)
		if lower.Kind != 0 {
			values = append(values, lower)
		}
		if upper.Kind != 0 {
			values = append(values, upper)
		}
		return sequence(values...), true, true
	default:
		return Value{}, true, false
	}
}

func (e *Evaluator) structureInvocationArguments(element Element) (Value, bool, bool) {
	constructor, known := e.isMetaclass(element, "ConstructorExpression")
	if !known {
		return Value{}, true, false
	}
	// A feature chain instantiates the feature it chains to, not a function: its one argument is
	// the source its owned input parameter values (KerML 8.3.4.8.5 FeatureChainExpression).
	chain, known := e.isMetaclass(element, "FeatureChainExpression")
	if !known {
		return Value{}, true, false
	}
	if chain {
		return e.structureInputValues(element)
	}
	instantiatedType, ok := e.Property(element, "InstantiationExpression", "instantiatedType")
	if !ok || instantiatedType.Kind != ElementValue {
		if constructor {
			return Value{}, true, false
		}
		// With no type to bind formals against, the arguments are the values of
		// the owned input parameters in order (KerML 8.3.4.8.4 InvocationExpression::argument).
		return e.structureInputValues(element)
	}
	var inputs Value
	if constructor {
		inputs, ok = e.Property(instantiatedType.Element, "Type", "feature")
	} else {
		inputs, ok = e.Property(instantiatedType.Element, "Type", "input")
	}
	if !ok || inputs.Kind != SequenceValue {
		return Value{}, true, false
	}
	argumentOwner := element
	if constructor {
		result, handled, ok := e.structureResultFeatures(element, "Expression", "result")
		if !handled || !ok || result.Kind != ElementValue {
			return Value{}, true, false
		}
		expressionFeatures, handled, ok := e.structureOwnedFeatures(element)
		if !handled || !ok {
			return Value{}, true, false
		}
		for _, feature := range expressionFeatures.Values {
			if feature.Kind != ElementValue {
				return Value{}, true, false
			}
			if !sameStructureElement(feature.Element, result.Element, e.options.Structure) {
				e.recordUnsupportedReason(
					element, "InstantiationExpression", "argument",
					Reason{
						Category: ReasonNotApplicable,
						Detail:   "ConstructorExpression owns non-result features; KerML requires its owned features to be the result",
					},
				)
				return Value{}, true, false
			}
		}
		argumentOwner = result.Element
	}
	ownedFeatures, handled, ok := e.structureOwnedFeatures(argumentOwner)
	if !handled || !ok {
		return Value{}, true, false
	}
	actualFeatures := ownedFeatures.Values
	if !constructor {
		actualFeatures, ok = e.structureOperatorInputs(argumentOwner, actualFeatures)
		if !ok {
			return Value{}, true, false
		}
	}
	formalInputs := inputs.Values
	if constructor {
		formalInputs, ok = e.structurePublicFeatures(formalInputs)
		if !ok {
			return Value{}, true, false
		}
	}
	if len(actualFeatures) > len(formalInputs) {
		// The structure states an n-ary operator (a sequence `a, b, c`) as one expression over
		// the binary library function, so its arguments are its input values in order.
		if _, stated := e.statedOperator(element); stated && !constructor {
			return e.structureInputValues(element)
		}
		return Value{}, true, false
	}

	explicit := make([][]Element, len(actualFeatures))
	hasExplicit := false
	hasPositional := false
	for index, feature := range actualFeatures {
		if feature.Kind != ElementValue {
			return Value{}, true, false
		}
		redefinitions, handled, ok := e.structureOwnedFilter(feature.Element, "Redefinition", false)
		if !handled || !ok {
			return Value{}, true, false
		}
		for _, redefinition := range redefinitions.Values {
			if redefinition.Kind != ElementValue {
				return Value{}, true, false
			}
			targets, ok := e.relationshipEndpoints(redefinition.Element, "redefinedFeature")
			if !ok || len(targets) == 0 {
				return Value{}, true, false
			}
			for _, target := range targets {
				if target.Kind != ElementValue {
					return Value{}, true, false
				}
				// A library formal is compared through its symbol, as the formal inputs spell it.
				formal := target.Element
				if symbol := e.structureElementSymbol(formal); symbol != nil {
					formal = ElementOf(symbol)
				}
				explicit[index] = append(explicit[index], formal)
			}
		}
		if len(explicit[index]) != 0 {
			hasExplicit = true
		} else {
			hasPositional = true
		}
	}
	if hasExplicit && hasPositional {
		return Value{}, true, false
	}

	bound := make([]int, len(formalInputs))
	featureValues := make([][]Value, len(formalInputs))
	for index, feature := range actualFeatures {
		formalIndex := index
		if len(explicit[index]) != 0 {
			if len(explicit[index]) != 1 {
				return Value{}, true, false
			}
			formalIndex = -1
			for candidate, input := range formalInputs {
				if input.Kind != ElementValue {
					return Value{}, true, false
				}
				if e.sameDeclaredElement(explicit[index][0], input.Element) {
					formalIndex = candidate
					break
				}
			}
			if formalIndex < 0 {
				return Value{}, true, false
			}
		}
		if formalIndex >= len(formalInputs) {
			return Value{}, true, false
		}
		bound[formalIndex]++
		if bound[formalIndex] > 1 {
			return Value{}, true, false
		}
		values, ok := e.structureFeatureValueExpressions(feature.Element)
		if !ok {
			return Value{}, true, false
		}
		featureValues[formalIndex] = append(featureValues[formalIndex], values...)
	}
	var arguments []Value
	for _, values := range featureValues {
		arguments = append(arguments, values...)
	}
	return sequence(arguments...), true, true
}

// structureInputValues are the value Expressions of element's owned input
// features, in feature order.
func (e *Evaluator) structureInputValues(element Element) (Value, bool, bool) {
	ownedFeatures, handled, ok := e.structureOwnedFeatures(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	inputs, ok := e.structureOperatorInputs(element, ownedFeatures.Values)
	if !ok {
		return Value{}, true, false
	}
	var arguments []Value
	for _, feature := range inputs {
		values, ok := e.structureFeatureValueExpressions(feature.Element)
		if !ok {
			return Value{}, true, false
		}
		arguments = append(arguments, values...)
	}
	return sequence(arguments...), true, true
}

// structureFeatureValueExpressions are the Expressions the FeatureValues of
// feature bind as its value.
func (e *Evaluator) structureFeatureValueExpressions(feature Element) ([]Value, bool) {
	valuations, handled, ok := e.structureOwnedFilter(feature, "FeatureValue", false)
	if !handled || !ok {
		return nil, false
	}
	var out []Value
	for _, valuation := range valuations.Values {
		var valuationElement Element
		switch valuation.Kind {
		case ElementValue:
			valuationElement = valuation.Element
		case MembershipValue:
			valuationElement = MembershipElement(valuation.Membership)
		default:
			return nil, false
		}
		values, ok := e.relationshipEndpoints(valuationElement, "value")
		if !ok {
			return nil, false
		}
		filtered, ok := e.structureFilterValues(values, "Expression")
		if !ok {
			return nil, false
		}
		out = append(out, filtered...)
	}
	return out, true
}

func (e *Evaluator) structurePublicFeatures(features []Value) ([]Value, bool) {
	public := make([]Value, 0, len(features))
	for _, feature := range features {
		if feature.Kind != ElementValue {
			return nil, false
		}
		if feature.Element.Symbol != nil {
			if symbols.VisibleOutside(feature.Element.Symbol.Visibility) {
				public = append(public, feature)
			}
			continue
		}
		// A library feature the structure holds without a symbol is read
		// through its owning membership's visibility.
		membership, ok := e.Property(feature.Element, "Element", "owningMembership")
		if !ok {
			return nil, false
		}
		var owning Element
		switch membership.Kind {
		case ElementValue:
			owning = membership.Element
		case MembershipValue:
			owning = MembershipElement(membership.Membership)
		default:
			return nil, false
		}
		visibility, ok := e.structureMembershipVisibility(owning)
		if !ok {
			return nil, false
		}
		if visibility.public {
			public = append(public, feature)
		}
	}
	return public, true
}

func (e *Evaluator) structureOperatorInputs(element Element, ownedFeatures []Value) ([]Value, bool) {
	inputs := make([]Value, 0, len(ownedFeatures))
	for _, feature := range ownedFeatures {
		if feature.Kind != ElementValue {
			return nil, false
		}
		direction, known := e.structureEffectiveDirection(element, feature.Element)
		if !known {
			return nil, false
		}
		if direction == ast.DirIn || direction == ast.DirInOut {
			inputs = append(inputs, feature)
		}
	}
	return inputs, true
}

func (e *Evaluator) structureFilterRelated(elements []Element, expected string, single bool) (Value, bool, bool) {
	values := make([]Value, 0, len(elements))
	for _, element := range elements {
		matches, known := e.isMetaclass(element, expected)
		if !known {
			return Value{}, true, false
		}
		if matches {
			values = append(values, elementValue(element))
		}
	}
	return structurePropertyCardinality(values, single)
}

func (e *Evaluator) structureFilterValues(values []Value, expected string) ([]Value, bool) {
	filtered := make([]Value, 0, len(values))
	for _, value := range values {
		if value.Kind != ElementValue {
			return nil, false
		}
		matches, known := e.isMetaclass(value.Element, expected)
		if !known {
			return nil, false
		}
		if matches {
			filtered = append(filtered, value)
		}
	}
	return filtered, true
}

func structurePropertyCardinality(values []Value, single bool) (Value, bool, bool) {
	if !single {
		return sequence(values...), true, true
	}
	if len(values) > 1 {
		return Value{}, true, false
	}
	if len(values) == 0 {
		return nullValue(), true, true
	}
	return values[0], true, true
}

func (e *Evaluator) structureRelatedElements(element Element, properties ...string) ([]Element, bool) {
	known := false
	for _, property := range properties {
		values, ok := e.options.Structure.RelatedElements(element, property)
		if !ok {
			continue
		}
		known = true
		if len(values) > 0 {
			return values, true
		}
	}
	return nil, known
}

func (e *Evaluator) structureMembershipMembers(membership Element) ([]Element, bool) {
	// A library member's membership stays the model's to answer, as the member itself does.
	if member := membership.Membership.Member; membership.IsMembership && member != nil &&
		e.resolver != nil && e.resolver.Index() != nil && e.resolver.Index().Library(member) {
		return []Element{ElementOf(member)}, true
	}
	if e.hasUnresolvedRelatedElement(membership, "memberElement") ||
		e.hasUnresolvedRelatedElement(membership, "ownedRelatedElement") {
		return nil, false
	}
	values, ok := e.relationshipEndpoints(membership, "memberElement")
	if !ok || len(values) == 0 {
		related, known := e.options.Structure.OwnedRelatedElements(membership)
		if !known {
			if !ok {
				return nil, false
			}
		} else {
			values = make([]Value, 0, len(related))
			for _, member := range related {
				values = append(values, elementValue(member))
			}
		}
	}
	members := make([]Element, 0, len(values))
	for _, value := range values {
		if value.Kind != ElementValue {
			return nil, false
		}
		members = append(members, value.Element)
	}
	return members, true
}

func (e *Evaluator) structureFilterElements(elements []Element, expected string) ([]Value, bool) {
	filtered := make([]Value, 0, len(elements))
	for _, element := range elements {
		if element.IsMembership {
			continue
		}
		matches, known := e.isMetaclass(element, expected)
		if !known {
			return nil, false
		}
		if matches {
			filtered = append(filtered, elementValue(element))
		}
	}
	return filtered, true
}

func structureSequence(elements []Element) Value {
	values := make([]Value, 0, len(elements))
	for _, element := range elements {
		if element.IsMembership {
			values = append(values, membershipValue(element.Membership))
		} else {
			values = append(values, elementValue(element))
		}
	}
	return sequence(values...)
}

func structureMembershipSequence(elements []Element) (Value, bool) {
	values := make([]Value, 0, len(elements))
	for _, element := range elements {
		if !element.IsMembership {
			return Value{}, false
		}
		values = append(values, membershipValue(element.Membership))
	}
	return sequence(values...), true
}

func structureSingle(elements []Element) Value {
	switch len(elements) {
	case 0:
		return nullValue()
	case 1:
		if elements[0].IsMembership {
			return membershipValue(elements[0].Membership)
		}
		return elementValue(elements[0])
	default:
		return Value{}
	}
}

func structureRelationshipValues(elements []Value, class, property string) Value {
	switch property {
	case "source", "target", "relatedElement", "ownedRelatedElement", "client", "supplier", "annotation":
		return sequence(elements...)
	case "annotatedElement":
		if class == "AnnotatingElement" {
			return sequence(elements...)
		}
	}
	if len(elements) == 0 {
		return nullValue()
	}
	if len(elements) != 1 {
		return Value{}
	}
	return elements[0]
}

// seenValues tracks the elements and memberships a sequence already holds, by their
// own keys and by their symbols; each map is allocated for capacity on its first entry.
type seenValues struct {
	capacity          int
	elements          map[ElementKey]bool
	symbols           map[symbols.ElementKey]bool
	memberships       map[MembershipKey]bool
	membershipSymbols map[symbols.ElementKey]bool
}

// repeats reports whether value repeats one seen before, recording it otherwise;
// values of other kinds never repeat.
func (seen *seenValues) repeats(value Value) bool {
	switch value.Kind {
	case ElementValue:
		return seen.repeatsElement(value.Element)
	case MembershipValue:
		return seen.repeatsMembership(value.Membership)
	default:
		return false
	}
}

func (seen *seenValues) repeatsElement(element Element) bool {
	key := element.Key()
	symbolKey := symbols.KeyOf(element.Symbol)
	if key != (ElementKey{}) && seen.elements[key] ||
		symbolKey != (symbols.ElementKey{}) && seen.symbols[symbolKey] {
		return true
	}
	if key != (ElementKey{}) {
		if seen.elements == nil {
			seen.elements = make(map[ElementKey]bool, seen.capacity)
		}
		seen.elements[key] = true
	}
	if symbolKey != (symbols.ElementKey{}) {
		if seen.symbols == nil {
			seen.symbols = make(map[symbols.ElementKey]bool, seen.capacity)
		}
		seen.symbols[symbolKey] = true
	}
	return false
}

func (seen *seenValues) repeatsMembership(membership Membership) bool {
	key := membership.Key()
	symbol := membership.Symbol
	if membership.Symbol == nil {
		symbol = membership.Member
	}
	symbolKey := symbols.KeyOf(symbol)
	if key != (MembershipKey{}) && seen.memberships[key] ||
		symbolKey != (symbols.ElementKey{}) && seen.membershipSymbols[symbolKey] {
		return true
	}
	if key != (MembershipKey{}) {
		if seen.memberships == nil {
			seen.memberships = make(map[MembershipKey]bool, seen.capacity)
		}
		seen.memberships[key] = true
	}
	if symbolKey != (symbols.ElementKey{}) {
		if seen.membershipSymbols == nil {
			seen.membershipSymbols = make(map[symbols.ElementKey]bool, seen.capacity)
		}
		seen.membershipSymbols[symbolKey] = true
	}
	return false
}

// uniqueScratch is the seen sets of one deduplication: pooled for a list of at most
// uniqueScratchLimit values, so a pooled map stays cheap to clear, else the list's own.
type uniqueScratch struct {
	seen       seenValues
	identities map[string]bool
	pooled     bool
}

const uniqueScratchLimit = 1024

var uniqueScratchPool = sync.Pool{New: func() any { return &uniqueScratch{pooled: true} }}

func borrowUniqueScratch(capacity int) *uniqueScratch {
	if capacity > uniqueScratchLimit {
		return &uniqueScratch{seen: seenValues{capacity: capacity}}
	}
	scratch := uniqueScratchPool.Get().(*uniqueScratch)
	scratch.seen.capacity = capacity
	return scratch
}

func (scratch *uniqueScratch) release() {
	if !scratch.pooled {
		return
	}
	clear(scratch.seen.elements)
	clear(scratch.seen.symbols)
	clear(scratch.seen.memberships)
	clear(scratch.seen.membershipSymbols)
	clear(scratch.identities)
	uniqueScratchPool.Put(scratch)
}

func uniqueValueSequence(values []Value) Value {
	if len(values) <= 1 {
		return sequence(slicesClone(values)...)
	}
	scratch := borrowUniqueScratch(len(values))
	defer scratch.release()
	seen := &scratch.seen
	unique := make([]Value, 0, len(values))
	for _, value := range values {
		if seen.repeats(value) {
			continue
		}
		unique = append(unique, value)
	}
	return sequence(unique...)
}

// uniqueStructureValueSequence drops the values repeating an earlier one by key, by
// symbol or by the structure's element identity, into a list of its own.
func uniqueStructureValueSequence(values []Value, structure Structure) Value {
	if len(values) <= 1 {
		return sequence(slicesClone(values)...)
	}
	return sequence(appendUniqueStructureValues(make([]Value, 0, len(values)), values, structure)...)
}

// uniqueOwnedStructureValues is uniqueStructureValueSequence over a list its caller
// built and holds alone: the list is filtered in place.
func uniqueOwnedStructureValues(values []Value, structure Structure) []Value {
	if len(values) == 0 {
		return nil
	}
	if len(values) == 1 {
		return values
	}
	return appendUniqueStructureValues(values[:0], values, structure)
}

// appendUniqueStructureValues appends the first occurrence of each value to unique,
// which may be values' own storage: a value is written no later than it is read.
func appendUniqueStructureValues(unique, values []Value, structure Structure) []Value {
	identity, _ := structure.(ElementIdentityStructure)
	scratch := borrowUniqueScratch(len(values))
	defer scratch.release()
	seen, identities := &scratch.seen, scratch.identities
	for _, value := range values {
		if seen.repeats(value) {
			continue
		}
		if identity != nil && (value.Kind == ElementValue || value.Kind == MembershipValue) {
			element := value.Element
			if value.Kind == MembershipValue {
				element = MembershipElement(value.Membership)
			}
			if key, known := identity.ElementIdentity(element); known && key != "" {
				if identities[key] {
					continue
				}
				if identities == nil {
					identities = make(map[string]bool, len(values))
					scratch.identities = identities
				}
				identities[key] = true
			}
		}
		unique = append(unique, value)
	}
	return unique
}

func structureElementKey(element Element, structure Structure) ElementKey {
	if identity, ok := structure.(ElementIdentityStructure); ok {
		if value, known := identity.ElementIdentity(element); known {
			return ElementKey{aspect: "identity:" + value, isMembership: element.IsMembership}
		}
	}
	return element.Key()
}

func sameStructureElement(left, right Element, structure Structure) bool {
	if identity, ok := structure.(ElementIdentityStructure); ok {
		leftID, leftOK := identity.ElementIdentity(left)
		rightID, rightOK := identity.ElementIdentity(right)
		if leftOK && rightOK {
			return leftID == rightID
		}
	}
	return left.Key() == right.Key()
}

// sameDeclaredElement also matches a library element the structure names by identity
// against the catalogued symbol declaring it.
func (e *Evaluator) sameDeclaredElement(left, right Element) bool {
	if sameStructureElement(left, right, e.options.Structure) {
		return true
	}
	leftSymbol := e.structureElementSymbol(left)
	return leftSymbol != nil && leftSymbol == e.structureElementSymbol(right)
}

func slicesClone(values []Value) []Value {
	return append([]Value(nil), values...)
}
