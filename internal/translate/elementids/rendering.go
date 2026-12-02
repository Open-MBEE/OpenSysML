package elementids

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// rendering hands a renderer the ids the book addresses the model's elements by.
type rendering struct {
	book *Book
	// left reports a document the model is read without, whose elements have no id.
	left func(doc string) bool
}

// Renderer is the book as a renderer reads it, nil when the element form refuses the model
// whole; left reports a document the model is read without. It takes the book's lock itself.
func (b *Book) Renderer(left func(doc string) bool) view.ElementIDs {
	if b == nil || b.ids == nil {
		return nil
	}
	return &rendering{book: b, left: left}
}

func (r *rendering) ElementID(sym *symbols.Symbol) string {
	return r.read(func() *symbols.Symbol { return sym })
}

func (r *rendering) RelationshipID(owner *symbols.Symbol, clause *ast.Relationship) string {
	return r.read(func() *symbols.Symbol { return r.book.ids.ClauseOf(owner, clause) })
}

func (r *rendering) TypingID(owner, target *symbols.Symbol) string {
	return r.read(func() *symbols.Symbol { return r.book.ids.TypingOf(owner, target) })
}

func (r *rendering) ImportID(owner *symbols.Symbol, decl *ast.Import) string {
	return r.read(func() *symbols.Symbol { return r.book.ids.ImportOf(owner, decl) })
}

func (r *rendering) DeclarationID(decl ast.Node) string {
	return r.read(func() *symbols.Symbol { return r.book.ids.Declared(decl) })
}

func (r *rendering) ExpressionID(expr ast.Node) string {
	return r.read(func() *symbols.Symbol { return r.book.ids.Expression(expr) })
}

func (r *rendering) LoopBodyID(loop ast.Node) string {
	return r.read(func() *symbols.Symbol { return r.book.ids.LoopBody(loop) })
}

// read is the address of the element find names, found and read under the book's lock; none for
// an element of a document the model is read without, which no lookup would read back.
func (r *rendering) read(find func() *symbols.Symbol) string {
	r.book.mu.Lock()
	defer r.book.mu.Unlock()
	sym := find()
	if sym == nil || !r.book.library(sym) && r.left != nil && r.left(sym.DocName) {
		return ""
	}
	return r.book.Address(sym, 0)
}
