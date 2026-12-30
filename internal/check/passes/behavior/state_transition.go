package behavior

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// CodeEndpointNotOfMachine marks a transition endpoint naming a vertex the
// machine the transition belongs to does not own (UML 2.5.1 §14.2.3.9).
const CodeEndpointNotOfMachine = "endpoint-not-of-machine"

// CodeNoOutgoingTransition marks a routing pseudostate no transition leaves,
// which a transition reaching it terminates nowhere at (UML 2.5.1 §15.7.18).
const CodeNoOutgoingTransition = "no-outgoing-transition"

// CodeParallelStateTransition marks a transition to or from a direct substate of
// a parallel state, which are concurrent (SysML v2 §8.3.18.5, §8.3.18.6).
const CodeParallelStateTransition = "parallel-state-transition"

// MsgParallelStateTransition reports CodeParallelStateTransition.
const MsgParallelStateTransition = "A parallel state cannot have transitions to or from its substates."

// CodeAccepterSourceNotState marks a transition with an accepter whose source is an
// action usage but no state usage (SysML v2.1 §8.3.18.9 validateTransitionUsageTriggerActions).
const CodeAccepterSourceNotState = "accepter-source-not-state"

// MsgAccepterSourceNotState is the pilot's wording of the same rule.
const MsgAccepterSourceNotState = "A transition with an accepter must have a state as its source."

// CodeNoTransitionSource marks a transition written without a source that no
// member precedes in its body (SysML v2 §7.18.3, TargetTransitionUsage).
const CodeNoTransitionSource = "no-transition-source"

// CodeTransitionSourceNotVertex marks a transition written without a source
// whose preceding member is not a vertex of the machine (SysML v2 §7.18.3).
const CodeTransitionSourceNotVertex = "transition-source-not-vertex"

// CodeEntryTransitionShape marks a transition out of the entry action written
// with a trigger or an effect, which chooses a starting state by its guard alone
// (SysML v2 §7.18.3, EntryTransitionMember).
const CodeEntryTransitionShape = "entry-transition-shape"

// CodeEntryTransitionTarget marks a transition out of the entry action whose
// target is a vertex but not a state the body can start in (SysML v2 §7.18.3).
const CodeEntryTransitionTarget = "entry-transition-target"

// StateTransitionPass checks that every transition names one source and one
// target vertex of its own machine (UML 2.5.1 §14.2.3.9), and that a routing
// pseudostate is left by one (§15.7.18).
type StateTransitionPass struct{}

// Level reports the name-resolution level: resolved endpoints are all it reads.
func (StateTransitionPass) Level() kit.PassLevel { return kit.LevelNameResolution }

// Run checks every state machine the document declares, and the source of every
// transition with an accepter wherever it is written.
func (StateTransitionPass) Run(ctx *kit.Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || ctx.Index == nil || root == nil {
		return nil
	}
	rootScope := ctx.Index.DocumentRoot(name)
	if rootScope == nil {
		return nil
	}
	checker := &transitionChecker{resolver: ctx.Resolver(), model: ctx.Model(), judged: map[*ast.TransitionMember]bool{}}
	checker.checkAccepterSources(ctx, rootScope)
	checker.findMachines(rootScope, root.Members)
	return checker.diags
}

// transitionChecker accumulates the diagnostics of one document.
type transitionChecker struct {
	resolver *resolve.Resolver
	model    *semantics.Model
	// judged are the transitions whose source checkAccepterSources reported.
	judged map[*ast.TransitionMember]bool
	diags  []diag.Diagnostic
	// ordered are the members between the regions of a parallel state, each with
	// that state: an endpoint naming one of its regions names no vertex.
	ordered map[ast.Node]parallelState
}

// parallelState is a parallel state with its regions, the states its body declares directly.
type parallelState struct {
	owner   ast.Node
	regions map[ast.Node]bool
}

