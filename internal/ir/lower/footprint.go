package lower

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Footprints are the static projection of what one move may touch, from the names
// lowering resolves; every approximation errs towards dependence (see
// docs/internals/design/bounded-model-checking.md, "The independence relation").

// Place is one feature a move reads or writes: the declaration the name resolves to
// (nil when unresolved) and the name; Local marks a pin, held per performance.
// State marks the activity of a state, which a transition reads and writes.
// Direct marks a name written alone, not reached through a chain or qualified.
// Via is the feature whose value holds the one a chain names (`left` in
// `left.raw`), nil for a name reached no such way; whether two such places hold
// one value is the run's to decide (features may alias), so Conflicts ignores it.
type Place struct {
	Sym    *symbols.Symbol
	Name   string
	Local  bool
	State  MachineState
	Direct bool
	Via    *symbols.Symbol
	// Node is the node whose pin the place is, each performance of a node holding
	// its own; none for a feature or a declaration's own value.
	Node FlowNode
}

// MachineState names a state of a machine by its id there; the zero MachineState names none.
type MachineState struct {
	Graph *StateGraph
	ID    program.StateID
}

// Named reports whether the name is of a state.
func (s MachineState) Named() bool { return s.Graph != nil }

// Conflicts reports whether the two places may name one value: places resolving
// to one declaration do under any of its names (a short name, a redefined name),
// as do same-named places, except two distinct pins, which each performance
// holds its own of; the activity of a state meets only itself.
func (p Place) Conflicts(q Place) bool {
	if p.State.Named() || q.State.Named() {
		return p.State == q.State
	}
	if p.Node.Named() && q.Node.Named() && p.Node != q.Node {
		return false
	}
	if p.Sym != nil && q.Sym != nil {
		if p.Sym == q.Sym {
			return true
		}
		if p.Local || q.Local {
			return false
		}
	}
	return p.Name == q.Name
}

// String renders the place as the name it was written under.
func (p Place) String() string {
	if p.State.Named() {
		return "active " + p.Name
	}
	if p.Local {
		return p.Name + " (pin)"
	}
	return p.Name
}

// Channel is one message a move sends or waits for: the signal type as written
// ("" for any) and the port it travels through ("" for none). Type is the accept's
// type reference and Message the send's message, each resolving in Scope; Via marks
// a send routed by connections, Drops a machine's dispatch, which may discard a
// message sent to its object. Own marks a send naming no target, for the sending object.
type Channel struct {
	Signal  string
	Port    string
	Type    TypeName
	Message ast.Node
	Scope   *symbols.Scope
	Via     bool
	Drops   bool
	Own     bool
}

func (c Channel) String() string {
	text := c.Signal
	if text == "" {
		text = "*"
	}
	if c.Port != "" {
		text += " via " + c.Port
	}
	return text
}

// Footprint is what one atomic move (one token advancing one node, one transition
// firing) may touch. Control lists the joins and merges it arrives at; Completion
// marks a move that may queue a completion event; Dynamic an unresolved target.
// Creates marks a move that may create an object starting no behavior; Routes one
// sending through connections, which reads whatever the objects' structure holds.
type Footprint struct {
	Reads      []Place
	Writes     []Place
	Sends      []Channel
	Accepts    []Channel
	Control    []FlowNode
	Completion bool
	Dynamic    bool
	Creates    bool
	Routes     bool
	// Flows are the data flows of the move's statements, one each: what the
	// statement writes stands on what it reads. None for a move described whole.
	Flows []Flow
}

// Flow is one statement's data flow: its writes stand on its reads.
type Flow struct {
	Reads  []Place
	Writes []Place
}

// Standing is a footprint indexed by declaration, name and state so that a place
// is decided only against the places of the move it may conflict with, each once.
type Standing struct {
	Reads  []Place
	Writes []Place
	// reads are the distinct places read: those a flow reads first (flowReads of
	// them), then the rest of Reads (a guard's); inReads whether each is among Reads.
	reads     []Place
	flowReads int
	inReads   []bool
	// written are the distinct places the flows write, as the move holds them;
	// flows index both; readIndex and writeIndex find the places one may conflict with.
	written    []Place
	flows      []flowIndex
	readIndex  placeIndex
	writeIndex placeIndex
	// met, out and writes are scratch for WritesReading.
	met    []bool
	out    []bool
	writes []Place
}

// flowIndex is one flow by the indices of its reads and writes in its Standing.
type flowIndex struct {
	reads  []int
	writes []int
}

// placeIndex finds, among a slice of places, the ones a place may conflict with: by
// declaration, name or state, as Conflicts matches; up to placeScanLimit it scans, mapless.
type placeIndex struct {
	indexed bool
	bySym   map[*symbols.Symbol][]int
	byName  map[string][]int
	byState map[MachineState][]int
}

// placeScanLimit is the most places scanned rather than indexed: a move of a
// typical model holds a handful, where building the maps costs more than they save.
const placeScanLimit = 8

func indexPlaces(places []Place) placeIndex {
	var x placeIndex
	if len(places) > 0 {
		x.add(places, len(places)-1)
	}
	return x
}

// add records places[i], the last of places, whose earlier ones x already holds.
func (x *placeIndex) add(places []Place, i int) {
	if !x.indexed {
		if len(places) <= placeScanLimit {
			return
		}
		x.indexed = true
		x.bySym, x.byName = make(map[*symbols.Symbol][]int), make(map[string][]int)
		for j := range places[:i] {
			x.insert(places[j], j)
		}
	}
	x.insert(places[i], i)
}

func (x *placeIndex) insert(p Place, i int) {
	if p.State.Named() {
		if x.byState == nil {
			x.byState = make(map[MachineState][]int)
		}
		x.byState[p.State] = append(x.byState[p.State], i)
		return
	}
	if p.Sym != nil {
		x.bySym[p.Sym] = append(x.bySym[p.Sym], i)
	}
	x.byName[p.Name] = append(x.byName[p.Name], i)
}

// candidates calls visit with the index of each place p may conflict with, each
// once, until visit returns false; it reports whether every candidate was visited.
func (x *placeIndex) candidates(places []Place, p Place, visit func(int) bool) bool {
	if !x.indexed {
		for i, q := range places {
			if q.State != p.State || !p.State.Named() && q.Name != p.Name && (p.Sym == nil || q.Sym != p.Sym) {
				continue
			}
			if !visit(i) {
				return false
			}
		}
		return true
	}
	if p.State.Named() {
		for _, i := range x.byState[p.State] {
			if !visit(i) {
				return false
			}
		}
		return true
	}
	if p.Sym != nil {
		for _, i := range x.bySym[p.Sym] {
			if !visit(i) {
				return false
			}
		}
	}
	for _, i := range x.byName[p.Name] {
		if p.Sym != nil && places[i].Sym == p.Sym {
			continue
		}
		if !visit(i) {
			return false
		}
	}
	return true
}

// find is the index of p among places, by the index, or -1.
func (x *placeIndex) find(places []Place, p Place) int {
	at := -1
	x.candidates(places, p, func(i int) bool {
		if places[i] == p {
			at = i
		}
		return at < 0
	})
	return at
}

// Standing indexes the footprint's flows by what they read and write.
func (f Footprint) Standing() *Standing {
	s := &Standing{Reads: f.Reads, Writes: f.Writes, flows: make([]flowIndex, 0, len(f.Flows))}
	s.writeIndex = indexPlaces(f.Writes)
	writtenAt := make(map[Place]int)
	for _, flow := range f.Flows {
		var index flowIndex
		for _, p := range flow.Reads {
			index.reads = append(index.reads, s.addRead(p))
		}
		for _, p := range flow.Writes {
			if p.Name == "" {
				continue
			}
			w := f.writeOf(p)
			i, ok := writtenAt[w]
			if !ok {
				i = len(s.written)
				writtenAt[w] = i
				s.written = append(s.written, w)
			}
			index.writes = append(index.writes, i)
		}
		s.flows = append(s.flows, index)
	}
	s.flowReads = len(s.reads)
	s.inReads = make([]bool, s.flowReads)
	for _, p := range f.Reads {
		if i := s.readIndex.find(s.reads, p); i >= 0 && i < s.flowReads {
			s.inReads[i] = true
		} else if i < 0 {
			s.addRead(p)
		}
	}
	s.met, s.out = make([]bool, s.flowReads), make([]bool, len(s.written))
	return s
}

// addRead is the index of p among the distinct reads, added when new.
func (s *Standing) addRead(p Place) int {
	if i := s.readIndex.find(s.reads, p); i >= 0 {
		return i
	}
	s.reads = append(s.reads, p)
	s.readIndex.add(s.reads, len(s.reads)-1)
	return len(s.reads) - 1
}

// PlacesEqual reports whether the two footprints read and write the same places
// by the same statements, so one Standing serves both.
func (f Footprint) PlacesEqual(g Footprint) bool {
	if !slices.Equal(f.Reads, g.Reads) || !slices.Equal(f.Writes, g.Writes) || len(f.Flows) != len(g.Flows) {
		return false
	}
	for i, flow := range f.Flows {
		if !slices.Equal(flow.Reads, g.Flows[i].Reads) || !slices.Equal(flow.Writes, g.Flows[i].Writes) {
			return false
		}
	}
	return true
}

// MeetsRead reports whether p meets a place among Reads, by meet, which may hold
// only of places p Conflicts with (a Relation's PlaceMeet does); so may MeetsWrite and WritesReading.
func (s *Standing) MeetsRead(p Place, meet func(p, q Place) bool) bool {
	return !s.readIndex.candidates(s.reads, p, func(i int) bool {
		return !(i >= s.flowReads || s.inReads[i]) || !meet(p, s.reads[i])
	})
}

// MeetsWrite reports whether p meets a place among Writes.
func (s *Standing) MeetsWrite(p Place, meet func(p, q Place) bool) bool {
	return !s.writeIndex.candidates(s.Writes, p, func(i int) bool { return !meet(p, s.Writes[i]) })
}

// WritesReading reports whether p meets a place among Reads, and if so the places
// the move writes standing on a read of a place met: the writes of the statements
// reading one, or every write of the move when a read outside its statements (a
// guard's) or a move described whole does. The places are valid until the next call.
func (s *Standing) WritesReading(p Place, meet func(p, q Place) bool) ([]Place, bool) {
	inFlow, met := false, false
	clear(s.met)
	s.readIndex.candidates(s.reads, p, func(i int) bool {
		if !meet(p, s.reads[i]) {
			return true
		}
		if i >= s.flowReads {
			met = true
			return true
		}
		s.met[i], inFlow = true, true
		met = met || s.inReads[i]
		return true
	})
	if !met {
		return nil, false
	}
	if !inFlow {
		return s.Writes, true
	}
	clear(s.out)
	s.writes = s.writes[:0]
	for _, flow := range s.flows {
		if !slices.ContainsFunc(flow.reads, func(i int) bool { return s.met[i] }) {
			continue
		}
		for _, i := range flow.writes {
			if !s.out[i] {
				s.out[i] = true
				s.writes = append(s.writes, s.written[i])
			}
		}
	}
	return s.writes, true
}

// writeOf is the move's write of the place a flow names, as the move holds it
// (a pin stamped with its performance), else the place as named.
func (f Footprint) writeOf(p Place) Place {
	for _, w := range f.Writes {
		if w.Sym == p.Sym && w.Name == p.Name {
			return w
		}
	}
	return p
}

// Dependent reports whether the two moves may not commute: a data race, both
// touching the bus (a send meeting an accept, two accepts competing for one message,
// two sends ordering it), both queuing a completion, convergence on one join or
// merge, creation meeting creation or an extent, routing meeting a structural
// write, or a dynamic target.
func (f Footprint) Dependent(g Footprint) bool {
	return f.DependentBy(g, Relation{})
}

