package view

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ElementIDs is the table of element ids a frontend hands the renderer: the ids the element form
// writes, which the frontend's lookups resolve. The renderer mints none of its own; without a
// table a rendering carries no element id.
type ElementIDs interface {
	// ElementID is the id of the element sym reflects, "" when the form writes none.
	ElementID(sym *symbols.Symbol) string
	// RelationshipID is the id of the relationship owner's declaration states as clause.
	RelationshipID(owner *symbols.Symbol, clause *ast.Relationship) string
	// TypingID is the id of the typing owner's declaration states of the type target.
	TypingID(owner, target *symbols.Symbol) string
	// ImportID is the id of the import or expose decl declares in owner.
	ImportID(owner *symbols.Symbol, decl *ast.Import) string
	// DeclarationID is the id of the element decl declares in its own right, for one no symbol is declared at.
	DeclarationID(decl ast.Node) string
	// ExpressionID is the id of the element the expression expr is as its owner states it.
	ExpressionID(expr ast.Node) string
	// LoopBodyID is the id of the action the body of the loop decl writes is.
	LoopBodyID(loop ast.Node) string
}

// ElementIDDocument is one document of the model a table of element ids is opened over, as parsed.
type ElementIDDocument struct {
	File *source.SourceFile
	Root *ast.RootNamespace
	// Unreadable is why the parser could not read the document whole, nil when it could.
	Unreadable error
}

// ElementIDSource opens the table of the model docs make over index, reading through a semantic
// model of its own so the rendering's is left as it was. The converter registers one, so a binary
// that links no translator renders without element ids.
type ElementIDSource func(index *symbols.Index, docs []ElementIDDocument, text SourceText) ElementIDs

var elementIDSource ElementIDSource

// RegisterElementIDSource installs the source renderings read element ids from.
func RegisterElementIDSource(s ElementIDSource) {
	if elementIDSource != nil {
		panic("view: element-id source registered twice")
	}
	elementIDSource = s
}

// OpenElementIDs opens the registered source over docs; nil when none is linked.
func OpenElementIDs(index *symbols.Index, docs []ElementIDDocument, text SourceText) ElementIDs {
	if elementIDSource == nil {
		return nil
	}
	return elementIDSource(index, docs, text)
}

// SetElementIDs gives the renderer the table its renderings and link sites read element ids from.
func (r *Renderer) SetElementIDs(ids ElementIDs) {
	// A nil table of some concrete type would answer as one.
	if ids != nil {
		r.ids = ids
	}
}

// declaredAt is the symbol declared at origin, nil when none is.
func (r *Renderer) declaredAt(origin Origin) *symbols.Symbol {
	if r == nil || !origin.Located() || r.model == nil || r.resolver == nil {
		return nil
	}
	index := r.resolver.Index()
	if index == nil {
		return nil
	}
	scope := index.DocumentRoot(origin.Doc)
	if scope == nil {
		return nil
	}
	return scope.DeclaredAt(origin.Span)
}

// identityOf reads the qualified name and the element id of the declaration at origin.
func (r *Renderer) identityOf(origin Origin) (name, id string) {
	sym := r.declaredAt(origin)
	if sym == nil {
		return "", ""
	}
	if sym.Named() {
		name = source.QualifiedNameOf(symbols.NameChain(sym))
	}
	return name, r.elementID(sym)
}

// elementID is the id the table holds for sym.
func (r *Renderer) elementID(sym *symbols.Symbol) string {
	if r == nil || r.ids == nil || sym == nil {
		return ""
	}
	return r.ids.ElementID(sym)
}

// relationshipID is the id the table holds for the relationship owner's declaration states as clause.
func (r *Renderer) relationshipID(owner *symbols.Symbol, clause *ast.Relationship) string {
	if r == nil || r.ids == nil || owner == nil || clause == nil {
		return ""
	}
	return r.ids.RelationshipID(owner, clause)
}

// structuralID is the id of the relationship of sym to target a structural edge of kind draws: the clause
// stating it, or for a member whose declaration writes its type without one (a subject, a metadata
// annotation) the typing by target.
func (r *Renderer) structuralID(sym *symbols.Symbol, clause *ast.Relationship, kind EdgeKind, target *symbols.Symbol) string {
	if id := r.relationshipID(sym, clause); id != "" || kind != EdgeTyping {
		return id
	}
	return r.typingID(sym, target)
}

// typingID is the id of the typing by which sym is of the drawn type target.
func (r *Renderer) typingID(sym, target *symbols.Symbol) string {
	if r == nil || r.ids == nil || sym == nil || target == nil {
		return ""
	}
	return r.ids.TypingID(sym, target)
}

// memberID is the id of the member owner's body knows by the language's name: its `start` or its `done`.
func (r *Renderer) memberID(owner *symbols.Symbol, name string) string {
	if r == nil || r.ids == nil || owner == nil {
		return ""
	}
	member, ok := r.model.LookupMember(owner, name)
	if !ok {
		return ""
	}
	return r.elementID(member)
}

// declarationID is the id of the element decl declares in its own right.
func (r *Renderer) declarationID(decl ast.Node) string {
	if r == nil || r.ids == nil || decl == nil {
		return ""
	}
	return r.ids.DeclarationID(decl)
}

// expressionID is the id of the element the expression expr is as its owner states it.
func (r *Renderer) expressionID(expr ast.Node) string {
	if r == nil || r.ids == nil || expr == nil {
		return ""
	}
	return r.ids.ExpressionID(expr)
}

// loopBodyID is the id of the action the body of the loop decl writes is.
func (r *Renderer) loopBodyID(loop ast.Node) string {
	if r == nil || r.ids == nil || loop == nil {
		return ""
	}
	return r.ids.LoopBodyID(loop)
}

// importID is the id the table holds for the import or expose decl declares in owner.
func (r *Renderer) importID(owner *symbols.Symbol, decl *ast.Import) string {
	if r == nil || r.ids == nil || owner == nil || decl == nil {
		return ""
	}
	return r.ids.ImportID(owner, decl)
}

// DrawsRelationship reports an edge kind that draws a relationship element of its own, whose id
// is read where the edge is drawn: its origin is the declaration stating it, another element.
func (kind EdgeKind) DrawsRelationship() bool {
	switch kind {
	case EdgeTyping, EdgeSpecialization, EdgeSubsetting, EdgeRedefinition, EdgeReferenceSubsetting, EdgeImport, EdgeExpose:
		return true
	}
	return false
}

// walkNodes visits every node once, roots, compartments and children included;
// shared node pointers make a plain recursion re-enter them exponentially.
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

// resolveElementIDs fills the nodes, ports and edges drawn with no element id of their own with
// the id of the declaration at their origin; a relationship's edge is filled where it is drawn.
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
		// A node its owner's body knows by a language name is that member, never the statement that draws it.
		if node.ElementID == "" && node.Member == "" {
			node.ElementID = id(node.Origin)
		}
		for i := range node.Ports {
			if node.Ports[i].ElementID == "" {
				node.Ports[i].ElementID = id(node.Ports[i].Origin)
			}
			if member := node.Ports[i].Membership; member != nil {
				member.Edge.ElementID = node.Ports[i].ElementID
			}
			for _, rel := range node.Ports[i].Relationships {
				if rel.Edge.ElementID == "" && !rel.Edge.Kind.DrawsRelationship() {
					rel.Edge.ElementID = id(rel.Edge.Origin)
				}
			}
		}
	})
	for i := range out.Edges {
		if edge := &out.Edges[i]; edge.ElementID == "" && !edge.Kind.DrawsRelationship() {
			edge.ElementID = id(edge.Origin)
		}
	}
}
