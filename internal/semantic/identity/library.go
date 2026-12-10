package identity

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"sync"
)

// LibraryLanguage is the library a bundled tier's ids are fixed under: Kernel
// is KerML, Systems and Domain are SysML, this implementation's extensions are
// OpenSysML; an unplaced library tier and the workspace are none.
func LibraryLanguage(tier symbols.LibraryTier) (Language, bool) {
	switch tier {
	case symbols.TierKernelSemantic, symbols.TierKernelDataType, symbols.TierKernelFunction:
		return KerML, true
	case symbols.TierSystems, symbols.TierDomain:
		return SysML, true
	case symbols.TierOpenSysML:
		return OpenSysML, true
	}
	return 0, false
}

// qualifier decides which library symbols their library gives a qualified name, and so an id.
type qualifier struct {
	idx   libraryView
	model *semantics.Model
	memo  map[*symbols.Symbol]bool
}

func newQualifier(idx libraryView, model *semantics.Model) *qualifier {
	return &qualifier{idx: idx, model: model, memo: make(map[*symbols.Symbol]bool)}
}

// modelOf is a semantic model over the index a library view reads, for the
// names its unnamed parameters take from the ones their positions redefine.
func modelOf(idx libraryView) *semantics.Model {
	switch v := idx.(type) {
	case *symbols.Index:
		return semantics.NewModel(resolve.New(v))
	case apartFrom:
		return semantics.NewModel(resolve.New(v.idx))
	}
	return nil
}

// language is the library whose scheme fixes sym's id, if any.
func (q *qualifier) language(sym *symbols.Symbol) (Language, bool) {
	lang, ok := LibraryLanguage(q.idx.LibraryTier(sym))
	if !ok || !q.qualified(sym) {
		return 0, false
	}
	return lang, true
}

// qualified reports whether sym and every owner is named and first so named in
// its namespace; an unnamed or shadowed element, and anything below one, has no id.
// A parameter named by the one its position redefines is named (KerML 8.2.4).
func (q *qualifier) qualified(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if known, seen := q.memo[sym]; seen {
		return known
	}
	q.memo[sym] = false // an owner chain that comes back to sym, a cycle, has no id
	ok := sym.Kind != symbols.SymbolAlias && (sym.Named() && firstSoNamed(sym) || q.model.PositionallyNamed(sym))
	if ok && sym.OwnerScope != nil {
		if owner := sym.OwnerScope.Owner(); owner != nil {
			ok = q.qualified(owner)
		}
	}
	q.memo[sym] = ok
	return ok
}

// qualifiedName is the qualified name of a symbol qualified reports: the index's,
// or the one a parameter takes from the parameter its position redefines.
func (q *qualifier) qualifiedName(sym *symbols.Symbol) string {
	if !sym.Named() && q.model != nil {
		return q.model.QualifiedNameOf(sym)
	}
	return q.idx.GetFQN(sym)
}

// firstSoNamed reports whether sym is the first owned (non-alias) member of its
// namespace to carry its name, which is the one the name qualifies.
func firstSoNamed(sym *symbols.Symbol) bool {
	if sym.OwnerScope == nil {
		return true
	}
	for _, member := range sym.OwnerScope.LookupLocalAll(sym.Name) {
		if member.Kind != symbols.SymbolAlias {
			return member == sym
		}
	}
	return false
}

// LibraryElement is one named element of a bundled library and the ids fixed
// for it and for the membership that owns it: the norm's for the standard
// library, this implementation's for its extension libraries.
type LibraryElement struct {
	Symbol             *symbols.Symbol
	FQN                string
	Language           Language
	ID                 string
	OwningMembershipID string
}

// Catalog indexes the normative ids of the bundled library by id: a version-5
// UUID cannot be reversed, only looked up. Elements are indexed by name too;
// roots holds every library document's top-level packages, id or none, and
// kinds each document's language.
type Catalog struct {
	elements    map[string]*LibraryElement
	memberships map[string]*LibraryElement
	symbols     map[*symbols.Symbol]*LibraryElement
	names       map[string]*LibraryElement
	roots       map[string]*LibraryElement
	kinds       map[string]source.Kind
	order       []*LibraryElement
}