// ChannelsMeet reports whether a message operation of one move may not commute
// with one of another: each channel with whether it sends.
type ChannelsMeet func(a Channel, aSends bool, b Channel, bSends bool) bool

// Relation is what is known of the executors two moves belong to. Channels decides
// which message operations meet, nil having every two meet. Apart marks two
// executors, each converging on control nodes of its own; Objects two run for two
// objects, each holding its own pins and state activity, and Held, where set, reports
// whether a direct place of the first move's and one of the second's are slots of different objects.
type Relation struct {
	Channels ChannelsMeet
	Apart    bool
	Objects  bool
	Held     func(p, q Place) bool
}

// DependentBy is Dependent under what rel knows of the moves' executors.
func (f Footprint) DependentBy(g Footprint, rel Relation) bool {
	if f.Dynamic || g.Dynamic {
		return true
	}
	if rel.placesMeet(f.Writes, g.Reads) || rel.placesMeet(f.Writes, g.Writes) || rel.placesMeet(f.Reads, g.Writes) {
		return true
	}
	if f.messagesMeet(g, rel.Channels) {
		return true
	}
	if f.Completion && g.Completion {
		return true
	}
	if f.Creates && (g.Creates || readsExtent(g.Reads)) || g.Creates && readsExtent(f.Reads) {
		return true
	}
	if f.Routes && rel.writesStructure(g.Writes) || g.Routes && rel.writesStructure(f.Writes) {
		return true
	}
	if rel.Apart {
		return false
	}
	for _, node := range f.Control {
		for _, other := range g.Control {
			if node == other {
				return true
			}
		}
	}
	return false
}

// PlacesMeet reports whether a place of the first move's, among as, may name the
// value of one of the second's, among bs.
func (rel Relation) PlacesMeet(as, bs []Place) bool { return rel.placesMeet(as, bs) }

func (rel Relation) placesMeet(as, bs []Place) bool {
	for _, a := range as {
		for _, b := range bs {
			if rel.PlaceMeet(a, b) {
				return true
			}
		}
	}
	return false
}

// PlaceMeet reports whether p, a place of the first move's, may name the value
// of q, a place of the second's.
func (rel Relation) PlaceMeet(p, q Place) bool {
	return p.Conflicts(q) && !rel.held(p, q)
}

// held reports whether two conflicting places, the first move's and the
// second's, are nonetheless two values.
func (rel Relation) held(p, q Place) bool {
	if !rel.Objects {
		return false
	}
	if p.Local || q.Local || p.State.Named() || q.State.Named() {
		return true
	}
	return p.Direct && q.Direct && rel.Held != nil && rel.Held(p, q)
}

// readsExtent reports whether a read may be of what objects exist: of anything
// but a state's activity, a pin or a declared feature.
func readsExtent(reads []Place) bool {
	for _, p := range reads {
		if !p.State.Named() && !p.Local && (p.Sym == nil || !isFeatureSymbol(p.Sym)) {
			return true
		}
	}
	return false
}

// writesStructure reports whether a write may change what a connection reaches:
// any but of an attribute or a state's activity, or of another executor's pin.
func (rel Relation) writesStructure(writes []Place) bool {
	for _, p := range writes {
		if p.State.Named() || p.Local && rel.Objects {
			continue
		}
		if p.Sym == nil || p.Sym.Kind != symbols.SymbolAttributeUsage {
			return true
		}
	}
	return false
}

// isFeatureSymbol reports whether the symbol is a usage, which holds values rather than classifying them.
func isFeatureSymbol(sym *symbols.Symbol) bool {
	_, usage := sym.Decl.(*ast.Usage)
	return usage
}

func (f Footprint) messagesMeet(g Footprint, meet ChannelsMeet) bool {
	if !f.messages() || !g.messages() {
		return false
	}
	if meet == nil {
		return true
	}
	return channelsMeet(f.Sends, true, g.Sends, true, meet) ||
		channelsMeet(f.Sends, true, g.Accepts, false, meet) ||
		channelsMeet(f.Accepts, false, g.Sends, true, meet) ||
		channelsMeet(f.Accepts, false, g.Accepts, false, meet)
}

func channelsMeet(as []Channel, aSends bool, bs []Channel, bSends bool, meet ChannelsMeet) bool {
	for _, a := range as {
		for _, b := range bs {
			if meet(a, aSends, b, bSends) {
				return true
			}
		}
	}
	return false
}

// messages reports whether the move sends or accepts a message.
func (f Footprint) messages() bool {
	return len(f.Sends) > 0 || len(f.Accepts) > 0
}

// String renders the footprint one clause per line, names sorted, for tests and
// the checker's report.
func (f Footprint) String() string {
	var b strings.Builder
	writePlaces := func(label string, places []Place) {
		if len(places) == 0 {
			return
		}
		names := make([]string, 0, len(places))
		for _, p := range places {
			names = append(names, p.String())
		}
		sort.Strings(names)
		fmt.Fprintf(&b, "%s: %s\n", label, strings.Join(names, ", "))
	}
	writeChannels := func(label string, channels []Channel) {
		if len(channels) == 0 {
			return
		}
		names := make([]string, 0, len(channels))
		for _, c := range channels {
			names = append(names, c.String())
		}
		sort.Strings(names)
		fmt.Fprintf(&b, "%s: %s\n", label, strings.Join(names, ", "))
	}
	writePlaces("reads", f.Reads)
	writePlaces("writes", f.Writes)
	writeChannels("sends", f.Sends)
	writeChannels("accepts", f.Accepts)
	if len(f.Control) > 0 {
		names := make([]string, 0, len(f.Control))
		for _, node := range f.Control {
			names = append(names, controlNodeName(node.Graph.Provenance.Node(node.ID)))
		}
		sort.Strings(names)
		fmt.Fprintf(&b, "control: %s\n", strings.Join(names, ", "))
	}
	if f.Completion {
		b.WriteString("completion\n")
	}
	if f.Creates {
		b.WriteString("creates\n")
	}
	if f.Routes {
		b.WriteString("routes\n")
	}
	if f.Dynamic {
		b.WriteString("dynamic\n")
	}
	return b.String()
}

func controlNodeName(node ast.Node) string {
	if name := getNodeName(node); name != "" {
		return name
	}
	return fmt.Sprintf("%T", node)
}

// freshSemantics builds an isolated resolver and semantic model over r's index
// so concurrent lazy footprint and order queries never mutate a shared graph model.
func freshSemantics(r *resolve.Resolver) (*resolve.Resolver, *semantics.Model) {
	if r == nil || r.Index() == nil {
		return nil, nil
	}
	fresh := resolve.New(r.Index())
	return fresh, semantics.NewModel(fresh)
}

// isolatedSemantics is a resolver and the semantic model attached to it that one query at
// a time reads, built together when a query first resolves a name or asks what a feature redefines.
type isolatedSemantics struct {
	index    *symbols.Index
	resolver *resolve.Resolver
	sem      *semantics.Model
}

// names is the resolver over the index with its model attached, nil without an index:
// a resolver answers inherited and redefined names only through the model.
func (s *isolatedSemantics) names() *resolve.Resolver {
	if s.resolver == nil && s.index != nil {
		s.resolver = resolve.New(s.index)
		s.sem = semantics.NewModel(s.resolver)
	}
	return s.resolver
}

// model is the semantic model over the resolver, nil without one.
func (s *isolatedSemantics) model() *semantics.Model {
	s.names()
	return s.sem
}

// querySemantics keeps one isolatedSemantics between the lazy footprint and order queries a
// graph answers once, held by one query at a time; one answered anew each time builds its own.
type querySemantics struct {
	idle atomic.Pointer[isolatedSemantics]
}

// take is the idle semantics over r's index, else a fresh one; done hands it back.
func (q *querySemantics) take(r *resolve.Resolver) (s *isolatedSemantics, done func()) {
	if s = q.idle.Swap(nil); s == nil {
		s = &isolatedSemantics{}
		if r != nil {
			s.index = r.Index()
		}
	}
	return s, func() { q.idle.Store(s) }
}

// Footprints is node → what advancing a token through the node may read, write,
// send, accept and converge on, for the model checker's independence relation.
// It is computed from the lowered graph on first use and shared by every caller.
func (g *ActionGraph) footprintList() []Footprint {
	g.footprintsOnce.Do(func() {
		g.footprints = make([]Footprint, len(g.nodes))
		declared := declaredFeatures(g)
		own, done := g.querySemantics().take(g.resolver)
		defer done()
		b := &footprintBuilder{own: own, graph: g, declared: declared}
		for id, node := range g.Provenance.nodes {
			if id != 0 {
				g.footprints[id] = b.footprintOf(node)
			}
		}
	})
	return g.footprints
}

// declaredFeatures is the declarations the graph's nodes hold as their own
// features, each to the node holding it.
func declaredFeatures(graph *ActionGraph) map[ast.Node]ast.Node {
	declared := make(map[ast.Node]ast.Node)
	for id, node := range graph.Provenance.nodes {
		for _, f := range graph.node(program.NodeID(tableIndex(id))).features {
			declared[f.Node] = node
		}
	}
	return declared
}

// footprintOf projects the footprint of one node from the graph's side tables.
func (b *footprintBuilder) footprintOf(node ast.Node) Footprint {
	b.aim(node)
	if nodePerformsAction(node) {
		// The performed action runs in an executor of its own; what it touches is its.
		b.footprint.Dynamic = true
	}
	b.statements(b.graph.bodyAt(node))
	b.features()
	b.bindings()
	b.flows()
	b.streams()
	b.accept()
	b.successions()
	b.control()
	return b.footprint
}

// BindingFootprints is node → what binding the node's own features, pins and
// accepted payload touches, apart from the statements its body runs: what a
// performance's inputs are bound from and where its outputs go. Computed on
// first use, as Footprints is.
func (g *ActionGraph) bindingFootprintList() []Footprint {
	g.bindingFootprintsOnce.Do(func() {
		g.bindingFootprints = make([]Footprint, len(g.nodes))
		declared := declaredFeatures(g)
		own, done := g.querySemantics().take(g.resolver)
		defer done()
		b := &footprintBuilder{own: own, graph: g, declared: declared}
		for id, node := range g.Provenance.nodes {
			if id == 0 {
				continue
			}
			b.aim(node)
			b.features()
			b.bindings()
			b.flows()
			b.streams()
			b.accept()
			g.bindingFootprints[id] = b.footprint
		}
	})
	return g.bindingFootprints
}

// nodePerformsAction reports whether a node performs an action declared elsewhere,
// which runs in an executor of its own.
func nodePerformsAction(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.PerformActionNode, *ast.ActionExecutionNode:
		return true
	case *ast.Usage:
		return performsAction(n)
	}
	return false
}

// nodeScopeOf returns the scope a node's own expressions resolve in: the
// namespace it owns, else the graph's.
func nodeScopeOf(graph *ActionGraph, node ast.Node) *symbols.Scope {
	if scope := graph.scopeAt(node); scope != nil {
		return scope
	}
	return graph.Scope
}

type footprintMode uint8

const (
	// footprintActionState is the default mode: graph-backed blocks delegate to FlowFootprint.
	footprintActionState footprintMode = iota
	// footprintCalcBody walks an invoked calc/analysis body with pruning and visitedCalcs intact.
	footprintCalcBody
	// footprintCalcOrder builds calc statement order locally without re-entering FlowFootprint.
	footprintCalcOrder
)

