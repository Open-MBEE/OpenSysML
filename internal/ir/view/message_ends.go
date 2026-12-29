package view

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// messageEndNames name the ends of a message in a notice, by their index.
var messageEndNames = [2]string{"source", "target"}

// statedMessage is a message flow's ends are read from, and the features it is named through from where flow
// is, outermost first: `i` for the ping of `message flow :> i.ping`.
type statedMessage struct {
	flow    *symbols.Symbol
	through []*symbols.Symbol
}

// path is the features the message is named by, itself last.
func (s statedMessage) path() []*symbols.Symbol {
	return append(slices.Clone(s.through), s.flow)
}

// endStatings are the flows whose stated ends and events flow's ends are read from, nearest first: itself,
// then the flow usages it redefines or subsets, whose events it inherits.
func (r *Renderer) endStatings(flow *symbols.Symbol) []statedMessage {
	out := []statedMessage{{flow: flow}}
	seen := map[*symbols.Symbol]bool{flow: true}
	for i := 0; i < len(out); i++ {
		for _, general := range r.model.DirectSupertypes(out[i].flow) {
			if usage, ok := general.Decl.(*ast.Usage); seen[general] || !ok || usage.Kind != ast.UsageFlow || r.libraryDeclared(general) {
				continue
			}
			seen[general] = true
			out = append(out, statedMessage{general, append(slices.Clone(out[i].through), r.namedThrough(out[i].flow, general)...)})
		}
	}
	return out
}

// namedThrough are the features the chain by which feature redefines or subsets general names it through.
func (r *Renderer) namedThrough(feature, general *symbols.Symbol) []*symbols.Symbol {
	for _, rel := range semantics.RelationshipsOf(feature) {
		if rel == nil || rel.Kind != ast.RelSubsets && rel.Kind != ast.RelRedefines {
			continue
		}
		if path := r.model.ChainTargetPath(feature, rel.Kind, rel.Target); len(path) > 0 && path[len(path)-1] == general {
			return path[:len(path)-1]
		}
	}
	return nil
}

// givingEvent is an event on a lifeline that references an end of a message, and the features it names the
// message by, outermost first: `i.ping` for `event i.ping.sourceEvent`, led by the lifeline where that holds them.
type givingEvent struct {
	lifelineEnd
	message []*symbols.Symbol
}

// declaredThrough reports whether inner is declared in the last feature of path, that one in the feature before
// it, and so on, each by itself or by a feature redefining it.
func (r *Renderer) declaredThrough(inner *symbols.Symbol, path []*symbols.Symbol) bool {
	for i := len(path) - 1; i >= 0; i-- {
		if inner = inner.Owner(); !r.standsFor(inner, path[i]) {
			return false
		}
	}
	return true
}

// standsFor reports whether sym is feature or redefines it.
func (r *Renderer) standsFor(sym, feature *symbols.Symbol) bool {
	return sym != nil && (sym == feature || slices.Contains(r.model.AllRedefinedFeatures(sym), feature))
}

// sameFeatures reports whether two paths name the same features, each itself or by one redefining it.
func (r *Renderer) sameFeatures(path, other []*symbols.Symbol) bool {
	return slices.EqualFunc(path, other, func(a, b *symbols.Symbol) bool { return r.standsFor(a, b) || r.standsFor(b, a) })
}

// eventsOn are the events on the lifelines that give the messages of the rendering their ends.
func (e *lifelineEnds) eventsOn(event semantics.MessageEvent) []givingEvent {
	if e.events == nil {
		e.events = map[semantics.MessageEvent][]givingEvent{}
		shown := make(map[*Node]*symbols.Symbol, len(e.lifelines))
		for sym, lifeline := range e.lifelines {
			shown[lifeline] = sym
		}
		for _, lifeline := range e.out.Roots {
			if sym := shown[lifeline]; sym != nil {
				e.collectEvents(lifeline, []*symbols.Symbol{sym}, map[*symbols.Symbol]bool{})
			}
		}
	}
	return e.events[event]
}