// Element is the library element whose normative id is id.
func (c *Catalog) Element(id string) (*LibraryElement, bool) {
	el, ok := c.elements[id]
	return el, ok
}

// ElementNamed is the library element whose qualified name is fqn.
func (c *Catalog) ElementNamed(fqn string) (*LibraryElement, bool) {
	el, ok := c.names[fqn]
	return el, ok
}

// ElementForSymbol is the catalogued library element declared by sym.
func (c *Catalog) ElementForSymbol(sym *symbols.Symbol) (*LibraryElement, bool) {
	el, ok := c.symbols[sym]
	return el, ok
}

// RootNamed is the top-level package of a library document named fqn; its ID is
// "" when the document's tier has no normative language. A name more than one
// library document declares at its top names no single document, so it is not found.
func (c *Catalog) RootNamed(fqn string) (*LibraryElement, bool) {
	el, ok := c.roots[fqn]
	return el, ok && el != nil
}

// DocumentKind is the language the named library document is written in.
func (c *Catalog) DocumentKind(doc string) source.Kind { return c.kinds[doc] }

// OwningMembership is the library element whose owning membership has normative id id.
func (c *Catalog) OwningMembership(id string) (*LibraryElement, bool) {
	el, ok := c.memberships[id]
	return el, ok
}

// Elements lists the catalogued elements in library walk order.
func (c *Catalog) Elements() []*LibraryElement { return c.order }

// The catalogs of a frozen library index are memoized on the index itself
// (symbols.Index.Derived), so they are released with it.
type (
	catalogKey          struct{}
	openSysMLCatalogKey struct{}
	combinedCatalogKey  struct{}
)

// LibraryCatalog is the catalog of the library idx holds, shared by every
// overlay that shows its base's library documents as the base does.
func LibraryCatalog(idx *symbols.Index) *Catalog {
	if idx == nil {
		return newCatalog()
	}
	key := libraryCatalogIndex(idx)
	return key.Derived(catalogKey{}, func() any { return buildCatalog(key) }).(*Catalog)
}

// OpenSysMLLibraryCatalog catalogs the bundled OpenSysML extension elements
// separately from elements whose IDs are verified by the normative library XMI.
func OpenSysMLLibraryCatalog(idx *symbols.Index) *Catalog {
	if idx == nil {
		return newCatalog()
	}
	key := libraryCatalogIndex(idx)
	return key.Derived(openSysMLCatalogKey{}, func() any { return buildOpenSysMLCatalog(key) }).(*Catalog)
}

// LibraryCatalogWithOpenSysML combines normative and OpenSysML extension IDs
// for graph and API-JSON serialization without changing the normative catalog.
func LibraryCatalogWithOpenSysML(idx *symbols.Index) *Catalog {
	if idx == nil {
		return newCatalog()
	}
	key := libraryCatalogIndex(idx)
	return key.Derived(combinedCatalogKey{}, func() any {
		return mergeCatalogs(LibraryCatalog(key), OpenSysMLLibraryCatalog(key))
	}).(*Catalog)
}

// SharedLibraryCatalog is LibraryCatalogWithOpenSysML of idx, derived on first need and once
// for everything read from one analysis of idx, which leaves the index as it is.
func SharedLibraryCatalog(idx *symbols.Index) func() *Catalog {
	return sync.OnceValue(func() *Catalog { return LibraryCatalogWithOpenSysML(idx) })
}

func libraryCatalogIndex(idx *symbols.Index) *symbols.Index {
	if base := idx.Base(); base != nil && showsLibraryOf(idx, base, "") {
		return base
	}
	return idx
}

