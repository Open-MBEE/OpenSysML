package view

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// connectionContext is what a view stating ConnectionContext draws besides
// what it exposes: the connections it follows, and the elements drawn only to
// hold their ends, each with the members it is drawn with.
type connectionContext struct {
	// connectors are the connections followed, in the order they are drawn.
	connectors []*symbols.Symbol
	selected   map[*symbols.Symbol]bool
	// holders is each element drawn for the ends it holds, by the members
	// drawn in it; nothing else of it is drawn.
	holders map[*symbols.Symbol]map[*symbols.Symbol]bool
	// roots are the outermost holders, in the order they are first reached.
	roots []*symbols.Symbol
	// redefining are the exposed connections drawn as the one whose ends they inherit.
	redefining map[*symbols.Symbol]bool
}

// keeps reports whether owner, drawn under the context, draws member: every
// member of an element the view exposes, and of a holder those on the way to
// an end and the connections followed.
func (c *connectionContext) keeps(r *Renderer, owner, member *symbols.Symbol) bool {
	if c == nil {
		return true
	}
	kept, holder := c.holders[owner]
	if !holder {
		return true
	}
	if r.drawsConnector(member) {
		return c.selected[member]
	}
	return kept[member]
}

// connectionContextOf plans the context of a view stating ConnectionContext,
// nil for a view stating none: default renderings are untouched.
func (w *featureWalk) connectionContextOf(exposed []*symbols.Symbol) *connectionContext {
	r := w.r
	stated, ok := r.model.ConnectionContextOf(w.view)
	if !ok || w.mixed {
		return nil
	}
	if len(stated.Problems) > 0 {
		for _, problem := range stated.Problems {
			w.out.Notices = append(w.out.Notices, problem.Message+"; the view draws only what it exposes")
		}
		return nil
	}
	c := &connectionContext{selected: map[*symbols.Symbol]bool{}, holders: map[*symbols.Symbol]map[*symbols.Symbol]bool{},
		redefining: map[*symbols.Symbol]bool{}}
	whole := map[*symbols.Symbol]bool{}
	var features []*symbols.Symbol
	for _, elem := range exposed {
		if !r.drawsConnector(elem) && w.drawsFeature(elem) {
			whole[elem] = true
			features = append(features, elem)
		}
	}
	c.followExposed(w, stated, exposed, whole)
	if len(features) > 0 {
		c.followUnexposed(w, stated, whole)
	}
	// An exposed element inside a holder is drawn there, not beside it.
	for _, elem := range features {
		c.holdInside(w, elem, whole)
	}
	return c
}

// followExposed follows each exposed connection, and the one a connection redefining it
// without writing ends takes its ends from.
func (c *connectionContext) followExposed(w *featureWalk, stated *semantics.ConnectionContext, exposed []*symbols.Symbol, whole map[*symbols.Symbol]bool) {
	r := w.r
	for _, elem := range exposed {
		connector := elem
		if !r.drawsConnector(elem) {
			// A connection redefining one without writing ends attaches its ends.
			if connector = r.model.ConnectorEndsOrigin(elem); connector == nil || connector == elem {
				continue
			}
			c.redefining[elem] = true
		}
		if !c.selected[connector] {
			c.follow(w, stated, connector, whole, true)
		}
	}
}

// followUnexposed follows the model's connections and flows the view does not expose.
func (c *connectionContext) followUnexposed(w *featureWalk, stated *semantics.ConnectionContext, whole map[*symbols.Symbol]bool) {
	r := w.r
	for _, sym := range r.modelElements() {
		if r.followsConnection(sym) && !c.selected[sym] && !shownWhole(whole, sym) {
			c.follow(w, stated, sym, whole, false)
		}
	}
}

// holdInside draws elem under the nearest holder it is declared in, when there is one.
func (c *connectionContext) holdInside(w *featureWalk, elem *symbols.Symbol, whole map[*symbols.Symbol]bool) {
	var chain []*symbols.Symbol
	for sym := elem; sym != nil && w.drawsFeature(sym); sym = sym.Owner() {
		chain = append(chain, sym)
		if _, holder := c.holders[sym]; holder && sym != elem {
			slices.Reverse(chain)
			c.hold(chain, whole)
			return
		}
	}
}

// followsConnection reports whether a context follows sym from an exposed
// element: a connection or a flow, not a binding.
func (r *Renderer) followsConnection(sym *symbols.Symbol) bool {
	return !isBindingUsage(sym) && (r.model.IsConnectorUsage(sym) || isFlowUsage(sym))
}

// shownWhole reports whether sym is, or is declared in, an element the view
// exposes, which is drawn with all its members.
func shownWhole(whole map[*symbols.Symbol]bool, sym *symbols.Symbol) bool {
	for ; sym != nil; sym = sym.Owner() {
		if whole[sym] {
			return true
		}
	}
	return false
}

