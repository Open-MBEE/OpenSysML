package passes

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// Messages of the reference-kind rules: a performed action names an action and
// an exhibited state a state (SysML v2 §8.3.16.7 validatePerformActionUsage,
// §8.3.17.6 validateExhibitStateUsage).
const (
	msgReferenceAction  = "Must reference an action."
	msgReferenceState   = "Must reference a state."
	msgReferenceUseCase = "Must reference a use case."
)

// w11aReferenceKinds is the definition family a reference member must name,
// keyed by the keyword that introduces it. A use case and a flow connection are
// actions too, so the family is matched through the definition taxonomy.
var w11aReferenceKinds = map[string]struct {
	kind symbols.SymbolKind
	msg  string
}{
	"perform": {symbols.SymbolActionDef, msgReferenceAction},
	"exhibit": {symbols.SymbolStateDef, msgReferenceState},
	"include": {symbols.SymbolUseCaseDef, msgReferenceUseCase},
}

// w11aInheritedTypingKinds are the usage kinds whose type is constrained by
// their kind and whose typing may be inherited rather than declared: a port is
// typed by port definitions, an action by behaviors and a state by state
// definitions (SysML v2 §8.3.11.4, §8.3.16.6, §8.3.17.5). The occurrence family
// has its own pass (W8D); a declared typing is the type checker's.
var w11aInheritedTypingKinds = map[ast.UsageKind]bool{
	ast.UsagePort:   true,
	ast.UsageAction: true,
	ast.UsageState:  true,
}

// W11AUsageTypingPass checks the kind of a usage's type where the typing is
// inherited through a subsetting, redefinition or reference subsetting, and the
// kind of the feature a `perform`/`exhibit` member references.
type W11AUsageTypingPass struct{}

func (W11AUsageTypingPass) Level() PassLevel { return LevelType }

func (W11AUsageTypingPass) Run(ctx *Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	rootScope := ctx.Index.DocumentRoot(name)
	if rootScope == nil {
		return nil
	}
	c := &w11aUsageChecker{resolver: ctx.Resolver(), model: ctx.Model()}
	kit.WalkSymbols(ctx, rootScope, c.check)
	return c.diags
}

type w11aUsageChecker struct {
	resolver *resolve.Resolver
	model    *semantics.Model
	diags    []diag.Diagnostic
}

func (c *w11aUsageChecker) check(sym *symbols.Symbol) {
	u, ok := sym.Decl.(*ast.Usage)
	if !ok {
		return
	}
	c.checkReference(sym, u)
	c.checkBoundValueTyping(sym, u)
	if !w11aInheritedTypingKinds[u.Kind] {
		return
	}
	msg, code, ok := pilotTypingMessage(declKind{useKind: u.Kind, span: u.Span()})
	if !ok {
		return
	}
	decl := declKind{useKind: u.Kind, direction: u.Direction, keyword: u.Keyword, span: u.Span(), sym: sym}
	types := usageTypesOf(c.model, c.resolver, sym, true, make(map[*symbols.Symbol]bool))
	for _, typ := range types {
		// A declared typing is reported by the type checker, and an
		// unclassified type constrains nothing.
		if typ.declared || typ.sym.Kind == symbols.SymbolUnknown || !isDefKind(typ.sym.Kind) {
			continue
		}
		if redundantUsageType(c.model, types, typ.sym) {
			continue
		}
		if usageTypeAllowed(c.model, c.resolver, decl, typ.sym) {
			continue
		}
		c.diags = append(c.diags, diag.Diagnostic{
			Severity: diag.SeverityError,
			Span:     u.Span(),
			Message:  msg,
			Code:     code,
			Source:   "type",
		})
		return
	}
}

// redundantUsageType reports whether another of the usage's types specializes typ, which
// is then no type of the usage (KerML 1.1 §8.3.3.3.4 deriveFeatureType).
func redundantUsageType(model *semantics.Model, types []w8dUsageType, typ *symbols.Symbol) bool {
	if model == nil {
		return false
	}
	return slices.ContainsFunc(types, func(other w8dUsageType) bool {
		return !symbols.SameElement(other.sym, typ) && model.Conforms(other.sym, typ)
	})
}

