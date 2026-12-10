package semantics

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ConnectionContextFQN names the metadata by which a view opts into drawing
// what its exposed elements are connected to.
const ConnectionContextFQN = "OpenSysMLRenderings::ConnectionContext"

// ConnectionContext is one ConnectionContext annotation: the types it limits
// the followed connections and their other ends to, nil for no limit.
type ConnectionContext struct {
	Node           ast.Node
	Scope          *symbols.Scope
	ConnectionType *symbols.Symbol
	EndType        *symbols.Symbol
	// Problems are the limits that name no element.
	Problems []LayoutProblem
}

// StatedInBodyOf reports whether the annotation is stated in view's body,
// where alone it opts a view in.
func (c *ConnectionContext) StatedInBodyOf(view *symbols.Symbol) bool {
	if c == nil || view == nil {
		return false
	}
	enclosing := enclosingView(c.Scope)
	return enclosing != nil && sameElement(enclosing, view)
}

// ConnectionContextsOf are the ConnectionContext annotations of sym, in
// declaration order.
func (m *Model) ConnectionContextsOf(sym *symbols.Symbol) []*ConnectionContext {
	if m == nil || sym == nil {
		return nil
	}
	var out []*ConnectionContext
	for _, a := range m.annotationsOf(sym) {
		if a.typ == nil || a.node == nil || m.fqnOf(a.typ) != ConnectionContextFQN {
			continue
		}
		c := &ConnectionContext{Node: a.node, Scope: a.scope}
		c.ConnectionType = m.readTypeLimit(c, "connectionType")
		c.EndType = m.readTypeLimit(c, "endType")
		out = append(out, c)
	}
	return out
}

// ConnectionContextOf resolves the ConnectionContext of view: the first one
// stated in the view's body. A view with none draws only what it exposes.
func (m *Model) ConnectionContextOf(view *symbols.Symbol) (*ConnectionContext, bool) {
	for _, c := range m.ConnectionContextsOf(view) {
		if c.StatedInBodyOf(view) {
			return c, true
		}
	}
	return nil, false
}

// readTypeLimit reads the type a ConnectionContext body gives feature
// (`ref :>> endType : Battery;`), nil when it gives none.
func (m *Model) readTypeLimit(c *ConnectionContext, feature string) *symbols.Symbol {
	typeRef := metadataFeatureTyping(c.Node, feature)
	if typeRef == nil {
		return nil
	}
	if limit := m.resolveMetadataType(valueScope(c.Scope, c.Node), typeRef); limit != nil {
		return limit
	}
	c.Problems = append(c.Problems, LayoutProblem{Node: typeRef,
		Message: fmt.Sprintf("ConnectionContext names %s %s, which resolves to no element", feature, typeRef.Text())})
	return nil
}

// metadataFeatureTyping is the type name a metadata body's redefinition of
// feature states, nil when the body does not type that feature.
func metadataFeatureTyping(node ast.Node, feature string) *ast.QualifiedName {
	for _, member := range metadataBody(node) {
		usage := metadataBodyFeature(member)
		if usage == nil || redefinedFeatureName(usage) != feature {
			continue
		}
		if typeRef := typingTargetName(usage); typeRef != nil {
			return typeRef
		}
	}
	return nil
}
