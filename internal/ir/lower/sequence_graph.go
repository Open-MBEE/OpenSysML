package lower

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// SequenceGraph is an occurrence definition or usage lowered as an interaction:
// the lifelines (the usages of its body holding event occurrences), the events
// each holds, the nested interactions its body uses, the orders the model states
// between them, and its messages as transfers in the order the events admit. A
// message is abstract (SysML v2.1 §7.16.2) and is realized by a transfer between
// its two ends (§7.16.1). A usage typed by an occurrence def (`occurrence spinup :
// Spinup { ref part :>> c = ctrl; }`) inherits the def's lifelines, events and
// messages; a member of its own body hides the inherited member of its name.
type SequenceGraph struct {
	Decl  ast.Node
	Scope *symbols.Scope
	// Bodies are the bodies the occurrence's members are read from: its own, then
	// those of the types it is typed by or specializes, nearest first.
	Bodies    []*symbols.Scope
	Lifelines []*symbols.Symbol
	// Events are the nodes of the interaction in declaration order: the event
	// occurrences of the lifelines and the occurrence usages of nested interactions.
	Events []*SequenceEvent
	Orders []SequenceOrder
	// Order is the nodes in realization order: topological over the stated
	// orders and each message's own send-before-receive, ties broken by
	// declaration order. A transfer is posted at its source event and taken at
	// its target event; a nested interaction is performed at its place.
	Order []*SequenceEvent
	// Transfers are the messages in the order they are taken, which is the order
	// of their target events.
	Transfers []*Transfer
}

// SequenceEvent is one node of the interaction: an event occurrence a lifeline
// holds, with the actions its body performs when the event occurs (`perform action
// spinCall ::> Motor::spin`) and the constraints it asserts hold there; or, with
// Use set, an occurrence usage of a nested interaction performed at its place.
type SequenceEvent struct {
	Symbol   *symbols.Symbol
	Lifeline *symbols.Symbol // nil for a nested interaction use
	Use      bool
	Performs []*symbols.Symbol
	Asserts  []Assert
	// Sends and Receives are the transfers leaving and reaching the event, in declaration order.
	Sends, Receives []*Transfer
	position        int
}

// SequenceOrder is one order stated between two nodes: a member-attached `then`
// or a `succession first a then b;`.
type SequenceOrder struct {
	From, To *SequenceEvent
	Decl     ast.Node
}

// Transfer is one message realized as a transfer from the event it leaves to the
// event it reaches, carrying the payload its `of` clause states. A message
// that states none carries the payload of the nearest message it redefines
// that does (KerML 7.3.4.5); PayloadOf is the message stating Payload. A
// payload stated without a value keeps the value the nearest redefined message
// binds to its payload: Value is that value and ValueOf the message whose
// payload declares it, in whose scope it is read.
type Transfer struct {
	Message   *symbols.Symbol
	Name      string
	From, To  *SequenceEvent
	Payload   *ast.FlowEnds
	PayloadOf *symbols.Symbol
	Value     ast.Node
	ValueOf   *symbols.Symbol
	position  int
}

var (
	// ErrNoSequence is an occurrence whose body holds neither a lifeline with an
	// event occurrence nor a use of a nested interaction.
	ErrNoSequence = errors.New("no lifeline of the occurrence holds an event occurrence")
	// ErrMessageEndUnowned is a message end naming no event occurrence of a lifeline.
	ErrMessageEndUnowned = errors.New("message end names no event occurrence of a lifeline")
	// ErrMessageEndAmbiguous is a message end that events of more than one lifeline give.
	ErrMessageEndAmbiguous = errors.New("message end is given by events of more than one lifeline")
	// ErrMessageEndConflict is a message stating no end of its own whose redefined messages end at different events.
	ErrMessageEndConflict = errors.New("the messages a message redefines end at different event occurrences")
	// ErrMessagePayloadConflict is a message whose stated payloads, its own and those of the messages it
	// redefines, hold no type conforming to all the others, or bind more than one value.
	ErrMessagePayloadConflict = errors.New("the payloads a message and the messages it redefines state conflict")
	// ErrSequenceCycle is a set of orders no realization order satisfies.
	ErrSequenceCycle = errors.New("the orders between the events form a cycle")
)