type footprintBuilder struct {
	// resolver reads a name the scope tree alone does not reach, nil for none.
	resolver *resolve.Resolver
	graph    *ActionGraph
	node     ast.Node
	scope    *symbols.Scope
	// declared is each node-held feature declaration to its node, and a body's
	// own declaration to nil: the places the footprint marks local.
	declared          map[ast.Node]ast.Node
	localDeclarations bool
	mode              footprintMode
	footprint         Footprint
	// expanded is each usage whose binding has been read, and how, so one is read
	// once however many expressions reach it; the root entry allocates nothing.
	expandedRoot expandedUsage
	expanded     []expandedUsage
	visitedCalcs map[ast.Node]bool
	// sem answers what a feature redefines, explicitly or by position; own is
	// where a builder given none takes it from, nil for a model of its own.
	sem *semantics.Model
	own *isolatedSemantics
}

// aim turns the builder to a node of its graph with nothing gathered, so one builder
// serves every node of a graph or statement of a list in turn.
func (b *footprintBuilder) aim(node ast.Node) {
	*b = footprintBuilder{resolver: b.resolver, sem: b.sem, own: b.own, graph: b.graph, declared: b.declared, mode: b.mode,
		node: node, scope: nodeScopeOf(b.graph, node)}
}

// ConstraintBodyFootprint projects the reads and writes of one constraint
// performance, marking declarations in its body-local scopes as local.
func ConstraintBodyFootprint(scope *symbols.Scope, stmts []Statement) Footprint {
	declared := make(map[ast.Node]ast.Node)
	var collect func(*symbols.Scope)
	collect = func(current *symbols.Scope) {
		if current == nil || !current.BodyLocal() {
			return
		}
		for _, member := range current.AllMembers() {
			if member != nil && member.Decl != nil {
				declared[member.Decl] = nil
			}
		}
		for _, child := range current.Children() {
			collect(child)
		}
	}
	collect(scope)
	builder := &footprintBuilder{scope: scope, declared: declared, localDeclarations: true}
	builder.statements(stmts)
	return builder.footprint
}

func (b *footprintBuilder) read(p Place) {
	b.footprint.Reads = appendPlace(b.footprint.Reads, p)
}

func (b *footprintBuilder) write(p Place) {
	b.footprint.Writes = appendPlace(b.footprint.Writes, p)
}

func appendPlace(places []Place, p Place) []Place {
	if p.Name == "" {
		return places
	}
	for _, have := range places {
		if have == p {
			return places
		}
	}
	return append(places, p)
}

// place resolves a written name to its place, and to the names its declaration
// redefines, so a redefining feature and the redefined one meet under either name.
// It returns the feature named, nil where the scope does not resolve it.
func (b *footprintBuilder) place(scope *symbols.Scope, segments []string, each func(Place)) *symbols.Symbol {
	return b.placeOutput(scope, segments, "", each)
}

func (b *footprintBuilder) placeOutput(scope *symbols.Scope, segments []string, selectedOutput string, each func(Place)) *symbols.Symbol {
	if len(segments) == 0 {
		return nil
	}
	name := segments[len(segments)-1]
	sym, _ := resolve.FeatureSymbolInScope(scope, segments)
	local := sym != nil && b.declaredByNode(sym)
	direct := len(segments) == 1
	var via *symbols.Symbol
	if !direct {
		via, _ = resolve.FeatureSymbolInScope(scope, segments[:len(segments)-1])
	}
	each(Place{Sym: sym, Name: name, Local: local, Direct: direct, Via: via})
	if sym == nil {
		return nil
	}
	if b.graph != nil && sym.Decl != nil && slices.Contains(b.graph.decls(), sym.Decl) {
		// A node named as a value is read by its outputs (`assign total := diff`).
		for _, p := range b.outputs(sym.Decl) {
			each(p)
		}
	}
	if sym.Kind == symbols.SymbolAlias && b.names() != nil {
		if target, ok := b.names().ResolveAliasTarget(sym); ok && target != nil && IsCalcUsageSymbol(target) {
			if !b.calcUsageSymbolFootprint(scope, target, via, selectedOutput, direct) {
				if usage, ok := target.Decl.(*ast.Usage); ok {
					b.calcUsage(target, usage)
				}
			}
			return sym
		}
	}
	if usage, ok := sym.Decl.(*ast.Usage); ok {
		for _, redefined := range redefinedNames(usage) {
			if redefined != name {
				each(Place{Sym: sym, Name: redefined, Local: local, Direct: direct, Via: via})
			}
		}
		if IsCalcUsageSymbol(sym) {
			if !b.calcUsageSymbolFootprint(scope, sym, via, selectedOutput, direct) {
				b.calcUsage(sym, usage)
			}
		} else {
			b.calcUsage(sym, usage)
		}
	}
	return sym
}

// readPlace adds a read of the feature segments name, and of what its value is
// computed from where an expression values it.
func (b *footprintBuilder) readPlace(scope *symbols.Scope, segments []string) {
	b.boundValue(b.place(scope, segments, b.read), len(segments) == 1)
}

func (b *footprintBuilder) readPlaceOutput(scope *symbols.Scope, segments []string, selectedOutput string) {
	b.boundValue(b.placeOutput(scope, segments, selectedOutput, b.read), len(segments) == 1)
}

// boundValue adds what reading a feature valued by an expression (`attribute y = x + 1`)
// evaluates: the places its expression reads, through features so valued in turn,
// since the value is computed from them as it is read (KerML 1.1 §7.3.4.2, a
// FeatureValue that is not initial binds the feature to its expression's result).
// Only a value-holding usage is so read: a behavior usage's value is what it
// performs, read by its outputs, a calc usage's members by calcUsage; an initial
// or default value is written once, not computed on read, and adds nothing. A
// parameter is so read only directly, as the running performance's own: through
// a chain it is another performance's, whose result the performance computes.
func (b *footprintBuilder) boundValue(sym *symbols.Symbol, direct bool) {
	if sym == nil {
		return
	}
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || (!direct && (usage.Direction != ast.DirNone || usage.IsResult)) {
		return
	}
	switch usage.Kind {
	case ast.UsagePart, ast.UsageAttribute, ast.UsageItem, ast.UsageOccurrence,
		ast.UsageIndividual, ast.UsageEnumeration:
	default:
		return
	}
	if usage.Value != nil && !valueIsBinding(usage.Value, usage.ValueIsInitial, usage.ValueIsDefault) {
		return
	}
	if !b.enter(usage, direct) {
		return
	}
	if usage.Value == nil {
		// A redefining feature valued by nothing of its own is bound as the one it
		// redefines is (`attribute :>> y;` over `attribute y = x + 1`), explicitly or
		// as a parameter at the same position.
		for _, p := range b.redefinitions(sym, usage) {
			b.boundValue(p, direct)
		}
		return
	}
	scope := sym.Scope
	if scope == nil {
		scope = sym.OwnerScope
	}
	if scope == nil {
		scope = b.scope
	}
	b.reads(scope, usage.Value)
}

// names is the resolver the builder was given, else the one its isolated semantics hold.
func (b *footprintBuilder) names() *resolve.Resolver {
	if b.resolver == nil && b.own != nil {
		b.resolver = b.own.names()
	}
	return b.resolver
}

// semantics is the model the builder was given, else a fresh isolated one, nil without a resolver.
func (b *footprintBuilder) semantics() *semantics.Model {
	if b.sem == nil && b.own != nil {
		b.resolver, b.sem = b.own.names(), b.own.model()
	}
	if b.sem == nil && b.resolver != nil {
		if b.resolver.Index() != nil {
			b.resolver, b.sem = freshSemantics(b.resolver)
		} else {
			b.sem = semantics.NewModel(b.resolver)
		}
	}
	if b.sem == nil && b.graph != nil {
		b.resolver, b.sem = freshSemantics(b.graph.resolver)
	}
	return b.sem
}

// expandedUsage is a usage whose binding the builder has read, directly or through a chain.
type expandedUsage struct {
	usage  *ast.Usage
	direct bool
}

// enter records that usage's binding is read, false when it already was: what it
// reads is the same from every expression reaching it, and a cyclic one stops.
func (b *footprintBuilder) enter(usage *ast.Usage, direct bool) bool {
	key := expandedUsage{usage: usage, direct: direct}
	if key == b.expandedRoot || slices.Contains(b.expanded, key) {
		return false
	}
	if b.expandedRoot.usage == nil {
		b.expandedRoot = key
	} else {
		b.expanded = append(b.expanded, key)
	}
	return true
}

// redefinitions are the features sym redefines, explicitly or as a parameter at
// the same position, by the semantic model when there is one.
func (b *footprintBuilder) redefinitions(sym *symbols.Symbol, usage *ast.Usage) []*symbols.Symbol {
	if sem := b.semantics(); sem != nil {
		if redefined := sem.RedefinedFeatures(sym); len(redefined) > 0 {
			return redefined
		}
		return sem.ImplicitParameterRedefinitions(sym)
	}
	var redefined []*symbols.Symbol
	for _, rel := range usage.Relationships {
		if rel != nil && rel.Kind == ast.RelRedefines {
			if p := b.redefined(sym, rel.Target); p != nil {
				redefined = append(redefined, p)
			}
		}
	}
	return redefined
}

// redefined is the feature a redefinition of sym names by target, declared in a
// general of sym's owner, found from the scope tree alone: nil when the
// declarations do not reach it, and for a feature chain, which a resolver decides.
func (b *footprintBuilder) redefined(sym *symbols.Symbol, target ast.Node) *symbols.Symbol {
	qname := ast.AsQualifiedName(target)
	if qname == nil || len(qname.Parts) == 0 {
		return nil
	}
	segments := make([]string, len(qname.Parts))
	for i, part := range qname.Parts {
		segments[i] = part.Text
	}
	for _, general := range resolve.GeneralBodies(sym.OwnerScope) {
		if redefined, ok := resolve.FeatureSymbolInScope(general, segments); ok && redefined != nil && redefined != sym {
			return redefined
		}
	}
	return nil
}

// calcUsage adds what reading a calc usage evaluates: the values its members
// bind, and its body, which reads beyond them.
func (b *footprintBuilder) calcUsage(sym *symbols.Symbol, usage *ast.Usage) {
	switch usage.Kind {
	case ast.UsageCalc, ast.UsageAnalysisCase, ast.UsageVerificationCase:
	default:
		return
	}
	b.footprint.Dynamic = true
	if !b.enter(usage, true) {
		return
	}
	scope := sym.Scope
	if scope == nil {
		scope = b.scope
	}
	for _, member := range usage.Members {
		if u, ok := unwrapMembership(member).(*ast.Usage); ok {
			b.reads(scope, u.Value)
		}
	}
}

// path adds a feature reached through a chain: each names the feature at its end,
// and every prefix is read, since a write to one changes what the chain reaches.
// It returns the feature at the chain's end, nil where the scope does not resolve it.
func (b *footprintBuilder) path(scope *symbols.Scope, segments []string, each func(Place)) *symbols.Symbol {
	for n := 1; n < len(segments); n++ {
		b.readPlaceOutput(scope, segments[:n], segments[n])
	}
	return b.place(scope, segments, each)
}

// address adds what routing a send reads: every feature its target path leads
// through and the port or receiver it ends at, chained or qualified.
func (b *footprintBuilder) address(scope *symbols.Scope, target string, chained bool) {
	if target == "" {
		return
	}
	separator := "::"
	if chained {
		separator = "."
	}
	b.boundValue(b.path(scope, strings.Split(target, separator), b.read), false)
}

// declaredByNode reports whether sym is a feature some node of the graph declares.
func (b *footprintBuilder) declaredByNode(sym *symbols.Symbol) bool {
	_, declared := b.declared[sym.Decl]
	return declared
}