// machine holds what checking one state machine needs: the vertices it owns,
// those its transitions leave, and its routing pseudostates in source order.
type machine struct {
	vertices            map[ast.Node]bool
	sources             map[ast.Node]bool
	unresolved          map[string]bool
	invalidEntryTargets map[ast.Node]bool
	routing             []routingDecl
}

// routingDecl is a routing pseudostate as declared: a PseudostateNode of the
// extension notation, or a state usage a StateMachines metadata annotation
// declares one through.
type routingDecl struct {
	decl ast.Node
	kind ast.PseudostateKind
	name string
}

// findMachines walks the document for state machine declarations. A state inside
// another state is one of its vertices, so machine bodies are not searched.
func (c *transitionChecker) findMachines(scope *symbols.Scope, members []ast.Node) {
	for _, member := range members {
		decl := kit.UnwrapMembership(member)
		child := kit.BodyScope(scope, decl)
		switch n := decl.(type) {
		case *ast.Package:
			c.findMachines(child, n.Members)
		case *ast.Namespace:
			c.findMachines(child, n.Members)
		case *ast.Definition:
			if n.Kind == ast.DefState {
				c.checkParallelStates(n, n.Members, n.IsParallel, child)
				c.checkMachine(n, child)
				continue
			}
			c.findMachines(child, n.Members)
		case *ast.Usage:
			if n.Kind == ast.UsageState {
				c.checkParallelStates(n, n.Members, n.IsParallel, child)
				c.checkMachine(n, child)
				continue
			}
			c.findMachines(child, n.Members)
		}
	}
}

// checkMachine checks the transitions of one machine against the vertices it
// owns, then reports the routing pseudostates none of them leaves.
func (c *transitionChecker) checkMachine(decl ast.Node, scope *symbols.Scope) {
	// A machine whose vertices do not collect is one lowering reports about, and
	// checking endpoints against a partial set would report legal ones.
	vertices, err := lower.VertexDeclsResolving(decl, scope, c.resolver)
	if err != nil {
		return
	}
	m := &machine{
		vertices:            vertices,
		sources:             map[ast.Node]bool{},
		unresolved:          map[string]bool{},
		invalidEntryTargets: map[ast.Node]bool{},
	}
	c.walkBody(m, scope, ast.DeclMembers(decl), decl)

	for _, ps := range m.routing {
		if m.sources[ps.decl] || m.unresolved[ps.name] || m.invalidEntryTargets[ps.decl] {
			continue
		}
		c.report(ps.decl.Span(), CodeNoOutgoingTransition, fmt.Sprintf(
			"%s %s has no outgoing transition, so a transition reaching it terminates nowhere",
			ps.kind, ps.name))
	}
}

// checkParallelStates reports transitions to or from a parallel state's direct substates, its
// regions (SysML v2 §8.3.18.5, §8.3.18.6); a succession, or an edge between pseudostates, is allowed.
func (c *transitionChecker) checkParallelStates(owner ast.Node, members []ast.Node, parallel bool, scope *symbols.Scope) {
	state := parallelState{owner: owner}
	if parallel {
		state.regions = c.directSubstates(members, scope)
	}
	for _, member := range members {
		decl := kit.UnwrapMembership(member)
		// A transition's source and target are the features its ends end in, however reached.
		if parallel && isTransitionUsage(owner, decl) && c.namesRegion(decl, state, scope, c.endsInRegion) {
			c.report(decl.Span(), CodeParallelStateTransition, MsgParallelStateTransition)
		}
		if parallel && c.namesRegion(decl, state, scope, c.isRegion) {
			if c.ordered == nil {
				c.ordered = map[ast.Node]parallelState{}
			}
			c.ordered[decl] = state
		}
		switch n := decl.(type) {
		case *ast.Definition:
			if n.Kind == ast.DefState {
				c.checkParallelStates(n, n.Members, n.IsParallel, kit.BodyScope(scope, n))
			}
		case *ast.Usage:
			if n.Kind == ast.UsageState {
				c.checkParallelStates(n, n.Members, n.IsParallel, kit.BodyScope(scope, n))
			}
		case *ast.StateNode:
			c.checkParallelStates(n, n.Substates, false, kit.BodyScope(scope, n))
		}
	}
}