// ToSequenceGraph lowers an occurrence definition or usage read as an interaction.
// The resolver resolves the ends and the typing; nil lowers a body whose ends are
// all simple names of the occurrence's own members and reads no inherited body.
func ToSequenceGraph(sym *symbols.Symbol, resolver *resolve.Resolver) (*SequenceGraph, error) {
	g := &SequenceGraph{Decl: sym.Decl, Scope: sym.Scope}
	l := &sequenceLowerer{graph: g, resolver: resolver, model: semantics.NewModel(resolver), events: map[*symbols.Symbol]*SequenceEvent{}, byName: map[string]*SequenceEvent{}}
	g.Bodies = l.bodies(sym)
	if len(g.Bodies) == 0 {
		return nil, fmt.Errorf("%w: %s declares no body", ErrNoSequence, occurrenceText(sym.Decl))
	}
	// Lifelines and nested uses take their positions in declaration order, so
	// the order's tie-break is the order the body writes them in.
	named := map[string]bool{}
	for _, body := range g.Bodies {
		for _, member := range body.Members() {
			if named[member.Name] {
				continue
			}
			switch {
			case sequenceLifeline(member) && l.lifeline(member):
				named[member.Name] = true
			case member.Kind == symbols.SymbolOccurrenceUsage && l.interactionUse(member):
				named[member.Name] = true
				l.use(member)
			}
		}
	}
	if len(g.Events) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrNoSequence, occurrenceText(sym.Decl))
	}
	// A succession or a message may be anonymous, which Members leaves out; one with a short name is registered
	// under both names and is one member.
	seen := map[*symbols.Symbol]bool{}
	for _, body := range g.Bodies {
		for _, member := range body.AllMembers() {
			if usage, ok := member.Decl.(*ast.Usage); ok && usage.Kind == ast.UsageSuccession && !seen[member] {
				seen[member] = true
				l.successionUsage(member, usage)
			}
		}
	}
	for _, line := range g.Lifelines {
		l.successionEdges(line)
	}
	// A message one of a nearer body redefines is that one in this occurrence (KerML 7.3.4.5), not a second.
	redefined := map[*symbols.Symbol]bool{}
	for _, body := range g.Bodies {
		for _, member := range body.AllMembers() {
			usage, ok := member.Decl.(*ast.Usage)
			if !ok || usage.Kind != ast.UsageFlow || redefined[member] || seen[member] {
				continue
			}
			seen[member] = true
			if resolver != nil {
				for _, general := range l.model.AllRedefinedFeatures(member) {
					redefined[general] = true
				}
			}
			if err := l.message(member, usage); err != nil {
				return nil, err
			}
		}
	}
	if err := l.order(); err != nil {
		return nil, err
	}
	return g, nil
}

type sequenceLowerer struct {
	graph    *SequenceGraph
	resolver *resolve.Resolver
	model    *semantics.Model
	events   map[*symbols.Symbol]*SequenceEvent
	// byName finds an event by `lifeline.event` where an inherited end resolves to
	// the general's member and a member of the specialization's own body hides it.
	byName map[string]*SequenceEvent
}

// bodies are the bodies the occurrence's members are read from: its own, then
// those of the types its declaration is typed by, specializes, subsets or
// redefines, nearest first and each once.
func (l *sequenceLowerer) bodies(sym *symbols.Symbol) []*symbols.Scope {
	var bodies []*symbols.Scope
	seen := map[*symbols.Scope]bool{}
	add := func(scope *symbols.Scope) {
		if scope != nil && !seen[scope] {
			seen[scope] = true
			bodies = append(bodies, scope)
		}
	}
	add(sym.Scope)
	if l.resolver == nil {
		return bodies
	}
	for _, general := range l.generals(sym) {
		add(general.Scope)
		for _, body := range resolve.GeneralBodies(general.Scope) {
			add(body)
		}
	}
	return bodies
}

