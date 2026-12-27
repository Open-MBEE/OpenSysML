package passes

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// KerMLValidator's message for a referent, chain-expression target or chaining
// feature that is not a valid feature.
const msgReferentIsFeature = "Must be a valid feature"

// FeatureReferencePass checks the features an expression names: a referent must
// be a feature (KerML 8.4.4.6.2/8.4.4.7.2), a featured one must be reachable
// from where it is named (8.3.4.5.2 validateSubsettingFeaturingTypes), and each
// feature of a declared chain must be featured within the one before it
// (8.3.3.3.4 validateFeatureChainingFeatureConformance).
type FeatureReferencePass struct{}

func (FeatureReferencePass) Level() PassLevel { return LevelConstraint }

func (FeatureReferencePass) Run(ctx *Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	rootScope := ctx.Index.DocumentRoot(name)
	if rootScope == nil {
		return nil
	}
	c := &featureReferenceChecker{cc: &constraintChecker{
		model:    ctx.Model(),
		resolver: ctx.Resolver(),
	}}
	w := &kit.Walker{Ctx: ctx}
	w.Walk(rootScope, c.checkSymbol)
	c.walkFilters(rootScope, make(map[*symbols.Scope]bool))
	return append(c.diags, c.cc.diags...)
}

// Operators whose operand may name any element, a type included (`all T`, `x meta T`, `x @@ T`).
var w8cElementOperators = map[ast.OperatorKind]bool{ast.OpAll: true, ast.OpMeta: true, ast.OpMetaAt: true}

// Operators taking a type, not a feature, as an operand.
var w8cTypeOperators = map[ast.OperatorKind]bool{
	ast.OpMeta:    true,
	ast.OpAll:     true,
	ast.OpAs:      true,
	ast.OpIsType:  true,
	ast.OpHasType: true,
	ast.OpAt:      true,
	ast.OpMetaAt:  true,
}

// w8cOwnsVariants reports whether sym's members are variants (enumeration
// literals included), which are owned rather than featured.
func w8cOwnsVariants(sym *symbols.Symbol) bool {
	if sym.Recorded() {
		return sym.Facts.Modifiers.Has(symbols.ModVariation) ||
			sym.Facts.DefKind == ast.DefEnumeration && sym.Facts.Node == symbols.NodeDefinition ||
			sym.Facts.UsageKind == ast.UsageEnumeration && sym.Facts.Node == symbols.NodeUsage
	}
	switch d := sym.Decl.(type) {
	case *ast.Definition:
		return d.IsVariation || d.Kind == ast.DefEnumeration
	case *ast.Usage:
		return d.IsVariation || d.Kind == ast.UsageEnumeration
	}
	return false
}

type featureReferenceChecker struct {
	cc    *constraintChecker
	diags []diag.Diagnostic
}

// refSite is where a reference is written: the declaration owning it, and
// whether it stands in that declaration's body, which the declaration features.
type refSite struct {
	sym                      *symbols.Symbol
	inBody                   bool
	inElementFilter          bool
	transitionEnd            bool
	rejectStatePath          bool
	allowStateDefinitionPath bool
	invocationArgumentValue  bool
	// anonBody is the body of an unnamed action (a loop or branch body, an
	// Actions::Action) the site stands in, which features its members unnamed.
	anonBody *symbols.Scope
	// enclosing is the site of the expression body a body member's own body stands in, whose
	// features that body reaches too.
	enclosing *refSite
}

// accessibleFrom reports whether target is reachable from the site.
func (c *featureReferenceChecker) accessibleFrom(site refSite, target *symbols.Symbol) bool {
	if site.transitionEnd && site.sym != nil && target.Kind == symbols.SymbolStateUsage {
		// A state-usage qualifier grants no access, and a state cannot reach a sibling in its region.
		if site.rejectStatePath || site.sym.Kind == symbols.SymbolStateUsage && target.OwnerScope == site.sym.OwnerScope {
			return false
		}
		if site.allowStateDefinitionPath {
			return true
		}
	}
	if site.inBody && site.sym != nil && c.cc.featuredWithin(target, site.sym) {
		return true
	}
	if c.cc.redefinedAccessible(site.sym, target, map[*symbols.Symbol]bool{}) {
		return true
	}
	return site.enclosing != nil && c.accessibleFrom(*site.enclosing, target)
}

