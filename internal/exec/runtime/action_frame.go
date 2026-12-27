package runtime

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A nested action usage is a subperformance (`Actions::Action::subactions :> subperformances`):
// each token performs it anew in a frame of its own, with the enclosing performances in lexical reach.

// performances runs the nested performances of one behavior under root, its own,
// evaluated in ctx as self: an action's executor is one, a state behavior's body another.
type performances struct {
	ctx   *Context
	self  *Instance
	root  *actionFrame
	owner performanceOwner
	// occurrence is the performance instance the root frame runs as, when the
	// performed usage materialized one: `this` inside a behavior def denotes it.
	occurrence *Instance
	// behavior is the action or state machine the trace names as making what
	// these performances send and draw; nil for a body no behavior owns.
	behavior *symbols.Symbol
	// stepping is the token whose step is running, in the step-th executor step.
	stepping int64
	step     int
	// thisOccurrence materializes the performance occurrence `this` denotes the
	// first time a directly run definition denotes it; nil where none can be.
	thisOccurrence func() (*Instance, error)
	// flow is the executor holding the tokens these performances run under, which a
	// terminate drops when it ends one of them.
	flow *ActionExecutor
	// asserted are the constraints each action node performed asserts, once listed.
	asserted map[ast.Node][]Asserted
	// through are the bindings the performer writes through the performed feature to
	// pins of the root flow's nodes (`bind run.measure.report = theReport;`).
	through []throughBinding
}

// throughBinding is a binding an object writes through a feature it performs, with
// the object it is written on.
type throughBinding struct {
	lower.PinBinding
	on *Instance
}

// performanceOwner is the behavior whose nodes perform — an action executor or a state
// behavior (state_statements.go): what its root holds, what is around it, how a node's flow runs.
type performanceOwner interface {
	// setFeature writes a feature the root performance holds, checked and stored by its holder.
	setFeature(name string, value Value) error
	// assignAround writes a name no performance nor block around a node holds to
	// what is around the root, reporting whether something there holds it.
	assignAround(name string, value Value) (bool, error)
	// forwardAround is assignAround for an output forwarded by name, which no assignment wrote.
	forwardAround(name string, value Value) (bool, error)
	// returnAround is assignAround for an output a performed action returns past
	// every frame: what is around the root may also keep it for a caller.
	returnAround(name string, value Value) (bool, error)
	// pauseAt pauses the run before node, in the flow of within, performs where a breakpoint is set on it.
	pauseAt(within []NodeRef, node NodeRef) error
	// runOwnFlow runs the flow perf's node states of its own to completion.
	runOwnFlow(perf *actionFrame) error
	// endsOwn reports whether a terminate may end the root performance: an action's
	// or a state behavior's ends at the statement; a case's own flow cannot be ended.
	endsOwn() bool
}

// actionFrame is one performance: the action's own (node nil) or a nested node's.
type actionFrame struct {
	// at is the node of a flow the performance is of, block the body statement a block's
	// performance is of, which no flow holds; both are zero for the action's own.
	at    NodeRef
	block ast.Node
	graph *lower.ActionGraph // the flow this performance runs, nil for a leaf node
	// flow is the graph node is a node of: parent's own, or the flow of a block
	// in a body parent runs (lower/block_graph.go). nil for the action's own.
	flow   *lower.ActionGraph
	scope  *symbols.Scope // the namespace the performance's features resolve in
	parent *actionFrame
	// body marks a performance for a loop or branch body's own flow, which holds no
	// features of its own; occurrence is the object held for a performance, when one is.
	body       bool
	occurrence *Instance
	// locals are the block-local bindings entered around node in parent's body,
	// outermost first: a loop variable the node's declarations read.
	locals     []map[string]Value
	localCells []*bodyCells
	localHeld  []map[*symbols.Symbol]string
	// outer are the frames around a root performance its bodies read but no performance
	// holds, outermost first: a state machine's data and its states' attributes.
	outer []frame
	// perfs runs the performances this performance belongs to, so a write
	// through its frame lands on the run's own path (setFrameFeature).
	perfs *performances
	// live counts the tokens still running in this performance's flow, which a
	// fork inside it raises and a join or a retiring token lowers.
	live int
	// repeats holds each arrival's barrier and live performances of a repeated node.
	repeats map[repetitionGroupID]*stepRepetition
	// repetition is the instance index when this frame is a repeated step.
	repetition      int64
	repetitionGroup repetitionGroupID
	// inBody marks a flow a body statement runs to completion (runSubflow) rather
	// than a token of the enclosing flow, so its last token retires instead of leaving.
	inBody bool
	// connections are the connectors a send in this flow may route through:
	// those of every flow around it, this one's own included.
	connections []lower.Connection
	// data holds the values the performance's own features hold.
	data  map[string]Value
	cells *bodyCells
	// features are the parameters and attributes the performance holds, by name.
	features map[string]ast.FeatureDirection
	// aliases map each name a held feature redefines to the feature's own name.
	aliases map[string]string
	// declared indexes the features by the declaration each is, and those it redefines.
	declared map[*symbols.Symbol]string
	// shadowed marks a performance holding a hidden inherited feature under its
	// ShadowedKey, whose assignments written elsewhere resolve their target first.
	shadowed bool
	// optional holds the held features whose multiplicity admits no value at all.
	optional map[string]bool
	// sharedShape marks features, aliases, declared and unvalued as the Model's
	// memoized performanceShape maps, copied by ownShape before a write.
	sharedShape bool
	// unvalued holds the attributes the performance declares with no value, which
	// read as missing until written rather than as an enclosing frame's same name.
	unvalued map[string]bool
	// assertions holds the verdicts of a case run for a report; nil for any other.
	assertions *caseAssertions
	// result names the parameter a value read of the performance stands for,
	// "" when the action it performs states no result parameter.
	result string
	// began is the activation the performance began in, which orders performances.
	began int64
	// heldAt is the ID of the token parked at node whose step this performance ends
	// before it began, a terminate having named the node (beginPending); 0 otherwise.
	heldAt int64
	// run is the identity of this performance among the context's runs (Context.newRun).
	run int64
	// callee is the action a `Callee(...)` node performs, resolved or settled by its
	// arguments' values as they were bound; nil for a node performing no such call.
	callee *symbols.Symbol
	// step is the usage a typed node performs as the action it is, its performance
	// being a tool's or dynamics rather than its merged body's flow; nil otherwise.
	step *symbols.Symbol
	// performs is the flow of the action a typed or invoked node performed, whose
	// subactions the node's performance adopted as its own. nil otherwise.
	performs *lower.ActionGraph
	// outputs names the output parameters of that action, which return to the
	// same-named enclosing features once the performance ends.
	outputs []string
	// subactions holds the latest performance of each node of graph, which is
	// what a read of the node's pins by name sees.
	subactions map[NodeRef]*actionFrame
	// repeatedPerfs holds every performance of a repeated node, by repetition
	// index, so a read of its features from outside sees them all.
	repeatedPerfs map[NodeRef][]*actionFrame
	// pending queues what flows and bindings delivered to a node's pins ahead of
	// its performances, each of which takes the oldest delivery at each pin.
	pending map[NodeRef]map[string][]Value
	// held queues what object flows delivered to the inputs of a fork, join or merge
	// until a token passes it, each value with the flow that brought it.
	held map[NodeRef]map[string][]nodeObject
	// staged locates, per target node and pin, the queued value each streaming source
	// performance's latest write left, which the source's next write replaces.
	staged map[NodeRef]map[string][]stagedStream
	// nested queues deliveries to pins of the nodes under a node (`leg.inner.v`) ahead
	// of its next performance, which forwards them to its own nodes.
	nested map[NodeRef][]nestedDelivery
	// ended marks a performance that has completed, so a delivery to a node under it
	// waits for the next performance rather than reaching one that is over.
	ended bool
	// streamed marks the pins whose writes this performance carried on along a
	// streaming flow, so its completion does not carry the last of them again.
	streamed map[string]bool
	// unreceived holds, per target node, the values streaming flows carried after the
	// node's latest performance ended; a later performance takes each, else it is reported.
	unreceived map[NodeRef][]unreceivedStream
	// nodes are the action nodes a state behavior's performance runs, which its body's
	// blocks declare; the frames of a state machine and its states hold none.
	nodes []NodeRef
	// label names a performance that is no action node's in a diagnostic: a state
	// machine's, a state's or a state behavior's (state_statements.go).
	label string
}

// within lists the nested action nodes whose performances enclose this one, itself
// included, outermost first; empty for the action's own and for no frame at all.
func (f *actionFrame) within() []NodeRef {
	var chain []NodeRef
	for ; f != nil; f = f.parent {
		if f.decl() != nil && !f.body {
			chain = append(chain, f.ref())
		}
	}
	slices.Reverse(chain)
	return chain
}

// ref references the performance's node in the flow it is a node of; the zero
// reference for the action's own.
func (f *actionFrame) ref() NodeRef {
	return f.at
}

// name is the name of the node the performance is of, or of its block's body statement.
func (f *actionFrame) name() string {
	if f.block != nil {
		return ActionNodeName(f.block)
	}
	return f.at.Name()
}

// decl is the declaration the performance is of: its node's, or the body statement a
// block's performance belongs to; nil for the action's own.
func (f *actionFrame) decl() ast.Node {
	if f.block != nil {
		return f.block
	}
	return f.at.Node()
}

// refUnder references node among those a performance of f holds as its own (see
// nodesNamed); the zero reference for one it does not.
func (f *actionFrame) refUnder(node ast.Node) NodeRef {
	switch {
	case f.graph != nil:
		if ref, ok := locateNode(f.graph, node); ok {
			return ref
		}
	case f.flow != nil:
		if flow := lower.NestedFlow(f.flow, f.decl(), node); flow != nil {
			return refOf(flow, node)
		}
	default:
		for _, ref := range f.nodes {
			if ref.Node() == node {
				return ref
			}
		}
	}
	if f.performs != nil {
		if ref, ok := locateNode(f.performs, node); ok {
			return ref
		}
	}
	return NodeRef{}
}

// unreceivedStream is a value a streaming flow carried to a target whose performances
// were all over: it waits at position at in the pending queue of the target's pin.
type unreceivedStream struct {
	flow lower.ObjectFlow
	// source is the node the flow leaves, in the flow of the target it waits at.
	source program.NodeID
	pin    string
	at     int
}

// stagedStream is where in a pending queue the latest value a streaming flow carried
// from a source performance's pin waits: the flow's next value from that pin replaces it.
type stagedStream struct {
	source *actionFrame
	pin    string
	flow   lower.FlowKey
	at     int
}

// nestedDelivery is a value bound for a pin of a node under another: path leads to the
// node from the one the delivery waits at.
type nestedDelivery struct {
	path  []ast.Node
	pin   string
	value Value
}

// boundEnd is a binding with an end at a performance's pin, and the performance of the
// node the binding was written at: perf's own for `p.v`, an enclosing one for `leg.inner.v`.
type boundEnd struct {
	lower.PinBinding
	at *actionFrame
	// flow is the flow whose ids name the binding's nodes: the one it was lowered for.
	flow *lower.ActionGraph
	// exprs is the table the ids of the binding index: that of the flow it was lowered for.
	// ends is the table holding an other end at a node's pin.
	exprs, ends *lower.ExprTable
	// on is the object whose binding reaches through the performed feature to this
	// pin, on which a name at the other end is read and written; nil for a flow's own.
	on *Instance
}

