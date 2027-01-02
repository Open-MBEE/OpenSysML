package migrate

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

const (
	sentToSender             = " is sent to the sender"
	theFeature               = "the feature "
	assignKeyword            = "assign "
	excludingCall            = "SequenceFunctions::excluding("
	writtenFeatureUndeclared = "the feature written has no v2 declaration"
	pinWord                  = "the pin "
	takesWord                = " takes "
	flowsNowhere             = ", which flows nowhere"
	theReducer               = "the reducer "
)

// activityBody writes the nodes and edges of act as the body of def, the v2
// action def being written: act itself, or the operation whose method it is.

// The note fragments the writer repeats.
const (
	siSeconds    = " [SI::s]"
	flowNote     = "/* flow "
	notWritten   = " not written: "
	itsInput     = "its input "
	noValueSince = " receives no value, since "
	neverAssigns = " never assigns "
)

var linkActionVerbs = map[string]string{
	"ClearAssociationAction":           "clear",
	"CreateLinkAction":                 "create",
	"CreateLinkObjectAction":           "create",
	"DestroyLinkAction":                "destroy",
	"ReadLinkAction":                   "read",
	"ReadLinkObjectEndAction":          "read",
	"ReadLinkObjectEndQualifierAction": "read",
}

func (m *migration) activityBody(act, def *sysmlv1.Element) {
	keeping := m.keeping
	m.keeping = ""
	m.unwrittenMembers(act, "observation", "variable")
	for _, c := range act.Children {
		switch c.Role {
		case "ownedBehavior", "nestedClassifier", "ownedAttribute":
			m.member(c)
		}
	}
	a := m.newActivity(act, def)
	a.keeping = keeping
	m.instants(act, a.used)
	a.write()
	a.partitions()
	a.rules()
}

// nodesRefused counts, once act's body is written, the actions among its
// nodes reported unmapped, and those actions in all; control nodes structure
// the flow and are left out.
func (m *migration) nodesRefused(act *sysmlv1.Element) (refused, total int) {
	for _, n := range act.Owned("node") {
		if nodeKind(n) != nodeAction {
			continue
		}
		total++
		if i, ok := m.indexed[n.ID]; ok && m.report.Entries[i].Verdict == Unmapped {
			refused++
		}
	}
	return refused, total
}

// activity writes one node graph: an activity's, or a structured node's.
type activity struct {
	m   *migration
	act *sysmlv1.Element // the owner of the nodes and edges
	def *sysmlv1.Element // the element whose v2 body is written; names are distinct in it
	// part names the generated actions of def this body is written within, outermost
	// first, when it is a part of a loop; partRole is the part's role in a made id.
	part     []string
	partRole string
	// ctx is the parameter the actions act on in place of this, when they take one.
	ctx   *behaviorContext
	names map[*sysmlv1.Element]string
	used  map[string]bool
	// named marks the edges a member of this body is named for.
	named map[*sysmlv1.Element]bool
	// standIns marks the written names of the nodes this body makes up, which
	// no v1 node and so no diagram symbol stands behind.
	standIns map[string]bool
	// next lists, for each node, the nodes its edges lead to, once each; succ the
	// edges out of it that stand for a succession, in the order they are owned.
	next map[*sysmlv1.Element][]*sysmlv1.Element
	prev map[*sysmlv1.Element][]*sysmlv1.Element
	succ map[*sysmlv1.Element][]*sysmlv1.Element
	// entry names what a succession into a node leads to: its join (its merge,
	// for a final) when several edges lead to it, else its wait when a duration constrains it.
	entry  map[*sysmlv1.Element]string
	joins  map[*sysmlv1.Element]string
	merges map[*sysmlv1.Element]string
	waits  map[*sysmlv1.Element]waitNode
	// selfFed marks pins the object read by a ReadSelfAction flows into.
	selfFed map[*sysmlv1.Element]bool
	// fed marks the pins some object flow leads into, whatever produces it.
	fed map[*sysmlv1.Element]bool
	// starved maps each action that never fires to the input pin no value reaches.
	starved map[*sysmlv1.Element]*sysmlv1.Element
	// handlers maps each node some ExceptionHandler names as its handlerBody to
	// those handlers: v1 runs the body only on an exception, which v2 has no form for.
	handlers map[*sysmlv1.Element][]*sysmlv1.Element
	// pinType is the classifier an untyped pin is declared with, when what
	// the pin feeds settles it.
	pinType map[*sysmlv1.Element]*sysmlv1.Element
	// payload is the signal an accept's result pin holds, which types the pin
	// whatever v1 said.
	payload map[*sysmlv1.Element]*sysmlv1.Element
	// sources maps each pin to what flows into it, followed back through control
	// and buffer nodes to the pins and parameter nodes that produce it, once each.
	sources map[*sysmlv1.Element][]*sysmlv1.Element
	// edgeSources and edgeSelf record the same per object flow: the producers
	// its own source leads back to, and whether one is a ReadSelfAction, whose
	// result pins selfSources holds.
	edgeSources map[*sysmlv1.Element][]*sysmlv1.Element
	edgeSelf    map[*sysmlv1.Element]bool
	selfSources map[*sysmlv1.Element][]*sysmlv1.Element
	// inert marks nodes whose output pins produce no value.
	inert map[*sysmlv1.Element]bool
	// computed is the v2 expression an output pin is declared with, when a library primitive gives its value.
	computed map[*sysmlv1.Element]string
	// receivers maps a call's target pin to the receiver path its perform names instead.
	receivers map[*sysmlv1.Element]string
	// dataOnly marks the object flows that carry a value into an action without
	// starting it: a control flow leads to the action, and that is what starts it.
	dataOnly map[*sysmlv1.Element]bool
	// dataWhy says why such a flow stays value-only; awaited marks the flows into a
	// control-flow-driven action that are written as successions it waits on too.
	dataWhy map[*sysmlv1.Element]string
	awaited map[*sysmlv1.Element]bool
	// succFlow settles which object flows are written as succession flows.
	succFlow map[*sysmlv1.Element]bool
	// through marks the forks, joins and merges object flows pass through as features.
	through map[*sysmlv1.Element]bool
	// dead marks the calls found refused before writing, so that the calls their
	// result pins feed know that no value reaches them.
	dead map[*sysmlv1.Element]bool
	// dataNode marks the control and buffer nodes only object flows lead to whose
	// every outgoing edge carries a value only: they route data and start nothing.
	dataNode map[*sysmlv1.Element]bool
	// sink marks the control nodes no edge leaves: a token they take ends there.
	sink map[*sysmlv1.Element]bool
	// vars is the v2 name each variable of the body is declared under, so the
	// variable actions write it; raised is the terminate action a raise ends the
	// activity through; outs is every node's outgoing edges.
	vars   map[*sysmlv1.Element]string
	raised map[*sysmlv1.Element]string
	outs   map[*sysmlv1.Element][]*sysmlv1.Element
	nodes  []*sysmlv1.Element
	edges  []*sysmlv1.Element
	// data lists the object flows to write once the nodes are declared.
	data []string
	// written maps each (producer, pin) pair a flow or bind is written for to
	// the first edge carrying it; carriers lists every edge carrying it, in edge order.
	written  map[[2]*sysmlv1.Element]*sysmlv1.Element
	carriers map[[2]*sysmlv1.Element][]*sysmlv1.Element
	// before and after are the clock stamps a duration observation reads at a node's ends.
	before, after map[*sysmlv1.Element]*stamp
	timed         []*timing
	// keeping is the statement a first node runs to keep the signal a transition
	// accepted for the state it enters, when the activity is that transition's effect.
	keeping string
}

func (m *migration) newActivity(act, def *sysmlv1.Element) *activity {
	ctx := m.selfContext(def)
	if ctx == nil {
		ctx = m.contextOf(enclosingActivity(def))
	}
	a := &activity{
		m: m, act: act, def: def, ctx: ctx,
		names:       map[*sysmlv1.Element]string{},
		used:        inheritedActionNames(),
		named:       map[*sysmlv1.Element]bool{},
		standIns:    map[string]bool{},
		next:        map[*sysmlv1.Element][]*sysmlv1.Element{},
		prev:        map[*sysmlv1.Element][]*sysmlv1.Element{},
		succ:        map[*sysmlv1.Element][]*sysmlv1.Element{},
		entry:       map[*sysmlv1.Element]string{},
		joins:       map[*sysmlv1.Element]string{},
		merges:      map[*sysmlv1.Element]string{},
		waits:       map[*sysmlv1.Element]waitNode{},
		selfFed:     map[*sysmlv1.Element]bool{},
		fed:         map[*sysmlv1.Element]bool{},
		starved:     map[*sysmlv1.Element]*sysmlv1.Element{},
		handlers:    map[*sysmlv1.Element][]*sysmlv1.Element{},
		pinType:     map[*sysmlv1.Element]*sysmlv1.Element{},
		payload:     map[*sysmlv1.Element]*sysmlv1.Element{},
		sources:     map[*sysmlv1.Element][]*sysmlv1.Element{},
		dataOnly:    map[*sysmlv1.Element]bool{},
		dataWhy:     map[*sysmlv1.Element]string{},
		awaited:     map[*sysmlv1.Element]bool{},
		succFlow:    map[*sysmlv1.Element]bool{},
		through:     map[*sysmlv1.Element]bool{},
		dead:        map[*sysmlv1.Element]bool{},
		dataNode:    map[*sysmlv1.Element]bool{},
		sink:        map[*sysmlv1.Element]bool{},
		vars:        map[*sysmlv1.Element]string{},
		raised:      map[*sysmlv1.Element]string{},
		edgeSources: map[*sysmlv1.Element][]*sysmlv1.Element{},
		edgeSelf:    map[*sysmlv1.Element]bool{},
		selfSources: map[*sysmlv1.Element][]*sysmlv1.Element{},
		written:     map[[2]*sysmlv1.Element]*sysmlv1.Element{},
		carriers:    map[[2]*sysmlv1.Element][]*sysmlv1.Element{},
		inert:       map[*sysmlv1.Element]bool{},
		computed:    map[*sysmlv1.Element]string{},
		receivers:   map[*sysmlv1.Element]string{},
		before:      map[*sysmlv1.Element]*stamp{},
		after:       map[*sysmlv1.Element]*stamp{},
		nodes:       act.Owned("node"),
		edges:       act.Owned("edge"),
	}
	for _, owner := range []*sysmlv1.Element{def, act} {
		for _, c := range owner.Children {
			// A collapsed adjunct property declares no name beside its principal's.
			if c.Role != "node" && c.Role != "edge" && c.Role != "observation" && c.Role != "variable" && m.principalOf(c) == nil && m.nameOf(c) != "" {
				a.used[m.nameOf(c)] = true
			}
		}
	}
	if a.ctx != nil {
		a.used[a.ctx.name] = true
	}
	// Every action inherits start and done, which shadow outer names.
	m.take(def, "start")
	m.take(def, "done")
	for _, n := range a.nodes {
		for _, h := range n.Owned("handler") {
			if body := m.model.Ref(h, "handlerBody"); body != nil && slices.Contains(a.nodes, body) {
				a.handlers[body] = append(a.handlers[body], h)
			}
		}
	}
	return a
}

// inheritedActionNames are the members every action usage inherits, which a
// synthesized member must not be called; a node of one of these names is renamed.
func inheritedActionNames() map[string]bool {
	return map[string]bool{"start": true, "done": true, "self": true, "this": true}
}

// waitNode is the wait written before a node a duration constrains.
type waitNode struct{ name, delay string }

// The notation keywords and note fragments the writer repeats.
const (
	actionKw  = "action "
	firstKw   = "first "
	thenKw    = " then "
	noV2UML   = "no v2 form for a UML "
	noFeature = ", which has no feature "
	namesProp = "names the property "
)

// nodeKinds classifies the UML activity node metaclasses the writer knows.
const (
	nodeAction    = iota // an action written as an action usage
	nodeInitial          // start
	nodeFinal            // a terminate node: the activity ends
	nodeFlowFinal        // done: the token ends
	nodeParam            // an activity parameter node, named by its parameter
	nodeControl          // fork, join, decide, merge
	nodeBuffer           // an object node tokens pass through
	nodePin
)

func nodeKind(n *sysmlv1.Element) int {
	switch n.Type {
	case "InitialNode":
		return nodeInitial
	case "ActivityFinalNode":
		return nodeFinal
	case "FlowFinalNode":
		return nodeFlowFinal
	case "ActivityParameterNode":
		return nodeParam
	case "ForkNode", "JoinNode", "DecisionNode", "MergeNode":
		return nodeControl
	case "CentralBufferNode", "DataStoreNode", "ExpansionNode":
		return nodeBuffer
	case "InputPin", "OutputPin", "ValuePin", "ActionInputPin":
		return nodePin
	}
	return nodeAction
}

// ownerNode returns the node an edge end stands for: the action a pin belongs
// to, or the node itself.
func ownerNode(e *sysmlv1.Element) *sysmlv1.Element {
	if nodeKind(e) == nodePin && e.Parent != nil {
		return e.Parent
	}
	return e
}

// name returns the v2 name of a node, distinct in the body written, taking
// the node's own name when it has one and base with a number otherwise.
func (a *activity) name(n *sysmlv1.Element, base string) string {
	if s, ok := a.names[n]; ok {
		return s
	}
	name, fixed := a.m.nodeNames[n]
	if !fixed {
		name = a.m.nameOf(n)
		if name == "" || a.used[name] || a.m.taken[a.def][name] {
			if name == "" {
				name, a.m.synthesized[n] = base, true
			}
			name = a.fresh(name)
		}
	}
	a.used[name] = true
	a.m.take(a.def, name)
	a.names[n], a.m.nodeNames[n] = name, name
	return name
}

// edgeFresh is the name a shown edge's member is declared under: the one its first
// writing chose when the body is written again, else base made fresh; "" when unshown.
func (a *activity) edgeFresh(e *sysmlv1.Element, base string) string {
	if em, ok := a.m.edgeMembers[e]; ok && em.name != "" && !a.named[e] {
		a.used[em.name], a.named[e] = true, true
		a.m.take(a.def, em.name)
		return em.name
	}
	if name := a.m.edgeName(e, base); name != "" {
		a.named[e] = true
		return a.fresh(name)
	}
	return ""
}

// made records the control node name, written for the behavior or node e, as identified by
// e's xmi:id and role where e's own stands; in a loop's part, as that part's member and role.
func (a *activity) made(e *sysmlv1.Element, name, role string) {
	for _, within := range slices.Backward(a.part) {
		name = writeName(within) + "::" + name
	}
	if e == a.def && a.partRole != "" {
		role = a.partRole + "-" + role
	}
	a.m.declaresBeside(e, a.def, name, role)
}

// madeUp records a made-up member name, written, for the body's SynthesizedName
// and StandIn markers; the member stands in for no v1 node.
func (a *activity) madeUp(written string) {
	a.standIns[written] = true
	a.m.w.madeUp(written)
	a.m.w.standIn(written)
}

// fresh returns base, or base with a number, not yet used in the body.
func (a *activity) fresh(base string) string {
	name := base
	for i := 2; a.used[name] || a.m.taken[a.def][name]; i++ {
		name = base + strconv.Itoa(i)
	}
	a.used[name] = true
	a.m.take(a.def, name)
	return name
}

// baseName is the name synthesized for an anonymous node of a type.
func baseName(n *sysmlv1.Element) string {
	switch n.Type {
	case "ForkNode":
		return "fork"
	case "JoinNode":
		return "join"
	case "DecisionNode":
		return "decide"
	case "MergeNode":
		return "merge"
	case "SendSignalAction":
		return "send"
	case "AcceptEventAction":
		return "accept"
	case "ActivityFinalNode":
		return "final"
	case "CallBehaviorAction", "CallOperationAction":
		return "call"
	case "ValueSpecificationAction":
		return "value"
	case "ReadStructuralFeatureAction", "ReadSelfAction":
		return "read"
	case "AddStructuralFeatureValueAction":
		return "write"
	}
	return "action"
}

// write writes the graph: the successions from start, then each node with
// its wait, declaration and outgoing successions, then the object flows.
func (a *activity) write() {
	a.declareVariables()
	a.link()
	a.resolveData()
	a.deaden()
	a.awaitData()
	a.timings()
	for _, n := range a.nodes {
		if nodeKind(n) == nodeAction {
			if pin := a.starvedPin(n); pin != nil {
				a.starved[n] = pin
			}
		}
	}
	a.settleThrough()
	for _, n := range a.nodes {
		if a.dataNode[n] {
			continue
		}
		k := nodeKind(n)
		terminal := k == nodeFlowFinal || a.sink[n] && a.entered(n)
		if k == nodeAction || k == nodeControl && !a.sink[n] || k == nodeBuffer || k == nodeFinal || terminal && (a.before[n] != nil || len(a.m.bounded[n]) > 0) {
			a.entries(n)
		}
	}
	a.timingAttributes()
	a.startSuccessions()
	for _, n := range a.nodes {
		switch {
		case a.dataNode[n]:
			switch n.Type {
			case "CentralBufferNode":
				if len(a.outs[n]) <= 1 {
					a.m.add(n, Mapped, "", "writing the flow from its source to its target behaves as the buffer does")
				} else {
					a.m.add(n, Approximated, "", bufferFanOutNote)
				}
			case "DataStoreNode":
				a.m.add(n, Approximated, "", dataStoreNote)
			default:
				a.m.add(n, Approximated, "", "the node routes data only: the flows through it are written from their sources to the pins it leads to")
			}
			continue
		case a.sink[n] && !a.entered(n):
			a.m.add(n, Skipped, "", unreferencedNote+": no edge leads to or leaves the node")
			continue
		case a.sink[n]:
			if _, ok := a.entry[n]; ok {
				a.leadIn(n, "done")
			}
			a.m.add(n, Approximated, "", "no edge leaves the node, so the token it takes ends there, as at done")
			continue
		}
		switch nodeKind(n) {
		case nodeAction, nodeControl, nodeBuffer:
			a.declare(n)
			a.successions(n)
		case nodeInitial:
			a.m.add(n, Mapped, "start", "")
		case nodeFinal:
			a.declare(n)
		case nodeFlowFinal:
			a.flowFinal(n)
		case nodeParam:
			a.parameterNode(n)
		default:
			a.m.unmapped(n, noV2UML+n.Type)
		}
	}
	a.m.w.lines(a.data)
	for _, e := range a.edges {
		if e.Type == "ObjectFlow" {
			a.objectFlow(e)
		}
	}
}

// link records the succession each edge stands for: every control flow, each with its
// own guard, and the first object flow between two nodes no control flow joins.
// An object flow into an action control flows also reach carries a value only, as
// does one into a control or buffer node whose every outgoing edge does.
func (a *activity) link() {
	controlled, control, outs := a.controlIndex()
	a.outs = outs
	for _, e := range a.edges {
		src, tgt := a.m.model.Ref(e, "source"), a.m.model.Ref(e, "target")
		if src == nil || tgt == nil || nodeKind(tgt) != nodePin || !controlled[tgt.Parent] || a.guardedFlow(e) {
			continue
		}
		if from := ownerNode(src); nodeKind(from) != nodeParam && from != tgt.Parent {
			a.dataOnly[e] = true
		}
	}
	a.propagateData(controlled, outs)
	for _, n := range a.nodes {
		if nodeKind(n) == nodeControl && len(outs[n]) == 0 {
			a.sink[n] = true
		}
	}
	a.linkEdges(control)
}