func (c *featureReferenceChecker) checkSymbol(sym *symbols.Symbol) {
	if usage, ok := sym.Decl.(*ast.Usage); ok && c.runDecidedValue(sym.OwnerScope, usage) {
		// Visited from the member the annotation is written in.
		return
	}
	scope := sym.OwnerScope
	if sym.Scope != nil {
		scope = sym.Scope
	}
	switch d := sym.Decl.(type) {
	case *ast.Usage:
		c.checkDeclaredChains(sym, d)
		c.checkBindingEnds(sym, d)
		for _, rel := range d.Relationships {
			if rel == nil || rel.Kind != ast.RelVia {
				continue
			}
			if target, ok := rel.Target.(*ast.QualifiedName); ok {
				scope := c.cc.resolver.RelationshipScope(sym.OwnerScope, sym.Scope, rel)
				c.checkVia(refSite{sym: sym}, scope, target)
			}
		}
		c.walkExpr(refSite{sym: sym}, scope, d.Value)
		c.walkMembers(refSite{sym: sym, inBody: true}, scope, d.Members)
	case *ast.Definition:
		c.walkMembers(refSite{sym: sym, inBody: true}, scope, d.Members)
	}
}

// annotationType is the metadata type whose features the body scope of an
// annotation written as a member restates: `first d then t { @M { p = x; } }`
// or `{ metadata M { p = x; } }`. Nil for any other scope, an annotation
// prefixed to a declaration or written about other elements included.
func (c *featureReferenceChecker) annotationType(body *symbols.Scope) *symbols.Symbol {
	if body == nil || body.Owner() == nil || body.Annotated() != nil {
		return nil
	}
	switch n := body.Node().(type) {
	case *ast.PrefixMetadata:
		if len(n.About) > 0 {
			return nil
		}
		// Resolution links the body to the metadata type it names.
		return body.Owner()
	case *ast.Usage:
		if n.Kind != ast.UsageMetadata || symbols.AnnotatesOthers(n) || body.Owner().OwnerScope == nil {
			return nil
		}
		for _, rel := range n.Relationships {
			if rel == nil || rel.Kind != ast.RelTyping {
				continue
			}
			qn, ok := rel.Target.(*ast.QualifiedName)
			if !ok {
				return nil
			}
			typ, ok := c.cc.resolver.ResolveQualified(body.Owner().OwnerScope, qn)
			if !ok || typ == nil {
				return nil
			}
			if target, aliasOK := c.cc.resolver.ResolveAliasTarget(typ); aliasOK {
				return target
			}
			return typ
		}
	}
	return nil
}

// runDecidedValue reports whether usage, in the annotation body scope body, binds
// a feature the run reads where the annotated member's guards are (Probability's
// p): such a value is visited from that member, not from the metadata type's feature.
func (c *featureReferenceChecker) runDecidedValue(body *symbols.Scope, usage *ast.Usage) bool {
	if c.cc.model == nil || c.cc.resolver == nil || usage.Kind == ast.UsageMetadata {
		return false
	}
	def := c.annotationType(body)
	return def != nil && semantics.RunDecidedMetadataFeature(def, c.cc.model.MetadataBodyTargetOf(def, body, usage))
}

// walkRunDecidedValues visits, from the site of the member annotated, the values
// the annotation body members bind to run-decided features, in the body's scope.
func (c *featureReferenceChecker) walkRunDecidedValues(site refSite, body *symbols.Scope, members []ast.Node) {
	for _, m := range members {
		if mem, ok := m.(*ast.Membership); ok {
			m = mem.Member
		}
		if usage, ok := m.(*ast.Usage); ok && c.runDecidedValue(body, usage) {
			c.walkExpr(site, body, usage.Value)
		}
	}
}

// walkFilters visits every namespace filter in the document's scope tree.
func (c *featureReferenceChecker) walkFilters(scope *symbols.Scope, seen map[*symbols.Scope]bool) {
	if scope == nil || seen[scope] {
		return
	}
	seen[scope] = true
	for _, f := range symbols.NamespaceFiltersIn(scope) {
		c.walkExpr(refSite{inElementFilter: true}, f.Scope, f.Expr)
	}
	for _, f := range symbols.ImportFiltersIn(scope) {
		c.walkExpr(refSite{inElementFilter: true}, f.Scope, f.Expr)
	}
	scope.ForEachMember(func(sym *symbols.Symbol) bool {
		if sym != nil {
			c.walkFilters(sym.Scope, seen)
		}
		return true
	})
}

// walkMembers visits the expressions a body writes outside a declaration of its
// own: constraint conditions, calc results, guards and assignments. A nested
// declaration is a symbol and is visited as one, so it is skipped here.
func (c *featureReferenceChecker) walkMembers(site refSite, scope *symbols.Scope, members []ast.Node) {
	for _, m := range members {
		if mem, ok := m.(*ast.Membership); ok {
			m = mem.Member
		}
		c.walkMember(site, scope, m)
	}
}

