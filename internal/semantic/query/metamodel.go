package query

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

var metamodelTypeNames = map[symbols.SymbolKind]string{
	symbols.SymbolPackage: "Package", symbols.SymbolNamespace: "Namespace",
	symbols.SymbolAlias: "Membership", symbols.SymbolDependency: "Dependency",
	symbols.SymbolRelationship: "Relationship", symbols.SymbolMultiplicity: "Multiplicity",
	symbols.SymbolComment:               "Comment",
	symbols.SymbolDocumentation:         "Documentation",
	symbols.SymbolTextualRepresentation: "TextualRepresentation",
	symbols.SymbolPartDef:               "PartDefinition", symbols.SymbolAttributeDef: "AttributeDefinition",
	symbols.SymbolPartUsage: "PartUsage", symbols.SymbolAttributeUsage: "AttributeUsage", symbols.SymbolReferenceUsage: "ReferenceUsage",
	symbols.SymbolItemDef: "ItemDefinition", symbols.SymbolOccurrenceDef: "OccurrenceDefinition",
	symbols.SymbolIndividualDef: "OccurrenceDefinition", symbols.SymbolMetadataDef: "MetadataDefinition",
	symbols.SymbolMetaclass: "Metaclass", symbols.SymbolEnumerationDef: "EnumerationDefinition",
	symbols.SymbolViewDef: "ViewDefinition", symbols.SymbolViewpointDef: "ViewpointDefinition",
	symbols.SymbolRenderingDef: "RenderingDefinition", symbols.SymbolConcernDef: "ConcernDefinition",
	symbols.SymbolConnectionDef: "ConnectionDefinition", symbols.SymbolFlowDef: "FlowDefinition",
	symbols.SymbolPortDef: "PortDefinition", symbols.SymbolInterfaceDef: "InterfaceDefinition",
	symbols.SymbolAllocationDef: "AllocationDefinition", symbols.SymbolActionDef: "ActionDefinition",
	symbols.SymbolStateDef: "StateDefinition", symbols.SymbolCalcDef: "CalculationDefinition",
	symbols.SymbolConstraintDef: "ConstraintDefinition", symbols.SymbolRequirementDef: "RequirementDefinition",
	symbols.SymbolCaseDef: "CaseDefinition", symbols.SymbolAnalysisCaseDef: "AnalysisCaseDefinition",
	symbols.SymbolVerificationCaseDef: "VerificationCaseDefinition", symbols.SymbolUseCaseDef: "UseCaseDefinition",
	symbols.SymbolItemUsage: "ItemUsage", symbols.SymbolOccurrenceUsage: "OccurrenceUsage",
	symbols.SymbolIndividualUsage: "OccurrenceUsage", symbols.SymbolMetadataUsage: "MetadataUsage",
	symbols.SymbolEnumerationUsage: "EnumerationUsage", symbols.SymbolViewUsage: "ViewUsage",
	symbols.SymbolViewpointUsage: "ViewpointUsage", symbols.SymbolRenderingUsage: "RenderingUsage",
	symbols.SymbolConcernUsage: "ConcernUsage", symbols.SymbolConnectionUsage: "ConnectionUsage",
	symbols.SymbolBindingUsage:    "BindingConnectorAsUsage",
	symbols.SymbolSuccessionUsage: "SuccessionAsUsage", symbols.SymbolFlowUsage: "FlowUsage",
	symbols.SymbolSuccessionFlowUsage: "SuccessionFlowUsage",
	symbols.SymbolPortUsage:           "PortUsage", symbols.SymbolInterfaceUsage: "InterfaceUsage",
	symbols.SymbolAllocationUsage: "AllocationUsage", symbols.SymbolActionUsage: "ActionUsage",
	symbols.SymbolAcceptActionUsage: "AcceptActionUsage", symbols.SymbolAssignmentActionUsage: "AssignmentActionUsage",
	symbols.SymbolPerformActionUsage: "PerformActionUsage", symbols.SymbolIfActionUsage: "IfActionUsage",
	symbols.SymbolWhileLoopActionUsage: "WhileLoopActionUsage", symbols.SymbolForLoopActionUsage: "ForLoopActionUsage",
	symbols.SymbolTerminateActionUsage: "TerminateActionUsage", symbols.SymbolSendActionUsage: "SendActionUsage",
	symbols.SymbolStateUsage: "StateUsage", symbols.SymbolCalcUsage: "CalculationUsage",
	symbols.SymbolConstraintUsage: "ConstraintUsage", symbols.SymbolRequirementUsage: "RequirementUsage",
	symbols.SymbolCaseUsage: "CaseUsage", symbols.SymbolAnalysisCaseUsage: "AnalysisCaseUsage",
	symbols.SymbolVerificationCaseUsage: "VerificationCaseUsage", symbols.SymbolUseCaseUsage: "UseCaseUsage",
	symbols.SymbolConnectorEnd:            "ReferenceUsage",
	symbols.SymbolCrossFeature:            "ReferenceUsage",
	symbols.SymbolSatisfyRequirementUsage: "SatisfyRequirementUsage",
}