// controlIndex marks the nodes a control flow reaches, the node pairs one
// joins, and every node's outgoing edges.
func (a *activity) controlIndex() (controlled map[*sysmlv1.Element]bool, control map[[2]*sysmlv1.Element]bool, outs map[*sysmlv1.Element][]*sysmlv1.Element) {
	controlled = map[*sysmlv1.Element]bool{}
	control = map[[2]*sysmlv1.Element]bool{}
	outs = map[*sysmlv1.Element][]*sysmlv1.Element{}
	for _, e := range a.edges {
		src, tgt := a.m.model.Ref(e, "source"), a.m.model.Ref(e, "target")
		if e.Type == "ControlFlow" && src != nil && tgt != nil {
			controlled[tgt] = true
			control[[2]*sysmlv1.Element{ownerNode(src), ownerNode(tgt)}] = true
		}
		if src != nil && tgt != nil {
			outs[src] = append(outs[src], e)
		}
	}
	return controlled, control, outs
}

// propagateData marks as data nodes the control and buffer nodes whose every
// outgoing edge carries data only, feeding their incoming edges the same way,
// to a fixpoint.
func (a *activity) propagateData(controlled map[*sysmlv1.Element]bool, outs map[*sysmlv1.Element][]*sysmlv1.Element) {
	for changed := true; changed; {
		changed = false
		for _, n := range a.nodes {
			if a.promoteDataNode(n, controlled, outs) {
				changed = true
			}
		}
	}
}

// promoteDataNode marks n a data node and its incoming edges data-only when n is
// an uncontrolled control or buffer node whose outgoing edges are all data-only.
func (a *activity) promoteDataNode(n *sysmlv1.Element, controlled map[*sysmlv1.Element]bool, outs map[*sysmlv1.Element][]*sysmlv1.Element) bool {
	if k := nodeKind(n); k != nodeControl && k != nodeBuffer || a.dataNode[n] || controlled[n] || len(outs[n]) == 0 {
		return false
	}
	routes := true
	for _, e := range outs[n] {
		routes = routes && a.dataOnly[e]
	}
	if !routes {
		return false
	}
	a.dataNode[n] = true
	for _, e := range a.edges {
		if a.m.model.Ref(e, "target") == n {
			a.dataOnly[e] = true
		}
	}
	return true
}

// linkEdges records the successions between nodes: every eligible edge into
// succ, the first edge between two nodes also into next and prev.
func (a *activity) linkEdges(control map[[2]*sysmlv1.Element]bool) {
	linked := map[[2]*sysmlv1.Element]bool{}
	for _, e := range a.edges {
		src, tgt := a.m.model.Ref(e, "source"), a.m.model.Ref(e, "target")
		if src == nil || tgt == nil {
			continue
		}
		from, to := ownerNode(src), ownerNode(tgt)
		if nodeKind(from) == nodeParam || nodeKind(to) == nodeParam || from == to {
			// A parameter is there from the start, not a step of the flow.
			continue
		}
		if a.dataOnly[e] {
			continue
		}
		pair := [2]*sysmlv1.Element{from, to}
		if e.Type != "ControlFlow" && !a.guardedFlow(e) && (control[pair] || linked[pair]) {
			continue
		}
		a.succ[from] = append(a.succ[from], e)
		if !linked[pair] {
			linked[pair] = true
			a.next[from] = append(a.next[from], to)
			a.prev[to] = append(a.prev[to], from)
		}
	}
}

// fedAcross marks the pins of a structured node's actions that an object flow
// owned outside the node leads to.
func (a *activity) fedAcross() {
	if !isStructured(a.act) {
		return
	}
	for cur := a.act.Parent; cur != nil; cur = cur.Parent {
		for _, e := range cur.Owned("edge") {
			tgt := a.m.model.Ref(e, "target")
			if e.Type == "ObjectFlow" && tgt != nil && ownerNode(tgt).Parent == a.act {
				a.fed[tgt] = true
			}
		}
		if cur.Type == "Activity" {
			return
		}
	}
}

// resolveData follows each object flow back through control and buffer nodes
// to the pin or parameter node its value comes from, `this` for a ReadSelfAction.
func (a *activity) resolveData() {
	into := map[*sysmlv1.Element][]*sysmlv1.Element{}
	for _, e := range a.edges {
		if e.Type != "ObjectFlow" {
			continue
		}
		src, tgt := a.m.model.Ref(e, "source"), a.m.model.Ref(e, "target")
		if src != nil && tgt != nil {
			into[tgt] = append(into[tgt], src)
			a.fed[tgt] = true
		}
	}
	a.fedAcross()
	var trace func(e *sysmlv1.Element, seen map[*sysmlv1.Element]bool) []*sysmlv1.Element
	trace = func(e *sysmlv1.Element, seen map[*sysmlv1.Element]bool) []*sysmlv1.Element {
		if seen[e] {
			return nil
		}
		seen[e] = true
		switch nodeKind(e) {
		case nodePin, nodeParam:
			return []*sysmlv1.Element{e}
		}
		var out []*sysmlv1.Element
		for _, s := range into[e] {
			out = append(out, trace(s, seen)...)
		}
		return out
	}
	for _, e := range a.edges {
		if e.Type != "ObjectFlow" {
			continue
		}
		src, tgt := a.m.model.Ref(e, "source"), a.m.model.Ref(e, "target")
		if src == nil || tgt == nil || nodeKind(tgt) != nodePin && nodeKind(tgt) != nodeParam && tgt.Type != "DecisionNode" {
			continue
		}
		for _, s := range trace(src, map[*sysmlv1.Element]bool{}) {
			if s.Parent != nil && s.Parent.Type == "ReadSelfAction" {
				a.selfFed[tgt] = true
				a.edgeSelf[e] = true
				a.selfSources[e] = append(a.selfSources[e], s)
				continue
			}
			a.edgeSources[e] = append(a.edgeSources[e], s)
			a.carriers[[2]*sysmlv1.Element{s, tgt}] = append(a.carriers[[2]*sysmlv1.Element{s, tgt}], e)
			if !slices.Contains(a.sources[tgt], s) {
				a.sources[tgt] = append(a.sources[tgt], s)
			}
		}
	}
}

// entries names n and what leads into it: a join when several edges do (a merge
// into a final or a sink, which one token ends), a wait when a duration bounds it.
func (a *activity) entries(n *sysmlv1.Element) {
	name := "done"
	if nodeKind(n) != nodeFlowFinal && !a.sink[n] {
		name = writeName(a.name(n, baseName(n)))
	}
	if a.starved[n] != nil || a.handlers[n] != nil {
		a.entry[n] = name
		return
	}
	if delay, ok := a.waitFor(n); ok {
		w := writeName(a.fresh("wait"))
		a.waits[n] = waitNode{w, delay}
		name = w
	}
	if s, ok := a.before[n]; ok {
		name = s.name
	}
	switch {
	case a.orderedPrev(n) <= 1:
	case nodeKind(n) == nodeFinal || nodeKind(n) == nodeFlowFinal || a.sink[n]:
		m := writeName(a.fresh("merge"))
		a.merges[n] = m
		name = m
	case n.Type == "JoinNode" || n.Type == "MergeNode":
	default:
		j := writeName(a.fresh("join"))
		a.joins[n] = j
		name = j
	}
	a.entry[n] = name
}

// entered reports whether any edge leads to n.
func (a *activity) entered(n *sysmlv1.Element) bool {
	for _, e := range a.edges {
		if a.m.model.Ref(e, "target") == n {
			return true
		}
	}
	return false
}

// endpointIn names what a succession into n leads to: done for a flow final or
// a sink, which end the token, and "" for a node nothing may lead to.
func (a *activity) endpointIn(n *sysmlv1.Element) string {
	switch k := nodeKind(n); {
	case k == nodeFlowFinal || a.sink[n]:
		if e, ok := a.entry[n]; ok {
			return e
		}
		return "done"
	case k == nodeInitial || k == nodeParam || k == nodePin || a.starved[n] != nil || a.handlers[n] != nil:
		return ""
	}
	return a.entry[n]
}

// startTargets lists the nodes start successions lead to: the initial nodes'
// targets, then every node no edge leads to (a starved one or an exception
// handler's body only marked, never a target). seen marks either.
func (a *activity) startTargets() (targets []*sysmlv1.Element, seen map[*sysmlv1.Element]bool) {
	seen = map[*sysmlv1.Element]bool{}
	for _, n := range a.nodes {
		if nodeKind(n) != nodeInitial {
			continue
		}
		for _, t := range a.next[n] {
			if !seen[t] {
				seen[t] = true
				targets = append(targets, t)
			}
		}
	}
	for _, n := range a.nodes {
		k := nodeKind(n)
		if k != nodeAction && k != nodeControl && k != nodeBuffer || len(a.prev[n]) > 0 || seen[n] || a.dataNode[n] || a.sink[n] {
			continue
		}
		if k == nodeControl && n.Type != "ForkNode" {
			// A join or merge nothing leads to would never fire.
			continue
		}
		if a.starved[n] == nil && a.handlers[n] == nil {
			targets = append(targets, n)
			a.m.add(n, Mapped, "", "no edge leads to the node, so it starts with the activity")
		}
		seen[n] = true
	}
	return targets, seen
}

// unwritableEdge reports an edge into a node no succession may lead to.
func (a *activity) unwritableEdge(e *sysmlv1.Element) {
	a.m.unmapped(e, "the edge leads to "+describe(ownerNode(a.m.model.Ref(e, "target")))+", "+a.unwritableTarget(e))
}

// unwritableTarget says why no succession may lead to an edge's target.
func (a *activity) unwritableTarget(e *sysmlv1.Element) string {
	n := ownerNode(a.m.model.Ref(e, "target"))
	switch {
	case n.IsProxy():
		return "which another document defines"
	case nodeKind(n) == nodeInitial:
		return "an initial node, which nothing may lead to"
	case a.starved[n] != nil:
		return "which never fires: no value reaches its input pin " + describe(a.starved[n])
	case a.handlers[n] != nil:
		return "the handler body of " + describe(a.handlers[n][0]) + ", which v1 starts only on an exception"
	case a.entry[n] == "":
		return "which is not a node of the activity"
	}
	return "which no succession may lead to"
}

// startSuccessions writes the successions from start to the initial nodes' targets
// and to every node no edge leads to, forked when several, after the initial
// nodes' clock stamps and the activity's wait.
func (a *activity) startSuccessions() {
	targets, _ := a.startTargets()
	from := a.startPrologue()
	if len(targets) > 1 {
		f := a.fresh("fork")
		a.m.w.line(firstKw + from + thenKw + writeName(f) + ";")
		a.m.w.line("fork " + writeName(f) + ";")
		a.madeUp(writeName(f))
		a.made(a.def, writeName(f), "start")
		from = writeName(f)
	}
	for _, t := range targets {
		if to := a.endpointIn(t); to != "" {
			a.succession(a.initialEdges(t), from, "", to, ";")
		}
	}
	a.checkInitialSuccessions()
}

// initialEdges lists the initial nodes' edges into t, which one succession
// from start stands for.
func (a *activity) initialEdges(t *sysmlv1.Element) []*sysmlv1.Element {
	var edges []*sysmlv1.Element
	for _, n := range a.nodes {
		if nodeKind(n) != nodeInitial {
			continue
		}
		for _, e := range a.succ[n] {
			if ownerNode(a.m.model.Ref(e, "target")) == t {
				edges = append(edges, e)
			}
		}
	}
	return edges
}

// succession writes the succession the edges travel, from from to to under guard and
// trailed by tail; named, `succession 'from to to' first from then to;`, if a diagram shows one.
func (a *activity) succession(edges []*sysmlv1.Element, from, guard, to, tail string) {
	line := firstKw + from + guard + thenKw + to + tail
	name := ""
	for _, e := range edges {
		if name = a.edgeFresh(e, spoken(from)+" to "+spoken(to)); name != "" {
			line = "succession " + writeName(name) + " " + line
			a.m.madeUp(e, writeName(name))
			break
		}
	}
	a.m.w.line(line)
	for _, e := range edges {
		a.named[e] = a.named[e] || name != ""
		a.m.wroteEdgeEnding(e, a.def, "succession", name, a.standIns[from] || a.standIns[to])
	}
}

// startPrologue writes what precedes the targets: the kept action, the initial
// nodes' clock stamps and the activity's wait, returning the name they leave from.
func (a *activity) startPrologue() string {
	from := "start"
	if a.keeping != "" {
		name := a.fresh("keep")
		a.m.w.line("first start then " + writeName(name) + ";")
		a.m.w.block(actionKw+writeName(name), func() { a.m.w.line(a.keeping) })
		a.madeUp(writeName(name))
		from = writeName(name)
	}
	for _, n := range a.nodes {
		if s, ok := a.before[n]; ok && nodeKind(n) == nodeInitial {
			a.m.w.line(firstKw + from + thenKw + s.name + ";")
			a.m.w.block(actionKw+s.name, func() { a.m.w.lines(s.lines) })
			a.madeUp(s.name)
			from = s.name
		}
	}
	if w, ok := a.waitFor(a.act); ok {
		name := a.fresh("wait")
		a.m.w.line(firstKw + from + thenKw + writeName(name) + ";")
		a.m.w.line(actionKw + writeName(name) + " accept after " + w + ";")
		a.madeUp(writeName(name))
		from = writeName(name)
	}
	return from
}

// checkInitialSuccessions reports an initial node's edge whose target no
// succession may lead to.
func (a *activity) checkInitialSuccessions() {
	for _, n := range a.nodes {
		if nodeKind(n) != nodeInitial {
			continue
		}
		for _, e := range a.succ[n] {
			if a.endpointIn(ownerNode(a.m.model.Ref(e, "target"))) == "" {
				a.unwritableEdge(e)
			}
		}
	}
}

func optionalPin(pin *sysmlv1.Element) bool {
	lv := firstOwned(pin, "lowerValue")
	return lv != nil && boundValue(lv) == "0"
}

// starvedPin returns an input pin of n that must hold a value for n to fire but
// that nothing fills: no object flow feeds it, its flows trace to no producer, or
// only parameters taking no value do, and it is no value pin; nil when all are served.
func (a *activity) starvedPin(n *sysmlv1.Element) *sysmlv1.Element {
	for _, pin := range inputPins(n) {
		switch {
		case nodeKind(pin) != nodePin, pin.Type == "ActionInputPin", a.selfFed[pin]:
			continue
		case pin.Type == "ValuePin" && firstOwned(pin, "value") != nil:
			continue
		case a.computed[pin] != "":
			continue
		case len(a.sources[pin]) > 0 && !a.unvaluedSources(pin):
			continue
		}
		if optionalPin(pin) {
			continue
		}
		return pin
	}
	return nil
}

// unvaluedSources reports whether what flows into a pin is known to carry no
// value: every producer is a parameter node whose parameter takes none.
func (a *activity) unvaluedSources(pin *sysmlv1.Element) bool {
	srcs := a.sources[pin]
	if len(srcs) == 0 {
		return false
	}
	for _, s := range srcs {
		if nodeKind(s) != nodeParam || !a.m.unvalued[a.m.model.Ref(s, "parameter")] {
			return false
		}
	}
	return true
}

// starvation notes on an action that never fires why, and that no succession
// reaches or leaves it; its edges are reported as they are met.
func (a *activity) starvation(n *sysmlv1.Element) {
	pin := a.starved[n]
	why := "no object flow feeds it and it holds no value"
	switch {
	case a.fed[pin] && len(a.sources[pin]) == 0:
		why = "the object flows into it trace to no pin or parameter that produces a value"
	case a.fed[pin]:
		why = "only parameters taking no value flow into it"
	}
	a.m.add(n, Approximated, "", "the action never fires: its input pin "+describe(pin)+" must hold a value, but "+why+"; no succession leads to it or leaves it, where v1 would wait on it forever, and it is written as a reference action usage, which the activity does not perform")
}

// handled diagnoses the exception handlers whose body n is, next to n: UML runs
// the body only when the protected node raises a matching exception, which SysML
// v2 has no form for, so the body is written referential and nothing starts it.
func (a *activity) handled(n *sysmlv1.Element) {
	hs := a.handlers[n]
	if hs == nil {
		return
	}
	for _, h := range hs {
		a.m.unmapped(h, handlerNote(a.m, h, n))
		if pin := a.m.model.Ref(h, "exceptionInput"); pin != nil {
			a.m.add(pin, Unmapped, "", "the exception input of "+describe(h)+": v2 has no exception to hold")
		}
	}
	a.m.add(n, Approximated, "", "the handler body of "+describe(hs[0])+": written as a reference action usage, which the activity does not perform, since v1 runs it only on an exception; no succession leads to it")
}

// handlerNote words why handler h, whose body is body, is not migrated.
func handlerNote(m *migration, h, body *sysmlv1.Element) string {
	note := "SysML v2 has no exception handler: UML runs the handler body " + describe(body) + " only when its protected node "
	if p := h.Parent; p != nil {
		note += describe(p) + " "
	}
	note += "raises a matching exception"
	var types []string
	for _, t := range m.model.Refs(h, "exceptionType") {
		types = append(types, describe(t))
	}
	if len(types) == 0 {
		return note + "; no exception type: catches nothing in UML"
	}
	return note + " of type " + strings.Join(types, ", ") + "; the body is written as a reference action usage the activity does not perform"
}

// waitFor writes the delay a duration constraint on e stands for: a fixed
// delay for a point interval and a uniform draw over the interval otherwise.
func (a *activity) waitFor(e *sysmlv1.Element) (string, bool) {
	dcs := a.m.bounded[e]
	if len(dcs) == 0 {
		return "", false
	}
	for _, other := range dcs[1:] {
		a.m.add(other, Unmapped, "", "a second duration constraint on "+describe(e)+"; only "+describe(dcs[0])+" is written as its wait")
	}
	w := a.m.waitOf(e)
	switch {
	case w.ok:
		a.m.add(w.dc, Approximated, a.m.v2Name(a.def), w.note)
		return w.expr, true
	case w.noInterval:
		a.m.unmapped(w.dc, w.why)
	default:
		a.unmappedWait(w.dc, e, w.why)
	}
	return "", false
}

// wait is what the duration constraint dc on an element is written as: the
// delay before the element in seconds with the note on it when ok, else why
// none is written — the constraint has no interval, or its bounds admit no one wait.
type wait struct {
	dc         *sysmlv1.Element
	expr, note string
	why        string
	ok         bool
	noInterval bool
}