// walkMember visits one body member. Members owning a scope of their own resolve
// their expressions in it, as the type checker does.
func (c *featureReferenceChecker) walkMember(site refSite, scope *symbols.Scope, m ast.Node) {
	switch n := m.(type) {
	case *ast.ConstraintMember:
		c.walkExpr(site, scope, n.Expression)
		c.walkConstraintBody(site, scope, n, n.Body)
	case *ast.AssumeMember:
		c.walkExpr(site, scope, n.Expression)
		c.walkExpr(site, scope, n.Value)
		c.walkConstraintBody(site, scope, n, n.Body)
	case *ast.RequireMember:
		c.walkExpr(site, scope, n.Expression)
		c.walkExpr(site, scope, n.Value)
		c.walkConstraintBody(site, scope, n, n.Body)
	case *ast.SubjectMember:
		c.walkExpr(site, scope, n.BindingExpr)
	case *ast.AssignmentActionNode:
		c.walkAssignmentTarget(site, scope, n.Target)
		c.walkExpr(site, scope, n.Value)
		body := childScopeOr(scope, n)
		c.walkMembers(siteForActionBody(site, scope, body), body, n.Members)
	case *ast.ActionExecutionNode:
		c.walkExpr(site, scope, n.Expression)
	case *ast.IfActionNode:
		c.walkExpr(site, scope, n.Condition)
		for _, branch := range n.Branches() {
			c.walkMember(site, scope, branch)
		}
	case *ast.IfBranchNode:
		body := childScopeOr(scope, n)
		c.walkMembers(siteForActionBody(site, scope, body), body, n.Body)
	case *ast.WhileLoopActionNode:
		body := childScopeOr(scope, n)
		c.walkExpr(site, body.LoopSequence(scope), n.Collection)
		c.walkExpr(site, body.LoopGuard(), n.Condition)
		c.walkExpr(site, body.LoopGuard(), n.Until)
		c.walkMembers(siteForActionBody(site, scope, body), body, n.Body)
	case *ast.TransitionMember:
		c.walkTransition(site, scope, n)
	case *ast.StateNode:
		body := childScopeOr(scope, n)
		bodySite := siteForBody(site, scope, body)
		c.walkMembers(bodySite, body, n.Entry)
		c.walkMembers(bodySite, body, n.Do)
		c.walkMembers(bodySite, body, n.Exit)
		c.walkMembers(bodySite, body, n.Substates)
		for _, region := range n.Regions {
			c.walkMember(bodySite, body, region)
		}
	case *ast.StateRegion:
		body := childScopeOr(scope, n)
		c.walkMembers(siteForBody(site, scope, body), body, n.States)
	case *ast.InitialNode:
		c.checkActionEnd(site, scope, n.First)
		c.checkActionEnd(site, scope, n.Successor)
		c.walkMembers(site, childScopeOr(scope, n), n.Members)
	case *ast.ControlFlowEdge:
		if !n.SourceImplied {
			c.checkActionEnd(site, scope, n.Source)
		}
		if !n.TargetImplied {
			c.checkActionEnd(site, scope, n.Target)
		}
	case *ast.SuccessionEdge:
		c.walkSuccession(site, scope, n)
	case *ast.PrefixMetadata:
		c.walkRunDecidedValues(site, childScopeOr(scope, n), n.Body)
	case *ast.Usage:
		switch n.Kind {
		case ast.UsageMetadata:
			c.walkRunDecidedValues(site, childScopeOr(scope, n), n.Members)
		case ast.UsageSuccession:
			for _, end := range n.ConnectorEnds {
				if end != nil {
					c.checkActionEnd(site, scope, end.AttachedTarget())
				}
			}
		}
	case *ast.ForkNode, *ast.JoinNode, *ast.MergeNode, *ast.DecisionNode:
		c.walkMembers(site, childScopeOr(scope, m), ast.NodeBodyMembers(m))
	case *ast.SendStatement:
		c.walkSend(site, scope, n)
	case *ast.EntryMember:
		c.walkMembers(site, scope, n.Actions)
	case *ast.DoMember:
		c.walkMembers(site, scope, n.Actions)
	case *ast.ExitMember:
		c.walkMembers(site, scope, n.Actions)
	default:
		// A bare expression member is a body's implicit result, as in a calc
		// body whose result is its last expression.
		c.walkExpr(site, scope, m)
	}
}

