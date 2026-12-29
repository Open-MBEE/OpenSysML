package semantics

import (
	"maps"
	"slices"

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
	// Redefined are those its generals pass on that a feature of its own keeps it from inheriting.
	Redefined []*symbols.Symbol
}

// ReturnParametersOf answers the members of sym's ReturnParameterMemberships, less those another
// feature redefines (KerML 1.1 §8.3.3.1.10 featureMembership, removeRedefinedFeatures).
func (m *Model) ReturnParametersOf(sym *symbols.Symbol) ReturnParameters {
	if m == nil || sym == nil {
		return ReturnParameters{}
	}
	w := returnParameterWalk{m: m, seen: map[*symbols.Symbol]*inheritableReturns{}}
	return w.visit(sym).ReturnParameters
}

// inheritableReturns are a type's return parameters and the features its members redefine.
type inheritableReturns struct {
	ReturnParameters
	redefined map[*symbols.Symbol]bool
}

type returnParameterWalk struct {
	m    *Model
	seen map[*symbols.Symbol]*inheritableReturns
}

func (w *returnParameterWalk) visit(sym *symbols.Symbol) *inheritableReturns {
	if done, ok := w.seen[sym]; ok {
		return done
	}
	out := &inheritableReturns{redefined: map[*symbols.Symbol]bool{}}
	w.seen[sym] = out // a specialization cycle adds nothing
	owned := slices.DeleteFunc(ownedParameters(sym), func(p parameter) bool { return !p.isResult })
	var inherited, directly []*symbols.Symbol
	for _, general := range w.m.DirectMemberSources(sym) {
		from := w.visit(general)
		for _, r := range from.Members {
			if !slices.Contains(inherited, r) {
				inherited = append(inherited, r)
			}
		}
		maps.Copy(out.redefined, from.redefined)
		// A result parameter redefines the result, the first one, of each general that is a
		// function or expression (KerML 1.1 §8.3.3.3.4 checkFeatureResultRedefinition).
		if len(owned) > 0 && len(from.Members) > 0 {
			directly = append(directly, from.Members[0])
			out.redefined[from.Members[0]] = true
		}
	}
	if len(inherited) > 0 && sym.Scope != nil {
		sym.Scope.ForEachMember(func(member *symbols.Symbol) bool {
			if DeclaresRedefinition(member) {
				directly = append(directly, w.m.DirectRedefinedFeatures(member)...)
				for _, target := range w.m.AllRedefinedFeatures(member) {
					out.redefined[target] = true
				}
			}
			return true
		})
	}
	for _, p := range owned {
		out.Members = append(out.Members, p.sym)
	}
	for _, r := range inherited {
		// One is not inherited where a feature redefines it, or where a feature of sym
		// redefines one it redefines too.
		if out.redefined[r] || slices.ContainsFunc(w.m.AllRedefinedFeatures(r), func(target *symbols.Symbol) bool {
			return slices.Contains(directly, target)
		}) {
			out.Redefined = append(out.Redefined, r)
		} else {
			out.Members = append(out.Members, r)
		}
	}
	return out
}