// waitOf decides the wait the first duration constraint on e is written as; a
// zero wait when e has none. The decision is shared by the writer and by the
// search for the clock waits of a behavior performed at an instant.
func (m *migration) waitOf(e *sysmlv1.Element) wait {
	dcs := m.bounded[e]
	if len(dcs) == 0 {
		return wait{}
	}
	dc := dcs[0]
	spec := firstOwned(dc, "specification")
	if spec == nil || spec.Type != "DurationInterval" && spec.Type != "Interval" {
		return wait{dc: dc, why: "the duration constraint has no interval", noInterval: true}
	}
	lo, lok, lnote := m.durationExpr(m.model.Ref(spec, "min"), e)
	hi, hok, hnote := m.durationExpr(m.model.Ref(spec, "max"), e)
	if bound, bnote, ok := m.singleValue(spec, lo, lok, hok); ok {
		return wait{dc: dc, expr: inSeconds(bound), note: joinNotes(bnote, "so the wait is a fixed "+bound+" s before "+describe(e)), ok: true}
	}
	if !lok || !hok {
		return wait{dc: dc, why: m.openInterval(spec, lo, lok, lnote, hi, hok, hnote)}
	}
	note := joinNotes(lnote, hnote)
	var expr string
	lf, lerr := strconv.ParseFloat(lo, 64)
	hf, herr := strconv.ParseFloat(hi, 64)
	switch {
	case lerr == nil && herr == nil && lf > hf:
		return wait{dc: dc, why: "the interval's min " + lo + " exceeds its max " + hi}
	case lo == hi:
		expr = lo
		note = joinNotes(note, "written as a fixed wait of "+lo+" s before "+describe(e))
	case m.strict && (lerr != nil || herr != nil):
		return wait{dc: dc, why: noStrictDraw(lo, hi)}
	case m.strict:
		expr = computedLiteral((lf + hf) / 2)
		note = joinNotes(note, "written as a fixed wait of "+expr+" s, the midpoint of ["+lo+", "+hi+"], before "+describe(e)+strictMidpointWhy)
	default:
		expr = "RandomFunctions::uniform(" + lo + ", " + hi + ")"
		note = joinNotes(note, "written as a wait drawn uniformly over ["+lo+", "+hi+"] s before "+describe(e)+"; a tool's fixed min or max mode is a run setting, not the model's")
	}
	return wait{dc: dc, expr: inSeconds(expr), note: note, ok: true}
}

func (a *activity) unmappedWait(dc, e *sysmlv1.Element, note string) {
	a.m.w.lines(commentLines("duration constraint on " + describe(e) + " not migrated — " + note))
	a.m.add(dc, Unmapped, "", note)
}

// successions writes the successions out of n: through a fork when an
// ordinary node has several, guarded and weighted out of a decision.
func (a *activity) successions(n *sysmlv1.Element) {
	if a.starved[n] != nil {
		if n.Type == "DecisionNode" {
			a.m.writeComments(n, false)
		}
		a.starvation(n)
		for _, e := range a.succ[n] {
			a.m.add(e, Unmapped, "", "the edge leaves "+describe(n)+", which never fires, so no token travels it")
		}
		return
	}
	if a.handlers[n] != nil {
		for _, e := range a.succ[n] {
			a.m.add(e, Unmapped, "", "the edge leaves "+describe(n)+", the handler body of "+describe(a.handlers[n][0])+", which the activity does not perform, so no token travels it")
		}
		return
	}
	from := writeName(a.name(n, baseName(n)))
	if s, ok := a.after[n]; ok {
		a.m.w.line(firstKw + from + thenKw + s.name + ";")
		a.m.w.block(actionKw+s.name, func() { a.m.w.lines(s.lines) })
		a.madeUp(s.name)
		from = s.name
	}
	if end, ok := a.raised[n]; ok {
		for _, e := range a.succ[n] {
			a.m.add(e, Unmapped, "", "the action raises an exception, so no token leaves it")
		}
		a.m.w.line(firstKw + from + thenKw + end + ";")
		return
	}
	var outs []*sysmlv1.Element
	entry := map[*sysmlv1.Element]string{}
	for _, e := range a.succ[n] {
		if a.handlers[ownerNode(a.m.model.Ref(e, "target"))] != nil {
			a.unwritableEdge(e) // no token travels into a handler body, so no fork carries the edge
			continue
		}
		if a.successionFlow(e) {
			if entry[e] = a.flowEntry(ownerNode(a.m.model.Ref(e, "target"))); entry[e] == "" {
				continue
			}
		}
		outs = append(outs, e)
	}
	if len(outs) > 1 && n.Type != "ForkNode" && n.Type != "DecisionNode" {
		f := a.fresh("fork")
		a.m.w.line(firstKw + from + thenKw + writeName(f) + ";")
		a.m.w.line("fork " + writeName(f) + ";")
		a.madeUp(writeName(f))
		a.made(n, writeName(f), "fork")
		from = writeName(f)
		a.m.downgrade(n, "several edges leave the node, which a fork "+f+" carries")
	}
	if n.Type == "DecisionNode" {
		a.decisionSuccessions(n, from, outs)
		return
	}
	for _, e := range outs {
		to := entry[e]
		if to == "" {
			to = a.endpointIn(ownerNode(a.m.model.Ref(e, "target")))
		}
		if to == "" {
			a.unwritableEdge(e)
			continue
		}
		g := a.guard(e, "")
		a.m.w.lines(g.comment)
		a.succession([]*sysmlv1.Element{e}, from, g.expr, to, ";")
		if g.ok {
			a.m.add(e, Mapped, a.m.edgeTarget(e), "")
		}
	}
}

// decisionSuccessions writes a decision's branches: guarded where the guard is a
// v2 expression, else for an else guard, weighted where one carries a «Probability».
func (a *activity) decisionSuccessions(n *sysmlv1.Element, from string, outs []*sysmlv1.Element) {
	if in := a.m.model.Ref(n, "decisionInput"); in != nil {
		a.m.downgrade(n, "the decision input behavior "+qualifiedName(in)+" is not run; the guards read the features they name")
	}
	input := a.decisionInput(n)
	tos := make([]string, len(outs))
	for i, e := range outs {
		tos[i] = a.endpointIn(ownerNode(a.m.model.Ref(e, "target")))
	}
	weights := a.probabilities(outs, tos)
	guards := make([]guardText, len(outs))
	unconditional, elseAt := 0, -1
	for i, e := range outs {
		if tos[i] == "" {
			continue
		}
		if weights == nil && a.isElse(e) {
			if elseAt < 0 {
				elseAt = i
			} else {
				a.m.add(e, Approximated, "", "a second else branch is written unguarded")
			}
			unconditional++
			continue
		}
		guards[i] = a.guard(e, input)
		if guards[i].expr == "" {
			unconditional++
		}
	}
	if weights == nil && unconditional > 1 {
		weights = a.arbitraryChoice(n, outs, tos, guards, elseAt)
		elseAt = -1
	}
	if elseAt >= 0 {
		// A target succession of the member before it: right after the decide,
		// before the comments and named successions.
		a.m.w.line("else " + tos[elseAt] + ";")
		a.m.wroteNoMember(outs[elseAt])
		a.m.add(outs[elseAt], Mapped, "", "")
	}
	a.m.writeComments(n, false)
	for i, e := range outs {
		to := tos[i]
		if to == "" {
			a.unwritableEdge(e)
			continue
		}
		if i == elseAt {
			continue
		}
		a.m.w.lines(guards[i].comment)
		tail := ";"
		verdict, note := Mapped, ""
		switch {
		case weights == nil:
		case a.m.strict:
			tail = "; // probability " + weights[i]
			verdict, note = Approximated, "its probability "+weights[i]+" is written as a comment: a strict migration names no OpenSysML library, and Stochastic::Probability is one"
		default:
			tail = " { @Stochastic::Probability { p = " + weights[i] + "; } }"
		}
		a.succession([]*sysmlv1.Element{e}, from, guards[i].expr, to, tail)
		switch {
		case guards[i].ok:
			a.m.add(e, verdict, a.m.edgeTarget(e), note)
		case note != "":
			a.m.note(e, note)
		}
	}
}

// strictMidpointWhy and noStrictDraw say why a strict migration writes a wait
// over an interval as its midpoint, or cannot.
const strictMidpointWhy = ": a strict migration names no OpenSysML library, and a draw over the interval is RandomFunctions::uniform"

func noStrictDraw(lo, hi string) string {
	return "a wait drawn over [" + lo + ", " + hi + "] is RandomFunctions::uniform, an OpenSysML library a strict migration does not name, and the bounds are no literal numbers to take the midpoint of"
}

// arbitraryChoice weights the unconditional branches of a decision equally, since
// UML leaves the branch taken among several true guards unspecified.
func (a *activity) arbitraryChoice(n *sysmlv1.Element, outs []*sysmlv1.Element, tos []string, guards []guardText, elseAt int) []string {
	written := 0
	for _, to := range tos {
		if to != "" {
			written++
		}
	}
	share := computedLiteral(1 / float64(written))
	weights := make([]string, len(outs))
	var dropped []string
	for i, e := range outs {
		weights[i] = share
		if tos[i] != "" && guards[i].expr == "" && !guards[i].ok {
			dropped = append(dropped, describe(e))
		}
	}
	note := "several branches leave the decision unconditionally, so one is drawn at random with the model seed: each branch is weighted " + share
	if len(dropped) > 0 {
		note += "; the guards of " + strings.Join(dropped, ", ") + " were not migrated"
	}
	a.m.downgrade(n, note)
	if elseAt >= 0 {
		a.m.add(outs[elseAt], Approximated, "", "the else branch competes equally with the other unconditional branches, since the guards it stands beside were not all migrated")
	}
	return weights
}

// guardText is a guard as written on an edge: expr is ` if <expr>` or "", comment
// keeps a guard that was not migrated, and ok is false when the edge is approximated.
type guardText struct {
	expr    string
	comment []string
	ok      bool
}

// isElse reports whether an edge's guard is the else guard.
func (a *activity) isElse(e *sysmlv1.Element) bool {
	g := firstOwned(e, "guard")
	if g == nil {
		return false
	}
	switch g.Type {
	case "OpaqueExpression":
		body, _ := opaqueBody(g)
		return strings.TrimSpace(body) == "else"
	case "LiteralString":
		return strings.TrimSpace(g.Attrs["value"]) == "else"
	case "Expression":
		return len(g.Owned("operand")) == 0 &&
			strings.EqualFold(strings.TrimSpace(g.Attrs["symbol"]), "else")
	}
	return false
}

// decisionInput writes the value the object flow into a decision node
// carries, which its guards are compared with; "" when nothing names it.
func (a *activity) decisionInput(n *sysmlv1.Element) string {
	if a.selfFed[n] {
		a.markSelf()
		return a.self()
	}
	if srcs := a.sources[n]; len(srcs) == 1 {
		if ref, ok := a.pinRef(srcs[0]); ok {
			return ref
		}
	}
	return ""
}

// guard reads an edge's guard as ` if <expr>`, comparing a bare value with the
// decision's input; a guard with no v2 form is kept as a comment. Names in an
// opaque guard resolve from the edge: its swimlane's object first, then the activity.
func (a *activity) guard(e *sysmlv1.Element, input string) guardText {
	g := firstOwned(e, "guard")
	if g == nil {
		return guardText{ok: true}
	}
	if g.Type == "LiteralBoolean" && (g.Attrs["value"] == "true" || g.Attrs["value"] == "") {
		return guardText{ok: true}
	}
	unguarded := func(note string) guardText {
		a.m.add(e, Approximated, "", "the guard ["+describeValue(g)+"] is kept as a comment and the edge written unguarded: "+note)
		return guardText{comment: commentLines("guard not migrated: [" + describeValue(g) + "] — " + note)}
	}
	var expr, note string
	var ok bool
	if g.Type == "OpaqueExpression" {
		body, lang := opaqueBody(g)
		expr, ok, note = a.m.behaviorExprAs(body, lang, e, oneOf("Boolean", "the guard tests"))
	} else {
		expr, ok, note = a.m.behaviorValue(g, e)
	}
	if !ok {
		return unguarded(note)
	}
	if note != "" {
		a.m.add(e, Approximated, "", note)
	}
	if guardIsValue(g) {
		if input == "" {
			return unguarded("the guard is a value, and no object flow into the decision names what to compare it with")
		}
		return guardText{expr: " if " + input + " == " + expr, ok: true}
	}
	if expr == "true" {
		return guardText{ok: true}
	}
	return guardText{expr: " if " + expr, ok: true}
}

// guardIsValue reports whether a guard is a value the decision's input is
// compared with, rather than a condition of its own.
func guardIsValue(g *sysmlv1.Element) bool {
	switch g.Type {
	case "InstanceValue", "LiteralInteger", "LiteralReal", "LiteralString", "LiteralUnlimitedNatural":
		return true
	}
	return false
}

// probability is the SysML profile's «Probability» applied to e, or nil: only it
// weights the edge; a same-named stereotype from another profile carries no weight.
func probability(e *sysmlv1.Element) *sysmlv1.Stereotype {
	return stereo(e, "Probability")
}

// foreignProbabilities notes each «Probability» on e that neither is SysML's
// nor specializes it, whose probability is not read.
func (a *activity) foreignProbabilities(e *sysmlv1.Element) {
	for _, s := range e.Stereotypes {
		if s.Name == "Probability" && !appliesStandard(s, "Probability") {
			a.m.add(e, Approximated, "", "«Probability» from "+s.Namespace+" is not the SysML profile's; its probability is not read")
		}
	}
}

// probabilities weights each branch of a decision carrying a «Probability»: a
// number is constant, non-strict properties are references the run reads, and
// unmarked branches share the remainder to 1; nil when none has a value.
func (a *activity) probabilities(outs []*sysmlv1.Element, tos []string) []string {
	weights := make([]probabilityWeight, len(outs))
	var unmarked, valueless []int
	sum, marked, dynamic := 0.0, false, false
	var notes []string
	var approximations []struct {
		edge *sysmlv1.Element
		note string
	}
	for i, e := range outs {
		if tos[i] == "" {
			notes = append(notes, "the edge "+describe(e)+" leads to "+describe(ownerNode(a.m.model.Ref(e, "target")))+", "+a.unwritableTarget(e))
		}
		a.foreignProbabilities(e)
		s := probability(e)
		if s == nil {
			unmarked = append(unmarked, i)
			continue
		}
		text := strings.TrimSpace(s.Tag("probability"))
		if text == "" {
			unmarked = append(unmarked, i)
			valueless = append(valueless, i)
			continue
		}
		marked = true
		w, note := a.branchWeight(e, text)
		if note != "" {
			notes = append(notes, note)
			continue
		}
		if w.approximation != "" {
			approximations = append(approximations, struct {
				edge *sysmlv1.Element
				note string
			}{edge: e, note: w.approximation})
		}
		if w.property != nil {
			dynamic = true
			weights[i] = w
			continue
		}
		sum += w.value
		weights[i] = w
	}
	if !marked {
		for _, i := range valueless {
			a.m.add(outs[i], Approximated, "", "the «Probability» on the edge has no value, and no branch of the decision has one, so the guards decide")
		}
		return nil
	}
	remainder := 1 - sum
	switch {
	case len(notes) > 0:
	case dynamic:
	case len(unmarked) > 0 && remainder < -probabilityTolerance:
		notes = append(notes, "the probabilities out of the decision sum to "+computedLiteral(sum)+", leaving nothing for the "+strconv.Itoa(len(unmarked))+" branch(es) without one")
	case len(unmarked) == 0 && sum <= 0:
		notes = append(notes, "the probabilities out of the decision sum to 0")
	}
	if len(notes) > 0 {
		note := "no «Probability» is written on the decision's branches: " + strings.Join(notes, "; ")
		for _, e := range outs {
			if probability(e) != nil {
				a.m.add(e, Approximated, "", note)
			}
		}
		return nil
	}
	exprs := a.weightExprs(outs, weights, unmarked, sum, dynamic)
	for _, approximation := range approximations {
		a.m.add(approximation.edge, Approximated, "", approximation.note)
	}
	return exprs
}

// branchWeight reads the «Probability» text of one marked edge: the weight it is
// weighted with, or the note why none is read.
func (a *activity) branchWeight(e *sysmlv1.Element, text string) (w probabilityWeight, note string) {
	w, reason := a.probability(text)
	if reason != "" {
		return w, "the probability " + strconv.Quote(text) + " on " + describe(e) + " " + reason
	}
	if w.property == nil && (w.value < 0 || w.value > 1) {
		return w, "the probability " + w.expr + " on " + describe(e) + " is not between 0 and 1"
	}
	return w, ""
}

// weightExprs writes each branch's weight expression: unmarked branches share
// what the marked leave of 1, a constant sum other than 1 scales the constants.
func (a *activity) weightExprs(outs []*sysmlv1.Element, weights []probabilityWeight, unmarked []int, sum float64, dynamic bool) []string {
	remainder := 1 - sum
	switch {
	case len(unmarked) > 0 && dynamic:
		share := a.dynamicRemainder(weights, len(unmarked))
		for _, i := range unmarked {
			weights[i] = probabilityWeight{expr: share}
			a.m.add(outs[i], Approximated, "", unmarkedNote(outs[i])+": it is weighted "+share+", its share of what the marked branches leave of 1, read when the decision is reached")
		}
	case len(unmarked) > 0:
		share := math.Max(remainder, 0) / float64(len(unmarked))
		for _, i := range unmarked {
			weights[i] = probabilityWeight{expr: computedLiteral(share), value: share}
			a.m.add(outs[i], Approximated, "", unmarkedNote(outs[i])+": it is weighted "+computedLiteral(share)+", its share of what the marked branches leave of 1")
		}
	case !dynamic && math.Abs(remainder) > probabilityTolerance:
		for i, e := range outs {
			weights[i] = probabilityWeight{expr: computedLiteral(weights[i].value / sum), value: weights[i].value / sum}
			a.m.add(e, Approximated, "", "the probabilities out of the decision sum to "+computedLiteral(sum)+", not 1: each is scaled by the sum")
		}
	}
	exprs := make([]string, len(outs))
	for i, w := range weights {
		exprs[i] = w.expr
		if w.property != nil {
			a.m.add(outs[i], Mapped, "", "the probability reads the property "+a.m.nameOf(w.property)+" of the object performing the action, so a run checks it lies in [0, 1] and the branches sum to 1 when the decision is reached")
		}
	}
	return exprs
}

// unmarkedNote says why an edge has no probability of its own: it carries no
// «Probability», or one whose tag holds no value.
func unmarkedNote(e *sysmlv1.Element) string {
	if probability(e) != nil {
		return "the «Probability» on the edge has no value, so it is weighted as one carrying none"
	}
	return "the edge carries no «Probability»"
}

// probabilityWeight is the weight of one branch: the v2 expression written for
// it, and the number it is when it is a constant, or the property it reads.
type probabilityWeight struct {
	expr          string
	value         float64
	property      *sysmlv1.Element
	approximation string
}

// dynamicRemainder writes what the marked branches, one of them a reference,
// leave of 1 for each of n unmarked ones.
func (a *activity) dynamicRemainder(weights []probabilityWeight, n int) string {
	var terms []string
	for _, w := range weights {
		if w.expr != "" {
			terms = append(terms, w.expr)
		}
	}
	share := "1.0 - " + terms[0]
	if len(terms) > 1 {
		share = "1.0 - (" + strings.Join(terms, " + ") + ")"
	}
	if n > 1 {
		share = "(" + share + ") / " + realLiteral(float64(n))
	}
	return share
}

// probabilityTolerance is how far probabilities out of one decision may sum
// from 1 and still be written as they are.
const probabilityTolerance = 1e-6

