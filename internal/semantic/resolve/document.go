package resolve

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"slices"
)

// ResolveDocument walks the document's references and resolves each, recording
// diagnostics on the Resolver. name identifies the document in the index.
func (r *Resolver) ResolveDocument(name string, root *ast.RootNamespace) {
	rootScope := r.idx.DocumentRoot(name)
	if rootScope == nil {
		return
	}
	saved := r.document
	r.document = name
	defer func() { r.document = saved }()
	r.walkMembers(rootScope, membersOf(root))
	r.checkDistinguishability(rootScope)
}

// membersOf returns the top-level members of a RootNamespace.
func membersOf(root *ast.RootNamespace) []ast.Node {
	if root == nil {
		return nil
	}
	return root.Members
}

// walkMembers resolves references in each member, descending into child scopes.
func (r *Resolver) walkMembers(scope *symbols.Scope, members []ast.Node) {
	for _, m := range members {
		decl, _ := unwrapForResolve(m)
		r.resolveDecl(scope, decl)
	}
}

// unwrapForResolve mirrors the builder's unwrapMember: it strips *ast.Membership
// wrappers so we resolve against the inner declaration.
func unwrapForResolve(m ast.Node) (ast.Node, ast.Visibility) {
	switch v := m.(type) {
	case *ast.Membership:
		return v.Member, v.Visibility
	case *ast.Import:
		return v, v.Visibility
	case *ast.Alias:
		return v, v.Visibility
	default:
		return m, ast.VisibilityDefault
	}
}

// resolveDecl resolves references contributed by a single declaration and
// recurses into declarations that own a child scope.
func (r *Resolver) resolveDecl(scope *symbols.Scope, decl ast.Node) {
	// `#M fork f;`, `#M send x;`: an action node's user keywords resolve as any member's do.
	r.resolvePrefixes(scope, decl, ast.ActionNodePrefixes(decl))
	switch {
	case r.resolveNamespaceDecl(scope, decl):
	case r.resolveTypeDecl(scope, decl):
	case r.resolveBehaviorDecl(scope, decl):
	default:
		// A bare expression member is the body's result, as in a calc body
		// whose result is its last expression.
		r.resolveExpr(scope, decl)
	}
}

// resolveNamespaceDecl resolves a namespace-level declaration, reporting
// whether decl was one.
func (r *Resolver) resolveNamespaceDecl(scope *symbols.Scope, decl ast.Node) bool {
	switch d := decl.(type) {
	case *ast.Package:
		r.resolvePrefixes(scope, d, d.Prefixes)
		if child := r.childScope(scope, d); child != nil {
			r.walkMembers(child, d.Members)
			r.checkDistinguishability(child)
		}
		return true
	case *ast.Namespace:
		r.resolvePrefixes(scope, d, d.Prefixes)
		if child := r.childScope(scope, d); child != nil {
			r.walkMembers(child, d.Members)
			r.checkDistinguishability(child)
		}
		return true
	case *ast.Import:
		r.resolveImportTarget(scope, d)
		if d.FilterExpr != nil {
			r.InCondition(func() { r.resolveExpr(scope, d.FilterExpr) })
		}
		return true
	case *ast.Alias:
		r.resolveAliasFor(scope, d.For)
		return true
	case *ast.RelationshipMember:
		// Both ends of a keyword-first relationship name elements, in the scope
		// the relationship is a member of.
		r.resolveRelationshipEnd(scope, d.Source)
		r.resolveRelationshipEnd(scope, d.Target)
		if child := r.childScope(scope, d); child != nil {
			r.walkMembers(child, d.Members)
		}
		return true
	case *ast.Dependency:
		r.resolvePrefixes(scope, d, d.Prefixes)
		for _, c := range d.Clients {
			r.ResolveQualified(scope, c)
		}
		for _, s := range d.Suppliers {
			r.ResolveQualified(scope, s)
		}
		if child := r.childScope(scope, d); child != nil {
			r.walkMembers(child, d.Body)
		}
		return true
	case *ast.MultiplicityDecl:
		r.resolveMultiplicity(scope, d.Range)
		if d.Subsets != nil {
			r.ResolveQualified(scope, d.Subsets)
		}
		if child := r.childScope(scope, d); child != nil {
			r.walkMembers(child, d.Members)
		}
		return true
	case *ast.Comment:
		for _, a := range d.About {
			r.ResolveQualified(scope, a)
		}
		return true
	case *ast.PrefixMetadata:
		// A metadata usage written as a member of its own names its type the same
		// way a prefix does.
		r.resolveMetadataPrefix(scope, scope, d)
		return true
	case *ast.FilterMember:
		r.InCondition(func() { r.resolveExpr(scope, d.Condition) })
		return true
	default:
		return false
	}
}

// resolveTypeDecl resolves a definition, usage or constraint member, reporting
// whether decl was one.
func (r *Resolver) resolveTypeDecl(scope *symbols.Scope, decl ast.Node) bool {
	switch d := decl.(type) {
	case *ast.Definition:
		r.resolvePrefixes(scope, d, d.Prefixes)
		child := r.childScope(scope, d)
		r.resolveHeaderRelationships(scope, child, d, d.Relationships)
		if child != nil {
			r.walkMembers(child, d.Members)
			r.checkDistinguishability(child)
		}
		return true
	case *ast.Usage:
		r.resolvePrefixes(scope, d, d.Prefixes)
		child := r.childScope(scope, d)
		r.resolveHeaderRelationships(scope, child, d, d.Relationships)
		r.resolveMultiplicity(scope, d.Multiplicity)
		// The cross feature is a member of the end (buildCrossFeature), so its
		// head names resolve from the end, as its lazy generals do.
		if cross := d.CrossFeature; cross != nil {
			owner := r.bodyScope(scope, d)
			r.resolveHeaderRelationships(owner, r.childScope(owner, cross), cross, cross.Relationships)
			r.resolveMultiplicity(owner, cross.Multiplicity)
		}
		// An accept node keeps its trigger in the usage's value, and a trigger's
		// names are not all references (see resolveTrigger).
		if d.IsAccept {
			r.resolveTrigger(scope, d.Value)
		} else {
			r.resolveExpr(scope, d.Value)
		}
		if d.Terminates != nil {
			r.resolveExpr(scope, d.Terminates.Target)
		}
		for _, end := range d.ConnectorEnds {
			// ConnectorEnd has both Target and Reference fields
			// Target: primary connector target (part being connected)
			// Reference: optional "references X" clause, or state transition target
			if end == nil {
				continue
			}
			// An end that reference-subsets the feature it attaches to declares
			// its own name (`connect bead references t.bead`), so that name is a
			// declaration, not a reference to resolve.
			_, declaresName := end.DeclaredName()
			// A redefinition names an end of the connector's own type, so it
			// resolves in the connector's scope; everything else an end names —
			// the feature it attaches to, its type — is a feature of the
			// connector's owner and resolves in the enclosing scope.
			endScope := scope
			redefinitionScope := scope
			if inner := r.childScope(scope, d); inner != nil {
				redefinitionScope = inner
			}
			redefines, others := ast.SplitRedefinitions(end.Relationships)
			r.resolveRelationships(redefinitionScope, end, redefines)
			r.resolveRelationships(endScope, end, others)
			endpointKind := d.Kind == ast.UsageSuccession || d.Kind == ast.UsageTransition
			resolveAsEndpoint := endpointKind && symbols.InStateMachine(endScope) && !declaresName
			resolveEnd := func(target ast.Node) {
				// A calc's binding may name its implicit result feature as an end.
				if d.Kind == ast.UsageBinding && isImplicitCalcResult(scope, target) {
					return
				}
				// A machine succession/transition end names a vertex like a transition
				// endpoint, a chained one (`c.c1`) included.
				qn, isName := target.(*ast.QualifiedName)
				_, isChain := target.(*ast.FeatureChainExpr)
				switch {
				case resolveAsEndpoint && (isName || isChain):
					r.ResolveEndpointRef(endScope, target)
				case isName:
					r.ResolveQualified(endScope, qn)
				default:
					r.resolveExpr(endScope, target)
				}
			}
			if end.Target != nil && !declaresName {
				resolveEnd(end.Target)
			}
			if end.Reference != nil {
				resolveEnd(end.Reference)
			}
		}
		if d.FlowEnds != nil {
			r.resolveExpr(scope, d.FlowEnds.From)
			r.resolveExpr(scope, d.FlowEnds.To)
			// The flow owns its payload, so what the payload names is looked up
			// from the flow: its own and inherited features before the enclosing scope.
			payloadScope := scope
			if child != nil {
				payloadScope = child
			}
			r.resolveExpr(payloadScope, d.FlowEnds.Payload)
		}
		if child != nil {
			r.walkMembers(child, d.Members)
			r.checkDistinguishability(child)
		}
		return true
	case *ast.SubjectMember:
		r.resolvePrefixes(scope, d, d.Prefixes)
		if d.TypeRef != nil {
			r.ResolveQualified(scope, d.TypeRef)
		}
		if d.Multiplicity != nil {
			r.resolveExpr(scope, d.Multiplicity.Lower)
			r.resolveExpr(scope, d.Multiplicity.Upper)
		}
		r.resolveRelationships(scope, d, d.Relationships)
		r.resolveExpr(scope, d.BindingExpr)
		if child := r.childScope(scope, d); child != nil {
			r.walkMembers(child, d.Body)
		}
		return true
	case *ast.InitialNode:
		if symbols.FirstNamesSource(d) {
			r.resolveEdgeEnd(scope, d.First, nil, false)
		} else {
			r.resolveInitial(scope, d)
		}
		r.resolveEdgeEnd(scope, d.Successor, nil, false)
		r.resolveExpr(scope, d.Guard)
		r.walkMembers(r.bodyScope(scope, d), d.Members)
		return true
	case *ast.SuccessionEdge:
		r.resolveSuccessionEdge(scope, d)
		r.walkMembers(r.bodyScope(scope, d), d.Members)
		return true
	case *ast.ControlFlowEdge:
		r.resolveControlFlowEdge(scope, d)
		return true
	case *ast.FinalNode:
		// Final nodes have no references
		return true
	case *ast.ForkNode, *ast.JoinNode, *ast.MergeNode, *ast.DecisionNode:
		// The node's name is a label; its body declares features of the node.
		r.walkMembers(r.bodyScope(scope, d), ast.NodeBodyMembers(d))
		return true
	case *ast.ConstraintMember:
		r.resolveExpr(scope, d.Expression)
		r.walkConstraintBody(scope, d, nil, d.Body)
		return true
	case *ast.AssumeMember:
		r.resolvePrefixes(scope, d, d.Prefixes)
		r.resolveCondition(scope, d, d.Expression)
		r.resolveRelationships(scope, d, d.Relationships)
		r.resolveMultiplicity(scope, d.Multiplicity)
		r.resolveExpr(scope, d.Value)
		r.walkConstraintBody(scope, d, r.resolveConstraintReference(scope, d, d.Reference), d.Body)
		return true
	case *ast.RequireMember:
		r.resolvePrefixes(scope, d, d.Prefixes)
		r.resolveCondition(scope, d, d.Expression)
		r.resolveRelationships(scope, d, d.Relationships)
		r.resolveMultiplicity(scope, d.Multiplicity)
		r.resolveExpr(scope, d.Value)
		r.walkConstraintBody(scope, d, r.resolveConstraintReference(scope, d, d.Reference), d.Body)
		return true
	default:
		return false
	}
}

