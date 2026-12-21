package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// This file implements the implicit redefinition of parameters described by
// KerML 7.4.7.2 (Behavior Declaration) and 7.4.7.3 (Step Declaration), and by
// SysML v2 7.17.2 (Action Definitions and Usages) and 7.19.2 (Calculation
// Definitions and Usages):
//
//   - The directed features declared in the body of a behavior or step are its
//     parameters, ordered by the lexical order of their declarations.
//   - For each general behavior or step of the owning behavior or step, an
//     owned parameter that declares no redefinition of its own implicitly
//     redefines the parameter at the same position of that general type. The
//     redefining parameter has the same direction as the redefined one.
//   - A result parameter (declared with `return`) instead redefines the result
//     parameter of each general type, regardless of position.
//
// Redefinition is a kind of subsetting, hence a generalization: the redefining
// parameter takes the redefined parameter's type (and everything else it
// inherits) unless it declares its own. That is what makes `out image` in
// `action focus : Focus` a use of `Focus::image`, typed by `Image`.

// behaviorLike reports whether sym declares a behavior or step — the only
// owning types whose directed features are parameters, and the only general
// types whose parameters are implicitly redefined. An interaction is a behavior;
// an objective is a requirement usage.
func behaviorLike(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Recorded() {
		switch sym.Facts.Node {
		case symbols.NodeDefinition:
			return behaviorDefinitionKind(sym.Facts.DefKind)
		case symbols.NodeUsage:
			return behaviorUsageKind(sym.Facts.UsageKind)
		case symbols.NodeAssume, symbols.NodeRequire:
			return true
		}
		return false
	}
	switch d := sym.Decl.(type) {
	case *ast.Definition:
		return behaviorDefinitionKind(d.Kind)
	case *ast.Usage:
		return behaviorUsageKind(d.Kind)
	case *ast.AssumeMember, *ast.RequireMember:
		return true
	}
	return false
}

// behaviorDefinitionKind reports whether definitions of kind own ordered parameters.
func behaviorDefinitionKind(kind ast.DefinitionKind) bool {
	switch kind {
	case ast.DefAction, ast.DefState, ast.DefCalc, ast.DefConstraint,
		ast.DefRequirement, ast.DefConcern, ast.DefViewpoint,
		ast.DefCase, ast.DefAnalysisCase,
		ast.DefVerificationCase, ast.DefUseCase, ast.DefBehavior,
		ast.DefPredicate, ast.DefBool:
		return true
	}
	return false
}

// behaviorUsageKind reports whether usages of kind own ordered parameters.
func behaviorUsageKind(kind ast.UsageKind) bool {
	switch kind {
	case ast.UsageAction, ast.UsageState, ast.UsageCalc, ast.UsageExpr,
		ast.UsageConstraint, ast.UsageRequirement, ast.UsageConcern,
		ast.UsageViewpoint, ast.UsageFramedConcern, ast.UsageCase,
		ast.UsageAnalysisCase, ast.UsageVerificationCase, ast.UsageUseCase,
		ast.UsageStep, ast.UsageBehavior, ast.UsagePredicate, ast.UsageBool,
		ast.UsageInteraction, ast.UsageObjective, ast.UsageSatisfy:
		// A satisfy usage is a requirement usage (SysML 8.3.19).
		return true
	}
	return false
}

// declMembers returns the body member nodes of a def/usage declaration in
// lexical order, or nil for anything else.
func declMembers(sym *symbols.Symbol) []ast.Node {
	switch d := sym.Decl.(type) {
	case *ast.Definition:
		return d.Members
	case *ast.Usage:
		// A send or assignment node's body is its statement's (SysML.xtext SendNode, AssignmentNode).
		return ast.UsageBodyMembers(d)
	case *ast.SendStatement:
		return d.Members
	case *ast.AssignmentActionNode:
		return d.Members
	case *ast.AssumeMember:
		return d.Body
	case *ast.RequireMember:
		return d.Body
	default:
		return nil
	}
}

// parameter is one owned parameter of a behavior or step: the symbol declared
// for a directed feature in its body, plus its direction and whether it is the
// result parameter.
type parameter struct {
	sym       *symbols.Symbol
	usage     *ast.Usage
	direction ast.FeatureDirection
	isResult  bool
}

// behaviorParameters is the parameter list of a behavior or step: the
// parameters that are matched by position, in order, and the result parameter,
// which is matched as such rather than by position. Both include parameters
// inherited from a general behavior or step and not redefined.
type behaviorParameters struct {
	positional []parameter
	result     parameter
}