// other is the other end as written, from the table the binding's ids index.
func (b boundEnd) other() ast.Node { return otherEndTree(b.PinBinding, b.exprs, b.ends) }

// otherEndTree is the other end of binding as written: in ends at a node's pin, else in exprs.
func otherEndTree(binding lower.PinBinding, exprs, ends *lower.ExprTable) ast.Node {
	if binding.OtherEndID != 0 {
		return treeOf(ends, binding.OtherEndID)
	}
	return treeOf(exprs, binding.OtherID)
}

// pinText renders the bound end as written: the node path and the pin.
func (b boundEnd) pinText() string {
	text := b.flow.NodeName(b.NodeID)
	for _, step := range b.PathNodes {
		text += "." + NodeRef(step).Name()
	}
	return text + "." + b.Pin
}

// newRootFrame is the performance of the action itself, holding the features of
// shape: the shape's maps are shared with every run, so a write takes copies first.
func (e *ActionExecutor) newRootFrame(shape *performanceShape) *actionFrame {
	root := &actionFrame{
		graph:       e.graph,
		scope:       e.graph.Scope,
		connections: e.graph.Connections,
		data:        make(map[string]Value),
		features:    shape.features,
		aliases:     shape.aliases,
		declared:    shape.declared,
		unvalued:    shape.unvalued,
		shadowed:    shape.shadowed,
		sharedShape: true,
		subactions:  make(map[NodeRef]*actionFrame),
		perfs:       &e.performances,
		run:         e.ctx.newRun(),
	}
	e.registerRootBindings(root)
	return root
}

// ownShape gives a frame holding its shape's shared maps copies of its own, so a
// write to them is this performance's alone.
func (f *actionFrame) ownShape() {
	if !f.sharedShape {
		return
	}
	f.sharedShape = false
	f.features = maps.Clone(f.features)
	f.aliases = maps.Clone(f.aliases)
	f.declared = maps.Clone(f.declared)
	f.unvalued = maps.Clone(f.unvalued)
}

// registerRootBindings installs tracked cells for the root's declared bindings.
func (e *ActionExecutor) registerRootBindings(root *actionFrame) {
	for _, attr := range e.features {
		if !attr.Binding || !attr.Valued() {
			continue
		}
		scope := attr.Scope
		if scope == nil {
			scope = root.graph.Scope
		}
		name := root.key(attr.Name)
		cells := e.performances.bodyCells(root)
		check := func(value *Value) error {
			if err := e.holdAttributeAsReal(attr, value); err != nil {
				return err
			}
			return e.ctx.shapeDeclared(scope, attr.Name, value)
		}
		var cell *bodyCell
		context := func(scope *symbols.Scope) *EvalContext {
			return e.performances.evalBindingContext(root, scope, name, root.began)
		}
		onDerived := func(value *Value) error {
			mirrored, err := e.mirrorBindingOccurrence(attr.Name, *value, cell)
			*value = mirrored
			return err
		}
		cell = e.ctx.registerBodyBindingInContext(cells, name, treeOf(e.ctx.model.exprs, attr.ValueID), scope, check, context, onDerived)
		cell.binding.masked = attr.Name
		cell.binding.place = bindingPlace(attr.Symbol, attr.Name)
	}
}

// declareRootFeatures gives root the graph's attributes and the action's features,
// aliasing what each redefines; a hidden inherited one in attributes marks it shadowed.
func (e *ActionExecutor) declareRootFeatures(root *actionFrame, attributes []lower.Attribute) {
	root.ownShape()
	if root.declared == nil {
		// Sized for every feature it will hold; grown entry by entry it cost a
		// dozen allocations per execution.
		root.declared = make(map[*symbols.Symbol]string, len(e.graph.Attributes)+len(e.ctx.model.semantics.MembersOf(e.action)))
	}
	for _, attr := range e.graph.Attributes {
		root.features[attr.Name] = attr.Direction
		sym := attr.Symbol
		if sym == nil {
			scope := attr.Scope
			if scope == nil {
				scope = e.graph.Scope
			}
			sym = memberSymbol(scope, attr.Node)
		}
		e.ctx.aliasRedefinitions(&root.aliases, sym, attr.Name)
		e.ctx.holdFeature(&root.declared, sym, attr.Name)
	}
	e.addFeatureDirections(root.features, &root.aliases, &root.declared, nil, e.action)
	for _, attr := range attributes {
		root.shadowed = root.shadowed || attr.Shadowed
	}
}

// declareAcceptPayloads gives root the payloads the graph's accepts name: each is a
// feature of the flow its accept sits in, read by the nodes after it. A name a
// feature of root's own already holds stays that feature's (KerML 8.2.3.5.3): the
// payload is then reached through its accept node alone.
func (e *ActionExecutor) declareAcceptPayloads(root *actionFrame) {
	for _, id := range e.graph.NodeIDs() {
		accept, accepts := e.graph.AcceptOf(id)
		if !accepts || accept.ParamName == "" {
			continue
		}
		if _, taken := root.features[accept.ParamName]; taken {
			continue
		}
		root.ownShape()
		root.features[accept.ParamName] = ast.DirNone
		e.ctx.holdFeature(&root.declared, accept.Payload, accept.ParamName)
	}
}

// bindsPayload reports whether f binds accept's payload under its name, which it
// does unless a feature of its own holds that name.
func (f *actionFrame) bindsPayload(accept lower.Accept) bool {
	if accept.Payload != nil {
		if name, held := f.declared[accept.Payload]; held {
			return name == accept.ParamName
		}
	}
	_, taken := f.features[accept.ParamName]
	return !taken || accept.Payload == nil
}

// addFeatureDirections adds the parameters and attributes an action holds, the
// inherited ones included, to features by name, aliasing what each redefines and
// marking in optional, when it is not nil, each new one admitting no value.
func (e *performances) addFeatureDirections(
	features map[string]ast.FeatureDirection, aliases *map[string]string, held *map[*symbols.Symbol]string,
	optional map[string]bool, action *symbols.Symbol,
) {
	if action == nil {
		return
	}
	for _, member := range e.ctx.model.semantics.MembersOf(action) {
		usage, ok := member.Decl.(*ast.Usage)
		if !ok || !lower.DeclaresNodeFeature(usage) {
			continue
		}
		name, _ := ast.EffectiveName(usage)
		if name == "" {
			name = member.Name
		}
		if name == "" {
			continue
		}
		if _, held := features[name]; !held {
			features[name] = usage.Direction
			if optional != nil && e.ctx.admitsNoValue(member) {
				optional[name] = true
			}
		}
		e.ctx.aliasRedefinitions(aliases, member, name)
		e.ctx.holdFeature(held, member, name)
	}
	e.ctx.shadowedInherited(action,
		func(name string) bool { _, ok := features[name]; return ok },
		func(sym *symbols.Symbol) bool { _, ok := (*held)[sym]; return ok },
		func(member *symbols.Symbol, usage *ast.Usage, key string) {
			if _, taken := features[key]; taken {
				return
			}
			features[key] = usage.Direction
			if optional != nil && e.ctx.admitsNoValue(member) {
				optional[key] = true
			}
			e.ctx.holdFeature(held, member, key)
		})
}

// heldKey is the name the performance binds the feature a statement written in
// scope names: its ShadowedKey for a hidden inherited feature, else name.
func (f *actionFrame) heldKey(ctx *Context, scope *symbols.Scope, name string) string {
	if !f.shadowed {
		return name
	}
	return heldKey(ctx, f.declared, f.scope, scope, name)
}

// aliasRedefinitions maps every name sym redefines, by clause, to name: a body
// written against the redefined feature then reads the redefining one.
func (ctx *Context) aliasRedefinitions(aliases *map[string]string, sym *symbols.Symbol, name string) {
	if sym == nil || name == "" {
		return
	}
	seen := map[*symbols.Symbol]bool{sym: true}
	var visit func(*symbols.Symbol)
	visit = func(s *symbols.Symbol) {
		for _, redefined := range ctx.model.semantics.RedefinedFeatures(s) {
			if redefined == nil || seen[redefined] {
				continue
			}
			seen[redefined] = true
			*aliases = program.AliasRedefined(*aliases, redefined.Name, name)
			visit(redefined)
		}
	}
	visit(sym)
}

// declareUnvalued records an attribute the performance declares with no value: a
// read of it answers missing until a write binds it, whatever an enclosing frame
// binds the name to.
func (f *actionFrame) declareUnvalued(name string, dir ast.FeatureDirection, isResult, optional, valued bool) {
	if dir != ast.DirNone || isResult || optional || valued || name == "" {
		return
	}
	if f.unvalued == nil {
		f.unvalued = make(map[string]bool)
	}
	f.unvalued[f.key(name)] = true
}

// key is the name the performance holds name under: its redefinition's, else its own.
func (f *actionFrame) key(name string) string {
	return program.Canonical(f.aliases, name)
}

// beginPerformance starts a performance of the node at, of parent's flow or a block's with locals bound,
// seeding its pins from deliveries, callee arguments, input bindings and declared defaults, in that order.
func (e *performances) beginPerformance(
	parent *actionFrame, at NodeRef,
	locals []map[string]Value, localCells []*bodyCells, localHeld []map[*symbols.Symbol]string, within *Instance,
) (*actionFrame, error) {
	flow := at.Graph
	perf := &actionFrame{
		at:          at,
		flow:        flow,
		scope:       flow.ScopeOf(at.ID),
		parent:      parent,
		locals:      locals,
		localCells:  localCells,
		localHeld:   localHeld,
		connections: parent.connections,
		data:        make(map[string]Value),
		features:    make(map[string]ast.FeatureDirection),
		perfs:       e,
		run:         e.ctx.newRun(),
	}
	if perf.scope == nil {
		perf.scope = parent.scope
	}
	if sub := flow.SubflowOf(at.ID); sub != nil {
		step, err := e.performedStep(at)
		if err != nil {
			return nil, err
		}
		if step != nil {
			perf.step = step
		} else {
			graph, err := unfoldSubflow(sub, flow.NodeName(at.ID))
			if err != nil {
				return nil, err
			}
			perf.graph = graph
			perf.live = 1
			perf.connections = joinConnections(parent.connections, graph.Connections)
			perf.subactions = make(map[NodeRef]*actionFrame)
		}
	}
	pins, err := e.nodePinsAt(at)
	if err != nil {
		return nil, err
	}
	perf.features = pins.directions
	perf.aliases = pins.aliases
	perf.declared = pins.declared
	perf.shadowed = pins.shadowed
	perf.optional = pins.optional
	perf.result = pins.result
	if flow.FormOf(at.ID) == lower.FormUsage {
		if _, merged := mergedTypedInvocationAt(flow, at.ID); merged {
			for name, direction := range pins.directions {
				if direction == ast.DirOut || direction == ast.DirInOut {
					perf.outputs = append(perf.outputs, name)
				}
			}
			sort.Strings(perf.outputs)
		}
	}
	// The performance is ongoing before anything seeding it streams, so a value carried
	// back to its node reaches it rather than waiting for a later performance.
	if parent.subactions == nil {
		parent.subactions = make(map[NodeRef]*actionFrame)
	}
	previous, hadPrevious := parent.subactions[at]
	parent.subactions[at] = perf
	if err := e.seedPerformance(parent, at, perf); err != nil {
		if hadPrevious {
			parent.subactions[at] = previous
		} else {
			delete(parent.subactions, at)
		}
		return nil, err
	}
	if err := e.holdNodeOccurrence(perf, within); err != nil {
		return nil, err
	}
	e.markPerformance(flow, at.ID, false)
	return perf, nil
}