// follow adds connector when it passes the limits and filters and, unless exposed,
// has an end at or in an exposed element; one with an end a filter excludes is not followed.
func (c *connectionContext) follow(w *featureWalk, stated *semantics.ConnectionContext, connector *symbols.Symbol, whole map[*symbols.Symbol]bool, exposed bool) {
	r := w.r
	ends, _ := r.connectorEnds(connector)
	if len(ends) == 0 || stated.ConnectionType != nil && !r.typedBy(connector, stated.ConnectionType) {
		return
	}
	filters := r.walkFilters(w.view)
	if !exposed && !filters.none() && !r.admits(filters, connector) {
		return
	}
	paths := make([][]*symbols.Symbol, len(ends))
	near := make([]bool, len(ends))
	anyNear := false
	for i, end := range ends {
		paths[i] = w.endPath(connector, end.attachment)
		if paths[i] == nil {
			return
		}
	}
	paths = heldBelow(paths, connector.Owner())
	for i := range ends {
		near[i] = slices.ContainsFunc(paths[i], func(sym *symbols.Symbol) bool { return shownWhole(whole, sym) })
		anyNear = anyNear || near[i]
	}
	if !exposed && !anyNear {
		return
	}
	if stated.EndType != nil && !r.endsTypedBy(connector, paths, near, anyNear, stated.EndType) {
		return
	}
	if !filters.none() && slices.ContainsFunc(paths, func(path []*symbols.Symbol) bool {
		return slices.ContainsFunc(path, func(sym *symbols.Symbol) bool { return !shownWhole(whole, sym) && !r.admits(filters, sym) })
	}) {
		return
	}
	c.selected[connector] = true
	c.connectors = append(c.connectors, connector)
	for _, path := range paths {
		c.hold(path, whole)
	}
}

// heldBelow cuts from a connection's end paths what lies above its owner; paths
// that do not all run through it (an end outside it, a package's connection) stay whole.
func heldBelow(paths [][]*symbols.Symbol, owner *symbols.Symbol) [][]*symbols.Symbol {
	at := slices.Index(paths[0], owner)
	if at < 0 {
		return paths
	}
	for _, path := range paths[1:] {
		if len(path) <= at || !slices.Equal(path[:at+1], paths[0][:at+1]) {
			return paths
		}
	}
	out := make([][]*symbols.Symbol, len(paths))
	for i, path := range paths {
		out[i] = path[at:]
	}
	return out
}

// endsTypedBy reports whether the other ends of a connection are of limit:
// every end away from the exposed elements, or one end of a connection with
// none at them. An end is of limit when it, or an element it is nested in
// that does not contain the connection, is.
func (r *Renderer) endsTypedBy(connector *symbols.Symbol, paths [][]*symbols.Symbol, near []bool, anyNear bool, limit *symbols.Symbol) bool {
	contains := func(sym *symbols.Symbol) bool {
		for owner := connector.Owner(); owner != nil; owner = owner.Owner() {
			if owner == sym {
				return true
			}
		}
		return false
	}
	of := func(path []*symbols.Symbol) bool {
		return slices.ContainsFunc(path, func(sym *symbols.Symbol) bool { return !contains(sym) && r.typedBy(sym, limit) })
	}
	if !anyNear {
		return slices.ContainsFunc(paths, of)
	}
	far := 0
	for i, path := range paths {
		if near[i] {
			continue
		}
		far++
		if !of(path) {
			return false
		}
	}
	return far > 0
}

// typedBy reports whether sym is limit, specializes it, or has a type that does.
func (r *Renderer) typedBy(sym, limit *symbols.Symbol) bool {
	conforms := func(t *symbols.Symbol) bool {
		return t == limit || slices.Contains(r.model.AllSupertypes(t), limit)
	}
	return conforms(sym) || slices.ContainsFunc(r.model.FeatureTypes(sym), conforms)
}

// hold draws the elements of path, outermost first, down to the first one the
// view exposes, each with the next as a member.
func (c *connectionContext) hold(path []*symbols.Symbol, whole map[*symbols.Symbol]bool) {
	for i, sym := range path {
		if shownWhole(whole, sym) {
			return
		}
		if i == 0 && !slices.Contains(c.roots, sym) {
			c.roots = append(c.roots, sym)
		}
		if c.holders[sym] == nil {
			c.holders[sym] = map[*symbols.Symbol]bool{}
		}
		if i+1 < len(path) {
			c.holders[sym][path[i+1]] = true
		}
	}
}

// endPath is the features containing the element the end's first name is a member of,
// own or inherited, then that element and each feature named; nil when a name does not resolve.
func (w *featureWalk) endPath(connector *symbols.Symbol, attachment ast.Node) []*symbols.Symbol {
	named := w.chainFeatures(connector, attachment)
	if len(named) == 0 {
		return nil
	}
	holder := named[0].Owner()
	for sym := connector.Owner(); sym != nil && sym != holder; sym = sym.Owner() {
		if (featureLike(sym) || sym.Kind.IsDefinition()) && slices.Contains(w.r.effectiveMembers(sym), named[0]) {
			holder = sym
			break
		}
	}
	var above []*symbols.Symbol
	for sym := holder; sym != nil && w.drawsFeature(sym); sym = sym.Owner() {
		above = append(above, sym)
	}
	slices.Reverse(above)
	return append(above, named...)
}

// chainFeatures resolves each feature a connector end names, in chain order.
func (w *featureWalk) chainFeatures(connector *symbols.Symbol, attachment ast.Node) []*symbols.Symbol {
	if attachment == nil {
		return nil
	}
	var prefix []*symbols.Symbol
	if operand := chainOperand(attachment); operand != nil {
		if prefix = w.chainFeatures(connector, operand); prefix == nil {
			return nil
		}
	}
	target, ok := w.r.resolver.ResolveTarget(connector.OwnerScope, attachment)
	if !ok || target == nil {
		return nil
	}
	return append(prefix, target)
}