// reads adds every feature an expression reads. A chain from a computed base, an
// invocation of a behavior the model declares and a constructor are dynamic.
func (b *footprintBuilder) reads(scope *symbols.Scope, expr ast.Node) {
	switch e := expr.(type) {
	case nil:
	case *ast.LiteralBool, *ast.LiteralString, *ast.LiteralInteger, *ast.LiteralReal,
		*ast.LiteralInfinity, *ast.NullExpr, *ast.MetadataAccessExpr, *ast.CastExpr:
	case *ast.FeatureReference:
		b.readName(scope, e.Name)
	case *ast.QualifiedName:
		b.readName(scope, e)
	case *ast.FeatureChainExpr:
		base, segments := flattenChain(e)
		if ref, ok := base.(*ast.FeatureReference); ok && ref.Name != nil && len(segments) > 0 {
			if len(ref.Name.Parts) == 1 {
				chain := append([]string{ref.Name.Parts[0].Text}, segments...)
				b.boundValue(b.path(scope, chain, b.read), false)
				// Follow inherited calc-usage chain prefixes not visible in lexical scope.
				if _, found := resolve.FeatureSymbolInScope(scope, chain[:1]); !found && b.names() != nil {
					prefix := &ast.QualifiedName{Parts: []ast.NameSegment{{Text: chain[0]}}}
					if part, ok := b.names().ReadQualified(scope, prefix).Symbol(); ok && part != nil {
						if target := b.calcUsageTarget(part); target != nil {
							if !b.calcUsageSymbolFootprint(scope, target, nil, chain[1], true) {
								if usage, ok := target.Decl.(*ast.Usage); ok {
									b.calcUsage(target, usage)
								}
							}
						}
					}
				}
				return
			}
			// Qualified calc-usage chain (e.g. Base::measure.reading or Run::measure.target.level).
			if b.names() != nil {
				if part, ok := b.names().ReadQualified(scope, ref.Name).Symbol(); ok && part != nil {
					if target := b.calcUsageTarget(part); target != nil {
						if !b.calcUsageSymbolFootprint(scope, target, nil, segments[0], false) {
							if usage, ok := target.Decl.(*ast.Usage); ok {
								b.calcUsage(target, usage)
							}
						}
						if len(segments) > 1 {
							if targetScope := declScope(target); targetScope != nil {
								b.boundValue(b.path(targetScope, segments, b.read), false)
							} else {
								b.footprint.Dynamic = true
							}
						}
						return
					}
				}
			}
		}
		b.footprint.Dynamic = true
		b.reads(scope, base)
	case *ast.OperatorExpr:
		for _, operand := range e.Operands {
			b.reads(scope, operand)
		}
	case *ast.IndexExpr:
		b.reads(scope, e.Operand)
		b.reads(scope, e.Index)
	case *ast.SequenceExpr:
		for _, element := range e.Elements {
			b.reads(scope, element)
		}
	case *ast.CollectExpr:
		b.reads(scope, e.Operand)
		if !isLiteralEmptyCollection(e.Operand) {
			b.reads(scope, e.Body)
			b.libraryCallbackArg(scope, e.Body, 1)
		} else if _, isBody := e.Body.(*ast.BodyExpr); !isBody {
			b.reads(scope, e.Body)
		}
	case *ast.SelectExpr:
		b.reads(scope, e.Operand)
		if !isLiteralEmptyCollection(e.Operand) {
			b.reads(scope, e.Body)
			b.libraryCallbackArg(scope, e.Body, 1)
		} else if _, isBody := e.Body.(*ast.BodyExpr); !isBody {
			b.reads(scope, e.Body)
		}
	case *ast.ConstructorExpr:
		// Constructing an object extends its type's extent and may start classifier behaviors.
		if plainType(scope, e.Type) {
			b.footprint.Creates = true
		} else {
			b.footprint.Dynamic = true
		}
		for _, arg := range e.Args {
			b.reads(scope, arg)
		}
		for _, arg := range e.NamedArgs {
			b.reads(scope, arg.Value)
		}
	case *ast.InvocationExpr:
		cbArity := b.controlCallbackArity(scope, e.Type)
		collection := invocationCollectionArg(e)
		emptyCollection := isLiteralEmptyCollection(collection)
		skipCallbacks := cbArity > 0 && callbackNeverInvoked(cbArity, collection)
		readCallbackArg := func(arg ast.Node) {
			if !skipCallbacks {
				b.reads(scope, arg)
				return
			}
			// Over an empty collection, runtime bodyOver returns before denotedBody.
			if emptyCollection {
				return
			}
			// Singleton reduce skips BodyExpr (even inside SequenceExpr) but walks setup expressions.
			b.readSingletonReducerArg(scope, arg)
		}
		b.reads(scope, e.Operand)
		for i, arg := range e.Args {
			if e.Operand != nil || i > 0 {
				readCallbackArg(arg)
				continue
			}
			b.reads(scope, arg)
		}
		for _, arg := range e.NamedArgs {
			isCollection := arg.Name != nil && len(arg.Name.Parts) == 1 && arg.Name.Parts[0].Text == "collection"
			if !isCollection {
				readCallbackArg(arg.Value)
				continue
			}
			b.reads(scope, arg.Value)
		}
		if b.invokedCalcFootprint(scope, e) {
			// Semantic library calcs return early from invokedCalcFootprint; still inspect callback args.
			if !skipCallbacks && b.isPureLibraryInvocation(scope, e.Type) {
				b.libraryCallbackArgs(scope, e)
			}
		} else if b.isPureLibraryInvocation(scope, e.Type) {
			if !skipCallbacks {
				b.libraryCallbackArgs(scope, e)
			}
		} else if !plainType(scope, e.Type) {
			b.footprint.Dynamic = true
		}
	case *ast.BodyExpr:
		for _, param := range e.Params {
			b.reads(scope, param.Value)
		}
		for _, member := range e.Members {
			if u, ok := unwrapMembership(member).(*ast.Usage); ok {
				b.reads(scope, u.Value)
			}
		}
		b.reads(scope, e.Result)
	default:
		b.footprint.Dynamic = true
	}
}

// readName adds the read of a written name: a plain name as the place it resolves
// to, a qualified name by its last segment.
func (b *footprintBuilder) readName(scope *symbols.Scope, qn *ast.QualifiedName) {
	if qn == nil || len(qn.Parts) == 0 {
		return
	}
	if len(qn.Parts) == 1 {
		if sym, found := resolve.FeatureSymbolInScope(scope, []string{qn.Parts[0].Text}); found || b.names() == nil {
			b.readPlace(scope, []string{qn.Parts[0].Text})
			if found && b.fallsThrough(sym) {
				b.readPlace(b.graph.Scope, []string{qn.Parts[0].Text})
			}
			return
		}
	}
	name := qn.Parts[len(qn.Parts)-1].Text
	if b.names() != nil {
		// Follow calc-usage prefixes (e.g. measure::reading), mirroring runtime calcUsageQualifier.
		var prevSym *symbols.Symbol
		for i := 1; i < len(qn.Parts); i++ {
			prefix := &ast.QualifiedName{Global: qn.Global, Parts: qn.Parts[:i]}
			if part, ok := b.names().ReadQualified(scope, prefix).Symbol(); ok && part != nil {
				if target := b.calcUsageTarget(part); target != nil {
					var receiver *symbols.Symbol
					if i > 1 && prevSym != nil {
						if _, isUsage := prevSym.Decl.(*ast.Usage); isUsage {
							receiver = prevSym
						}
					}
					if !b.calcUsageSymbolFootprint(scope, target, receiver, qn.Parts[i].Text, i == 1) {
						if usage, ok := target.Decl.(*ast.Usage); ok {
							b.calcUsage(target, usage)
						}
					}
				}
				prevSym = part
			} else {
				prevSym = nil
			}
		}
		if sym, ok := b.names().ReadQualified(scope, qn).Symbol(); ok && sym != nil {
			b.read(Place{Sym: sym, Name: name, Local: b.declaredByNode(sym), Direct: len(qn.Parts) == 1})
			b.boundValue(sym, len(qn.Parts) == 1)
			if target := b.calcUsageTarget(sym); target != nil {
				if usage, ok := target.Decl.(*ast.Usage); ok && b.isZeroArgCalcUsage(target, usage) {
					var receiver *symbols.Symbol
					if len(qn.Parts) > 1 && prevSym != nil {
						if _, isUsage := prevSym.Decl.(*ast.Usage); isUsage {
							receiver = prevSym
						}
					}
					if !b.calcUsageSymbolFootprint(scope, target, receiver, "", len(qn.Parts) == 1) {
						b.calcUsage(target, usage)
					}
				}
			}
			return
		}
	}
	b.read(Place{Name: name})
}

func (b *footprintBuilder) calcUsageTarget(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil {
		return nil
	}
	if sym.Kind == symbols.SymbolAlias && b.names() != nil {
		if target, ok := b.names().ResolveAliasTarget(sym); ok && target != nil {
			sym = target
		}
	}
	if IsCalcUsageSymbol(sym) {
		return sym
	}
	return nil
}

// isZeroArgCalcUsage reports whether sym is a calc/analysis/verification usage with no input parameters.
func (b *footprintBuilder) isZeroArgCalcUsage(sym *symbols.Symbol, usage *ast.Usage) bool {
	if !IsCalcUsageSymbol(sym) || usage == nil {
		return false
	}
	sem := b.semantics()
	if sem == nil {
		return false
	}
	calc, _ := ToCalc(sym, CalcEnv{
		Semantics: sem,
		Resolver:  b.names(),
		Realized: func(s *symbols.Symbol) bool {
			return b.names() != nil && b.names().Index() != nil && b.names().Index().LibraryTier(s).Semantic()
		},
	})
	return len(calc.Params) == 0
}

type calcAttrBinding struct {
	usage *ast.Usage
	scope *symbols.Scope
}

func isDynamicCalcMember(u *ast.Usage) bool {
	return u.Kind.IsAction() || u.Kind == ast.UsageState ||
		u.Kind == ast.UsagePart || u.Kind == ast.UsageItem ||
		u.Kind == ast.UsageOccurrence || u.Kind == ast.UsageConnection ||
		u.Kind == ast.UsageAllocation || u.Kind == ast.UsagePort ||
		u.Kind == ast.UsageInterface || u.Kind == ast.UsageFlow
}

func suppliedCalcParams(calc *program.Calc, e *ast.InvocationExpr) map[string]bool {
	supplied := make(map[string]bool)
	if len(e.NamedArgs) > 0 {
		for _, arg := range e.NamedArgs {
			if arg.Name == nil || len(arg.Name.Parts) == 0 {
				continue
			}
			raw := arg.Name.Parts[len(arg.Name.Parts)-1].Text
			supplied[program.Canonical(calc.Aliases, raw)] = true
		}
		return supplied
	}
	positional := len(e.Args)
	if e.Operand != nil {
		positional++
	}
	for i := 0; i < positional && i < len(calc.Params); i++ {
		supplied[calc.Params[i].Name] = true
	}
	return supplied
}

func readMatchesCalcParam(r Place, p program.CalcParam, aliases map[string]string) bool {
	if r.Sym != nil {
		if r.Sym == p.Sym {
			return true
		}
		for _, d := range p.Declarations {
			if d.Feature == r.Sym {
				return true
			}
		}
		return false
	}
	if r.Via != nil {
		return false
	}
	return r.Name != "" && program.Canonical(aliases, r.Name) == p.Name
}

func readMatchesCalcOutput(r Place, out program.CalcOutput, aliases map[string]string) bool {
	if r.Sym != nil {
		for _, d := range out.Declarations {
			if d.Feature == r.Sym {
				return true
			}
		}
		return false
	}
	if r.Via != nil {
		return false
	}
	return r.Name != "" && out.Name != "" && program.Canonical(aliases, r.Name) == out.Name
}

func bareBoolLiteral(node ast.Node) (bool, bool) {
	if lit, ok := node.(*ast.LiteralBool); ok {
		return lit.Value, true
	}
	return false, false
}