// generals are the types the occurrence's declaration names as its generals, in
// declaration order.
func (l *sequenceLowerer) generals(sym *symbols.Symbol) []*symbols.Symbol {
	var rels []*ast.Relationship
	switch d := sym.Decl.(type) {
	case *ast.Definition:
		rels = d.Relationships
	case *ast.Usage:
		rels = d.Relationships
	}
	var generals []*symbols.Symbol
	for _, rel := range rels {
		if rel == nil {
			continue
		}
		switch rel.Kind {
		case ast.RelTyping, ast.RelSpecializes, ast.RelSubsets, ast.RelRedefines, ast.RelReferences:
		default:
			continue
		}
		target := rel.Target
		if fr, ok := target.(*ast.FeatureReference); ok {
			target = fr.Name
		}
		if general, ok := l.resolver.ResolveTarget(sym.OwnerScope, target); ok && general != nil && general != sym {
			generals = append(generals, general)
		}
	}
	return generals
}

// sequenceLifeline reports whether a member of the occurrence can hold the events
// of a lifeline: a part, item, port, occurrence or individual usage.
func sequenceLifeline(sym *symbols.Symbol) bool {
	if semantics.IsSubjectUsage(sym) {
		return sym.Scope != nil
	}
	switch sym.Kind {
	case symbols.SymbolPartUsage, symbols.SymbolItemUsage, symbols.SymbolPortUsage,
		symbols.SymbolOccurrenceUsage, symbols.SymbolIndividualUsage:
		return sym.Scope != nil
	}
	return false
}

// lifeline records a usage holding event occurrences as a lifeline with its
// events, and reports whether it held any.
func (l *sequenceLowerer) lifeline(line *symbols.Symbol) bool {
	var events []*SequenceEvent
	// An event referencing a message's (`event ping.sourceEvent;`) is anonymous, which Members leaves out; one
	// with a short name is registered under both names and is one event, as is an action it performs or a
	// constraint it asserts.
	seen := map[*symbols.Symbol]bool{}
	for _, member := range line.Scope.AllMembers() {
		usage, ok := member.Decl.(*ast.Usage)
		if !ok || !usage.IsEvent || seen[member] {
			continue
		}
		seen[member] = true
		ev := &SequenceEvent{Symbol: member, Lifeline: line, position: len(l.graph.Events) + len(events)}
		if member.Scope != nil {
			for _, nested := range member.Scope.AllMembers() {
				if seen[nested] {
					continue
				}
				seen[nested] = true
				switch u, ok := nested.Decl.(*ast.Usage); {
				case !ok:
				case nested.Kind.IsActionUsage():
					ev.Performs = append(ev.Performs, nested)
				case resolve.IsAssertion(u):
					ev.Asserts = append(ev.Asserts, Assert{Node: u, Sym: nested, Scope: member.Scope})
				}
			}
		}
		events = append(events, ev)
	}
	if len(events) == 0 {
		return false
	}
	l.graph.Lifelines = append(l.graph.Lifelines, line)
	for _, ev := range events {
		l.events[ev.Symbol] = ev
		if ev.Symbol.Name != "" {
			l.byName[line.Name+"."+ev.Symbol.Name] = ev
		}
		l.graph.Events = append(l.graph.Events, ev)
	}
	return true
}

// interactionUse reports whether an occurrence usage of the body uses a nested
// interaction: it holds no events itself and a type it is typed by states an
// interaction — a lifeline with events, or a use of a nested interaction in turn.
func (l *sequenceLowerer) interactionUse(sym *symbols.Symbol) bool {
	return l.resolver != nil && l.usesInteraction(sym, map[*symbols.Scope]bool{})
}

// usesInteraction reports whether a type of the usage states an interaction, following
// nested uses through their types; seen stops a type using itself.
func (l *sequenceLowerer) usesInteraction(sym *symbols.Symbol, seen map[*symbols.Scope]bool) bool {
	for _, general := range l.generals(sym) {
		if l.holdsInteraction(general.Scope, seen) {
			return true
		}
		for _, body := range resolve.GeneralBodies(general.Scope) {
			if l.holdsInteraction(body, seen) {
				return true
			}
		}
	}
	return false
}