// probability reads a probability tag: a number, or a visible numeric property;
// strict migration uses a finite literal default instead of a property reference.
func (a *activity) probability(text string) (probabilityWeight, string) {
	text = strings.TrimSpace(text)
	if v, ok := finiteNumber(text); ok {
		f, _ := strconv.ParseFloat(text, 64)
		return probabilityWeight{expr: v, value: f}, ""
	}
	visible, hidden := a.m.visibleFrom(a.act)
	p := visible[text]
	if p == nil {
		if t := a.m.model.Lookup(text); t != nil && !t.IsProxy() {
			if t.Type != "Property" {
				return probabilityWeight{}, "names " + describe(t) + ", a " + t.Type + " rather than a property"
			}
			if visible[a.m.nameOf(t)] != t {
				return probabilityWeight{}, namesProp + qualifiedName(t) + ", which is not visible from the activity"
			}
			p = t
		} else if h := hidden[text]; h != nil {
			return probabilityWeight{}, "names the private property " + qualifiedName(h) + ", which the activity's context does not inherit"
		} else {
			return probabilityWeight{}, "is neither a number nor the name of a property visible from the activity"
		}
	}
	if p.Type != "Property" {
		return probabilityWeight{}, "names " + describe(p) + ", a " + p.Type + " rather than a property"
	}
	if t := a.m.model.Ref(p, "type"); !numericScalar[a.m.scalarBase(t)] {
		typed := "has no type"
		if t != nil {
			typed = "is typed by " + describe(t)
		}
		return probabilityWeight{}, namesProp + qualifiedName(p) + ", which " + typed + ", not a number"
	}
	if mult, _ := a.m.multiplicity(p); mult != "" {
		return probabilityWeight{}, namesProp + qualifiedName(p) + ", which holds " + mult + " values, not one number"
	}
	if a.m.strict {
		return a.defaultWeight(p, "under strict the probability is written as ", ", since a metadata value must be model-level evaluable",
			"a strict migration writes only model-level evaluable metadata values and ")
	}
	holder, why := a.m.propertyHolder(p, a.selfType(), "this")
	if holder == "" {
		if why == "" {
			why = a.noHolder(p)
		}
		return a.defaultWeight(p, "the probability is written as ", ", since "+why, why+", so only its default can be written, and ")
	}
	read := a.on(a.self()+strings.TrimPrefix(holder, "this"), writeName(a.m.nameOf(p)))
	return probabilityWeight{expr: a.unshadowed(read), property: p}, ""
}

// noHolder says why no object the activity acts on holds the property p.
func (a *activity) noHolder(p *sysmlv1.Element) string {
	if t := a.selfType(); t != nil {
		return "the action acts on a " + qualifiedName(t) + ", which neither holds " + qualifiedName(p) + " nor has one part that does"
	}
	return "the action acts on no object that holds " + qualifiedName(p)
}

// defaultWeight weights a branch by the finite numeric default of the property
// p its «Probability» names, when the value cannot be read from p at run time:
// written says how the weight is written, why concludes the note, and refused
// opens the reason when p has no such default.
func (a *activity) defaultWeight(p *sysmlv1.Element, written, why, refused string) (probabilityWeight, string) {
	defaults := p.Owned("defaultValue")
	if len(defaults) == 1 {
		switch defaults[0].Type {
		case "LiteralReal", "LiteralInteger", "LiteralUnlimitedNatural":
			_, value, reason := literalNumber(defaults[0])
			if reason == "" {
				return probabilityWeight{
					expr:  computedLiteral(value),
					value: value,
					approximation: written + computedLiteral(value) + ", the default of property " + qualifiedName(p) + why +
						"; a run no longer reads the property, so an object whose value differs is still weighted by the default",
				}, ""
			}
		}
	}
	return probabilityWeight{}, "names the property " + qualifiedName(p) +
		", whose value a run reads when the decision is reached; " + refused +
		qualifiedName(p) + " has no finite numeric literal default"
}

// finiteNumber reads text as a finite number written as a v2 real literal.
func finiteNumber(text string) (string, bool) {
	f, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return "", false
	}
	return realLiteral(f), true
}

// declare writes a node's declaration, after what leads into it.
func (a *activity) declare(n *sysmlv1.Element) {
	name := writeName(a.name(n, baseName(n)))
	a.leadIn(n, name)
	a.handled(n)
	a.declareNode(n, name)
	a.m.madeUp(n, name)
	a.m.declared[n] = true
}

// leadIn writes what a token passes on its way into n, named into: its wait,
// the stamp before it, and the join or merge gathering several edges.
func (a *activity) leadIn(n *sysmlv1.Element, into string) {
	if w, ok := a.waits[n]; ok {
		a.m.w.line(actionKw + w.name + " accept after " + w.delay + ";")
		a.m.w.line(firstKw + w.name + thenKw + into + ";")
		a.madeUp(w.name)
		into = w.name
	}
	if s, ok := a.before[n]; ok {
		a.m.w.block(actionKw+s.name, func() { a.m.w.lines(s.lines) })
		a.m.w.line(firstKw + s.name + thenKw + into + ";")
		a.madeUp(s.name)
		into = s.name
	}
	if j, ok := a.joins[n]; ok {
		a.m.w.line("join " + j + ";")
		a.m.w.line(firstKw + j + thenKw + into + ";")
		a.madeUp(j)
		a.made(n, j, "join")
		a.m.add(n, Approximated, "", "several edges lead to the node, which waits for all of them through the join "+j)
	}
	if m, ok := a.merges[n]; ok {
		a.m.w.line("merge " + m + ";")
		a.m.w.line(firstKw + m + thenKw + into + ";")
		a.madeUp(m)
		a.made(n, m, "merge")
	}
}

// declareNode writes the declaration of n itself, named name. An action v1
// never fires, or runs only as an exception handler's body, is written referential:
// as a composite action usage no succession reaches it would be a subaction
// performed with the activity (Actions::subactions).
func (a *activity) declareNode(n *sysmlv1.Element, name string) {
	if a.starved[n] != nil || a.handlers[n] != nil {
		a.m.w.prefixed("ref ", actionKw, func() { a.declareKind(n, name) })
		return
	}
	a.declareKind(n, name)
}

// declareKind writes the declaration of n by its kind.
func (a *activity) declareKind(n *sysmlv1.Element, name string) {
	if verb, ok := linkActionVerbs[n.Type]; ok {
		a.linkAction(n, name, verb)
		a.m.writeComments(n, false)
		return
	}
	switch n.Type {
	case "ActivityFinalNode":
		a.m.w.line(actionKw + name + " terminate;")
		a.m.add(n, Mapped, name, "")
	case "ForkNode":
		a.m.w.block("fork "+name, func() { a.objectFeatures(n) })
		a.m.add(n, Mapped, name, "")
	case "JoinNode":
		a.m.w.block("join "+name, func() { a.objectFeatures(n) })
		a.m.add(n, Mapped, name, "")
	case "DecisionNode":
		a.m.w.line("decide " + name + ";")
		a.m.add(n, Mapped, name, "")
		return // successions writes the comments, after the else branch
	case "MergeNode":
		a.m.w.block("merge "+name, func() { a.objectFeatures(n) })
		a.m.add(n, Mapped, name, "")
	case "CentralBufferNode":
		a.m.w.line(actionKw + name + ";")
		if len(a.outs[n]) <= 1 {
			a.m.add(n, Mapped, name, "writing the flow from its source to its target behaves as the buffer does")
		} else {
			a.m.add(n, Approximated, name, bufferFanOutNote)
		}
	case "DataStoreNode":
		a.m.w.line(actionKw + name + ";")
		a.m.add(n, Approximated, name, dataStoreNote)
	case "ExpansionNode":
		a.m.w.line(actionKw + name + ";")
		a.m.add(n, Approximated, name, "an object node holds no tokens in v2: the flows through it are written from its sources to its targets")
	case "ReadVariableAction":
		a.readVariable(n, name)
	case "ClearVariableAction":
		a.clearVariable(n, name)
	case "AddVariableValueAction":
		a.addVariable(n, name)
	case "RemoveVariableValueAction":
		a.removeVariable(n, name)
	case "ReduceAction":
		a.reduceAction(n, name)
	case "RaiseExceptionAction":
		a.raiseException(n, name)
	case "CallBehaviorAction":
		a.callBehavior(n, name)
	case "CallOperationAction":
		a.callOperation(n, name)
	case "OpaqueAction":
		a.opaqueAction(n, name)
	case "ValueSpecificationAction":
		a.valueAction(n, name)
	case "ReadSelfAction":
		a.readSelf(n, name)
	case "ReadStructuralFeatureAction":
		a.readFeature(n, name)
	case "AddStructuralFeatureValueAction":
		a.writeFeature(n, name)
	case "RemoveStructuralFeatureValueAction":
		a.removeFeature(n, name)
	case "ClearStructuralFeatureAction":
		a.clearFeature(n, name)
	case "DestroyObjectAction":
		a.destroyObject(n, name)
	case "SendSignalAction":
		a.sendSignal(n, name)
	case "SendObjectAction":
		a.sendObject(n, name)
	case "StartObjectBehaviorAction", "StartClassifierBehaviorAction":
		a.startBehavior(n, name)
	case "AcceptEventAction":
		a.acceptEvent(n, name)
	case "StructuredActivityNode", "ExpansionRegion", "LoopNode", "ConditionalNode", "SequenceNode":
		a.structured(n, name)
	default:
		a.placeholder(n, name, noV2UML+n.Type, Unmapped)
	}
	a.m.writeComments(n, false)
}

// placeholder writes an action usage that keeps the node's place in the
// graph while its behavior is kept as a comment.
func (a *activity) placeholder(n *sysmlv1.Element, name, note string, v Verdict) {
	a.m.w.block(actionKw+name, func() {
		a.pins(n, nil)
		a.placeholderBody(n, name, note, v)
	})
}

// placeholderBody preserves an action's position while recording why it is not written.
func (a *activity) placeholderBody(n *sysmlv1.Element, name, note string, v Verdict) {
	a.inert[n] = true
	// A node that is not migrated takes no id from a declaration: its xmi:id gives way to one derived of it.
	a.m.placeholders[n], a.m.givesWay[n] = true, true
	a.m.w.lines(commentLines("not migrated: " + kindOf(n) + " " + describe(n) + " — " + note))
	a.m.add(n, v, name, note)
}

func (a *activity) linkAction(n *sysmlv1.Element, name, verb string) {
	a.inert[n] = true
	a.m.w.block(actionKw+name, func() { a.pins(n, nil) })
	a.m.add(n, Approximated, name, "SysML v2 has no link action: the "+n.Type+" is written as an action with its pins and does not "+verb+" the link")
}

// startBehavior writes a start of an object's behavior as a placeholder: a v2 object's
// exhibited states and performed actions start with it, and no action starts them later.
func (a *activity) startBehavior(n *sysmlv1.Element, name string) {
	a.placeholder(n, name, noV2UML+n.Type+": a v2 object's exhibited states and performed actions start when the object does, and no v2 action starts them later", Unmapped)
}

// inputPins lists the input pins of an action, arguments first; a value action's
// value is a specification, not a pin, and is left out.
func inputPins(n *sysmlv1.Element) []*sysmlv1.Element {
	ins := append(n.Owned("argument"), n.Owned("inputValue")...)
	ins = append(ins, n.Owned("object")...)
	if n.Type == "ReplyAction" {
		ins = append(ins, n.Owned("returnInformation")...)
		ins = append(ins, n.Owned("replyValue")...)
	}
	for _, v := range n.Owned("value") {
		if v.Type == "InputPin" || v.Type == "ValuePin" || v.Type == "ActionInputPin" {
			ins = append(ins, v)
		}
	}
	ins = append(ins, n.Owned("request")...)
	ins = append(ins, n.Owned("target")...)
	ins = append(ins, n.Owned("insertAt")...)
	ins = append(ins, n.Owned("removeAt")...)
	ins = append(ins, n.Owned("collection")...)
	return append(ins, n.Owned("exception")...)
}

// outputPins lists the output pins of an action, results first.
func outputPins(n *sysmlv1.Element) []*sysmlv1.Element {
	outs := append(n.Owned("result"), n.Owned("outputValue")...)
	if n.Type == "AcceptCallAction" {
		outs = append(outs, n.Owned("returnInformation")...)
	}
	return outs
}

// pins declares an untyped action usage's pins as its parameters and records how a
// flow refers to each; the pins of a usage typed by callee stand for its parameters, in order.
func (a *activity) pins(n, callee *sysmlv1.Element) {
	a.declarePins(n, inputPins(n), outputPins(n), callee)
}

// declarePins declares the given input and output pins of n; see pins.
func (a *activity) declarePins(n *sysmlv1.Element, ins, outs []*sysmlv1.Element, callee *sysmlv1.Element) {
	a.declarePinsWithValues(n, ins, outs, callee, nil)
}

// declarePinsWithValues is declarePins binding each pin in values to its expression.
func (a *activity) declarePinsWithValues(n *sysmlv1.Element, ins, outs []*sysmlv1.Element, callee *sysmlv1.Element, values map[*sysmlv1.Element]string) {
	a.declarePinsReserving(n, ins, outs, callee, values, map[string]bool{})
}

// directedParameters splits a behavior's parameters into those a call feeds and
// those it reads, an inout one in both, in declaration order.
func (m *migration) directedParameters(b *sysmlv1.Element) (ins, outs []*sysmlv1.Element) {
	for _, p := range m.actionParameters(b) {
		switch p.Attrs["direction"] {
		case "out", "return":
			outs = append(outs, p)
		case "inout":
			ins = append(ins, p)
			outs = append(outs, p)
		default:
			ins = append(ins, p)
		}
	}
	return ins, outs
}

// declarePinsReserving is declarePinsWithValues naming no pin in used, which it extends.
func (a *activity) declarePinsReserving(n *sysmlv1.Element, ins, outs []*sysmlv1.Element, callee *sysmlv1.Element, values map[*sysmlv1.Element]string, used map[string]bool) {
	typed := callee != nil
	var inParams, outParams []*sysmlv1.Element
	if typed {
		inParams, outParams = a.m.directedParameters(callee)
	}
	declare := func(pin *sysmlv1.Element, dir string, byPos []*sysmlv1.Element, i int) {
		if typed {
			if i < len(byPos) {
				pname := a.m.nameFor(byPos[i])
				a.names[pin] = pname
				a.m.pins[pin] = pinDecl{name: pname, dir: dir, typ: a.m.model.Ref(byPos[i], "type"), inherited: true}
				a.m.add(pin, Mapped, a.m.v2Name(n)+"."+pname, "the pin stands for the parameter "+pname+" of the definition, which the flows name")
				return
			}
			a.m.add(pin, Unmapped, "", a.unparametered(pin, dir, callee, byPos))
			return
		}
		pname := a.settlePin(n, pin, dir, used).name
		a.names[pin] = pname
		typ, note := a.m.typeRef(a.pinClassifier(pin), a.def)
		decl := dir + " " + writeName(pname)
		if typ != "" {
			decl += " : " + typ
		}
		mult, mnote := a.m.multiplicity(pin)
		note = joinNotes(note, mnote)
		decl += shaped(mult, pin, dir != "", false)
		if expr := values[pin]; expr != "" {
			decl += " = " + expr
		}
		if v := firstOwned(pin, "value"); v != nil && pin.Type == "ValuePin" {
			expr, ok, vnote := a.m.typedBehaviorValue(v, pin, n)
			if ok {
				decl += " = " + expr
				note = joinNotes(note, vnote)
			} else {
				note = joinNotes(note, "the value pin's value "+describeValue(v)+" is not written: "+vnote)
			}
		}
		if expr, ok := a.computed[pin]; ok {
			decl += " = " + expr
		}
		a.m.w.line(decl + ";")
		a.m.add(pin, verdictFor(note), a.m.v2Name(n)+"."+pname, note)
		a.m.declares(pin, n, writeName(pname), "")
	}
	for i, pin := range ins {
		declare(pin, "in", inParams, i)
	}
	for i, pin := range outs {
		declare(pin, "out", outParams, i)
	}
}

// prepareInputPinNames settles input pin names before expressions refer to them.
func (a *activity) prepareInputPinNames(n *sysmlv1.Element, ins []*sysmlv1.Element) {
	used := map[string]bool{}
	for _, pin := range ins {
		a.names[pin] = a.settlePin(n, pin, "in", used).name
	}
}

// unparametered says why a pin past the called behavior's parameters of its direction
// is not written: the call keeps its declaration, so no parameter can be added for the pin.
func (a *activity) unparametered(pin *sysmlv1.Element, dir string, callee *sysmlv1.Element, byPos []*sysmlv1.Element) string {
	note := "the called " + qualifiedName(callee) + " has no " + dir + " parameter for the pin"
	if len(byPos) == 0 {
		note += ", declaring none of that direction"
	} else {
		var names []string
		for _, p := range byPos {
			names = append(names, a.m.nameFor(p))
		}
		note += ", its " + dir + " parameters being " + strings.Join(names, ", ")
	}
	way := "a flow into it has nowhere to go"
	if dir == "out" {
		way = "a flow from it carries no value"
	}
	return note + "; the call is written with the parameters it declares, so " + way
}

// settlePin fixes how an untyped node's pin is declared, once: named as in v1
// unless the name is taken among the node's pins or is the node's own.
func (a *activity) settlePin(n, pin *sysmlv1.Element, dir string, used map[string]bool) pinDecl {
	if d, ok := a.m.pins[pin]; ok {
		used[d.name] = true
		return d
	}
	pname := a.m.nameOf(pin)
	if pname == "" || used[pname] || pname == a.m.nameOf(n) {
		base := dir
		if pname != "" {
			base = pname
		}
		pname = base
		for j := 2; used[pname]; j++ {
			pname = base + strconv.Itoa(j)
		}
	}
	used[pname] = true
	d := pinDecl{name: pname, dir: dir, typ: a.pinClassifier(pin)}
	a.m.pins[pin] = d
	return d
}

// settlePins fixes the declarations of all of an untyped node's pins without
// writing them, so a body can be read against them before the node is declared.
func (a *activity) settlePins(n *sysmlv1.Element) {
	used := map[string]bool{}
	for _, pin := range inputPins(n) {
		a.settlePin(n, pin, "in", used)
	}
	for _, pin := range outputPins(n) {
		a.settlePin(n, pin, "out", used)
	}
}

// calledActionDef returns the behavior a call behavior action calls when it is written as
// an action def, its operation for a method; nil otherwise.
func (m *migration) calledActionDef(n *sysmlv1.Element) *sysmlv1.Element {
	b := m.model.Ref(n, "behavior")
	if b == nil {
		return nil
	}
	if op := m.methodOf[b]; op != nil {
		b = op
	}
	if cat, _ := m.classify(b); cat != catActionDef {
		return nil
	}
	return b
}

// pinPosition returns where pin stands among the input or output pins of its action n, and
// which; -1 for a pin that is neither.
func pinPosition(n, pin *sysmlv1.Element) (i int, out bool) {
	if i := slices.Index(inputPins(n), pin); i >= 0 {
		return i, false
	}
	return slices.Index(outputPins(n), pin), true
}

// pinWritten reports whether pin is a parameter a chain reaches: a pin of a written call
// behavior action, within the parameters of its direction when an action def is called.
func (m *migration) pinWritten(pin *sysmlv1.Element) bool {
	n := pin.Parent
	if n == nil || n.Type != "CallBehaviorAction" || !m.written(n) {
		return false
	}
	i, out := pinPosition(n, pin)
	if i < 0 {
		return false
	}
	b := m.calledActionDef(n)
	if b == nil {
		return true
	}
	ins, outs := m.directedParameters(b)
	if out {
		return i < len(outs)
	}
	return i < len(ins)
}

