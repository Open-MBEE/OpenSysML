package passes

import (
	"fmt"

	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// CodeRedefinitionResolvesToNothing marks a `:>>` clause naming no member of the declaring type.
const CodeRedefinitionResolvesToNothing = "redefinition-resolves-to-nothing"

// CodeRedefinitionOutsideInheritance is the lint, outside strict conformance, for the
// redefinitions strict conformance refuses as CodeRedefinitionResolvesToNothing.
const CodeRedefinitionOutsideInheritance = "redefinition-outside-inheritance"

// StrictRedefinitionPass reports targetless redefinitions: an error in strict conformance, a lint otherwise.
// It is an export-integrity check over members, not an extension to the grammar.
type StrictRedefinitionPass struct{}

func (StrictRedefinitionPass) Level() PassLevel { return LevelConstraint }

// Run walks the document's features in strict conformance, and a workspace
// document's for the lint where the caller judges it.
func (StrictRedefinitionPass) Run(ctx *Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	lint := !ctx.Options.Conformance.IsStrict()
	if lint && (!ctx.Options.RedefinitionsOutsideInheritance || ctx.Index.IsLibraryDocument(name)) {
		return nil
	}
	rootScope := ctx.Index.DocumentRoot(name)
	if rootScope == nil {
		return nil
	}
	c := &strictRedefinitionChecker{model: ctx.Model(), resolver: ctx.Resolver(), seen: make(map[*symbols.Symbol]bool), lint: lint}
	c.walk(rootScope)
	return c.diags
}

type strictRedefinitionChecker struct {
	model    *semantics.Model
	resolver *resolve.Resolver
	seen     map[*symbols.Symbol]bool
	// lint reports a finding as the lint rather than the strict error.
	lint  bool
	diags []diag.Diagnostic
}

// walk visits each symbol once, deduping the two keys of a short/primary-name declaration.
func (c *strictRedefinitionChecker) walk(scope *symbols.Scope) {
	if scope == nil {
		return
	}
	scope.ForEachMember(func(sym *symbols.Symbol) bool {
		if sym == nil || c.seen[sym] {
			return true
		}
		c.seen[sym] = true
		c.check(sym)
		c.walk(sym.Scope)
		return true
	})
}

func (c *strictRedefinitionChecker) check(sym *symbols.Symbol) {
	if !sym.IsFeature() {
		return
	}
	for _, rel := range semantics.RelationshipsOf(sym) {
		if rel == nil || rel.Kind != ast.RelRedefines || rel.Target == nil {
			continue
		}
		// Chains and unresolved names are judged by their own rules.
		target := c.model.RelationshipTarget(sym, rel)
		if chainTarget(rel.Target) || target == nil {
			continue
		}
		member, _ := ast.TargetName(rel.Target)
		if member == "" || c.inaccessible(sym, rel, target) {
			continue
		}
		written := ast.AsQualifiedName(rel.Target)
		typ := c.resolvesToNothingIn(c.declaringOwner(sym), sym, target, member, written != nil && len(written.Parts) > 1)
		if typ == nil {
			continue
		}
		if c.lint {
			c.diags = append(c.diags, diag.Diagnostic{
				Severity: diag.SeverityWarning,
				Span:     rel.Target.Span(),
				Message: fmt.Sprintf("%s is no feature %s declares or inherits: the name reaches %s through an import or the enclosing namespace, which strict conformance refuses; redefine a feature of %s, or subset this one instead",
					member, typ.Name, c.model.QualifiedNameOf(target), typ.Name),
				Code:   CodeRedefinitionOutsideInheritance,
				Source: lintSource,
			})
			continue
		}
		c.diags = append(c.diags, diag.Diagnostic{
			Severity: diag.SeverityError,
			Span:     rel.Target.Span(),
			Message:  fmt.Sprintf("member %s redefines nothing resolvable in %s", member, typ.Name),
			Code:     CodeRedefinitionResolvesToNothing,
			Source:   "constraint",
		})
	}
}

// RedefinitionResolvesToNothing reports whether a feature declared in owner, sym when it is
// declared already, would redefine target under the name member with no member of its
// declaring type to redefine, which strict conformance refuses.
func RedefinitionResolvesToNothing(model *semantics.Model, resolver *resolve.Resolver, owner, sym, target *symbols.Symbol, member string, qualified bool) bool {
	if model == nil || owner == nil || target == nil || member == "" {
		return false
	}
	c := &strictRedefinitionChecker{model: model, resolver: resolver}
	return c.resolvesToNothingIn(owner, sym, target, member, qualified) != nil
}

// resolvesToNothingIn returns the type in which member names nothing a feature of owner, sym
// when it is declared, may redefine as target; nil when the redefinition resolves.
func (c *strictRedefinitionChecker) resolvesToNothingIn(owner, sym, target *symbols.Symbol, member string, qualified bool) *symbols.Symbol {
	types, named := c.contextTypes(owner, sym)
	if len(types) == 0 || c.resolvesIn(types, sym, member) ||
		c.declaringScopeProvides(sym, owner, types, target, member, qualified) || c.chainedBaseFeature(types, target) {
		return nil
	}
	if named != nil {
		return named
	}
	return types[0]
}

// declaringOwner is the type or feature that declares sym.
func (c *strictRedefinitionChecker) declaringOwner(sym *symbols.Symbol) *symbols.Symbol {
	owner := c.model.OwningType(sym)
	if owner == nil && sym.OwnerScope != nil {
		owner = sym.OwnerScope.Owner()
	}
	return owner
}

// inaccessible leaves a failed featuring-type check to the always-on redefinition rule.
func (c *strictRedefinitionChecker) inaccessible(sym *symbols.Symbol, rel *ast.Relationship, target *symbols.Symbol) bool {
	if target == nil || target == sym || !target.IsFeature() {
		return false
	}
	accessed := target
	if path := c.model.ChainTargetPath(sym, rel.Kind, rel.Target); len(path) > 0 {
		accessed = path[0]
	}
	return accessed != nil && accessed.IsFeature() && !c.model.CanAccess(sym, accessed)
}

// contextTypes lists the declaring type's members and, for a portion, its occurrence's.
// Only snapshot and timeslice owners contribute an enclosing occurrence's declared type.
func (c *strictRedefinitionChecker) contextTypes(owner, sym *symbols.Symbol) ([]*symbols.Symbol, *symbols.Symbol) {
	set := &contextTypeSet{seen: map[*symbols.Symbol]bool{}}
	c.addContext(set, owner, sym)
	for portionUsage(owner) {
		parent := owner.OwnerScope
		if parent == nil {
			break
		}
		owner = parent.Owner()
		c.addContext(set, owner, sym)
	}
	return set.types, set.named
}

// contextTypeSet collects contextTypes' result: each type once, in the order found.
type contextTypeSet struct {
	types []*symbols.Symbol
	named *symbols.Symbol
	seen  map[*symbols.Symbol]bool
}

// add appends typ unless it is nil or already there, and reports whether it did.
func (s *contextTypeSet) add(typ *symbols.Symbol) bool {
	if typ == nil || s.seen[typ] {
		return false
	}
	s.seen[typ] = true
	s.types = append(s.types, typ)
	return true
}

// addContext adds the types whose members owner's body reads, for the declaration sym in it.
func (c *strictRedefinitionChecker) addContext(set *contextTypeSet, owner, sym *symbols.Symbol) {
	if owner == nil || owner.Kind == symbols.SymbolPackage || owner.Kind == symbols.SymbolNamespace {
		return
	}
	declared := c.model.DeclaredTypes(owner)
	fromTyping := len(declared) > 0
	if !fromTyping {
		declared = []*symbols.Symbol{owner}
	}
	for _, typ := range declared {
		if set.add(typ) && fromTyping && set.named == nil {
			set.named = typ
		}
	}
	for _, ft := range c.model.FeaturingTypes(owner) {
		set.add(ft)
	}
	if featuredByNamed(owner, sym) {
		set.add(sym)
	}
	// A typed usage that redefines or subsets a usage inherits that usage's
	// members, so its own declaring view joins the declared type's.
	if redefinesOrSubsets(owner) {
		set.add(owner)
	}
}

// featuredByNamed reports whether a `featured by` clause of owner names sym. The clause can name
// a nested member whose symbol is still being resolved, so it is matched by name.
func featuredByNamed(owner, sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	for _, rel := range semantics.RelationshipsOf(owner) {
		if rel == nil || rel.Kind != ast.RelFeaturedBy || rel.Target == nil {
			continue
		}
		if written, _ := ast.TargetName(rel.Target); written != "" && (written == sym.Name || written == sym.ShortName) {
			return true
		}
	}
	return false
}

// declaringScopeProvides reports whether the clause's target is a name the
// declaration's scope legitimately supplies, beyond the declaring type's members.
func (c *strictRedefinitionChecker) declaringScopeProvides(sym, owner *symbols.Symbol, types []*symbols.Symbol, target *symbols.Symbol, member string, qualified bool) bool {
	if owner == nil || target == nil || target.OwnerScope == nil {
		return false
	}
	if sym != nil && slices.Contains(types, sym) && slices.Contains(c.model.AllRedefinedFeatures(sym), target) {
		return true
	}
	// A type that contributes members to the context also supplies the target's.
	targetOwner := target.OwnerScope.Owner()
	for _, typ := range types {
		if slices.Contains(c.model.MemberSources(typ), targetOwner) {
			return true
		}
	}
	if slices.Contains(c.model.MemberSources(owner), targetOwner) {
		return true
	}
	if !owner.IsFeature() {
		// A redefinition in a definition may name its enclosing namespace's
		// features, including ones reached by an import (KerML 8.2.3.5.2).
		if c.namespaceProvides(owner.OwnerScope, target, member, qualified) {
			return true
		}
		return target.OwnerScope.Owner() != nil && target.OwnerScope.Owner().Kind == symbols.SymbolPackage
	}
	return c.usageScopeProvides(sym, owner, target, member, qualified)
}

// usageScopeProvides is declaringScopeProvides for a declaration in the body of the usage owner.
func (c *strictRedefinitionChecker) usageScopeProvides(sym, owner, target *symbols.Symbol, member string, qualified bool) bool {
	// A variant reads its enclosing namespace's names. So does a usage with no declared
	// typing, and one that redefines or subsets, which stands in for the original.
	fromNamespace := variantUsage(owner) ||
		!portionUsage(owner) && (len(c.model.DeclaredTypes(owner)) == 0 || redefinesOrSubsets(owner))
	if fromNamespace && c.namespaceProvides(owner.OwnerScope, target, member, qualified) {
		return true
	}
	if !redefinesOrSubsets(owner) {
		// A plain typed usage may name a feature of its enclosing namespace.
		// A portion reads names from the occurrence it portions, not that namespace.
		return !portionUsage(owner) && enclosedByNamespace(owner, target.OwnerScope)
	}
	// A usage that redefines or subsets stands in for the original feature,
	// so the names of the types that enclose it are in its declaration's scope.
	for enc := owner.OwnerScope.Owner(); enc != nil; {
		if c.resolvesInTyped(enc, sym, member) {
			return true
		}
		if enc.OwnerScope == nil {
			break
		}
		enc = enc.OwnerScope.Owner()
	}
	return false
}

// enclosedByNamespace reports whether scope is a package's or namespace's enclosing owner.
func enclosedByNamespace(owner *symbols.Symbol, scope *symbols.Scope) bool {
	for s := owner.OwnerScope; s != nil; s = s.Parent() {
		if s == scope && isNamespace(s.Owner()) {
			return true
		}
	}
	return false
}

// resolvesInTyped reports whether member resolves in enc or in one of its declared types.
func (c *strictRedefinitionChecker) resolvesInTyped(enc, sym *symbols.Symbol, member string) bool {
	if c.resolvesIn([]*symbols.Symbol{enc}, sym, member) {
		return true
	}
	for _, typ := range c.model.DeclaredTypes(enc) {
		if c.resolvesIn([]*symbols.Symbol{typ}, sym, member) {
			return true
		}
	}
	return false
}

// isNamespace reports whether sym is a package or namespace rather than a type.
func isNamespace(sym *symbols.Symbol) bool {
	return sym != nil && (sym.Kind == symbols.SymbolPackage || sym.Kind == symbols.SymbolNamespace)
}

// variantUsage reports whether a usage is a variant of an enclosing variation;
// a variant inherits the variation's naming context.
func variantUsage(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Recorded() && sym.Facts != nil {
		return sym.Facts.Modifiers.Has(symbols.ModVariant)
	}
	u, ok := sym.Decl.(*ast.Usage)
	return ok && u.IsVariant
}

// namespaceProvides reports whether target is the name member in a scope or one of its ancestors,
// a feature reached by an import, an alias or a qualified name, which names what an import would, included.
func (c *strictRedefinitionChecker) namespaceProvides(scope *symbols.Scope, target *symbols.Symbol, member string, qualified bool) bool {
	if qualified {
		return true
	}
	for scope != nil {
		if target.OwnerScope == scope {
			return true
		}
		if c.resolver != nil {
			found, ok := c.resolver.LookupName(scope, member)
			if aliased, isAlias := c.resolver.ResolveAliasTarget(found); ok && isAlias && aliased != nil {
				found = aliased
			}
			if ok && found == target {
				return true
			}
		}
		scope = scope.Parent()
	}
	return false
}

// chainedBaseFeature reports whether target is a chain leaf declared by the
// hierarchy: `Anything::self` chains `things.that`.
func (c *strictRedefinitionChecker) chainedBaseFeature(types []*symbols.Symbol, target *symbols.Symbol) bool {
	var found bool
	visit := func(src *symbols.Symbol) {
		if found || src == nil || src.Scope == nil {
			return
		}
		src.Scope.ForEachMember(func(feature *symbols.Symbol) bool {
			if feature == nil {
				return true
			}
			for _, rel := range semantics.RelationshipsOf(feature) {
				if rel == nil || rel.Kind != ast.RelChains || rel.Target == nil {
					continue
				}
				if _, ok := rel.Target.(*ast.FeatureChainExpr); !ok {
					continue
				}
				path := c.model.ChainTargetPath(feature, rel.Kind, rel.Target)
				if len(path) > 1 && path[len(path)-1] == target {
					found = true
					return false
				}
			}
			return true
		})
	}
	for _, typ := range types {
		visit(typ)
		for _, src := range c.model.MemberSources(typ) {
			visit(src)
		}
	}
	return found
}

// resolvesIn checks the declaring member view, which suspends the mask the clause itself causes.
func (c *strictRedefinitionChecker) resolvesIn(types []*symbols.Symbol, sym *symbols.Symbol, member string) bool {
	for _, typ := range types {
		if typ == nil {
			continue
		}
		for _, m := range c.model.MembersOfDeclaring(typ, sym) {
			if m.Name == member || m.ShortName == member {
				return true
			}
		}
	}
	return false
}

// portionUsage reports a snapshot or timeslice, whose names read from its occurrence.
func portionUsage(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Recorded() {
		return sym.Facts != nil && sym.Facts.Modifiers.Has(symbols.ModPortion)
	}
	u, ok := sym.Decl.(*ast.Usage)
	return ok && u.Portion != ast.PortionNone
}

// redefinesOrSubsets reports whether a usage redefines or subsets: both make
// the target's features members of the usage.
func redefinesOrSubsets(sym *symbols.Symbol) bool {
	if sym == nil || !sym.IsFeature() {
		return false
	}
	if sym.Recorded() {
		if len(sym.Facts.Redefines) > 0 || !sym.Facts.References.IsZero() {
			return true
		}
		for _, rel := range sym.Facts.Relationships {
			if rel.Kind == ast.RelRedefines || rel.Kind == ast.RelSubsets || rel.Kind.ReferenceSubsets() {
				return true
			}
		}
		return false
	}
	for _, rel := range semantics.RelationshipsOf(sym) {
		if rel == nil {
			continue
		}
		if rel.Kind == ast.RelRedefines || rel.Kind == ast.RelSubsets || rel.Kind.ReferenceSubsets() {
			return true
		}
	}
	return false
}

// chainTarget reports a chain target, unwrapping a feature reference to its name.
func chainTarget(node ast.Node) bool {
	if ref, ok := node.(*ast.FeatureReference); ok {
		node = ref.Name
	}
	_, ok := node.(*ast.FeatureChainExpr)
	return ok
}