// featurePlace is the place a performance's cell for one of its node's own
// features records its marks at: the feature as the node's scope declares it.
func featurePlace(feature lower.Feature) lower.Place {
	if feature.Shadowed || feature.Scope == nil {
		return lower.Place{}
	}
	sym, _ := resolve.FeatureSymbolInScope(feature.Scope, []string{feature.Name})
	return bindingPlace(sym, feature.Name)
}

// seedPerformance seeds perf's pins from deliveries, then the arguments it passes its
// callee, then input bindings, then its own declared defaults.
func (e *performances) seedPerformance(parent *actionFrame, at NodeRef, perf *actionFrame) error {
	flow := at.Graph
	activation, endStep := e.ctx.beginStep()
	defer endStep()
	perf.began = activation
	for _, feature := range flow.FeaturesOf(at.ID) {
		if !feature.Binding || !feature.Bound() {
			continue
		}
		check := func(value *Value) error {
			return e.ctx.checkBodyDeclarationAs(feature.Scope, perf.describe, feature.Name, value)
		}
		context := func(scope *symbols.Scope) *EvalContext {
			return e.evalBindingContext(perf, scope, feature.Name, activation)
		}
		cell := e.ctx.registerBodyBindingInContext(
			e.bodyCells(perf), perf.key(feature.Name), treeOf(flow.Exprs, feature.ValueID), feature.Scope, check, context, nil,
		)
		cell.binding.masked = feature.Name
		cell.binding.place = featurePlace(feature)
	}
	if err := e.takeDeliveries(parent, at, perf); err != nil {
		return err
	}
	// The arguments, bindings and defaults are one evaluation: a calc usage two of them
	// read answers once, and another performance evaluates it anew.
	if err := e.bindArguments(perf, activation); err != nil {
		return err
	}
	if err := e.bindInputPins(perf, activation); err != nil {
		return err
	}
	if err := e.seedDeclaredValues(perf, flow.Exprs, flow.FeaturesOf(at.ID), activation); err != nil {
		return err
	}
	for _, feature := range flow.FeaturesOf(at.ID) {
		perf.declareUnvalued(feature.Name, feature.Direction, feature.IsResult, perf.optional[perf.key(feature.Name)], feature.Bound())
	}
	return e.checkMergedTypedInputs(perf)
}

func (e *performances) checkMergedTypedInputs(perf *actionFrame) error {
	usage, ok := perf.decl().(*ast.Usage)
	if !ok || perf.step != nil {
		return nil
	}
	inv, merged := mergedTypedSubflowInvocation(perf.flow, usage)
	if !merged {
		return nil
	}
	callee, err := resolveActionSymbol(e.ctx, nodeScope(perf.flow, usage), inv)
	if err != nil {
		return err
	}
	perf.callee = callee
	params := e.ctx.actionParametersOf(perf.callee)
	inputs := make(map[string]Value)
	for _, param := range params {
		if param.Direction != ast.DirIn && param.Direction != ast.DirInOut {
			continue
		}
		if value, held := perf.data[perf.key(param.Name)]; held {
			inputs[param.Name] = value
		}
	}
	return checkInputsBound(inv, params, inputs)
}

// bindArguments writes the arguments a node passes its callee (`F(a = 3)`) to its pins,
// evaluated in the caller's context: they stand over deliveries, bindings and defaults.
func (e *performances) bindArguments(perf *actionFrame, activation int64) error {
	usage, ok := perf.decl().(*ast.Usage)
	if !ok {
		return nil
	}
	inv, performs := nestedInvocationInGraph(perf.flow, usage)
	if !performs {
		inv, performs = mergedTypedSubflowInvocation(perf.flow, usage)
	}
	if !performs || inv.expr == nil || lower.IsCaseNode(usage) {
		return nil
	}
	inv.step, _ = stepSymbol(perf.flow, perf.decl())
	inv.within = redefiningTypes(e.behavior, e.self)
	scope := nodeScope(perf.flow, perf.decl())
	ec := e.evalContextAround(perf, scope)
	ec.activation = activation
	arguments, callee, err := invocationArguments(e.ctx, scope, inv, ec)
	if err != nil {
		return err
	}
	perf.callee = callee
	// Settled, the node holds the pins of the action performed alone, its result among them.
	pins, err := e.pinsOf(perf.flow, perf.decl(), inv, callee, []*symbols.Symbol{callee})
	if err != nil {
		return err
	}
	perf.features, perf.aliases, perf.optional, perf.result = pins.directions, pins.aliases, pins.optional, pins.result
	perf.shadowed = pins.shadowed
	for name, value := range arguments {
		if err := e.setFrameFeature(perf, name, value); err != nil {
			return err
		}
	}
	return nil
}

// seedDeclaredValues evaluates the values a node's own declarations give its
// features (`in a = 3;`), where no delivery, argument or binding at the pin holds one yet.
func (e *performances) seedDeclaredValues(perf *actionFrame, exprs *lower.ExprTable, features []lower.Feature, activation int64) error {
	for _, feature := range features {
		if !feature.Bound() {
			continue
		}
		if _, held := perf.data[perf.key(feature.Name)]; held {
			continue
		}
		var value Value
		var err error
		if feature.Binding {
			cells := e.bodyCells(perf)
			check := func(value *Value) error {
				return e.ctx.checkBodyDeclarationAs(feature.Scope, perf.describe, feature.Name, value)
			}
			name := perf.key(feature.Name)
			cell := cells.existingCell(name)
			if cell == nil || cell.binding == nil {
				context := func(scope *symbols.Scope) *EvalContext {
					return e.evalBindingContext(perf, scope, feature.Name, activation)
				}
				cell = e.ctx.registerBodyBindingInContext(
					cells, name, treeOf(exprs, feature.ValueID), feature.Scope, check, context, nil,
				)
				cell.binding.masked = feature.Name
				cell.binding.place = featurePlace(feature)
			}
			value, err = e.ctx.deriveBodyCell(cells, name, cell)
		} else {
			ec := e.evalBindingContext(perf, feature.Scope, feature.Name, activation)
			ec.valuing = feature.Symbol
			value, err = ec.reading(exprs).evalPayload(feature.ValueID)
			if err == nil {
				err = e.ctx.checkBodyDeclarationAs(feature.Scope, perf.describe, feature.Name, &value)
			}
			if err == nil {
				e.ctx.writeBodyValue(perf.cells, perf.data, perf.key(feature.Name), value)
			}
		}
		if err != nil {
			return fmt.Errorf("eval %s of %s: %w", feature.Name, perf.at.describe(), err)
		}
		if err := e.streamFrom(perf, perf.key(feature.Name), value); err != nil {
			return err
		}
	}
	return nil
}

// endPerformance completes a performance: the outputs of the action it performed
// return to same-named enclosing features, and the bindings at its output pins
// carry what it produced to their other ends.
func (e *performances) endPerformance(perf *actionFrame) error {
	if err := e.ctx.freezeBodyCells(perf.cells); err != nil {
		return err
	}
	perf.ended = true
	if err := checkStreamsReceived(perf); err != nil {
		return err
	}
	if err := e.nodeViolation(perf); err != nil {
		return err
	}
	for _, name := range perf.outputs {
		value, ok := perf.data[perf.key(name)]
		if !ok {
			continue
		}
		if _, err := e.returnEnclosing(perf, name, value, e.owner.returnAround); err != nil {
			return err
		}
	}
	if err := e.bindOutputPins(perf); err != nil {
		return err
	}
	if perf.decl() != nil {
		e.markPerformance(perf.flow, nodeID(perf.flow, perf.decl()), true)
	}
	e.endNodeOccurrence(perf)
	return nil
}

// checkStreamsReceived reports a value a streaming flow of frame's nodes carried after
// its target's last performance ended, which no later performance of the target took.
func checkStreamsReceived(frame *actionFrame) error {
	nodes := sortedRefs(frame.unreceived)
	if len(nodes) == 0 {
		return nil
	}
	stream := frame.unreceived[nodes[0]][0]
	return fmt.Errorf("%w: %s: %s completed before %s wrote %s",
		errStreamUnreceived, flowDescription(stream.flow), nodes[0].Origin(),
		NodeRef{Graph: nodes[0].Graph, ID: stream.source}.describe(), orAnyPin(stream.flow.SourcePin))
}

// nodePins are the pins a performance of node holds (its own and its action's),
// and the pin read when the node is read as a value: `return`, else `out result`.
type nodePins struct {
	directions map[string]ast.FeatureDirection
	aliases    map[string]string
	declared   map[*symbols.Symbol]string
	shadowed   bool
	// optional holds the pins whose multiplicity admits no value at all.
	optional map[string]bool
	result   string
}

// declares reports whether the pins hold name, under its own name or as a redefinition.
func (p nodePins) declares(name string) bool {
	_, ok := p.directions[program.Canonical(p.aliases, name)]
	return ok
}

// admitsNoValueAt reports whether the performance's pin admits no value at all: a
// flow out of it then carries nothing when the performance wrote it none.
func (perf *actionFrame) admitsNoValueAt(pin string) bool {
	return perf != nil && perf.optional[program.Canonical(perf.aliases, pin)]
}

// nodePinsAt returns the pins a performance of the node at holds.
func (e *performances) nodePinsAt(at NodeRef) (nodePins, error) {
	return e.nodePins(at.Graph, at.Node())
}

// nodePins returns the pins a performance of node holds. A call its arguments' values
// settle holds the pins of every action still tied, its result pin only once settled.
func (e *performances) nodePins(graph *lower.ActionGraph, node ast.Node) (nodePins, error) {
	usage, ok := node.(*ast.Usage)
	if !ok {
		return nodePins{directions: make(map[string]ast.FeatureDirection)}, nil
	}
	inv, performs := nestedInvocationInGraph(graph, usage)
	if !performs {
		inv, performs = mergedTypedSubflowInvocation(graph, usage)
	}
	if !performs || lower.IsCaseNode(usage) {
		return e.pinsOf(graph, node, inv, nil, nil)
	}
	inv.step, _ = stepSymbol(graph, node)
	inv.within = redefiningTypes(e.behavior, e.self)
	sym, tied, err := actionCandidates(e.ctx, nodeScope(graph, node), inv)
	if err != nil {
		return nodePins{}, err
	}
	if sym != nil {
		tied = []*symbols.Symbol{sym}
	}
	return e.pinsOf(graph, node, inv, sym, tied)
}

// pinsOf returns the pins node holds with those of the callees, read as a value by a
// `return` of its own or of the settled callee, else by an `out result` among them.
func (e *performances) pinsOf(
	graph *lower.ActionGraph,
	node ast.Node,
	inv actionInvocation,
	settled *symbols.Symbol,
	callees []*symbols.Symbol,
) (nodePins, error) {
	pins := nodePins{directions: make(map[string]ast.FeatureDirection), optional: make(map[string]bool)}
	for _, feature := range graph.FeaturesOf(nodeID(graph, node)) {
		pins.directions[feature.Name] = feature.Direction
		pins.shadowed = pins.shadowed || feature.Shadowed
		sym := memberSymbol(feature.Scope, feature.Node)
		if sym != nil && e.ctx.admitsNoValue(sym) {
			pins.optional[feature.Name] = true
		}
		e.ctx.aliasRedefinitions(&pins.aliases, sym, feature.Name)
		e.ctx.holdFeature(&pins.declared, sym, feature.Name)
		if feature.IsResult {
			pins.result = feature.Name
		}
	}
	if len(callees) > 0 {
		inv.step, _ = stepSymbol(graph, node)
	}
	for _, callee := range callees {
		held, _, _, err := e.ctx.performanceBody(inv.performed(callee), callee)
		if err != nil {
			return nodePins{}, err
		}
		var adopted map[*symbols.Symbol]string
		e.addFeatureDirections(pins.directions, &pins.aliases, &adopted, pins.optional, held)
		e.ctx.holdResolved(&pins.declared, adopted, nodeScope(graph, node))
		if callee != settled {
			continue
		}
		for _, param := range e.ctx.actionParametersOf(callee) {
			if param.IsResult && pins.result == "" {
				pins.result = param.Name
			}
		}
	}
	if pins.result == "" {
		if dir, ok := pins.directions["result"]; ok && (dir == ast.DirOut || dir == ast.DirInOut) {
			pins.result = "result"
		}
	}
	return pins, nil
}