// mergeCatalogs answers an id from any catalog, and a symbol or name by the
// first catalog that fixes it: the extension scheme over the pilot's for OpenSysML's own.
func mergeCatalogs(catalogs ...*Catalog) *Catalog {
	merged := newCatalog()
	for _, catalog := range catalogs {
		for _, element := range catalog.order {
			merged.elements[element.ID] = element
			merged.memberships[element.OwningMembershipID] = element
			if _, fixed := merged.symbols[element.Symbol]; !fixed {
				merged.symbols[element.Symbol] = element
			}
			if _, fixed := merged.names[element.FQN]; !fixed {
				merged.names[element.FQN] = element
			}
			merged.order = append(merged.order, element)
		}
		for name, root := range catalog.roots {
			if previous, ok := merged.roots[name]; ok {
				if previous != root {
					merged.roots[name] = nil
				}
			} else {
				merged.roots[name] = root
			}
		}
		for name, kind := range catalog.kinds {
			merged.kinds[name] = kind
		}
	}
	return merged
}

// libraryApart is the catalog of the library idx holds apart from the named
// document: over a base, the base's file of that name, if any, stands in its place.
func libraryApart(idx *symbols.Index, name string) *Catalog {
	base := idx.Base()
	if base == nil {
		return LibraryCatalog(idx)
	}
	if showsLibraryOf(idx, base, name) {
		return LibraryCatalog(base)
	}
	return buildCatalog(apartFrom{idx: idx, base: base, name: name})
}

// showsLibraryOf reports whether idx holds exactly base's library documents other
// than apart, each as base does: an overlay may shadow one, remove it, or add its own.
func showsLibraryOf(idx, base *symbols.Index, apart string) bool {
	held := 0
	for _, name := range idx.Documents() {
		if name == apart || !idx.IsLibraryDocument(name) {
			continue
		}
		if !base.IsLibraryDocument(name) || idx.DocumentRoot(name) != base.DocumentRoot(name) ||
			idx.LibraryDocumentOf(name) != base.LibraryDocumentOf(name) ||
			idx.DocumentKind(name) != base.DocumentKind(name) {
			return false
		}
		held++
	}
	for _, name := range base.Documents() {
		if name != apart && base.IsLibraryDocument(name) {
			held--
		}
	}
	return held == 0
}

// libraryView is what a catalog is built from: the documents an index holds and
// how it reads their symbols.
type libraryView interface {
	Documents() []string
	IsLibraryDocument(name string) bool
	DocumentRoot(name string) *symbols.Scope
	DocumentKind(name string) source.Kind
	GetFQN(sym *symbols.Symbol) string
	LibraryTier(sym *symbols.Symbol) symbols.LibraryTier
}

// apartFrom reads idx with the named document as its base holds it, so a copy
// standing under a library file's name is judged against that file.
type apartFrom struct {
	idx, base *symbols.Index
	name      string
}

func (v apartFrom) Documents() []string {
	docs := v.idx.Documents()
	if v.base.DocumentRoot(v.name) == nil {
		return docs
	}
	for _, name := range docs {
		if name == v.name {
			return docs
		}
	}
	return append(docs, v.name)
}

func (v apartFrom) of(name string) *symbols.Index {
	if name == v.name {
		return v.base
	}
	return v.idx
}

func (v apartFrom) IsLibraryDocument(name string) bool { return v.of(name).IsLibraryDocument(name) }
func (v apartFrom) DocumentRoot(name string) *symbols.Scope {
	return v.of(name).DocumentRoot(name)
}
func (v apartFrom) DocumentKind(name string) source.Kind { return v.of(name).DocumentKind(name) }
func (v apartFrom) GetFQN(sym *symbols.Symbol) string    { return v.of(sym.DocName).GetFQN(sym) }
func (v apartFrom) LibraryTier(sym *symbols.Symbol) symbols.LibraryTier {
	return v.of(sym.DocName).LibraryTier(sym)
}

func newCatalog() *Catalog {
	return &Catalog{
		elements:    map[string]*LibraryElement{},
		memberships: map[string]*LibraryElement{},
		symbols:     map[*symbols.Symbol]*LibraryElement{},
		names:       map[string]*LibraryElement{},
		roots:       map[string]*LibraryElement{},
		kinds:       map[string]source.Kind{},
	}
}

