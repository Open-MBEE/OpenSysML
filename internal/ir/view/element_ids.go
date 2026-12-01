package view

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// identityOf reads the qualified name and the element id (elementIDOf) of the declaration at origin.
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
	return name, r.elementIDOf(index, origin.Doc, sym)
}

// elementIDOf is the id the element form writes for sym, declared in doc: its EffectiveID, the
// positional identity where the derived id is not its own, or the id minted under its owner's
// for an element the owner's declaration implies; empty where the form's id is not known here.
func (r *Renderer) elementIDOf(index *symbols.Index, doc string, sym *symbols.Symbol) string {
	info, ok := identity.Of(r.model, r.resolver, sym)
	if ok && info.Source != identity.SourceDerived {
		return info.EffectiveID
	}
	// The derived id stops at the nearest name the index knows, which a sibling or a member of
	// another unnamed body can share; the position is the declaration's own and is what a lookup resolves.
	if positional := r.positionalOf(doc, sym); positional != "" {
		return identity.DerivedElementID(positional)
	}
	if ok && (sym.Named() || info.FQN != index.GetFQN(sym)) {
		return info.EffectiveID
	}
	if !ok && sym.Kind == symbols.SymbolAlias {
		// An alias is no element; the form writes its membership under the alias's name, as it is
		// named for the conversion: a name spelled like a position ('@0') keeps its quotes.
		if name := r.namedOf(doc, sym); name != "" {
			return identity.DerivedElementID(name)
		}
		return ""
	}
	// With neither a name nor a position the owner's name is not an id of its own.
	owner := sym.Owner()
	if owner == nil || sym.Named() {
		return ""
	}
	usage, ok := owner.Decl.(*ast.Usage)
	if !ok {
		return ""
	}
	switch decl := sym.Decl.(type) {
	case *ast.ConnectorEnd:
		if at := slices.Index(usage.ConnectorEnds, decl); at >= 0 && decl.AttachedTarget() != nil {
			if connector := r.elementIDOf(index, doc, owner); connector != "" {
				return identity.ConnectorEndID(connector, at)
			}
		}
	case *ast.Relationship:
		if usage.Kind == ast.UsageSatisfy && decl.Kind == ast.RelSubject && decl.Target != nil {
			if satisfy := r.elementIDOf(index, doc, owner); satisfy != "" {
				return identity.SatisfySubjectID(satisfy)
			}
		}
	}
	return ""
}

// positionalOf names sym by its position in doc, the way the element form does; empty for a
// declaration named without a position.
func (r *Renderer) positionalOf(doc string, sym *symbols.Symbol) string {
	if name := r.namedOf(doc, sym); naming.IsPositionalIdentity(name) {
		return name
	}
	return ""
}

// namedOf is the qualified name the conversion names sym's declaration by in doc, a positional
// identity where it has no name of its own. It names the document at most once.
func (r *Renderer) namedOf(doc string, sym *symbols.Symbol) string {
	if r == nil || sym == nil || sym.Decl == nil || doc == "" || r.resolver == nil || r.text == nil {
		return ""
	}
	r.namedMu.Lock()
	defer r.namedMu.Unlock()
	names, ok := r.named[doc]
	if !ok {
		names = r.deriveNames(doc)
		if r.named == nil {
			r.named = make(map[string]map[ast.Node]string)
		}
		r.named[doc] = names
	}
	return names[sym.Decl]
}

// deriveNames names the declarations of one document as the conversion does, from the tree the
// index holds and the notation the renderer reads. It resolves nothing: resolving the document
// here would change what later renderings of the model draw.
func (r *Renderer) deriveNames(doc string) map[ast.Node]string {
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
	return names.FQN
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