// BehaviorParameter is one effective parameter of a behavior, in invocation order.
type BehaviorParameter struct {
	Symbol    *symbols.Symbol
	Direction ast.FeatureDirection
	IsResult  bool
}

// BehaviorParametersOf returns a behavior's inherited and declared parameters.
func (m *Model) BehaviorParametersOf(sym *symbols.Symbol) []BehaviorParameter {
	if m == nil || sym == nil {
		return nil
	}
	params := m.parametersOf(sym)
	out := make([]BehaviorParameter, 0, len(params.positional)+1)
	for _, param := range params.positional {
		out = append(out, BehaviorParameter{
			Symbol:    param.sym,
			Direction: param.direction,
			IsResult:  param.isResult,
		})
	}
	if params.result.sym != nil {
		out = append(out, BehaviorParameter{
			Symbol:    params.result.sym,
			Direction: params.result.direction,
			IsResult:  true,
		})
	}
	return out
}

// parametersOf returns the effective parameters of the behavior or step sym:
// its owned parameters, in declaration order, followed by the parameters it
// inherits and does not redefine (KerML 7.4.7.2: parameters of a single general
// behavior beyond those redefined are inherited, ordered after the owned ones).
// The result is memoized.
func (m *Model) parametersOf(sym *symbols.Symbol) behaviorParameters {
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.params[sym]; ok {
		// The seed answers a re-entrant query with nothing, cutting that query short.
		if depth := m.computingParams[sym]; depth != 0 {
			m.resolver.CutShort(depth)
		}
		return cached
	}
	// Guard against re-entrancy on cyclic specialization graphs.
	journal(m, m.params, sym, sym.Decl)
	m.params[sym] = behaviorParameters{}
	m.computingParams[sym] = m.resolver.Enter()
	defer delete(m.computingParams, sym)

	owned := ownedParameters(sym)
	// A send's payload, sender and receiver parameters precede the ones its body
	// declares (SysML v2 §8.3.17.15; SysML.xtext SendNode).
	if sendParams := m.sendParameters(sym); len(sendParams) > 0 {
		arguments := make([]parameter, 0, len(sendParams)+len(owned))
		for _, param := range sendParams {
			arguments = append(arguments, parameter{sym: param, direction: ast.DirIn})
		}
		owned = append(arguments, owned...)
	}
	out := behaviorParameters{positional: positionalParameters(owned), result: resultParameter(owned)}

	// What no owned parameter redefines, by clause or by position, is inherited
	// from each general in turn (KerML 8.3.3.1), ordered after the owned ones; a
	// general's parameter redefining one an earlier general lent takes its place.
	declared := out
	m.forBehaviorGenerals(sym, func(sup *symbols.Symbol) {
		general := m.parametersOf(sup)
		claimed := m.claimedParameters(sym, declared, sup, general)
		for _, p := range general.positional {
			if claimed[p.sym] || m.listsParameter(out.positional, p.sym) {
				continue
			}
			if i := m.redefinedIndex(out.positional[len(declared.positional):], p.sym); i >= 0 {
				out.positional[len(declared.positional)+i] = p
				continue
			}
			out.positional = append(out.positional, p)
		}
		if general.result.sym == nil || claimed[general.result.sym] {
			return
		}
		if out.result.sym == nil || (declared.result.sym == nil && m.redefines(general.result.sym, out.result.sym)) {
			out.result = general.result
		}
	})

	// A list derived while a guard cut a query short may have missed a
	// parameter, so it is recomputed on the next query, not memoized.
	if !m.resolver.Leave() {
		delete(m.params, sym)
		return out
	}
	m.params[sym] = out
	return out
}

// listsParameter reports whether params already carries general's parameter sym,

// behaviorGenerals returns the generals forBehaviorGenerals visits, in its order.
func (m *Model) behaviorGenerals(sym *symbols.Symbol) []*symbols.Symbol {
	var generals []*symbols.Symbol
	m.forBehaviorGenerals(sym, func(sup *symbols.Symbol) { generals = append(generals, sup) })
	return generals
}

// forBehaviorGenerals calls fn for each behavior or step whose parameters sym's
// redefine by position and inherit: its direct behavior-like generals, less the base
// feature its kind implies, whose parameters are its type's, and less the base type
// it implies beside a declared general, which reaches that base already (KerML 7.4.7.2).
func (m *Model) forBehaviorGenerals(sym *symbols.Symbol, fn func(sup *symbols.Symbol)) {
	bases := m.ImplicitGenerals(sym)
	supertypes := m.DirectSupertypes(sym)
	declared := false
	for _, sup := range supertypes {
		if behaviorLike(sup) && !slices.Contains(bases, sup) {
			declared = true
			break
		}
	}
	for _, sup := range supertypes {
		if !behaviorLike(sup) {
			continue
		}
		if slices.Contains(bases, sup) && (declared || sup.IsFeature()) {
			continue
		}
		fn(sup)
	}
}

