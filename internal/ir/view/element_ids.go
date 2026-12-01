package view

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// identityOf reads the declared element's EffectiveID, or the positional identity of a
// declaration whose derived id is not its own: one with no name, or under an unnamed owner.
func (r *Renderer) identityOf(origin Origin) (name, id string) {
	if r == nil || !origin.Located() || r.model == nil || r.resolver == nil {
		return "", ""
	}
	index := r.resolver.Index()
	if index == nil {
		return "", ""
	}
	scope := index.DocumentRoot(origin.Doc)
	if scope == nil {
		return "", ""
	}
	sym := scope.DeclaredAt(origin.Span)
	if sym == nil {
		return "", ""
	}
	if sym.Named() {
		name = source.QualifiedNameOf(symbols.NameChain(sym))
	}
	info, ok := identity.Of(r.model, r.resolver, sym)
	if ok {
		id = info.EffectiveID
	}
	if !ok || info.Source == identity.SourceDerived {
		// The derived id stops at the nearest name the index knows, which a sibling or a member of
		// another unnamed body can share; the position is the declaration's own and is what a lookup resolves.
		if positional := r.positionalOf(origin.Doc, sym); positional != "" {
			id = identity.DerivedElementID(positional)
		} else if !sym.Named() && (!ok || info.FQN == index.GetFQN(sym)) {
			// An element its owner's declaration implies (a satisfied subject, a succession's end)
			// has neither a name nor a position: the owner's name is not an id of its own.
			id = ""
		}
	}
	return name, id
}

// positionalOf names sym by its position in doc, the way the element form does; empty for a
// declaration named without a position. It names the document at most once.
func (r *Renderer) positionalOf(doc string, sym *symbols.Symbol) string {
	if r == nil || sym == nil || sym.Decl == nil || doc == "" || r.resolver == nil || r.text == nil {
		return ""
	}
	r.positionalMu.Lock()
	defer r.positionalMu.Unlock()
	names, ok := r.positional[doc]
	if !ok {
		names = r.derivePositional(doc)
		if r.positional == nil {
			r.positional = make(map[string]map[ast.Node]string)
		}
		r.positional[doc] = names
	}
	return names[sym.Decl]
}

// derivePositional names the declarations of one document that the element form identifies by
// a position, from the tree the index holds and the notation the renderer reads. It resolves
// nothing: resolving the document here would change what later renderings of the model draw.
func (r *Renderer) derivePositional(doc string) map[ast.Node]string {
	index := r.resolver.Index()
	if index == nil {
		return nil
	}
	scope := index.DocumentRoot(doc)
	if scope == nil {
		return nil
	}
	root, ok := scope.Node().(*ast.RootNamespace)
	if !ok || root == nil {
		return nil
	}
	file := source.New(doc, []byte(r.text(doc, root.Span())))
	names, err := naming.Build(file, root, r.model, identity.Build(r.model, r.resolver, scope))
	if err != nil {
		return nil
	}
	positional := make(map[ast.Node]string)
	for decl, name := range names.FQN {
		if naming.IsPositionalIdentity(name) {
			positional[decl] = name
		}
	}
	return positional
}

// walkNodes visits every node of a rendering once, roots, compartment rows and
// children included. A rendering can share one node between several parents —
// folded rows and expanded type trees clone pointers rather than subtrees — so
// a plain recursive walk would re-enter shared nodes exponentially.
func walkNodes(roots []*Node, visit func(*Node)) {
	seen := make(map[*Node]bool)
	var walk func([]*Node)
	walk = func(nodes []*Node) {
		for _, node := range nodes {
			if node == nil || seen[node] {
				continue
			}
			seen[node] = true
			visit(node)
			for _, compartment := range node.Compartments {
				walk(compartment.Rows)
			}
			walk(node.Children)
		}
	}
	walk(roots)
}

// resolveElementIDs fills nodes, ports and edges with the identity their origins link by.
// The ids stay as data; nothing in the rendering points back into the model.
func (r *Renderer) resolveElementIDs(out *Rendering) {
	if r == nil || out == nil {
		return
	}
	cache := make(map[Origin]string)
	id := func(origin Origin) string {
		if !origin.Located() {
			return ""
		}
		if found, ok := cache[origin]; ok {
			return found
		}
		_, found := r.identityOf(origin)
		cache[origin] = found
		return found
	}
	walkNodes(out.Roots, func(node *Node) {
		node.ElementID = id(node.Origin)
		for i := range node.Ports {
			node.Ports[i].ElementID = id(node.Ports[i].Origin)
		}
	})
	for i := range out.Edges {
		out.Edges[i].ElementID = id(out.Edges[i].Origin)
	}
}