// holdsInteraction reports whether a body holds a lifeline with an event
// occurrence or an occurrence usage of a nested interaction.
func (l *sequenceLowerer) holdsInteraction(scope *symbols.Scope, seen map[*symbols.Scope]bool) bool {
	if scope == nil || seen[scope] {
		return false
	}
	seen[scope] = true
	for _, member := range scope.Members() {
		if sequenceLifeline(member) {
			// An event referencing a message's (`event ping.sourceEvent;`) is anonymous, which Members leaves out.
			for _, nested := range member.Scope.AllMembers() {
				if usage, ok := nested.Decl.(*ast.Usage); ok && usage.IsEvent {
					return true
				}
			}
		}
		if member.Kind == symbols.SymbolOccurrenceUsage && l.usesInteraction(member, seen) {
			return true
		}
	}
	return false
}

// use records an occurrence usage of a nested interaction as a node performed
// at its place in the order.
func (l *sequenceLowerer) use(sym *symbols.Symbol) {
	ev := &SequenceEvent{Symbol: sym, Use: true, position: len(l.graph.Events)}
	l.events[sym] = ev
	l.graph.Events = append(l.graph.Events, ev)
}

// successionUsage records the order a `succession first a then b;` of the
// occurrence states between two nodes; one between anything else orders nothing.
func (l *sequenceLowerer) successionUsage(sym *symbols.Symbol, usage *ast.Usage) {
	if len(usage.ConnectorEnds) != 2 {
		return
	}
	from := l.event(sym.OwnerScope, usage.ConnectorEnds[0].AttachedTarget())
	to := l.event(sym.OwnerScope, usage.ConnectorEnds[1].AttachedTarget())
	if from != nil && to != nil {
		l.graph.Orders = append(l.graph.Orders, SequenceOrder{From: from, To: to, Decl: usage})
	}
}

// successionEdges records the orders a lifeline's member-attached `then` states
// between its events (`event occurrence a; then event occurrence b;`).
func (l *sequenceLowerer) successionEdges(line *symbols.Symbol) {
	for _, member := range bodyMembers(line.Decl) {
		edge, ok := member.(*ast.SuccessionEdge)
		if !ok {
			continue
		}
		from := l.edgeEnd(line, edge.Source, edge.SourceMember)
		to := l.edgeEnd(line, edge.Target, edge.TargetMember)
		if from != nil && to != nil {
			l.graph.Orders = append(l.graph.Orders, SequenceOrder{From: from, To: to, Decl: edge})
		}
	}
}

// edgeEnd is the event an end of a succession edge names, or the member the
// notation attached it to when it names none.
func (l *sequenceLowerer) edgeEnd(line *symbols.Symbol, name *ast.QualifiedName, member ast.Node) *SequenceEvent {
	if name != nil && len(name.Parts) > 0 {
		return l.event(line.Scope, name)
	}
	member = unwrapMembership(member)
	for _, candidate := range line.Scope.AllMembers() {
		if member != nil && candidate.Decl == member {
			return l.events[candidate]
		}
	}
	return nil
}

// event is the node an end names, resolved where the end is written: the whole
// chain (`producer.publish_source_event`) or a nested use's name, else nothing.
func (l *sequenceLowerer) event(scope *symbols.Scope, end ast.Node) *SequenceEvent {
	if end == nil {
		return nil
	}
	segments := endSegments(end)
	if l.resolver != nil {
		if target, ok := l.resolver.ResolveTarget(scope, end); ok {
			if ev := l.events[target]; ev != nil {
				return ev
			}
			if len(segments) >= 2 {
				return l.byName[strings.Join(segments[len(segments)-2:], ".")]
			}
			return nil
		}
		return nil
	}
	if len(segments) == 0 {
		return nil
	}
	for sym, ev := range l.events {
		if sym.Name != segments[len(segments)-1] {
			continue
		}
		if len(segments) == 1 || (ev.Lifeline != nil && ev.Lifeline.Name == segments[len(segments)-2]) {
			return ev
		}
	}
	return nil
}