// directSubstates are the states a body declares directly, which in a parallel
// body are its regions.
func (c *transitionChecker) directSubstates(members []ast.Node, scope *symbols.Scope) map[ast.Node]bool {
	states := map[ast.Node]bool{}
	for _, member := range members {
		switch n := kit.UnwrapMembership(member).(type) {
		case *ast.StateNode, *ast.SubstateMember:
			states[n] = true
		case *ast.Usage:
			if n.Kind == ast.UsageState {
				if _, ok := lower.PseudostateMetadata(c.resolver, scope, n); ok {
					continue
				}
				if name, _ := ast.EffectiveName(n); name != "" {
					states[n] = true
				}
			}
		}
	}
	return states
}

// namesRegion reports whether an end of a succession or transition is a region by the given
// reading, rather than a pseudostate or a state inside one.
func (c *transitionChecker) namesRegion(
	decl ast.Node, state parallelState, scope *symbols.Scope,
	region func(ast.Node, parallelState, *symbols.Scope) bool,
) bool {
	for _, end := range orderingEndpoints(decl) {
		if region(end, state, scope) {
			return true
		}
	}
	return false
}

// endsInRegion reports whether the feature an endpoint ends in is one of the state's regions,
// by whatever name or chain reaches it.
func (c *transitionChecker) endsInRegion(end ast.Node, state parallelState, scope *symbols.Scope) bool {
	if end == nil {
		return false
	}
	sym, ok := c.resolver.EndpointSymbol(scope, end)
	return ok && sym != nil && state.regions[kit.UnwrapMembership(sym.Decl)]
}

// isRegion reports whether an endpoint is one of this state's own regions, which is no vertex. A chain
// is one only through the state itself: `other.a` is a substate of another state so typed.
func (c *transitionChecker) isRegion(end ast.Node, state parallelState, scope *symbols.Scope) bool {
	if !c.endsInRegion(end, state, scope) {
		return false
	}
	through, chained := c.chainedThrough(end, scope)
	return !chained || (through != nil && kit.UnwrapMembership(through.Decl) == state.owner)
}

// chainedThrough is the feature a chained endpoint reaches its last step through (`m` of `m.a`),
// and whether the endpoint is a chain at all.
func (c *transitionChecker) chainedThrough(end ast.Node, scope *symbols.Scope) (*symbols.Symbol, bool) {
	switch n := end.(type) {
	case *ast.FeatureChainExpr:
		sym, _ := c.resolver.EndpointSymbol(scope, lower.EndpointRef(n.Operand))
		return sym, true
	case *ast.QualifiedName:
		last := len(n.Parts) - 1
		if last < 1 || !n.Parts[last].Chained {
			return nil, false
		}
		sym, _ := c.resolver.PartSymbol(n, last-1)
		return sym, true
	}
	return nil, false
}

// checkOrdered checks the endpoints of a member between regions that name no region:
// such an end is still a vertex of this machine, or the entry action it starts from.
func (c *transitionChecker) checkOrdered(m *machine, scope *symbols.Scope, decl ast.Node, state parallelState, starts map[ast.Node]bool) {
	for i, end := range orderingEndpoints(decl) {
		if end != nil && !c.isRegion(end, state, scope) {
			c.checkEndpoint(m, scope, end, i == 1, starts)
		}
	}
}