var kermlTypeNames = map[ast.DefinitionKind]string{
	ast.DefClass: "Class", ast.DefStruct: "Structure", ast.DefAssoc: "Association",
	ast.DefBehavior: "Behavior", ast.DefPredicate: "Predicate",
}

var kermlUsageTypeNames = map[ast.UsageKind]string{
	ast.UsageClass: "Class", ast.UsageStruct: "Structure", ast.UsageAssoc: "Association",
	ast.UsageBehavior: "Behavior", ast.UsagePredicate: "Predicate",
	ast.UsageInteraction: "Interaction",
}

// refinedTypeNames are the metamodel type names MetamodelTypeNameOf reports beyond a kind's
// own name: a symbol kind spanning several metaclasses, or a chain Feature's KerML Feature.
var refinedTypeNames = []string{"MultiplicityRange", "Feature", "ConjugatedPortDefinition", "TransitionUsage",
	"LibraryPackage", "ExhibitStateUsage", "IncludeUseCaseUsage", "Usage"}

// MetamodelTypeNameOf returns the metamodel type name an element reports as
// @type, refining symbol kinds that span several metaclasses.
func MetamodelTypeNameOf(sym *symbols.Symbol) string {
	if sym == nil {
		return ""
	}
	// The feature a relationship's chain target denotes is a KerML Feature in either language
	// (Model.MetaclassOf), whatever kind the symbol that stands for it carries.
	if sym.Chain != nil {
		return "Feature"
	}
	// A conjugated port definition and a transition report their own metaclass (SysML 8.3.14, 8.3.16),
	// as Model.MetaclassOf derives it, not the kind's.
	if sym.IsConjugatedPortDefinition() {
		return "ConjugatedPortDefinition"
	}
	if sym.DeclaresTransition() {
		return "TransitionUsage"
	}
	if name := semantics.StatementNodeMetaclassName(sym); name != "" {
		return name
	}
	if sym.Kind == symbols.SymbolPackage && symbols.IsLibraryPackage(sym) {
		return "LibraryPackage"
	}
	if name := semantics.UsageFormMetaclassName(sym); name != "" {
		return name
	}
	switch sym.Kind {
	case symbols.SymbolMultiplicity:
		return semantics.MultiplicityMetaclassName(sym)
	case symbols.SymbolConnectorEnd:
		return semantics.ConnectorEndMetaclassName(sym)
	case symbols.SymbolKerMLType:
		switch decl := sym.Decl.(type) {
		case *ast.Definition:
			return kermlTypeNames[decl.Kind]
		case *ast.Usage:
			return kermlUsageTypeNames[decl.Kind]
		default:
			return ""
		}
	}
	return metamodelTypeNames[sym.Kind]
}

// MetamodelTypeName returns the metamodel type associated with a symbol kind.
func MetamodelTypeName(kind symbols.SymbolKind) string {
	return metamodelTypeNames[kind]
}

// IsMetamodelTypeName reports whether some element can report name as its @type.
func IsMetamodelTypeName(name string) bool {
	for _, typeName := range metamodelTypeNames {
		if typeName == name {
			return true
		}
	}
	for _, typeName := range kermlTypeNames {
		if typeName == name {
			return true
		}
	}
	for _, typeName := range kermlUsageTypeNames {
		if typeName == name {
			return true
		}
	}
	return slices.Contains(refinedTypeNames, name)
}