// collectEvents records the message events the last of within, features nested from the lifeline's own on, holds,
// declared or inherited, and those of the features nested in it that are on no lifeline of their own.
func (e *lifelineEnds) collectEvents(lifeline *Node, within []*symbols.Symbol, visited map[*symbols.Symbol]bool) {
	if len(within) > maxTreeDepth {
		return
	}
	sym := within[len(within)-1]
	for _, source := range append([]*symbols.Symbol{sym}, e.r.model.AllSupertypes(sym)...) {
		if visited[source] || e.r.libraryDeclared(source) {
			continue
		}
		visited[source] = true
		for _, member := range e.r.containedMembers(source) {
			if e.lifelines[member] != nil || isFlowUsage(member) {
				continue
			}
			event, ok := e.r.model.MessageEventOf(member)
			if !ok {
				e.collectEvents(lifeline, append(slices.Clone(within), member), visited)
				continue
			}
			if held := e.r.memberFor(sym, member); held != nil {
				path, _ := e.r.model.ReferencedFeatureChain(member)
				message := path[:len(path)-1]
				for i := len(within) - 1; i >= 0; i-- {
					if e.r.holds(within[i], message[0]) {
						message = append(slices.Clone(within[:i+1]), message...)
						break
					}
				}
				e.events[event] = append(e.events[event], givingEvent{lifelineEnd{lifeline, held}, message})
			}
		}
	}
}

// givenEnd is the end of flow that an event on a lifeline gives by naming it (`event ping.sourceEvent`) in flow or
// in stating, which flow redefines or subsets; events on several lifelines leave it undetermined, as rivals.
func (e *lifelineEnds) givenEnd(flow *symbols.Symbol, stating statedMessage, end int) (given lifelineEnd, rivals []*Node) {
	for _, participant := range []bool{false, true} {
		var found []lifelineEnd
		for _, event := range e.eventsOn(semantics.MessageEvent{Flow: stating.flow, End: end, Participant: participant}) {
			if e.r.names(event.message, flow, stating) {
				found = append(found, event.lifelineEnd)
			}
		}
		found = e.withoutInherited(found)
		if len(found) == 0 {
			continue
		}
		for _, other := range found {
			if !slices.Contains(rivals, other.lifeline) {
				rivals = append(rivals, other.lifeline)
			}
		}
		if len(rivals) > 1 {
			return lifelineEnd{}, rivals
		}
		return found[0], nil
	}
	return lifelineEnd{}, nil
}

// names reports whether message, the features an event names a message by, leads to stating from where flow is.
func (r *Renderer) names(message []*symbols.Symbol, flow *symbols.Symbol, stating statedMessage) bool {
	path := stating.path()
	outer := len(message) - len(path)
	return outer >= 0 && r.sameFeatures(message[outer:], path) && r.declaredThrough(flow, message[:outer])
}

// withoutInherited leaves out the events on a definition where a usage of it is shown (`part client : Client`), and
// those a lifeline has only from another one shown, as `part backup :>> client` has client's.
func (e *lifelineEnds) withoutInherited(found []lifelineEnd) []lifelineEnd {
	shown := map[*Node]*symbols.Symbol{}
	for sym, lifeline := range e.lifelines {
		shown[lifeline] = sym
	}
	isUsage := func(sym *symbols.Symbol) bool {
		_, ok := sym.Decl.(*ast.Usage)
		return ok
	}
	return slices.DeleteFunc(slices.Clone(found), func(end lifelineEnd) bool {
		sym := shown[end.lifeline]
		return slices.ContainsFunc(found, func(other lifelineEnd) bool {
			rival := shown[other.lifeline]
			if other.lifeline == end.lifeline {
				return false
			}
			if isUsage(sym) != isUsage(rival) {
				return isUsage(rival) && e.r.specializes(rival, sym)
			}
			return e.r.specializes(sym, rival) && e.r.standsFor(end.occurrence, other.occurrence)
		})
	})
}

// messageEnds are the two ends of a message on the lifelines, each as the message states it or as an event on
// a lifeline gives it; notice says why it has none where ok is false.
func (r *Renderer) messageEnds(flow *symbols.Symbol, ends *lifelineEnds) (at [2]lifelineEnd, notice string, ok bool) {
	subject := r.subject(flow, messageKind(flow))
	var missing []string
	for i := range at {
		for _, stating := range r.endStatings(flow) {
			if end, scope := r.model.StatedMessageEnd(stating.flow, i); end != nil {
				occurrence, lifeline := r.statedEnd(stating, scope, ast.EndTarget(end), ends)
				if lifeline == nil {
					return at, fmt.Sprintf("%s attaches to %s, which is on no lifeline the rendering shows; no message is drawn",
						subject, endText(end)), false
				}
				at[i] = lifelineEnd{lifeline, occurrence}
				break
			}
			given, rivals := ends.givenEnd(flow, stating, i)
			if len(rivals) > 0 {
				names := make([]string, len(rivals))
				for j, rival := range rivals {
					names[j] = rival.Name
				}
				return at, fmt.Sprintf("%s has its %s event on more than one lifeline (%s); no message is drawn",
					subject, messageEndNames[i], strings.Join(names, ", ")), false
			}
			if given.lifeline != nil {
				at[i] = given
				break
			}
		}
		if at[i].lifeline == nil {
			missing = append(missing, messageEndNames[i])
		}
	}
	if len(missing) > 0 {
		return at, fmt.Sprintf("%s states no %s; no message is drawn", subject, strings.Join(missing, " and ")), false
	}
	return at, "", true
}