// orderingEndpoints are the endpoints a succession or transition names, source first, in any
// of the notations one is written in: a name or a feature chain, nil for an end left out.
func orderingEndpoints(decl ast.Node) []ast.Node {
	switch n := decl.(type) {
	case *ast.SuccessionEdge:
		return []ast.Node{lower.EndpointRef(n.Source), lower.EndpointRef(n.Target)}
	case *ast.TransitionMember:
		return []ast.Node{lower.EndpointRef(n.Source), lower.EndpointRef(n.Target)}
	case *ast.TransitionEdge:
		return []ast.Node{lower.EndpointRef(n.Source), lower.EndpointRef(n.Target)}
	case *ast.Usage:
		if n.Kind != ast.UsageSuccession && n.Kind != ast.UsageTransition {
			return nil
		}
		ends := make([]ast.Node, 0, 2)
		for _, end := range n.ConnectorEnds {
			ends = append(ends, lower.EndpointRef(end.AttachedTarget()))
		}
		return ends
	}
	return nil
}

// checkAccepterSources judges the source of every transition with an accepter, which name
// resolution left unjudged: an action that is no state, else what is no vertex of a machine.
func (c *transitionChecker) checkAccepterSources(ctx *kit.Context, root *symbols.Scope) {
	for _, at := range kit.ScopedNodes(ctx, root) {
		n, ok := at.Node.(*ast.TransitionMember)
		if !ok || n.Trigger == nil || n.Source == nil {
			continue
		}
		sym, ok := c.resolver.TransitionSourceSymbol(at.Scope, n)
		switch {
		case !ok:
			continue
		case c.model.IsActionUsageButNoState(sym):
			c.diags = append(c.diags, accepterSourceDiagnostic(n))
		case c.resolver.EndpointNotAVertex(at.Scope, n.Source, sym):
			d := resolve.NotAVertexDiagnostic(n.Source)
			c.report(d.Span, d.Code, d.Message)
		default:
			continue
		}
		c.judged[n] = true
	}
}

// accepterAfterAction reports whether source, the member a transition written without a
// source leaves, is an action that is no state, which an accepter may not wait in.
func (c *transitionChecker) accepterAfterAction(scope *symbols.Scope, source ast.Node) bool {
	return !isEdge(source) && c.model.IsActionUsageButNoState(scope.MemberDeclaring(source))
}

// accepterSourceDiagnostic reports the accepter rule at the accepter itself.
func accepterSourceDiagnostic(n *ast.TransitionMember) diag.Diagnostic {
	at := n.TriggerSpan
	if at.Len == 0 {
		at = n.Trigger.Span()
	}
	return diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     at,
		Message:  MsgAccepterSourceNotState,
		Code:     CodeAccepterSourceNotState,
		Source:   "state-transition",
	}
}

// isTransitionUsage reports whether a member of owner's state body is a TransitionUsage in
// any of its notations, a `then x;` after a state included, and not a SuccessionAsUsage.
func isTransitionUsage(owner, decl ast.Node) bool {
	switch n := decl.(type) {
	case *ast.TransitionMember, *ast.TransitionEdge:
		return true
	case *ast.SuccessionEdge:
		return ast.IsStateTargetTransition(owner, n)
	case *ast.Usage:
		return n.Kind == ast.UsageTransition
	}
	return false
}