// as itself or as a parameter inherited through another general that redefines it.
func (m *Model) listsParameter(params []parameter, sym *symbols.Symbol) bool {
	for _, p := range params {
		if p.sym == sym || m.redefines(p.sym, sym) {
			return true
		}
	}
	return false
}

// redefinedIndex is the index of the parameter in params that sym redefines, or -1.
func (m *Model) redefinedIndex(params []parameter, sym *symbols.Symbol) int {
	for i, p := range params {
		if m.redefines(sym, p.sym) {
			return i
		}
	}
	return -1
}

// redefines reports whether sym redefines target, directly or through the
// parameters it redefines.
func (m *Model) redefines(sym, target *symbols.Symbol) bool {
	return slices.Contains(m.AllRedefinedFeatures(sym), target)
}

// PositionalParameter returns the parameter at position of a behavior or step —
// inherited ones included — or its result parameter when isResult, with its direction.
func (m *Model) PositionalParameter(sym *symbols.Symbol, position int, isResult bool) (*symbols.Symbol, ast.FeatureDirection) {
	if m == nil || !behaviorLike(sym) {
		return nil, ast.DirNone
	}
	params := m.parametersOf(sym)
	if isResult {
		return params.result.sym, params.result.direction
	}
	if position < 0 || position >= len(params.positional) {
		return nil, ast.DirNone
	}
	return params.positional[position].sym, params.positional[position].direction
}

// ResultParameterOf returns the result parameter of a behavior or step,
// inherited ones included, or nil when it has none.
func (m *Model) ResultParameterOf(sym *symbols.Symbol) *symbols.Symbol {
	if m == nil || sym == nil {
		return nil
	}
	return m.parametersOf(sym).result.sym
}

// claimedParameters returns the parameters of general that owned redefines,
// each by the target its declaration names explicitly or, failing that, the one
// at its own position with the same direction. Only what no owned parameter
// claims is inherited.
func (m *Model) claimedParameters(owner *symbols.Symbol, owned behaviorParameters, sup *symbols.Symbol, general behaviorParameters) map[*symbols.Symbol]bool {
	claimed := make(map[*symbols.Symbol]bool)
	for i, p := range owned.positional {
		if explicit := m.namedParameters(owner, p, sup, general); len(explicit) > 0 {
			for _, target := range explicit {
				claimed[target.sym] = true
			}
			continue
		}
		// A position whose directions disagree is not a redefinition, so the
		// general parameter there is neither redefined nor dropped.
		if i < len(general.positional) && general.positional[i].direction == p.direction {
			claimed[general.positional[i].sym] = true
		}
	}
	if owned.result.sym != nil {
		for _, target := range m.namedParameters(owner, owned.result, sup, general) {
			claimed[target.sym] = true
		}
		claimed[general.result.sym] = true
	}
	delete(claimed, nil)
	return claimed
}

// RedefinitionClause is one `:>>` target as written: the name of the feature and, when the
// target is qualified, the namespace its qualifier resolves to as part of that target,
// an alias followed.
type RedefinitionClause struct {
	Name      string
	Qualified bool
	// qualifier is the namespace the qualifier names; its last segment stands in where the
	// declaration is recorded or the qualifier does not resolve.
	qualifier *symbols.Symbol
	segment   string
}

// Qualifies reports whether the clause's qualifier names sym.
func (c RedefinitionClause) Qualifies(sym *symbols.Symbol) bool {
	if !c.Qualified || sym == nil {
		return false
	}
	if c.qualifier != nil {
		return c.qualifier == sym
	}
	return answersTo(sym, c.segment)
}

