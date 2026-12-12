package lsp

import (
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// RenderOrigin is where an element was declared: Range is the whole declaration, SelectionRange the identifier a
// client goes to, and Digest fingerprints their text so an operation on text since changed is refused, not misread.
type RenderOrigin struct {
	URI            uri.URI         `json:"uri"`
	Range          protocol.Range  `json:"range"`
	SelectionRange *protocol.Range `json:"selectionRange,omitempty"`
	Digest         string          `json:"digest"`
}

// declaring is the document an origin names, a bundled library document included.
func (s *Server) declaring(snapshot *model.Snapshot, o view.Origin) *model.Document {
	if !o.Located() {
		return nil
	}
	if doc := snapshot.Document(o.Doc); doc != nil {
		return doc
	}
	return s.ws.LibraryDocument(o.Doc)
}

// originIn is a core origin as a client navigates to it, placed in the text of
// the document declaring it as the rendering read it.
func (s *Server) originIn(snapshot *model.Snapshot, o view.Origin) *RenderOrigin {
	return s.originOf(s.declaring(snapshot, o), o)
}

// originOf places o in doc, the document declaring it; a standard library
// declaration is located in its sysml-stdlib document. Nil for no document.
func (s *Server) originOf(doc *model.Document, o view.Origin) *RenderOrigin {
	if doc == nil {
		return nil
	}
	pos := positionsOf(doc)
	out := &RenderOrigin{URI: s.documentURI(o.Doc), Range: pos.rangeOf(o.Span), Digest: doc.Digest()}
	if o.Name.Len > 0 {
		name := pos.rangeOf(o.Name)
		out.SelectionRange = &name
	}
	return out
}

// RenderOwner is one namespace declaring an element, as an edit names it.
// Visibility is as RenderNode's: a path may not chain into a hidden owner.
type RenderOwner struct {
	FQN        string `json:"fqn"`
	Feature    bool   `json:"feature"`
	Visibility string `json:"visibility,omitempty"`
}

// renderVisibility names a declared visibility that hides a member from other
// namespaces (`private`, `protected`); empty for a public one, stated or not.
func renderVisibility(v ast.Visibility) string {
	switch v {
	case ast.VisibilityPrivate:
		return "private"
	case ast.VisibilityProtected:
		return "protected"
	default:
		return ""
	}
}