// nodeScope is the namespace a node's declaration resolves in: its own where the
// flow retains it (an inherited node keeps its declaring action's), else the flow's.
func nodeScope(graph *lower.ActionGraph, node ast.Node) *symbols.Scope {
	if scope := graph.ScopeOf(nodeID(graph, node)); scope != nil {
		return scope
	}
	return graph.Scope
}

// describe names the performance for a diagnostic.
func (f *actionFrame) describe() string {
	switch {
	case f.label != "":
		return f.label
	case f.decl() == nil:
		return "action"
	}
	return "action node " + f.name()
}

// path is the dotted path naming the performance from the action's own, "" for it.
func (f *actionFrame) path() string {
	if f.decl() == nil || f.parent == nil {
		return ""
	}
	name := f.name()
	prefix := f.parent.path()
	switch {
	case name == "":
		return prefix
	case prefix == "":
		return name
	default:
		return prefix + "." + name
	}
}

// declares reports whether the performance holds a feature of this name.
func (f *actionFrame) declares(name string) bool {
	_, ok := f.features[f.key(name)]
	return ok
}

// holds reports whether the performance holds name: a feature it declares, or a
// value its body stored.
func (f *actionFrame) holds(name string) bool {
	if f.declares(name) {
		return true
	}
	_, ok := f.data[f.key(name)]
	return ok
}

// lexicalFrames returns the frames a body of f reads, outermost first: each enclosing
// performance followed by the block-locals around its node, and last f's own.
func (f *actionFrame) lexicalFrames() []frame {
	var frames []frame
	if f.parent != nil {
		frames = f.parent.lexicalFrames()
	} else {
		frames = slices.Clone(f.outer)
	}
	for i, local := range f.locals {
		fr := mapFrame(local)
		if i < len(f.localCells) {
			fr.cells = f.localCells[i]
		}
		if i < len(f.localHeld) {
			fr.held = f.localHeld[i]
		}
		frames = append(frames, fr)
	}
	return append(frames, performanceFrame(f))
}

// nodesNamed returns the nodes named name among the performance's subactions: its
// flow's nodes, those its bodies' blocks declare, and those of the action it performed.
func (f *actionFrame) nodesNamed(name string) []NodeRef {
	var named []NodeRef
	switch {
	case f.graph != nil:
		named = flowNodesNamed(f.graph, name)
	case f.flow != nil:
		named = usageRefsNamed(blockNodeRefs(f.flow.BodyOf(f.at.ID)), name)
	default:
		named = usageRefsNamed(f.nodes, name)
	}
	if f.performs != nil {
		named = append(named, flowNodesNamed(f.performs, name)...)
	}
	return named
}

// flowNodesNamed returns the nodes of graph named name: its own, then those the
// blocks of its statement nodes declare.
func flowNodesNamed(graph *lower.ActionGraph, name string) []NodeRef {
	return usageRefsNamed(flowNodeRefs(graph), name)
}

// usagesNamed returns the usages among nodes named name.
func usagesNamed(nodes []ast.Node, name string) []ast.Node {
	var named []ast.Node
	for _, node := range nodes {
		if _, isUsage := node.(*ast.Usage); isUsage && slices.Contains(actionNodeNames(node), name) {
			named = append(named, node)
		}
	}
	return named
}

// subaction returns the latest performance of f's node named name; declared reports
// whether f has such a node, one not yet performed is errNodeNotPerformed. Among
// same-named nodes (one per branch of a conditional), decl names the reader's own,
// else the one performed latest answers.
func (f *actionFrame) subaction(name string, decl ast.Node) (perf *actionFrame, declared bool, err error) {
	named := f.nodesNamed(name)
	if len(named) == 0 {
		return nil, false, nil
	}
	node := named[0]
	if i := slices.IndexFunc(named, func(ref NodeRef) bool { return ref.Node() == decl }); i >= 0 {
		node = named[i]
	} else {
		for _, candidate := range named {
			performed, ok := f.subactions[candidate]
			if ok && (f.subactions[node] == nil || f.subactions[node].began < performed.began) {
				node = candidate
			}
		}
	}
	perf, performed := f.subactions[node]
	if !performed {
		return nil, true, fmt.Errorf("%w: action node %s has not been performed yet",
			errNodeNotPerformed, node.Name())
	}
	return perf, true, nil
}

// repetitionSiblings returns every performance of the repeated node this frame is
// one performance of, in repetition-index order; nil for a step performed once.
func (f *actionFrame) repetitionSiblings() []*actionFrame {
	if f == nil || f.parent == nil {
		return nil
	}
	return f.parent.repeatedPerfs[f.ref()]
}

// repeatedStep reports whether the performance is one of a step declared to run
// other than once: the shape a binding at its pins distributes over.
func (f *actionFrame) repeatedStep() bool {
	if f == nil || f.decl() == nil || f.flow == nil {
		return false
	}
	var model *semantics.Model
	if f.perfs != nil && f.perfs.ctx != nil {
		model = f.perfs.ctx.Semantics()
	}
	if !f.flow.HasStepMultiplicity(f.decl(), model) {
		return false
	}
	count, err := f.flow.StepCount(f.decl(), model)
	return err == nil && count != 1
}

// valueMultiValued reports whether a binding end's value holds more than one element.
func valueMultiValued(value Value) bool {
	switch value.Kind {
	case ValSequence:
		if seq := value.Sequence(); seq != nil {
			return seq.Size() > 1
		}
	case ValSet:
		if set := value.Set(); set != nil {
			return set.Size() > 1
		}
	}
	return false
}

// repeatedBindError is the refusal a binding at a repeated step's pin gives when
// its other end holds more values than one performance takes.
func (f *actionFrame) repeatedBindError(end boundEnd) error {
	var model *semantics.Model
	if f.perfs != nil && f.perfs.ctx != nil {
		model = f.perfs.ctx.Semantics()
	}
	var graph *lower.ActionGraph
	if f.flow != nil {
		graph = f.flow
	} else {
		graph = &lower.ActionGraph{}
	}
	return fmt.Errorf("%w: %w", errActionStepMultiplicity, graph.StepError(f.decl(), model,
		lower.StepMultiplicityUnsupportedCode,
		"a binding distributes a multi-valued end over the performances in an assignment the model leaves open", end.Decl))
}

// repeatedPin reads a pin across every performance of a repeated step: the
// sequence of what each performance's pin holds. A read before every performance
// ended is the error a read of a step not yet performed gives.
func (f *actionFrame) repeatedPin(name string) (Value, error) {
	siblings := f.repetitionSiblings()
	if state := f.parent.repeats[f.repetitionGroup]; state != nil && state.at == f.at && state.remaining > 0 {
		return Value{}, fmt.Errorf("%w: action node %s has not been performed yet",
			errNodeNotPerformed, f.name())
	}
	for _, perf := range siblings {
		if !perf.ended {
			return Value{}, fmt.Errorf("%w: action node %s has not been performed yet",
				errNodeNotPerformed, f.name())
		}
	}
	values := make([]Value, 0, len(siblings))
	for _, perf := range siblings {
		value, err := perf.pin(name)
		if err != nil {
			return Value{}, err
		}
		values = append(values, elementsOf(value)...)
	}
	return sequenceOf(values), nil
}

// pin reads the value the performance's pin holds; a pin admitting no value that
// holds none reads as the empty sequence, as its declaration does.
func (f *actionFrame) pin(name string) (Value, error) {
	value, ok := f.data[f.key(name)]
	if f.perfs != nil && f.perfs.ctx != nil {
		var err error
		value, ok, err = f.perfs.ctx.readBodyValue(f.cells, f.data, f.key(name))
		if err != nil {
			return Value{}, err
		}
	}
	if ok {
		return value, nil
	}
	if f.declares(name) {
		if f.admitsNoValueAt(name) {
			return sequenceOf(nil), nil
		}
		return Value{}, &NoValueError{Feature: f.path() + "." + name}
	}
	return Value{}, fmt.Errorf("%w: %s declares no %s", errNodePin, f.describe(), name)
}

// resultValue is what the performance stands for when read as a value: the
// result parameter of the action it performs.
func (f *actionFrame) resultValue() (Value, error) {
	if f.result == "" {
		return Value{}, fmt.Errorf("%w: %s declares no result to read it as a value by",
			errNodePin, f.describe())
	}
	return f.pin(f.result)
}

// deliver stores a value at a pin of node, a node of flow in f, ahead of its next
// performance, which is how a flow or binding reaches a node not yet running. A path
// leads on to a node under it: the value goes into node's running performance, else
// waits for its next one to forward it.
func (e *performances) deliver(f *actionFrame, flow *lower.ActionGraph, node ast.Node, path []ast.Node, pin string, value Value) error {
	if len(path) > 0 {
		if err := e.checkNestedDelivery(flow, node, path, pin, &value); err != nil {
			return err
		}
		at := refOf(flow, node)
		if sub, performed := f.subactions[at]; performed && !sub.ended {
			return e.deliver(sub, lower.NestedFlow(flow, node, path[0]), path[0], path[1:], pin, value)
		}
		if f.nested == nil {
			f.nested = make(map[NodeRef][]nestedDelivery)
		}
		f.nested[at] = append(f.nested[at], nestedDelivery{path: path, pin: pin, value: value})
		return nil
	}
	pins, err := e.nodePins(flow, node)
	if err != nil {
		return err
	}
	if !pins.declares(pin) {
		return fmt.Errorf("%w: %s declares no %s", errNodePin, describeNode(flow, node), pin)
	}
	if err := e.ctx.checkNamedWriteAs(flow.ScopeOf(nodeID(flow, node)), func() string { return describeNode(flow, node) }, pin, &value); err != nil {
		return err
	}
	f.queue(refOf(flow, node), program.Canonical(pins.aliases, pin), value)
	return nil
}

// queue appends a value to the pending queue of node's pin, returning its position.
func (f *actionFrame) queue(node NodeRef, pin string, value Value) int {
	if f.pending == nil {
		f.pending = make(map[NodeRef]map[string][]Value)
	}
	if f.pending[node] == nil {
		f.pending[node] = make(map[string][]Value)
	}
	f.pending[node][pin] = append(f.pending[node][pin], value)
	return len(f.pending[node][pin]) - 1
}