// message records a flow usage of the occurrence as a transfer between the events
// its ends are; an end that is no event of a lifeline is a typed error.
func (l *sequenceLowerer) message(sym *symbols.Symbol, usage *ast.Usage) error {
	name, _ := ast.EffectiveName(usage)
	name = orAnonymous(name)
	var ends [2]*SequenceEvent
	for i, which := range []string{"source", "target"} {
		found, err := l.messageEnds(sym, i, map[*symbols.Symbol]bool{})
		if err != nil {
			return fmt.Errorf("%w: the %s of message %s", err, which, name)
		}
		if len(found) == 0 {
			return fmt.Errorf("%w: the %s of message %s, which it does not state and no event references", ErrMessageEndUnowned, which, name)
		}
		for _, other := range found[1:] {
			if other.event != found[0].event {
				return fmt.Errorf("%w: the %s of message %s, %s and %s", ErrMessageEndConflict, which, name, found[0].text(), other.text())
			}
		}
		if ends[i] = found[0].event; ends[i] == nil || ends[i].Use {
			return fmt.Errorf("%w: the %s %s of message %s", ErrMessageEndUnowned, which, flowEndText(found[0].stated), name)
		}
	}
	t := &Transfer{Message: sym, Name: name, From: ends[0], To: ends[1], Payload: usage.FlowEnds, PayloadOf: sym, position: len(l.graph.Transfers)}
	if err := l.payload(t); err != nil {
		return fmt.Errorf("%w: message %s", err, name)
	}
	l.graph.Transfers = append(l.graph.Transfers, t)
	ends[0].Sends = append(ends[0].Sends, t)
	ends[1].Receives = append(ends[1].Receives, t)
	return nil
}

// messageEnd is one event a message's source or target is: the one it states (nil where the stated end
// names no event) or the one the events of the lifelines give it.
type messageEnd struct {
	event  *SequenceEvent
	stated ast.Node
}

func (e messageEnd) text() string {
	if e.event != nil {
		return e.event.Text()
	}
	return flowEndText(e.stated)
}

// messageEnds are the events a message's source (end 0) or target (end 1) is: the one it states or is
// given, else those of every message it redefines (KerML 7.3.4.5), each read the same way. A message
// redefining several has to find one event among them (SysML 9.2.9.2.3: one source and one target event).
func (l *sequenceLowerer) messageEnds(sym *symbols.Symbol, end int, seen map[*symbols.Symbol]bool) ([]messageEnd, error) {
	seen[sym] = true
	if stated, scope := l.statedEnd(sym, end); stated != nil {
		return []messageEnd{{event: l.event(scope, stated), stated: stated}}, nil
	}
	given, err := l.givenEnd(sym, end)
	if err != nil || given != nil {
		return []messageEnd{{event: given}}, err
	}
	if l.resolver == nil {
		return nil, nil
	}
	var out []messageEnd
	for _, redefined := range l.model.DirectRedefinedFeatures(sym) {
		if seen[redefined] {
			continue
		}
		ends, err := l.messageEnds(redefined, end, seen)
		if err != nil {
			return nil, err
		}
		out = append(out, ends...)
	}
	return out, nil
}