// walkTransition checks a transition's ends and via port, then its guard,
// effect and body, which are the transition's own and reach its features, the
// payload parameter its trigger declares included.
func (c *featureReferenceChecker) walkTransition(site refSite, scope *symbols.Scope, n *ast.TransitionMember) {
	c.checkVia(site, scope, n.Via)
	c.checkTransitionEndpoint(site, scope, n.Source)
	c.checkTransitionEndpoint(site, scope, n.Target)
	if change, ok := n.Trigger.(*ast.ChangeEvent); ok {
		c.walkExpr(site, scope, change.Condition)
	}
	body := symbols.TriggerScope(scope, n)
	if body != scope {
		if owner := body.Owner(); owner != nil {
			site = refSite{sym: owner, inBody: true}
		}
	}
	c.walkExpr(site, body, n.Guard)
	c.walkMembers(site, body, n.Effect)
	c.walkMembers(site, body, n.Members)
}

// walkSuccession checks the stated ends of a succession: as transition ends in
// a state body, as connector ends elsewhere.
func (c *featureReferenceChecker) walkSuccession(site refSite, scope *symbols.Scope, n *ast.SuccessionEdge) {
	if inStateBody(site) {
		if !n.SourceImplied {
			c.checkTransitionEndpoint(site, scope, n.Source)
		}
		if !n.TargetImplied {
			c.checkTransitionEndpoint(site, scope, n.Target)
		}
	} else {
		if !n.SourceImplied {
			c.checkActionEnd(site, scope, n.Source)
		}
		if !n.TargetImplied {
			c.checkActionEnd(site, scope, n.Target)
		}
	}
	c.walkMembers(site, childScopeOr(scope, n), n.Members)
}

// inStateBody reports whether the site is the body of a state, whose
// successions are transitions.
func inStateBody(site refSite) bool {
	return site.sym != nil && (site.sym.Kind == symbols.SymbolStateDef || site.sym.Kind == symbols.SymbolStateUsage)
}

// checkActionEnd checks a succession end as the connector end it is: its first
// feature must be featured within the succession's action (KerML 8.3.4.5.3).
func (c *featureReferenceChecker) checkActionEnd(site refSite, scope *symbols.Scope, ref ast.Node) {
	if ref == nil || !site.inBody || inStateBody(site) || (site.sym == nil && site.anonBody == nil) {
		return
	}
	for {
		chain, ok := ref.(*ast.FeatureChainExpr)
		if !ok {
			break
		}
		ref = chain.Operand
	}
	name := ast.AsQualifiedName(ref)
	if name == nil {
		return
	}
	for i := 1; i < len(name.Parts); i++ {
		if name.Parts[i].Chained {
			name = qualifiedNamePrefix(name, i)
			break
		}
	}
	target, ok := c.cc.resolver.ResolveTarget(scope, name)
	if !ok || target == nil || !isUsageKind(target.Kind) || target == site.sym {
		return
	}
	if c.cc.resolver.IsBaseThat(target) || semantics.DeclaresVariant(target) {
		return
	}
	ctxs := c.cc.featuringRestrictions(target)
	if len(ctxs) == 0 {
		return
	}
	for _, ctx := range ctxs {
		if w8cOwnsVariants(ctx) {
			return
		}
	}
	if c.endFeaturedWithin(site, target) {
		return
	}
	c.diags = append(c.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     name.Span(),
		Message:  msgSubsettingFeaturingTypes,
		Code:     "feature-reference-featuring-types",
		Source:   "constraint",
	})
}

// walkSend checks a send's message, target (a via port by name), receiver and body.
func (c *featureReferenceChecker) walkSend(site refSite, scope *symbols.Scope, n *ast.SendStatement) {
	c.walkExpr(site, scope, n.Message)
	if target, ok := n.Target.(*ast.QualifiedName); ok && n.IsVia {
		c.checkVia(site, scope, target)
	} else {
		c.walkExpr(site, scope, n.Target)
	}
	c.walkExpr(site, scope, n.Receiver)
	body := childScopeOr(scope, n)
	c.walkMembers(siteForActionBody(site, scope, body), body, n.Members)
}

// checkVia checks only the head of a via path. Chained segments are features
// of that head and are resolved by the routing semantics rather than this
// accessibility rule.
func (c *featureReferenceChecker) checkVia(site refSite, scope *symbols.Scope, qn *ast.QualifiedName) {
	if qn == nil || len(qn.Parts) == 0 {
		return
	}
	end := len(qn.Parts)
	for i, part := range qn.Parts {
		if part.Chained {
			end = i
			break
		}
	}
	if end == 0 {
		return
	}
	head := &ast.QualifiedName{
		Global: qn.Global,
		Parts:  append([]ast.NameSegment(nil), qn.Parts[:end]...),
	}
	head.NodeSpan = qn.Span()
	if target, ok := c.cc.resolver.ResolveTarget(scope, head); ok &&
		site.sym != nil && target.OwnerScope == site.sym.Scope {
		return
	}
	c.checkReferent(site, scope, head, qn.Span())
}