// stage queues a value flow streamed from source's from pin ahead of node's next
// performance, or replaces the one an earlier write to from left waiting there through
// the same flow; two flows out of one pin each keep a place. Reports whether it appended.
func (f *actionFrame) stage(node NodeRef, pin string, source *actionFrame, from string, flow lower.FlowKey, value Value) bool {
	queue := f.pending[node][pin]
	for _, s := range f.staged[node][pin] {
		if source != nil && s.source == source && s.pin == from && s.flow == flow && s.at < len(queue) {
			queue[s.at] = value
			return false
		}
	}
	at := f.queue(node, pin, value)
	if f.staged == nil {
		f.staged = make(map[NodeRef]map[string][]stagedStream)
	}
	if f.staged[node] == nil {
		f.staged[node] = make(map[string][]stagedStream)
	}
	f.staged[node][pin] = append(f.staged[node][pin], stagedStream{source: source, pin: from, flow: flow, at: at})
	return true
}

// checkNestedDelivery checks that path leads from node through the flows under it to a
// node declaring pin, so a delivery waiting for a performance is known to have somewhere to go.
func (e *performances) checkNestedDelivery(flow *lower.ActionGraph, node ast.Node, path []ast.Node, pin string, value *Value) error {
	for _, next := range path {
		nested := lower.NestedFlow(flow, node, next)
		if nested == nil {
			return fmt.Errorf("%w: %s holds no nested action %s", errNodePin, describeNode(flow, node), ActionNodeName(next))
		}
		flow, node = nested, next
	}
	pins, err := e.nodePins(flow, node)
	if err != nil {
		return err
	}
	if !pins.declares(pin) {
		return fmt.Errorf("%w: %s declares no %s", errNodePin, describeNode(flow, node), pin)
	}
	return e.ctx.checkNamedWriteAs(flow.ScopeOf(nodeID(flow, node)), func() string { return describeNode(flow, node) }, pin, value)
}

// takeDeliveries moves the oldest delivery at each pin of node into perf, so that
// performances of one node begun in turn each start with their own inputs, streams
// each on along the pin's flows, and forwards what waits for the nodes under it.
func (e *performances) takeDeliveries(f *actionFrame, node NodeRef, perf *actionFrame) error {
	queues := f.pending[node]
	taken := make(map[string]Value, len(queues))
	for pin, values := range queues {
		f.receiveStream(node, pin)
		f.shiftStaged(node, pin)
		e.ctx.writeBodyValue(perf.cells, perf.data, pin, values[0])
		taken[pin] = values[0]
		if len(values) == 1 {
			delete(queues, pin)
		} else {
			queues[pin] = values[1:]
		}
	}
	if len(queues) == 0 {
		delete(f.pending, node)
	}
	for _, pin := range slices.Sorted(maps.Keys(taken)) {
		if err := e.streamFrom(perf, pin, taken[pin]); err != nil {
			return err
		}
	}
	nested := f.nested[node]
	delete(f.nested, node)
	for _, d := range nested {
		if err := e.deliver(perf, lower.NestedFlow(perf.flow, perf.decl(), d.path[0]), d.path[0], d.path[1:], d.pin, d.value); err != nil {
			return err
		}
	}
	return nil
}

// shiftStaged moves what is staged at node's pin one place toward the front of the
// pin's queue, as a performance takes the oldest delivery, dropping what it took.
func (f *actionFrame) shiftStaged(node NodeRef, pin string) {
	var kept []stagedStream
	for _, s := range f.staged[node][pin] {
		if s.at--; s.at >= 0 {
			kept = append(kept, s)
		}
	}
	if kept == nil {
		delete(f.staged[node], pin)
		return
	}
	f.staged[node][pin] = kept
}

// receiveStream notes that a performance of node took the oldest value at pin: the
// streamed values behind it move up, and the one taken is received.
func (f *actionFrame) receiveStream(node NodeRef, pin string) {
	var kept []unreceivedStream
	for _, s := range f.unreceived[node] {
		if s.pin == pin {
			s.at--
		}
		if s.at >= 0 {
			kept = append(kept, s)
		}
	}
	if kept == nil {
		delete(f.unreceived, node)
		return
	}
	f.unreceived[node] = kept
}

// setFrameFeature writes a feature the performance holds, through the action's
// performance occurrence for the action's own features.
func (e *performances) setFrameFeature(f *actionFrame, name string, value Value) error {
	if f == e.root {
		if err := e.owner.setFeature(name, value); err != nil {
			return err
		}
		e.noteFrameWrite(f, name, value)
		return nil
	}
	scope, declared := heldDeclaration(f, f.scope, name)
	if err := e.ctx.checkNamedWriteAs(scope, f.describe, declared, &value); err != nil {
		return err
	}
	if err := e.writeFrameValue(f, f.key(name), value); err != nil {
		return err
	}
	e.noteFrameWrite(f, name, value)
	return e.streamFrom(f, f.key(name), value)
}

// streamFrom carries a value written to pin of f on along the streaming flows out of
// f's node, to the performances of their targets under way.
func (e *performances) streamFrom(f *actionFrame, pin string, value Value) error {
	if f.parent == nil || f.flow == nil {
		return nil
	}
	key := streamKey{frame: f, pin: pin}
	if e.ctx.streaming[key] {
		return fmt.Errorf("%w: a value written to %s of %s is carried back to it", ErrStreamCycle, pin, f.describe())
	}
	if e.ctx.streaming == nil {
		e.ctx.streaming = make(map[streamKey]bool)
	}
	e.ctx.streaming[key] = true
	defer delete(e.ctx.streaming, key)
	for _, flow := range f.flow.FlowsOf(f.at.ID) {
		if flow.Kind != lower.FlowStreaming || f.key(flow.SourcePin) != pin {
			continue
		}
		if f.streamed == nil {
			f.streamed = make(map[string]bool)
		}
		f.streamed[flow.SourcePin] = true
		if err := e.streamFlow(f.parent, f.flow, f.at.ID, f, flow, value); err != nil {
			return err
		}
	}
	return nil
}

// streamKey is a pin of a performance whose write is being carried on along its
// streaming flows; a second write to it before the first is through is a cycle.
type streamKey struct {
	frame *actionFrame
	pin   string
}

// streamFlow delivers one value a streaming flow carries from the source performance:
// to the pin of every ongoing performance of its target in frame's flow, else ahead of
// the target's next performance, where a later write to the same source pin replaces it.
func (e *performances) streamFlow(
	frame *actionFrame, graph *lower.ActionGraph, source program.NodeID, perf *actionFrame, flow lower.ObjectFlow, value Value,
) error {
	if graph.FormOf(flow.TargetID) != lower.FormUsage {
		return e.deliverFlow(frame, graph, flow, value)
	}
	target := NodeRef{Graph: graph, ID: flow.TargetID}
	if err := e.checkFlowTarget(frame, graph, flow); err != nil {
		return err
	}
	ongoing := e.flow.ongoing(frame, target)
	if len(ongoing) == 0 {
		pins, err := e.nodePinsAt(target)
		if err != nil {
			return fmt.Errorf("%s: %w", flowDescription(flow), err)
		}
		if !pins.declares(flow.TargetPin) {
			return fmt.Errorf("%s: %w: %s declares no %s", flowDescription(flow), errNodePin, target.describe(), flow.TargetPin)
		}
		if err := e.ctx.checkNamedWriteAs(graph.ScopeOf(flow.TargetID), target.describe, flow.TargetPin, &value); err != nil {
			return fmt.Errorf("%s: %w", flowDescription(flow), err)
		}
		pin := program.Canonical(pins.aliases, flow.TargetPin)
		from := flow.SourcePin
		if perf != nil {
			from = perf.key(from)
		}
		appended := frame.stage(target, pin, perf, from, flow.Key(), value)
		if latest := frame.subactions[target]; appended && latest != nil && latest.ended {
			if frame.unreceived == nil {
				frame.unreceived = make(map[NodeRef][]unreceivedStream)
			}
			frame.unreceived[target] = append(frame.unreceived[target], unreceivedStream{
				flow: flow, source: source, pin: pin, at: len(frame.pending[target][pin]) - 1,
			})
		}
		return nil
	}
	for _, target := range ongoing {
		if !target.declares(flow.TargetPin) {
			return fmt.Errorf("%s: %w: %s declares no %s", flowDescription(flow), errNodePin, target.describe(), flow.TargetPin)
		}
		if err := e.setFrameFeature(target, flow.TargetPin, value); err != nil {
			return fmt.Errorf("%s: %w", flowDescription(flow), err)
		}
	}
	return nil
}

// assignEnclosing writes name to the innermost block-local or performance feature
// around perf that holds it, else to what is around the root, reporting whether one did.
func (e *performances) assignEnclosing(perf *actionFrame, name string, value Value) (bool, error) {
	return e.assignEnclosingBy(perf, name, value, e.owner.assignAround)
}

// returnEnclosing is assignEnclosingBy for an output perf returns, refused where
// the enclosing feature is read-only: its occurrence is already under way.
func (e *performances) returnEnclosing(
	perf *actionFrame, name string, value Value, around func(string, Value) (bool, error),
) (bool, error) {
	if local, holder, ok := enclosingHolder(perf, name); ok && local == nil {
		what := func() string { return fmt.Sprintf("%s: output %s returned", perf.describe(), name) }
		if err := e.ctx.checkMutable(holder.scope, what, name); err != nil {
			return true, err
		}
	}
	return e.assignEnclosingBy(perf, name, value, around)
}

// assignEnclosingBy is assignEnclosing writing past the root through around.
func (e *performances) assignEnclosingBy(
	perf *actionFrame, name string, value Value, around func(string, Value) (bool, error),
) (bool, error) {
	local, holder, ok := enclosingHolder(perf, name)
	switch {
	case !ok:
		return around(name, value)
	case local != nil:
		local[name] = value
		return true, nil
	default:
		return true, e.setFrameFeature(holder, name, value)
	}
}

// enclosingHolder finds the innermost block-local or performance around perf that
// holds name: the block's locals, else the performance.
func enclosingHolder(perf *actionFrame, name string) (local map[string]Value, holder *actionFrame, ok bool) {
	for f := perf; f != nil; f = f.parent {
		for i := len(f.locals) - 1; i >= 0; i-- {
			if _, ok := f.locals[i][name]; ok {
				return f.locals[i], nil, true
			}
		}
		if f.parent != nil && f.parent.holds(name) {
			return nil, f.parent, true
		}
	}
	return nil, nil, false
}

// lookupEnclosing reads name from the innermost binding around perf that holds
// a value for it, the frames around the root included.
func (e *performances) lookupEnclosing(perf *actionFrame, name string) (Value, bool, error) {
	for f := perf; f != nil; f = f.parent {
		for i := len(f.locals) - 1; i >= 0; i-- {
			var cells *bodyCells
			if i < len(f.localCells) {
				cells = f.localCells[i]
			}
			if value, ok, err := e.ctx.readBodyValue(cells, f.locals[i], name); err != nil {
				return Value{}, false, err
			} else if ok {
				return value, true, nil
			}
		}
		if f.parent != nil {
			if value, ok, err := e.ctx.readBodyValue(f.parent.cells, f.parent.data, f.parent.key(name)); err != nil {
				return Value{}, false, err
			} else if ok {
				return value, true, nil
			}
			continue
		}
		for i := len(f.outer) - 1; i >= 0; i-- {
			if value, ok, err := f.outer[i].read(e.ctx, name); err != nil {
				return Value{}, false, err
			} else if ok {
				return value, true, nil
			}
		}
	}
	return Value{}, false, nil
}