// pinName returns the name of the parameter a written pin an «AdjunctProperty» stands for
// is, settled ahead of its action's write over the graph linked as for writing; "" otherwise.
func (m *migration) pinName(pin *sysmlv1.Element) string {
	if !m.principalPins[pin] || !m.pinWritten(pin) {
		return ""
	}
	if d, ok := m.pins[pin]; ok {
		return d.name
	}
	n := pin.Parent
	act, def := m.nodeGraph(n)
	a := m.newActivity(act, def)
	a.link()
	a.resolveData()
	a.deaden()
	a.awaitData()
	if callee := a.typedCallee(n); callee != nil {
		ins, outs := m.directedParameters(callee)
		if i, out := pinPosition(n, pin); out {
			return m.nameFor(outs[i])
		} else {
			return m.nameFor(ins[i])
		}
	}
	a.settlePins(n)
	return m.pins[pin].name
}

// pinDecl is how a pin is declared: the v2 name and direction of the parameter
// written for it, and the classifier typing it.
type pinDecl struct {
	name, dir string
	typ       *sysmlv1.Element
	// inherited marks a pin that is the callee's parameter, with no declaration of its own.
	inherited bool
}

// pinNamed is the pin of node n a body names, with its declaration; nil when none.
func (m *migration) pinNamed(n *sysmlv1.Element, name string) (*sysmlv1.Element, pinDecl) {
	pins := append(inputPins(n), outputPins(n)...)
	for _, p := range pins {
		if d, ok := m.pins[p]; ok && m.nameOf(p) == name {
			return p, d
		}
	}
	return nil, pinDecl{}
}

// pinCalled is the pin of node n named name, declared or not; nil when none is.
func (m *migration) pinCalled(n *sysmlv1.Element, name string) *sysmlv1.Element {
	for _, p := range append(inputPins(n), outputPins(n)...) {
		if m.nameOf(p) == name {
			return p
		}
	}
	return nil
}

// pinClassifier is the classifier a pin is typed by: its own type, else the
// one settled for it.
func (a *activity) pinClassifier(pin *sysmlv1.Element) *sysmlv1.Element {
	if t := a.m.model.Ref(pin, "type"); t != nil {
		return t
	}
	return a.pinType[pin]
}

// endType is the classifier a flow end is typed by: the parameter's type for
// a parameter node, else the pin's.
func (a *activity) endType(p *sysmlv1.Element) *sysmlv1.Element {
	if nodeKind(p) == nodeParam {
		return a.m.model.Ref(a.m.model.Ref(p, "parameter"), "type")
	}
	if sig := a.payload[p]; sig != nil {
		return sig
	}
	return a.pinClassifier(p)
}

// pinRef writes how a flow names a pin or parameter node.
func (a *activity) pinRef(p *sysmlv1.Element) (string, bool) {
	if nodeKind(p) == nodeParam {
		param := a.m.model.Ref(p, "parameter")
		if param == nil {
			return "", false
		}
		return writeName(a.m.nameFor(param)), true
	}
	pname, ok := a.names[p]
	if !ok || p.Parent == nil {
		return "", false
	}
	owner, ok := a.names[p.Parent]
	if !ok {
		return "", false
	}
	return writeName(owner) + "." + writeName(pname), true
}

// parameterNode reports an activity parameter node, which the flows name by
// its parameter.
func (a *activity) parameterNode(n *sysmlv1.Element) {
	param := a.m.model.Ref(n, "parameter")
	if param == nil {
		a.m.unmapped(n, "the parameter node names no parameter of the activity")
		return
	}
	a.m.add(n, Mapped, a.m.v2Name(param), "the flows to and from the node name the parameter "+a.m.nameFor(param))
}

// objectFlow writes the data an object flow carries from the pins producing it to
// the pin or parameter it reaches: a flow between pins, a binding at a parameter.
func (a *activity) objectFlow(e *sysmlv1.Element) {
	src, tgt := a.m.model.Ref(e, "source"), a.m.model.Ref(e, "target")
	if src == nil || tgt == nil {
		a.m.unmapped(e, joinNotes(a.m.dangling(e, "source", "target"), "the flow lacks an end"))
		return
	}
	if a.through[src] || a.through[tgt] {
		a.throughFlow(e, src, tgt)
		return
	}
	if k := nodeKind(tgt); k != nodePin && k != nodeParam {
		a.objectFlowTarget(e, tgt)
		return
	}
	if len(a.edgeSources[e]) == 0 && !a.edgeSelf[e] {
		a.m.add(e, Unmapped, "", "nothing the flow carries comes from a pin or parameter")
		return
	}
	named := a.selfFlows(e, tgt)
	selfFlows := named && !realGuard(e)
	switch {
	case a.edgeSelf[e] && named && !selfFlows:
		a.m.add(e, Approximated, "", "the flow carries this under the guard ["+describeValue(firstOwned(e, "guard"))+
			"], which a flow from the read self result cannot be written with, so the value is not written")
	case a.edgeSelf[e] && !selfFlows:
		a.m.add(e, Approximated, "", "the flow carries this, which the action names directly")
	}
	if a.dataOnly[e] && !a.dryFlow(e) {
		a.m.add(e, Approximated, "", joinNotes("the flow carries its value only: the control flow into "+describe(tgt.Parent)+" starts the action, so the action does not wait for the value on each pass", a.dataWhy[e]))
	}
	if a.awaited[e] {
		a.m.add(e, Mapped, "", "the action waits for the value as well as for the control flow into it, as its pin did")
	}
	if receiver, ok := a.receivers[tgt]; ok {
		a.m.add(e, Mapped, "", "the flow names the object the call performs on, which the perform names as "+receiver)
		a.keepOrder(e)
		return
	}
	to, ok := a.pinRef(tgt)
	if !ok {
		a.m.add(e, Unmapped, "", "the flow's target "+describe(tgt)+" has no v2 name")
		a.keepOrder(e)
		return
	}
	for _, s := range a.edgeSources[e] {
		a.objectFlowSource(e, s, tgt, to)
	}
	if selfFlows {
		for _, s := range a.selfSources[e] {
			a.objectFlowSource(e, s, tgt, to)
		}
	}
	if g := firstOwned(e, "guard"); g != nil && realGuard(e) && !a.guardedFlow(e) && (!named || len(a.edgeSources[e]) > 0) {
		a.m.add(e, Approximated, "", "the guard ["+describeValue(g)+"] on an object flow is not written")
	}
}

// selfFlows reports whether the object flow e is written from the read self
// results it carries: they and its target have v2 names; else the target names this.
func (a *activity) selfFlows(e, tgt *sysmlv1.Element) bool {
	if _, ok := a.pinRef(tgt); !ok || len(a.selfSources[e]) == 0 {
		return false
	}
	for _, s := range a.selfSources[e] {
		if _, ok := a.pinRef(s); !ok {
			return false
		}
	}
	return true
}

// objectFlowTarget records the object flow e whose target is no pin or
// parameter: a decision's compared value, or a succession.
func (a *activity) objectFlowTarget(e, tgt *sysmlv1.Element) {
	if tgt.Type == "DecisionNode" {
		a.m.add(e, Mapped, "", "the value the flow carries is what the decision's guards are compared with")
		return
	}
	if nodeKind(tgt) == nodeControl || nodeKind(tgt) == nodeBuffer {
		a.m.add(e, Approximated, "", "the flow into "+describe(tgt)+" is written from its sources to the pins the node leads to")
		return
	}
	a.m.add(e, Approximated, "", "an object flow into "+describe(tgt)+" is written as a succession")
}

// starve notes on a pin's action that a flow brings the pin no value, unless the
// pin is declared admitting none, whose own entry says so.
func (a *activity) starve(pin *sysmlv1.Element, to, why string) {
	if nodeKind(pin) != nodePin || a.m.lacksValue(pin) {
		return
	}
	a.m.add(pin.Parent, Approximated, "", "its input "+to+" receives no value, since "+why+"; the action cannot be performed until one is bound")
}

// objectFlowSource writes the flow e's one source s carries into the pin or
// parameter to, as a bind at a parameter or a flow between pins.
func (a *activity) objectFlowSource(e, s, tgt *sysmlv1.Element, to string) {
	if callee, p := a.calleeOutput(s); callee != nil && p == nil {
		if a.m.placeholders[s.Parent] {
			if from, ok := a.pinRef(s); ok {
				a.dataEdge(e, s, tgt, from, to)
				a.m.add(e, Approximated, "", "the flow is written, but its source "+describe(s.Parent)+" is not migrated and produces no value")
				return
			}
		}
		why := pinWord + describe(s) + " of " + describe(s.Parent) + " stands for no out parameter of the called " + qualifiedName(callee) + ", so it carries no value"
		a.m.w.line(flowNote + describe(s) + " to " + to + notWritten + why + " */")
		a.m.add(e, Approximated, "", "the flow is kept as a comment: "+why+", and none reaches "+describe(tgt))
		a.starve(tgt, to, why)
		return
	}
	from, ok := a.pinRef(s)
	if !ok {
		a.m.add(e, Unmapped, "", "the flow's source "+describe(s)+" has no v2 name")
		a.keepOrder(e)
		return
	}
	if first, ok := a.written[[2]*sysmlv1.Element{s, tgt}]; ok {
		a.m.wroteSameEdge(e, first)
		a.m.add(e, Mapped, a.m.edgeTarget(e), "the flow from "+from+" to "+to+" is written once, though several edges carry it")
		return
	}
	a.written[[2]*sysmlv1.Element{s, tgt}] = e
	if nodeKind(s) == nodeParam && a.m.unvalued[a.m.model.Ref(s, "parameter")] {
		a.m.w.line(flowNote + from + " to " + to + " not written: the parameter " + from + " takes no value */")
		a.m.add(e, Approximated, "", "the flow is kept as a comment: its source, the parameter "+from+", takes no value, so none reaches "+describe(tgt))
		a.starve(tgt, to, "the parameter "+from+" takes none")
		return
	}
	if a.inert[s.Parent] {
		if a.m.placeholders[s.Parent] {
			a.dataEdge(e, s, tgt, from, to)
			a.m.add(e, Approximated, "", "the flow is written, but its source "+describe(s.Parent)+" is not migrated and produces no value")
			return
		}
		a.m.w.line(flowNote + from + " to " + to + notWritten + describe(s.Parent) + " is not migrated and produces no value */")
		a.m.add(e, Approximated, "", "the flow is kept as a comment: its source "+describe(s.Parent)+" is not migrated, so no value reaches "+describe(s))
		a.starve(tgt, to, describe(s.Parent)+" is not migrated")
		a.keepOrder(e)
		return
	}
	if a.unassigned(s) {
		a.m.w.line(flowNote + from + " to " + to + " not written: the body of " + describe(s.Parent) + neverAssigns + from + " */")
		a.m.add(e, Approximated, "", "the flow is kept as a comment: the body of "+describe(s.Parent)+neverAssigns+describe(s)+", so no value leaves it")
		a.starve(tgt, to, "the body of "+describe(s.Parent)+" never assigns "+from)
		return
	}
	if callee, p := a.calleeOutput(s); p != nil && a.m.dryOutputs(callee)[p] {
		why := "nothing in the called " + qualifiedName(callee) + " gives its parameter " + a.m.nameFor(p) + " a value"
		a.m.w.line(flowNote + from + " to " + to + notWritten + why + " */")
		a.m.add(e, Approximated, "", "the flow is kept as a comment: "+why+", so none reaches "+describe(tgt))
		a.starve(tgt, to, why)
		return
	}
	st, tt := a.endType(s), a.endType(tgt)
	if !a.m.conform(st, tt) {
		a.m.w.line(flowNote + from + " to " + to + notWritten + qualifiedName(st) + " and " + qualifiedName(tt) + " do not conform */")
		a.m.add(e, Approximated, "", "the flow is kept as a comment: its ends are typed by "+qualifiedName(st)+" and "+qualifiedName(tt)+", which do not conform")
		return
	}
	a.dataEdge(e, s, tgt, from, to)
	if a.stubSource(s) {
		note := "the flow is written, but " + describe(s.Parent) + " calls no behavior and computes nothing, so no value travels it"
		if nodeKind(tgt) == nodePin {
			note += ", and " + describe(tgt.Parent) + " does not wait for one"
		}
		a.m.add(e, Approximated, "", note)
		return
	}
	a.m.add(e, Mapped, a.m.edgeTarget(e), "")
}

// dataEdge writes the flow e carries from from to to: a binding at a parameter, a
// flow of what the source pin is typed by between pins, a succession flow where it
// also orders its actions; named as a member when a diagram shows e.
func (a *activity) dataEdge(e, s, tgt *sysmlv1.Element, from, to string) {
	kw, base := "flow", spoken(from)+" to "+spoken(to)
	if nodeKind(s) == nodeParam || nodeKind(tgt) == nodeParam {
		kw, base = "binding", spoken(to)+" = "+spoken(from)
	}
	namer := a.namer(e, s, tgt)
	name := a.edgeFresh(namer, base)
	if name != "" {
		a.m.madeUp(namer, writeName(name))
	}
	decl := "bind " + to + " = " + from
	switch {
	case kw == "flow":
		decl = "flow " + a.flowHead(name, nil) + from + " to " + to
		switch {
		case a.successionFlow(e) && a.inert[s.Parent]:
			defer a.keepOrder(e)
		case a.gatedFlow(e):
			if name == "" {
				name = a.fresh(base)
				a.m.w.madeUp(writeName(name))
			}
			a.gate(e, s.Parent, name)
			decl = "succession flow " + a.flowHead(name, a.itemType(s, tgt)) + from + " to " + to
		case a.successionFlow(e):
			decl = "succession flow " + a.flowHead(name, a.itemType(s, tgt)) + from + " to " + to
		}
	case name != "":
		decl = kw + " " + writeName(name) + " " + decl
	}
	a.m.w.line(decl + ";")
	a.m.wroteEdgeAlso(e, a.def, kw, nil, name)
}

// gate writes the guarded succession from source that leads to the succession flow
// named name, which e is written as: the flow moves its value only when the guard holds.
func (a *activity) gate(e, source *sysmlv1.Element, name string) {
	g := a.guard(e, "")
	a.m.w.lines(g.comment)
	a.m.w.line(firstKw + writeName(a.name(source, baseName(source))) + g.expr + thenKw + writeName(name) + ";")
}

// flowHead writes what a flow declares before its ends: its name and the type
// item of what it carries, then from; nothing when it declares neither.
func (a *activity) flowHead(name string, item *sysmlv1.Element) string {
	var head []string
	if name != "" {
		head = append(head, writeName(name))
	}
	if typ, _ := a.m.typeRef(item, a.def); typ != "" {
		head = append(head, "of "+typ)
	}
	if len(head) == 0 {
		return ""
	}
	return strings.Join(head, " ") + " from "
}

// itemType is the classifier what travels from s to tgt is typed by: the source's,
// else the target's.
func (a *activity) itemType(s, tgt *sysmlv1.Element) *sysmlv1.Element {
	if t := a.endType(s); t != nil {
		return t
	}
	return a.endType(tgt)
}

// namer is the edge naming the member written once for what s carries to tgt: a
// shown named one, else the first shown one, else e, the first written.
func (a *activity) namer(e, s, tgt *sysmlv1.Element) *sysmlv1.Element {
	var shown *sysmlv1.Element
	for _, c := range a.carriers[[2]*sysmlv1.Element{s, tgt}] {
		if !a.m.shownEdges[c] {
			continue
		}
		if a.m.nameOf(c) != "" {
			return c
		}
		if shown == nil {
			shown = c
		}
	}
	if shown != nil {
		return shown
	}
	return e
}

// callBehavior writes a call behavior action as an action usage typed by the called
// behavior's definition or, when that is a calc def, an action evaluating it over its pins.
func (a *activity) callBehavior(n *sysmlv1.Element, name string) {
	if why, v, refused := a.refusal(n); refused {
		a.placeholder(n, name, why, v)
		return
	}
	if p := a.m.primitiveCalled(n); p != nil {
		a.callPrimitive(n, name, p)
		return
	}
	b := a.m.model.Ref(n, "behavior")
	if b == nil {
		if a.leafStep(n) {
			a.writeLeafStep(n, name)
		} else {
			a.writeStubStep(n, name)
		}
		return
	}
	if op := a.m.methodOf[b]; op != nil {
		b = op
	}
	if cat, _ := a.m.classify(b); cat == catActionDef {
		a.callActionDef(n, name, b)
		return
	}
	a.callCalc(n, name, b)
}

// callActionDef writes a call of an action def as an action usage typed by it,
// or performing the usage its swimlane's object or the def's own usage stands for.
func (a *activity) callActionDef(n *sysmlv1.Element, name string, b *sysmlv1.Element) {
	var note string
	declared := false
	if l, _, why := a.m.lanePerformer(n); l != nil {
		usage := joinDot(a.m.anchorExpr(l.expr, a.def), writeName(a.m.behaviorUsage(b)))
		a.m.w.line("perform action " + name + " ::> " + usage + ";")
		a.m.add(n, Mapped, name, "performed by "+l.expr+", the object its swimlane represents, as its usage "+usage)
		note = why
	} else if a.m.asUsage[b] {
		usageNote, performed := a.performUsage(name, b)
		note = joinNotes(why, usageNote)
		if !performed {
			a.emptyStep(n, name, inputPins(n), outputPins(n))
			declared = true
		}
	} else {
		note = joinNotes(why, a.callTyped(n, name, b))
	}
	if !declared {
		a.pins(n, b)
	}
	note = joinNotes(note, a.absentArguments(inputPins(n), b))
	a.m.add(n, verdictFor(note), name, note)
}

// callTyped writes an action usage typed by the def b, binding the def's
// context parameter to the caller's object where it takes one.
func (a *activity) callTyped(n *sysmlv1.Element, name string, b *sysmlv1.Element) string {
	note := ""
	ins := ""
	var bindExpr string
	c := a.m.contextOf(b)
	if c != nil {
		expr, cnote := a.callContext(n, c)
		switch {
		case expr == "":
			note = joinNotes(note, cnote)
		case c.owner && c.evaluated && !c.used && !c.bound:
			// The def is already written and declared no parameter.
		case strings.Contains(expr, "::"):
			// A bind's ends must be features of the connector's scope; a
			// qualified member of a def is not one, so the usage redefines.
			c.bound = true
			ins = "in ref :>> " + writeName(c.name) + " = " + expr
			note = joinNotes(note, cnote)
		default:
			c.bound = true
			bindExpr = expr
			// Bound to the caller's own object, `this` needs no note.
			if expr != "this" {
				note = joinNotes(note, cnote)
			}
		}
	}
	line := actionKw + name + " : " + a.m.ref(b, a.def)
	if ins != "" {
		a.m.w.line(line + " { " + strings.Join(a.m.contextBody(b, ins), "; ") + "; }")
	} else {
		a.m.w.line(line + ";")
	}
	if bindExpr != "" {
		a.m.w.line("bind " + name + "." + writeName(c.name) + " = " + bindExpr + ";")
	}
	if owner, here := classifierOf(b), a.selfType(); owner != nil && owner != here && (here == nil || !a.m.inherits(here, owner)) {
		note = joinNotes(note, "the behavior belongs to "+qualifiedName(owner)+" and runs here in the caller's context")
	}
	return note
}