// walkBody collects the transitions and routing pseudostates of a machine body,
// descending into its states and regions with the scope each was declared in.
// owner is the declaration whose body this is, whose entry actions a transition
// written here may leave — the same body lowering reads them from.
func (c *transitionChecker) walkBody(m *machine, scope *symbols.Scope, members []ast.Node, owner ast.Node) {
	starts := map[ast.Node]bool{}
	for _, action := range ast.EntryActions(members) {
		starts[action] = true
	}
	for _, action := range ast.StateEntryActions(owner) {
		starts[action] = true
	}
	for _, member := range members {
		decl := kit.UnwrapMembership(member)
		if state, ok := c.ordered[decl]; ok {
			c.checkOrdered(m, scope, decl, state, starts)
			continue
		}
		switch n := decl.(type) {
		case *ast.TransitionMember:
			c.walkTransition(m, scope, members, n, starts)
		case *ast.SuccessionEdge:
			// `succession first off then busy;`, whose source is elided by the `entry; then off;` form.
			if n.Source != nil {
				m.markLeft(c.checkEndpoint(m, scope, n.Source, false, c.startsOf(m, scope, n.Target, true, starts)), n.Source)
			}
			c.checkEndpoint(m, scope, n.Target, true, nil)
		case *ast.TransitionEdge:
			m.markLeft(c.checkEndpoint(m, scope, n.Source, false, nil), n.Source)
			c.checkEndpoint(m, scope, n.Target, true, nil)
		case *ast.PseudostateNode:
			if routingPseudostate(n.Kind) {
				m.routing = append(m.routing, routingDecl{decl: n, kind: n.Kind, name: n.Name})
			}
		case *ast.StateNode:
			c.walkBody(m, kit.BodyScope(scope, n), n.Substates, n)
			for _, region := range n.Regions {
				c.walkBody(m, kit.BodyScope(scope, region), region.States, nil)
			}
		case *ast.StateRegion:
			c.walkBody(m, kit.BodyScope(scope, n), n.States, nil)
		case *ast.Usage:
			c.walkUsage(m, scope, n, starts)
		}
	}
}

// walkTransition checks the two ends of a transition member of a machine body.
func (c *transitionChecker) walkTransition(m *machine, scope *symbols.Scope, members []ast.Node, n *ast.TransitionMember, starts map[ast.Node]bool) {
	switch {
	case n.Source == nil:
		c.checkImplicitSource(m, scope, members, n)
	case n.Trigger == nil && c.entryActionSource(scope, n.Source, starts):
		c.checkEntryTransitionTarget(m, scope, n.Target)
	case c.judged[n]:
		m.markLeft(nil, n.Source)
	default:
		m.markLeft(c.checkEndpoint(m, scope, n.Source, false, c.startsOf(m, scope, n.Target, true, starts)), n.Source)
	}
	c.checkEndpoint(m, scope, n.Target, true, nil)
}

// walkUsage collects what a usage written in a machine body declares: a routing
// pseudostate, a state whose body is walked in turn, or a succession between vertices.
func (c *transitionChecker) walkUsage(m *machine, scope *symbols.Scope, n *ast.Usage, starts map[ast.Node]bool) {
	// `#choice state pick;` and its siblings declare a routing
	// pseudostate as a metadata annotation, not a substate.
	if kind, ok := lower.PseudostateMetadata(c.resolver, scope, n); ok {
		if routingPseudostate(kind) {
			name, _ := ast.EffectiveName(n)
			m.routing = append(m.routing, routingDecl{decl: n, kind: kind, name: name})
		}
		return
	}
	switch n.Kind {
	case ast.UsageState:
		c.walkBody(m, kit.BodyScope(scope, n), n.Members, n)
	case ast.UsageSuccession:
		// A succession is a connector whose two ends name vertices, as a
		// name (`c::c1`) or a feature chain (`c.c1`).
		if len(n.ConnectorEnds) == 2 {
			source := lower.EndpointRef(n.ConnectorEnds[0].AttachedTarget())
			target := lower.EndpointRef(n.ConnectorEnds[1].AttachedTarget())
			m.markLeft(c.checkEndpoint(m, scope, source, false, c.startsOf(m, scope, target, true, starts)), source)
			c.checkEndpoint(m, scope, target, true, nil)
		}
	}
}