// evalContextFor returns a context evaluating in scope with the performance and
// every frame around it in reach, innermost last.
func (e *performances) evalContextFor(perf *actionFrame, scope *symbols.Scope) *EvalContext {
	ec := NewEvalContextIn(e.ctx, scope, e.self)
	ec.occurrence = e.occurrence
	ec.thisOccurrence = e.thisOccurrence
	for _, f := range perf.lexicalFrames() {
		ec.pushFrame(f)
	}
	return ec
}

// evalBindingContext resolves a binding in its performance while masking its own name.
func (e *performances) evalBindingContext(
	perf *actionFrame, scope *symbols.Scope, name string, activation int64,
) *EvalContext {
	ec := e.evalContextFor(perf, scope)
	ec.activation = activation
	if perf == nil {
		return ec
	}
	for i := len(ec.frames) - 1; i >= 0; i-- {
		if ec.frames[i].perf != perf {
			continue
		}
		f := ec.frames[i]
		f.masked = map[string]bool{perf.key(name): true}
		ec.frames[i] = f
		break
	}
	return ec
}

// evalContextAround returns a context evaluating in scope what is written at perf's
// node: the enclosing performances and the block-locals around the node, not perf's own.
// What is written there is a statement of the body, reaching the performer's features
// only by names resolving to them.
func (e *performances) evalContextAround(perf *actionFrame, scope *symbols.Scope) *EvalContext {
	ec := NewEvalContextIn(e.ctx, scope, e.self)
	ec.occurrence = e.occurrence
	ec.thisOccurrence = e.thisOccurrence
	ec.inBehaviorBody = true
	if perf.parent != nil {
		for _, f := range perf.parent.lexicalFrames() {
			ec.pushFrame(f)
		}
	}
	for i, local := range perf.locals {
		fr := mapFrame(local)
		if i < len(perf.localCells) {
			fr.cells = perf.localCells[i]
		}
		if i < len(perf.localHeld) {
			fr.held = perf.localHeld[i]
		}
		ec.pushFrame(fr)
	}
	return ec
}

// bindingEndContext evaluates the other end of a binding at a pin as written around
// the node, with that pin known to be the one being valued.
func (e *performances) bindingEndContext(end boundEnd) *EvalContext {
	if end.on != nil {
		// A performer's binding is a statement of the object that wrote it, read there.
		ec := NewEvalContextIn(e.ctx, end.Scope, end.on)
		ec.valuing, ec.exprs = pinSymbol(end), end.exprs
		return ec
	}
	ec := e.evalContextAround(end.at, end.Scope)
	ec.valuing, ec.exprs = pinSymbol(end), end.exprs
	return ec
}

// pinSymbol is the declaration of the pin an end is at: the pin valued by its own
// value, or the member of the node's body the end names; nil when none is found.
func pinSymbol(end boundEnd) *symbols.Symbol {
	holder := end.Scope
	if holder == nil {
		return nil
	}
	if end.FromValue {
		if sym := holder.MemberDeclaring(end.Decl); sym != nil {
			return sym
		}
	}
	if node := end.flow.Provenance.Node(end.NodeID); holder.Node() != node {
		holder = holder.ChildFor(node)
	}
	for _, step := range end.PathNodes {
		if holder == nil {
			return nil
		}
		holder = holder.ChildFor(NodeRef(step).Node())
	}
	if holder == nil {
		return nil
	}
	if end.FromValue {
		return holder.MemberDeclaring(end.Decl)
	}
	sym, _ := holder.LookupLocal(end.Pin)
	return sym
}

// lexicalValues merges the values a performance and the frames around it hold,
// the innermost winning, for a caller reading them as one map.
func lexicalValues(perf *actionFrame) map[string]Value {
	merged := make(map[string]Value)
	for _, f := range perf.lexicalFrames() {
		for name, value := range f.vars {
			merged[name] = value
		}
	}
	return merged
}

// collect reports the values the performance and its non-repeated subactions hold,
// under their paths (`p.v`), the latest performance of each name standing for it.
func (f *actionFrame) collect(prefix string, into map[string]Value) error {
	var deriveErr error
	if f.perfs != nil && f.perfs.ctx != nil {
		deriveErr = f.perfs.ctx.deriveBodyCells(f.cells)
	}
	for name, value := range f.data {
		var cell *bodyCell
		if f.cells != nil {
			cell = f.cells.cells[name]
		}
		if cell != nil && cell.binding != nil &&
			!cell.fv.Written && !cell.binding.frozen && !cell.fv.Materialized {
			continue
		}
		into[prefix+name] = value
	}
	latest := f.latestSubactions()
	for _, name := range slices.Sorted(maps.Keys(latest)) {
		sub := latest[name]
		if sub.repetition > 0 {
			continue
		}
		if err := sub.collect(prefix+name+".", into); deriveErr == nil {
			deriveErr = err
		}
	}
	return deriveErr
}

// latestSubactions is the latest performance of each named node under f, by name.
func (f *actionFrame) latestSubactions() map[string]*actionFrame {
	latest := make(map[string]*actionFrame)
	for node, sub := range f.subactions {
		name := node.Name()
		if name == "" {
			continue
		}
		if earlier, named := latest[name]; !named || earlier.began < sub.began {
			latest[name] = sub
		}
	}
	return latest
}

// ownFeatures is every feature the performance itself holds, valued or not,
// under the name collect gives its value.
func (f *actionFrame) ownFeatures() map[string]bool {
	own := make(map[string]bool, len(f.features)+len(f.data))
	for name := range f.features {
		own[f.key(name)] = true
	}
	for name := range f.data {
		own[name] = true
	}
	return own
}

// owns reports whether name, under any name it is held by, is a feature the performance itself holds.
func (f *actionFrame) owns(name string) bool {
	return f.ownFeatures()[f.key(name)]
}

// heldFeatures marks, under prefix, every feature the performance and the
// latest performances under it hold, as collect names their values.
func (f *actionFrame) heldFeatures(prefix string, into map[string]bool) {
	for name := range f.ownFeatures() {
		into[prefix+name] = true
	}
	for name, sub := range f.latestSubactions() {
		if sub.repetition > 0 {
			continue
		}
		sub.heldFeatures(prefix+name+".", into)
	}
}

// bindInputPins seeds the pins a performance reads from the bindings at them, where nothing
// delivered ahead of it holds a value; bindings must agree, and an unvalued undirected end waits.
func (e *performances) bindInputPins(perf *actionFrame, activation int64) error {
	bound := make(map[string]boundEnd)
	for _, end := range e.bindingsAt(perf) {
		dir, err := e.boundPin(perf, end)
		if err != nil {
			return err
		}
		if dir == ast.DirOut {
			if err := e.seedOutputPin(perf, end); err != nil {
				return err
			}
			continue
		}
		earlier, alreadyBound := bound[end.Pin]
		if _, held := perf.data[perf.key(end.Pin)]; held && !alreadyBound {
			continue
		}
		if holder, node, _ := otherEnd(perf, end); node != nil && holder == perf {
			continue // a node of perf's own flow reads this pin once it runs
		}
		value, err := e.bindingOtherValue(perf, end, activation)
		if err != nil {
			if dir == ast.DirNone && e.unheldEnd(end, err) {
				continue
			}
			return err
		}
		if perf.repeatedStep() && !end.FromValue && valueMultiValued(value) {
			return perf.repeatedBindError(end)
		}
		if alreadyBound {
			if held := perf.data[perf.key(end.Pin)]; !e.ctx.equalValues(held, value) {
				return &bindingConflictError{
					Target:     end.pinText(),
					Left:       bindingEndText(earlier.other()),
					Right:      bindingEndText(end.other()),
					LeftValue:  held,
					RightValue: value,
				}
			}
			continue
		}
		if err := e.setFrameFeature(perf, end.Pin, value); err != nil {
			return err
		}
		bound[end.Pin] = end
	}
	return nil
}

// seedOutputPin gives an out pin the value the performer's feature bound to it through
// the performed feature holds: a fact of the object, standing before the performance.
func (e *performances) seedOutputPin(perf *actionFrame, end boundEnd) error {
	if end.on == nil || end.OtherNodeID != 0 {
		return nil
	}
	if _, held := perf.data[perf.key(end.Pin)]; held {
		return nil
	}
	value, held, err := e.otherEndHeld(perf, end)
	if err != nil || !held {
		return err
	}
	return e.setFrameFeature(perf, end.Pin, value)
}