// callCalc writes a call of a calc def as an action evaluating it over its pins.
func (a *activity) callCalc(n *sysmlv1.Element, name string, b *sysmlv1.Element) {
	cnote := ""
	var ctxArg string
	if c := a.m.contextOf(b); c != nil && !(c.owner && c.evaluated && !c.used && !c.bound) {
		if expr, note := a.callContext(n, c); expr != "" {
			ctxArg, c.bound, cnote = expr, true, note
		}
	}
	cat, _ := a.m.classify(b)
	a.m.w.block(actionKw+name, func() {
		ins, outs := inputPins(n), outputPins(n)
		a.prepareInputPinNames(n, ins)
		var args []string
		if ctxArg != "" && a.m.contextLeads(b, cat) {
			args = append(args, ctxArg)
		}
		for _, pin := range n.Owned("argument") {
			args = append(args, writeName(a.names[pin]))
		}
		if ctxArg != "" && !a.m.contextLeads(b, cat) {
			args = append(args, ctxArg)
		}
		results := n.Owned("result")
		call := a.m.ref(b, a.def) + "(" + strings.Join(args, ", ") + ")"
		if len(results) == 0 {
			a.declarePinsWithValues(n, ins, outs, nil, nil)
			a.m.w.lines(commentLines("evaluates " + call + ", whose result no pin takes"))
			return
		}
		// The result pin is declared once, taking the call's value.
		a.declarePinsWithValues(n, ins, outs, nil, map[*sysmlv1.Element]string{results[0]: call})
		for _, r := range results[1:] {
			a.m.add(r, Unmapped, "", "a calc has one result; the pin takes nothing")
		}
	})
	a.m.add(n, Approximated, name, joinNotes(cnote, "the calc "+qualifiedName(b)+" is evaluated when the action runs; a calc is no action node"))
}

// callPrimitive writes a call to a behavior of the fUML or Alf library as an action
// whose output pins take the v2 library expressions over its input pins, in v1 order.
func (a *activity) callPrimitive(n *sysmlv1.Element, name string, p *primitiveCall) {
	a.settlePins(n)
	args := make([]string, len(p.ins))
	for i := range args {
		args[i] = "null"
	}
	ins := inputPins(n)
	for i, pin := range ins[:min(len(ins), len(args))] {
		args[i] = writeName(a.m.pins[pin].name)
	}
	outs := outputPins(n)
	for i, pin := range outs[:min(len(outs), len(p.outs))] {
		a.computed[pin] = p.result(i, args)
	}
	a.m.w.block(actionKw+name, func() { a.pins(n, nil) })
	for _, pin := range ins[min(len(ins), len(args)):] {
		a.m.add(pin, Unmapped, "", p.qualified()+takesWord+strconv.Itoa(len(args))+" argument(s); the pin passes nothing")
	}
	for _, pin := range outs[min(len(outs), len(p.outs)):] {
		a.m.add(pin, Unmapped, "", p.qualified()+" gives "+strconv.Itoa(len(p.outs))+" result(s); the pin takes nothing")
	}
	a.m.add(n, p.verdict, name, joinNotes(joinNotes("calls "+p.qualified()+", which the v2 library computes", p.provenance), p.note))
}

// classifierOf returns the classifier a behavior belongs to: the nearest
// enclosing element that is no behavior, operation or part of a state machine,
// nil for a package.
func classifierOf(b *sysmlv1.Element) *sysmlv1.Element {
	for cur := b.Parent; cur != nil; cur = cur.Parent {
		if behaviorScope(cur) {
			continue
		}
		if cur.Type == "Package" || cur.Type == "Model" || cur.Type == "Profile" {
			return nil
		}
		return cur
	}
	return nil
}

// callOperation writes a call of an operation as `perform action x ::> obj.op`,
// chaining to the owner's usage through the object its target pin holds: an object
// read from this, reached over a port, or handed in, which the call declares as its
// parameter. A call naming no object is an empty step; an operation written as a
// def, which no block owns, types the call.
func (a *activity) callOperation(n *sysmlv1.Element, name string) {
	if why, v, refused := a.refusal(n); refused {
		a.placeholder(n, name, why, v)
		return
	}
	op := a.m.model.Ref(n, "operation")
	t := firstOwned(n, "target")
	ins := slices.DeleteFunc(inputPins(n), func(p *sysmlv1.Element) bool { return p == t })
	outs := outputPins(n)
	receiver, note, ok := a.receiverOf(t, op)
	port := a.m.model.Ref(n, "onPort")
	if port != nil {
		receiver, note, ok = a.portReceiver(port, t, op)
	}
	withIns := func() string {
		if ins, _ := a.m.contextIns(a.m.contextOf(op), a.def); ins != "" {
			return " { " + strings.Join(a.m.contextBody(op, ins), "; ") + "; }"
		}
		return ";"
	}
	declared := false
	switch {
	case ok:
		a.m.w.line("perform action " + name + " ::> " + receiver + ";")
		if t == nil {
			a.m.add(n, Mapped, name, note)
		} else {
			a.m.add(t, Mapped, a.m.v2Name(n), note)
			a.receivers[t] = receiver
		}
		note = ""
	case a.m.asUsage[op] && a.targetBound(n, t):
		note = a.callOnUsageTarget(n, t, op, name, ins, outs)
		declared = true
	case a.m.asUsage[op] && t == nil:
		why, performed := a.performUsage(name, op)
		note = joinNotes(note, why)
		if !performed {
			a.emptyStep(n, name, ins, outs)
			declared = true
		}
	case a.m.asUsage[op]:
		a.emptyStep(n, name, ins, outs)
		declared = true
		note = joinNotes(note, a.m.nameOf(op)+" is an action of "+qualifiedName(op.Parent)+", performed on an object of it, and the target pin names none read from this, so an empty step stands for the call")
		a.m.add(t, Approximated, "", "the target pin is not written: it names no object read from this")
	case a.targetBound(n, t) && a.callOnTargetLine(n, t, op, name, &note):
	case t != nil:
		a.m.w.line(actionKw + name + " : " + a.m.ref(op, a.def) + withIns())
		a.m.add(t, Approximated, "", "the target pin is not written; the call runs in the caller's context")
	default:
		a.m.w.line(actionKw + name + " : " + a.m.ref(op, a.def) + withIns())
	}
	if !declared {
		a.declarePins(n, ins, outs, op)
	}
	note = joinNotes(note, a.absentArguments(ins, op))
	a.m.add(n, verdictFor(note), name, note)
}

// receiverOf writes the operation usage a call performs on its target pin's object:
// `op` for this, `f.g.op` for a feature of this; the note says why it is not written so.
func (a *activity) receiverOf(t, op *sysmlv1.Element) (receiver, note string, ok bool) {
	if t == nil {
		return "", "", false
	}
	obj, typ, ok := a.objectOf(t)
	switch {
	case !ok && len(a.sources[t]) == 0:
		return "", noReceiver + "no flow feeds its target pin", false
	case !ok:
		return "", noReceiver + "the target the flow into its pin names is not an object read from this", false
	case typ == nil:
		return "", noReceiver + "the target " + obj + " has no known type to hold the operation", false
	case !a.m.hasFeature(typ, op):
		return "", noReceiver + "the target " + obj + " is a " + qualifiedName(typ) + ", which has no operation " + a.m.nameOf(op), false
	}
	usage := writeName(a.m.operationUsage(op))
	if obj == a.self() {
		return a.on(obj, usage), "the target is " + obj + ", whose usage " + usage + " the call performs", true
	}
	return a.on(obj, usage), "the call performs the usage " + usage + " of the target " + obj, true
}

// opaqueResult is what an opaque action's body translates to, settled before the
// graph is written so the flows from its output pins know whether a value leaves them.
type opaqueResult struct {
	lines []string
	ok    bool
	note  string
	// assigned marks the output pins the lines assign.
	assigned map[*sysmlv1.Element]bool
}

// opaqueOf translates n's body once, with its pins' names settled first so the body reads them.
func (a *activity) opaqueOf(n *sysmlv1.Element) *opaqueResult {
	if r, ok := a.m.opaque[n]; ok {
		return r
	}
	a.settlePins(n)
	body, lang := opaqueBody(n)
	r := &opaqueResult{assigned: map[*sysmlv1.Element]bool{}}
	r.lines, r.ok, r.note = a.m.statements(body, lang, n)
	for _, p := range outputPins(n) {
		d, ok := a.m.pins[p]
		if ok && slices.ContainsFunc(r.lines, func(l string) bool { return strings.HasPrefix(l, assignKeyword+writeName(d.name)+" :=") }) {
			r.assigned[p] = true
		}
	}
	a.m.opaque[n] = r
	return r
}

// unassigned reports whether an output pin of a translated opaque action is one
// its body never assigns, so that no value leaves it.
func (a *activity) unassigned(pin *sysmlv1.Element) bool {
	return pin.Parent != nil && pin.Parent.Type == "OpaqueAction" && !a.opaqueOf(pin.Parent).assigned[pin]
}

// opaqueAction writes translated assignments and keeps every opaque body as text.
func (a *activity) opaqueAction(n *sysmlv1.Element, name string) {
	r := a.opaqueOf(n)
	a.m.w.block(actionKw+name, func() {
		a.pins(n, nil)
		a.m.textualReps(n)
		if !r.ok {
			a.inert[n] = true
			if r.note == emptyBodyNote && opaqueBodiesEmpty(n) {
				a.m.add(n, Mapped, name, "its body is empty, so it is written as an action that does nothing")
				return
			}
			a.m.opaqueBodyComments(n, r.note)
			_, lang := opaqueBody(n)
			keptAs := "a textual representation, which is not executed"
			if lang == "" {
				keptAs = "a comment"
			}
			a.m.add(n, Approximated, name, "the body is kept as "+keptAs+": "+r.note)
			return
		}
		a.m.w.lines(r.lines)
		a.m.add(n, verdictFor(r.note), name, r.note)
	})
}

// valueAction writes a value specification action as an action whose result
// is the value.
func (a *activity) valueAction(n *sysmlv1.Element, name string) {
	if why, v, refused := a.refusal(n); refused {
		a.placeholder(n, name, why, v)
		return
	}
	v := firstOwned(n, "value")
	results := n.Owned("result")
	var expr, note string
	if len(results) == 0 {
		expr, _, note = a.m.behaviorValue(v, n)
	} else {
		expr, _, note = a.m.typedBehaviorValue(v, results[0], n)
	}
	a.m.w.block(actionKw+name, func() {
		for _, r := range results[1:] {
			a.m.add(r, Unmapped, "", "the action has one value; the pin takes nothing")
		}
		if len(results) == 0 {
			a.m.w.lines(commentLines("the value " + expr + " flows nowhere"))
			return
		}
		r := results[0]
		pname := a.m.nameOf(r)
		if pname == "" {
			pname = "result"
		}
		a.names[r] = pname
		typ, tnote := a.m.typeRef(a.m.model.Ref(r, "type"), a.def)
		decl := "out " + writeName(pname)
		if typ != "" {
			decl += " : " + typ
		}
		mult, mnote := a.m.multiplicity(r)
		tnote = joinNotes(tnote, mnote)
		a.m.w.line(decl + shaped(mult, r, true, false) + " = " + expr + ";")
		a.m.add(r, verdictFor(tnote), a.m.v2Name(n)+"."+pname, tnote)
		a.m.declares(r, n, writeName(pname), "")
	})
	a.m.add(n, verdictFor(note), name, note)
}

// objectOf writes the object a pin holds when it is read from this (`this`, `this.f`
// and so on down); typ is that object's classifier, nil when it is not known.
func (a *activity) objectOf(pin *sysmlv1.Element) (expr string, typ *sysmlv1.Element, ok bool) {
	if a.selfFed[pin] {
		return a.self(), a.selfType(), true
	}
	srcs := a.sources[pin]
	if len(srcs) != 1 || srcs[0].Parent == nil || srcs[0].Parent.Type != "ReadStructuralFeatureAction" {
		return "", nil, false
	}
	read := srcs[0].Parent
	f := a.m.model.Ref(read, "structuralFeature")
	if f == nil || !a.m.written(f) {
		return "", nil, false
	}
	base, t, ok := a.readObject(firstOwned(read, "object"))
	if !ok || !a.m.mayHaveFeature(t, f) {
		return "", nil, false
	}
	return base + "." + writeName(a.m.nameOf(f)), a.m.model.Ref(f, "type"), true
}

// readObject is the object a structural feature action reads or writes: what
// its object pin holds, or this when the pin is absent or nothing feeds it.
func (a *activity) readObject(obj *sysmlv1.Element) (expr string, typ *sysmlv1.Element, ok bool) {
	if obj == nil || len(a.sources[obj]) == 0 && !a.selfFed[obj] && !a.fed[obj] {
		return a.self(), a.selfType(), true
	}
	return a.objectOf(obj)
}

// mayHaveFeature reports whether classifier t has feature f; an unknown
// classifier is not contradicted.
func (m *migration) mayHaveFeature(t, f *sysmlv1.Element) bool {
	return t == nil || f.Parent == nil || m.hasFeature(t, f)
}

// featureOn writes the feature f read on the object a pin holds: `this.f` for this,
// `<pin>.f` when another flow feeds the pin; the reason when the object lacks f.
func (a *activity) featureOn(objPin, f *sysmlv1.Element) (string, string) {
	if obj, t, ok := a.readObject(objPin); ok {
		if !a.m.mayHaveFeature(t, f) {
			return "", "the object read, " + obj + ", is a " + qualifiedName(t) + noFeature + a.m.nameOf(f)
		}
		return a.m.respellThis(obj+"."+writeName(a.m.nameOf(f)), a.act), ""
	}
	if objPin == nil || len(a.sources[objPin]) == 0 && !a.fed[objPin] {
		return "", ""
	}
	pname, ok := a.names[objPin]
	if !ok {
		return "", ""
	}
	if t := a.pinClassifier(objPin); !a.m.mayHaveFeature(t, f) {
		return "", "the object pin is a " + qualifiedName(t) + noFeature + a.m.nameOf(f)
	}
	return writeName(pname) + "." + writeName(a.m.nameOf(f)), ""
}

// readSelf writes a read self action as an action whose result is the object
// the activity acts on, which flows to the pins that have a v2 name.
func (a *activity) readSelf(n *sysmlv1.Element, name string) {
	results := n.Owned("result")
	if len(results) == 0 {
		a.m.w.line(actionKw + name + ";")
		a.m.add(n, Mapped, name, "")
		return
	}
	a.m.w.block(actionKw+name, func() {
		r := results[0]
		pname := a.m.nameOf(r)
		if pname == "" {
			pname = "result"
		}
		typ, note := a.m.typeRef(a.m.model.Ref(r, "type"), a.def)
		decl := "out " + writeName(pname)
		if typ != "" {
			decl += " : " + typ
		}
		mult, mnote := a.m.multiplicity(r)
		note = joinNotes(note, mnote)
		a.markSelf()
		a.names[r] = pname
		a.m.w.line(decl + shaped(mult, r, true, false) + " = " + a.m.respellThis(a.self(), a.act) + ";")
		a.m.add(r, verdictFor(note), a.m.v2Name(n)+"."+pname, note)
		a.m.declares(r, n, writeName(pname), "")
	})
	a.m.add(n, Mapped, name, "")
}

// readFeature writes a read of a structural feature as an action whose
// result is the feature of the object read.
func (a *activity) readFeature(n *sysmlv1.Element, name string) {
	f := a.m.model.Ref(n, "structuralFeature")
	if f == nil || !a.m.written(f) || a.m.nameOf(f) == "" {
		a.placeholder(n, name, "the feature read has no v2 declaration", Unmapped)
		return
	}
	obj := firstOwned(n, "object")
	results := n.Owned("result")
	a.m.w.block(actionKw+name, func() {
		if obj != nil && !a.selfFed[obj] {
			if _, _, ok := a.objectOf(obj); !ok {
				// UML types the object pin by the classifier that owns the feature.
				a.pinType[obj] = f.Parent
				a.declarePins(n, inputPins(n), nil, nil)
			}
		}
		expr, why := a.featureOn(obj, f)
		if expr == "" {
			if why == "" {
				why = "the object whose " + a.m.nameOf(f) + " is read has no v2 name"
			}
			a.inert[n] = true
			a.m.placeholders[n], a.m.givesWay[n] = true, true
			a.m.w.lines(commentLines("not migrated: " + why))
			a.m.add(n, Unmapped, name, why)
			return
		}
		if len(results) == 0 {
			a.m.w.lines(commentLines("reads " + expr + flowsNowhere))
			return
		}
		r := results[0]
		pname := a.m.nameOf(r)
		if pname == "" {
			pname = "result"
		}
		a.names[r] = pname
		mult, mnote := a.m.multiplicity(r)
		a.m.w.line("out " + writeName(pname) + shaped(mult, r, true, false) + " = " + expr + ";")
		a.m.add(r, verdictFor(mnote), a.m.v2Name(n)+"."+pname, mnote)
		a.m.declares(r, n, writeName(pname), "")
		a.m.add(n, Mapped, name, "")
	})
}

// writeObjectFeature resolves the feature access and result value for a write action.
func (a *activity) writeObjectFeature(n, f *sysmlv1.Element) (feature, result, note string, verdict Verdict) {
	obj := firstOwned(n, "object")
	target, typ, ok := a.readObject(obj)
	fromPin := false
	if !ok {
		if obj == nil || !a.fed[obj] && len(a.sources[obj]) == 0 {
			return "", "", "the object whose " + a.m.nameOf(f) + " is written comes from a flow, not from this", Approximated
		}
		pname, named := a.names[obj]
		if !named {
			return "", "", "the object pin has no v2 name, so its feature cannot be written", Unmapped
		}
		target, fromPin = writeName(pname), true
		typ = a.m.model.Ref(obj, "type")
		if typ == nil {
			return "", "", "the object pin is untyped, so its feature " + a.m.nameOf(f) + " cannot be written", Unmapped
		}
	}
	if !a.m.mayHaveFeature(typ, f) {
		if fromPin {
			return "", "", "the object pin is a " + qualifiedName(typ) + noFeature + a.m.nameOf(f), Unmapped
		}
		return "", "", "the object written, " + target + ", is a " + qualifiedName(typ) + noFeature + a.m.nameOf(f), Unmapped
	}
	if f.Type == "Property" && f.Parent != nil && f.Parent.Type == "Association" && f.Role == "ownedEnd" {
		return "", "", theFeature + a.m.nameOf(f) + " is an end owned by the association " + a.m.nameOf(f.Parent) +
			", which the v2 class does not have; writing it creates or destroys a link", Unmapped
	}
	if fromPin {
		if a.m.model.Ref(f, "type") == nil {
			return "", "", theFeature + a.m.nameOf(f) + " is untyped, so it has no v2 member to write through the object pin", Unmapped
		}
		if a.m.writtenHidden(f) {
			vis := f.Attrs["visibility"]
			if vis == "package" {
				vis = "private"
			}
			return "", "", theFeature + a.m.nameOf(f) + " is written " + vis + " in v2, which a reference to the object cannot reach", Unmapped
		}
	}
	feature = a.m.respellThis(target+"."+writeName(a.m.nameOf(f)), a.act)
	if obj == nil || !fromPin && target == a.self() {
		result = a.m.respellThis(target, a.act)
	} else {
		result = writeName(a.names[obj])
	}
	return feature, result, "", Mapped
}

// resultPinValues binds every result pin of n to value.
func resultPinValues(n *sysmlv1.Element, value string) map[*sysmlv1.Element]string {
	values := map[*sysmlv1.Element]string{}
	for _, pin := range n.Owned("result") {
		values[pin] = value
	}
	return values
}

// unlimitedNaturalStar reports whether pin is a value pin containing *.
func unlimitedNaturalStar(pin *sysmlv1.Element) bool {
	value := firstOwned(pin, "value")
	return pin != nil && pin.Type == "ValuePin" && value != nil &&
		value.Type == "LiteralUnlimitedNatural" && value.Attrs["value"] == "*"
}

