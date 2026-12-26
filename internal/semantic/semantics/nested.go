package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ImplicitSubsettings returns the feature of its owning type a nested usage
// implicitly subsets (SysML v2 §8.3: a composite part in an item is one of its
// `subparts`, an action in a part one of its `ownedActions`), or nothing.
func (m *Model) ImplicitSubsettings(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil || m.resolver == nil || m.resolver.Index() == nil {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.implicitSubsettings[sym]; ok {
		return cached
	}
	m.resolver.Enter()
	out := m.computeImplicitSubsettings(sym)
	if m.resolver.Leave() {
		journal(m, m.implicitSubsettings, sym, sym.Decl)
		m.implicitSubsettings[sym] = out
	}
	return out
}

// computeImplicitSubsettings derives ImplicitSubsettings' answer: the first matching rule's feature, the
// one ownedPerformanceFQN names, `subparts` for a view's view, `suboccurrences` for a composite portion
// and `snapshots` or `timeSlices` for any portion.
func (m *Model) computeImplicitSubsettings(sym *symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	fqn := m.nestedSubsettingFQN(sym)
	// The rule names the library's feature, whatever a model namespace of its package's name declares.
	names := []string{fqn, m.ownedPerformanceFQN(sym, fqn), m.viewSubpartFQN(sym), PortionSuboccurrenceFQN(fqn), m.portionFQN(sym)}
	for _, name := range names {
		if name == "" {
			continue
		}
		if target := m.libraryElementByFQN(name); target != nil && target != sym && !slices.Contains(out, target) {
			out = append(out, target)
		}
	}
	return out
}

// fqnSuboccurrences is the library feature a nested occurrence subsets.
const fqnSuboccurrences = "Occurrences::Occurrence::suboccurrences"

// PortionSuboccurrenceFQN is `suboccurrences` beside the `timeSlices` or `snapshots` of a composite
// portion, which neither subsets (SysML 8.3.9 checkOccurrenceUsageSuboccurrenceSpecialization).
func PortionSuboccurrenceFQN(fqn string) string {
	if fqn == "Occurrences::Occurrence::timeSlices" || fqn == "Occurrences::Occurrence::snapshots" {
		return fqnSuboccurrences
	}
	return ""
}

// PortionFQN is the `snapshots` or `timeSlices` a portion usage subsets by its portionKind alone, whatever
// its kind, owner or compositeness (SysML 8.3.9 checkOccurrenceUsageSnapshotSpecialization, ...TimeSlice...).
func PortionFQN(portion ast.PortionKind) string {
	switch portion {
	case ast.PortionSnapshot:
		return "Occurrences::Occurrence::snapshots"
	case ast.PortionTimeslice:
		return "Occurrences::Occurrence::timeSlices"
	}
	return ""
}

// portionFQN is PortionFQN of a SysML occurrence usage declared a snapshot or time slice;
// portionKind is a property of OccurrenceUsage alone (SysML 8.3.9).
func (m *Model) portionFQN(sym *symbols.Symbol) string {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || usage.Portion == ast.PortionNone || !m.isSysMLUsage(sym) ||
		!m.reflectiveMetaclassConforms(sym, "OccurrenceUsage") {
		return ""
	}
	return PortionFQN(usage.Portion)
}

// viewSubpartFQN is `Items::Item::subparts` for a composite view a view owns: a part of
// an item, which the view's own referential feature does not state (SysML 8.3.11 checkPartUsageSubpartSpecialization).
func (m *Model) viewSubpartFQN(sym *symbols.Symbol) string {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || usage.Kind != ast.UsageView || usage.IsVariant || sym.OwnerScope == nil || sym.OwnerScope.Owner() == nil {
		return ""
	}
	owner, ok := nestedOwnerOf(sym.OwnerScope.Owner())
	if !ok || !ownerInViewFamily(owner) || !m.EffectiveIsComposite(sym) {
		return ""
	}
	return "Items::Item::subparts"
}

// ownedPerformanceFQN names Objects::Object::ownedPerformances for a subperformance of a step a
// structure types, an owned performance too (KerML 8.3.4.6.3 checkStepOwnedPerformanceSpecialization).
func (m *Model) ownedPerformanceFQN(sym *symbols.Symbol, fqn string) string {
	if fqn != stepFallbackFQNs[0] || sym.OwnerScope == nil || !m.conformsByName(sym.OwnerScope.Owner(), fqnObject) {
		return ""
	}
	return stepFallbackFQNs[1]
}

// nestedSubsettingFQN is the qualified name of the library feature the rules say sym implicitly
// subsets, "" when they name none; read from the declarations alone, library loaded or not.
func (m *Model) nestedSubsettingFQN(sym *symbols.Symbol) string {
	if sym != nil && sym.Expr != nil {
		return expressionNestedFQN(sym)
	}
	if sym == nil || sym.OwnerScope == nil {
		return ""
	}
	owner := sym.OwnerScope.Owner()
	if owner == nil {
		return m.loopBodyNestedFQN(sym)
	}
	if isWrittenLoopBody(sym) || isWrittenBranch(sym) {
		// The action a loop or `if` is written with is its parameter and no subaction (SysML.xtext ActionBodyParameterMember).
		return ""
	}
	switch owner.Decl.(type) {
	case *ast.Definition, *ast.Usage, *ast.SubstateMember, *ast.TransitionMember,
		*ast.SendStatement, *ast.AssignmentActionNode, *ast.AssumeMember, *ast.RequireMember:
	case *ast.SuccessionEdge:
		if !owner.DeclaresTransition() {
			return ""
		}
	default:
		return ""
	}
	if m.transitionEffect(owner) == sym {
		// checkTransitionUsageTransitionFeatureSpecialization (SysML 8.3.18.9).
		return transitionEffectFQN
	}
	u := NestedUsage{Composite: true}
	var usage *ast.Usage
	switch d := sym.Decl.(type) {
	case *ast.Usage:
		if d.IsVariant {
			return ""
		}
		usage = d
		u = nestedUsageOf(d)
		// A SysML usage is composite by its kind; a KerML feature only when declared so.
		if !m.isSysMLUsage(sym) {
			u.Composite = d.IsComposite
		}
	case *ast.SubstateMember, *ast.TransitionMember:
		// The `state s;` and `transition …` of a body are composite usages the
		// parser records as members.
	case *ast.SuccessionEdge:
		// So is a state body's `then x;` after a state, a TargetTransitionUsage.
		if !sym.DeclaresTransition() {
			return ""
		}
	case *ast.SendStatement:
		u.Send = true
	case *ast.AssignmentActionNode, *ast.IfActionNode, *ast.WhileLoopActionNode:
		if IsLoopVariable(sym) || isLoopBody(sym) {
			return ""
		}
		u.Control = controlFormOf(d)
	case *ast.AssumeMember, *ast.RequireMember:
		// The constraint an `assume`/`require` member owns is composite: its
		// grammar has no `ref` (SysML.xtext RequirementConstraintUsage).
		u.RequirementConstraint = true
		_, u.Assumed = d.(*ast.AssumeMember)
	default:
		// Only usages and the member forms standing in for one carry these rules.
		return ""
	}
	return m.implicitSubsettingFQN(sym, usage, owner, u)
}

// loopBodyNestedFQN is the feature a member of an unnamed loop body implicitly subsets:
// the body is an action usage no symbol stands for (SysML.xtext ActionBodyParameter).
func (m *Model) loopBodyNestedFQN(sym *symbols.Symbol) string {
	if _, loop := sym.OwnerScope.Node().(*ast.WhileLoopActionNode); !loop {
		return ""
	}
	usage, ok := sym.Decl.(*ast.Usage)
	if form := controlFormOf(sym.Decl); !ok && form != ControlNone && !IsLoopVariable(sym) {
		// A bare control statement of the body is composite, so its subaction of that kind
		// (SysML v2 Table 32); a declared one takes the usage rules below, `ref` included.
		return controlSubactionFQNs[form]
	}
	if !ok || usage.IsVariant || usage.IsBodyParameter || !m.isSysMLUsage(sym) {
		return ""
	}
	kind, ok := ownerUsageKind(sym)
	if !ok {
		return ""
	}
	u := nestedUsageOf(usage)
	u.Kind = kind
	fqn, step := nestedRuleFQN(u, NestedOwner{Usage: ast.UsageAction})
	if !step {
		return fqn
	}
	if u.Composite {
		return stepFallbackFQNs[0]
	}
	return stepFallbackFQNs[2]
}

// nestedUsageOf is what the declaration of a SysML usage says of it, its kind aside.
func nestedUsageOf(d *ast.Usage) NestedUsage {
	return NestedUsage{
		Portion:               d.Portion,
		Composite:             usageIsComposite(d),
		Performed:             d.IsPerformedAction(),
		Exhibited:             d.IsExhibitedState(),
		Included:              d.IsIncludedUseCase(),
		RequirementConstraint: d.IsRequirementConstraint(),
		Assumed:               d.IsAssumedConstraint(),
		Event:                 d.IsEvent,
		Accept:                hasAcceptPayload(d),
		Send:                  isSendNode(d),
		Terminate:             d.IsTerminate,
		Control:               controlFormOf(d),
		Verified:              d.IsVerifiedRequirement(),
	}
}

// implicitSubsettingFQN selects the qualified name of the owner feature usage
// implicitly subsets; u is what sym's declaration says of it, usage that
// declaration when it is an ast.Usage.
func (m *Model) implicitSubsettingFQN(sym *symbols.Symbol, usage *ast.Usage, owner *symbols.Symbol, u NestedUsage) string {
	kind, ok := ownerUsageKind(sym)
	if !ok {
		return ""
	}
	u.Kind = kind
	if usage != nil {
		if fqn := stateActionFQN(usage); fqn != "" && fqn != stateActionFQNs["do"] {
			u.EntryExitAction = true
		}
		if kind == ast.UsageAttribute && !m.isSysMLUsage(sym) {
			return m.kermlFeatureNestedFQN(sym, owner, usage)
		}
	}
	o, ok := nestedOwnerOf(owner)
	if !ok {
		return ""
	}
	fqn, step := nestedRuleFQN(u, o)
	if step {
		return m.stepNestedFQN(owner, u.Composite)
	}
	return fqn
}

// NestedUsage is what a usage's declaration alone says of it to the implicit
// subsetting rules, for deciding them before the usage has a symbol.
type NestedUsage struct {
	Kind      ast.UsageKind
	Composite bool
	Portion   ast.PortionKind
	// Performed, Exhibited and Included are the `perform action`, `exhibit
	// state` and `include use case` forms; RequirementConstraint is a
	// `require` or `assume` constraint, Assumed the `assume` one.
	Performed, Exhibited, Included, RequirementConstraint, Assumed bool
	// Event, Accept, Send, Terminate and Verified are the `event occurrence`,
	// accept, send and terminate action and objective `verify` roles.
	Event, Accept, Send, Terminate, Verified bool
	// Control is the assignment, conditional or loop a control action node is written as.
	Control ControlForm
	// EntryExitAction is a state's `entry` or `exit` action: a subperformance of
	// the state but no subaction, since `StateAction::subactions :> middle`.
	EntryExitAction bool
}

// NestedOwner is the declaration kind of the type a usage nests in: a usage's
// kind, or a definition's when IsDef.
type NestedOwner struct {
	Usage ast.UsageKind
	Def   ast.DefinitionKind
	IsDef bool
	// Parallel is the owner's `parallel` (StateDefinition/StateUsage::isParallel).
	Parallel bool
}

// nestedOwnerOf is the declaration kind of owner, false for a declaration
// that is neither a usage (or a member form standing in for one) nor a definition.
func nestedOwnerOf(owner *symbols.Symbol) (NestedOwner, bool) {
	if u, ok := ownerUsageKind(owner); ok {
		usage, _ := owner.Decl.(*ast.Usage)
		return NestedOwner{Usage: u, Parallel: usage != nil && usage.IsParallel}, true
	}
	if d, ok := owner.Decl.(*ast.Definition); ok {
		return NestedOwner{Def: d.Kind, IsDef: true, Parallel: d.IsParallel}, true
	}
	return NestedOwner{}, false
}

// stepFallbackFQNs are the features the KerML step fallback selects among,
// by what the owner conforms to (KerML 1.1 §8.3.4.8).
var stepFallbackFQNs = []string{
	"Performances::Performance::subperformances",
	"Objects::Object::ownedPerformances",
	fqnEnclosedPerformances,
}

// ImplicitSubsettingCandidates lists, by declaration kinds alone, the library
// features a usage so declared may implicitly subset: the one the kind rules
// settle on, or the step fallback's three under an owner whose kind is an
// occurrence's, which of them depending on what the owner conforms to.
func ImplicitSubsettingCandidates(u NestedUsage, owner NestedOwner) []string {
	fqn, step := nestedRuleFQN(u, owner)
	switch {
	case fqn != "":
		return []string{fqn}
	case step && ownerInOccurrenceFamily(owner):
		if u.Composite {
			return slices.Clone(stepFallbackFQNs)
		}
		// Only a performance encloses a non-composite step: an object (item, part, port) or an
		// occurrence that is neither owns it without enclosing it (KerML 8.3.4.6.3
		// checkStepEnclosedPerformanceSpecialization).
		if ownerInActionFamily(owner) || ownerKindIn(owner, nestedConstraintFamilyUsages, nestedConstraintFamilyDefs) {
			return []string{stepFallbackFQNs[2]}
		}
		return nil
	}
	return nil
}

// nestedRuleFQN runs the rule chains by declaration kinds: the feature they
// settle on, or step when they end in the KerML step fallback, which what the
// owner conforms to decides.
func nestedRuleFQN(u NestedUsage, owner NestedOwner) (fqn string, step bool) {
	// A port outside a port is referential however it is written (SysML 8.3.12 validatePortUsageIsReference).
	if u.Kind == ast.UsagePort && !ownerInPortFamily(owner) {
		u.Composite = false
	}
	if fqn := familyNestedFQN(u, owner); fqn != "" {
		return fqn, false
	}
	switch u.Kind {
	case ast.UsagePart, ast.UsageActor, ast.UsageStakeholder,
		ast.UsageConnection, ast.UsageInterface, ast.UsageAllocation,
		ast.UsageRendering, ast.UsageViewRendering, ast.UsageView:
		return partNestedFQN(owner, u.Composite, u.Portion)
	case ast.UsageItem, ast.UsagePort, ast.UsageOccurrence, ast.UsageIndividual:
		return occurrenceNestedFQN(owner, u.Composite, u.Portion, false)
	case ast.UsageTransition:
		return transitionNestedFQN(owner, u.Composite, u.Portion)
	case ast.UsageAction, ast.UsageFlow:
		if u.EntryExitAction {
			return "", true
		}
		if fqn := actionKindNestedFQN(u, owner); fqn != "" {
			return fqn, false
		}
		return actionNestedFQN(owner, u.Composite, u.Portion)
	case ast.UsageState:
		return stateNestedFQN(owner, u.Composite, u.Portion, owner.Parallel)
	case ast.UsageCalc:
		return calcNestedFQN(owner, u.Composite, u.Portion)
	case ast.UsageCase, ast.UsageAnalysisCase, ast.UsageVerificationCase, ast.UsageUseCase:
		return caseNestedFQN(owner, u.Composite, u.Portion)
	case ast.UsageConstraint:
		if u.RequirementConstraint {
			return requirementConstraintFQN(u, owner), false
		}
		return constraintNestedFQN(owner, u.Composite, u.Portion)
	case ast.UsageRequirement, ast.UsageSatisfy, ast.UsageConcern, ast.UsageViewpoint:
		return requirementNestedFQN(owner, u.Composite, u.Portion)
	case ast.UsageStep:
		return "", true
	}
	return "", false
}

// familyNestedFQN is the feature a usage of one kind nested in an owner of its
// own family subsets ahead of the general rule chains, "" when none applies.
func familyNestedFQN(u NestedUsage, owner NestedOwner) string {
	if fqn := familyRoleNestedFQN(u, owner); fqn != "" {
		return fqn
	}
	// checkPortUsageOwnedPortSpecialization reads no isComposite: an end port of a connection
	// definition is an owned port of that part too. A flow is an action and no part (SysML 8.3.16.2).
	if u.Kind == ast.UsagePort && ownerInPartFamily(owner) && !ownerIsFlow(owner) {
		return "Parts::Part::ownedPorts"
	}
	if !u.Composite {
		return ""
	}
	return familyCompositeNestedFQN(u, owner)
}

// familyRoleNestedFQN is the family feature a usage subsets by the role its
// keyword or prefix states (performed, exhibited, event, actor, ...), composite or not.
func familyRoleNestedFQN(u NestedUsage, owner NestedOwner) string {
	switch u.Kind {
	case ast.UsageAction:
		// A flow is an action and no part (SysML 8.3.16.2, 8.3.16.3).
		if u.Performed && ownerInPartFamily(owner) && !ownerIsFlow(owner) {
			return "Parts::Part::performedActions"
		}
	case ast.UsageState:
		if u.Exhibited && ownerInPartFamily(owner) && !ownerIsFlow(owner) {
			return "Parts::Part::exhibitedStates"
		}
	case ast.UsageUseCase:
		if ownerInUseCaseFamily(owner) && u.Included {
			return "UseCases::UseCase::includedUseCases"
		}
		// An include use case usage is a perform action usage (SysML 8.3.25.3).
		if u.Included && ownerInPartFamily(owner) && !ownerIsFlow(owner) {
			return "Parts::Part::performedActions"
		}
	case ast.UsageOccurrence, ast.UsageIndividual:
		if u.Event && ownerInOccurrenceFamily(owner) {
			return "Occurrences::Occurrence::timeEnclosedOccurrences"
		}
	case ast.UsageActor:
		switch {
		case ownerInRequirementFamily(owner):
			return "Requirements::RequirementCheck::actors"
		case ownerInCaseFamily(owner):
			return "Cases::Case::actors"
		}
	case ast.UsageStakeholder:
		if ownerInRequirementFamily(owner) {
			return "Requirements::RequirementCheck::stakeholders"
		}
	case ast.UsageFramedConcern:
		if ownerInRequirementFamily(owner) {
			return framedConcernsFQN
		}
	case ast.UsageSatisfy:
		if u.Verified && !owner.IsDef && owner.Usage == ast.UsageObjective {
			return "VerificationCases::VerificationCase::obj::requirementVerifications"
		}
	}
	return ""
}

// familyCompositeNestedFQN is the family feature a composite usage subsets by
// its kind alone (subitems, subports, subviews, ...).
func familyCompositeNestedFQN(u NestedUsage, owner NestedOwner) string {
	switch u.Kind {
	case ast.UsageViewpoint:
		if ownerInViewFamily(owner) {
			return "Views::View::viewpointSatisfactions"
		}
	case ast.UsageItem:
		if ownerInItemFamily(owner) {
			return "Items::Item::subitems"
		}
	case ast.UsageRendering, ast.UsageViewRendering:
		if ownerInRenderingFamily(owner) {
			return "Views::Rendering::subrenderings"
		}
	case ast.UsageView:
		if ownerInViewFamily(owner) {
			return "Views::View::subviews"
		}
	case ast.UsagePort:
		if ownerInPortFamily(owner) {
			return "Ports::Port::subports"
		}
	case ast.UsageAnalysisCase:
		if ownerInAnalysisCaseFamily(owner) {
			return "AnalysisCases::AnalysisCase::subAnalysisCases"
		}
	case ast.UsageVerificationCase:
		if ownerInVerificationCaseFamily(owner) {
			return "VerificationCases::VerificationCase::subVerificationCases"
		}
	case ast.UsageUseCase:
		if ownerInUseCaseFamily(owner) {
			return "UseCases::UseCase::subUseCases"
		}
	}
	return ""
}

// partNestedFQN is the rule chain of a usage whose kind nests under an item:
// the item's `subparts` when composite, else the occurrence rules.
func partNestedFQN(owner NestedOwner, composite bool, portion ast.PortionKind) (string, bool) {
	if composite && ownerInItemFamily(owner) {
		return "Items::Item::subparts", false
	}
	return occurrenceNestedFQN(owner, composite, portion, false)
}

// actionNestedFQN is the rule chain of a usage whose kind nests under an
// action: the action's `subactions`, the part's `ownedActions`, the item's
// `ownedPerformances` (KerML 1.1 §8.4.4.7.2, a composite step of a structure;
// SysML v2 §8.4.13.2), then the occurrence rules with the KerML step fallback behind them.
func actionNestedFQN(owner NestedOwner, composite bool, portion ast.PortionKind) (string, bool) {
	if composite && ownerInActionFamily(owner) {
		return "Actions::Action::subactions", false
	}
	if composite && ownerInPartFamily(owner) {
		return "Parts::Part::ownedActions", false
	}
	if composite && ownerInItemFamily(owner) {
		return "Objects::Object::ownedPerformances", false
	}
	return occurrenceNestedFQN(owner, composite, portion, true)
}

// stateNestedFQN is the rule chain of a nested state that is not exhibited.
// actionKindNestedFQN is the subaction feature an accept, send or terminate
// action subsets (SysML v2 §8.4 check*ActionUsageSubactionSpecialization).
func actionKindNestedFQN(u NestedUsage, owner NestedOwner) string {
	if !u.Composite || !ownerInActionFamily(owner) {
		return ""
	}
	switch {
	case u.Accept:
		return "Actions::Action::acceptSubactions"
	case u.Send:
		return "Actions::Action::sendSubactions"
	case u.Terminate:
		return "Actions::Action::terminateSubactions"
	}
	if fqn := controlSubactionFQNs[u.Control]; fqn != "" {
		return fqn
	}
	return ""
}

// transitionNestedFQN: a state's transitions are its stateTransitions, an
// action's its decisionTransitions (SysML v2 §8.4 checkTransitionUsageState/ActionSpecialization).
func transitionNestedFQN(owner NestedOwner, composite bool, portion ast.PortionKind) (string, bool) {
	if composite && ownerInStateFamily(owner) {
		return "States::StateAction::stateTransitions", false
	}
	if composite && ownerInActionFamily(owner) {
		return "Actions::Action::decisionTransitions", false
	}
	return actionNestedFQN(owner, composite, portion)
}

// Substates of a parallel state are its substates, of any other its
// exclusiveStates (SysML v2 §8.4 checkStateUsageSubstate/ExclusiveStateSpecialization).
func stateNestedFQN(owner NestedOwner, composite bool, portion ast.PortionKind, parallel bool) (string, bool) {
	if composite && ownerInStateFamily(owner) {
		if parallel {
			return "States::StateAction::substates", false
		}
		return "States::StateAction::exclusiveStates", false
	}
	if composite && ownerInPartFamily(owner) {
		return "Parts::Part::ownedStates", false
	}
	return actionNestedFQN(owner, composite, portion)
}

// calcNestedFQN is the rule chain of a nested calculation, which continues as
// the action rules when no calculation owns it.
func calcNestedFQN(owner NestedOwner, composite bool, portion ast.PortionKind) (string, bool) {
	if composite && ownerInCalcFamily(owner) {
		return "Calculations::Calculation::subcalculations", false
	}
	return actionNestedFQN(owner, composite, portion)
}

// caseNestedFQN is the rule chain of a nested case, which continues as the
// calculation rules when no case owns it.
func caseNestedFQN(owner NestedOwner, composite bool, portion ast.PortionKind) (string, bool) {
	if composite && ownerInCaseFamily(owner) {
		return "Cases::Case::subcases", false
	}
	return calcNestedFQN(owner, composite, portion)
}

// requirementConstraintFQN is the RequirementCheck collection a requirement's composite
// `assume`/`require` constraint subsets (SysML v2 8.3.20.4), "" for a `ref` or non-requirement one.
func requirementConstraintFQN(u NestedUsage, owner NestedOwner) string {
	if !u.Composite || !ownerInRequirementFamily(owner) {
		return ""
	}
	if u.Assumed {
		return "Requirements::RequirementCheck::assumptions"
	}
	return "Requirements::RequirementCheck::constraints"
}

// constraintNestedFQN is the rule chain of a nested constraint check.
func constraintNestedFQN(owner NestedOwner, composite bool, portion ast.PortionKind) (string, bool) {
	if composite && ownerInItemFamily(owner) {
		return "Items::Item::checkedConstraints", false
	}
	return occurrenceNestedFQN(owner, composite, portion, false)
}

// requirementNestedFQN is the rule chain of a nested requirement check, which
// continues as the constraint rules when no requirement owns it.
func requirementNestedFQN(owner NestedOwner, composite bool, portion ast.PortionKind) (string, bool) {
	if composite && ownerInRequirementFamily(owner) {
		return subrequirementsFQN, false
	}
	return constraintNestedFQN(owner, composite, portion)
}

// subrequirementsFQN is the feature a subrequirement implicitly subsets, which
// `:> requirementChecks, constraints` makes a required constraint of its container.
const subrequirementsFQN = "Requirements::RequirementCheck::subrequirements"

// framedConcernsFQN is the feature a framed concern implicitly subsets, itself `:> subrequirements`.
const framedConcernsFQN = "Requirements::RequirementCheck::concerns"

// IsSubrequirement reports whether sym is a subrequirement (SysML v2 §7.21.2): a composite requirement
// usage nested in a requirement definition or usage, a framed concern among them (§7.21.3).
func (m *Model) IsSubrequirement(sym *symbols.Symbol) bool {
	fqn := m.nestedSubsettingFQN(sym)
	return fqn == subrequirementsFQN || fqn == framedConcernsFQN
}

// occurrenceNestedFQN is the occurrence fallback every chain ends in: an
// occurrence-family owner's `suboccurrences`, or its `timeSlices`/`snapshots`
// for a portion usage. Behind it, for usages routed through the action rules,
// is the KerML step fallback.
func occurrenceNestedFQN(owner NestedOwner, composite bool, portion ast.PortionKind, stepFallback bool) (string, bool) {
	if composite && ownerInOccurrenceFamily(owner) {
		if fqn := PortionFQN(portion); fqn != "" {
			return fqn, false
		}
		return fqnSuboccurrences, false
	}
	return "", stepFallback
}

// stepNestedFQN is the KerML step fallback (KerML 1.1 §8.3.4.8), whose owner is
// a KerML type judged by library conformance rather than by declaration kind.
func (m *Model) stepNestedFQN(owner *symbols.Symbol, composite bool) string {
	switch {
	case m.conformsByName(owner, "Performances::Performance"):
		// Only a composite step is a subperformance; a parameter such as
		// LoopAction::body is enclosed by the performance, not part of it.
		if composite {
			return stepFallbackFQNs[0]
		}
		return stepFallbackFQNs[2]
	case composite && m.conformsByName(owner, fqnObject):
		return stepFallbackFQNs[1]
	case m.metaclassConforms(owner, "KerML::Kernel::Step"):
		// A step encloses the steps it owns whatever types it; one typed by a class or a structure
		// conforms to no performance (KerML 8.3.4.6.3 checkStepEnclosedPerformanceSpecialization).
		return stepFallbackFQNs[2]
	}
	return ""
}

// ownerUsageKind is the usage kind an owner's declaration declares, including
// the member forms that stand in for one (`state s` in a state body is a
// SubstateMember declaring a StateUsage).
func ownerUsageKind(owner *symbols.Symbol) (ast.UsageKind, bool) {
	switch d := owner.Decl.(type) {
	case *ast.Usage:
		return d.Kind, true
	case *ast.SubstateMember:
		return ast.UsageState, true
	case *ast.TransitionMember:
		return ast.UsageTransition, true
	case *ast.SuccessionEdge:
		if owner.DeclaresTransition() {
			return ast.UsageTransition, true
		}
	case *ast.SendStatement, *ast.AssignmentActionNode, *ast.IfActionNode, *ast.WhileLoopActionNode:
		return ast.UsageAction, true
	case *ast.AssumeMember, *ast.RequireMember:
		return ast.UsageConstraint, true
	}
	return 0, false
}

// ownerKindIn reports whether the owner's declaration kind is one of the usage
// or definition kinds the family lists.
func ownerKindIn(owner NestedOwner, usages []ast.UsageKind, defs []ast.DefinitionKind) bool {
	if owner.IsDef {
		return slices.Contains(defs, owner.Def)
	}
	return slices.Contains(usages, owner.Usage)
}

var (
	nestedPartFamilyUsages = []ast.UsageKind{
		ast.UsagePart, ast.UsageActor, ast.UsageStakeholder, ast.UsageConnection,
		ast.UsageInterface, ast.UsageFlow, ast.UsageAllocation, ast.UsageView,
		ast.UsageRendering, ast.UsageViewRendering,
	}
	nestedPartFamilyDefs = []ast.DefinitionKind{
		ast.DefPart, ast.DefConnection, ast.DefInterface, ast.DefFlow,
		ast.DefAllocation, ast.DefView, ast.DefRendering,
	}
	nestedItemFamilyUsages = slices.Concat(nestedPartFamilyUsages, []ast.UsageKind{
		ast.UsageItem, ast.UsageMetadata,
	})
	nestedItemFamilyDefs = slices.Concat(nestedPartFamilyDefs, []ast.DefinitionKind{
		ast.DefItem, ast.DefMetadata,
	})
	nestedRequirementFamilyUsages = []ast.UsageKind{
		ast.UsageRequirement, ast.UsageSatisfy, ast.UsageConcern,
		ast.UsageFramedConcern, ast.UsageViewpoint, ast.UsageObjective,
	}
	nestedRequirementFamilyDefs = []ast.DefinitionKind{
		ast.DefRequirement, ast.DefConcern, ast.DefViewpoint,
	}
	nestedConstraintFamilyUsages = slices.Concat([]ast.UsageKind{
		ast.UsageConstraint,
	}, nestedRequirementFamilyUsages)
	nestedConstraintFamilyDefs = slices.Concat([]ast.DefinitionKind{
		ast.DefConstraint,
	}, nestedRequirementFamilyDefs)
	nestedCaseFamilyUsages = []ast.UsageKind{
		ast.UsageCase, ast.UsageAnalysisCase, ast.UsageVerificationCase, ast.UsageUseCase,
	}
	nestedCaseFamilyDefs = []ast.DefinitionKind{
		ast.DefCase, ast.DefAnalysisCase, ast.DefVerificationCase, ast.DefUseCase,
	}
	nestedCalcFamilyUsages = slices.Concat([]ast.UsageKind{
		ast.UsageCalc,
	}, nestedCaseFamilyUsages)
	nestedCalcFamilyDefs = slices.Concat([]ast.DefinitionKind{
		ast.DefCalc,
	}, nestedCaseFamilyDefs)
	nestedActionFamilyUsages = slices.Concat([]ast.UsageKind{
		ast.UsageAction, ast.UsageTransition, ast.UsageFlow, ast.UsageState,
	}, nestedCalcFamilyUsages)
	nestedActionFamilyDefs = slices.Concat([]ast.DefinitionKind{
		ast.DefAction, ast.DefState, ast.DefFlow,
	}, nestedCalcFamilyDefs)
	nestedOccurrenceFamilyUsages = slices.Concat([]ast.UsageKind{
		ast.UsageOccurrence, ast.UsageIndividual, ast.UsagePort,
	}, nestedItemFamilyUsages, nestedActionFamilyUsages, nestedConstraintFamilyUsages)
	nestedOccurrenceFamilyDefs = slices.Concat([]ast.DefinitionKind{
		ast.DefOccurrence, ast.DefIndividual, ast.DefPort,
	}, nestedItemFamilyDefs, nestedActionFamilyDefs, nestedConstraintFamilyDefs)
)

func ownerInPartFamily(owner NestedOwner) bool {
	return ownerKindIn(owner, nestedPartFamilyUsages, nestedPartFamilyDefs)
}

func ownerIsFlow(owner NestedOwner) bool {
	return ownerKindIn(owner, []ast.UsageKind{ast.UsageFlow}, []ast.DefinitionKind{ast.DefFlow})
}

func ownerInItemFamily(owner NestedOwner) bool {
	return ownerKindIn(owner, nestedItemFamilyUsages, nestedItemFamilyDefs)
}

func ownerInPortFamily(owner NestedOwner) bool {
	return ownerKindIn(owner, []ast.UsageKind{ast.UsagePort}, []ast.DefinitionKind{ast.DefPort})
}

func ownerInOccurrenceFamily(owner NestedOwner) bool {
	return ownerKindIn(owner, nestedOccurrenceFamilyUsages, nestedOccurrenceFamilyDefs)
}

func ownerInActionFamily(owner NestedOwner) bool {
	return ownerKindIn(owner, nestedActionFamilyUsages, nestedActionFamilyDefs)
}

func ownerInStateFamily(owner NestedOwner) bool {
	return ownerKindIn(owner, []ast.UsageKind{ast.UsageState}, []ast.DefinitionKind{ast.DefState})
}

func ownerInCalcFamily(owner NestedOwner) bool {
	return ownerKindIn(owner, nestedCalcFamilyUsages, nestedCalcFamilyDefs)
}

func ownerInCaseFamily(owner NestedOwner) bool {
	return ownerKindIn(owner, nestedCaseFamilyUsages, nestedCaseFamilyDefs)
}

func ownerInAnalysisCaseFamily(owner NestedOwner) bool {
	return ownerKindIn(owner, []ast.UsageKind{ast.UsageAnalysisCase}, []ast.DefinitionKind{ast.DefAnalysisCase})
}

func ownerInVerificationCaseFamily(owner NestedOwner) bool {
	return ownerKindIn(owner, []ast.UsageKind{ast.UsageVerificationCase}, []ast.DefinitionKind{ast.DefVerificationCase})
}

func ownerInUseCaseFamily(owner NestedOwner) bool {
	return ownerKindIn(owner, []ast.UsageKind{ast.UsageUseCase}, []ast.DefinitionKind{ast.DefUseCase})
}

func ownerInRequirementFamily(owner NestedOwner) bool {
	return ownerKindIn(owner, nestedRequirementFamilyUsages, nestedRequirementFamilyDefs)
}

func ownerInViewFamily(owner NestedOwner) bool {
	return ownerKindIn(owner, []ast.UsageKind{ast.UsageView}, []ast.DefinitionKind{ast.DefView})
}

func ownerInRenderingFamily(owner NestedOwner) bool {
	return ownerKindIn(owner,
		[]ast.UsageKind{ast.UsageRendering, ast.UsageViewRendering},
		[]ast.DefinitionKind{ast.DefRendering})
}

// kermlFeatureNestedFQN: a class-typed feature of an occurrence is a suboccurrence
// when composite and a portion when a portion; a struct-typed one of an object is
// a subobject (KerML 1.1 §8.4 checkFeatureSuboccurrence/Portion/SubobjectSpecialization).
func (m *Model) kermlFeatureNestedFQN(sym, owner *symbols.Symbol, usage *ast.Usage) string {
	if !usage.IsComposite && !usage.IsPortion {
		return ""
	}
	typed, ok := m.declaredTypeFeatureBase(sym)
	if !ok {
		return ""
	}
	object := typed == "Objects::objects" || typed == linkObjectsFQN
	if !object && typed != "Occurrences::occurrences" {
		return ""
	}
	switch {
	case usage.IsPortion && m.conformsByName(owner, occurrenceFQN):
		return "Occurrences::Occurrence::portions"
	case object && m.conformsByName(owner, fqnObject):
		return "Objects::Object::subobjects"
	case m.conformsByName(owner, occurrenceFQN):
		return fqnSuboccurrences
	}
	return ""
}

// NestedMetaclasses is what the graph states of a nested feature: its, its owning type's
// and both owning memberships' metaclasses, the membership kind, isParallel, isComposite, portionKind.
type NestedMetaclasses struct {
	Metaclass, OwnerMetaclass, MembershipMetaclass, MembershipKind string
	OwnerMembershipMetaclass                                       string
	OwnerParallel, Composite                                       bool
	Portion                                                        ast.PortionKind
	// Control is the control form the usage is written as, which its metaclass alone does not
	// tell apart for a conditional with and without an else.
	Control ControlForm
}

// ImpliedSubsettingFQNForMetaclass is nestedSubsettingFQN for a graph element known by
// its metaclasses; owner is the owning type's symbol when it has one.
func (m *Model) ImpliedSubsettingFQNForMetaclass(n NestedMetaclasses, owner *symbols.Symbol) string {
	u, ok := nestedUsageOfMetaclass(n.Metaclass)
	if !ok {
		return ""
	}
	u.Composite = n.Composite
	u.Portion = n.Portion
	u.Control = n.Control
	switch n.MembershipMetaclass {
	case "VariantMembership":
		return ""
	case "ActorMembership":
		u.Kind = ast.UsageActor
	case "StakeholderMembership":
		u.Kind = ast.UsageStakeholder
	case "ObjectiveMembership":
		u.Kind = ast.UsageObjective
	case "RequirementConstraintMembership":
		u.RequirementConstraint, u.Assumed = true, n.MembershipKind == "assumption"
	case "StateSubactionMembership":
		u.EntryExitAction = n.MembershipKind != "do"
	case "RequirementVerificationMembership":
		u.Kind, u.Verified = ast.UsageSatisfy, true
	}
	o, ok := nestedOwnerOfMetaclass(n.OwnerMetaclass)
	if !ok {
		return ""
	}
	o.Parallel = n.OwnerParallel
	if n.OwnerMembershipMetaclass == "ObjectiveMembership" && !o.IsDef {
		o.Usage = ast.UsageObjective
	}
	fqn, step := nestedRuleFQN(u, o)
	if step {
		if owner == nil {
			return ""
		}
		return m.stepNestedFQN(owner, n.Composite)
	}
	return fqn
}

// nestedUsageOfMetaclass is what a usage's metaclass alone says of it to the implicit
// subsetting rules: its kind, and the perform/exhibit/include/event/accept/send/terminate roles.
func nestedUsageOfMetaclass(metaclass string) (NestedUsage, bool) {
	switch metaclass {
	case "PerformActionUsage":
		return NestedUsage{Kind: ast.UsageAction, Performed: true}, true
	case "ExhibitStateUsage":
		return NestedUsage{Kind: ast.UsageState, Exhibited: true}, true
	case "IncludeUseCaseUsage":
		return NestedUsage{Kind: ast.UsageUseCase, Included: true}, true
	case "AssertConstraintUsage":
		return NestedUsage{Kind: ast.UsageConstraint}, true
	case "SatisfyRequirementUsage":
		return NestedUsage{Kind: ast.UsageSatisfy}, true
	case "EventOccurrenceUsage":
		return NestedUsage{Kind: ast.UsageOccurrence, Event: true}, true
	case "AcceptActionUsage":
		return NestedUsage{Kind: ast.UsageAction, Accept: true}, true
	case "SendActionUsage":
		return NestedUsage{Kind: ast.UsageAction, Send: true}, true
	case "TerminateActionUsage":
		return NestedUsage{Kind: ast.UsageAction, Terminate: true}, true
	}
	if kind, ok := impliedUsageKinds[metaclass]; ok {
		return NestedUsage{Kind: kind}, true
	}
	return NestedUsage{}, false
}

// nestedOwnerOfMetaclass is nestedOwnerOf for an owning type known by metaclass.
func nestedOwnerOfMetaclass(metaclass string) (NestedOwner, bool) {
	if u, ok := nestedUsageOfMetaclass(metaclass); ok {
		return NestedOwner{Usage: u.Kind}, true
	}
	if d, ok := impliedDefinitionKinds[metaclass]; ok {
		return NestedOwner{Def: d, IsDef: true}, true
	}
	return NestedOwner{}, false
}

// expressionNestedFQN is the feature an expression a behavior or step owns as a feature subsets: a
// body, a result expression, a change condition (KerML checkStepEnclosedPerformanceSpecialization).
func expressionNestedFQN(sym *symbols.Symbol) string {
	if sym.Kind != symbols.SymbolExpression {
		return ""
	}
	switch sym.Expr.Role {
	case symbols.ExpressionGuard:
		// checkTransitionUsageTransitionFeatureSpecialization: TransitionAction inherits its guard.
		return transitionGuardFQN
	case symbols.ExpressionBody, symbols.ExpressionBodyResult, symbols.ExpressionChangeCondition:
		return fqnEnclosedPerformances
	case symbols.ExpressionOperand:
		// The test of a conditional or a loop is a parameter its action owns.
		if sym.Expr.Owner != nil && controlStatementOf(sym.Expr.Owner.Decl) != nil {
			switch sym.Expr.Slot {
			case "condition", "whileCondition", "untilCondition":
				return fqnEnclosedPerformances
			}
		}
	}
	return ""
}