func statementAlwaysReturns(stmt Statement) bool {
	switch s := stmt.(type) {
	case Return:
		return true
	case Block:
		return alwaysReturns(s.Steps())
	case If:
		if cond, ok := bareBoolLiteral(s.condition); ok {
			if cond {
				return alwaysReturns(s.Then.Steps())
			}
			return s.Else != nil && alwaysReturns(s.Else.Steps())
		}
		return alwaysReturns(s.Then.Steps()) && s.Else != nil && alwaysReturns(s.Else.Steps())
	case Loop:
		if s.Kind == ast.LoopUntil {
			return alwaysReturns(s.Body.Steps())
		}
		if s.Kind == ast.LoopWhile {
			if cond, ok := bareBoolLiteral(s.condition); ok && cond {
				return alwaysReturns(s.Body.Steps())
			}
		}
	}
	return false
}

func alwaysReturns(stmts []Statement) bool {
	for _, stmt := range stmts {
		if statementAlwaysReturns(stmt) {
			return true
		}
	}
	return false
}

func unreachableAfterReturns(stmts []Statement, order *StatementOrder, skipOutputBindings bool) []bool {
	unreachable := make([]bool, len(stmts))
	isSkipped := func(idx int) bool {
		if skipOutputBindings {
			if ret, ok := stmts[idx].(Return); ok && isOutputBinding(ret.node) {
				return true
			}
		}
		return order != nil && order.Skipped(idx)
	}
	isFixed := func(idx int) bool {
		if isSkipped(idx) {
			return false
		}
		if order != nil && idx < len(order.fixed) {
			return order.fixed[idx]
		}
		return keepsPlace(stmts[idx])
	}
	for i, stmt := range stmts {
		if isSkipped(i) || unreachable[i] {
			continue
		}
		if !statementAlwaysReturns(stmt) {
			continue
		}
		if isFixed(i) || (order != nil && order.Sequenced()) {
			for j := i + 1; j < len(stmts); j++ {
				unreachable[j] = true
			}
			continue
		}
		if order != nil && i < len(order.before) {
			for j, after := range order.before[i] {
				if after && j < len(stmts) {
					unreachable[j] = true
				}
			}
		}
		for k := i + 1; k < len(stmts); k++ {
			if isFixed(k) {
				for j := k; j < len(stmts); j++ {
					unreachable[j] = true
				}
				break
			}
		}
	}
	return unreachable
}

func designatedCalcOutput(calc *program.Calc) (program.CalcOutput, bool) {
	if calc.Result != 0 {
		return program.CalcOutput{Name: program.ResultOutputName, Value: calc.Result, Owner: calc.Sym, IsResult: true}, true
	}
	var valued []program.CalcOutput
	for _, out := range calc.Outputs {
		if out.IsResult {
			if out.Value == 0 {
				break
			}
			return out, true
		}
		if out.Value != 0 || calc.BodyOutputs[out.Name] {
			valued = append(valued, out)
		}
	}
	if len(valued) == 1 && valued[0].Value != 0 {
		return valued[0], true
	}
	return program.CalcOutput{}, false
}

func (b *footprintBuilder) resolveInvokedDecl(scope *symbols.Scope, qn *ast.QualifiedName, dispatchInherited bool) (ast.Node, *symbols.Scope, bool) {
	if qn == nil {
		return nil, nil, false
	}
	var sym *symbols.Symbol
	if b.names() != nil {
		var unique *symbols.Symbol
		for _, c := range b.names().InvocationCandidates(scope, qn) {
			if c == nil {
				continue
			}
			if c.Kind == symbols.SymbolAlias {
				if target, ok := b.names().ResolveAliasTarget(c); ok && target != nil {
					c = target
				}
			}
			if unique == nil {
				unique = c
			} else if unique != c {
				return nil, nil, false
			}
		}
		sym = unique
	}
	if sym == nil {
		if decl, defScope, ok := resolve.TypeDeclInScope(scope, qn); ok {
			if defScope != nil {
				sym = defScope.Owner()
			}
			if sym == nil {
				return decl, defScope, true
			}
		} else if b.names() != nil {
			if s, ok := b.names().ResolveInvocationName(scope, qn); ok && s != nil {
				sym = s
			}
		}
	}
	if sym != nil && sym.Kind == symbols.SymbolAlias && b.names() != nil {
		if target, ok := b.names().ResolveAliasTarget(sym); ok && target != nil {
			sym = target
		}
	}
	if sym == nil || sym.Decl == nil {
		return nil, nil, false
	}
	if dispatchInherited {
		var ok bool
		sym, ok = b.inheritedInvocationTarget(scope, sym)
		if !ok || sym == nil || sym.Decl == nil {
			return nil, nil, false
		}
	}
	return sym.Decl, sym.Scope, true
}

// inheritedInvocationTarget mirrors runtime Context.inheritedFeature via InheritanceMasked
// and NamingRedefiner (skipping named overrides where NamingRedefiner is nil).
func (b *footprintBuilder) inheritedInvocationTarget(scope *symbols.Scope, sym *symbols.Symbol) (*symbols.Symbol, bool) {
	sem := b.semantics()
	if sem == nil || sym == nil {
		return sym, true
	}
	dispatch := func(start *symbols.Scope) *symbols.Symbol {
		for sc := start; sc != nil; sc = sc.Parent() {
			owner := sc.Owner()
			if owner == nil || !sem.InheritanceMasked(owner, sym) {
				continue
			}
			if redefiner := sem.NamingRedefiner(owner, sym); redefiner != nil {
				return redefiner
			}
		}
		return nil
	}
	if target := dispatch(scope); target != nil {
		return target, true
	}
	if b.mode != footprintCalcBody && b.graph != nil && b.graph.Scope != nil {
		if target := dispatch(b.graph.Scope); target != nil {
			return target, true
		}
	}
	return sym, true
}

// invokedCalcFootprint is per definition (not per call site): never misses a read; folds only bare
// boolean literals and prunes direct-Return or BodyOrder-sequenced successors of returning steps.
func (b *footprintBuilder) invokedCalcFootprint(scope *symbols.Scope, e *ast.InvocationExpr) bool {
	return b.invokedCalcFootprintWithDispatch(scope, e, true)
}

func (b *footprintBuilder) invokedCalcFootprintWithDispatch(scope *symbols.Scope, e *ast.InvocationExpr, dispatchInherited bool) bool {
	decl, defScope, ok := b.resolveInvokedDecl(scope, e.Type, dispatchInherited)
	if !ok || defScope == nil || !IsCalcDecl(decl) {
		return false
	}
	return b.calcDeclFootprint(decl, defScope, e, "", nil)
}

func (b *footprintBuilder) receiverOwnsFeature(receiver, feat *symbols.Symbol) bool {
	if receiver == nil || feat == nil || feat.OwnerScope == nil {
		return false
	}
	owner := feat.OwnerScope.Owner()
	if owner == nil || owner.Kind == symbols.SymbolPackage {
		return false
	}
	if owner == receiver {
		return true
	}
	sem := b.semantics()
	if sem == nil {
		return false
	}
	for _, rt := range sem.FeatureTypes(receiver) {
		if rt == owner || slices.Contains(sem.AllSupertypes(rt), owner) {
			return true
		}
	}
	return false
}

func (b *footprintBuilder) receiverRedefiner(receiver, sym *symbols.Symbol) (*symbols.Symbol, bool) {
	sem := b.semantics()
	if sem == nil || receiver == nil || sym == nil {
		return sym, true
	}
	if u, ok := receiver.Decl.(*ast.Usage); ok && (u.IsReference || u.Direction != ast.DirNone) {
		return nil, false
	}
	check := func(owner *symbols.Symbol) *symbols.Symbol {
		if owner == nil || !sem.InheritanceMasked(owner, sym) {
			return nil
		}
		return sem.NamingRedefiner(owner, sym)
	}
	if target := check(receiver); target != nil {
		return target, true
	}
	for _, rt := range sem.FeatureTypes(receiver) {
		if target := check(rt); target != nil {
			return target, true
		}
	}
	return sym, true
}

func (b *footprintBuilder) calcUsageSymbolFootprint(scope *symbols.Scope, sym, receiver *symbols.Symbol, selectedOutput string, dispatchInherited bool) bool {
	if sym == nil {
		return false
	}
	target := sym
	if receiver != nil {
		var ok bool
		target, ok = b.receiverRedefiner(receiver, sym)
		if !ok {
			b.footprint.Dynamic = true
			return true
		}
	} else if dispatchInherited {
		var ok bool
		target, ok = b.inheritedInvocationTarget(scope, sym)
		if !ok {
			b.footprint.Dynamic = true
			return true
		}
	}
	if target == nil || target.Decl == nil || !IsCalcDecl(target.Decl) {
		return false
	}
	defScope := declScope(target)
	if defScope == nil {
		return false
	}
	return b.calcDeclFootprint(target.Decl, defScope, &ast.InvocationExpr{}, selectedOutput, receiver)
}