// checkImplicitSource checks that the member before a sourceless transition in its body,
// the source it leaves (SysML v2 §7.18.3), is a state of the machine, as lowering requires.
func (c *transitionChecker) checkImplicitSource(m *machine, scope *symbols.Scope, members []ast.Node, n *ast.TransitionMember) {
	source, err := lower.ImplicitSource(members, n)
	if err != nil {
		c.report(n.Span(), CodeNoTransitionSource, err.Error())
		return
	}
	if m.vertices[source] && lower.IsStateSourceDecl(c.resolver, scope, source) {
		m.markLeft(source, nil)
		return
	}
	if lower.IsEntryTransition(source) {
		c.checkEntryTransition(m, scope, n)
		return
	}
	// The member before it is the source it leaves, so an accepter needs it to be a state.
	if n.Trigger != nil && c.accepterAfterAction(scope, source) {
		c.diags = append(c.diags, accepterSourceDiagnostic(n))
		return
	}
	// A state of the body that is no vertex is a region of a parallel state.
	region := resolve.IsVertex(source) && !isMarker(source) && lower.IsStateSourceDecl(c.resolver, scope, source)
	c.report(n.Span(), CodeTransitionSourceNotVertex,
		(&lower.TransitionSourceError{Source: source, Region: region}).Error())
}

// checkEntryTransition checks `entry; if c then s;`, a transition out of the body's
// entry action: it carries a guard alone and starts the body in a state.
func (c *transitionChecker) checkEntryTransition(m *machine, scope *symbols.Scope, n *ast.TransitionMember) {
	if n.Trigger != nil || len(n.Effect) > 0 {
		c.report(n.Span(), CodeEntryTransitionShape, (&lower.EntryTransitionShapeError{Transition: n}).Error())
		return
	}
	c.checkEntryTransitionTarget(m, scope, n.Target)
}

func (c *transitionChecker) checkEntryTransitionTarget(m *machine, scope *symbols.Scope, target ast.Node) {
	if target == nil {
		return
	}
	sym, ok := c.resolver.EndpointSymbol(scope, target)
	if !ok || !m.vertices[sym.Decl] {
		return
	}
	if lower.IsStateSourceDecl(c.resolver, scope, sym.Decl) {
		return
	}
	if _, routing := entryRoutingKind(c.resolver, scope, sym.Decl); routing && sym.OwnerScope == scope {
		return
	}
	if _, pseudo := sym.Decl.(*ast.PseudostateNode); pseudo {
		m.invalidEntryTargets[sym.Decl] = true
	} else if usage, usageDecl := sym.Decl.(*ast.Usage); usageDecl {
		if _, annotated := lower.PseudostateMetadata(c.resolver, scope, usage); annotated {
			m.invalidEntryTargets[sym.Decl] = true
		}
	}
	c.report(target.Span(), CodeEntryTransitionTarget, (&lower.EntryTransitionTargetError{Target: sym.Decl}).Error())
}

func entryRoutingKind(resolver *resolve.Resolver, scope *symbols.Scope, decl ast.Node) (ast.PseudostateKind, bool) {
	switch node := decl.(type) {
	case *ast.PseudostateNode:
		return node.Kind, node.Kind == ast.PseudostateJunction || node.Kind == ast.PseudostateChoice
	case *ast.Usage:
		kind, ok := lower.PseudostateMetadata(resolver, scope, node)
		return kind, ok && (kind == ast.PseudostateJunction || kind == ast.PseudostateChoice)
	default:
		return -1, false
	}
}

func (c *transitionChecker) entryActionSource(scope *symbols.Scope, source ast.Node, starts map[ast.Node]bool) bool {
	sym, ok := c.resolver.EndpointSymbol(scope, source)
	return ok && starts[sym.Decl]
}

// startsOf returns the entry actions a transition of this shape may leave: only a
// bare completion transition into a state names the state the machine starts in,
// which is the shape lowering reads (SysML 7.19.3).
func (c *transitionChecker) startsOf(
	m *machine,
	scope *symbols.Scope,
	target ast.Node,
	bare bool,
	starts map[ast.Node]bool,
) map[ast.Node]bool {
	if !bare || lower.EndpointRef(target) == nil {
		return nil
	}
	sym, ok := c.resolver.EndpointSymbol(scope, target)
	if !ok {
		return nil
	}
	decl := sym.Decl
	if !m.vertices[decl] {
		return nil
	}
	if pseudostate, ok := decl.(*ast.PseudostateNode); ok {
		if pseudostate.Kind != ast.PseudostateJunction && pseudostate.Kind != ast.PseudostateChoice {
			return nil
		}
	}
	if usage, ok := decl.(*ast.Usage); ok {
		if kind, annotated := lower.PseudostateMetadata(c.resolver, scope, usage); annotated {
			if kind != ast.PseudostateJunction && kind != ast.PseudostateChoice {
				return nil
			}
		}
	}
	return starts
}