// checkBoundValueTyping reports an attribute taking its types from the feature it is bound to
// (`attribute a = c;`, `c` a calculation) when those are no data types, as the pilot does.
func (c *w11aUsageChecker) checkBoundValueTyping(sym *symbols.Symbol, u *ast.Usage) {
	if u.Kind != ast.UsageAttribute || !bindsFeature(u) {
		return
	}
	if len(usageTypesOf(c.model, c.resolver, sym, true, make(map[*symbols.Symbol]bool))) != 0 {
		return
	}
	decl := declKind{useKind: u.Kind, direction: u.Direction, keyword: u.Keyword, span: u.Span(), sym: sym}
	msg, code, ok := pilotTypingMessage(decl)
	if !ok || decl.isReferenceUsage() {
		return
	}
	for _, typ := range c.boundValueTypes(sym, u, map[*symbols.Symbol]bool{sym: true}) {
		if typ.Kind == symbols.SymbolUnknown || !isDefKind(typ.Kind) || usageTypeAllowed(c.model, c.resolver, decl, typ) {
			continue
		}
		c.diags = append(c.diags, diag.Diagnostic{
			Severity: diag.SeverityError,
			Span:     u.Span(),
			Message:  msg,
			Code:     code,
			Source:   "type",
		})
		return
	}
}

// bindsFeature reports whether u takes the types of a feature its value names: the value is a
// feature or a chain, and u specializes it (no `default`, direction or stated specialization).
func bindsFeature(u *ast.Usage) bool {
	switch u.Value.(type) {
	case *ast.FeatureReference, *ast.FeatureChainExpr:
		return resolve.ValuationSpecializes(u)
	}
	return false
}

// boundValueTypes is the types of the feature u is bound to, read through a bound feature that
// takes its own from a binding (`ref r = rig; attribute a = r;`).
func (c *w11aUsageChecker) boundValueTypes(sym *symbols.Symbol, u *ast.Usage, seen map[*symbols.Symbol]bool) []*symbols.Symbol {
	bound, ok := c.resolver.ResolveTarget(kit.ReferenceScope(sym), u.Value)
	if !ok || bound == nil {
		return nil
	}
	return c.featureValueTypes(bound, seen)
}

// featureValueTypes is the types of feature as a value: its own or inherited ones, else those of
// its binding or of a specialized feature's (`ref r = rig; ref s :> r;` types s as rig is typed).
func (c *w11aUsageChecker) featureValueTypes(feature *symbols.Symbol, seen map[*symbols.Symbol]bool) []*symbols.Symbol {
	if !isUsageKind(feature.Kind) || seen[feature] {
		return nil
	}
	seen[feature] = true
	var types []*symbols.Symbol
	for _, typ := range usageTypesOf(c.model, c.resolver, feature, true, make(map[*symbols.Symbol]bool)) {
		types = append(types, typ.sym)
	}
	if decl, ok := feature.Decl.(*ast.Usage); ok && len(types) == 0 && bindsFeature(decl) {
		return c.boundValueTypes(feature, decl, seen)
	}
	types = append(types, c.specializedBindingTypes(feature, seen)...)
	if len(types) != 0 {
		return types
	}
	// A feature stating no type has its kind's base (`action act;` is an Actions::Action).
	return usageKindBases(c.model, c.resolver, feature)
}