// resolveBehaviorDecl resolves a behavioral member — a state, transition or
// action node — reporting whether decl was one.
func (r *Resolver) resolveBehaviorDecl(scope *symbols.Scope, decl ast.Node) bool {
	switch d := decl.(type) {
	case *ast.EntryMember:
		r.walkMembers(scope, d.Actions)
		return true
	case *ast.DoMember:
		r.walkMembers(scope, d.Actions)
		return true
	case *ast.ExitMember:
		r.walkMembers(scope, d.Actions)
		return true
	case *ast.StateNode:
		// The state's own name is a declaration, not a reference. Its body
		// resolves in the scope the state owns, which holds its substates and
		// regions; features it reads still resolve outward from there.
		body := scope
		if child := r.childScope(scope, d); child != nil {
			body = child
		}
		r.walkMembers(body, d.Entry)
		r.walkMembers(body, d.Do)
		r.walkMembers(body, d.Exit)
		r.walkMembers(body, d.Substates)
		for _, region := range d.Regions {
			r.resolveDecl(body, region)
		}
		return true
	case *ast.StateRegion:
		states := scope
		if child := r.childScope(scope, d); child != nil {
			states = child
		}
		r.walkMembers(states, d.States)
		return true
	case *ast.TransitionMember:
		// Source and target name vertices of the enclosing machine: resolved here,
		// so a misspelled endpoint reports with the other name diagnostics rather
		// than at lowering, which consumes what this resolved.
		// The guard, effect and body resolve against the parameters the
		// transition's call trigger declares, which live in a scope of their own.
		r.ResolveTransitionSource(scope, d)
		r.ResolveEndpoint(scope, d.Target)
		r.resolveTrigger(scope, d.Trigger)
		if d.Via != nil {
			r.resolveVia(scope, d.Via)
		}
		body := symbols.TriggerScope(scope, d)
		r.resolveExpr(body, d.Guard)
		r.walkMembers(body, d.Effect)
		r.walkMembers(body, d.Members)
		return true
	case *ast.SendStatement:
		r.resolveExpr(scope, d.Message)
		if d.IsVia {
			if qn, ok := d.Target.(*ast.QualifiedName); ok {
				r.resolveVia(scope, qn)
			} else {
				r.resolveExpr(scope, d.Target)
			}
		} else {
			r.resolveExpr(scope, d.Target)
		}
		r.resolveExpr(scope, d.Receiver)
		r.walkMembers(r.bodyScope(scope, d), d.Members)
		return true
	case *ast.TerminateStatement:
		r.resolveExpr(scope, d.Target)
		return true
	case *ast.AssignmentActionNode:
		r.resolveExpr(scope, d.Target)
		r.resolveExpr(scope, d.Value)
		r.walkMembers(r.bodyScope(scope, d), d.Members)
		return true
	case *ast.ActionExecutionNode:
		if d.ActionRef != nil {
			r.ResolveQualified(scope, d.ActionRef)
		}
		r.resolveExpr(scope, d.Expression)
		return true
	case *ast.PerformActionNode:
		r.resolveExpr(scope, d.ActionRef)
		return true
	case *ast.WhileLoopActionNode:
		// The loop's condition is checked against its body's declarations (`loop { action charging; }
		// until charging.done`); a `for` collection and variable type resolve outside the body.
		body := scope
		if child := r.childScope(scope, d); child != nil {
			body = child
		}
		r.resolveRelationships(scope, d, d.VariableRelationships)
		r.resolveExpr(scope, d.Collection)
		r.resolveExpr(body.LoopGuard(), d.Condition)
		r.resolveExpr(body.LoopGuard(), d.Until)
		r.walkMembers(body, d.Body)
		return true
	case *ast.IfActionNode:
		// The condition is evaluated before either branch is entered, so it sees
		// the enclosing scope only; each branch owns its body's declarations.
		r.resolveExpr(scope, d.Condition)
		for _, branch := range d.Branches() {
			r.resolveDecl(scope, branch)
		}
		return true
	case *ast.IfBranchNode:
		body := scope
		if child := r.childScope(scope, d); child != nil {
			body = child
		}
		r.walkMembers(body, d.Body)
		return true
	default:
		return false
	}
}

func isImplicitCalcResult(scope *symbols.Scope, node ast.Node) bool {
	owner := scope.Owner()
	if owner == nil {
		return false
	}
	switch decl := owner.Decl.(type) {
	case *ast.Definition:
		if decl.Kind != ast.DefCalc {
			return false
		}
	case *ast.Usage:
		if decl.Kind != ast.UsageCalc {
			return false
		}
	default:
		return false
	}
	var name string
	switch ref := node.(type) {
	case *ast.FeatureReference:
		if ref.Name == nil || len(ref.Name.Parts) != 1 {
			return false
		}
		name = ref.Name.Parts[0].Text
	case *ast.QualifiedName:
		if len(ref.Parts) != 1 {
			return false
		}
		name = ref.Parts[0].Text
	default:
		return false
	}
	return name == "result"
}

// resolveTrigger resolves the references a transition trigger carries.
//
// Bare names in the OpenSysML transition spelling `when` are injected
// signals, so they remain unresolved here.
// A bare name after `accept` is a typed payload usage and resolves normally.
func (r *Resolver) resolveTrigger(scope *symbols.Scope, trigger ast.Node) {
	switch t := trigger.(type) {
	case nil:
		return
	case *ast.TimeEvent:
		r.resolveExpr(scope, t.Duration)
	case *ast.ChangeEvent:
		r.resolveExpr(scope, t.Condition)
	case *ast.AcceptEvent:
		// The payload of an accept names a type, and `:> f` an event feature,
		// as the pinned validator resolves them; a bare `when` name does not.
		if t.SignalType != nil {
			r.resolveQualified(scope, t.SignalType, nil)
		}
		if qn := ast.AsQualifiedName(t.Subsets); qn != nil {
			r.resolveQualified(scope, qn, nil)
		} else if t.Subsets != nil {
			r.resolveExpr(scope, t.Subsets)
		}
		if t.Payload != nil {
			r.resolveDecl(scope, t.Payload)
		}
	case *ast.Usage:
		// Typed and named payload usages resolve their typing like any other
		// declaration's; a bare `when` name is handled separately below.
		r.resolveDecl(scope, t)
	case *ast.QualifiedName, *ast.FeatureReference, *ast.CallEvent:
		// Signal and call triggers name events, not model elements.
	default:
		r.resolveExpr(scope, trigger)
	}
}

// childScope finds the child scope whose node is decl.
func (r *Resolver) childScope(scope *symbols.Scope, decl ast.Node) *symbols.Scope {
	return scope.ChildFor(decl)
}

// bodyScope is the scope the body of an action node resolves against: its own
// where the builder gave it one, and the enclosing scope otherwise.
func (r *Resolver) bodyScope(scope *symbols.Scope, node ast.Node) *symbols.Scope {
	if child := r.childScope(scope, node); child != nil {
		return child
	}
	return scope
}

// PrefixScope returns the scope in which prefix metadata on decl resolves.
func (r *Resolver) PrefixScope(scope *symbols.Scope, decl ast.Node) *symbols.Scope {
	return r.bodyScope(scope, decl)
}

// resolvePrefixes resolves the prefix annotations of decl, a member of scope.
// The annotated element owns them (KerML 8.2.4.2 PrefixMetadataMember), so
// their names resolve in its own scope.
func (r *Resolver) resolvePrefixes(scope *symbols.Scope, decl ast.Node, prefixes []*ast.PrefixMetadata) {
	names := r.bodyScope(scope, decl)
	for _, p := range prefixes {
		r.resolveMetadataPrefix(names, scope, p)
	}
}

// resolveMetadataPrefix resolves an annotation whose names are read in names
// and whose body scope, if any, the builder hung off parent.
func (r *Resolver) resolveMetadataPrefix(names, parent *symbols.Scope, prefix *ast.PrefixMetadata) {
	if prefix == nil {
		return
	}
	for _, a := range prefix.About {
		r.ResolveQualified(names, a)
	}
	owner := r.metadataBodyOwner(names, prefix)
	body := parent.ChildFor(prefix)
	if body == nil {
		return
	}
	// Body values resolve against the metadata definition, not the annotated element.
	if !r.idx.FrozenDocument(r.document) {
		linkMetadataBody(body, owner)
	}
	r.resolveMetadataBody(body, prefix.Body)
}

// metadataBodyOwner is the metadata definition the body of prefix resolves against,
// its type read in names; nil when it does not resolve or there is no body.
func (r *Resolver) metadataBodyOwner(names *symbols.Scope, prefix *ast.PrefixMetadata) *symbols.Symbol {
	owner, ok := r.ResolveQualified(names, prefix.Type)
	if !ok || owner == nil || len(prefix.Body) == 0 {
		return nil
	}
	if target, aliasOK := r.ResolveAliasTarget(owner); aliasOK {
		return target
	}
	return owner
}

// linkMetadataBody makes owner, the metadata definition the body resolves against
// now, the body scope's owner; a definition it kept from an earlier build goes.
func linkMetadataBody(body *symbols.Scope, owner *symbols.Symbol) {
	if body.Owner() != owner {
		body.SetOwner(owner)
	}
}

// LinkMetadataBodies sets every annotation body scope's owner as resolving the
// document would, so resolving it afterwards writes nothing to the scope tree.
func (r *Resolver) LinkMetadataBodies(name string) {
	// Shared scope owners were linked before publication.
	if r.idx.FrozenDocument(name) {
		return
	}
	rootScope := r.idx.DocumentRoot(name)
	if rootScope == nil {
		return
	}
	saved := r.document
	r.document = name
	defer func() { r.document = saved }()
	r.linkMetadataBodies(rootScope)
}

func (r *Resolver) linkMetadataBodies(scope *symbols.Scope) {
	for _, child := range scope.Children() {
		if prefix, ok := child.Node().(*ast.PrefixMetadata); ok {
			linkMetadataBody(child, r.metadataBodyOwner(r.bodyScope(scope, child.Annotated()), prefix))
		}
		r.linkMetadataBodies(child)
	}
}

func (r *Resolver) resolveMetadataBody(scope *symbols.Scope, members []ast.Node) {
	for _, member := range members {
		decl, _ := unwrapForResolve(member)
		if decl == nil {
			continue
		}
		r.resolveDecl(scope, decl)
	}
}