// walkConstraintBody visits a nested constraint's body from the constraint usage
// the member owns, whose own parameters the body reads.
func (c *featureReferenceChecker) walkConstraintBody(site refSite, scope *symbols.Scope, decl ast.Node, body []ast.Node) {
	inner := symbols.ConstraintBodyScope(scope, decl)
	if inner != scope {
		if owner := inner.Owner(); owner != nil {
			site = refSite{sym: owner, inBody: true}
		}
	}
	c.walkMembers(site, inner, body)
}

// walkExpr visits the references an expression names. Nested declarations are
// symbols of their own and are visited as such.
func (c *featureReferenceChecker) walkExpr(site refSite, scope *symbols.Scope, n ast.Node) {
	switch e := n.(type) {
	case nil:
		return
	case *ast.FeatureReference:
		c.checkReferent(site, scope, e, e.Span())
	case *ast.FeatureChainExpr:
		c.walkExpr(site, scope, e.Operand)
		span := e.Span()
		if e.Member != nil {
			span = e.Member.Span()
		}
		c.checkReferent(site, scope, e, span)
	case *ast.OperatorExpr:
		// These take an element, a type's name included; a classification or cast
		// keeps its type in TypeRef, so its operand is an expression to walk.
		if w8cElementOperators[e.Operator] {
			return
		}
		for _, o := range e.Operands {
			c.walkExpr(site, scope, o)
		}
	case *ast.IndexExpr:
		c.walkExpr(site, scope, e.Operand)
		c.walkExpr(site, scope, e.Index)
	case *ast.InvocationExpr:
		c.walkInvocation(site, scope, e)
	case *ast.ConstructorExpr:
		// The arguments are features of the result redefining the type's; one
		// binding a feature bound with `=` overrides it (validateFeatureValueOverriding).
		c.cc.checkConstructorValueOverriding(scope, e)
		for _, a := range e.Args {
			c.walkExpr(site, scope, a)
		}
		for _, na := range e.NamedArgs {
			c.walkExpr(site, scope, na.Value)
		}
	case *ast.SequenceExpr:
		for _, el := range e.Elements {
			c.walkExpr(site, scope, el)
		}
	case *ast.CollectExpr:
		c.walkExpr(site, scope, e.Operand)
		c.walkExpr(site, scope, e.Body)
	case *ast.SelectExpr:
		c.walkExpr(site, scope, e.Operand)
		c.walkExpr(site, scope, e.Body)
	case *ast.BodyExpr:
		c.walkBodyExpr(site, scope, e)
	}
}

// walkInvocation visits an invocation's arguments, each as a value given to a parameter; the
// expression a document query column takes is not one.
func (c *featureReferenceChecker) walkInvocation(site refSite, scope *symbols.Scope, e *ast.InvocationExpr) {
	column := c.isDocumentQueryColumn(scope, e)
	site.invocationArgumentValue = true
	for i, arg := range e.Args {
		if column && i == 1 {
			continue
		}
		c.walkExpr(site, scope, arg)
	}
	for _, arg := range e.NamedArgs {
		if column && namedArgumentIs(arg.Name, "expression") {
			continue
		}
		c.walkExpr(site, scope, arg.Value)
	}
}

// walkBodyExpr visits a body expression's parameters, declarations and result in the body's scope.
func (c *featureReferenceChecker) walkBodyExpr(site refSite, scope *symbols.Scope, e *ast.BodyExpr) {
	body := enclosingBodyExprScope(scope, e)
	// What a body names is its own expression's referent, not the argument the body stands as.
	site.invocationArgumentValue = false
	for i := range e.Params {
		c.walkExpr(site, body, e.Params[i].Value)
		// A parameter's own body is featured by the parameter, and reaches what the body does.
		inner, paramSite := symbols.BodyParamScope(body, &e.Params[i]), site
		if inner != body && inner.Owner() != nil {
			paramSite = refSite{sym: inner.Owner(), inBody: true, enclosing: &site}
		}
		c.walkBodyDeclarations(paramSite, inner, e.Params[i].Members)
	}
	c.walkBodyDeclarations(site, body, e.Members)
	c.walkExpr(site, body, e.Result)
}

// enclosingBodyExprScope is the scope of a body written in scope: a declaration's value is walked
// in the declaration's own scope, and its bodies are scoped beside it.
func enclosingBodyExprScope(scope *symbols.Scope, e *ast.BodyExpr) *symbols.Scope {
	for s := scope; s != nil; s = s.Parent() {
		if body := symbols.BodyExprScope(s, e); body != s {
			return body
		}
	}
	return scope
}