// specializedBindingTypes is the types the features that feature subsets, redefines or
// references take from a binding, which usageTypesOf does not read.
func (c *w11aUsageChecker) specializedBindingTypes(feature *symbols.Symbol, seen map[*symbols.Symbol]bool) []*symbols.Symbol {
	decl, ok := feature.Decl.(*ast.Usage)
	if !ok {
		return nil
	}
	var types []*symbols.Symbol
	for _, rel := range decl.Relationships {
		if rel == nil || rel.Target == nil {
			continue
		}
		switch rel.Kind {
		case ast.RelSubsets, ast.RelRedefines, ast.RelReferences:
		default:
			continue
		}
		general, ok := c.resolver.ResolveTarget(kit.ReferenceScope(feature), rel.Target)
		if !ok || general == nil {
			continue
		}
		if general.Kind == symbols.SymbolAlias {
			if resolved, ok := c.resolver.ResolveAliasTarget(general); ok && resolved != nil {
				general = resolved
			}
		}
		if !isUsageKind(general.Kind) || seen[general] {
			continue
		}
		seen[general] = true
		bound, ok := general.Decl.(*ast.Usage)
		if ok && bindsFeature(bound) && len(usageTypesOf(c.model, c.resolver, general, true, make(map[*symbols.Symbol]bool))) == 0 {
			types = append(types, c.boundValueTypes(general, bound, seen)...)
			continue
		}
		types = append(types, c.specializedBindingTypes(general, seen)...)
	}
	return types
}

// checkReference checks that the feature a reference member names is of the kind
// the keyword performs or exhibits, in the reference form `perform p;` and in the
// declared form `perform action f references p;` alike.
func (c *w11aUsageChecker) checkReference(sym *symbols.Symbol, u *ast.Usage) {
	keyword := u.Keyword
	relKind := ast.RelReferences
	switch {
	case u.Kind == ast.UsageUseCase && keyword == "":
		keyword = "include"
		relKind = ast.RelIncludes
	case u.IsPerformedAction():
		keyword = "perform"
	case u.IsExhibitedState():
		keyword = "exhibit"
	}
	want, ok := w11aReferenceKinds[keyword]
	if !ok {
		return
	}
	for _, rel := range u.Relationships {
		if rel == nil || rel.Kind != relKind || rel.Target == nil {
			continue
		}
		target, ok := c.resolver.ResolveTarget(kit.ReferenceScope(sym), rel.Target)
		if !ok || target == nil {
			continue
		}
		if target.Kind == symbols.SymbolAlias {
			if resolved, ok := c.resolver.ResolveAliasTarget(target); ok && resolved != nil {
				target = resolved
			}
		}
		// A reference subsetting names a feature, so a definition is never the
		// use case, action or state the member references.
		kind := w11aFamilyOf(target)
		if target.IsFeature() && (kind == symbols.SymbolUnknown || defKindSpecializes(kind, want.kind)) {
			if keyword == "include" && target.Kind == symbols.SymbolUseCaseUsage {
				c.checkIncludedUseCase(sym, target)
			}
			continue
		}
		c.diags = append(c.diags, diag.Diagnostic{
			Severity: diag.SeverityError,
			Span:     rel.Target.Span(),
			Message:  want.msg,
			Code:     "usage-reference-kind",
			Source:   "type",
		})
	}
}

func (c *w11aUsageChecker) checkIncludedUseCase(usage, target *symbols.Symbol) {
	for _, typ := range usageTypesOf(c.model, c.resolver, target, true, make(map[*symbols.Symbol]bool)) {
		if typ.sym.Kind == symbols.SymbolUnknown ||
			typ.sym.Kind == symbols.SymbolKerMLType || !isDefKind(typ.sym.Kind) {
			continue
		}
		if compatibleTyping(ast.UsageUseCase, typ.sym.Kind) {
			continue
		}
		c.diags = append(c.diags, diag.Diagnostic{
			Severity: diag.SeverityError,
			Span:     usage.Decl.Span(),
			Message:  oneTypeUsageMessages[ast.UsageUseCase],
			Code:     "one-type",
			Source:   "type",
		})
		return
	}
}

// w11aFamilyOf is the definition kind a declaration belongs to: a usage is
// classified by the definition kind that types it.
func w11aFamilyOf(sym *symbols.Symbol) symbols.SymbolKind {
	switch d := sym.Decl.(type) {
	case *ast.Usage:
		return usageWantsDefKind(d.Kind)
	case *ast.Definition:
		return defSymbolKind(d.Kind)
	}
	return symbols.SymbolUnknown
}