// resolveMultiplicity resolves the bounds of a multiplicity, which may name
// features rather than state literals (`[n..m]`).
func (r *Resolver) resolveMultiplicity(scope *symbols.Scope, mult *ast.Multiplicity) {
	if mult == nil {
		return
	}
	r.resolveExpr(scope, mult.Lower)
	r.resolveExpr(scope, mult.Upper)
}

// resolveRelationships resolves each relationship target of decl as a qualified
// name. Redefinitions resolve in the inherited scope, and reference subsettings
// resolve outside decl's own name binding (see refFilter).
func (r *Resolver) resolveRelationships(scope *symbols.Scope, decl ast.Node, rels []*ast.Relationship) {
	var chain chainingClauses
	for _, rel := range rels {
		if rel != nil && rel.Target != nil {
			if rel.Kind == ast.RelChains {
				r.resolveChainsClause(scope, rel, &chain)
				continue
			}
			// Unwrap FeatureReference if needed (relationship targets parsed as expressions)
			target := rel.Target
			if fr, ok := target.(*ast.FeatureReference); ok {
				target = fr.Name
			}

			referencing := rel.Kind.ReferenceSubsets()
			// Special case: redefinitions should resolve in inherited scope
			// Self-subsetting must resolve in the declaration scope so cycle checks see `p4 :> p4`.
			if rel.Kind == ast.RelRedefines || (rel.Kind == ast.RelSubsets && !relationshipTargetsDecl(rel, decl)) {
				if qn, ok := target.(*ast.QualifiedName); ok {
					if rel.Kind == ast.RelSubsets && r.resolveOwnSibling(scope, qn, decl) {
						continue
					}
					r.resolveRedefinition(scope, qn, decl, rel.Kind == ast.RelRedefines)
					continue
				}
				if fc, ok := target.(*ast.FeatureChainExpr); ok && rel.Kind == ast.RelRedefines {
					r.resolveRedefinedChain(scope, fc, decl)
					continue
				}
			}
			if referencing && isImplicitCalcResult(scope, target) {
				continue
			}

			// A reference subsetting resolves its leading segment past the
			// name decl borrows from it; memoizing that result makes the
			// chain walk below see the referenced feature, not decl.
			if referencing {
				hide := referenceFilter(decl, target)
				// A connector end's participant is featured where the connector
				// is, so a feature of the connector itself is not one
				// (KerML 8.3.4.5).
				if u, ok := decl.(*ast.Usage); ok && u.IsEnd && declaresConnector(scope) {
					hide.featuredBy = scope
				}
				if _, ok := target.(*ast.QualifiedName); ok {
					r.resolveTarget(scope, target, hide)
					continue
				}
				r.resolveTarget(scope, leadingName(target), hide)
			}

			// Standard resolution in current scope
			if qn, ok := target.(*ast.QualifiedName); ok {
				if rel.Kind == ast.RelVia {
					r.resolveVia(scope, qn)
				} else {
					r.ResolveQualified(scope, qn)
				}
			} else if fc, ok := target.(*ast.FeatureChainExpr); ok {
				r.resolveFeatureChain(scope, fc)
			}
		}
	}
}

// resolveRelationshipEnd resolves one end of a keyword-first relationship,
// which the notation writes as a name or a feature chain.
func (r *Resolver) resolveRelationshipEnd(scope *symbols.Scope, end ast.Node) {
	switch e := end.(type) {
	case *ast.QualifiedName:
		r.ResolveQualified(scope, e)
	case *ast.FeatureReference:
		r.ResolveQualified(scope, e.Name)
	case *ast.FeatureChainExpr:
		r.resolveFeatureChain(scope, e)
	}
}

func (r *Resolver) resolveHeaderRelationships(parent, header *symbols.Scope, decl ast.Node, rels []*ast.Relationship) {
	if header == nil || header == parent {
		r.resolveRelationships(parent, decl, rels)
		return
	}
	var chain chainingClauses
	for _, rel := range rels {
		if rel == nil || rel.Target == nil {
			continue
		}
		if rel.Kind == ast.RelChains {
			r.resolveChainsClause(r.relationshipScope(parent, header, rel), rel, &chain)
			continue
		}
		r.resolveRelationships(r.relationshipScope(parent, header, rel), decl, []*ast.Relationship{rel})
	}
}

// chainingClauses is the state of a head's `chains` clauses as they resolve in order:
// whether one came before, and the feature it chains last (nil when unresolved).
type chainingClauses struct {
	open bool
	last *symbols.Symbol
}

// resolveChainsClause resolves one `chains` clause: the first in scope, a later one in the
// feature the clause before it chains last (KerML 8.2.3.5.2), which unresolved leaves it unread.
func (r *Resolver) resolveChainsClause(scope *symbols.Scope, rel *ast.Relationship, chain *chainingClauses) {
	target := rel.Target
	if fr, ok := target.(*ast.FeatureReference); ok {
		target = fr.Name
	}
	first := !chain.open
	chain.open = true
	switch {
	case !first && chain.last == nil:
	case !first:
		chain.last = r.resolveChaining(scope, chain.last, target)
	default:
		switch t := target.(type) {
		case *ast.QualifiedName:
			chain.last, _ = r.ResolveQualified(scope, t)
		case *ast.FeatureChainExpr:
			chain.last = r.resolveFeatureChain(scope, t)
		}
	}
}

// resolveChaining reads target's names from previous on, reporting the one that names no member.
func (r *Resolver) resolveChaining(scope *symbols.Scope, previous *symbols.Symbol, target ast.Node) *symbols.Symbol {
	switch t := target.(type) {
	case *ast.FeatureReference:
		return r.resolveChaining(scope, previous, t.Name)
	case *ast.QualifiedName:
		return r.resolveMemberChain(scope, r.chainedFrom(scope, previous), t, t)
	case *ast.FeatureChainExpr:
		return r.chainFrom(scope, t, r.resolveChaining(scope, previous, t.Operand)).sym
	}
	return nil
}

// relationshipScope is the scope a head relationship's target resolves in: the
// declaring element's own when the target opens there, else the enclosing one.
func (r *Resolver) relationshipScope(parent, header *symbols.Scope, rel *ast.Relationship) *symbols.Scope {
	if header == nil || header == parent {
		return parent
	}
	target := rel.Target
	if fr, ok := target.(*ast.FeatureReference); ok {
		target = fr.Name
	}
	switch target := target.(type) {
	case *ast.QualifiedName:
		if r.resolvesInHeader(header, target, rel.Kind) {
			return header
		}
	case *ast.FeatureChainExpr:
		if lead, ok := leadingName(target).(*ast.QualifiedName); ok && r.resolvesInHeader(header, lead, rel.Kind) {
			return header
		}
	}
	return parent
}

// RelationshipScope returns the scope a head relationship target resolves in.
func (r *Resolver) RelationshipScope(parent, header *symbols.Scope, rel *ast.Relationship) *symbols.Scope {
	return r.relationshipScope(parent, header, rel)
}

// resolvesInHeader reports whether a head relationship's target, opening with name,
// resolves in the declaring element's own scope (KerML 8.2.3.5.2).
func (r *Resolver) resolvesInHeader(header *symbols.Scope, name *ast.QualifiedName, kind ast.RelationshipKind) bool {
	if name == nil || len(name.Parts) == 0 || localNamespaceEncloses(kind) {
		return false
	}
	return r.headerHasName(header, name.Parts[0].Text, kind)
}

// localNamespaceEncloses reports whether kind is a Specialization or a chaining of
// the declared feature, whose names KerML 8.2.3.5.2 resolves from the owning namespace.
func localNamespaceEncloses(kind ast.RelationshipKind) bool {
	switch kind {
	case ast.RelTyping, ast.RelSpecializes, ast.RelSubsets, ast.RelRedefines,
		ast.RelReferences, ast.RelIncludes, ast.RelCrosses, ast.RelChains:
		return true
	}
	return false
}

// declaredInOwnNamespace reports whether kind is a relationship the declared type
// owns that is no Specialization, so its names open in the type's own namespace.
func declaredInOwnNamespace(kind ast.RelationshipKind) bool {
	switch kind {
	case ast.RelFeaturedBy, ast.RelDisjoint, ast.RelInverseOf,
		ast.RelUnions, ast.RelIntersects, ast.RelDifferences:
		return true
	}
	return false
}

func (r *Resolver) headerHasName(scope *symbols.Scope, name string, kind ast.RelationshipKind) bool {
	if scope == nil {
		return false
	}
	if _, ok := scope.LookupLocal(name); ok {
		return true
	}
	for _, imp := range r.scopeImports(scope) {
		if !r.importPrefixAvailable(scope, imp, name) {
			continue
		}
		if _, ok := r.matchImport(scope, imp, name); ok {
			return true
		}
	}
	// A type's local resolution includes the memberships it inherits (KerML 8.2.3.5.3).
	if declaredInOwnNamespace(kind) {
		if _, ok := r.lookupContributedMember(scope.Owner(), name, nil); ok {
			return true
		}
	}
	return false
}

func relationshipTargetsDecl(rel *ast.Relationship, decl ast.Node) bool {
	// Keep a declaration's self-reference out of inherited lookup; cycle detection handles it.
	if rel == nil || decl == nil || rel.Target == nil {
		return false
	}
	target := rel.Target
	if fr, ok := target.(*ast.FeatureReference); ok {
		target = fr.Name
	}
	qn, ok := target.(*ast.QualifiedName)
	return ok && namesDecl(qn, decl)
}

// namesDecl reports whether qn is decl's own name written bare.
func namesDecl(qn *ast.QualifiedName, decl ast.Node) bool {
	if qn == nil || len(qn.Parts) != 1 {
		return false
	}
	name := ""
	if oc, ok := ast.OwnedConstraintOf(decl); ok {
		name, _ = oc.EffectiveName()
	} else {
		switch d := decl.(type) {
		case *ast.Definition:
			name = d.Ident.Name
		case *ast.Usage:
			// A name borrowed from a redefinition is the redefined feature's, not one decl declares.
			if d.Ident.Declared() {
				name, _ = d.Ident.DeclaredName()
			}
		case *ast.CrossFeatureMember:
			name = d.Ident.Name
		case *ast.SubjectMember:
			name, _ = d.EffectiveName()
		}
	}
	return name != "" && qn.Parts[0].Text == name
}

// resolveCondition resolves the condition expression of the require/assume
// member decl; a lone name is the reference form, so it resolves as one.
func (r *Resolver) resolveCondition(scope *symbols.Scope, decl, expr ast.Node) {
	if ref := ast.ConditionReference(decl); ref != nil {
		r.resolveTarget(scope, ref, referenceFilter(decl, ref))
		return
	}
	r.resolveExpr(scope, expr)
}