// RedefinitionClauses returns the `:>>` targets the parameter sym declares; usage is its
// declaration, nil where sym is recorded.
func (m *Model) RedefinitionClauses(sym *symbols.Symbol, usage *ast.Usage) []RedefinitionClause {
	var clauses []RedefinitionClause
	switch {
	case usage != nil:
		for _, rel := range usage.Relationships {
			if rel == nil || rel.Kind != ast.RelRedefines {
				continue
			}
			qn, ok := rel.Target.(*ast.QualifiedName)
			if !ok || len(qn.Parts) == 0 {
				continue
			}
			n := len(qn.Parts)
			clause := RedefinitionClause{Name: qn.Parts[n-1].Text, Qualified: n > 1}
			if clause.Qualified {
				clause.segment = qn.Parts[n-2].Text
				// The qualifier is the one the clause's own resolution reached, which starts at
				// the generals and never reads the owner's members (KerML 8.2.3.5.1).
				if _, ok := m.resolver.ProbeRedefinitionTarget(sym.OwnerScope, sym.Decl, qn); ok {
					clause.qualifier, _ = m.resolver.PartSymbol(qn, n-2)
				}
			}
			if clause.Name != "" {
				clauses = append(clauses, clause)
			}
		}
	case sym.Recorded():
		for _, ref := range sym.Facts.Redefines {
			segments := symbols.SegmentsOf(ref.FQN)
			if n := len(segments); n > 1 {
				clauses = append(clauses, RedefinitionClause{Name: segments[n-1], Qualified: true, segment: segments[n-2]})
			} else if n == 1 && segments[0] != "" {
				clauses = append(clauses, RedefinitionClause{Name: segments[0]})
			}
		}
	}
	return clauses
}

// answersTo reports whether sym is named name, by its name or its short name.
func answersTo(sym *symbols.Symbol, name string) bool {
	return sym != nil && (sym.Name == name || sym.HasShortName() && sym.ShortName == name)
}

// namedParameters returns the parameters of sup, a general of owner, that a declaration's
// `:>>` clauses name. A clause qualified by another general of owner names that general's
// parameter and none of sup's, unless sup inherits it from there.
func (m *Model) namedParameters(owner *symbols.Symbol, p parameter, sup *symbols.Symbol, general behaviorParameters) []parameter {
	names := func(clause RedefinitionClause, gp parameter) bool {
		if !answersTo(gp.sym, clause.Name) {
			return false
		}
		if !clause.Qualified || clause.Qualifies(sup) || clause.Qualifies(gp.sym.Owner()) {
			return true
		}
		return !slices.ContainsFunc(m.behaviorGenerals(owner), clause.Qualifies)
	}
	var out []parameter
	for _, clause := range m.RedefinitionClauses(p.sym, p.usage) {
		for _, gp := range general.positional {
			if names(clause, gp) {
				out = append(out, gp)
			}
		}
		if names(clause, general.result) {
			out = append(out, general.result)
		}
	}
	return out
}

// ownedParameters returns the parameters owned by sym in declaration order.
// Only symbols the scope builder created are reported, so a parameter of a
// library symbol with no parsed declaration yields nothing.
func ownedParameters(sym *symbols.Symbol) []parameter {
	if sym == nil || sym.Scope == nil {
		return nil
	}
	var out []parameter
	if sym.Recorded() {
		seen := make(map[*symbols.Symbol]bool)
		sym.Scope.ForEachMember(func(member *symbols.Symbol) bool {
			if seen[member] || member.Facts == nil || member.Facts.Direction == ast.DirNone {
				return true
			}
			seen[member] = true
			out = append(out, parameter{sym: member, direction: member.Facts.Direction, isResult: member.Facts.Modifiers.Has(symbols.ModResult)})
			return true
		})
		return out
	}
	for _, member := range declMembers(sym) {
		usage, ok := unwrapUsage(member)
		if !ok || usage.Direction == ast.DirNone {
			continue
		}
		found := memberSymbol(sym.Scope, usage)
		if found == nil {
			continue
		}
		out = append(out, parameter{sym: found, usage: usage, direction: usage.Direction, isResult: usage.IsResult})
	}
	return out
}

// unwrapUsage returns the usage a body member node declares, unwrapping the
// membership wrapper the parser puts around visibility-carrying members.
func unwrapUsage(member ast.Node) (*ast.Usage, bool) {
	if wrapper, ok := member.(*ast.Membership); ok {
		member = wrapper.Member
	}
	usage, ok := member.(*ast.Usage)
	return usage, ok
}

// memberSymbol returns the symbol scope declares for node, including anonymous
// ones (`in item;` declares a parameter with no name), or nil if there is none.
func memberSymbol(scope *symbols.Scope, node ast.Node) *symbols.Symbol {
	var found *symbols.Symbol
	scope.ForEachMember(func(member *symbols.Symbol) bool {
		if member.Decl == node {
			found = member
			return false
		}
		return true
	})
	return found
}