// statedEnd is messageEnd for an end that stating states: one within an occurrence stating is named through
// (`:> i.ping`) is on the lifeline of that occurrence, as `from i.sent` would be.
func (r *Renderer) statedEnd(stating statedMessage, scope *symbols.Scope, end ast.Node, ends *lifelineEnds) (*symbols.Symbol, *Node) {
	through, _ := r.endPath(stating, scope, end)
	if len(through) == 0 {
		return r.messageEnd(scope, end, ends)
	}
	for _, feature := range slices.Backward(through) {
		if lifeline := ends.lifelineOf(feature); lifeline != nil {
			return feature, lifeline
		}
	}
	return nil, nil
}

// endPath are the features naming an end that stating states, outermost first, and those stating is named through
// that lead to the innermost one holding them: none for an end outside every one.
func (r *Renderer) endPath(stating statedMessage, scope *symbols.Scope, end ast.Node) (through, path []*symbols.Symbol) {
	path = r.chainFeatures(scope, end)
	slices.Reverse(path)
	if len(path) > 0 {
		for i, feature := range slices.Backward(stating.through) {
			if r.holds(feature, path[0]) {
				return stating.through[:i+1], path
			}
		}
	}
	return nil, path
}

// chainFeatures are the features a message end names, innermost first: `client.inner.sent` names sent, inner
// and client.
func (r *Renderer) chainFeatures(scope *symbols.Scope, end ast.Node) []*symbols.Symbol {
	var out []*symbols.Symbol
	for attachment := end; attachment != nil; attachment = chainOperand(attachment) {
		feature, ok := r.resolver.ResolveTarget(scope, attachment)
		if !ok {
			break
		}
		out = append(out, feature)
	}
	return out
}

// redefinedOn is the lifeline standing for the innermost feature of chain that one redefines (`part :>> client`),
// and the occurrence the chain names as that lifeline holds it. A lifeline the chain names itself comes first.
func (e *lifelineEnds) redefinedOn(chain []*symbols.Symbol) (*symbols.Symbol, *Node) {
	if slices.ContainsFunc(chain, func(feature *symbols.Symbol) bool { return e.lifelines[feature] != nil }) {
		return nil, nil
	}
	for i, feature := range chain {
		var held *symbols.Symbol
		var on *Node
		for sym, lifeline := range e.lifelines {
			if !slices.Contains(e.r.model.AllRedefinedFeatures(sym), feature) {
				continue
			}
			member := sym
			for j := i - 1; j >= 0 && member != nil; j-- {
				member = e.r.memberFor(member, chain[j])
			}
			if member != nil && (on == nil || slices.Index(e.out.Roots, lifeline) < slices.Index(e.out.Roots, on)) {
				held, on = member, lifeline
			}
		}
		if on != nil {
			return held, on
		}
	}
	return nil, nil
}

// messageEnds are where a message without both ends in its own `from` and `to` attaches: what it or a message
// it redefines or subsets states, else the drawn event giving that end; nil where an end has none or several.
func (w *featureWalk) messageEnds(message *symbols.Symbol, within *Node) []edgeEnd {
	if !isFlowUsage(message) {
		return nil
	}
	var out []edgeEnd
	for i := range messageEndNames {
		var found []edgeEnd
		for _, stating := range w.r.endStatings(message) {
			if stated, scope := w.r.model.StatedMessageEnd(stating.flow, i); stated != nil {
				if at := w.statedEnd(message, stating, scope, within, ast.EndTarget(stated)); at.node != nil {
					found = append(found, at)
				}
				break
			}
			if found = w.givenEnd(stating, i, within); len(found) > 0 {
				break
			}
		}
		if len(found) != 1 {
			return nil
		}
		out = append(out, found[0])
	}
	return out
}