// resolveConstraintReference resolves the requirement a require/assume member
// decl subsets by reference (SysML.xtext RequirementConstraintUsage); the member
// borrows its name, so it is no target of its own.
func (r *Resolver) resolveConstraintReference(scope *symbols.Scope, decl ast.Node, ref *ast.QualifiedName) *symbols.Symbol {
	if ref == nil || len(ref.Parts) == 0 {
		return nil
	}
	sym, ok := r.resolveTarget(scope, ref, referenceFilter(decl, ref))
	if !ok {
		return nil
	}
	return sym
}

// walkConstraintBody walks the body of a require/assume member, in the scope its
// declarations were built into so that nested bodies resolve too. The member
// reference-subsets the requirement ref, so the body may redefine that
// requirement's features by plain name (SysML.xtext RequirementConstraintUsage).
func (r *Resolver) walkConstraintBody(scope *symbols.Scope, decl ast.Node, ref *symbols.Symbol, body []ast.Node) {
	scope = symbols.ConstraintBodyScope(scope, decl)
	if scope == nil {
		return
	}
	if ref != nil {
		members := make(map[ast.Node]bool, len(body))
		for _, m := range body {
			member, _ := unwrapForResolve(m)
			members[member] = true
		}
		r.constraintRefs = append(r.constraintRefs, constraintRef{ref: ref, members: members})
		defer func() { r.constraintRefs = r.constraintRefs[:len(r.constraintRefs)-1] }()
	}
	r.walkMembers(scope, body)
}

// constraintRef is a requirement referenced by a require/assume member, with
// the direct members of that member's body, which redefine its features.
type constraintRef struct {
	ref     *symbols.Symbol
	members map[ast.Node]bool
}

// lookupConstraintRefFeature finds name among the features of the requirement
// referenced by the require/assume member whose body declares decl.
func (r *Resolver) lookupConstraintRefFeature(name string, decl ast.Node) (*symbols.Symbol, bool) {
	for i := len(r.constraintRefs) - 1; i >= 0; i-- {
		if !r.constraintRefs[i].members[decl] {
			continue // a nested declaration inherits from its own type, not the reference
		}
		return r.featureOf(r.constraintRefs[i].ref, name, newFeatureWalk(nil))
	}
	return nil, false
}

// featureWalk is one featureOf walk: seen maps a symbol to the feature it
// offers under the name, or to nil while visited or once it offered nothing;
// hide removes the bindings the reference being resolved must not see.
type featureWalk struct {
	hide *refFilter
	seen map[*symbols.Symbol]*symbols.Symbol
}

func newFeatureWalk(hide *refFilter) featureWalk {
	return featureWalk{hide: hide, seen: map[*symbols.Symbol]*symbols.Symbol{}}
}

// featureOf finds the feature named name declared by sym or inherited through
// its typings, specializations and featurings, walking live-parsed and
// cache-restored symbols alike. walk makes the search cycle-safe (the standard
// library holds specialization cycles) and keeps a general reachable along a
// second path when the first one masked what it offers.
func (r *Resolver) featureOf(sym *symbols.Symbol, name string, walk featureWalk) (*symbols.Symbol, bool) {
	if sym == nil {
		return nil, false
	}
	if found, visited := walk.seen[sym]; visited {
		return found, found != nil
	}
	walk.seen[sym] = nil
	found, ok := r.searchFeatureOf(sym, name, walk)
	if ok {
		walk.seen[sym] = found
	}
	return found, ok
}

// ownFeatureOf finds name among what sym declares or imports for its specializations.
func (r *Resolver) ownFeatureOf(sym *symbols.Symbol, name string, hide *refFilter) (*symbols.Symbol, bool) {
	if sym.Scope != nil {
		// An import an owned or inherited name of sym hides is no member of sym.
		found, ok := hide.lookupLocal(sym.Scope, name)
		if ok && inheritableMember(found) && (found.OwnerScope == sym.Scope || !r.HidesImportedName(sym.Scope, name)) {
			return found, true
		}
		if !ok {
			if found, ok := r.importedFeatureOf(sym, name); ok && !hide.hides(found) && !r.HidesImportedName(sym.Scope, name) {
				return found, true
			}
		}
	} else if sym.Decl == nil && r.idx != nil {
		// A restored library symbol has no scope; its members are indexed.
		for _, found := range spelled(r.idx.LookupQualifiedFrom(sym.Name+"::"+name, ""), name) {
			resolved, ok := r.ResolveAliasTarget(found)
			if ok && inheritableMember(resolved) && !hide.hides(resolved) {
				return resolved, true
			}
		}
	}
	return nil, false
}

// readFeatureOf finds the member a chain reads off sym under name: a feature sym declares, else
// one a general passes on that no feature of sym redefines itself. What that feature redefines
// in turn is still read through another general, as the pilot resolves it (KerML 8.3.3.1.10).
func (r *Resolver) readFeatureOf(sym *symbols.Symbol, name string) (*symbols.Symbol, bool) {
	found := r.readFeaturesOf(sym, name, map[*symbols.Symbol][]memberReading{})
	if len(found) == 0 {
		return nil, false
	}
	return found[0].feature, true
}

// ReadMember is the member a chain reads off sym under name where sym's namespace has lost it
// to a redefinition another general does not make.
func (r *Resolver) ReadMember(sym *symbols.Symbol, name string) (*symbols.Symbol, bool) {
	return r.readFeatureOf(sym, name)
}

// soleReadMember is ReadMember where the generals of sym pass on one feature under name, the
// ones another of them redefines aside, not several.
func (r *Resolver) soleReadMember(sym *symbols.Symbol, name string) (memberReading, bool) {
	found := r.readFeaturesOf(sym, name, map[*symbols.Symbol][]memberReading{})
	redefined, _ := r.model.(interface {
		AllRedefinedFeatures(*symbols.Symbol) []*symbols.Symbol
	})
	var sole memberReading
	for _, candidate := range found {
		if redefined != nil && slices.ContainsFunc(found, func(other memberReading) bool {
			return other.feature != candidate.feature &&
				slices.Contains(redefined.AllRedefinedFeatures(other.feature), candidate.feature)
		}) {
			continue
		}
		if sole.feature != nil {
			return memberReading{}, false
		}
		sole = candidate
	}
	sole.featuringTypes = r.narrowestFeaturingTypes(sole.featuringTypes)
	return sole, sole.feature != nil
}

func (r *Resolver) narrowestFeaturingTypes(types []*symbols.Symbol) []*symbols.Symbol {
	if len(types) < 2 {
		return types
	}
	var out []*symbols.Symbol
	for _, typ := range types {
		if !slices.ContainsFunc(types, func(other *symbols.Symbol) bool {
			return other != typ && r.specializes(other, typ) && !r.specializes(typ, other)
		}) {
			out = append(out, typ)
		}
	}
	return out
}

// ChainMember is what a chain reads off sym under name: the one decision `sym.name` resolves by.
func (r *Resolver) ChainMember(sym *symbols.Symbol, name string) (*symbols.Symbol, bool) {
	return r.chainMemberOf(sym, name, nil, nil)
}

// GeneralsClosure lists sym and every type it specializes, nearest first, each once.
func (r *Resolver) GeneralsClosure(sym *symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	for pending := []*symbols.Symbol{sym}; len(pending) > 0; pending = pending[1:] {
		if cur := pending[0]; cur != nil && !slices.Contains(out, cur) {
			out = append(out, cur)
			pending = append(pending, r.generalsOf(cur)...)
		}
	}
	return out
}

type memberReading struct {
	feature        *symbols.Symbol
	featuringTypes []*symbols.Symbol
}

func (r *Resolver) readFeaturesOf(sym *symbols.Symbol, name string, seen map[*symbols.Symbol][]memberReading) []memberReading {
	if sym == nil {
		return nil
	}
	if found, visited := seen[sym]; visited {
		return found
	}
	seen[sym] = nil
	if found, ok := r.ownFeatureOf(sym, name, nil); ok {
		seen[sym] = []memberReading{{feature: found}}
		return seen[sym]
	}
	model, _ := r.model.(maskChecker)
	var out []memberReading
	generals, featuring := r.generalAndFeaturingTargets(sym)
	for i, general := range append(generals, featuring...) {
		for _, found := range r.readFeaturesOf(general, name, seen) {
			if model != nil && model.OwnDirectlyRedefined(sym, found.feature) {
				continue
			}
			at := slices.IndexFunc(out, func(other memberReading) bool { return other.feature == found.feature })
			if at < 0 {
				at = len(out)
				out = append(out, memberReading{feature: found.feature})
			}
			if i < len(generals) {
				for _, typ := range found.featuringTypes {
					if !slices.Contains(out[at].featuringTypes, typ) {
						out[at].featuringTypes = append(out[at].featuringTypes, typ)
					}
				}
			}
			for _, typ := range featuring {
				if !slices.Contains(out[at].featuringTypes, typ) {
					out[at].featuringTypes = append(out[at].featuringTypes, typ)
				}
			}
		}
	}
	seen[sym] = out
	return out
}

func (r *Resolver) searchFeatureOf(sym *symbols.Symbol, name string, walk featureWalk) (*symbols.Symbol, bool) {
	if found, ok := r.ownFeatureOf(sym, name, walk.hide); ok {
		return found, true
	}
	for _, general := range r.generalsOf(sym) {
		// A feature of sym redefining what a general declares means sym does not
		// inherit it, under that name or any other (KerML 8.3.3.3).
		if found, ok := r.featureOf(general, name, walk); ok {
			if found, ok = r.passedOnAs(sym, found); ok {
				return found, true
			}
		}
	}
	return nil, false
}

// importedFeatureOf finds name among the memberships sym imports publicly or
// protectedly, which its specializations inherit like its own (KerML 8.2.3.5).
func (r *Resolver) importedFeatureOf(sym *symbols.Symbol, name string) (*symbols.Symbol, bool) {
	for _, imp := range r.scopeImports(sym.Scope) {
		if !inheritedThroughSpecialization(imp) || !r.importPrefixAvailable(sym.Scope, imp, name) {
			continue
		}
		if found, ok := r.matchImport(sym.Scope, imp, name); ok {
			return found, true
		}
	}
	return nil, false
}

// inheritableMember reports whether a member can be reached through a
// specialization: KerML 8.2.3.5 excludes private memberships from
// inheritedMembership, so only public and protected members are inherited.
func inheritableMember(sym *symbols.Symbol) bool {
	return sym != nil && symbols.VisibleAs(sym.Visibility, false, true)
}

// inheritedAs returns what sym has where found was reached by name: found itself
// when sym inherits it, else the feature of sym that redefines found and so
// answers to its names (KerML 7.3.4.5), else nothing.
func (r *Resolver) inheritedAs(sym, found *symbols.Symbol) (*symbols.Symbol, bool) {
	return r.inheritedAsFrom(sym, found, nil)
}