// ImplicitParameterRedefinitions returns the features sym implicitly redefines
// as a parameter of its owning behavior or step: the parameter at the same
// position of each general behavior or step, or, for a result parameter, their
// result parameters (KerML 7.4.7.2, checkFeatureParameterRedefinition). It returns
// nothing for a feature that is not a parameter, and skips a general whose
// parameter a clause of sym names, which sym redefines by that clause.
func (m *Model) ImplicitParameterRedefinitions(sym *symbols.Symbol) []*symbols.Symbol {
	return m.implicitParameterTargets(sym, true, true)
}

// implicitParameterCounterparts returns the parameters at sym's position in the general
// behaviors whatever their direction (KerML 8.4.4.6): a disagreeing one is a violation there.
func (m *Model) implicitParameterCounterparts(sym *symbols.Symbol) []*symbols.Symbol {
	return m.implicitParameterTargets(sym, false, false)
}

// MaskedParameterRedefinitions returns the general parameters sym's position redefines
// whatever their direction (a disagreeing one is a violation, not an inherited feature),
// which its owner does not inherit; in a general whose parameter a clause names it masks by that clause.
func (m *Model) MaskedParameterRedefinitions(sym *symbols.Symbol) []*symbols.Symbol {
	return m.implicitParameterTargets(sym, true, false)
}

// implicitParameterTargets is the shared walk: skipStated leaves a general whose parameter a clause
// of sym names to that clause, matchDirection keeps only the positions whose direction agrees with sym's.
func (m *Model) implicitParameterTargets(sym *symbols.Symbol, skipStated, matchDirection bool) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	direction, isResult, ok := parameterDirectionOf(sym)
	if !ok {
		return nil
	}
	if sym.OwnerScope == nil {
		return nil
	}
	owner := sym.OwnerScope.Owner()
	if !behaviorLike(owner) {
		return nil
	}
	// The owner's memoized parameters list its owned ones first, in order.
	owned := m.parametersOf(owner)
	position := slices.IndexFunc(owned.positional, func(p parameter) bool { return p.sym == sym })
	self := owned.result
	switch {
	case position >= 0:
		self = owned.positional[position]
	case !isResult:
		return nil
	}

	var out []*symbols.Symbol
	m.forBehaviorGenerals(owner, func(sup *symbols.Symbol) {
		supParams := m.parametersOf(sup)
		if skipStated && self.sym == sym && len(m.namedParameters(owner, self, sup, supParams)) > 0 {
			return
		}
		var target parameter
		if isResult {
			target = supParams.result
		} else {
			if position >= len(supParams.positional) {
				return
			}
			target = supParams.positional[position]
		}
		if target.sym == nil || target.sym == sym {
			return
		}
		// A redefining parameter has the same direction as the parameter it
		// redefines; a position whose directions disagree is not a redefinition.
		if matchDirection && target.direction != direction {
			return
		}
		out = append(out, target.sym)
	})
	return out
}

// parameterPosition is sym's 1-based position among the positional parameters its
// behavior or step owns, or 0 when it is not one of them.
func (m *Model) parameterPosition(sym *symbols.Symbol) int {
	if sym == nil || sym.OwnerScope == nil {
		return 0
	}
	owner := sym.OwnerScope.Owner()
	if !behaviorLike(owner) {
		return 0
	}
	return 1 + slices.IndexFunc(m.parametersOf(owner).positional, func(p parameter) bool { return p.sym == sym })
}

// parameterDirectionOf is sym's direction and whether it is the result parameter; ok is
// false for a non-parameter.
func parameterDirectionOf(sym *symbols.Symbol) (direction ast.FeatureDirection, isResult, ok bool) {
	if sym.Recorded() {
		if sym.Facts == nil || sym.Facts.Direction == ast.DirNone {
			return ast.DirNone, false, false
		}
		return sym.Facts.Direction, sym.Facts.Modifiers.Has(symbols.ModResult), true
	}
	usage, isUsage := sym.Decl.(*ast.Usage)
	if !isUsage || usage.Direction == ast.DirNone {
		return ast.DirNone, false, false
	}
	return usage.Direction, usage.IsResult, true
}

// positionalParameters returns the parameters that participate in redefinition
// by position: every owned parameter except the result parameter, which is
// redefined by name of its role rather than by position.
func positionalParameters(params []parameter) []parameter {
	var out []parameter
	for _, p := range params {
		if p.isResult {
			continue
		}
		out = append(out, p)
	}
	return out
}

// resultParameter returns the result parameter among params, or the zero value
// when there is none.
func resultParameter(params []parameter) parameter {
	for _, p := range params {
		if p.isResult {
			return p
		}
	}
	return parameter{}
}