// statedEnd is where an end that stating states attaches: the innermost node drawn on the way its path leads from
// within, none where that does not reach the occurrence holding the end; one held by no node is found as endNode does.
func (w *featureWalk) statedEnd(message *symbols.Symbol, stating statedMessage, scope *symbols.Scope, within *Node, end ast.Node) edgeEnd {
	through, path := w.r.endPath(stating, scope, end)
	if len(path) == 0 || w.mixed && path[len(path)-1].Owner() != nil && !mixedStructural(path[len(path)-1].Owner()) {
		return w.endNode(message, scope, within, end)
	}
	node, rest := w.locate(append(slices.Clone(through), path...), within)
	switch {
	case len(rest) > len(path):
		return edgeEnd{}
	case node == nil:
		return w.endNode(message, scope, within, end)
	}
	at := edgeEnd{node: node}
	for _, feature := range rest {
		if w.excluded(feature) {
			return edgeEnd{}
		}
		if inner := w.memberEnd(at.node, feature); inner.node != nil {
			at = inner
		}
	}
	return at
}

// drawnPlaces index what a walk drew, read once the walk is over: the feature each node draws, the nodes in each, the
// roots under nil, and by the node each names its message in, the events that reference an end of a message.
type drawnPlaces struct {
	shown  map[*Node]*symbols.Symbol
	inside map[*Node][]*Node
	events map[semantics.MessageEvent]map[*Node][]placedEvent
}

// placedEvent is an event drawn and the features it names its message by from the node that is in.
type placedEvent struct {
	at      edgeEnd
	message []*symbols.Symbol
}

// drawn is the index of what the walk drew.
func (w *featureWalk) drawn() *drawnPlaces {
	if w.places != nil {
		return w.places
	}
	w.places = &drawnPlaces{map[*Node]*symbols.Symbol{}, map[*Node][]*Node{}, map[semantics.MessageEvent]map[*Node][]placedEvent{}}
	for _, site := range w.sites {
		if node := site.at.node; site.at.port == "" {
			w.places.shown[node] = site.sym
			w.places.inside[w.parent[node]] = append(w.places.inside[w.parent[node]], node)
		}
	}
	for _, site := range w.sites {
		event, ok := w.r.model.MessageEventOf(site.sym)
		if !ok {
			continue
		}
		around := site.at.node
		if site.at.port == "" {
			around = w.parent[around]
		}
		named, _ := w.r.model.ReferencedFeatureChain(site.sym)
		node, message := w.locate(named[:len(named)-1], around)
		if w.places.events[event] == nil {
			w.places.events[event] = map[*Node][]placedEvent{}
		}
		w.places.events[event][node] = append(w.places.events[event][node], placedEvent{site.at, message})
	}
	return w.places
}

// givenEnd are the events drawn that reference the event at an end of the message found in within, else the
// participant there.
func (w *featureWalk) givenEnd(message statedMessage, end int, within *Node) []edgeEnd {
	node, path := w.locate(message.path(), within)
	for _, participant := range []bool{false, true} {
		var found []edgeEnd
		for _, event := range w.drawn().events[semantics.MessageEvent{Flow: message.flow, End: end, Participant: participant}][node] {
			if w.r.sameFeatures(event.message, path) {
				found = append(found, event.at)
			}
		}
		if len(found) > 0 {
			return found
		}
	}
	return nil
}

// locate follows path, features named from within the node around, to the innermost node drawing one of them, and
// returns the rest of path, which is not drawn: `s1.ping` leads to the node of s1 and leaves ping.
func (w *featureWalk) locate(path []*symbols.Symbol, around *Node) (*Node, []*symbols.Symbol) {
	places, node := w.drawn(), around
	for node != nil && !w.r.holds(places.shown[node], path[0]) {
		node = w.parent[node]
	}
	if node == nil {
		// A feature shown without its owner is a root: `a.sub.ping` leads to it where a declares it.
		for i := range path[:len(path)-1] {
			if root := w.standing(nil, path[i], path[:i]); root != nil {
				node, path = root, path[i+1:]
				break
			}
		}
	}
	for len(path) > 1 {
		inner := w.standing(node, path[0], nil)
		if inner == nil {
			break
		}
		node, path = inner, path[1:]
	}
	return node, path
}

// standing is the node in the node in that draws feature, else the first there standing for it (`part :>> client`),
// that is declared through the features before it.
func (w *featureWalk) standing(in *Node, feature *symbols.Symbol, through []*symbols.Symbol) *Node {
	places := w.drawn()
	var standing *Node
	for _, node := range places.inside[in] {
		shown := places.shown[node]
		if !w.r.standsFor(shown, feature) || len(through) > 0 && !w.r.declaredThrough(shown, through) {
			continue
		}
		if shown == feature {
			return node
		}
		if standing == nil {
			standing = node
		}
	}
	return standing
}