// writeFeature writes an add or replacement on the feature of the object's pin.
func (a *activity) writeFeature(n *sysmlv1.Element, name string) {
	f := a.m.model.Ref(n, "structuralFeature")
	if f == nil || !a.m.written(f) || a.m.nameOf(f) == "" {
		a.placeholder(n, name, writtenFeatureUndeclared, Unmapped)
		return
	}
	val := firstOwned(n, "value")
	if val == nil {
		a.placeholder(n, name, "the action has no value pin", Unmapped)
		return
	}
	_, upper, boundsOK := bounds(f)
	if !boundsOK {
		a.placeholder(n, name, "the feature's upper bound is not a literal number, so its collection multiplicity cannot be determined", Unmapped)
		return
	}
	var note string
	written := false
	a.m.w.block(actionKw+name, func() {
		ins, outs := inputPins(n), outputPins(n)
		a.prepareInputPinNames(n, ins)
		feature, result, why, whyVerdict := a.writeObjectFeature(n, f)
		values := map[*sysmlv1.Element]string(nil)
		if why == "" {
			values = resultPinValues(n, result)
		}
		a.declarePinsWithValues(n, ins, outs, nil, values)
		if why != "" {
			a.placeholderBody(n, name, why, whyVerdict)
			return
		}
		value := writeName(a.names[val])
		expr := value
		collection := upper > 1 || upper < 0
		if n.Attrs["isReplaceAll"] != "true" && collection {
			base := feature
			unique := f.Attrs["isUnique"] != "false"
			if unique {
				base = excludingCall + feature + ", " + value + ")"
			}
			insertAt := firstOwned(n, "insertAt")
			if f.Attrs["isOrdered"] == "true" && insertAt != nil && !unlimitedNaturalStar(insertAt) {
				expr = "SequenceFunctions::includingAt(" + base + ", " + value + ", " + writeName(a.names[insertAt]) + ")"
			} else {
				expr = "SequenceFunctions::including(" + base + ", " + value + ")"
			}
		}
		assign := assignKeyword + feature + " := " + expr + ";"
		if !a.m.lacksValue(val) {
			a.m.w.line(assign)
			written = true
			return
		}
		a.m.w.lines([]string{"if " + writeName(a.names[val]) + "->SequenceFunctions::notEmpty() {", "    " + assign, "}"})
		note = pinWord + describe(val) + " admits no value, which the feature cannot hold: it is written only when the pin holds one"
		written = true
	})
	if written {
		a.m.add(n, verdictFor(note), name, note)
	}
}

// removeFeature writes a value or positional removal on the object's feature.
func (a *activity) removeFeature(n *sysmlv1.Element, name string) {
	f := a.m.model.Ref(n, "structuralFeature")
	if f == nil || !a.m.written(f) || a.m.nameOf(f) == "" {
		a.placeholder(n, name, writtenFeatureUndeclared, Unmapped)
		return
	}
	value, removeAt := firstOwned(n, "value"), firstOwned(n, "removeAt")
	byPosition := removeAt != nil && n.Attrs["isRemoveDuplicates"] != "true"
	if value == nil && !byPosition {
		a.placeholder(n, name, "the action names no value or position to remove", Unmapped)
		return
	}
	var note string
	written := false
	a.m.w.block(actionKw+name, func() {
		ins, outs := inputPins(n), outputPins(n)
		a.prepareInputPinNames(n, ins)
		feature, result, why, verdict := a.writeObjectFeature(n, f)
		values := map[*sysmlv1.Element]string(nil)
		if why == "" {
			values = resultPinValues(n, result)
		}
		a.declarePinsWithValues(n, ins, outs, nil, values)
		if why != "" {
			a.placeholderBody(n, name, why, verdict)
			return
		}
		if byPosition {
			index := writeName(a.names[removeAt])
			a.m.w.lines([]string{
				"if " + index + " <= SequenceFunctions::size(" + feature + ") {",
				"    assign " + feature + " := SequenceFunctions::excludingAt(" + feature + ", " + index + ", " + index + ");",
				"}",
			})
		} else {
			expr := excludingCall + feature + ", " + writeName(a.names[value]) + ")"
			if f.Attrs["isUnique"] == "false" && n.Attrs["isRemoveDuplicates"] != "true" {
				note = "every occurrence of the value is removed, where v1 removes one"
			}
			a.m.w.line(assignKeyword + feature + " := " + expr + ";")
		}
		written = true
	})
	if written {
		a.m.add(n, verdictFor(note), name, note)
	}
}

// clearFeature empties an optional feature or passes its object to a replace-all write.
func (a *activity) clearFeature(n *sysmlv1.Element, name string) {
	f := a.m.model.Ref(n, "structuralFeature")
	if f == nil || !a.m.written(f) || a.m.nameOf(f) == "" {
		a.placeholder(n, name, writtenFeatureUndeclared, Unmapped)
		return
	}
	lower, _, boundsOK := bounds(f)
	if !boundsOK || lower < 0 {
		a.placeholder(n, name, "the feature's lower bound is not a literal number, so it cannot be cleared safely", Unmapped)
		return
	}
	var written bool
	outcome := Mapped
	var note string
	a.m.w.block(actionKw+name, func() {
		ins, outs := inputPins(n), outputPins(n)
		a.prepareInputPinNames(n, ins)
		feature, result, why, verdict := a.writeObjectFeature(n, f)
		if why != "" {
			a.declarePinsWithValues(n, ins, outs, nil, nil)
			a.placeholderBody(n, name, why, verdict)
			return
		}
		passThrough := lower >= 1 && a.clearPassesThrough(n, f)
		if passThrough {
			outcome = Approximated
			note = "the feature is not emptied: the replace-all write that takes the result replaces its value, so an action that reads the feature before that write sees the old value"
		}
		if lower >= 1 && !passThrough {
			a.declarePinsWithValues(n, ins, outs, nil, nil)
			note := theFeature + a.m.nameOf(f) + " must hold at least one value, so it cannot be emptied in v2"
			a.placeholderBody(n, name, note, Unmapped)
			return
		}
		a.declarePinsWithValues(n, ins, outs, nil, resultPinValues(n, result))
		if lower == 0 {
			a.m.w.line(assignKeyword + feature + " := ();")
		}
		written = true
	})
	if written {
		a.m.add(n, outcome, name, note)
	}
}

// clearPassesThrough reports whether every result consumer replaces the same feature.
func (a *activity) clearPassesThrough(n, f *sysmlv1.Element) bool {
	results := n.Owned("result")
	if len(results) == 0 {
		return false
	}
	for _, result := range results {
		consumers := 0
		for pin, sources := range a.sources {
			consumes := false
			for _, source := range sources {
				if source == result {
					consumes = true
					break
				}
			}
			if !consumes {
				continue
			}
			if nodeKind(pin) == nodeControl || nodeKind(pin) == nodeBuffer {
				continue
			}
			consumers++
			owner := ownerNode(pin)
			if pin.Role != "object" || owner == nil || owner.Type != "AddStructuralFeatureValueAction" ||
				a.m.model.Ref(owner, "structuralFeature") != f || owner.Attrs["isReplaceAll"] != "true" {
				return false
			}
		}
		if consumers == 0 {
			return false
		}
	}
	return true
}

// destroyObject writes destruction of the target pin's object and its result pin.
func (a *activity) destroyObject(n *sysmlv1.Element, name string) {
	target := firstOwned(n, "target")
	if target == nil {
		a.placeholder(n, name, "the action has no target pin", Unmapped)
		return
	}
	var note string
	a.m.w.block(actionKw+name, func() {
		a.pins(n, nil)
		pinNames := map[string]bool{}
		for _, pin := range append(inputPins(n), outputPins(n)...) {
			if pname, ok := a.names[pin]; ok {
				pinNames[pname] = true
			}
		}
		result := "result"
		for suffix := 2; pinNames[result]; suffix++ {
			result = "result" + strconv.Itoa(suffix)
		}
		typ, tnote := a.m.typeRef(a.m.model.Ref(target, "type"), a.def)
		note = tnote
		decl := "out " + writeName(result)
		if typ != "" {
			decl += " : " + typ
		}
		decl += "[0..1] = OccurrenceFunctions::destroy(" + writeName(a.names[target]) + ");"
		a.m.w.line(decl)
		a.madeUp(writeName(result))
		if n.Attrs["isDestroyLinks"] == "true" {
			note = joinNotes(note, "the links the object takes part in are not destroyed with it")
		}
		if n.Attrs["isDestroyOwnedObjects"] != "true" && a.hasCompositeAttribute(a.m.model.Ref(target, "type")) {
			note = joinNotes(note, "v2 ends the object's composite parts with it, where v1 keeps them")
		}
	})
	a.m.add(n, verdictFor(note), name, note)
}

// hasCompositeAttribute reports whether t or one of its generals owns a composite property.
func (a *activity) hasCompositeAttribute(t *sysmlv1.Element) bool {
	seen := map[*sysmlv1.Element]bool{}
	var walk func(*sysmlv1.Element) bool
	walk = func(c *sysmlv1.Element) bool {
		if c == nil || seen[c] {
			return false
		}
		seen[c] = true
		for _, attr := range c.Owned("ownedAttribute") {
			if attr.Type == "Property" && attr.Attrs["aggregation"] == "composite" {
				return true
			}
		}
		for _, generalization := range c.Owned("generalization") {
			if walk(a.m.model.Ref(generalization, "general")) {
				return true
			}
		}
		return false
	}
	return walk(t)
}

// The notes the buffer and variable nodes and actions repeat.
const (
	bufferFanOutNote = "the buffer offers each token to one of its targets; the flows written give every target the value"
	dataStoreNote    = "a data store keeps every value and gives each reader a copy; a v2 flow holds no store, so the flows through it are written from its sources to its targets"
)

// declareVariables declares the variables a.act owns as private features before
// the node graph, and records the name each is written under for the variable
// actions. A body that is no action def's or usage's — an activity written as
// another kind of body — declares no local features, and its variables are not written.
func (a *activity) declareVariables() {
	variables := a.act.Owned("variable")
	if len(variables) == 0 {
		return
	}
	if !a.m.declaresVariable(a.act) {
		cat, _ := a.m.classify(a.act)
		form := cat.keyword()
		if form == "" {
			form = "no v2 form"
		}
		for _, v := range variables {
			a.m.add(v, Unmapped, "", "a variable of "+describe(a.act)+" is not written: the "+a.act.Type+isWrittenAs+form+", whose body declares no local features")
		}
		return
	}
	for _, v := range variables {
		// A variable already declared at an enclosing level — as a LoopNode's
		// own variables are, at the loop action — is not declared again.
		if _, declared := a.vars[v]; declared {
			continue
		}
		a.declareVariable(v)
	}
}

// variableDataType reports whether t is a type a variable is declared as an
// attribute of: a data-type kind, or a primitive value type scalarValue maps.
func (a *activity) variableDataType(t *sysmlv1.Element) bool {
	switch t.Type {
	case "DataType", "PrimitiveType", "Enumeration":
		return true
	}
	return a.m.scalarValue(t) != ""
}

// declareVariable writes one variable: an attribute of a data-type kind, a ref
// item of any other classifier, an untyped ref when it has no type or its type
// is not written; the note explains whatever is dropped.
func (a *activity) declareVariable(v *sysmlv1.Element) {
	name, decl, note := a.variableFeature(v)
	a.vars[v] = a.names[v]
	a.m.w.line(decl + ";")
	a.m.add(v, verdictFor(note), name, note)
	a.m.localIdentity(v, name)
}

// variableFeature is the feature a variable element — an activity's variable
// or a LoopNode's loop variable pin — is declared as, with the name it takes
// and the note explaining whatever is dropped: a loop writes the declaration
// with an initial value of its own.
func (a *activity) variableFeature(v *sysmlv1.Element) (name, decl, note string) {
	name = writeName(a.name(v, "variable"))
	t := a.m.model.Ref(v, "type")
	typ, tnote := a.m.typeRef(t, a.def)
	mult, mnote := a.m.multiplicity(v)
	note = joinNotes(tnote, mnote)
	shape := shaped(mult, v, false, false)
	switch {
	case typ != "" && a.variableDataType(t):
		decl = "attribute " + name + " : " + typ + shape
	case typ != "":
		decl = "ref item " + name + " : " + typ + shape
	default:
		decl = "ref " + name + shape
	}
	if by := a.m.adjunctExposure(v); by != "" {
		// v2 lets no path reach a private feature.
		return name, decl, joinNotes(note, "the variable is not written private: "+by)
	}
	a.m.privateLocals[v] = true
	return name, "private " + decl, note
}

// variableOf is the variable a variable action reads or writes: the v2 name it
// was declared under, or nil when the action's variable reference resolves to
// nothing or to a variable no enclosing scope declared.
func (a *activity) variableOf(n *sysmlv1.Element) (string, *sysmlv1.Element) {
	v := a.m.model.Ref(n, "variable")
	if v == nil {
		return "", nil
	}
	name, ok := a.vars[v]
	if !ok {
		return "", v
	}
	return writeName(name), v
}

// variableTarget is the variable a variable action writes against: its
// declared v2 name, or "" once the failure is kept as a placeholder — the
// variable reference resolving to nothing or to a variable no enclosing scope
// declared, or a pin of the action named for it.
func (a *activity) variableTarget(n *sysmlv1.Element, name string) string {
	vname, v := a.variableOf(n)
	if vname == "" {
		why := "the variable has no v2 declaration"
		if v == nil {
			why = joinNotes(a.m.dangling(n, "variable"), why)
		}
		a.placeholder(n, name, why, Unmapped)
		return ""
	}
	a.settlePins(n)
	for _, pin := range append(inputPins(n), outputPins(n)...) {
		if d, ok := a.m.pins[pin]; ok && d.name == a.vars[v] {
			a.placeholder(n, name, "a pin of the action shares the variable's name", Unmapped)
			return ""
		}
	}
	return vname
}

// readVariable writes a read of a variable as an action whose result pin is
// bound to it, the out line written as readFeature writes it.
func (a *activity) readVariable(n *sysmlv1.Element, name string) {
	vname := a.variableTarget(n, name)
	if vname == "" {
		return
	}
	results := n.Owned("result")
	a.m.w.block(actionKw+name, func() {
		a.declarePins(n, inputPins(n), nil, nil)
		if len(results) == 0 {
			a.m.w.lines(commentLines("reads " + vname + flowsNowhere))
			return
		}
		for _, r := range results[1:] {
			a.m.add(r, Unmapped, "", "the action reads one value; the pin takes nothing")
		}
		r := results[0]
		pname := a.m.pins[r].name
		if pname == "" {
			pname = "result"
		}
		a.names[r] = pname
		typ, tnote := a.m.typeRef(a.m.model.Ref(r, "type"), a.def)
		decl := "out " + writeName(pname)
		if typ != "" {
			decl += " : " + typ
		}
		mult, mnote := a.m.multiplicity(r)
		tnote = joinNotes(tnote, mnote)
		a.m.w.line(decl + shaped(mult, r, true, false) + " = " + vname + ";")
		a.m.add(r, verdictFor(tnote), a.m.v2Name(n)+"."+pname, tnote)
		a.m.declares(r, n, writeName(pname), "")
	})
	a.m.add(n, Mapped, name, "")
}

// clearVariable writes a clear variable action as an action emptying the variable.
func (a *activity) clearVariable(n *sysmlv1.Element, name string) {
	vname := a.variableTarget(n, name)
	if vname == "" {
		return
	}
	a.m.w.block(actionKw+name, func() {
		a.pins(n, nil)
		a.m.w.line(assignKeyword + vname + " := null;")
	})
	a.m.add(n, Mapped, name, "")
}

// addVariable writes an add variable value action as an assignment to the
// variable: the value replacing it when the action replaces all or the
// variable holds one, else included in it — at the insertAt position when the
// action takes one, after removing a value re-added to a unique variable, as
// UML moves it rather than duplicating. A pin admitting no value is guarded as
// writeFeature guards it.
func (a *activity) addVariable(n *sysmlv1.Element, name string) {
	val := firstOwned(n, "value")
	if val == nil {
		a.placeholder(n, name, "the action has no value pin", Unmapped)
		return
	}
	vname := a.variableTarget(n, name)
	if vname == "" {
		return
	}
	v := a.m.model.Ref(n, "variable")
	upper := "1"
	if uv := firstOwned(v, "upperValue"); uv != nil && boundValue(uv) != "" {
		upper = boundValue(uv)
	}
	note := ""
	a.m.w.block(actionKw+name, func() {
		a.pins(n, nil)
		added := writeName(a.names[val])
		base := added
		if n.Attrs["isReplaceAll"] != "true" && upper != "1" {
			base = vname
			if v.Attrs["isUnique"] != "false" {
				base = excludingCall + vname + ", " + added + ")"
			}
			if at := firstOwned(n, "insertAt"); at != nil {
				base = "SequenceFunctions::includingAt(" + base + ", " + writeName(a.names[val]) + ", " + writeName(a.names[at]) + ")"
			} else {
				base = "SequenceFunctions::including(" + base + ", " + writeName(a.names[val]) + ")"
			}
		}
		assign := assignKeyword + vname + " := " + base + ";"
		if a.m.lacksValue(val) {
			a.m.w.lines([]string{"if " + writeName(a.names[val]) + "->SequenceFunctions::notEmpty() {", "    " + assign, "}"})
			note = pinWord + describe(val) + " admits no value, which the variable cannot hold: it is written only when the pin holds one"
			return
		}
		a.m.w.line(assign)
	})
	a.m.add(n, verdictFor(note), name, note)
}

// removeVariable writes a remove variable value action as an assignment to the
// variable without the value: the value at the removeAt position, or the value
// itself — approximated when the variable holds repeated values and the action
// removes only the first, since v2 removes every occurrence.
func (a *activity) removeVariable(n *sysmlv1.Element, name string) {
	vname := a.variableTarget(n, name)
	if vname == "" {
		return
	}
	at := firstOwned(n, "removeAt")
	val := firstOwned(n, "value")
	if at == nil && val == nil {
		a.placeholder(n, name, "the action has no value or removeAt pin", Unmapped)
		return
	}
	v := a.m.model.Ref(n, "variable")
	note := ""
	a.m.w.block(actionKw+name, func() {
		a.pins(n, nil)
		if at != nil {
			a.m.w.line(assignKeyword + vname + " := SequenceFunctions::excludingAt(" + vname + ", " + writeName(a.names[at]) + ");")
			return
		}
		a.m.w.line(assignKeyword + vname + " := SequenceFunctions::excluding(" + vname + ", " + writeName(a.names[val]) + ");")
	})
	if at == nil && v.Attrs["isUnique"] == "false" && n.Attrs["isRemoveDuplicates"] != "true" {
		note = "every occurrence of the value is removed, not only the first"
	}
	a.m.add(n, verdictFor(note), name, note)
}

