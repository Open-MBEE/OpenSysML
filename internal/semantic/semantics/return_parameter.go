package semantics

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// DeclaresFunction reports whether decl declares a KerML Function or Expression
// or a SysML kind specializing one.
func DeclaresFunction(decl ast.Node) bool {
	switch d := decl.(type) {
	case *ast.Definition:
		switch d.Kind {
		case ast.DefCalc, ast.DefConstraint, ast.DefPredicate, ast.DefBool,
			ast.DefRequirement, ast.DefConcern, ast.DefViewpoint,
			ast.DefCase, ast.DefAnalysisCase, ast.DefVerificationCase, ast.DefUseCase:
			return true
		}
	case *ast.Usage:
		switch d.Kind {
		case ast.UsageCalc, ast.UsageExpr, ast.UsageConstraint, ast.UsagePredicate, ast.UsageBool,
			ast.UsageRequirement, ast.UsageConcern, ast.UsageViewpoint,
			ast.UsageSatisfy, ast.UsageObjective, ast.UsageFramedConcern,
			ast.UsageCase, ast.UsageAnalysisCase, ast.UsageVerificationCase, ast.UsageUseCase:
			return true
		}
	case *ast.BodyExpr, *ast.ConstraintMember, *ast.AssumeMember, *ast.RequireMember:
		return true
	}
	return false
}

// ResultParameterOwnerValid reports whether sym's owner is valid under KerML
// validateReturnParameterMembershipOwningType.
func ResultParameterOwnerValid(sym *symbols.Symbol) bool {
	if sym == nil || sym.OwnerScope == nil {
		return true
	}
	scope := sym.OwnerScope
	if owner := scope.Owner(); owner != nil {
		return DeclaresFunction(owner.Decl)
	}
	return DeclaresFunction(scope.Node())
}

// ReturnParameters are the return parameters of a function or expression, which has one when valid.
type ReturnParameters struct {
	// Members are those it owns or inherits, its own first.
	Members []*symbols.Symbol
	// Found are the members name lookup finds in it.
	Found []*symbols.Symbol
	// Redefined are those its generals pass on that it does not inherit.
	Redefined []*symbols.Symbol
}

// ReturnParametersOf answers the members of sym's ReturnParameterMemberships, less those another
// feature redefines (KerML 1.1 §8.3.3.1.10 featureMembership, removeRedefinedFeatures).
func (m *Model) ReturnParametersOf(sym *symbols.Symbol) ReturnParameters {
	if m == nil || sym == nil {
		return ReturnParameters{}
	}
	// A result parameter redefines the result of each general (KerML 1.1 §8.3.3.3.4 checkFeatureResultRedefinition).
	result := func(general []*symbols.Symbol) []*symbols.Symbol { return general[:min(len(general), 1)] }
	held := m.featuresHeldBy(sym, isResultParameter, result)
	return ReturnParameters{Members: held.members, Found: m.foundIn(sym, held.members), Redefined: held.redefined}
}

func isResultParameter(sym *symbols.Symbol) bool {
	if sym.Recorded() {
		return sym.Facts.Modifiers.Has(symbols.ModResult)
	}
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.IsResult
}
