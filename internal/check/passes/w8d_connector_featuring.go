package passes

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// Pilot KerMLValidator (2026-05) doCheckConnector (validateConnectorTypeFeaturing)
// and checkSubsetting (validateSubsettingFeaturingTypes), which share the message:
// between them they reject every end not featured within the connector's own
// featuring type, whether or not it is reachable outwards.
const msgConnectorTypeFeaturing = "Must be an accessible feature (use dot notation for nesting)"

// w8dConnectorKinds are the usage kinds whose ends the rule constrains by featuring.
// A succession's ends are checked by w8dSuccessionEnds and the state and action passes.
var w8dConnectorKinds = map[ast.UsageKind]bool{
	ast.UsageConnection: true,
	ast.UsageConnector:  true,
	ast.UsageInterface:  true,
	ast.UsageAllocation: true,
	ast.UsageBinding:    true,
	ast.UsageFlow:       true,
}

// W8DConnectorFeaturingPass checks that each end of a connector names a feature
// featured within the connector's own featuring type (KerML 1.0 §8.3.3.3,
// Feature::isFeaturedWithin): a nested feature is reached with dot notation, not
// with `::`.
type W8DConnectorFeaturingPass struct{}

func (W8DConnectorFeaturingPass) Level() PassLevel { return LevelConstraint }

func (W8DConnectorFeaturingPass) Run(ctx *Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	rootScope := ctx.Index.DocumentRoot(name)
	if rootScope == nil {
		return nil
	}
	cc := &constraintChecker{model: ctx.Model(), resolver: ctx.Resolver(), seen: make(map[*symbols.Symbol]bool)}
	var diags []diag.Diagnostic
	kit.WalkSymbols(ctx, rootScope, func(sym *symbols.Symbol) {
		if sym.Kind == symbols.SymbolSuccessionUsage {
			diags = append(diags, w8dSuccessionEnds(cc, sym)...)
			return
		}
		u, ok := sym.Decl.(*ast.Usage)
		if !ok || !w8dConnectorKinds[u.Kind] {
			return
		}
		// A variant is owned by a VariantMembership, not a FeatureMembership, so
		// it has no featuring type of its own and every feature is accessible.
		if semantics.DeclaresVariant(sym) {
			return
		}
		// Ends name features of the connector's owner, so they resolve in the
		// enclosing scope as the resolver does, never to the connector's own ends.
		scope := sym.OwnerScope
		contexts := cc.featuringContexts(sym)
		for _, end := range w8dConnectorEndTargets(u) {
			qn := w8dEndRootName(end)
			if qn == nil {
				continue
			}
			target, ok := cc.resolver.ResolveQualified(scope, qn)
			if !ok || target == nil || target == sym {
				continue
			}
			// A connector relates features; a definition named as an end is
			// a type, which no end can be.
			if !isUsageKind(target.Kind) {
				diags = append(diags, diag.Diagnostic{
					Severity: diag.SeverityError,
					Span:     end.Span(),
					Message:  msgReferentIsFeature,
					Code:     "connector-end-referent",
					Source:   "constraint",
				})
				continue
			}
			// A package-level feature has no featuring type, so every connector
			// reaches it; a variant, an enumeration literal included, is held by a
			// variant membership and has none either.
			if len(cc.featuringRestrictions(target)) == 0 || semantics.IsVariant(target) {
				continue
			}
			if w8dEndAccessible(cc, sym, contexts, target) {
				continue
			}
			diags = append(diags, diag.Diagnostic{
				Severity: diag.SeverityError,
				Span:     end.Span(),
				Message:  msgConnectorTypeFeaturing,
				Code:     "connector-type-featuring",
				Source:   "constraint",
			})
		}
	})
	return diags
}

// w8dSuccessionEnds reports each end of a succession outside an action or state body
// that names no feature: a Succession is a Connector (KerML 1.0 §8.3.4.4).
func w8dSuccessionEnds(cc *constraintChecker, sym *symbols.Symbol) []diag.Diagnostic {
	scope := sym.OwnerScope
	owner := scope.Owner()
	if owner != nil && w8dSuccessionEndsCheckedByOwner(owner) {
		return nil
	}
	var diags []diag.Diagnostic
	for _, succession := range cc.model.DeclaredSuccessions(scope, owner, []ast.Node{sym.Decl}) {
		for _, end := range []semantics.ActionSuccessionEnd{succession.Source, succession.Target} {
			if end.Symbol == nil || end.Symbol == sym || isUsageKind(end.Symbol.Kind) {
				continue
			}
			diags = append(diags, diag.Diagnostic{
				Severity: diag.SeverityError,
				Span:     end.Span,
				Message:  msgReferentIsFeature,
				Code:     "connector-end-referent",
				Source:   "constraint",
			})
		}
	}
	return diags
}

// w8dSuccessionEndsCheckedByOwner reports whether the action endpoint or the
// state vertex pass already rejects a type named as an end in owner's body.
func w8dSuccessionEndsCheckedByOwner(owner *symbols.Symbol) bool {
	switch decl := owner.Decl.(type) {
	case *ast.Definition:
		return decl.Kind == ast.DefAction || decl.Kind == ast.DefState
	case *ast.Usage:
		return decl.Kind == ast.UsageAction || decl.Kind == ast.UsageState
	}
	return false
}

// w8dEndAccessible reports whether a featured end target is featured within
// every featuring type of the connector, which is what the rule demands. A
// connector with no featuring type (one owned by a package) reaches only
// features that have none (FeatureUtil.canAccess: isFeaturedWithin(null)), so
// a featured target is out of its reach however it is spelled.
func w8dEndAccessible(cc *constraintChecker, connector *symbols.Symbol, contexts []*symbols.Symbol, target *symbols.Symbol) bool {
	if len(contexts) == 0 {
		return false
	}
	// A `member` connector has no owning type: the types it declares are all its featuring types.
	owner := cc.model.OwningType(connector)
	declared, _ := cc.featuringOwners(connector)
	for _, t := range contexts {
		if t == owner && !cc.featuredWithinImplied(target, connector) {
			return false
		}
		if (t != owner || slices.Contains(declared, t)) && !cc.featuredWithin(target, t) {
			return false
		}
	}
	return true
}

// w8dConnectorEndTargets returns the nodes naming the connector's ends: the end
// clauses of `connect`/`flow`, and for a binding the `bind` end plus the feature
// on the other side of `=`.
func w8dConnectorEndTargets(u *ast.Usage) []ast.Node {
	var ends []ast.Node
	for _, ce := range u.ConnectorEnds {
		if target := ce.AttachedTarget(); target != nil {
			ends = append(ends, target)
		}
	}
	if u.FlowEnds != nil {
		if u.FlowEnds.From != nil {
			ends = append(ends, ast.EndTarget(u.FlowEnds.From))
		}
		if u.FlowEnds.To != nil {
			ends = append(ends, ast.EndTarget(u.FlowEnds.To))
		}
	}
	return ends
}

// w8dEndRootName returns the name whose accessibility decides the end's: the
// root of a feature chain, since the chain's later segments are reached through
// it, and otherwise the qualified name itself.
func w8dEndRootName(end ast.Node) *ast.QualifiedName {
	switch n := end.(type) {
	case *ast.QualifiedName:
		return n
	case *ast.FeatureReference:
		return w8dEndRootName(n.Name)
	case *ast.FeatureChainExpr:
		return w8dEndRootName(n.Operand)
	}
	return nil
}