// passedOnAs returns what sym passes on where found was reached through one of
// its generals: found itself unless a feature sym declares redefines it, else that
// feature when it is named by redefining found (KerML 7.3.4.5), else nothing.
// Masks along another path to found are that path's to apply.
func (r *Resolver) passedOnAs(sym, found *symbols.Symbol) (*symbols.Symbol, bool) {
	model, ok := r.model.(maskChecker)
	if !ok || !model.OwnRedefinitionMasked(sym, found) {
		return found, true
	}
	if redefiner := model.OwnNamingRedefiner(sym, found); redefiner != nil {
		return redefiner, true
	}
	return nil, false
}

// inheritedAsFrom returns what sym has where found was reached by name among
// everything it inherits: found itself when no feature of sym redefines it, else
// the feature of sym named by redefining it, else nothing. In the type owning a
// redefinition being resolved, that type's own redefinitions mask nothing, so the
// target it names stays resolvable (KerML 8.3.3.3.6); elsewhere every one masks.
func (r *Resolver) inheritedAsFrom(sym, found *symbols.Symbol, hide *refFilter) (*symbols.Symbol, bool) {
	model, ok := r.model.(maskChecker)
	if !ok {
		return found, true
	}
	if hide.resolvesRedefinition() && (hide.redefiner == nil || hide.redefiner.OwnerScope == sym.Scope) {
		if !model.InheritanceMaskedRedefining(sym, found) {
			return found, true
		}
		if redefiner := model.NamingRedefinerRedefining(sym, found); redefiner != nil {
			return redefiner, true
		}
		return nil, false
	}
	if !model.InheritanceMasked(sym, found) {
		return found, true
	}
	if redefiner := model.NamingRedefiner(sym, found); redefiner != nil {
		return redefiner, true
	}
	// The feature whose own target is being resolved is not yet a member of sym, so what only it
	// redefines, by a redefinition its notation implies, is still read there (KerML 8.3.3.3.6).
	if hide != nil && sym.Scope != nil {
		if declaring := sym.Scope.MemberDeclaring(hide.decl); declaring != nil &&
			!model.InheritanceMaskedDeclaring(sym, declaring, found) {
			return found, true
		}
	}
	return nil, false
}

// generalsOf returns the symbols sym inherits features from: its supertypes as
// the semantic model derives them, implicit ones included, else the resolved
// specialization, subsetting, redefinition and typing targets of its
// declaration; and the types featuring it either way.
func (r *Resolver) generalsOf(sym *symbols.Symbol) []*symbols.Symbol {
	generals, featuring := r.generalAndFeaturingTargets(sym)
	return append(generals, featuring...)
}

func (r *Resolver) generalAndFeaturingTargets(sym *symbols.Symbol) ([]*symbols.Symbol, []*symbols.Symbol) {
	var rels []*ast.Relationship
	if oc, ok := ast.OwnedConstraintOf(sym.Decl); ok {
		rels = oc.Relationships
	} else {
		switch decl := sym.Decl.(type) {
		case *ast.Definition:
			rels = decl.Relationships
		case *ast.Usage:
			rels = decl.Relationships
		case *ast.CrossFeatureMember:
			rels = decl.Relationships
		}
	}
	var generals []*symbols.Symbol
	if model, ok := r.model.(supertypeProvider); ok {
		generals = append(generals, model.DirectSupertypes(sym)...)
	} else if rels != nil {
		generals = r.findGeneralizationTargets(sym, rels)
	}
	if model, ok := r.model.(featuringProvider); ok {
		return generals, model.FeaturingTypes(sym)
	}
	return generals, r.findFeaturedByTargets(sym, rels)
}

// resolveOwnSibling resolves a subsetting target to a sibling of decl that redefines
// the inherited feature of that name, which it shadows in the owning type (KerML 7.3.4.5).
func (r *Resolver) resolveOwnSibling(scope *symbols.Scope, qn *ast.QualifiedName, decl ast.Node) bool {
	if qn == nil || len(qn.Parts) != 1 || scope == nil {
		return false
	}
	switch scope.Node().(type) {
	case *ast.Definition, *ast.Usage:
	default:
		return false
	}
	sym, ok := scope.LookupLocal(qn.Parts[0].Text)
	if !ok || sym == nil || sym.Decl == decl {
		return false
	}
	if !redefinesUnderItsName(sym.Decl, sym.EffectiveName()) {
		return false
	}
	r.recordRedefined(qn, sym, true)
	return true
}

// redefinesUnderItsName reports whether decl is a feature redefinition found under
// the name it borrows from its target (`:>> x`) or restates itself (`x :>> x`).
func redefinesUnderItsName(decl ast.Node, borrowed bool) bool {
	if !isFeatureDecl(decl) {
		return false
	}
	if borrowed {
		naming := ast.DeclNamingFeature(decl)
		return naming != nil && naming.Kind == ast.RelRedefines
	}
	return len(redefinesRelationships(decl)) > 0
}

// resolveRedefinition resolves a redefinition target from the generals of the
// owning type, then from the enclosing namespace outward; the owning type's own
// members, imports and aliases are never consulted (KerML 8.2.3.5.2).
//
// decl owns the redefinition. An unnamed redefining feature takes the redefined
// feature's name (KerML 7.3.4.5), so that borrowed binding is hidden from the
// target, which names the redefined feature itself.
func (r *Resolver) resolveRedefinition(scope *symbols.Scope, qn *ast.QualifiedName, decl ast.Node, redefines bool) {
	if qn == nil || len(qn.Parts) == 0 {
		return
	}
	r.EnterDoc(symbols.DocNameOf(scope))
	defer r.LeaveDoc()
	if res, done := r.memo[qn]; done && !res.unfiltered {
		return
	}
	// The generals of the owner are found by resolving its own redefinition
	// targets, so a re-entrant query of the same target is cut short.
	if depth := r.redefining[qn]; depth != 0 {
		r.CutShort(depth)
		return
	}

	hide := &refFilter{
		decl:             decl,
		redefiner:        scope.MemberDeclaring(decl),
		skipBorrowedName: true,
		redefining:       redefines,
	}
	r.redefining[qn] = r.Enter()
	defer delete(r.redefining, qn)

	if len(qn.Parts) == 1 {
		featureName := qn.Parts[0].Text
		if sym, ok := r.lookupConstraintRefFeature(featureName, decl); ok {
			r.recordRedefined(qn, sym, r.Leave())
			return
		}
	}

	ownerNode := scope.Node()
	switch ownerNode.(type) {
	case *ast.Definition, *ast.Usage:
	case *ast.PrefixMetadata:
		// An annotation body's declarations redefine the metaclass's own
		// features (KerML 7.4.7), so the target is looked up there first.
		if len(qn.Parts) == 1 {
			if sym, ok := r.featureOf(r.scopeOwner(scope), qn.Parts[0].Text, newFeatureWalk(hide)); ok {
				r.recordRedefined(qn, sym, r.Leave())
				return
			}
		}
		r.Leave()
		r.resolveQualified(scope, qn, hide)
		return
	case *ast.Package:
		r.Leave()
		r.resolveStarted(scope, qn, hide)
		return
	default:
		r.Leave()
		r.resolveStarted(scope, qn, hide)
		return
	}

	parents := r.generalsOf(scope.Owner())

	if len(qn.Parts) == 1 {
		featureName := qn.Parts[0].Text

		// Search every parent's inheritance chain, cached and live alike. What a
		// feature of the owner redefines is not inherited, so a subsetting
		// cannot name it; a redefinition of it can (KerML 8.3.3.3.6).
		owner := scope.Owner()
		walk := newFeatureWalk(hide)
		var candidates, unnamed []*symbols.Symbol
		for _, parentSym := range parents {
			// A general's unnamed message event is read where the general passes it on before a member of the name.
			if messages, isModel := r.model.(messageBaseLookuper); isModel && redefines {
				if event := messages.MessageGeneralEvent(owner, parentSym, featureName); event != nil {
					candidates = append(candidates, event)
					unnamed = append(unnamed, event)
					continue
				}
			}
			sym, ok := r.featureOf(parentSym, featureName, walk)
			// A start marker bears the name of the member it starts at, as the parent has it.
			if ok {
				sym, ok = r.startedMember(parentSym, sym, hide)
			}
			if !ok {
				continue
			}
			if !redefines {
				if sym, ok = r.inheritedAs(owner, sym); !ok {
					continue
				}
			}
			candidates = append(candidates, sym)
		}

		// The semantic model also contributes members through the base every
		// usage or KerML feature implicitly subsets and what it reference-subsets.
		if sym, ok := r.lookupContributedMember(owner, featureName, hide); ok &&
			visibleAsInheritedMember(owner, sym) {
			if sym, ok = r.inheritedAsFrom(owner, sym, hide); ok {
				if sym, ok = r.startedMember(owner, sym, hide); ok {
					candidates = append(candidates, sym)
				}
			}
		}
		if sym := r.preferRedefining(owner, candidates, unnamed); sym != nil {
			r.recordRedefined(qn, sym, r.Leave())
			return
		}
		// A message reads a name its generals no longer pass on from the library message its kind implies;
		// a flow owning ends does not.
		if bases, ok := r.model.(messageBaseLookuper); ok && redefines && bases.FlowOwnsNoEnds(owner) {
			if sym := bases.MessageGeneralEvent(owner, nil, featureName); sym != nil {
				r.recordRedefined(qn, sym, r.Leave())
				return
			}
			for _, base := range bases.MessageKindBases(owner) {
				if sym, ok := r.featureOf(base, featureName, walk); ok {
					r.recordRedefined(qn, sym, r.Leave())
					return
				}
			}
			if sym := bases.MessageGeneralParameter(owner, featureName); sym != nil {
				r.recordRedefined(qn, sym, r.Leave())
				return
			}
		}
	} else {
		// The first segment is looked up as a single name is; the tail walks
		// the members of what it named (KerML 8.2.3.5.2).
		first := qn.Parts[0].Text
		owner := scope.Owner()
		walk := newFeatureWalk(hide)
		var shadowing *symbols.Symbol
		for _, parentSym := range parents {
			head, ok := r.featureOf(parentSym, first, walk)
			if !ok {
				continue
			}
			if !redefines {
				if head, ok = r.inheritedAs(owner, head); !ok {
					continue
				}
			}
			var result resolution
			if r.probe(qn, func() bool {
				result = r.walkQualifiedTail(scope, qn, r.resolvedPart(qn, 0, head), 1, hide)
				return result.ok
			}) {
				if r.Leave() {
					r.memoize(qn, result)
				}
				return
			}
			if shadowing == nil {
				shadowing = head
			}
		}
		// A general that offers the first segment shadows the enclosing
		// namespaces: the tail fails under it rather than binding elsewhere.
		if redefines && shadowing != nil {
			result := r.walkQualifiedTail(scope, qn, r.resolvedPart(qn, 0, shadowing), 1, hide)
			if r.Leave() && r.quiet == 0 {
				r.memoize(qn, result)
			}
			return
		}
	}

	// A semantic query asked before the owner's generals are all decided has
	// seen too few of them to look elsewhere; the document walk resolves it.
	if !r.Leave() && r.quiet > 0 {
		return
	}
	if redefines {
		// A redefinition target the generals lack is looked up from the enclosing
		// namespace outward; the owning type's own scope is never consulted.
		r.resolveStarted(scope.Parent(), qn, hide)
		return
	}
	r.resolveStarted(scope, qn, hide)
}

