// Package elementids addresses a model's elements by the ids its element form writes: one book
// per model, which a frontend's element lookups and its renderings both read, so an id a diagram
// reports is by construction the id a lookup reads back.
package elementids

import (
	"strconv"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/metamodel"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A path address steps from an addressed element: SegmentRelationship to its n-th owned
// relationship, SegmentElement to the k-th element a relationship owns.
const (
	SegmentRelationship = ".r"
	SegmentElement      = ".e"
	MaxPathDepth        = 64
)

// Book addresses the elements of one model. Its semantic model memoizes without locking, so
// every method but Renderer is called under the lock the book was made with.
type Book struct {
	mu              sync.Locker
	index           *symbols.Index
	semantics       *semantics.Model
	structure       *metamodel.SymbolStructure
	ids             *export.SymbolIDs
	librarySnapshot *export.Library
	// fallback names a model element the form holds no id for, "" when it has no name for it.
	fallback func(*symbols.Symbol) string
	// catalog fixes the ids of the bundled libraries' elements and memberships, built on first use.
	catalog   *identity.Catalog
	addresses map[*symbols.Symbol]string
	bySymbol  map[string]*symbols.Symbol
	// anonymous keeps what AnonymousMember derived, a refusal included.
	anonymous map[*symbols.Symbol]anonymousLookup
}

type anonymousLookup struct {
	member identity.AnonymousMember
	ok     bool
}

// New is the book of the model index holds, read through structure and sem. ids spells its
// elements as the element form writes them, nil when the form refuses the model whole; mu guards
// every read of sem.
func New(mu sync.Locker, index *symbols.Index, sem *semantics.Model, structure *metamodel.SymbolStructure, ids *export.SymbolIDs, fallback func(*symbols.Symbol) string) *Book {
	return &Book{
		mu:        mu,
		index:     index,
		semantics: sem,
		structure: structure,
		ids:       ids,
		fallback:  fallback,
		addresses: map[*symbols.Symbol]string{},
		bySymbol:  map[string]*symbols.Symbol{},
	}
}

// Addressed is the symbol an address the book handed out or recorded names.
func (b *Book) Addressed(id string) (*symbols.Symbol, bool) {
	sym, ok := b.bySymbol[id]
	return sym, ok
}

// Record keeps id as the address of sym.
func (b *Book) Record(sym *symbols.Symbol, id string) {
	b.addresses[sym] = id
	b.bySymbol[id] = sym
}

// Address is the id a client reads sym back by: the id the element form writes, a library
// element's id, else a path from the nearest addressed owner ("" when none reaches one).
func (b *Book) Address(sym *symbols.Symbol, depth int) string {
	if sym == nil {
		return ""
	}
	if id, ok := b.addresses[sym]; ok {
		return id
	}
	id := ""
	if b.library(sym) {
		// The id the library document's own form reads the element back by.
		id = b.libraryAddress(sym)
	} else if id, _ = b.ids.Of(sym); id == "" && b.fallback != nil {
		id = b.fallback(sym)
	}
	if id == "" && depth <= MaxPathDepth {
		id = b.pathAddress(sym, depth)
	}
	b.addresses[sym] = id
	if id != "" {
		b.bySymbol[id] = sym
	}
	return id
}

// library reports a symbol a bundled library document declares. The index tiers only the named
// symbols a library name reaches, so one inside an annotation's body is told by its document.
func (b *Book) library(sym *symbols.Symbol) bool {
	return b.index.Library(sym) || b.index.IsLibraryDocument(sym.DocName)
}

func (b *Book) pathAddress(sym *symbols.Symbol, depth int) string {
	element := b.structure.ElementFor(sym)
	class, _ := b.structure.Metaclass(element)
	if b.structure.Specializes(class, "Relationship") {
		owner, present, _ := b.structure.OwningRelatedElement(element)
		if !present {
			return ""
		}
		siblings, _ := b.structure.OwnedRelationships(owner)
		return b.stepAddress(owner, siblings, element, SegmentRelationship, depth)
	}
	owning, present, _ := b.structure.OwningRelationship(element)
	if !present {
		return ""
	}
	siblings, _ := b.structure.OwnedRelatedElements(owning)
	return b.stepAddress(owning, siblings, element, SegmentElement, depth)
}

func (b *Book) stepAddress(from metamodel.Element, siblings []metamodel.Element, element metamodel.Element, step string, depth int) string {
	fromSym, ok := b.structure.SymbolOf(from)
	if !ok {
		return ""
	}
	base := b.Address(fromSym, depth+1)
	if base == "" {
		return ""
	}
	for i, sibling := range siblings {
		if sibling.Key() == element.Key() {
			return base + step + strconv.Itoa(i)
		}
	}
	return ""
}

// libraryAddress is the id the library document's own form reads sym back by.
func (b *Book) libraryAddress(sym *symbols.Symbol) string {
	if id := b.libraryDeclarationID(sym); id != "" {
		return id
	}
	if id, _ := b.structure.ElementIdentity(b.structure.ElementFor(sym)); id != "" {
		return id
	}
	if id := b.libraryRelationshipID(sym); id != "" {
		return id
	}
	return b.libraryElementID(sym)
}

// libraryDeclarationID is the id the library document's form mints for the element sym's
// notation declares where no name of the library reaches it: an alias's membership, the subject
// a `by` clause declares, a feature an annotation's body binds. None for any other symbol, and
// none in a binary whose library the generated index does not cover.
func (b *Book) libraryDeclarationID(sym *symbols.Symbol) string {
	if sym.Decl == nil || sym.Implicit != nil || sym.Expr != nil {
		return ""
	}
	id, _ := b.librarySnapshot.DeclarationID(sym.DocName, sym.Decl.Span())
	return id
}

// libraryRelationshipID is the id the library document's form writes for the relationship sym
// reflects, one its owner's declaration states; none for any other symbol, and none in a
// binary whose library the generated index does not cover.
func (b *Book) libraryRelationshipID(sym *symbols.Symbol) string {
	if sym.Implicit == nil {
		return ""
	}
	switch {
	case sym.Implicit.Form == symbols.ImplicitWritten && sym.Implicit.Node != nil:
		id, _ := b.librarySnapshot.RelationshipID(sym.DocName, export.ClauseSpan(sym.Implicit.Node))
		return id
	case sym.Implicit.Form == symbols.ImplicitImport && sym.Implicit.Decl != nil:
		// An import is the element its declaration writes.
		id, _ := b.librarySnapshot.DeclarationID(sym.DocName, sym.Implicit.Decl.Span())
		return id
	}
	return ""
}

// libraryElementID is the id the library document's form writes for sym when no identity names
// it: minted under its catalogued owner for an unnamed member, else its qualified name.
func (b *Book) libraryElementID(sym *symbols.Symbol) string {
	if sym.Name == "" {
		// Named only by redefinition (BooleanEvaluation's `return : Boolean;`):
		// the catalog keys it by its effective name.
		if element, ok := b.LibraryCatalog().ElementForSymbol(sym); ok && element != nil && element.ID != "" {
			return element.ID
		}
		if member, ok := b.AnonymousMember(sym); ok {
			return member.ID
		}
		return b.semantics.QualifiedNameOf(sym)
	}
	return b.index.GetFQN(sym)
}

// AnonymousMember is identity.AnonymousMemberOf, derived once per symbol: placing a member walks
// its owner's members, and every reference to an unnamed library member asks again.
func (b *Book) AnonymousMember(sym *symbols.Symbol) (identity.AnonymousMember, bool) {
	if found, ok := b.anonymous[sym]; ok {
		return found.member, found.ok
	}
	member, ok := identity.AnonymousMemberOf(b.semantics, b.LibraryCatalog(), sym)
	if b.anonymous == nil {
		b.anonymous = map[*symbols.Symbol]anonymousLookup{}
	}
	b.anonymous[sym] = anonymousLookup{member: member, ok: ok}
	return member, ok
}

// LibraryCatalog is the catalog of the bundled libraries' elements, built on first use.
func (b *Book) LibraryCatalog() *identity.Catalog {
	if b.catalog == nil {
		b.catalog = identity.LibraryCatalogWithOpenSysML(b.index)
	}
	return b.catalog
}