func (b *footprintBuilder) calcDeclFootprint(decl ast.Node, defScope *symbols.Scope, e *ast.InvocationExpr, selectedOutput string, receiver *symbols.Symbol) bool {
	sym := defScope.Owner()
	if sym != nil && b.names() != nil && b.names().Index() != nil && b.names().Index().LibraryTier(sym).Semantic() {
		return true
	}
	// Function-valued parameters and refs are bound at runtime (e.g. closures); keep Dynamic.
	if usage, ok := decl.(*ast.Usage); ok && (usage.Direction != ast.DirNone || usage.IsReference) {
		b.footprint.Dynamic = true
		return true
	}
	sem := b.semantics()
	if sym == nil || sem == nil {
		return false
	}
	if b.visitedCalcs[decl] {
		b.footprint.Dynamic = true
		return true
	}
	if b.visitedCalcs == nil {
		b.visitedCalcs = make(map[ast.Node]bool)
	}
	b.visitedCalcs[decl] = true
	defer delete(b.visitedCalcs, decl)

	env := CalcEnv{
		Semantics: sem,
		Resolver:  b.names(),
		Realized: func(s *symbols.Symbol) bool {
			return b.names() != nil && b.names().Index() != nil && b.names().Index().LibraryTier(s).Semantic()
		},
	}
	calc, trees := ToCalc(sym, env)
	if calc.FlowBody || calc.PerformsActions || calc.StatesFlow {
		b.footprint.Dynamic = true
		return true
	}

	owned := make(map[ast.Node]bool)
	effectiveAttr := make(map[*symbols.Symbol]calcAttrBinding)
	for _, link := range calc.Chain {
		if libraryDeclared(link, env) {
			continue
		}
		linkScope := declScope(link)
		for _, member := range UnwrappedDeclMembers(link.Decl) {
			inner, isUsage := member.(*ast.Usage)
			if !isUsage {
				continue
			}
			if isDynamicCalcMember(inner) {
				b.footprint.Dynamic = true
				return true
			}
			owned[inner] = true
			if inner.Kind != ast.UsageAttribute || inner.Value == nil || inner.IsResult ||
				inner.Direction == ast.DirIn || inner.Direction == ast.DirInOut {
				continue
			}
			memberSym := memberSymbol(linkScope, inner)
			if memberSym == nil {
				continue
			}
			binding := calcAttrBinding{usage: inner, scope: linkScope}
			effectiveAttr[memberSym] = binding
			for _, redefined := range sem.AllRedefinedFeatures(memberSym) {
				effectiveAttr[redefined] = binding
			}
		}
	}

	sub := &footprintBuilder{
		resolver:          b.names(),
		graph:             b.graph,
		node:              decl,
		scope:             defScope,
		sem:               sem,
		declared:          make(map[ast.Node]ast.Node),
		localDeclarations: true,
		mode:              footprintCalcBody,
		visitedCalcs:      b.visitedCalcs,
	}
	for node := range owned {
		if u, isUsage := node.(*ast.Usage); isUsage {
			sub.enter(u, true)
			sub.enter(u, false)
		}
	}

	unreachable := unreachableAfterReturns(trees.Body, trees.BodyOrder, true)
	for i, stmt := range trees.Body {
		if unreachable[i] {
			continue
		}
		if ret, ok := stmt.(Return); ok && isOutputBinding(ret.node) {
			continue
		}
		sub.statement(stmt)
	}
	walkedOutput := make(map[string]bool)
	if !alwaysReturns(trees.Steps) {
		if out, ok := designatedCalcOutput(calc); ok && out.Value != 0 {
			if out.Name != "" {
				walkedOutput[out.Name] = true
			}
			sub.reads(declScope(out.Owner), trees.Exprs.Tree(out.Value))
		}
	}
	supplied := suppliedCalcParams(calc, e)
	walkedAttr := make(map[*ast.Usage]bool)
	walkedParam := make(map[string]bool)
	if selectedOutput != "" {
		selected := selectedOutput
		if alias, ok := calc.Aliases[selectedOutput]; ok {
			selected = alias
		}
		for _, out := range calc.Outputs {
			if out.Value == 0 || walkedOutput[out.Name] || out.Name != selected {
				continue
			}
			walkedOutput[out.Name] = true
			sub.reads(declScope(out.Owner), trees.Exprs.Tree(out.Value))
		}
		for _, p := range calc.Params {
			if p.Default == 0 || supplied[p.Name] || walkedParam[p.Name] || p.Name != selected {
				continue
			}
			walkedParam[p.Name] = true
			sub.reads(declScope(p.Owner), trees.Exprs.Tree(p.Default))
		}
	}
	for progress := true; progress; {
		progress = false
		reads := slices.Clone(sub.footprint.Reads)
		for _, r := range reads {
			if r.Sym != nil {
				if attr, found := effectiveAttr[r.Sym]; found && !walkedAttr[attr.usage] {
					walkedAttr[attr.usage] = true
					progress = true
					sub.reads(attr.scope, attr.usage.Value)
				}
			}
			for _, out := range calc.Outputs {
				if out.Value == 0 || walkedOutput[out.Name] {
					continue
				}
				if readMatchesCalcOutput(r, out, calc.Aliases) {
					walkedOutput[out.Name] = true
					progress = true
					sub.reads(declScope(out.Owner), trees.Exprs.Tree(out.Value))
				}
			}
			for _, p := range calc.Params {
				if p.Default == 0 || supplied[p.Name] || walkedParam[p.Name] {
					continue
				}
				if readMatchesCalcParam(r, p, calc.Aliases) {
					walkedParam[p.Name] = true
					progress = true
					sub.reads(declScope(p.Owner), trees.Exprs.Tree(p.Default))
				}
			}
		}
	}

	b.visitedCalcs = sub.visitedCalcs
	if sub.footprint.Creates {
		b.footprint.Creates = true
	}
	if sub.footprint.Routes {
		b.footprint.Routes = true
	}
	if sub.footprint.Dynamic {
		b.footprint.Dynamic = true
		return true
	}
	for _, r := range sub.footprint.Reads {
		if r.Local || (r.Sym != nil && owned[r.Sym.Decl]) {
			continue
		}
		if receiver != nil && r.Via == nil && b.receiverOwnsFeature(receiver, r.Sym) {
			r.Via = receiver
			r.Direct = false
		}
		b.read(r)
	}
	for _, w := range sub.footprint.Writes {
		if w.Local || (w.Sym != nil && owned[w.Sym.Decl]) || (w.Sym == nil && w.Name == "result") {
			continue
		}
		if receiver != nil && w.Via == nil && b.receiverOwnsFeature(receiver, w.Sym) {
			w.Via = receiver
			w.Direct = false
		}
		b.write(w)
	}
	b.footprint.Sends = append(b.footprint.Sends, sub.footprint.Sends...)
	b.footprint.Accepts = append(b.footprint.Accepts, sub.footprint.Accepts...)
	return true
}

// isPureLibraryInvocation reports whether qn resolves strictly to a semantic standard-library
// function (never a user behavior, alias, predicate, or unresolved target when stdlib is loaded).
func (b *footprintBuilder) isPureLibraryInvocation(scope *symbols.Scope, qn *ast.QualifiedName) bool {
	if qn == nil {
		return false
	}
	if b.names() == nil || b.names().Index() == nil {
		_, _, ok := resolve.TypeDeclInScope(scope, qn)
		return !ok
	}
	idx := b.names().Index()
	if cands := b.names().InvocationCandidates(scope, qn); len(cands) > 0 {
		for _, sym := range cands {
			if sym == nil || !idx.LibraryTier(sym).Semantic() {
				return false
			}
		}
		return true
	}
	if sym, ok := b.names().ReadQualified(scope, qn).Symbol(); ok && sym != nil {
		return idx.LibraryTier(sym).Semantic()
	}
	return false
}

// controlCallbackArity returns the applyBody callback arity for semantic ControlFunctions
// higher-order ops (2 for reduce, 1 for select/reject/selectOne/collect/minimize/maximize/forAll/exists, else 0).
func (b *footprintBuilder) controlCallbackArity(scope *symbols.Scope, qn *ast.QualifiedName) int {
	if qn == nil || b.names() == nil || b.names().Index() == nil {
		return 0
	}
	idx := b.names().Index()
	arityOf := func(sym *symbols.Symbol) int {
		if sym == nil || !idx.LibraryTier(sym).Semantic() || sym.OwnerScope == nil || sym.OwnerScope.Owner() == nil {
			return 0
		}
		if sym.OwnerScope.Owner().Name != "ControlFunctions" {
			return 0
		}
		switch sym.Name {
		case "reduce":
			return 2
		case "select", "reject", "selectOne", "collect", "minimize", "maximize", "forAll", "exists":
			return 1
		default:
			return 0
		}
	}
	for _, sym := range b.names().InvocationCandidates(scope, qn) {
		if n := arityOf(sym); n > 0 {
			return n
		}
	}
	if sym, ok := b.names().ReadQualified(scope, qn).Symbol(); ok {
		return arityOf(sym)
	}
	return 0
}

func isScalarLiteral(n ast.Node) bool {
	switch n.(type) {
	case *ast.LiteralInteger, *ast.LiteralReal, *ast.LiteralString, *ast.LiteralBool, *ast.LiteralInfinity:
		return true
	default:
		return false
	}
}