// resolveRedefinedChain resolves a redefinition target written as a feature
// chain: its leading name as resolveRedefinition does, the rest as members.
func (r *Resolver) resolveRedefinedChain(scope *symbols.Scope, fc *ast.FeatureChainExpr, decl ast.Node) (*symbols.Symbol, bool) {
	if fc == nil {
		return nil, false
	}
	r.EnterDoc(symbols.DocNameOf(scope))
	defer r.LeaveDoc()
	if res, done := r.featureChains[featureChainKey{scope: scope, node: fc}]; done {
		return res.sym, res.ok
	}
	leading, ok := leadingName(fc).(*ast.QualifiedName)
	if !ok {
		sym := r.resolveFeatureChain(scope, fc)
		return sym, sym != nil
	}
	r.Enter()
	var res resolution
	if head, ok := r.redefinedChainHead(scope, leading, decl); ok {
		res = r.walkChainFrom(scope, fc, head)
	}
	r.memoizeFeatureChain(scope, fc, res, r.Leave())
	return res.sym, res.ok
}

// redefinedChainHead resolves the leading name of a redefinition's chain target.
func (r *Resolver) redefinedChainHead(scope *symbols.Scope, leading *ast.QualifiedName, decl ast.Node) (*symbols.Symbol, bool) {
	if leading == nil || len(leading.Parts) == 0 {
		return nil, false
	}
	r.resolveRedefinition(scope, leading, decl, true)
	return r.PartSymbol(leading, len(leading.Parts)-1)
}

// redefinedChainOperand resolves the operand of a redefinition's chain target,
// whose leading name is looked up as a redefinition target is.
func (r *Resolver) redefinedChainOperand(scope *symbols.Scope, fc *ast.FeatureChainExpr, decl ast.Node) (*symbols.Symbol, bool) {
	if inner, ok := fc.Operand.(*ast.FeatureChainExpr); ok {
		return r.resolveRedefinedChain(scope, inner, decl)
	}
	return r.redefinedChainHead(scope, ast.AsQualifiedName(fc.Operand), decl)
}

// walkChainFrom reads fc with its leading name already resolved to head.
func (r *Resolver) walkChainFrom(scope *symbols.Scope, fc *ast.FeatureChainExpr, head *symbols.Symbol) resolution {
	operand := head
	if inner, ok := fc.Operand.(*ast.FeatureChainExpr); ok {
		r.Enter()
		res := r.walkChainFrom(scope, inner, head)
		r.memoizeFeatureChain(scope, inner, res, r.Leave())
		if !res.ok {
			return resolution{}
		}
		operand = res.sym
	}
	return r.chainFrom(scope, fc, operand)
}

// declaresConnector reports whether scope is the body of a connector, whose
// ends relate features of the type featuring it (KerML 8.3.4.5).
func declaresConnector(scope *symbols.Scope) bool {
	u, ok := scope.Node().(*ast.Usage)
	if !ok {
		return false
	}
	switch u.Kind {
	case ast.UsageConnector, ast.UsageConnection, ast.UsageBinding,
		ast.UsageSuccession, ast.UsageFlow, ast.UsageAllocation:
		return true
	}
	return false
}

// preferRedefining chooses among what the generals of owner offer under one name: the first, displaced by a later one
// that redefines it (a message's event by position too, KerML 8.2.3.5.2) or, the library event, by one of unnamed.
func (r *Resolver) preferRedefining(owner *symbols.Symbol, candidates, unnamed []*symbols.Symbol) *symbols.Symbol {
	var chosen *symbols.Symbol
	messages, _ := r.model.(messageBaseLookuper)
	for _, candidate := range candidates {
		if chosen == nil || candidate == chosen {
			chosen = candidate
			continue
		}
		switch {
		case r.redefinedClosure(candidate)[chosen]:
			chosen = candidate
		case messages == nil:
		case messages.MessageParameterRedefines(candidate, chosen),
			slices.Contains(unnamed, candidate) && messages.MessageLibraryEvent(owner, chosen):
			chosen = candidate
		}
	}
	return chosen
}

// recordRedefined records sym as what the redefinition target qn names, and
// memoizes it when settled, so a later unfiltered query — the semantic model
// reading the same relationship — does not find the borrowed name instead.
func (r *Resolver) recordRedefined(qn *ast.QualifiedName, sym *symbols.Symbol, settled bool) {
	r.recordPart(qn, 0, sym)
	if settled {
		r.memoize(qn, resolution{sym: sym, ok: true})
	}
}

// findGeneralizationTargets resolves the generals rels declare for sym: what
// it specializes, subsets, redefines and is typed by, each target read as the
// document walk reads it, so a redefinition target is looked up in sym's
// generals and a chain target generalizes to its final feature.
func (r *Resolver) findGeneralizationTargets(sym *symbols.Symbol, rels []*ast.Relationship) []*symbols.Symbol {
	var parents []*symbols.Symbol
	seen := map[*symbols.Symbol]bool{}
	add := func(target *symbols.Symbol) {
		resolved, ok := r.ResolveAliasTarget(target)
		if !ok || resolved == nil || resolved == sym || seen[resolved] {
			return
		}
		seen[resolved] = true
		parents = append(parents, resolved)
	}
	for _, rel := range rels {
		if rel == nil || rel.Target == nil {
			continue
		}
		switch rel.Kind {
		case ast.RelSpecializes, ast.RelSubsets, ast.RelRedefines, ast.RelTyping:
		default:
			continue
		}
		// A general named through the feature itself (`:> f.g` on f) is read
		// through f's other generals, not through this relationship again.
		if _, busy := r.generalizing[rel]; busy {
			continue
		}
		r.generalizing[rel] = struct{}{}
		scope := r.relationshipScope(sym.OwnerScope, sym.Scope, rel)
		target := rel.Target
		if fr, ok := target.(*ast.FeatureReference); ok {
			target = fr.Name
		}
		switch target := target.(type) {
		case *ast.FeatureChainExpr:
			var found *symbols.Symbol
			var ok bool
			if rel.Kind == ast.RelRedefines {
				found, ok = r.resolveRedefinedChain(scope, target, sym.Decl)
			} else {
				found, ok = r.ResolveTarget(scope, target)
			}
			if ok {
				add(found)
			}
		case *ast.QualifiedName:
			ref := Reference{Scope: scope, QN: target}
			switch rel.Kind {
			case ast.RelRedefines:
				ref.Referrer, ref.Redefines = sym.Decl, true
			case ast.RelSubsets:
				ref = Reference{Scope: scope, Subsetting: sym.Decl}.Spelled(target)
			}
			if found, ok := r.ResolveReference(ref); ok {
				add(found)
			}
		}
		delete(r.generalizing, rel)
	}
	return parents
}

// findTypingTargets resolves the types named by the typing relationships in
// rels, which are the generals a usage inherits members from.
func (r *Resolver) findTypingTargets(scope *symbols.Scope, rels []*ast.Relationship) []*symbols.Symbol {
	var parents []*symbols.Symbol
	for _, rel := range rels {
		if rel == nil || rel.Kind != ast.RelTyping {
			continue
		}
		target := rel.Target
		if fr, ok := target.(*ast.FeatureReference); ok {
			target = fr.Name
		}
		if qn, ok := target.(*ast.QualifiedName); ok {
			if sym, ok := r.ResolveQualified(scope, qn); ok && sym != nil {
				if resolved, aliasOK := r.ResolveAliasTarget(sym); aliasOK {
					sym = resolved
				} else {
					continue
				}
				parents = append(parents, sym)
			}
		}
	}
	return parents
}

// findFeaturedByTargets resolves the types rels declare sym featured by, each
// target read in the scope the document walk reads it in.
func (r *Resolver) findFeaturedByTargets(sym *symbols.Symbol, rels []*ast.Relationship) []*symbols.Symbol {
	var parents []*symbols.Symbol
	for _, rel := range rels {
		if rel == nil || rel.Kind != ast.RelFeaturedBy || rel.Target == nil {
			continue
		}
		scope := r.relationshipScope(sym.OwnerScope, sym.Scope, rel)
		target := rel.Target
		if fr, ok := target.(*ast.FeatureReference); ok {
			target = fr.Name
		}
		if qn, ok := target.(*ast.QualifiedName); ok {
			if found, ok := r.ResolveQualified(scope, qn); ok && found != nil {
				if resolved, aliasOK := r.ResolveAliasTarget(found); aliasOK {
					parents = append(parents, resolved)
				}
			}
		}
	}
	return parents
}

// resolveExpr walks an expression subtree resolving feature references and
// classification type references.
func (r *Resolver) resolveExpr(scope *symbols.Scope, e ast.Node) {
	switch v := e.(type) {
	case nil:
		return
	case *ast.FeatureReference:
		r.ResolveQualified(scope, v.Name)
	case *ast.OperatorExpr:
		for _, op := range v.Operands {
			r.resolveExpr(scope, op)
		}
		if v.TypeRef != nil {
			r.ResolveQualified(scope, v.TypeRef)
		}
	case *ast.FeatureChainExpr:
		if r.columnChains == 0 || r.columnChainHeadResolves(scope, v) {
			r.resolveFeatureChain(scope, v)
		}
	case *ast.IndexExpr:
		r.resolveExpr(scope, v.Operand)
		r.resolveExpr(scope, v.Index)
	case *ast.InvocationExpr:
		r.resolveInvocation(scope, v)
	case *ast.CollectExpr:
		r.resolveExpr(scope, v.Operand)
		r.resolveExpr(scope, v.Body)
	case *ast.SelectExpr:
		r.resolveExpr(scope, v.Operand)
		r.resolveExpr(scope, v.Body)
	case *ast.ConstructorExpr:
		r.resolveConstructor(scope, v)
	case *ast.BodyExpr:
		r.resolveBodyExpr(scope, v)
	case *ast.SequenceExpr:
		for _, el := range v.Elements {
			r.resolveExpr(scope, el)
		}
	case *ast.MetadataAccessExpr:
		r.ResolveQualified(scope, v.Ref)
	case *ast.CastExpr:
		if v.TargetType != nil {
			r.ResolveQualified(scope, v.TargetType)
		}
		r.resolveMultiplicity(scope, v.Multiplicity)
	case *ast.QualifiedName:
		// A bare name in expression position parses straight to a qualified
		// name rather than to a FeatureReference wrapper.
		r.ResolveQualified(scope, v)
	}
	// Literals (LiteralBool/String/Integer/Real/Infinity, NullExpr) have no refs.
}