// checkEndpoint reports an endpoint naming something no transition of this
// machine may reach, and returns what it named. An unresolved one is left to
// name resolution. starts are the entry actions this source may leave, each
// standing in for a start pseudostate.
func (c *transitionChecker) checkEndpoint(
	m *machine,
	scope *symbols.Scope,
	target ast.Node,
	isTarget bool,
	starts map[ast.Node]bool,
) ast.Node {
	if lower.EndpointRef(target) == nil {
		return nil
	}
	sym, ok := c.resolver.EndpointSymbol(scope, target)
	if !ok {
		return nil
	}
	decl := sym.Decl
	if m.vertices[decl] ||
		c.resolver.MachineStateVertex(scope, endpointName(target), sym) {
		return decl
	}
	// A `first m then x` marker gets no incoming transition (UML 15.7.18), so a
	// marker target is illegal; a transition out of one is left to lowering.
	if isMarker(decl) && !isTarget {
		return decl
	}
	// A transition out of the body's entry action says which state the machine
	// starts in, the action standing in for a start pseudostate (SysML 7.19.3).
	if starts[decl] && !isTarget {
		return decl
	}
	c.report(target.Span(), CodeEndpointNotOfMachine, fmt.Sprintf(
		lower.NotAVertexFormat, lower.EndpointText(target), lower.VertexKind(decl)))
	return decl
}

// report records one diagnostic of this pass.
func (c *transitionChecker) report(span source.Span, code, message string) {
	c.diags = append(c.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     span,
		Message:  message,
		Code:     code,
		Source:   "state-transition",
	})
}

// markLeft records the vertex a transition leaves by declaration, so sibling
// regions declaring same-named pseudostates do not mask each other's dead ends.
// An endpoint naming no vertex is recorded by name instead: what it meant to
// leave is unknown, and reporting that as a dead end would be a false positive.
func (m *machine) markLeft(decl, target ast.Node) {
	if decl != nil {
		m.sources[decl] = true
		return
	}
	if name, _ := ast.TargetName(target); name != "" {
		m.unresolved[name] = true
	}
}

// isEdge reports whether decl relates other members of its body rather than
// being one a transition written without a source could leave.
func isEdge(decl ast.Node) bool {
	switch n := decl.(type) {
	case *ast.TransitionMember, *ast.TransitionEdge:
		return true
	case *ast.Usage:
		return n.Kind.IsEdge()
	}
	return false
}

// isMarker reports whether decl is a `first`/`then` marker rather than a state
// or pseudostate: what an action body's control flow is written with.
func isMarker(decl ast.Node) bool {
	switch decl.(type) {
	case *ast.InitialNode, *ast.FinalNode:
		return true
	}
	return false
}

// routingPseudostate reports whether a pseudostate only routes onward. History
// is excluded: what it reaches needs no transition.
func routingPseudostate(kind ast.PseudostateKind) bool {
	switch kind {
	case ast.PseudostateChoice, ast.PseudostateJunction, ast.PseudostateFork, ast.PseudostateJoin:
		return true
	}
	return false
}

// endpointName is the name an endpoint ends in: the member of a chain (`c1` of
// `c.c1`), or the name itself.
func endpointName(target ast.Node) *ast.QualifiedName {
	if chain, ok := target.(*ast.FeatureChainExpr); ok {
		return chain.Member
	}
	return ast.AsQualifiedName(target)
}