// payload gives a transfer the payload its message and the messages that one redefines state. A
// redefinition is a subsetting (KerML 7.3.4.5, 7.3.4.4), so the payload conforms to every stated one:
// the transfer carries the stated payload conforming to all the others, and a message stating none that
// does is a typed error. A payload of several types holds values of all of them (KerML 7.3.4.2), so it
// conforms to another when each type of that one is met by one of its own, in whatever order they are
// listed. The value is the one the message states, else the one the messages it redefines bind, else
// the default they give (KerML 7.4.11); two of them binding one each, or two giving a default where
// none binds, is the same error.
func (l *sequenceLowerer) payload(t *Transfer) error {
	if l.resolver == nil {
		return nil
	}
	type statement struct {
		message *symbols.Symbol
		types   []*symbols.Symbol
	}
	var stated []statement
	for _, message := range append([]*symbols.Symbol{t.Message}, l.model.AllRedefinedFeatures(t.Message)...) {
		usage, ok := message.Decl.(*ast.Usage)
		if !ok || usage.FlowEnds == nil {
			continue
		}
		switch ends := usage.FlowEnds; {
		case ends.PayloadDecl != nil:
			stated = append(stated, statement{message: message, types: l.model.FeatureTypes(message.Scope.MemberDeclaring(ends.PayloadDecl))})
		case ends.Payload != nil:
			st := statement{message: message}
			if typ, _ := l.resolver.ResolveTarget(message.OwnerScope, ends.Payload); typ != nil {
				st.types = []*symbols.Symbol{typ}
			}
			stated = append(stated, st)
		}
	}
	if len(stated) > 0 {
		conforms := func(st, other statement) bool {
			for _, required := range other.types {
				if !slices.ContainsFunc(st.types, func(typ *symbols.Symbol) bool { return l.model.Conforms(typ, required) }) {
					return false
				}
			}
			return true
		}
		chosen := slices.IndexFunc(stated, func(st statement) bool {
			return !slices.ContainsFunc(stated, func(other statement) bool { return !conforms(st, other) })
		})
		if chosen < 0 {
			var names []string
			for _, st := range stated {
				for _, typ := range st.types {
					if !slices.Contains(names, typ.Name) {
						names = append(names, typ.Name)
					}
				}
			}
			return fmt.Errorf("%w: no one of the types %s conforms to the others", ErrMessagePayloadConflict, strings.Join(names, ", "))
		}
		t.PayloadOf = stated[chosen].message
		t.Payload = t.PayloadOf.Decl.(*ast.Usage).FlowEnds
	}
	what := "bind a value to it"
	valued := l.payloadValues(t.Message, false, map[*symbols.Symbol]bool{})
	if len(valued) == 0 {
		what = "give it a default value, and none binds one"
		valued = l.payloadValues(t.Message, true, map[*symbols.Symbol]bool{})
	}
	if len(valued) > 1 {
		return fmt.Errorf("%w: messages %s and %s each %s", ErrMessagePayloadConflict, orAnonymous(valued[0].Name), orAnonymous(valued[1].Name), what)
	}
	if len(valued) == 1 {
		t.Value, t.ValueOf = valued[0].Decl.(*ast.Usage).FlowEnds.PayloadDecl.Value, valued[0]
	}
	return nil
}

// payloadValues are the messages whose payload binds the value a message's payload has, or with byDefault
// gives its default: the message itself, else those every message it redefines reaches, each once. A default
// is looked for only where none binds, so one stated nearer never hides a bound value (KerML 7.4.11).
func (l *sequenceLowerer) payloadValues(sym *symbols.Symbol, byDefault bool, seen map[*symbols.Symbol]bool) []*symbols.Symbol {
	seen[sym] = true
	if usage, ok := sym.Decl.(*ast.Usage); ok && usage.FlowEnds != nil && usage.FlowEnds.PayloadDecl != nil &&
		usage.FlowEnds.PayloadDecl.Value != nil && usage.FlowEnds.PayloadDecl.ValueIsDefault == byDefault {
		return []*symbols.Symbol{sym}
	}
	var out []*symbols.Symbol
	for _, redefined := range l.model.DirectRedefinedFeatures(sym) {
		if !seen[redefined] {
			out = append(out, l.payloadValues(redefined, byDefault, seen)...)
		}
	}
	return out
}

// statedEnd is the node a message states its source (end 0) or target (end 1) with and the scope it resolves
// in: its `from` or `to`, or the parameter of its body redefining that event (SysML 8.4.12.2); nil for neither.
func (l *sequenceLowerer) statedEnd(sym *symbols.Symbol, end int) (ast.Node, *symbols.Scope) {
	if l.resolver == nil {
		usage, ok := sym.Decl.(*ast.Usage)
		if !ok || usage.FlowEnds == nil {
			return nil, nil
		}
		return ast.EndTarget([]ast.Node{usage.FlowEnds.From, usage.FlowEnds.To}[end]), sym.OwnerScope
	}
	stated, scope := l.model.StatedMessageEnd(sym, end)
	if stated == nil {
		return nil, nil
	}
	return ast.EndTarget(stated), scope
}