// resolveInvocation resolves an invocation's callee and arguments. A Column's
// expression argument evaluates per row, so a chain in it may name members of
// the row element, not a visible reference. Named argument names are parameter
// identifiers looked up in the callee's parameter list, not references.
func (r *Resolver) resolveInvocation(scope *symbols.Scope, v *ast.InvocationExpr) {
	r.resolveExpr(scope, v.Operand)
	var called *symbols.Symbol
	if v.Type != nil {
		called, _ = r.ResolveInvocationName(scope, v.Type)
	}
	column := called != nil && symbols.FQNOf(called) == documentColumnCalcFQN
	for i, a := range v.Args {
		if column && i == 1 {
			r.resolveColumnExpression(scope, a)
		} else {
			r.resolveExpr(scope, a)
		}
	}
	for _, na := range v.NamedArgs {
		if column && na.Name != nil && na.Name.Text() == "expression" {
			r.resolveColumnExpression(scope, na.Value)
		} else {
			r.resolveExpr(scope, na.Value)
		}
	}
}

// resolveConstructor resolves a constructor's type and arguments. A simple
// label is a feature of the instantiated type; a qualified one is resolved in scope.
func (r *Resolver) resolveConstructor(scope *symbols.Scope, v *ast.ConstructorExpr) *symbols.Symbol {
	var typ *symbols.Symbol
	if v.Type != nil {
		typ, _ = r.ResolveQualified(scope, v.Type)
	}
	if resolved, ok := r.ResolveAliasTarget(typ); ok && resolved != nil {
		typ = resolved
	}
	for _, a := range v.Args {
		r.resolveExpr(scope, a)
	}
	for _, na := range v.NamedArgs {
		switch {
		case na.Name == nil:
		case len(na.Name.Parts) > 1:
			r.ResolveQualified(scope, na.Name)
		case typ != nil:
			r.resolveMemberChain(scope, typ, na.Name, nil)
		}
		r.resolveExpr(scope, na.Value)
	}
	return typ
}

// resolveBodyExpr resolves a body expression's parameters, then its members
// and result in the scope of its own they live in (F64).
func (r *Resolver) resolveBodyExpr(scope *symbols.Scope, v *ast.BodyExpr) {
	for i := range v.Params {
		p := &v.Params[i]
		if p.Type != nil {
			r.ResolveQualified(scope, p.Type)
		}
		r.resolveRelationships(scope, v, p.Relationships)
		r.resolveMultiplicity(scope, p.Multiplicity)
		r.resolveExpr(scope, p.Value)
	}
	inner := symbols.BodyExprScope(scope, v)
	for i := range v.Params {
		r.walkMembers(symbols.BodyParamScope(inner, &v.Params[i]), v.Params[i].Members)
	}
	r.walkMembers(inner, v.Members)
	r.resolveExpr(inner, v.Result)
}

// resolveColumnExpression resolves a Column's expression argument: a chain
// whose head resolves is a reference, a row-relative one records nothing.
func (r *Resolver) resolveColumnExpression(scope *symbols.Scope, node ast.Node) {
	r.columnChains++
	defer func() { r.columnChains-- }()
	r.resolveExpr(scope, node)
}

// columnChainHeadResolves reports whether the name a chain's operands bottom
// out at resolves in scope; an unresolved head makes the chain row-relative.
func (r *Resolver) columnChainHeadResolves(scope *symbols.Scope, fc *ast.FeatureChainExpr) bool {
	operand := fc.Operand
	for {
		chain, ok := operand.(*ast.FeatureChainExpr)
		if !ok {
			break
		}
		operand = chain.Operand
	}
	head := ast.AsQualifiedName(operand)
	if head == nil || len(head.Parts) == 0 {
		return true
	}
	return r.probe(head, func() bool {
		sym, ok := r.ResolveQualified(scope, head)
		if !ok || sym == nil {
			return false
		}
		// A head naming a parameter is row-relative too: a parameter cannot
		// be read through, so no reference resolves here.
		if usage, isUsage := sym.Decl.(*ast.Usage); isUsage && (usage.Direction != ast.DirNone || usage.IsResult) {
			return false
		}
		return true
	})
}

// resolveFeatureChain resolves a FeatureChainExpr and returns its final symbol.
func (r *Resolver) resolveFeatureChain(scope *symbols.Scope, fc *ast.FeatureChainExpr) *symbols.Symbol {
	if fc == nil {
		return nil
	}
	r.EnterDoc(symbols.DocNameOf(scope))
	defer r.LeaveDoc()
	key := featureChainKey{scope: scope, node: fc}
	if res, done := r.featureChains[key]; done {
		return res.sym
	}
	r.Enter()
	res := r.walkFeatureChain(scope, fc)
	r.memoizeFeatureChain(scope, fc, res, r.Leave())
	return res.sym
}

// walkFeatureChain reads fc in scope as resolveFeatureChain does, unmemoized.
func (r *Resolver) walkFeatureChain(scope *symbols.Scope, fc *ast.FeatureChainExpr) resolution {
	// Get the operand symbol without following its type for inline members.
	operandSym := r.getOperandSymbol(scope, fc.Operand)
	if operandSym == nil {
		return resolution{}
	}
	return r.chainFrom(scope, fc, operandSym)
}

// chainFrom reads fc's member segments from operandSym, the feature its operand named.
func (r *Resolver) chainFrom(scope *symbols.Scope, fc *ast.FeatureChainExpr, operandSym *symbols.Symbol) resolution {
	if operandSym == nil || fc.Member == nil {
		return resolution{}
	}
	operandSym = r.chainedFrom(scope, operandSym)

	// A chaining feature spelled as a qualified name resolves outward through the
	// enclosing namespaces when the previous element has no such member (KerML
	// §7.2.5): in `A::B.C::D`, `C::D` names a declaration, not a member of `B`.
	// The outward reading is probed, so that a chain the walk below reads instead
	// keeps its own diagnostics and per-segment symbols (see probe).
	if len(fc.Member.Parts) > 1 {
		if _, ok := r.chainMember(scope, operandSym, fc.Member.Parts[0].Text, fc); !ok {
			var outwardSym *symbols.Symbol
			outward := r.probe(fc.Member, func() bool {
				var ok bool
				outwardSym, ok = r.ResolveQualified(scope, fc.Member)
				return ok
			})
			if outward {
				return resolution{sym: outwardSym, ok: outwardSym != nil}
			}
		}
	}

	memberSym := r.resolveMemberChain(scope, operandSym, fc.Member, fc)
	return resolution{sym: memberSym, ok: memberSym != nil}
}

// chainedFrom is the feature a chain written in scope reads its segments from:
// the usage `that` is featured by, the object `this` is owned by, else operand.
func (r *Resolver) chainedFrom(scope *symbols.Scope, operand *symbols.Symbol) *symbols.Symbol {
	if featuring := r.featuringOf(scope, operand); featuring != nil {
		return featuring
	}
	if r.IsOccurrenceThis(operand) {
		if object := r.thisChainContext(scope); object != nil {
			return object
		}
	}
	return operand
}

// ChainHolders lists what a chain written in scope reads operand's members from, as
// chainMember does: what operand is chained from, then each type or value the lookup passes to.
func (r *Resolver) ChainHolders(scope *symbols.Scope, operand *symbols.Symbol) []*symbols.Symbol {
	var holders []*symbols.Symbol
	seen := make(map[*symbols.Symbol]bool)
	for sym := r.chainedFrom(scope, operand); sym != nil && !seen[sym]; {
		seen[sym] = true
		holders = append(holders, sym)
		usage, isUsage := sym.Decl.(*ast.Usage)
		if !isUsage || r.IsBaseThat(sym) || r.IsOccurrenceThis(sym) {
			break
		}
		sym = r.getUsageType(sym.OwnerScope, usage)
	}
	return holders
}

// chainMember looks a chain segment up as a member of sym itself — flattened over
// its generalizations when a model is attached — else of its type or its value.
func (r *Resolver) chainMember(scope *symbols.Scope, sym *symbols.Symbol, name string, chain ast.Node) (*symbols.Symbol, bool) {
	if found, ok := r.chainMemberOf(sym, name, chain, nil); ok {
		return found, true
	}
	return r.featuredMember(scope, sym, name, chain)
}

func (r *Resolver) chainMemberOf(sym *symbols.Symbol, name string, chain ast.Node, seen map[*symbols.Symbol]bool) (*symbols.Symbol, bool) {
	if sym == nil {
		return nil, false
	}
	found, ok := r.lookupMember(sym, name, nil)
	if ok && namedByChain(found, chain) {
		found, ok = r.lookupContributedMember(sym, name, nil)
	}
	if ok && r.namedThroughNamespace(found) {
		if found, ok = r.inheritedAs(sym, found); ok {
			return found, true
		}
	}
	// A redefinition masks along the generalization it is inherited through; another general
	// that does not redefine the member still passes it on (KerML 8.3.3.1.10).
	if found, ok = r.readFeatureOf(sym, name); ok && !namedByChain(found, chain) && r.namedThroughNamespace(found) {
		return found, true
	}
	found, ok = r.LocalBinding(sym.Scope, name)
	if ok && !namedByChain(found, chain) && r.namedThroughNamespace(found) {
		return found, true
	}
	// A usage without the member reads it from its type or, untyped, from the
	// feature its value names; seen stops a chain of values from looping. A
	// feature the usage's own redefinition removed from its namespace is not
	// read from the type either (KerML 7.3.4.5).
	usage, isUsage := sym.Decl.(*ast.Usage)
	if !isUsage || seen[sym] || r.IsBaseThat(sym) || r.IsOccurrenceThis(sym) {
		return nil, false
	}
	if seen == nil {
		seen = make(map[*symbols.Symbol]bool)
	}
	seen[sym] = true
	if typed := r.getUsageType(sym.OwnerScope, usage); typed != nil {
		if found, ok := r.chainMemberOf(typed, name, chain, seen); ok {
			return r.inheritedAs(sym, found)
		}
	}
	return nil, false
}

// namedByChain reports whether sym borrowed its name from chain, the feature
// chain now being resolved: `assert h.q;` inside h names H's q, not itself.
func namedByChain(sym *symbols.Symbol, chain ast.Node) bool {
	return chain != nil && sym != nil && sym.NamingTarget == chain
}

// resolveMemberChain walks a qualified name member-by-member in the given scope,
// assigning each part's symbol explicitly (for feature chain member access).
func (r *Resolver) resolveMemberChain(scope *symbols.Scope, parentSym *symbols.Symbol, qn *ast.QualifiedName, chain ast.Node) *symbols.Symbol {
	if qn == nil || len(qn.Parts) == 0 {
		return nil
	}
	r.Enter()
	cur, ok := r.walkMemberChain(scope, parentSym, qn, chain)
	if r.Leave() && ok {
		r.memoize(qn, resolution{sym: cur, ok: true})
	}
	return cur
}

