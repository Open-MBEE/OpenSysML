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

// endStatings are the flows whose stated ends and events flow's ends are read from, nearest first: itself,
// then the flow usages it redefines or subsets, whose events it inherits.
func (r *Renderer) endStatings(flow *symbols.Symbol) []*symbols.Symbol {
	out := []*symbols.Symbol{flow}
	for _, general := range r.model.AllSupertypes(flow) {
		if usage, ok := general.Decl.(*ast.Usage); ok && usage.Kind == ast.UsageFlow && !r.libraryDeclared(general) {
			out = append(out, general)
		}
	}
	return out
}

// givingEvent is an event on a lifeline that references an end of a message, and the features its chain names
// the message through, outermost first: `i` for `event i.ping.sourceEvent`.
type givingEvent struct {
	lifelineEnd
	through []*symbols.Symbol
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
				e.collectEvents(lifeline, sym, map[*symbols.Symbol]bool{}, 0)
			}
		}
	}
	return e.events[event]
}

// collectEvents records the message events sym holds on lifeline, declared or inherited, and those of the
// features nested in it that are on no lifeline of their own.
func (e *lifelineEnds) collectEvents(lifeline *Node, sym *symbols.Symbol, visited map[*symbols.Symbol]bool, depth int) {
	if depth >= maxTreeDepth {
		return
	}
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
				e.collectEvents(lifeline, member, visited, depth+1)
				continue
			}
			if held := e.r.memberFor(sym, member); held != nil {
				path, _ := e.r.model.ReferencedFeatureChain(member)
				e.events[event] = append(e.events[event], givingEvent{lifelineEnd{lifeline, held}, path[:len(path)-2]})
			}
		}
	}
}

// givenEnd is the end of flow that an event on a lifeline gives by naming it (`event ping.sourceEvent`) in flow or
// in stating, which flow redefines or subsets; events on several lifelines leave it undetermined, as rivals.
func (e *lifelineEnds) givenEnd(flow, stating *symbols.Symbol, end int) (given lifelineEnd, rivals []*Node) {
	for _, participant := range []bool{false, true} {
		var found []lifelineEnd
		for _, event := range e.eventsOn(semantics.MessageEvent{Flow: stating, End: end, Participant: participant}) {
			if e.r.declaredThrough(flow, event.through) {
				found = append(found, event.lifelineEnd)
			}
		}
		found = e.withoutGenerals(found)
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

// withoutGenerals leaves out the events on the lifeline of a definition where a lifeline
// specializing it holds them too: `part client : Client` stands for Client's events.
func (e *lifelineEnds) withoutGenerals(found []lifelineEnd) []lifelineEnd {
	shown := map[*Node]*symbols.Symbol{}
	for sym, lifeline := range e.lifelines {
		shown[lifeline] = sym
	}
	return slices.DeleteFunc(slices.Clone(found), func(end lifelineEnd) bool {
		return slices.ContainsFunc(found, func(other lifelineEnd) bool {
			return other.lifeline != end.lifeline && e.r.specializes(shown[other.lifeline], shown[end.lifeline])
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
			if end, scope := r.model.StatedMessageEnd(stating, i); end != nil {
				occurrence, lifeline := r.messageEnd(scope, ast.EndTarget(end), ends)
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
			if stated, scope := w.r.model.StatedMessageEnd(stating, i); stated != nil {
				if at := w.endNode(message, scope, within, ast.EndTarget(stated)); at.node != nil {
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

// givenEnd are the events drawn that reference the event at an end of the message found in within, else the
// participant there.
func (w *featureWalk) givenEnd(message *symbols.Symbol, end int, within *Node) []edgeEnd {
	for _, participant := range []bool{false, true} {
		var found []edgeEnd
		want := semantics.MessageEvent{Flow: message, End: end, Participant: participant}
		for _, site := range w.sites {
			if event, ok := w.r.model.MessageEventOf(site.sym); ok && event == want && w.referencesInto(site, within) {
				found = append(found, site.at)
			}
		}
		if len(found) > 0 {
			return found
		}
	}
	return nil
}

// referencesInto reports whether the chain event names a message by leads to the one within holds: `s1.ping.sourceEvent`
// names that of s1, not of an s2 typed alike. A feature not drawn has to declare the outermost one drawn.
func (w *featureWalk) referencesInto(event drawnSite, within *Node) bool {
	path, _ := w.r.model.ReferencedFeatureChain(event.sym)
	around, inner := within, path[len(path)-2]
	i := len(path) - 3
	for ; i >= 0 && around != nil; i-- {
		drawn := w.drawnAs(around, path[i])
		if drawn == nil {
			return false
		}
		around, inner = w.parent[around], drawn
	}
	return w.r.declaredThrough(inner, path[:i+1]) && w.holderOf(path[0], event) == around
}

// holderOf is the innermost node around event drawing an element that has feature as a member; nil without one.
func (w *featureWalk) holderOf(feature *symbols.Symbol, event drawnSite) *Node {
	node := event.at.node
	if event.at.port == "" {
		node = w.parent[node]
	}
	for ; node != nil; node = w.parent[node] {
		if slices.ContainsFunc(w.sites, func(site drawnSite) bool {
			return site.at.node == node && site.at.port == "" && w.r.memberFor(site.sym, feature) != nil
		}) {
			return node
		}
	}
	return nil
}

// drawnAs is the symbol node draws that is feature or redefines it; nil without one.
func (w *featureWalk) drawnAs(node *Node, feature *symbols.Symbol) *symbols.Symbol {
	for _, site := range w.sites {
		if site.at.node == node && site.at.port == "" && w.r.standsFor(site.sym, feature) {
			return site.sym
		}
	}
	return nil
}