// reduceAction writes a reduce action as an action whose result is the
// collection folded by the reducer's v2 function, called pairwise over the
// elements: `collection->ControlFunctions::reduce {in x; in y; F(x, y)}`. A
// library primitive whose v2 counterpart is a binary function is F; a v1
// behavior written as a calc or function def with two in parameters and one
// return is F by reference; anything else has no v2 function.
func (a *activity) reduceAction(n *sysmlv1.Element, name string) {
	fn, why := a.reducerFunc(n)
	if fn == "" {
		a.placeholder(n, name, why, Unmapped)
		return
	}
	collection := firstOwned(n, "collection")
	if collection == nil {
		a.placeholder(n, name, "the action has no collection pin", Unmapped)
		return
	}
	results := n.Owned("result")
	a.settlePins(n)
	a.m.w.block(actionKw+name, func() {
		a.declarePins(n, inputPins(n), nil, nil)
		if len(results) == 0 {
			a.m.w.lines(commentLines("reduces " + writeName(a.names[collection]) + flowsNowhere))
			return
		}
		for _, r := range results[1:] {
			a.m.add(r, Unmapped, "", "the action reduces to one value; the pin takes nothing")
		}
		r := results[0]
		pname := a.m.pins[r].name
		if pname == "" {
			pname = "result"
		}
		a.names[r] = pname
		typ, tnote := a.m.typeRef(a.m.model.Ref(r, "type"), a.def)
		decl := "out " + writeName(pname)
		if typ != "" {
			decl += " : " + typ
		}
		mult, mnote := a.m.multiplicity(r)
		tnote = joinNotes(tnote, mnote)
		body := "{in x; in y; " + fn + "(x, y)}"
		a.m.w.line(decl + shaped(mult, r, true, false) + " = " + writeName(a.names[collection]) + "->ControlFunctions::reduce " + body + ";")
		a.m.add(r, verdictFor(tnote), a.m.v2Name(n)+"."+pname, tnote)
		a.m.declares(r, n, writeName(pname), "")
	})
	a.m.add(n, Mapped, name, "")
}

// reducerFunc is the v2 function a reduce action's reducer becomes: the
// qualified v2 library function a mapped primitive binary function is, or the
// reference to a v1 behavior written as a calc or function def of two in
// parameters and one return; "" and why when the reducer has no v2 function.
func (a *activity) reducerFunc(n *sysmlv1.Element) (fn, why string) {
	if p := a.m.primitiveReducer(n); p != nil {
		if len(p.ins) != 2 || len(p.outs) != 1 {
			return "", theReducer + p.qualified() + takesWord + strconv.Itoa(len(p.ins)) + " argument(s), and a reduction calls a binary function"
		}
		if f := binaryCallFunc(p.outs[0]); f != "" {
			return f, ""
		}
		return "", theReducer + p.qualified() + " has no v2 function"
	}
	reducer := a.m.model.Ref(n, "reducer")
	if reducer == nil {
		return "", joinNotes(a.m.dangling(n, "reducer"), "the reducer has no v2 function")
	}
	if cat, _ := a.m.classify(reducer); cat != catCalcDef {
		form := cat.keyword()
		if form == "" {
			form = "no v2 form"
		}
		return "", theReducer + qualifiedName(reducer) + isWrittenAs + form + ", not a calc or function def, so it has no v2 function"
	}
	var ins, rets int
	for _, p := range a.m.actionParameters(reducer) {
		switch p.Attrs["direction"] {
		case "return":
			rets++
		default:
			ins++
		}
	}
	if ins != 2 || rets != 1 {
		return "", theReducer + qualifiedName(reducer) + takesWord + strconv.Itoa(ins) + " in parameter(s) and gives " + strconv.Itoa(rets) + " return(s); a reduction calls a function of two in parameters and one return"
	}
	return a.m.ref(reducer, a.def), ""
}

// raiseException writes a raise exception action and, as v2 has no exceptions, a sibling terminate its
// succession leads to (none for a handler body, which the activity never performs); successions reports its edges.
func (a *activity) raiseException(n *sysmlv1.Element, name string) {
	a.m.w.block(actionKw+name, func() { a.pins(n, nil) })
	if hs := a.handlers[n]; hs != nil {
		a.m.add(n, Approximated, name, "v2 has no exceptions, and the action is the handler body of "+describe(hs[0])+", which the activity never performs, so raising ends nothing")
		return
	}
	end := writeName(a.fresh("terminate"))
	a.m.w.line(actionKw + end + " terminate;")
	a.madeUp(end)
	a.made(n, end, "terminate")
	a.raised[n] = end
	note := "v2 has no exceptions: raising one ends the enclosing activity, as an activity final does; the exception value is not passed to a caller"
	if isStructured(a.act) {
		note += "; inside a structured node, the terminate ends only that node"
	}
	a.m.add(n, Approximated, name, note)
}

// primitiveReducer returns the library primitive a reduce action's reducer is
// known to be, by the raw href of the reducer reference, as primitiveCalled
// reads the behavior reference of a call.
func (m *migration) primitiveReducer(n *sysmlv1.Element) *primitiveCall {
	for _, id := range n.RefIDs("reducer") {
		if p := primitiveAt(id); p != nil {
			return &primitiveCall{p, "the reducer is known by its OMG href " + id}
		}
		if p := primitiveNamed(id, m.model.Lookup(id)); p != nil {
			return p
		}
	}
	return nil
}

// sendSignal writes a send signal action as an action sending a new instance of the
// signal, over the port named or to the object the target pin holds.
func (a *activity) sendSignal(n *sysmlv1.Element, name string) {
	if why, v, refused := a.refusal(n); refused {
		a.placeholder(n, name, why, v)
		return
	}
	sig := a.m.model.Ref(n, "signal")
	if sig == nil || !a.m.written(sig) {
		a.placeholder(n, name, "the signal sent has no v2 declaration", Unmapped)
		return
	}
	target := firstOwned(n, "target")
	selfTarget := target != nil && a.selfFed[target]
	var pinValues map[*sysmlv1.Element]string
	if selfTarget {
		a.markSelf()
		pinValues = map[*sysmlv1.Element]string{
			target: a.m.respellThis(a.self(), a.act),
		}
	}
	var note string
	a.m.w.block(actionKw+name, func() {
		if selfTarget {
			a.declarePinsWithValues(n, inputPins(n), outputPins(n), nil, pinValues)
		} else {
			a.pins(n, nil)
		}
		args, anote := a.signalArguments(n, sig)
		note = anote
		dest, dnote := a.sendDestination(n, "signal")
		a.m.w.line("send new " + a.m.ref(sig, a.def) + "(" + strings.Join(args, ", ") + ")" + dest + ";")
		note = joinNotes(note, dnote)
		a.m.senders.sent[sig] = true
	})
	a.m.add(n, verdictFor(note), name, note)
}

// sendDestination writes where a send action's what goes: via its port, to the
// object its target pin holds, or, with neither, to the sender.
func (a *activity) sendDestination(n *sysmlv1.Element, what string) (string, string) {
	if port := a.m.model.Ref(n, "onPort"); port != nil {
		path, hasPath := a.portPath(port)
		switch {
		case !a.m.written(port):
			return "", thePort + qualifiedName(port) + " has no v2 declaration; the " + what + sentToSender
		case hasPath:
			return " via " + a.m.respellThis(a.self()+"."+path, a.act), ""
		default:
			return "", thePort + qualifiedName(port) + " is no port of the object the sender acts on; the " + what + sentToSender
		}
	}
	t := firstOwned(n, "target")
	if t == nil {
		return "", ""
	}
	obj, _, ok := a.objectOf(t)
	switch {
	case ok && obj == a.self() && a.selfFed[t]:
		return " to " + writeName(a.names[t]), ""
	case ok:
		return " to " + a.m.respellThis(obj, a.act), ""
	case len(a.sources[t]) > 0:
		return " to " + a.m.respellThis(writeName(a.names[t]), a.act), ""
	case writeName(a.names[t]) != "" && !optionalPin(t):
		return " to " + writeName(a.names[t]), ""
	default:
		return "", "the target pin holds nothing a flow names; the " + what + sentToSender
	}
}

// sendObject writes a send object action: a send of the object its request pin
// holds, to the object its target pin holds.
func (a *activity) sendObject(n *sysmlv1.Element, name string) {
	if why, v, refused := a.refusal(n); refused {
		a.placeholder(n, name, why, v)
		return
	}
	req := firstOwned(n, "request")
	if req == nil {
		a.placeholder(n, name, "the action has no request pin, so it has nothing to send", Unmapped)
		return
	}
	target := firstOwned(n, "target")
	selfTarget := target != nil && a.selfFed[target]
	if selfTarget {
		a.markSelf()
	}
	var note string
	a.m.w.block(actionKw+name, func() {
		if selfTarget {
			a.declarePinsWithValues(n, inputPins(n), outputPins(n), nil, map[*sysmlv1.Element]string{target: a.m.respellThis(a.self(), a.act)})
		} else {
			a.pins(n, nil)
		}
		dest, dnote := a.sendDestination(n, "object")
		a.m.w.line("send " + writeName(a.names[req]) + dest + ";")
		note = dnote
		if sig := a.pinClassifier(req); sig != nil && sig.Type == "Signal" {
			a.m.senders.sent[sig] = true
		}
	})
	a.m.add(n, verdictFor(note), name, note)
}

// signalArguments writes a send's arguments, one per argument pin standing for an
// attribute of the signal it can bind; the rest are left out and the note says why.
func (a *activity) signalArguments(n, sig *sysmlv1.Element) ([]string, string) {
	attrs := a.m.signalAttributes(sig)
	var args []string
	var notes []string
	for i, pin := range n.Owned("argument") {
		if i >= len(attrs) {
			notes = append(notes, "the signal has no attribute for the argument pin "+a.names[pin]+", which is not sent")
			continue
		}
		if pt, at := a.misfit(pin, attrs[i]); pt != nil {
			notes = append(notes, "the argument pin "+a.names[pin]+" is a "+qualifiedName(pt)+", which the signal's "+a.m.nameOf(attrs[i])+" : "+qualifiedName(at)+" cannot take; it is not sent")
			continue
		}
		if a.m.lacksValue(pin) && requiresValue(attrs[i]) {
			notes = append(notes, "the argument pin "+a.names[pin]+" admits no value, which the signal's "+a.m.nameOf(attrs[i])+", declared holding one, cannot: a run reaching the send with none stops at it")
		}
		args = append(args, writeName(a.names[pin]))
	}
	return args, strings.Join(notes, "; ")
}

// acceptEvent writes an accept event action: accepting the signal, the delay
// or the condition its trigger's event names.
func (a *activity) acceptEvent(n *sysmlv1.Element, name string) {
	triggers := n.Owned("trigger")
	if len(triggers) == 0 {
		a.placeholder(n, name, "the action has no trigger", Unmapped)
		return
	}
	for _, t := range triggers[1:] {
		a.m.add(t, Unmapped, "", "an accept takes one trigger; only the first is written")
	}
	accept, note, ok := a.trigger(triggers[0], n)
	if !ok {
		a.placeholder(n, name, note, Approximated)
		return
	}
	if len(triggers) > 1 {
		note = joinNotes(note, "the action has "+strconv.Itoa(len(triggers))+" triggers; only the first is written")
	}
	a.m.w.line(actionKw + name + " " + accept + ";")
	a.m.add(n, verdictFor(note), name, note)
	// Only an accept written for a signal declares the payload: a placeholder declares the
	// pin itself, and an accept of a time or a change binds none.
	if results := n.Owned("result"); len(results) > 0 && a.payload[results[0]] != nil {
		a.m.declares(results[0], n, writeName(a.names[results[0]]), "")
	}
}

// trigger writes the accept clause a trigger stands for; result, when set,
// is the action holding the payload.
func (a *activity) trigger(t, n *sysmlv1.Element) (clause, note string, ok bool) {
	ev := a.m.model.Ref(t, "event")
	if ev == nil {
		return "", joinNotes(a.m.dangling(t, "event"), "the trigger names no event"), false
	}
	clause, note, ok = a.m.triggerClause(ev, a.act, a.resultName(n))
	if ok {
		tnote := ""
		if sig := a.m.model.Ref(ev, "signal"); ev.Type == "SignalEvent" && sig != nil {
			clause, tnote = a.m.actionRoute(clause, t, a.selfType(), a.act, a.viaPrefix(), sig)
			a.m.uiAccept(sig, t, n)
			if len(n.Owned("result")) > 0 {
				a.payload[n.Owned("result")[0]] = sig
			}
		}
		a.m.add(t, verdictFor(tnote), "", tnote)
		note = joinNotes(note, tnote)
	}
	return clause, note, ok
}

// resultName names the payload an accept binds: the action's result pin, "" for none.
func (a *activity) resultName(n *sysmlv1.Element) string {
	results := n.Owned("result")
	if len(results) == 0 {
		return ""
	}
	r := results[0]
	pname := a.m.nameOf(r)
	if pname == "" {
		pname = "result"
	}
	a.names[r] = pname
	a.m.add(r, Mapped, a.m.v2Name(n)+"."+pname, "")
	return pname
}

// triggerClause writes the accept clause a trigger's event stands for and
// reports the event, which is written wherever a trigger refers to it.
func (m *migration) triggerClause(ev, scope *sysmlv1.Element, payload string) (clause, note string, ok bool) {
	clause, note, ok = m.acceptClause(ev, scope, payload)
	if !ok {
		m.add(ev, Unmapped, "", note)
		return clause, note, ok
	}
	m.add(ev, verdictFor(note), "", joinNotes("written where a trigger refers to it, as "+clause, note))
	return clause, note, ok
}

// acceptClause writes the accept clause an event stands for, read in scope: `accept
// p : Sig` (signal), `accept after d` (relative time), `accept when c` (change).
func (m *migration) acceptClause(ev, scope *sysmlv1.Element, payload string) (clause, note string, ok bool) {
	switch ev.Type {
	case "SignalEvent":
		sig := m.model.Ref(ev, "signal")
		if note, ok := m.signalOf(ev); !ok {
			return "", note, false
		}
		if payload != "" {
			return "accept " + writeName(payload) + " : " + m.acceptSignalRef(sig, scope, writeName(payload)), "", true
		}
		return "accept " + m.ref(sig, scope), "", true
	case "TimeEvent":
		if ev.Attrs["isRelative"] != "true" {
			name, note, ok := m.instantRef(ev, scope)
			if !ok {
				return "", note, false
			}
			return "accept at " + name, note, true
		}
		d, ok, note := m.durationExpr(firstOwned(ev, "when"), scope)
		if !ok {
			return "", "the time event's time is not written: " + note, false
		}
		return "accept after " + inSeconds(d), note, true
	case "ChangeEvent":
		expr, ok, note := m.behaviorValue(firstOwned(ev, "changeExpression"), scope)
		if !ok {
			return "", "the change event's condition is not written: " + note, false
		}
		return "accept when " + expr, note, true
	case "AnyReceiveEvent":
		return "", "an any-receive event names no signal to accept", false
	}
	return "", "a " + ev.Type + " has no v2 trigger form", false
}

// structured writes a structured node as a nested action holding its own
// graph.
func (a *activity) structured(n *sysmlv1.Element, name string) {
	note := ""
	switch n.Type {
	case "ExpansionRegion":
		note = "the region's body is written once; its expansion over the collection is not"
	case "LoopNode":
		s, why := a.loopShape(n)
		if s != nil {
			a.loopNode(n, name, s)
			return
		}
		note = why + ": the body is written once"
	case "ConditionalNode":
		note = "the node's clauses are written as one graph; their tests are not"
	}
	a.m.w.block(actionKw+name, func() {
		a.pins(n, nil)
		inner := a.m.newActivity(n, n)
		for v, declared := range a.vars {
			inner.vars[v] = declared
			// An inherited name stays the outer variable's: an inner member named
			// for it is renamed, so an unqualified reference resolves outward.
			inner.used[declared] = true
			a.m.take(n, declared)
		}
		inner.write()
	})
	if note != "" {
		a.m.add(n, Approximated, name, note)
		return
	}
	a.m.add(n, Mapped, name, "")
}

// partitions writes the activity's partitions, and the partitions nested in
// them, as comments naming the nodes each holds, since v2 has no partition.
func (a *activity) partitions() {
	for _, g := range a.act.Owned("group") {
		if g.Type != "ActivityPartition" {
			if g.Type == "StructuredActivityNode" || g.Type == "ExpansionRegion" {
				// Also listed as a node, where it is written.
				continue
			}
			a.m.unmapped(g, noV2UML+g.Type)
			continue
		}
		a.partition(g, "")
	}
}

// partition writes one partition, nested in the one named by in when it is.
func (a *activity) partition(g *sysmlv1.Element, in string) {
	var held []string
	for _, n := range a.m.model.Refs(g, "node") {
		if s, ok := a.names[n]; ok {
			held = append(held, s)
		}
	}
	for _, n := range a.nodes {
		if _, ok := a.names[n]; ok && !slices.Contains(a.m.model.Refs(g, "node"), n) && slices.Contains(a.m.model.Refs(n, "inPartition"), g) {
			held = append(held, a.names[n])
		}
	}
	text := "partition " + describe(g)
	if in != "" {
		text += " in " + in
	}
	if r := a.m.model.Ref(g, "represents"); r != nil {
		text += " represents " + qualifiedName(r)
	}
	if len(held) > 0 {
		text += ": " + strings.Join(held, ", ")
	}
	a.m.w.lines(commentLines(text))
	a.partitionEntry(g)
	for _, sub := range g.Owned("subpartition") {
		if sub.Type == "ActivityPartition" {
			a.partition(sub, describe(g))
		}
	}
}

// partitionEntry reports a partition: mapped when the object it represents
// resolved a name or performed a call, else approximated with why it could not.
func (a *activity) partitionEntry(g *sysmlv1.Element) {
	l := a.m.lanesOf(a.act).find(g)
	const kept = "a partition names who performs its nodes; it is kept as a comment"
	switch {
	case l == nil:
		a.m.add(g, Approximated, "", kept)
	case l.used:
		a.m.add(g, Mapped, "", joinNotes(l.note, a.clashNote(l)))
	case l.expr != "":
		a.m.add(g, Approximated, "", joinNotes(kept+"; "+l.note+", but nothing in it names the object's features", a.clashNote(l)))
	default:
		a.m.add(g, Approximated, "", kept+"; "+l.note)
	}
}

// clashNote names the nodes of lane l that another partition, representing a
// different object, also holds; "" when there are none.
func (a *activity) clashNote(l *lane) string {
	clashing := a.m.lanesOf(a.act).clashing(l)
	if len(clashing) == 0 {
		return ""
	}
	return strings.Join(clashing, ", ") + " it holds are also in a partition representing another object, so names in them resolve through no partition"
}

// rules writes the activity's constraints the nodes did not consume.
func (a *activity) rules() {
	for _, r := range a.act.Owned("ownedRule") {
		if a.m.reported(r) {
			continue
		}
		switch r.Type {
		case "DurationConstraint":
			var on []string
			for _, c := range a.m.model.Refs(r, "constrainedElement") {
				on = append(on, describe(c))
			}
			a.m.unmapped(r, "the duration constraint constrains "+strings.Join(on, ", ")+", which is no node of the activity a wait can precede")
		case "TimeConstraint":
			a.m.unmapped(r, "a time constraint bounds an instant, which no v2 wait writes")
		default:
			a.m.rule(r)
		}
	}
}

// observations reports the activity's observations: what a run measures.

// emptyStep writes the step standing for a call that performs nothing, declaring
// the call's pins as its own features, so that the flows naming them resolve.
func (a *activity) emptyStep(n *sysmlv1.Element, name string, ins, outs []*sysmlv1.Element) {
	if len(ins)+len(outs) == 0 {
		a.m.w.line(actionKw + name + ";")
		return
	}
	a.m.w.block(actionKw+name, func() { a.declarePins(n, ins, outs, nil) })
}