// walkMemberChain reads the members qn names, one per part, from parentSym,
// reporting the first part that names none.
func (r *Resolver) walkMemberChain(scope *symbols.Scope, parentSym *symbols.Symbol, qn *ast.QualifiedName, chain ast.Node) (*symbols.Symbol, bool) {
	// Resolve first part using model.LookupMember if available, else
	// scope.LookupLocal. A chained feature names a member of what precedes it,
	// so it reaches only the visible ones (KerML 8.2.3.5).
	cur, ok := r.chainMember(scope, parentSym, qn.Parts[0].Text, chain)
	if fc, isChain := chain.(*ast.FeatureChainExpr); ok && isChain && qn == fc.Member {
		if _, instantiated := fc.Operand.(*ast.ConstructorExpr); instantiated {
			// An instance has the ends of its type in place of the ones they redefine.
			if ends, known := r.model.(endRedefinitionProvider); known && ends.RedefinedByAnEnd(parentSym, cur) {
				ok = false
			}
		}
	}

	if !ok {
		msg := "unresolved member: " + qn.Parts[0].Text
		if r.memberless(parentSym) {
			msg = "no scope for member lookup in " + parentSym.Name
		}
		r.Diagnostics = append(r.Diagnostics, Diagnostic{Span: qn.Parts[0].Span, Message: msg, Code: CodeUnresolved})
		return nil, false
	}
	r.recordPart(qn, 0, cur)

	// Walk remaining parts via member lookup
	for i := 1; i < len(qn.Parts); i++ {
		next, found := r.chainMember(scope, cur, qn.Parts[i].Text, chain)
		if !found && r.memberless(cur) {
			r.Diagnostics = append(r.Diagnostics, Diagnostic{
				Span:    qn.Parts[i].Span,
				Message: "no members in " + cur.Name,
				Code:    CodeUnresolved,
			})
			return nil, false
		}

		if !found {
			r.Diagnostics = append(r.Diagnostics, Diagnostic{
				Span:    qn.Parts[i].Span,
				Message: "unresolved member: " + qn.Parts[i].Text + " in " + cur.Name,
				Code:    CodeUnresolved,
			})
			return nil, false
		}

		r.recordPart(qn, i, next)
		cur = next
	}
	return cur, true
}

// memberless reports a symbol with neither a scope nor a type to read members from,
// such as an untyped body parameter over a collection whose elements are untyped.
func (r *Resolver) memberless(sym *symbols.Symbol) bool {
	if sym.Scope != nil {
		return false
	}
	model, ok := r.model.(supertypeProvider)
	return !ok || len(model.DirectSupertypes(sym)) == 0
}

// getOperandSymbol returns the feature an expression operand names, which the
// chain's next segment is read as a member of (see chainMember).
func (r *Resolver) getOperandSymbol(scope *symbols.Scope, e ast.Node) *symbols.Symbol {
	switch v := e.(type) {
	case *ast.FeatureReference:
		if v.Name == nil {
			return nil
		}
		var sym *symbols.Symbol
		var ok bool
		if len(v.Name.Parts) == 1 && !v.Name.Global {
			sym, ok = r.LookupName(scope, v.Name.Parts[0].Text)
			if ok {
				r.resolvedPart(v.Name, 0, sym)
			} else {
				sym, ok = r.ResolveQualified(scope, v.Name)
			}
		} else {
			sym, ok = r.ResolveQualified(scope, v.Name)
		}
		if !ok {
			return nil
		}
		return sym
	case *ast.FeatureChainExpr:
		return r.resolveFeatureChain(scope, v)
	case *ast.IndexExpr:
		// `a#(i)` names one element of the sequence a, of a's own type.
		if v.Bracket {
			r.resolveExpr(scope, e)
			return nil
		}
		r.resolveExpr(scope, v.Index)
		return r.getOperandSymbol(scope, v.Operand)
	case *ast.CastExpr:
		// `(as T).f` reads f as a member of T, the type its operand is cast to
		// (KerML 8.2.5.8.1: a FeatureChainMember names a member of the result).
		r.resolveExpr(scope, e)
		if v.TargetType == nil {
			return nil
		}
		sym, ok := r.ResolveQualified(scope, v.TargetType)
		if !ok {
			return nil
		}
		return sym
	case *ast.ConstructorExpr:
		// `new T().f` reads f as a member of T, the type instantiated.
		return r.resolveConstructor(scope, v)
	default:
		r.resolveExpr(scope, e)
		return nil
	}
}

// baseThatFQN is the implicit `that` feature every usage takes from the base
// usage Base::things ([KerML, 8.4.2]).
const baseThatFQN = "Base::things::that"

// documentColumnCalcFQN is the document-query library's column constructor,
// whose expression argument evaluates on each projected row.
const documentColumnCalcFQN = "DocumentQueries::Column"

// featuringOf returns what a member chain from `that` reads its members from:
// the usage enclosing the expression, whose value features the value being
// written. It is nil for any other operand, and where no usage encloses the
// expression — `that` is typed Anything, which has no members of its own.
func (r *Resolver) featuringOf(scope *symbols.Scope, operand *symbols.Symbol) *symbols.Symbol {
	if !r.IsBaseThat(operand) {
		return nil
	}
	for s := scope; s != nil; s = s.Parent() {
		owner := s.Owner()
		if owner == nil {
			continue
		}
		if _, ok := owner.Decl.(*ast.Usage); ok {
			return owner
		}
		return nil
	}
	return nil
}

// IsBaseThat reports whether sym is the implicit `that` feature of the base
// usage: it names the object featuring a usage's values, so it is reachable in
// any usage body and its declared type Anything is not what a chain reads.
func (r *Resolver) IsBaseThat(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	return sym.Name == baseThatFQN || (r.idx != nil && symbols.HasFQN(sym, baseThatFQN))
}

// getUsageType returns the type symbol of a usage by resolving its typing relationship.
func (r *Resolver) getUsageType(scope *symbols.Scope, usage *ast.Usage) *symbols.Symbol {
	for _, rel := range usage.Relationships {
		if rel.Kind == ast.RelTyping && rel.Target != nil {
			// Unwrap FeatureReference if needed
			target := rel.Target
			if fr, ok := target.(*ast.FeatureReference); ok {
				target = fr.Name
			}
			if qn, ok := target.(*ast.QualifiedName); ok {
				typeSym, _ := r.ResolveQualified(scope, qn)
				return typeSym
			}
		}
	}
	return r.valueType(scope, usage)
}

// valueType returns the feature whose members a chain through an untyped usage reads: with no
// declared specialization, direction or `default`, the usage specializes its value's result (KerML
// 1.0 §8.3.3.3.4 checkFeatureValuationSpecialization; a behavior's `T(…)` and `new T(…)` instance T).
func (r *Resolver) valueType(scope *symbols.Scope, usage *ast.Usage) *symbols.Symbol {
	if !ValuationSpecializes(usage) || r.valuesInProgress[usage] {
		return nil
	}
	r.valuesInProgress[usage] = true
	defer delete(r.valuesInProgress, usage)

	var sym *symbols.Symbol
	// The value is read on behalf of a member lookup, so its own diagnostics
	// belong to the reference that wrote it, not to this one.
	r.aside(func() {
		switch v := usage.Value.(type) {
		case *ast.InvocationExpr:
			sym = r.invocationResult(scope, v)
		case *ast.ConstructorExpr:
			if v.Type != nil {
				sym, _ = r.ResolveQualified(scope, v.Type)
			}
		default:
			if found, ok := r.ResolveTarget(scope, usage.Value); ok {
				sym = found
			}
		}
	})
	return sym
}

// FeatureValueGeneral returns the feature sym's feature value has it specialize, nil when
// it has none (KerML 8.3.3.3.4 checkFeatureValuationSpecialization).
func (r *Resolver) FeatureValueGeneral(sym *symbols.Symbol) *symbols.Symbol {
	usage, isUsage := sym.Decl.(*ast.Usage)
	if !isUsage {
		return nil
	}
	// `a#(1)` is an operator expression, whose result is the index function's own; only
	// a chain through it reads a's members.
	if _, indexed := usage.Value.(*ast.IndexExpr); indexed {
		return nil
	}
	// A name several declarations share is settled by the arguments, at run time when
	// their types leave it open, so the call's result is no one declaration's.
	if inv, called := usage.Value.(*ast.InvocationExpr); called && inv.Type != nil &&
		len(r.InvocationCandidates(sym.OwnerScope, inv.Type)) > 1 {
		return nil
	}
	return r.valueType(sym.OwnerScope, usage)
}

// invocationResult returns the feature the result of a call specializes: the result
// parameter of the function it calls, nothing a function without one has beyond
// Anything, else the behavior itself (KerML checkInvocationExpressionBehaviorResultSpecialization).
func (r *Resolver) invocationResult(scope *symbols.Scope, inv *ast.InvocationExpr) *symbols.Symbol {
	callee := r.invocationCallee(scope, inv)
	if callee == nil {
		return nil
	}
	model, ok := r.model.(invocationResultProvider)
	if !ok {
		return callee
	}
	if result := model.ResultParameterOf(callee); result != nil {
		return result
	}
	if model.Evaluates(callee) {
		return nil
	}
	return callee
}

// invocationCallee resolves what a call applies: the type `T(…)` names, or the
// feature chain of `x.f(…)` (KerMLExpressions InstantiatedTypeMember → OwnedFeatureChain).
func (r *Resolver) invocationCallee(scope *symbols.Scope, inv *ast.InvocationExpr) *symbols.Symbol {
	if inv.Type != nil {
		if callee, ok := r.ResolveInvocationName(scope, inv.Type); ok {
			return callee
		}
		return nil
	}
	if chain, ok := inv.Operand.(*ast.FeatureChainExpr); ok {
		if callee, ok := r.ResolveTarget(scope, chain); ok {
			return callee
		}
	}
	return nil
}

// specializationKind reports whether a declared relationship is a
// Specialization: a typing, subclassification, subsetting or redefinition.
func specializationKind(k ast.RelationshipKind) bool {
	switch k {
	case ast.RelTyping, ast.RelSpecializes, ast.RelSubsets, ast.RelRedefines, ast.RelReferences, ast.RelCrosses:
		return true
	}
	return false
}

// ValuationSpecializes reports whether usage specializes the result of its value: it has one that
// is no `default`, and declares no specialization or direction (KerML checkFeatureValuationSpecialization).
func ValuationSpecializes(usage *ast.Usage) bool {
	if usage == nil || usage.Value == nil || usage.ValueIsDefault || usage.Direction != ast.DirNone {
		return false
	}
	for _, rel := range usage.Relationships {
		if rel != nil && specializationKind(rel.Kind) {
			return false
		}
	}
	return true
}