// givenEnd is the event referencing a message's source (end 0) or target (end 1) event (`event ping.sourceEvent`,
// SysML 7.9.5), else the occurrence at that end (`event ping.source`); events of two lifelines are a typed error.
func (l *sequenceLowerer) givenEnd(sym *symbols.Symbol, end int) (*SequenceEvent, error) {
	if l.resolver == nil {
		return nil, nil
	}
	for _, participant := range []bool{false, true} {
		var given *SequenceEvent
		for _, ev := range l.graph.Events {
			event, ok := l.model.MessageEventOf(ev.Symbol)
			if !ok || event.End != end || event.Participant != participant || event.Flow != sym {
				continue
			}
			if given != nil && given.Lifeline != ev.Lifeline {
				return nil, fmt.Errorf("%w: %s and %s", ErrMessageEndAmbiguous, given.Text(), ev.Text())
			}
			if given == nil {
				given = ev
			}
		}
		if given != nil {
			return given, nil
		}
	}
	return nil, nil
}

// order places the nodes in a stable topological order over the stated orders
// and each message's send-before-receive, and sorts the transfers by the
// position of the event each reaches, declaration order breaking ties.
func (l *sequenceLowerer) order() error {
	g := l.graph
	n := len(g.Events)
	later := make([][]int, n)
	indegree := make([]int, n)
	add := func(from, to *SequenceEvent) {
		later[from.position] = append(later[from.position], to.position)
		indegree[to.position]++
	}
	for _, o := range g.Orders {
		add(o.From, o.To)
	}
	for _, t := range g.Transfers {
		if t.From != t.To {
			add(t.From, t.To)
		}
	}
	at := make([]int, n)
	placed := 0
	ready := make([]int, 0, n)
	for i := 0; i < n; i++ {
		if indegree[i] == 0 {
			ready = append(ready, i)
		}
	}
	for len(ready) > 0 {
		sort.Ints(ready)
		i := ready[0]
		ready = ready[1:]
		at[i] = placed
		placed++
		g.Order = append(g.Order, g.Events[i])
		for _, j := range later[i] {
			indegree[j]--
			if indegree[j] == 0 {
				ready = append(ready, j)
			}
		}
	}
	if placed < n {
		var stuck []string
		for i := 0; i < n; i++ {
			if indegree[i] > 0 {
				stuck = append(stuck, g.Events[i].Text())
			}
		}
		return fmt.Errorf("%w: %s", ErrSequenceCycle, strings.Join(stuck, ", "))
	}
	sort.SliceStable(g.Transfers, func(i, j int) bool {
		a, b := g.Transfers[i], g.Transfers[j]
		if at[a.To.position] != at[b.To.position] {
			return at[a.To.position] < at[b.To.position]
		}
		return a.position < b.position
	})
	return nil
}

// Text names the node: an event as its lifeline's member, a use by its name.
func (ev *SequenceEvent) Text() string {
	if ev.Lifeline == nil {
		return ev.Symbol.Name
	}
	name := ev.Symbol.Name
	if usage, ok := ev.Symbol.Decl.(*ast.Usage); ok && name == "" {
		// An event with no name of its own is named by what it references: `client.(ping.sourceEvent)`.
		if rel := usage.ReferenceSubsetting(); rel != nil {
			name = "(" + strings.Join(endSegments(rel.Target), ".") + ")"
		}
	}
	return ev.Lifeline.Name + "." + orAnonymous(name)
}

// bodyMembers are the members a declaration's body writes, edges included, each
// unwrapped from its membership.
func bodyMembers(decl ast.Node) []ast.Node {
	var members []ast.Node
	switch d := decl.(type) {
	case *ast.Definition:
		members = d.Members
	case *ast.Usage:
		members = d.Members
	}
	out := make([]ast.Node, 0, len(members))
	for _, member := range members {
		out = append(out, unwrapMembership(member))
	}
	return out
}

// occurrenceText names an occurrence for a diagnostic.
func occurrenceText(decl ast.Node) string {
	switch d := decl.(type) {
	case *ast.Definition:
		return "occurrence def " + orAnonymous(d.Ident.Name)
	case *ast.Usage:
		name, _ := ast.EffectiveName(d)
		return "occurrence " + orAnonymous(name)
	}
	return "occurrence"
}