// bindOutputPins carries what a performance's output pins hold to the other ends of the
// bindings at them, and what an undirected pin holds where its other end differs from it.
func (e *performances) bindOutputPins(perf *actionFrame) error {
	for _, end := range e.bindingsAt(perf) {
		dir, err := e.boundPin(perf, end)
		if err != nil {
			return err
		}
		value, carried, err := e.outputPinValue(perf, end, dir)
		if err != nil {
			return err
		}
		if !carried {
			continue
		}
		// Over the performances of a repeated step the values bound at an out pin
		// must agree: the binding's other end takes the one value they all share.
		if perf.repeatedStep() && !end.FromValue && end.OtherNodeID == 0 {
			if other, held, err := e.otherEndHeld(perf, end); err != nil {
				return err
			} else if held {
				if e.ctx.equalValues(other, value) {
					continue
				}
				return &bindingConflictError{
					Target:     end.pinText(),
					Left:       bindingEndText(end.other()),
					Right:      end.pinText(),
					LeftValue:  other,
					RightValue: value,
				}
			}
		}
		switch {
		case end.OtherNodeID != 0:
			if holder, node, _ := otherEnd(perf, end); node != nil && holder == perf {
				continue // a node of perf's own flow carried its value here as it ended
			}
			err = e.writeOtherEnd(perf, end, value)
		case end.OtherChain != nil:
			ec := e.bindingEndContext(end)
			err = boundEndError(end, writeThroughChain(ec, end.OtherChain, end.OtherFeature, value))
		case end.OtherFeature != "":
			err = e.writeQualifiedEnd(end, value)
		default:
			err = e.writeNamedEnd(end, value)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// boundEndError wraps a failure to write the other end of a binding, nil for none.
func boundEndError(end boundEnd, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %s is bound to %s: %w", errBindingEnd, end.pinText(), bindingEndText(end.other()), err)
}

// outputPinValue is the value a pin of direction dir carries to the other end of
// its binding, carried false when the pin holds nothing the binding moves.
func (e *performances) outputPinValue(perf *actionFrame, end boundEnd, dir ast.FeatureDirection) (Value, bool, error) {
	value, ok, err := e.ctx.readBodyValue(perf.cells, perf.data, perf.key(end.Pin))
	if err != nil {
		return Value{}, false, err
	}
	switch dir {
	case ast.DirOut, ast.DirInOut:
		if !ok {
			if !perf.admitsNoValueAt(end.Pin) {
				return Value{}, false, fmt.Errorf("%w: %s produced no value at %s to bind %s to",
					errBindingEnd, perf.describe(), end.Pin, bindingEndText(end.other()))
			}
			value = sequenceOf(nil) // the binding holds the other end to the same absence
		}
		return value, true, nil
	case ast.DirNone:
		if !ok {
			return Value{}, false, nil
		}
		if other, held, err := e.otherEndHeld(perf, end); err != nil {
			return Value{}, false, err
		} else if held && e.ctx.equalValues(other, value) {
			return Value{}, false, nil
		}
		return value, true, nil
	}
	return Value{}, false, nil
}

// writeQualifiedEnd writes value to the feature a qualified path (`Bench::level`,
// `Probe::count`) names on the object its qualifier denotes: the performance
// running that def, else the object the binding joins.
func (e *performances) writeQualifiedEnd(end boundEnd, value Value) error {
	ec := e.bindingEndContext(end)
	written, err := ec.writeFrameFeature(end.OtherOwner, end.OtherFeatureSym, value, end.OtherOwnerConstraints...)
	if err != nil || written {
		return boundEndError(end, err)
	}
	target := ec.self
	if target != nil && ec.ctx.satisfiesQualifiedWrite(target, end.OtherOwner, end.OtherOwnerConstraints) {
		slot, ok := e.ctx.featureDenoting(target, end.OtherFeatureSym)
		if !ok {
			slot = end.OtherFeature
			if held := target.FeatureValues[slot]; held != nil {
				if feat := held.Feature; feat != nil && feat.Symbol != nil && end.OtherFeatureSym != nil &&
					!symbols.SameElement(feat.Symbol, end.OtherFeatureSym) &&
					!e.ctx.sameFeature(feat.Symbol, end.OtherFeatureSym, feat.OwnerType) {
					return boundEndError(end, fmt.Errorf("%w: %q is a different feature on object #%d", ErrNoSuchFeature, slot, target.ID))
				}
				ok = true
			}
		}
		if ok {
			if err := target.BindFeatureValue(e.ctx, slot, value); err != nil {
				return boundEndError(end, err)
			}
			e.ctx.noteObjectWrite(target, slot, value)
			return nil
		}
	}
	if end.FromValue {
		holdsFeature := func(owner *symbols.Symbol) bool {
			return e.ctx.qualifiedBindingHoldsFeature(owner, end.OtherFeatureSym)
		}
		if target == nil && (holdsFeature(end.OtherOwner) || slices.ContainsFunc(end.OtherOwnerConstraints, holdsFeature)) {
			return bindingEndNeedsObject(e.ctx, end, end.OtherOwner, end.OtherOwnerConstraints...)
		}
		return nil
	}
	return boundEndError(end, fmt.Errorf("names no object typed by %s to write on", end.OtherOwner.Name))
}

func (ctx *Context) satisfiesQualifiedWrite(inst *Instance, owner *symbols.Symbol, constraints []*symbols.Symbol) bool {
	accepts := func(required *symbols.Symbol) bool {
		for typ := range inst.eachType {
			if ctx.isOrSpecializes(typ, required) {
				return true
			}
		}
		return false
	}
	return accepts(owner) && !slices.ContainsFunc(constraints, func(required *symbols.Symbol) bool {
		return !accepts(required)
	})
}

// writeNamedEnd writes value to the feature the simple name at the other end
// denotes on an enclosing action.
func (e *performances) writeNamedEnd(end boundEnd, value Value) error {
	name := simpleEndName(end.other())
	if name == "" {
		if end.FromValue {
			return nil // a qualified value (`Mode::idle`) initialized the pin, and holds nothing
		}
		return fmt.Errorf("%w: %s is bound to %s, which names no feature to hold its value",
			errBindingEnd, end.pinText(), bindingEndText(end.other()))
	}
	if end.on != nil {
		if err := end.on.BindFeatureValue(e.ctx, name, value); err != nil {
			return boundEndError(end, err)
		}
		e.ctx.noteObjectWrite(end.on, name, value)
		return nil
	}
	written, err := e.assignEnclosing(end.at, name, value)
	if err != nil {
		return err
	}
	if !written && end.FromValue && e.self != nil {
		written, err = assignPerformerFeature(e.ctx, e.self, end.Scope, name, name, value)
		if err != nil {
			return err
		}
	}
	if !written && end.FromValue && e.self == nil {
		sym, _ := e.bindingEndContext(end).lookupName(name)
		if e.ctx.isBindingObjectFeature(sym) {
			if owner := e.ctx.findOwnerType(sym); e.ctx.isBindingObject(owner) {
				return bindingEndNeedsObject(e.ctx, end, owner)
			}
		}
	}
	if !written && !end.FromValue {
		return fmt.Errorf("%w: %s is bound to %s, which no enclosing action holds",
			errBindingEnd, end.pinText(), name)
	}
	return nil
}

func (ctx *Context) isBindingObjectFeature(sym *symbols.Symbol) bool {
	return semantics.IsShapeFeature(sym) && semantics.EnumerationOwning(sym) == nil &&
		ctx.model.semantics.VariationPointOwning(sym) == nil
}

func (ctx *Context) isBindingObject(sym *symbols.Symbol) bool {
	return sym != nil && (sym.Kind.IsObject() || ctx.specializesLibraryType(sym, "Objects::Object"))
}

func (ctx *Context) qualifiedBindingHoldsFeature(qualifier, feature *symbols.Symbol) bool {
	if !ctx.isBindingObjectFeature(feature) || !ctx.isBindingObject(qualifier) {
		return false
	}
	owner := ctx.findOwnerType(feature)
	return owner != nil && (symbols.SameElement(owner, qualifier) ||
		slices.ContainsFunc(ctx.model.semantics.MemberSources(qualifier), func(source *symbols.Symbol) bool {
			return symbols.SameElement(owner, source)
		}))
}

func bindingEndNeedsObject(ctx *Context, end boundEnd, owner *symbols.Symbol, constraints ...*symbols.Symbol) error {
	name := ctx.QualifiedName(owner)
	if len(constraints) != 0 {
		names := []string{name}
		for _, typ := range constraints {
			names = append(names, ctx.QualifiedName(typ))
		}
		slices.Sort(names)
		name = strings.Join(slices.Compact(names), " and ")
	}
	return boundEndError(end, fmt.Errorf("%w of %s: the behavior has no performer", ErrNeedsObject, name))
}

// bindingsAt returns the bindings with an end at perf's pins: those of the flow its node
// is a node of written at it (`p.v`), and those an enclosing flow wrote reaching down to
// it through the performances between (`leg.inner.v`).
func (e *performances) bindingsAt(perf *actionFrame) []boundEnd {
	var at []boundEnd
	var path []ast.Node
	root := perf
	for anc := perf; anc.parent != nil; anc = anc.parent {
		for _, binding := range anc.flow.Bindings {
			if !binding.InitializerOnly && anc.flow.Provenance.Node(binding.NodeID) == anc.decl() && pathIs(binding.PathNodes, path) {
				at = append(at, boundEnd{PinBinding: binding, at: anc, flow: anc.flow, exprs: anc.flow.Exprs, ends: anc.flow.Ends})
			}
		}
		path = append([]ast.Node{anc.decl()}, path...)
		root = anc.parent
	}
	// The performer's bindings through the performed feature hold as the root's own.
	for _, binding := range e.through {
		if len(path) > 0 && root.graph.Provenance.Node(binding.NodeID) == path[0] && pathIs(binding.PathNodes, path[1:]) {
			at = append(at, boundEnd{PinBinding: binding.PinBinding, at: root, flow: root.graph, on: binding.on, exprs: e.ctx.model.exprs, ends: e.ctx.model.exprs})
		}
	}
	return at
}

// boundPin returns the direction of the pin a binding ends at, which must be a
// feature the performance holds.
func (e *performances) boundPin(perf *actionFrame, end boundEnd) (ast.FeatureDirection, error) {
	dir, declared := perf.features[perf.key(end.Pin)]
	if !declared {
		return ast.DirNone, fmt.Errorf("%w: %s names no parameter or attribute of %s",
			errBindingEnd, end.pinText(), perf.describe())
	}
	return dir, nil
}

// otherEnd locates the other end of a binding at perf's pin: the performance it is in reach
// of, and the node under that one it names with the path on to it, none when it is that
// performance's own pin. The end runs down through the performances between end.at and
// perf as far as it names their nodes, so it keeps to perf's own run of each, not the latest.
func otherEnd(perf *actionFrame, end boundEnd) (holder *actionFrame, node ast.Node, path []ast.Node) {
	if other := end.flow.Provenance.Node(end.OtherNodeID); other != end.at.decl() {
		if end.at.parent == nil {
			return end.at, other, pathDecls(end.OtherPathNodes) // a performer's binding between two nodes of the root
		}
		return end.at.parent, other, pathDecls(end.OtherPathNodes)
	}
	holder, path = end.at, pathDecls(end.OtherPathNodes)
	for len(path) > 0 {
		next := childToward(holder, perf)
		if next == nil || next.decl() != path[0] {
			break
		}
		holder, path = next, path[1:]
	}
	if len(path) == 0 {
		return holder, nil, nil
	}
	return holder, path[0], path[1:]
}

// pathIs reports whether the nodes a path steps through are the declarations decls, in order.
func pathIs(path []lower.FlowNode, decls []ast.Node) bool {
	if len(path) != len(decls) {
		return false
	}
	for i, step := range path {
		if NodeRef(step).Node() != decls[i] {
			return false
		}
	}
	return true
}

// pathDecls is the declarations of the nodes a path steps through, nil for none.
func pathDecls(path []lower.FlowNode) []ast.Node {
	if len(path) == 0 {
		return nil
	}
	decls := make([]ast.Node, len(path))
	for i, step := range path {
		decls[i] = NodeRef(step).Node()
	}
	return decls
}

// childToward returns the performance under holder on the way to perf, nil at perf itself.
func childToward(holder, perf *actionFrame) *actionFrame {
	for f := perf; f != nil && f.parent != nil; f = f.parent {
		if f.parent == holder {
			return f
		}
	}
	return nil
}

// otherPerformance returns the performance holding the other end of a binding at perf's
// pin: one of those around perf, or the latest of the node it names under one; performed
// is false where that node, or one on the way to it, has not run.
func (e *performances) otherPerformance(perf *actionFrame, end boundEnd) (other *actionFrame, performed bool) {
	holder, node, path := otherEnd(perf, end)
	if node == nil {
		return holder, true
	}
	other, performed = holder.subactions[holder.refUnder(node)]
	for _, node := range path {
		if !performed {
			return nil, false
		}
		other, performed = other.subactions[other.refUnder(node)]
	}
	return other, performed
}

// writeOtherEnd carries value to the node pin at the other end of a binding at perf's pin:
// into the performance around perf holding it, else delivered ahead of the node it names.
func (e *performances) writeOtherEnd(perf *actionFrame, end boundEnd, value Value) error {
	holder, node, path := otherEnd(perf, end)
	if node == nil {
		if !holder.declares(end.OtherPin) {
			return fmt.Errorf("%w: %s declares no %s", errNodePin, holder.describe(), end.OtherPin)
		}
		return e.setFrameFeature(holder, end.OtherPin, value)
	}
	flow := end.at.flow
	if holder.parent == nil {
		flow = holder.graph // the root's own nodes, named by a performer's binding
	} else if holder != end.at.parent {
		flow = lower.NestedFlow(holder.flow, holder.decl(), node)
		if flow == nil {
			return fmt.Errorf("%w: %s holds no nested action %s", errNodePin, holder.describe(), ActionNodeName(node))
		}
	}
	return e.deliver(holder, flow, node, path, end.OtherPin, value)
}

// bindingOtherValue reads the value the other end of a binding at a performance's pin
// holds: another node's pin, or an expression over the enclosing performances.
func (e *performances) bindingOtherValue(perf *actionFrame, end boundEnd, activation int64) (Value, error) {
	if end.OtherNodeID != 0 {
		other, performed := e.otherPerformance(perf, end)
		if !performed {
			return Value{}, fmt.Errorf("%w: %s is bound to %s, which is read before it runs",
				errNodeNotPerformed, end.pinText(), bindingEndText(end.other()))
		}
		value, err := other.pin(end.OtherPin)
		if err != nil {
			return Value{}, fmt.Errorf("%w: bound to %s", err, end.pinText())
		}
		return value, nil
	}
	if name := simpleEndName(end.other()); name != "" && end.on != nil {
		value, held, err := e.ctx.objectEndHeld(end.on, name)
		if err == nil && !held {
			err = &NoValueError{Feature: name}
		}
		if err != nil {
			return Value{}, fmt.Errorf("%w: %s is bound to %s: %w",
				errBindingEnd, end.pinText(), bindingEndText(end.other()), err)
		}
		return value, nil
	}
	ec := e.bindingEndContext(end)
	ec.activation = activation
	value, err := ec.evalPayload(end.OtherID)
	if err != nil {
		return Value{}, fmt.Errorf("%w: %s is bound to %s: %w",
			errBindingEnd, end.pinText(), bindingEndText(end.other()), err)
	}
	return value, nil
}

// otherEndHeld reads what the other end of a binding holds now: a performed node's
// pin, an enclosing feature named outright, or the feature a chain reaches.
func (e *performances) otherEndHeld(perf *actionFrame, end boundEnd) (Value, bool, error) {
	if end.OtherNodeID != 0 {
		other, performed := e.otherPerformance(perf, end)
		if !performed {
			return Value{}, false, nil
		}
		return e.ctx.readBodyValue(other.cells, other.data, other.key(end.OtherPin))
	}
	if name := simpleEndName(end.other()); name != "" {
		if end.on != nil {
			return e.ctx.objectEndHeld(end.on, name)
		}
		value, held, err := e.bindingEndContext(end).Lookup(name)
		if err != nil && e.unheldEnd(end, err) {
			return Value{}, false, nil // an enclosing feature declared unvalued holds nothing yet
		}
		return value, held, err
	}
	if end.OtherChain != nil {
		value, err := e.bindingEndContext(end).evalPayload(end.OtherID)
		return value, err == nil, err
	}
	return Value{}, false, nil
}

// unheldEnd reports whether err, from reading the other end of a binding, says that end
// holds no value yet: an unperformed node's pin or an unvalued enclosing feature.
func (e *performances) unheldEnd(end boundEnd, err error) bool {
	var noValue *NoValueError
	if errors.Is(err, errNodeNotPerformed) || errors.As(err, &noValue) {
		return true
	}
	name := simpleEndName(end.other())
	if end.OtherNodeID != 0 || name == "" {
		return false
	}
	_, valued, lookupErr := e.bindingEndContext(end).Lookup(name)
	if lookupErr != nil {
		return false
	}
	_, _, holds := enclosingHolder(end.at, name)
	return !valued && holds
}

// simpleEndName returns the name a binding end written as one name states, ""
// for any other expression.
func simpleEndName(end ast.Node) string {
	switch n := end.(type) {
	case *ast.FeatureReference:
		return simpleEndName(n.Name)
	case *ast.QualifiedName:
		if len(n.Parts) == 1 {
			return n.Parts[0].Text
		}
	}
	return ""
}

// bindingEndText renders a binding end for a diagnostic.
func bindingEndText(end ast.Node) string {
	switch n := end.(type) {
	case *ast.FeatureReference:
		return bindingEndText(n.Name)
	case *ast.QualifiedName:
		return n.Text()
	case *ast.FeatureChainExpr:
		return bindingEndText(n.Operand) + "." + ast.SimpleName(n.Member)
	}
	return fmt.Sprintf("%T", end)
}

// performInvocation performs the action a node names as a subperformance of perf: the node's
// pins (its arguments among them) bind the callee's inputs, its final values become the node's,
// and its outputs return to enclosing features when the node's own performance ends.
func (e *performances) performInvocation(perf *actionFrame, inv actionInvocation) error {
	callee, resumed, err := popFrame[*calleeFrame](e.ctx)
	if err != nil {
		return err
	}
	if !resumed {
		if callee, err = e.beginInvocation(perf, inv); err != nil {
			return err
		}
		if err := e.ctx.startShotMove(callee); err != nil {
			return err
		}
	}
	if resumed {
		callee.exec.listen(perf, e.streamCalleeOutput(perf, callee.out))
	}
	if _, _, err := e.ctx.runCallee(callee); err != nil {
		if callee.joined && !paused(err) {
			callee.exec.unlisten(perf)
		}
		return err
	}
	if callee.joined {
		// A joined performance outlives the node, which is done listening to it.
		callee.exec.unlisten(perf)
	}
	if err := e.adopt(perf, callee.exec); err != nil {
		return err
	}
	perf.outputs = callee.out
	return nil
}

// beginInvocation starts the action a node names as a subperformance of perf,
// its inputs bound from the node's pins, and returns it to be run to completion.
func (e *performances) beginInvocation(perf *actionFrame, inv actionInvocation) (*calleeFrame, error) {
	inv.step, _ = stepSymbol(perf.flow, perf.decl())
	inv.within = redefiningTypes(e.behavior, e.self)
	sym := perf.step
	if sym == nil {
		sym = perf.callee
	}
	if sym == nil {
		var err error
		if sym, err = resolveActionSymbol(e.ctx, nodeScope(perf.flow, perf.decl()), inv); err != nil {
			return nil, err
		}
	}
	if e.ctx.actionDepth >= maxActionNestingDepth {
		return nil, fmt.Errorf(
			"action invocation nested more than %d deep at %s (recursive action?)",
			maxActionNestingDepth, inv.name(),
		)
	}

	params, err := e.ctx.performanceParameters(inv.performed(sym), sym)
	if err != nil {
		return nil, err
	}
	in, out := parameterNames(params)
	inputs := make(map[string]Value, len(in))
	for _, name := range in {
		if value, ok, err := e.ctx.readBodyValue(perf.cells, perf.data, perf.key(name)); err != nil {
			return nil, err
		} else if ok {
			inputs[name] = value
		}
	}
	performer := e.self
	if inv.chain != nil {
		ec := e.evalContextAround(perf, nodeScope(perf.flow, perf.decl()))
		defer ec.beginStep()()
		if performer, err = e.ctx.performerOf(ec, inv, e.self); err != nil {
			return nil, err
		}
	}
	if err := e.bindPerformerInputs(perf, inv, params, in, inputs, performer); err != nil {
		return nil, err
	}
	if err := checkInputsBound(inv, params, inputs); err != nil {
		return nil, err
	}

	sort.Strings(out)
	listener := &outputListener{perf: perf, take: e.streamCalleeOutput(perf, out)}
	var occurrence *Instance
	if inv.chain == nil {
		occurrence = e.calleeOccurrence(perf, sym)
	}
	callee, err := e.ctx.beginOrJoinCallee(inv, sym, performer, occurrence, inputs, listener)
	if err != nil {
		return nil, fmt.Errorf("invoke action %s: %w", inv.name(), err)
	}
	callee.name, callee.out, callee.performer = inv.name(), out, perf
	if callee.exec.performedAt == (NodeRef{}) {
		callee.exec.performedAt = perf.ref()
	}
	return callee, nil
}

// bindPerformerInputs binds the inputs the node's pins left unbound. A `::>`
// performance binds its `ref` inputs to the object it is performed on or to a
// default resolved on it, which bindContextDefault resolves once it runs on
// that object; a like-named feature of the caller is the argument only for a
// `ref` input the performer cannot supply.
func (e *performances) bindPerformerInputs(perf *actionFrame, inv actionInvocation, params []actionParameter, in []string, inputs map[string]Value, performer *Instance) error {
	if inv.expr == nil {
		refInputs := make(map[string]bool)
		if inv.chain != nil {
			for _, param := range params {
				if param.IsReference && e.ctx.performerSuppliesRef(param, performer) {
					refInputs[param.Name] = true
				}
			}
		}
		for _, name := range in {
			if _, bound := inputs[name]; bound || refInputs[name] {
				continue
			}
			if value, ok, err := e.lookupEnclosing(perf, name); err != nil {
				return err
			} else if ok {
				inputs[name] = value
			}
		}
	}
	if inv.chain == nil {
		return nil
	}
	for _, param := range params {
		if param.IsReference {
			if _, bound := inputs[param.Name]; !bound && e.ctx.performerSeedsRef(param, performer) {
				inputs[param.Name] = Value{Kind: ValInstance, Instance: performer.ID}
			}
		}
	}
	return nil
}

// streamCalleeOutput is what the action a node performs writes its outputs through
// while it runs: each lands at the node's pin and goes on along its streaming flows.
func (e *performances) streamCalleeOutput(perf *actionFrame, out []string) func(string, Value) error {
	outputs := make(map[string]bool, len(out))
	for _, name := range out {
		outputs[perf.key(name)] = true
	}
	return func(name string, value Value) error {
		key := perf.key(name)
		if !outputs[key] {
			return nil
		}
		if err := e.writeFrameValue(perf, key, value); err != nil {
			return err
		}
		return e.streamFrom(perf, key, value)
	}
}

// adopt makes the completed performance of the action a node performed the node's
// own: its features' values, and its subactions, read as `call.inner.v`.
func (e *performances) adopt(f *actionFrame, callee *ActionExecutor) error {
	for _, name := range slices.Sorted(maps.Keys(callee.root.data)) {
		if err := e.writeFrameValue(f, f.key(name), callee.root.data[name]); err != nil {
			return err
		}
	}
	f.performs = callee.graph
	if len(callee.root.subactions) > 0 && f.subactions == nil {
		f.subactions = make(map[NodeRef]*actionFrame, len(callee.root.subactions))
	}
	for node, sub := range callee.root.subactions {
		sub.parent = f
		f.subactions[node] = sub
	}
	return nil
}

// checkInputsBound reports an input parameter that no argument, pin value or
// default binds, before the callee runs rather than when its body reads it.
func checkInputsBound(inv actionInvocation, params []actionParameter, inputs map[string]Value) error {
	for _, param := range params {
		if param.Direction != ast.DirIn && param.Direction != ast.DirInOut {
			continue
		}
		if _, bound := inputs[param.Name]; bound || param.Optional {
			continue
		}
		return fmt.Errorf("%w: action %s: input parameter %s is bound by no argument",
			errUnboundParameter, inv.name(), param.Name)
	}
	return nil
}

// performanceFrame is the frame an evaluation reads a performance's values
// through, which also answers for the nodes of its flow.
func performanceFrame(f *actionFrame) frame {
	fr := frame{vars: f.data, aliases: f.aliases, held: f.declared, perf: f, run: f.run, cells: f.cells}
	if f.perfs != nil {
		fr.ensureCells = func() *bodyCells { return f.perfs.bodyCells(f) }
		// A qualified write lands on the run's own path: the declaration check,
		// the performance occurrence, and the flows streaming the written pin.
		fr.write = func(_ frame, name string, value Value) error {
			return f.perfs.setFrameFeature(f, name, value)
		}
	}
	return fr
}

// bodyCells lazily gives a performance data map its dependency cells.
func (e *performances) bodyCells(perf *actionFrame) *bodyCells {
	if perf.cells == nil {
		perf.cells = newBodyCells(perf.data, func(scope *symbols.Scope) *EvalContext {
			return e.evalContextFor(perf, scope)
		})
	}
	return perf.cells
}

// cloneUnreceived copies the unreceived streams of a frame, queues included.
func cloneUnreceived(m map[NodeRef][]unreceivedStream) map[NodeRef][]unreceivedStream {
	if m == nil {
		return nil
	}
	out := make(map[NodeRef][]unreceivedStream, len(m))
	for node, streams := range m {
		out[node] = slices.Clone(streams)
	}
	return out
}