// walkBodyDeclarations is walkMembers for an expression body, whose declarations are no symbols
// visited on their own: the value and the body of each are visited here.
func (c *featureReferenceChecker) walkBodyDeclarations(site refSite, scope *symbols.Scope, members []ast.Node) {
	for _, m := range members {
		if mem, ok := m.(*ast.Membership); ok {
			m = mem.Member
		}
		usage, ok := m.(*ast.Usage)
		if !ok {
			c.walkMember(site, scope, m)
			continue
		}
		inner, bodySite := childScopeOr(scope, usage), site
		for _, sym := range scope.AllMembers() {
			// The declaration's own body features its members, as a symbol visited on its own has it.
			if sym != nil && sym.Decl == ast.Node(usage) && sym.Scope != nil {
				inner, bodySite = sym.Scope, refSite{sym: sym, inBody: true, enclosing: &site}
			}
		}
		c.walkExpr(site, inner, usage.Value)
		c.walkBodyDeclarations(bodySite, inner, usage.Members)
	}
}

// walkAssignmentTarget checks the prefixes of a chained assignment target.
func (c *featureReferenceChecker) walkAssignmentTarget(site refSite, scope *symbols.Scope, target ast.Node) {
	switch target := target.(type) {
	case *ast.FeatureChainExpr:
		var current ast.Node = target
		for {
			switch chain := current.(type) {
			case *ast.FeatureChainExpr:
				current = chain.Operand
			default:
				c.walkExpr(site, scope, current)
				return
			}
		}
	case *ast.QualifiedName:
		name := target
		for i := 1; i < len(name.Parts); i++ {
			if !name.Parts[i].Chained {
				continue
			}
			head := qualifiedNamePrefix(name, i)
			c.checkReferent(site, scope, head, head.Span())
			return
		}
	}
}

// checkTransitionEndpoint checks the feature prefixes of a transition endpoint.
func (c *featureReferenceChecker) checkTransitionEndpoint(site refSite, scope *symbols.Scope, name *ast.QualifiedName) {
	if name == nil {
		return
	}
	for i := 1; i < len(name.Parts); i++ {
		if !name.Parts[i].Chained {
			continue
		}
		head := qualifiedNamePrefix(name, i)
		endpointSite := site
		endpointSite.transitionEnd = true
		endpointSite.rejectStatePath = transitionPathUsesStateQualification(c, scope, name)
		endpointSite.allowStateDefinitionPath = transitionPathUsesStateDefinitionQualifier(c, scope, name)
		c.checkReferent(endpointSite, scope, head, head.Span())
		return
	}
	endpointSite := site
	endpointSite.transitionEnd = true
	endpointSite.rejectStatePath = transitionPathUsesStateQualification(c, scope, name)
	endpointSite.allowStateDefinitionPath = transitionPathUsesStateDefinitionQualifier(c, scope, name)
	c.checkReferent(endpointSite, scope, name, name.Span())
}

// qualifiedNamePrefix copies the first count parts of name and their source span.
func qualifiedNamePrefix(name *ast.QualifiedName, count int) *ast.QualifiedName {
	parts := append(name.Parts[:0:0], name.Parts[:count]...)
	return &ast.QualifiedName{
		NodeBase: ast.NodeBase{NodeSpan: source.Span{
			Offset: name.Parts[0].Span.Offset,
			Len:    name.Parts[count-1].Span.End() - name.Parts[0].Span.Offset,
		}},
		Global: name.Global,
		Parts:  parts,
	}
}

// transitionPathUsesStateQualification reports whether a path qualifies a state usage.
func transitionPathUsesStateQualification(c *featureReferenceChecker, scope *symbols.Scope, name *ast.QualifiedName) bool {
	for i := 1; i < len(name.Parts); i++ {
		if name.Parts[i].Chained {
			continue
		}
		prefix := qualifiedNamePrefix(name, i)
		target, ok := c.cc.resolver.ResolveQualified(scope, prefix)
		if ok && target != nil && target.Kind == symbols.SymbolStateUsage {
			return true
		}
	}
	return false
}

// transitionPathUsesStateDefinitionQualifier reports whether a path qualifies its state definition.
func transitionPathUsesStateDefinitionQualifier(c *featureReferenceChecker, scope *symbols.Scope, name *ast.QualifiedName) bool {
	if name == nil {
		return false
	}
	target, ok := c.cc.resolver.ResolveTarget(scope, name)
	if !ok || target == nil || target.Kind != symbols.SymbolStateUsage || target.OwnerScope == nil {
		return false
	}
	owner := target.OwnerScope.Owner()
	if owner == nil || owner.Kind != symbols.SymbolStateDef {
		return false
	}
	for i := 1; i < len(name.Parts); i++ {
		if name.Parts[i].Chained {
			continue
		}
		prefix := qualifiedNamePrefix(name, i)
		qualifier, ok := c.cc.resolver.ResolveQualified(scope, prefix)
		if ok && qualifier == owner {
			return true
		}
	}
	return false
}

