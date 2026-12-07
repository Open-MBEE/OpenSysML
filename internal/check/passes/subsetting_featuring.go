package passes

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

const msgSubsettingFeaturingTypes = "Must be an accessible feature (use dot notation for nesting)"

// checkSubsettingFeaturingTypes implements KerML validateSubsettingFeaturingTypes:
// a subsetted feature that is featured within some type must be accessible from
// the subsetting feature's featuring context. A redefinition is reported by
// checkRedefinition, so only `:>` is checked here.
func (cc *constraintChecker) checkSubsettingFeaturingTypes(sym *symbols.Symbol) {
	if sym == nil {
		return
	}
	// `specialization subset f :> g;` is the same Subsetting written as a member of its own.
	if rel, ok := sym.Decl.(*ast.RelationshipMember); ok && sym.Kind == symbols.SymbolRelationship {
		if rel.Kind == ast.RelSubsets && rel.Source != nil && rel.Target != nil {
			if subsetting, ok := cc.resolver.ResolveTarget(sym.OwnerScope, rel.Source); ok && subsetting != nil {
				cc.checkSubsettedFeatureAccessible(subsetting, sym.OwnerScope, rel.Target)
			}
		}
		return
	}
	// Only a Subsetting is checked: `:>` between classifiers is a
	// Subclassification, which the rule does not constrain.
	if !isUsageKind(sym.Kind) {
		return
	}
	scope := sym.OwnerScope
	if sym.Scope != nil {
		scope = sym.Scope
	}
	// A ReferenceSubsetting is a Subsetting the rule covers (KerML 8.3.3.3.9). An end is judged by the connector
	// rule; of the forms named by their reference (perform, exhibit, include) only satisfy and verify are judged.
	u, _ := sym.Decl.(*ast.Usage)
	referenceJudged := u != nil && (u.Kind == ast.UsageSatisfy || !u.NamedByReference()) && !w10bIsEndFeature(sym)
	for _, rel := range semantics.RelationshipsOf(sym) {
		if rel == nil || rel.Target == nil ||
			(rel.Kind != ast.RelSubsets && (!referenceJudged || rel.Kind != ast.RelReferences)) {
			continue
		}
		cc.checkSubsettedFeatureAccessible(sym, scope, rel.Target)
	}
}

// checkSubsettedFeatureAccessible reports target, named in scope as a feature sym
// subsets, when sym cannot access it (Model.CanAccess, as checkRedefinition asks).
func (cc *constraintChecker) checkSubsettedFeatureAccessible(sym *symbols.Symbol, scope *symbols.Scope, target ast.Node) {
	if !isUsageKind(sym.Kind) || ast.IsFeatureChain(target) {
		return
	}
	targetNode := target
	if fr, ok := targetNode.(*ast.FeatureReference); ok {
		targetNode = fr.Name
	}
	qn, ok := targetNode.(*ast.QualifiedName)
	if !ok {
		return
	}
	subsetted, ok := cc.resolver.ResolveQualified(scope, qn)
	if !ok || subsetted == nil || subsetted == sym || !isUsageKind(subsetted.Kind) {
		return
	}
	// A package-level feature is featured by Anything, so Feature::canAccess holds for it everywhere;
	// the pilot accepts a feature the library declares from any context as well, which holds here
	// until a standalone `featuring` declaration gives that feature a type of the model's.
	if cc.model.CanAccess(sym, subsetted) && cc.canAccessChainedFrom(sym, subsetted) ||
		cc.libraryDeclared(subsetted) && !cc.standaloneFeatured(subsetted) {
		return
	}
	cc.diags = append(cc.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     target.Span(),
		Message:  msgSubsettingFeaturingTypes,
		Code:     "subsetting-featuring-types",
		Source:   "constraint",
	})
}

// standaloneFeatured reports whether a standalone `featuring` declaration gives feature, or a first
// feature its declared chain leads through, a featuring type other than Base::Anything.
func (cc *constraintChecker) standaloneFeatured(feature *symbols.Symbol) bool {
	seen := map[*symbols.Symbol]bool{}
	for link := feature; link != nil && !seen[link]; link = cc.firstChainingFeature(link) {
		seen[link] = true
		// The library's Base::Anything accepts every type, so a declaration naming it restricts nothing.
		if slices.ContainsFunc(cc.model.StandaloneFeaturingTypes(link), func(t *symbols.Symbol) bool { return !cc.model.IsTopType(t) }) {
			return true
		}
	}
	return false
}

// canAccessChainedFrom reports whether sym can access each first feature a declared chain leads
// through: the chain has that feature's featuring types too (KerML deriveFeatureFeaturingType).
func (cc *constraintChecker) canAccessChainedFrom(sym, chain *symbols.Symbol) bool {
	seen := map[*symbols.Symbol]bool{chain: true}
	for first := cc.firstChainingFeature(chain); first != nil && !seen[first]; first = cc.firstChainingFeature(first) {
		seen[first] = true
		if !cc.model.CanAccess(sym, first) {
			return false
		}
	}
	return true
}
