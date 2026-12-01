package symbols

import (
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ElementKey identifies the declaration a symbol was built from, since a document
// and the global index build their own symbol for one declaration. A symbol with no
// declaring document — restored from cache — is identified by pointer instead.
type ElementKey struct {
	doc     string
	span    source.Span
	sym     *Symbol
	ordinal int    // which relationship of the owner, 0 for the element itself
	form    int    // the ImplicitForm of that relationship
	chain   bool   // the feature that relationship's chain target denotes
	implied int    // the ImpliedForm of an implied element plus one, 0 for a written one
	part    string // the expression part of its owner, by role, position and slot; "" for a declaration
}

// KeyOf is the identity of the element sym declares. A relationship written
// as notation is identified by its owner and its position among the owner's
// relationships, so two relationships of one owner stay distinct across Models.
func KeyOf(sym *Symbol) ElementKey {
	switch {
	case sym == nil:
		return ElementKey{}
	case sym.Implicit != nil:
		key := KeyOf(sym.Implicit.Owner).nested()
		key.ordinal = sym.Implicit.Ordinal + 1
		key.form = int(sym.Implicit.Form)
		if sym.Implicit.Implied {
			// Implied relationships are numbered per kind, apart from the written ones.
			key.part = fmt.Sprintf("%s/implied:%d", key.part, sym.Implicit.Kind)
		}
		return key
	case sym.Inclusion != nil:
		// A held element shares its owner's span, so its role and position tell it from its siblings.
		key := KeyOf(sym.Inclusion.Owner).nested()
		key.part = fmt.Sprintf("%s/held:%d:%d", key.part, sym.Inclusion.Role, sym.Inclusion.Index)
		return key
	case sym.Chain != nil && sym.Chain.Flow != nil:
		key := KeyOf(sym.Chain.Flow).nested()
		key.part = fmt.Sprintf("%s/flowEnd:%d", key.part, sym.Chain.End)
		key.chain = true
		return key
	case sym.Chain != nil && sym.Chain.Connector != nil:
		key := KeyOf(sym.Chain.Connector)
		key.part = fmt.Sprintf("%s/relatedEnd:%d", key.part, sym.Chain.End)
		key.chain = true
		return key
	case sym.Chain != nil:
		key := KeyOf(sym.Chain.Relationship)
		key.chain = true
		return key
	case sym.Expr != nil && sym.Expr.Owner != nil:
		// An expression part shares its owner's span (a `by` value, a result), so its part tells them apart.
		key := KeyOf(sym.Expr.Owner).nested()
		key.part = fmt.Sprintf("%s/%d:%d:%s", key.part, sym.Expr.Role, sym.Expr.Index, sym.Expr.Slot)
		return key
	case sym.DocName == "":
		return ElementKey{sym: sym}
	case sym.Kind == SymbolNamespace && sym.OwnerScope == nil:
		// A document's root Namespace spans what its only member spans, so its part tells the two apart.
		return ElementKey{doc: sym.DocName, span: sym.DeclSpan, part: "/root"}
	}
	// An implied element shares the span of the declaration it is implied
	// for (parsed or recorded), so its form tells the two apart.
	key := ElementKey{doc: sym.DocName, span: sym.DeclSpan, implied: impliedFormKey(sym)}
	if decl, ok := ImpliedDeclOf(sym); ok {
		// An element implied for an implied one (the multiplicity of a flow's or succession's end)
		// shares its span and form with its sibling's, so the forms it is implied through tell them apart.
		for of, nested := decl.Of.(*ImpliedDecl); nested; of, nested = of.Of.(*ImpliedDecl) {
			key.part = fmt.Sprintf("%s/of:%d", key.part, of.Form)
		}
	} else if _, branch := sym.Decl.(*ast.IfBranchNode); branch {
		// A branch written as an action (`if c action t { }`) spans what that action spans.
		key.part = "/branch"
	}
	return key
}

func impliedFormKey(sym *Symbol) int {
	if decl, ok := ImpliedDeclOf(sym); ok {
		return int(decl.Form) + 1
	}
	if sym.Recorded() && sym.Facts.Node == NodeConjugatedPortDef {
		return int(ImpliedConjugatedPortDefinition) + 1
	}
	return 0
}

// String spells the key, distinct for distinct elements, for use in a name.
func (k ElementKey) String() string {
	var base string
	if k.doc == "" {
		base = fmt.Sprintf("%p", k.sym)
	} else {
		base = fmt.Sprintf("%s\x00%d\x00%d", k.doc, k.span.Offset, k.span.Len)
	}
	if k.ordinal != 0 {
		base = fmt.Sprintf("%s\x00%d", base, k.ordinal)
		if k.form != 0 {
			base = fmt.Sprintf("%s\x00f%d", base, k.form)
		}
	}
	if k.implied != 0 {
		base = fmt.Sprintf("%s\x00i%d", base, k.implied)
	}
	if k.chain {
		base += "\x00chain"
	}
	if k.part != "" {
		base += "\x00p" + k.part
	}
	return base
}

// SameElement reports whether a and b denote one element, whichever scope tree
// each was reached through. A nil symbol denotes no element, itself included.
func SameElement(a, b *Symbol) bool {
	if a == nil || b == nil {
		return false
	}
	return KeyOf(a) == KeyOf(b)
}

// nested is k for an element identified under k's: the relationship or chain k names moves into
// the part, so an element under a relationship never takes the key of one under that relationship's owner.
func (k ElementKey) nested() ElementKey {
	if k.ordinal == 0 && !k.chain {
		return k
	}
	k.part = fmt.Sprintf("%s/rel:%d:%d", k.part, k.form, k.ordinal)
	if k.chain {
		k.part += "/chain"
	}
	k.ordinal, k.form, k.chain = 0, 0, false
	return k
}