// isDocumentQueryColumn reports whether invocation names DocumentQueries::Column.
func (c *featureReferenceChecker) isDocumentQueryColumn(scope *symbols.Scope, invocation *ast.InvocationExpr) bool {
	if invocation == nil || invocation.Type == nil || len(invocation.Type.Parts) == 0 ||
		invocation.Type.Parts[len(invocation.Type.Parts)-1].Text != "Column" {
		return false
	}
	target, ok := c.cc.resolver.ResolveInvocationName(scope, invocation.Type)
	if !ok || target == nil {
		return false
	}
	if resolved, aliasOK := c.cc.resolver.ResolveAliasTarget(target); aliasOK {
		target = resolved
	}
	return symbols.HasFQN(target, "DocumentQueries::Column")
}

// namedArgumentIs reports whether name consists of the single part text.
func namedArgumentIs(name *ast.QualifiedName, text string) bool {
	return name != nil && len(name.Parts) == 1 && name.Parts[0].Text == text
}

// siteForBody assigns body references to the symbol that owns the nested scope.
func siteForBody(site refSite, parent, body *symbols.Scope) refSite {
	if body != parent {
		if owner := body.Owner(); owner != nil {
			return refSite{sym: owner, inBody: true}
		}
	}
	return site
}

// siteForActionBody is siteForBody for a loop, branch, send or assignment body, an action of its
// own; unnamed, it is the site's anonBody for the connector ends written in it.
func siteForActionBody(site refSite, parent, body *symbols.Scope) refSite {
	if body == parent {
		return site
	}
	if owner := body.Owner(); owner != nil {
		return refSite{sym: owner, inBody: true}
	}
	site.anonBody = body
	return site
}

// checkReferent reports a referent that is not a feature, or a feature that the
// naming context cannot reach.
func (c *featureReferenceChecker) checkReferent(site refSite, scope *symbols.Scope, ref ast.Node, span source.Span) {
	chain, isChain := ref.(*ast.FeatureChainExpr)
	target, ok := c.cc.resolver.ResolveTarget(scope, ref)
	if !ok || target == nil || target == site.sym {
		return
	}
	if site.invocationArgumentValue && target.Kind == symbols.SymbolCalcUsage {
		return
	}
	if !isUsageKind(target.Kind) && target.Kind != symbols.SymbolMultiplicity {
		if site.invocationArgumentValue {
			return
		}
		c.diags = append(c.diags, diag.Diagnostic{
			Severity: diag.SeverityError,
			Span:     span,
			Message:  msgReferentIsFeature,
			Code:     "feature-reference-referent",
			Source:   "constraint",
		})
		return
	}
	// A chain expression's member answers to the argument's result, not to the
	// naming context (KerML 8.3.4.8.4 validateFeatureChainExpressionConformance).
	if isChain && !site.inElementFilter {
		if !c.chainMemberFeaturedWithin(scope, chain, target) {
			c.diags = append(c.diags, diag.Diagnostic{
				Severity: diag.SeverityError,
				Span:     span,
				Message:  msgReferentIsFeature,
				Code:     "feature-reference-referent",
				Source:   "constraint",
			})
		}
		return
	}
	// In an element filter only a qualified member is checked, like any other reference.
	if isChain && (chain.Member == nil || len(chain.Member.Parts) < 2) {
		return
	}
	// The base usage's `that` is implicit in every usage body, so it is
	// reachable wherever a usage names it.
	if c.cc.resolver.IsBaseThat(target) {
		return
	}
	// A variant is an owned member of its variation, not a feature of it, so
	// it carries no featuring type to be accessible from.
	if semantics.DeclaresVariant(target) {
		return
	}
	// A feature with no featuring type is accessible everywhere, so only a
	// featured one is checked.
	ctxs := c.cc.featuringRestrictions(target)
	if len(ctxs) == 0 {
		return
	}
	for _, ctx := range ctxs {
		if w8cOwnsVariants(ctx) {
			return
		}
	}
	if site.inElementFilter {
		if c.cc.libraryDeclared(target) {
			return
		}
	} else if c.accessibleFrom(site, target) {
		return
	}
	// A feature of an implicit node (an accept parameter's action) has no
	// nameable dot path, and our scoping shares it with sibling nodes (W6C row
	// ~952, a deliberate divergence from the reference).
	if w8cOwnedByImplicitNode(target) || semantics.AcceptPayload(target) {
		return
	}
	c.diags = append(c.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     span,
		Message:  msgSubsettingFeaturingTypes,
		Code:     "feature-reference-featuring-types",
		Source:   "constraint",
	})
}