// buildCatalog fixes the id of every named element of idx's library documents.
func buildCatalog(idx libraryView) *Catalog {
	q := newQualifier(idx, modelOf(idx))
	return buildCatalogWithLanguage(idx, q, q.language)
}

func buildOpenSysMLCatalog(idx libraryView) *Catalog {
	q := newQualifier(idx, modelOf(idx))
	return buildCatalogWithLanguage(idx, q, func(sym *symbols.Symbol) (Language, bool) {
		if idx.LibraryTier(sym) != symbols.TierOpenSysML || !q.qualified(sym) {
			return 0, false
		}
		switch idx.DocumentKind(sym.DocName) {
		case source.KindKerML:
			return KerML, true
		case source.KindSysML:
			return SysML, true
		default:
			return 0, false
		}
	})
}

func buildCatalogWithLanguage(
	idx libraryView,
	q *qualifier,
	language func(*symbols.Symbol) (Language, bool),
) *Catalog {
	c := newCatalog()
	var roots []*symbols.Scope
	for _, name := range idx.Documents() {
		if !idx.IsLibraryDocument(name) {
			continue
		}
		if root := idx.DocumentRoot(name); root != nil {
			roots = append(roots, root)
			c.kinds[name] = idx.DocumentKind(name)
		}
	}
	for _, sym := range symbols.CollectSymbols(roots...) {
		lang, ok := language(sym)
		if !ok {
			continue
		}
		fqn := q.qualifiedName(sym)
		if fqn == "" {
			continue
		}
		el := &LibraryElement{
			Symbol:             sym,
			FQN:                fqn,
			Language:           lang,
			ID:                 ElementID(lang, fqn),
			OwningMembershipID: OwningMembershipID(lang, fqn),
		}
		c.elements[el.ID] = el
		c.memberships[el.OwningMembershipID] = el
		c.symbols[sym] = el
		c.names[el.FQN] = el
		c.order = append(c.order, el)
	}
	for fqn, sym := range rootPackages(idx, roots) {
		if sym == nil {
			c.roots[fqn] = nil // declared at the top of two documents: neither's
		} else if el, ok := c.names[fqn]; ok && el.Symbol == sym {
			c.roots[fqn] = el
		} else {
			c.roots[fqn] = &LibraryElement{Symbol: sym, FQN: fqn}
		}
	}
	return c
}

// rootPackages are the top-level packages of the library documents rooted at roots by
// qualified name, nil for a name more than one of them declares.
func rootPackages(idx libraryView, roots []*symbols.Scope) map[string]*symbols.Symbol {
	named := map[string]*symbols.Symbol{}
	for _, root := range roots {
		for _, sym := range root.Members() {
			if sym.Kind != symbols.SymbolPackage || !firstSoNamed(sym) {
				continue
			}
			fqn := idx.GetFQN(sym)
			if fqn == "" {
				continue
			}
			if _, seen := named[fqn]; seen {
				named[fqn] = nil
			} else {
				named[fqn] = sym
			}
		}
	}
	return named
}

// libraryRoots are the root scopes of idx's library documents, in document order.
func libraryRoots(idx libraryView) []*symbols.Scope {
	var roots []*symbols.Scope
	for _, name := range idx.Documents() {
		if !idx.IsLibraryDocument(name) {
			continue
		}
		if root := idx.DocumentRoot(name); root != nil {
			roots = append(roots, root)
		}
	}
	return roots
}

type rootPackagesKey struct{}

// LibraryNamesEveryRoot is LibraryCatalog(idx).NamesEveryRoot(root) read from the library's
// top-level packages alone, so a document that is no library's has no catalog built for it.
func LibraryNamesEveryRoot(idx *symbols.Index, root *ast.RootNamespace) bool {
	names, ok := RootPackageNames(root)
	if !ok || idx == nil {
		return false
	}
	key := libraryCatalogIndex(idx)
	packages := key.Derived(rootPackagesKey{}, func() any {
		return rootPackages(key, libraryRoots(key))
	}).(map[string]*symbols.Symbol)
	for _, name := range names {
		if packages[name] == nil {
			return false
		}
	}
	return true
}
