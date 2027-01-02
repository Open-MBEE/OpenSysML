package program

import "github.com/Open-MBEE/OpenSysML/internal/syntax/source"

// Origin is where a lowered record came from, as plain data: what a message, a
// trace or a hover says about it once the syntax tree is gone.
type Origin struct {
	// Doc is the name of the document the declaration was written in, "" outside any.
	Doc string
	// Span is the declaration's extent in Doc.
	Span source.Span
	// Path is unique within the graph: the declaration's qualified name, else its
	// owner's and its position among the owner's unnamed members of its kind (`A#if[2]`).
	Path string
	// Element is the declaration's element id when one is known, else "".
	Element string
	// Kind is the word a message names the declaration by when it is unnamed: an
	// action node's NodeKind.Word (`if action`), a vertex's `state` or `pseudostate`.
	Kind string
	// Name is the declaration's name as messages use it, "" when it has none.
	Name string
	// Docs is the declaration's documentation prose; "" when it has none or the lowering read no source text.
	Docs string
}

// SameDeclaration reports whether o and other name one declaration: the same extent
// of the same document. The zero Origin names none.
func (o Origin) SameDeclaration(other Origin) bool {
	return o.Span.Len > 0 && o.Span == other.Span && o.Doc == other.Doc
}

// String names the record the way a message does: by name when it has one,
// else by kind; the zero Origin is "the node".
func (o Origin) String() string {
	if o.Name != "" {
		return "node " + o.Name
	}
	if o.Kind == "" {
		return "the node"
	}
	return "the " + o.Kind
}