// w8cOwnedByImplicitNode reports whether target is owned by an unnamed usage,
// which the parser creates for an implicit node such as an accept action.
func w8cOwnedByImplicitNode(target *symbols.Symbol) bool {
	if target == nil || target.OwnerScope == nil {
		return false
	}
	owner := target.OwnerScope.Owner()
	return owner != nil && !owner.Named() && isUsageKind(owner.Kind)
}

// endFeaturedWithin reports whether a connector end's feature is featured within
// the site's action: the named one, or an unnamed body and the Action it is.
func (c *featureReferenceChecker) endFeaturedWithin(site refSite, target *symbols.Symbol) bool {
	if site.anonBody == nil {
		return c.cc.featuredWithin(target, site.sym)
	}
	if target.OwnerScope == site.anonBody {
		return true
	}
	for _, action := range c.cc.resolver.Index().LookupLibrary("Actions::Action") {
		if c.cc.featuredWithin(target, action) {
			return true
		}
	}
	return false
}

// checkBindingEnds checks that each end of a binding names a feature, resolved
// where the binding is declared.
func (c *featureReferenceChecker) checkBindingEnds(sym *symbols.Symbol, d *ast.Usage) {
	if d.Kind != ast.UsageBinding {
		return
	}
	for _, end := range d.ConnectorEnds {
		target := end.AttachedTarget()
		if target == nil {
			continue
		}
		if _, failed := target.(*ast.ErrorNode); failed {
			continue
		}
		c.checkReferent(refSite{sym: sym}, sym.OwnerScope, target, target.Span())
	}
}

// checkDeclaredChains checks the feature chains a usage's header writes; a flow
// end's last segment names the end's nested feature, so only its prefix is a chain.
func (c *featureReferenceChecker) checkDeclaredChains(sym *symbols.Symbol, d *ast.Usage) {
	for _, rel := range d.Relationships {
		if rel != nil {
			c.checkChainTarget(sym.OwnerScope, rel.Target)
		}
	}
	for _, end := range w8dConnectorEndTargets(d) {
		if d.FlowEnds != nil && (end == ast.EndTarget(d.FlowEnds.From) || end == ast.EndTarget(d.FlowEnds.To)) {
			if chain, ok := end.(*ast.FeatureChainExpr); ok {
				c.checkChainTarget(sym.OwnerScope, chain.Operand)
			}
			continue
		}
		c.checkChainTarget(sym.OwnerScope, end)
	}
}

// checkChainTarget checks a relationship target written as a feature chain:
// every chaining feature must be featured within the one before it.
func (c *featureReferenceChecker) checkChainTarget(scope *symbols.Scope, n ast.Node) {
	chain, ok := n.(*ast.FeatureChainExpr)
	if !ok {
		return
	}
	c.checkChainTarget(scope, chain.Operand)
	target, ok := c.cc.resolver.ResolveTarget(scope, chain)
	if !ok || target == nil || !isUsageKind(target.Kind) {
		return
	}
	if !c.chainMemberFeaturedWithin(scope, chain, target) {
		span := chain.Span()
		if chain.Member != nil {
			span = chain.Member.Span()
		}
		c.reportChainMember(span)
	}
}

// chainMemberFeaturedWithin reports whether the chain's last member is featured
// within the feature its operand names; an alias or import may reach one featured elsewhere.
func (c *featureReferenceChecker) chainMemberFeaturedWithin(scope *symbols.Scope, chain *ast.FeatureChainExpr, target *symbols.Symbol) bool {
	if c.cc.resolver.IsBaseThat(target) {
		return true
	}
	if tu, ok := target.Decl.(*ast.Usage); ok && tu.IsVariant {
		return true
	}
	ctxs := c.cc.featuringRestrictions(target)
	if len(ctxs) == 0 {
		return true
	}
	for _, ctx := range ctxs {
		if w8cOwnsVariants(ctx) {
			return true
		}
	}
	prev, ok := c.cc.resolver.ResolveTarget(scope, chain.Operand)
	if !ok || prev == nil || !isUsageKind(prev.Kind) {
		return true
	}
	holders := c.cc.resolver.ChainHolders(scope, prev)
	for _, ctx := range ctxs {
		if !slices.ContainsFunc(holders, func(holder *symbols.Symbol) bool {
			return c.cc.featuringContextConforms(holder, ctx)
		}) {
			return false
		}
	}
	return true
}

func (c *featureReferenceChecker) reportChainMember(span source.Span) {
	c.diags = append(c.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     span,
		Message:  msgReferentIsFeature,
		Code:     "feature-chain-conformance",
		Source:   "constraint",
	})
}