func isLiteralEmptyCollection(n ast.Node) bool {
	switch e := n.(type) {
	case *ast.NullExpr:
		return true
	case *ast.SequenceExpr:
		for _, elem := range e.Elements {
			if !isLiteralEmptyCollection(elem) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// isLiteralSingleton reports whether n is guaranteed to evaluate to at most one scalar value
// (used for reduce, which returns a singleton element without invoking its reducer).
func isLiteralSingleton(n ast.Node) bool {
	if isLiteralEmptyCollection(n) || isScalarLiteral(n) {
		return true
	}
	seq, ok := n.(*ast.SequenceExpr)
	if !ok {
		return false
	}
	nonEmpty := 0
	for _, elem := range seq.Elements {
		if isLiteralEmptyCollection(elem) {
			continue
		}
		if !isScalarLiteral(elem) {
			return false
		}
		nonEmpty++
		if nonEmpty > 1 {
			return false
		}
	}
	return true
}

func invocationCollectionArg(e *ast.InvocationExpr) ast.Node {
	if e.Operand != nil {
		return e.Operand
	}
	if len(e.Args) > 0 {
		return e.Args[0]
	}
	for _, arg := range e.NamedArgs {
		if arg.Name != nil && len(arg.Name.Parts) == 1 && arg.Name.Parts[0].Text == "collection" {
			return arg.Value
		}
	}
	return nil
}

func callbackNeverInvoked(arity int, collection ast.Node) bool {
	if collection == nil {
		return false
	}
	if arity == 2 {
		return isLiteralSingleton(collection)
	}
	return isLiteralEmptyCollection(collection)
}

// readSingletonReducerArg walks reducer setup expressions for singleton reduce while
// skipping uninvoked BodyExpr literals (including those wrapped in SequenceExpr).
func (b *footprintBuilder) readSingletonReducerArg(scope *symbols.Scope, arg ast.Node) {
	switch e := arg.(type) {
	case *ast.BodyExpr:
		return
	case *ast.SequenceExpr:
		for _, elem := range e.Elements {
			b.readSingletonReducerArg(scope, elem)
		}
	default:
		b.reads(scope, arg)
	}
}

func (b *footprintBuilder) libraryCallbackArgs(scope *symbols.Scope, e *ast.InvocationExpr) {
	arity := b.controlCallbackArity(scope, e.Type)
	if arity == 0 || callbackNeverInvoked(arity, invocationCollectionArg(e)) {
		return
	}
	for i, arg := range e.Args {
		if e.Operand != nil || i > 0 {
			b.libraryCallbackArg(scope, arg, arity)
		}
	}
	for _, arg := range e.NamedArgs {
		isCollection := arg.Name != nil && len(arg.Name.Parts) == 1 && arg.Name.Parts[0].Text == "collection"
		if !isCollection {
			b.libraryCallbackArg(scope, arg.Value, arity)
		}
	}
}

// libraryCallbackArg follows a concrete user calc passed as a callback argument to a
// higher-order library function, or marks Dynamic for any other callback expression.
func (b *footprintBuilder) libraryCallbackArg(scope *symbols.Scope, arg ast.Node, arity int) {
	if arg == nil {
		return
	}
	switch e := arg.(type) {
	case *ast.BodyExpr, *ast.LiteralInteger, *ast.LiteralReal, *ast.LiteralString, *ast.LiteralBool,
		*ast.LiteralInfinity, *ast.NullExpr:
		return
	case *ast.SequenceExpr:
		for _, elem := range e.Elements {
			b.libraryCallbackArg(scope, elem, arity)
		}
	case *ast.FeatureReference:
		b.libraryCallbackName(scope, e.Name, arity)
	case *ast.QualifiedName:
		b.libraryCallbackName(scope, e, arity)
	default:
		b.footprint.Dynamic = true
	}
}

func (b *footprintBuilder) libraryCallbackName(scope *symbols.Scope, qn *ast.QualifiedName, arity int) {
	if qn == nil || b.isPureLibraryInvocation(scope, qn) {
		return
	}
	// Qualified callbacks resolve directly; unqualified callbacks dispatch via inheritedFeature.
	dispatchInherited := len(qn.Parts) == 1
	if b.invokedCalcFootprintWithDispatch(scope, &ast.InvocationExpr{Type: qn, Args: make([]ast.Node, arity)}, dispatchInherited) {
		return
	}
	b.footprint.Dynamic = true
}

// statements adds a body's statements, each built apart so its own flow is kept.
func (b *footprintBuilder) statements(stmts []Statement) {
	b.orderedStatements(stmts, nil)
}

func (b *footprintBuilder) orderedStatements(stmts []Statement, order *StatementOrder) {
	var unreachable []bool
	if b.mode == footprintCalcBody {
		unreachable = unreachableAfterReturns(stmts, order, false)
	}
	for i, stmt := range stmts {
		if unreachable != nil && unreachable[i] {
			continue
		}
		sub := &footprintBuilder{resolver: b.resolver, graph: b.graph, node: b.node, scope: b.scope,
			sem: b.sem, own: b.own, declared: b.declared, localDeclarations: b.localDeclarations, mode: b.mode, visitedCalcs: b.visitedCalcs}
		sub.statement(stmt)
		b.merge(sub.footprint)
		b.footprint.Flows = append(b.footprint.Flows, Flow{Reads: sub.footprint.Reads, Writes: sub.footprint.Writes})
	}
}

func (b *footprintBuilder) writeSymbol(sym *symbols.Symbol, name string) {
	local := b.declaredByNode(sym)
	b.write(Place{Sym: sym, Name: name, Local: local, Direct: true})
	if usage, ok := sym.Decl.(*ast.Usage); ok {
		for _, redefined := range redefinedNames(usage) {
			if redefined != name {
				b.write(Place{Sym: sym, Name: redefined, Local: local, Direct: true})
			}
		}
		b.calcUsage(sym, usage)
	}
}

func (b *footprintBuilder) statement(stmt Statement) {
	switch s := stmt.(type) {
	case Assign:
		b.reads(s.Scope, s.value)
		if s.Chain == nil {
			if s.Qualified && s.Feature != nil {
				b.writeSymbol(s.Feature, s.Target)
				return
			}
			b.place(s.Scope, []string{s.Target}, b.write)
			return
		}
		ref, ok := s.Chain.base.(*ast.FeatureReference)
		if !ok || ref.Name == nil || len(ref.Name.Parts) != 1 {
			b.footprint.Dynamic = true
			b.reads(s.Scope, s.Chain.base)
			return
		}
		segments := append([]string{ref.Name.Parts[0].Text}, s.Chain.Steps...)
		b.path(s.Scope, append(segments, s.Target), b.write)
	case Send:
		b.reads(s.Scope, s.message)
		b.address(s.Scope, s.Target, s.TargetPath)
		b.address(s.Scope, s.Receiver, s.ReceiverPath)
		if s.Target == "" && s.targetExpr != nil {
			b.reads(s.Scope, s.targetExpr)
			b.footprint.Dynamic = true
		}
		if s.Receiver == "" && s.receiverExpr != nil {
			b.reads(s.Scope, s.receiverExpr)
			b.footprint.Dynamic = true
		}
		if s.IsVia {
			// A `via` send is routed by connections at run time, materializing the ports it reaches.
			b.footprint.Routes, b.footprint.Creates = true, true
		}
		own := s.Target == "" && s.targetExpr == nil && s.Receiver == "" && s.receiverExpr == nil && !s.IsVia
		b.footprint.Sends = append(b.footprint.Sends, Channel{Port: viaPortOf(s), Message: s.message, Scope: s.Scope, Via: s.IsVia, Own: own})
	case Declare:
		b.reads(s.Scope, s.value)
		if b.localDeclarations {
			if sym, _ := resolve.FeatureSymbolInScope(s.Scope, []string{s.Name}); sym != nil && sym.Decl != nil {
				b.declared[sym.Decl] = nil
				b.place(s.Scope, []string{s.Name}, b.write)
				return
			}
			b.write(Place{Name: s.Name, Local: true})
			return
		}
		b.write(Place{Name: s.Name})
	case DeclareUsage:
		b.footprint.Dynamic = true
	case Block:
		b.block(s)
	case Loop:
		if b.mode == footprintCalcBody && s.Kind == ast.LoopWhile {
			if cond, ok := bareBoolLiteral(s.condition); ok && !cond {
				return
			}
		}
		bodyReturns := b.mode == footprintCalcBody && alwaysReturns(s.Body.Steps())
		if !(s.Kind == ast.LoopUntil && bodyReturns) {
			b.reads(s.Body.Scope.LoopGuard(), s.condition)
		}
		if !bodyReturns {
			b.reads(s.Body.Scope.LoopGuard(), s.until)
		}
		b.reads(s.Scope, s.collection)
		if s.Bound {
			b.write(Place{Name: s.Variable})
		}
		b.block(s.Body)
	case If:
		if b.mode == footprintCalcBody {
			if cond, ok := bareBoolLiteral(s.condition); ok {
				if cond {
					b.block(s.Then)
				} else if s.Else != nil {
					b.block(*s.Else)
				}
				return
			}
		}
		b.reads(s.Scope, s.condition)
		b.block(s.Then)
		if s.Else != nil {
			b.block(*s.Else)
		}
	case Return:
		b.reads(s.Scope, s.value)
		wrote := false
		if b.graph != nil {
			for _, f := range b.graph.featuresAt(b.node) {
				if f.IsResult || f.Direction == ast.DirOut {
					b.write(Place{Sym: featureSymbol(b.scope, f), Name: f.Name, Local: true, Node: b.graph.flowNode(b.node)})
					wrote = true
				}
			}
		}
		if !wrote {
			b.write(Place{Name: "result"})
		}
	case Assert:
		b.assertion(s)
	case Effect:
		// Performing, accepting or terminating inside a body reaches beyond it.
		b.footprint.Dynamic = true
	case Unsupported:
		// Reaching it fails the run; it reads nothing first.
	}
}

// assertion adds what checking an assertion reads: the conditions its own body
// states; one whose conditions come from elsewhere reads what lowering cannot see.
func (b *footprintBuilder) assertion(s Assert) {
	if s.Sym == nil {
		return
	}
	if len(s.Node.Relationships) > 0 || s.Node.Value != nil || s.Sym.Scope == nil {
		b.footprint.Dynamic = true
		return
	}
	b.conditions(s.Sym.Scope, s.Node.Members)
}

// conditions adds the reads of the condition members of a constraint body;
// an annotation reads nothing, and any other member makes the move dynamic.
func (b *footprintBuilder) conditions(scope *symbols.Scope, members []ast.Node) {
	for _, member := range members {
		switch m := unwrapMembership(member).(type) {
		case *ast.ConstraintMember:
			b.reads(scope, m.Expression)
			if len(m.Body) > 0 {
				b.conditions(symbols.ConstraintBodyScope(scope, m), m.Body)
			}
		case *ast.Documentation, *ast.Comment, *ast.TextualRepresentation:
		default:
			b.footprint.Dynamic = true
		}
	}
}

// block adds a block's steps: its statements, or the bodies of its own flow's
// nodes, which run within the enclosing node's atomic step.
func (b *footprintBuilder) block(block Block) {
	if block.Graph == nil {
		b.orderedStatements(block.Statements, block.Order)
		return
	}
	switch b.mode {
	case footprintCalcBody:
		if block.Stated {
			if steps, ok := block.Graph.StatementList(); ok {
				b.orderedStatements(block.Declarations(), nil)
				b.orderedStatements(steps, block.Order)
				return
			}
		}
		b.footprint.Dynamic = true
	case footprintCalcOrder:
		b.orderedStatements(block.Declarations(), nil)
		if steps, ok := block.Graph.StatementList(); ok {
			b.orderedStatements(steps, block.Order)
			return
		}
		b.orderedStatements(block.Steps(), nil)
	default:
		b.merge(FlowFootprint(block.Graph))
	}
}

// FlowFootprint is what running the flow may touch: every node's footprint and
// those of the flows its nodes own; a node performing an action is dynamic.
func FlowFootprint(graph *ActionGraph) Footprint {
	var b footprintBuilder
	b.flow(graph, make(map[*ActionGraph]bool))
	return b.footprint
}

func (b *footprintBuilder) flow(graph *ActionGraph, seen map[*ActionGraph]bool) {
	if graph == nil || seen[graph] {
		return
	}
	seen[graph] = true
	footprints := graph.footprintList()
	for id, node := range graph.Provenance.nodes {
		if id == 0 {
			continue
		}
		b.merge(footprints[id])
		if sub := graph.subflowAt(node); sub != nil {
			if sub.Graph == nil {
				b.footprint.Dynamic = true
			}
			b.flow(sub.Graph, seen)
		}
	}
}

func (b *footprintBuilder) merge(other Footprint) {
	for _, p := range other.Reads {
		b.read(p)
	}
	for _, p := range other.Writes {
		b.write(p)
	}
	b.footprint.Sends = append(b.footprint.Sends, other.Sends...)
	b.footprint.Accepts = append(b.footprint.Accepts, other.Accepts...)
	b.footprint.Control = append(b.footprint.Control, other.Control...)
	b.footprint.Completion = b.footprint.Completion || other.Completion
	b.footprint.Dynamic = b.footprint.Dynamic || other.Dynamic
	b.footprint.Creates = b.footprint.Creates || other.Creates
	b.footprint.Routes = b.footprint.Routes || other.Routes
	b.footprint.Flows = append(b.footprint.Flows, other.Flows...)
}

// plainType reports whether constructing the named type creates an object that
// starts no behavior and evaluates nothing: a non-abstract item, attribute, part or
// port definition declaring no member and specializing nothing explicitly.
func plainType(scope *symbols.Scope, qn *ast.QualifiedName) bool {
	if scope == nil || qn == nil {
		return false
	}
	decl, _, ok := resolve.TypeDeclInScope(scope, qn)
	def, isDef := decl.(*ast.Definition)
	if !ok || !isDef || def.IsAbstract || len(def.Members) > 0 || len(def.Relationships) > 0 || len(def.Prefixes) > 0 {
		return false
	}
	switch def.Kind {
	case ast.DefItem, ast.DefAttribute, ast.DefPart, ast.DefPort:
		return true
	}
	return false
}

func viaPortOf(s Send) string {
	if s.IsVia {
		return s.Target
	}
	return ""
}

// features adds the node's own pins, written as the performance starts; a node
// performing an action also reads unconnected inputs from, and returns outputs
// to, the enclosing feature of the pin's name.
func (b *footprintBuilder) features() {
	performs := nodePerformsAction(b.node)
	params, body := b.performedParameters(b.node)
	arguments := b.arguments(params)
	own := make(map[string]bool)
	for _, f := range b.graph.featuresAt(b.node) {
		own[f.Name] = true
		b.reads(f.Scope, f.value)
		b.pin(Place{Sym: featureSymbol(b.scope, f), Name: f.Name, Local: true, Node: b.graph.flowNode(b.node)}, f, performs, arguments[f.Name])
	}
	// The parameters of the action a node performs are pins of the node as well,
	// bound from the arguments the node writes, else by name where the node
	// declares none of its own.
	for _, f := range params {
		if !own[f.Name] {
			b.reads(f.Scope, f.value)
			b.pin(Place{Sym: featureSymbol(body, f), Name: f.Name, Local: true, Node: b.graph.flowNode(b.node)}, f, true, arguments[f.Name])
		}
	}
}

// performedParameters is the parameters of the action a node performs by
// reference, typing or invocation, with the scope declaring them; none for a
// node performing no action a name states.
func (b *footprintBuilder) performedParameters(node ast.Node) ([]Feature, *symbols.Scope) {
	if !nodePerformsAction(node) {
		return nil, nil
	}
	target := performedTarget(node)
	if target == nil {
		return nil, nil
	}
	decl, body, ok := resolve.TypeDeclInScope(nodeScopeOf(b.graph, node), target)
	if !ok {
		return nil, nil
	}
	return lowerParameters(ast.DeclMembers(decl), body), body
}

// outputs is the pins a node's value is read from: its own outputs and those of
// the action it performs, each the node's own place.
func (b *footprintBuilder) outputs(node ast.Node) []Place {
	var out []Place
	each := func(f Feature, scope *symbols.Scope) {
		if f.Direction == ast.DirOut || f.Direction == ast.DirInOut || f.IsResult {
			out = append(out, Place{Sym: featureSymbol(scope, f), Name: f.Name, Local: true, Node: b.graph.flowNode(node)})
		}
	}
	for _, f := range b.graph.featuresAt(node) {
		each(f, nodeScopeOf(b.graph, node))
	}
	params, body := b.performedParameters(node)
	for _, f := range params {
		each(f, body)
	}
	return out
}

// arguments is the expression an invocation the node writes (`Add(x = 5)`,
// `Add(5)`) supplies each input parameter with: named by name, positional in
// the order the inputs are declared.
func (b *footprintBuilder) arguments(params []Feature) map[string]ast.Node {
	usage, ok := b.node.(*ast.Usage)
	if !ok || usage.PerformedInvocation() == nil {
		return nil
	}
	inv := usage.PerformedInvocation()
	supplied := make(map[string]ast.Node, len(inv.Args)+len(inv.NamedArgs))
	for _, arg := range inv.NamedArgs {
		if arg.Name != nil && len(arg.Name.Parts) > 0 {
			supplied[arg.Name.Parts[len(arg.Name.Parts)-1].Text] = arg.Value
		}
	}
	i := 0
	for _, f := range params {
		if i >= len(inv.Args) {
			break
		}
		if f.Direction == ast.DirIn || f.Direction == ast.DirInOut {
			supplied[f.Name] = inv.Args[i]
			i++
		}
	}
	return supplied
}

// pin adds the write of a node's own pin and, where the node performs an action,
// what binds it: the argument supplying an input, else the enclosing feature of
// its name where nothing else supplies it, and the enclosing feature an output
// is written to.
func (b *footprintBuilder) pin(place Place, f Feature, performs bool, argument ast.Node) {
	b.write(place)
	in := f.Direction == ast.DirIn || f.Direction == ast.DirInOut
	out := f.Direction == ast.DirOut || f.Direction == ast.DirInOut || f.IsResult
	switch {
	case !in:
	case argument != nil:
		b.reads(b.scope, argument)
	case f.value == nil && !b.pinConnected(f.Name) && b.enclosingDeclares(f.Name):
		b.readPlace(b.graph.Scope, []string{f.Name})
	}
	if out && performs {
		b.place(b.graph.Scope, []string{f.Name}, b.write)
	}
}

// fallsThrough reports whether a read of the symbol reads the enclosing feature
// of its name: an input pin of a node of the flow that nothing values, binds or
// supplies is read from the flow's own feature of that name.
func (b *footprintBuilder) fallsThrough(sym *symbols.Symbol) bool {
	if sym == nil || b.graph == nil {
		return false
	}
	node, declared := b.declared[sym.Decl]
	usage, ok := sym.Decl.(*ast.Usage)
	if !declared || node == nil || !ok || usage.Direction != ast.DirIn || usage.Value != nil {
		return false
	}
	return !(&footprintBuilder{graph: b.graph, node: node}).pinConnected(sym.Name) && b.enclosingDeclares(sym.Name)
}

// enclosingDeclares reports whether the flow the node is in declares a feature of
// the name, which an input nothing else supplies is read from.
func (b *footprintBuilder) enclosingDeclares(name string) bool {
	_, ok := resolve.FeatureSymbolInScope(b.graph.Scope, []string{name})
	return ok
}

// performedTarget is the name of the action a node performs by reference, typing
// or invocation; nil when it performs none a name states.
func performedTarget(node ast.Node) *ast.QualifiedName {
	switch n := node.(type) {
	case *ast.PerformActionNode:
		if qn, ok := n.ActionRef.(*ast.QualifiedName); ok {
			return qn
		}
	case *ast.Usage:
		if inv := n.PerformedInvocation(); inv != nil {
			return inv.Type
		}
		for _, rel := range n.Relationships {
			if rel == nil || rel.Kind != ast.RelReferences && rel.Kind != ast.RelTyping {
				continue
			}
			if qn, ok := rel.Target.(*ast.QualifiedName); ok {
				return qn
			}
		}
	}
	return nil
}

// featureSymbol returns the symbol of a node's own feature, nil when the scope
// tree does not hold it.
func featureSymbol(scope *symbols.Scope, f Feature) *symbols.Symbol {
	if scope == nil {
		return nil
	}
	if sym, ok := scope.LookupLocal(f.Name); ok && sym.Decl == f.Node {
		return sym
	}
	return nil
}

// pinConnected reports whether a binding or a flow supplies the named pin of the node.
func (b *footprintBuilder) pinConnected(pin string) bool {
	for _, binding := range b.graph.Bindings {
		if binding.InitializerOnly {
			continue
		}
		if binding.node == b.node && len(binding.path) == 0 && binding.Pin == pin {
			return true
		}
		if binding.otherNode == b.node && len(binding.otherPath) == 0 && binding.OtherPin == pin {
			return true
		}
	}
	for _, source := range b.graph.flowSources {
		for _, flow := range b.graph.node(source).flows {
			if flow.target == b.node && flow.TargetPin == pin {
				return true
			}
		}
	}
	return false
}

// bindings adds the other end of every binding at one of the node's pins: a value
// flows both ways through a binding, so the end is both read and written.
func (b *footprintBuilder) bindings() {
	for _, binding := range b.graph.Bindings {
		switch {
		case binding.InitializerOnly:
			continue
		case binding.node == b.node:
			b.bindingEnd(binding, binding.otherNode, binding.otherPath, binding.OtherPin, binding.other, binding.OtherChain, binding.OtherFeature)
		case binding.otherNode == b.node:
			b.bindingEnd(binding, binding.node, binding.path, binding.Pin, nil, nil, "")
		}
	}
}

func (b *footprintBuilder) bindingEnd(binding PinBinding, node ast.Node, path []ast.Node, pin string, other ast.Node, chain *AssignTarget, feature string) {
	if node != nil {
		if len(path) > 0 {
			// A pin under a nested flow belongs to a performance only that flow reaches.
			b.footprint.Dynamic = true
			return
		}
		place := Place{Name: pin, Local: true, Node: b.graph.flowNode(node)}
		if scope := b.graph.scopeAt(node); scope != nil {
			if sym, ok := scope.LookupLocal(pin); ok {
				place.Sym = sym
			}
		}
		b.read(place)
		b.write(place)
		return
	}
	if chain != nil {
		ref, ok := chain.base.(*ast.FeatureReference)
		if !ok || ref.Name == nil || len(ref.Name.Parts) != 1 {
			b.footprint.Dynamic = true
			return
		}
		segments := append([]string{ref.Name.Parts[0].Text}, chain.Steps...)
		b.readName(binding.Scope, ref.Name)
		b.place(binding.Scope, append(segments, feature), b.read)
		b.place(binding.Scope, append(segments, feature), b.write)
		return
	}
	segments := endSegments(other)
	if len(segments) == 0 {
		b.reads(binding.Scope, other)
		return
	}
	b.place(binding.Scope, segments, b.read)
	b.place(binding.Scope, segments, b.write)
}

// flows adds the target pins of the node's flows: written at completion and,
// for a streaming flow, at each write to the source pin.
func (b *footprintBuilder) flows() {
	seen := make(map[pinKey]bool)
	for _, flow := range b.graph.flowsAt(b.node) {
		b.flowTarget(b.graph, flow, seen)
	}
}

// pinKey is one pin of one node of a graph.
type pinKey struct {
	node ast.Node
	pin  string
}

// flowTarget adds the write to the flow's target pin and, when the flow
// streams, the writes a value reaching that pin streams on to.
func (b *footprintBuilder) flowTarget(graph *ActionGraph, flow ObjectFlow, seen map[pinKey]bool) {
	place := Place{Name: flow.TargetPin, Local: true, Node: graph.flowNode(flow.target)}
	if scope := graph.scopeAt(flow.target); scope != nil {
		if sym, ok := scope.LookupLocal(flow.TargetPin); ok {
			place.Sym = sym
		}
	}
	b.write(place)
	if flow.Kind != FlowStreaming {
		return
	}
	b.streamsFrom(graph, flow.target, flow.TargetPin, seen)
}

// streamsFrom adds the writes a value written to node's pin streams on to, along
// the streaming flows out of node in graph; a pin and the names it redefines are one.
func (b *footprintBuilder) streamsFrom(graph *ActionGraph, node ast.Node, pin string, seen map[pinKey]bool) {
	aliases := pinAliases(graph.featuresAt(node))
	pin = pinName(aliases, pin)
	key := pinKey{node: node, pin: pin}
	if seen[key] {
		return
	}
	seen[key] = true
	for _, flow := range graph.flowsAt(node) {
		if flow.Kind == FlowStreaming && pinName(aliases, flow.SourcePin) == pin {
			b.flowTarget(graph, flow, seen)
		}
	}
}

// pinAliases maps each name a node's feature redefines to the feature's own name.
func pinAliases(features []Feature) map[string]string {
	var aliases map[string]string
	for _, f := range features {
		u, ok := f.Node.(*ast.Usage)
		if !ok {
			continue
		}
		for _, redefined := range redefinedNames(u) {
			if redefined == f.Name {
				continue
			}
			if aliases == nil {
				aliases = make(map[string]string)
			}
			aliases[redefined] = f.Name
		}
	}
	return aliases
}

// pinName is the name a node's pin is held under, following what it redefines.
func pinName(aliases map[string]string, pin string) string {
	if name, ok := aliases[pin]; ok {
		return name
	}
	return pin
}

// streams adds the writes the node's own writes stream on to: a write to a pin
// of an enclosing node is carried at once along the streaming flows out of it.
func (b *footprintBuilder) streams() {
	if b.graph == nil || b.graph.Enclosing == nil {
		return
	}
	seen := make(map[pinKey]bool)
	for _, place := range slices.Clone(b.footprint.Writes) {
		if place.Sym == nil {
			continue
		}
		for g := b.graph; g.Enclosing != nil; g = g.Enclosing {
			enclosing := g.Enclosing.node(g.enclosingNode)
			for _, f := range enclosing.features {
				if featureSymbol(enclosing.scope, f) == place.Sym {
					b.streamsFrom(g.Enclosing, g.Enclosing.Provenance.Node(g.enclosingNode), f.Name, seen)
				}
			}
		}
	}
}

// accept adds the message the node waits for and the features its trigger
// condition reads, which answer the wait of a parked token.
func (b *footprintBuilder) accept() {
	stated := b.graph.node(b.graph.ids[b.node]).accept
	if stated == nil {
		return
	}
	accept := *stated
	channel := Channel{Port: accept.ViaPort, Type: accept.SignalType, Scope: accept.Scope}
	if accept.SignalType.Written() {
		channel.Signal = accept.SignalType.Text()
	}
	if accept.ParamName != "" {
		b.write(Place{Sym: acceptParamSymbol(b.scope, accept.ParamName), Name: accept.ParamName, Local: true, Node: b.graph.flowNode(b.node)})
	}
	switch t := accept.trigger.(type) {
	case nil:
		b.footprint.Accepts = append(b.footprint.Accepts, channel)
		b.reads(accept.Scope, accept.subsets)
	case *ast.ChangeEvent:
		b.reads(accept.Scope, t.Condition)
	case *ast.TimeEvent:
		b.reads(accept.Scope, t.Duration)
	default:
		b.footprint.Dynamic = true
	}
}

func acceptParamSymbol(scope *symbols.Scope, name string) *symbols.Symbol {
	if scope == nil {
		return nil
	}
	if sym, ok := scope.LookupLocal(name); ok {
		return sym
	}
	return nil
}

// successions adds the features the guards of the node's outgoing successions
// read: advancing the token evaluates them to pick the successor.
func (b *footprintBuilder) successions() {
	for _, edge := range b.graph.edgesAt(b.node) {
		b.reads(b.graph.Scope, edge.guard)
	}
}

// control adds the join and merge nodes the move touches: the node itself when it
// is one, and every one its successions arrive at.
func (b *footprintBuilder) control() {
	if isConvergence(b.node) {
		b.footprint.Control = append(b.footprint.Control, b.graph.flowNode(b.node))
	}
	for _, edge := range b.graph.edgesAt(b.node) {
		if isConvergence(edge.target) {
			b.footprint.Control = append(b.footprint.Control, b.graph.flowNode(edge.target))
		}
	}
}

func isConvergence(node ast.Node) bool {
	switch node.(type) {
	case *ast.JoinNode, *ast.MergeNode:
		return true
	}
	return false
}

// ExpressionFootprint is what evaluating expr in scope reads: the places a guard
// or condition depends on, dynamic where the declarations do not decide them.
func ExpressionFootprint(resolver *resolve.Resolver, sem *semantics.Model, scope *symbols.Scope, expr ast.Node) Footprint {
	b := &footprintBuilder{resolver: resolver, sem: sem, scope: scope}
	b.reads(scope, expr)
	return b.footprint
}
