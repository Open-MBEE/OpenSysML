package symbolfacts

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// PositionalDocument pairs a document's source and tree with its root scope,
// for the positional identities of its unnamed declarations.
type PositionalDocument struct {
	File  *source.SourceFile
	Root  *ast.RootNamespace
	Scope *symbols.Scope
}

// Positional lazily derives the positional identities (`Owner::@N`) of the
// declarations no qualified identity names, the way the export names them.
type Positional struct {
	shared  *Positional
	mu      sync.Mutex
	derived bool
	index   *symbols.Index
	docs    func() []PositionalDocument
	read    func(name string) ([]byte, error)
	library map[string]bool
	// libraryResolver and libraryModel resolve the library documents deriveLibrary names.
	libraryResolver *resolve.Resolver
	libraryModel    *semantics.Model
	// recorded is the library index's recorded names by document, and shadows whether they are set aside.
	recorded map[string]map[*symbols.Symbol]string
	shadows  *bool
	bySym    map[*symbols.Symbol]string
	byName   map[string]*symbols.Symbol
}

// NewPositional prepares the positional identities of the documents docs
// lists; nothing is derived until an identity is asked for.
func NewPositional(idx *symbols.Index, docs func() []PositionalDocument) *Positional {
	return &Positional{index: idx, docs: docs}
}

// WithShared resolves unnamed declarations in the immutable user documents
// through their common naming table. Project declarations take precedence.
func (p *Positional) WithShared(shared *Positional) *Positional {
	p.shared = shared
	return p
}

// WithLibrary also names the unnamed declarations of the index's library
// documents, each document derived when first asked about, its text from read.
func (p *Positional) WithLibrary(read func(name string) ([]byte, error)) *Positional {
	p.read = read
	return p
}

// derive names the model's documents. Caller holds the lock.
func (p *Positional) derive() {
	if p.derived {
		return
	}
	p.derived = true
	p.bySym, p.byName = map[*symbols.Symbol]string{}, map[string]*symbols.Symbol{}
	if p.index == nil || p.docs == nil {
		return
	}
	docs := p.docs()
	out := make([]naming.Document, 0, len(docs))
	for _, doc := range docs {
		out = append(out, naming.Document{File: doc.File, Root: doc.Root, Scope: doc.Scope})
	}
	p.name(out)
}

func (p *Positional) name(docs []naming.Document) {
	p.keep(naming.PositionalIdentities(p.index, docs, p.identifies))
}

func (p *Positional) identifies(sym *symbols.Symbol) bool {
	return p.index.QualifiedIdentity(sym) != ""
}

func (p *Positional) keep(bySym map[*symbols.Symbol]string, _ map[string]*symbols.Symbol) {
	for sym, name := range bySym {
		// A name the model's own documents already gave stays theirs.
		if _, taken := p.byName[name]; taken {
			continue
		}
		p.bySym[sym] = name
		p.byName[name] = sym
	}
}

// deriveLibrary names the library document doc, once. Caller holds the lock.
func (p *Positional) deriveLibrary(doc string) {
	if p.read == nil || p.index == nil || p.library[doc] || !p.index.IsLibraryDocument(doc) {
		return
	}
	if p.library == nil {
		p.library = map[string]bool{}
	}
	p.library[doc] = true
	if p.keepRecorded(doc) {
		return
	}
	named, ok, err := naming.LibraryDocument(p.index, doc, p.read)
	if err != nil || !ok {
		return
	}
	// The library documents are named over one resolution, which every one of them reads the
	// same, rather than each resolving what it refers to in the others again.
	if p.libraryModel == nil {
		p.libraryResolver = resolve.New(p.index)
		p.libraryResolver.Unhinted = true
		p.libraryModel = semantics.NewModel(p.libraryResolver)
		p.libraryResolver.SetModel(p.libraryModel)
	}
	p.libraryResolver.ResolveDocument(doc, named.Root)
	p.keep(naming.PositionalIdentitiesResolved(p.index, []naming.Document{named}, p.libraryResolver, p.libraryModel, p.identifies))
}

// keepRecorded takes the names the library's index recorded for its document doc, which are the ones
// deriveLibrary gives while no document of the model declares a name at a library package's.
func (p *Positional) keepRecorded(doc string) bool {
	recorded, ok := p.index.RecordedPositional()
	if !ok {
		return false
	}
	if p.shadows == nil {
		shadows := p.shadowsLibrary()
		p.shadows = &shadows
	}
	if *p.shadows {
		return false
	}
	if p.recorded == nil {
		p.recorded = make(map[string]map[*symbols.Symbol]string)
		for sym, name := range recorded {
			if p.recorded[sym.DocName] == nil {
				p.recorded[sym.DocName] = make(map[*symbols.Symbol]string)
			}
			p.recorded[sym.DocName][sym] = name
		}
	}
	p.keep(p.recorded[doc], nil)
	return true
}

// shadowsLibrary reports a top-level name of the model's documents that the library declares too,
// under which a library document may resolve, and so be named, differently.
func (p *Positional) shadowsLibrary() bool {
	library := p.index.Base()
	if library == nil {
		return false
	}
	for _, doc := range p.index.WorkspaceDocuments() {
		root := p.index.DocumentRoot(doc)
		if root == nil {
			continue
		}
		for _, sym := range root.AllMembers() {
			if sym.Name != "" && len(library.LookupQualified(sym.Name)) != 0 ||
				sym.ShortName != "" && len(library.LookupQualified(sym.ShortName)) != 0 {
				return true
			}
		}
	}
	return false
}

// Of is the positional identity of sym, empty when it has none.
func (p *Positional) Of(sym *symbols.Symbol) string {
	if p == nil || sym == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.derive()
	if id, ok := p.bySym[sym]; ok {
		return id
	}
	if p.shared != nil && !p.index.IsLibraryDocument(sym.DocName) {
		return p.shared.Of(sym)
	}
	p.deriveLibrary(sym.DocName)
	return p.bySym[sym]
}

// Symbol is the symbol a positional identity names, nil when none does.
func (p *Positional) Symbol(id string) *symbols.Symbol {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.derive()
	if sym := p.byName[id]; sym != nil {
		return sym
	}
	if p.shared != nil {
		if sym := p.shared.Symbol(id); sym != nil {
			return sym
		}
	}
	if !naming.IsPositionalIdentity(id) {
		return nil
	}
	// The identities are recorded under their owners' names unquoted.
	id = naming.RecordedPositional(id)
	if sym := p.byName[id]; sym != nil || p.read == nil {
		return sym
	}
	// The named prefix of the id says which library document declares it.
	segments := naming.Segments(id)
	for n := len(segments) - 1; n > 0; n-- {
		owners := p.index.LookupQualified(strings.Join(segments[:n], "::"))
		if len(owners) == 0 {
			continue
		}
		for _, owner := range owners {
			p.deriveLibrary(owner.DocName)
		}
		break
	}
	return p.byName[id]
}

// Identity is the id SymbolInfo carries for sym: its own identity, or the element form's `@id`
// when another element's generated id is spelled like it, so no two elements share an id.
func (sc *Context) Identity(sym *symbols.Symbol) string {
	identity := sc.OwnIdentity(sym)
	if identity != "" && sc.generatedSpells(identity, sym) {
		if escaped := sc.escapedID(sym, identity); escaped != "" {
			return escaped
		}
	}
	return identity
}

// OwnIdentity is the identity sym is declared under: its qualified identity, a declared
// `@N` quoted (naming.Declared), else its positional one.
func (sc *Context) OwnIdentity(sym *symbols.Symbol) string {
	if identity := sc.Index.QualifiedIdentity(sym); identity != "" {
		return naming.DeclaredNames(identity, symbols.NameChain(sym))
	}
	// A parameter named by the one its position redefines is qualified under
	// that name (KerML 8.2.4), which the index binds nothing for.
	if sc.Semantics.PositionallyNamed(sym) {
		if identity := sc.Semantics.QualifiedNameOf(sym); identity != "" {
			return identity
		}
	}
	return sc.Positional.Of(sym)
}

// identified reports whether Identity names sym, without spelling the name again once known.
func (sc *Context) identified(sym *symbols.Symbol) bool {
	if known, ok := sc.identifiedSyms[sym]; ok {
		return known
	}
	known := sc.OwnIdentity(sym) != ""
	if sc.identifiedSyms == nil {
		sc.identifiedSyms = map[*symbols.Symbol]bool{}
	}
	sc.identifiedSyms[sym] = known
	return known
}

// Lookup reads id the way a request without a lookup kind states it: a qualified name
// first, whatever its visibility, then the element form's `@id` of an element.
func (sc *Context) Lookup(id string) []*symbols.Symbol {
	if syms := sc.lookupDeclared(id); len(syms) > 0 {
		return syms
	}
	return sc.formElements(id)
}

// lookupDeclared finds what id denotes as a declared name whatever its visibility, as a
// positional id, or as a qualified name resolved from the root.
func (sc *Context) lookupDeclared(id string) []*symbols.Symbol {
	if syms := LookupNamed(sc.Index, id); len(syms) > 0 {
		return syms
	}
	if syms := sc.unnamed(id); len(syms) > 0 {
		return syms
	}
	return sc.Resolver.ResolveGlobal(NameSegments(id))
}

// LookupID finds the element reported under id — its ElementIdentity, else the element
// form's `@id` — whatever its visibility; id is never resolved as a name.
func (sc *Context) LookupID(id string) []*symbols.Symbol {
	var found []*symbols.Symbol
	// A name holding a quote of its own is reported as written, so id is read both ways.
	declared := slices.Concat(sc.Index.LookupQualified(naming.Recorded(id)), sc.Index.LookupQualified(id))
	for _, sym := range append(sc.unnamed(id), modelFirst(sc.Index, declared)...) {
		if !slices.Contains(found, sym) && sc.ElementIdentity(sym) == id {
			found = append(found, sym)
		}
	}
	if len(found) > 0 {
		return found
	}
	// A library element is reported under its name, which a model namespace of its package's name may not read.
	for _, sym := range slices.Concat(sc.Index.LookupLibrary(naming.Recorded(id)), sc.Index.LookupLibrary(id)) {
		if !slices.Contains(found, sym) && sc.Index.Library(sym) && sc.ElementIdentity(sym) == id {
			found = append(found, sym)
		}
	}
	if len(found) > 0 {
		return found
	}
	if syms := sc.formElements(id); len(syms) > 0 {
		return syms
	}
	if syms := sc.composedEnds(id); len(syms) > 0 {
		return syms
	}
	return sc.escapedRoots(id)
}

// UnrecordedIDError is an id LookupID does not find because its segments are quoted as the
// notation writes them: Recorded is the id its element is reported under.
type UnrecordedIDError struct {
	ID, Recorded string
}

func (e *UnrecordedIDError) Error() string {
	return fmt.Sprintf("%s: the element is reported under the id %s", e.ID, e.Recorded)
}

// UnrecordedID is the UnrecordedIDError of an id LookupID finds only in its recorded spelling, else nil.
func (sc *Context) UnrecordedID(id string) error {
	recorded := naming.RecordedPositional(id)
	if recorded == id || len(sc.LookupID(id)) > 0 || len(sc.LookupID(recorded)) == 0 {
		return nil
	}
	return &UnrecordedIDError{ID: id, Recorded: recorded}
}

// LookupMember is Lookup, with a name no declaration answers to walked as a
// chain of members (see LookupNamedMember).
func (sc *Context) LookupMember(id string) []*symbols.Symbol {
	if syms := LookupNamedMember(sc.Index, sc.Semantics, id); len(syms) > 0 {
		return syms
	}
	return sc.Resolver.ResolveGlobal(NameSegments(id))
}

// LookupDeclaredMember is LookupDeclared with a member chain (LookupMember) read as a
// name too, before the string is read as a reported id.
func (sc *Context) LookupDeclaredMember(id string) []*symbols.Symbol {
	if syms := sc.LookupMember(id); len(syms) > 0 {
		return syms
	}
	return sc.LookupID(id)
}

// LookupDeclared reads a symbol id an RPC takes as a qualified name: a declared name first,
// else the id the element is reported under, so an id the service reports names its element.
func (sc *Context) LookupDeclared(id string) []*symbols.Symbol {
	if syms := LookupNamed(sc.Index, id); len(syms) > 0 {
		return syms
	}
	return sc.LookupID(id)
}

// Resolve reads id the way a request without a lookup kind asks for name resolution: as a
// qualified name (ResolveName) first, then as the id of the element reported under it.
func (sc *Context) Resolve(id string) []*symbols.Symbol {
	if syms := sc.ResolveName(id); len(syms) > 0 {
		return syms
	}
	return sc.reported(id)
}

// ResolveName resolves name as a qualified name from the root (resolve.Resolver.ResolveGlobal), or as
// the declared name of a public member of a non-visible namespace; an id is never read as one.
func (sc *Context) ResolveName(name string) []*symbols.Symbol {
	if syms := sc.Resolver.ResolveGlobal(NameSegments(name)); len(syms) > 0 {
		return syms
	}
	var elements []*symbols.Symbol
	for _, sym := range sc.declaredPublic(name) {
		if element := sc.Resolver.AliasedElement(sym); !sc.Resolver.AliasNamesNothing(element) &&
			!slices.Contains(elements, element) {
			elements = append(elements, element)
		}
	}
	if len(elements) > 0 {
		return elements
	}
	return sc.positionallyNamed(name)
}

// ResolveMember is Resolve with an alias answered as the alias membership its
// namespace holds rather than as the element it names.
func (sc *Context) ResolveMember(id string) []*symbols.Symbol {
	if syms := sc.ResolveMemberName(id); len(syms) > 0 {
		return syms
	}
	return sc.reported(id)
}

// ResolveMemberName is ResolveName with an alias answered as the alias membership its
// namespace holds rather than as the element it names.
func (sc *Context) ResolveMemberName(name string) []*symbols.Symbol {
	if syms := sc.Resolver.ResolveGlobalMembers(NameSegments(name)); len(syms) > 0 {
		return syms
	}
	if declared := sc.declaredPublic(name); len(declared) > 0 {
		return declared
	}
	return sc.positionallyNamed(name)
}

// generated finds the element an id no name spells denotes: a positional id, else an unnamed
// connector end's element id.
func (sc *Context) generated(id string) []*symbols.Symbol {
	if syms := sc.unnamed(id); len(syms) > 0 {
		return syms
	}
	return sc.unnamedEnds(id)
}

// declaredPublic finds the members id is the declared qualified name of whose own membership is
// public: an id the service reports, never a name an import (filtered or not) only re-exports.
func (sc *Context) declaredPublic(id string) []*symbols.Symbol {
	name := id
	if plain, ok := UnquotedName(id); ok {
		name = plain
	}
	var declared []*symbols.Symbol
	for _, sym := range LookupNamed(sc.Index, id) {
		if symbols.HasFQN(sym, name) && symbols.VisibleOutside(sym.Visibility) {
			declared = append(declared, sym)
		}
	}
	return declared
}

// reported finds the element an id names once no name answers to it: the generated one,
// else the one the element form writes under it.
func (sc *Context) reported(id string) []*symbols.Symbol {
	if syms := sc.generated(id); len(syms) > 0 {
		return syms
	}
	if syms := sc.formElements(id); len(syms) > 0 {
		return syms
	}
	return sc.escapedRoots(id)
}

// unnamed finds the element a positional id denotes.
func (sc *Context) unnamed(id string) []*symbols.Symbol {
	if syms := sc.positionallyNamed(id); len(syms) > 0 {
		return syms
	}
	if sym := sc.Positional.Symbol(id); sym != nil {
		return []*symbols.Symbol{sym}
	}
	return nil
}

// positionallyNamed finds the parameter name is the qualified name of through the one its
// position redefines (KerML 8.2.4).
func (sc *Context) positionallyNamed(name string) []*symbols.Symbol {
	// The chain is walked in the unquoted spelling the index records, which is
	// also the one QualifiedNameOf answers, whatever spelling the name uses.
	if plain, ok := UnquotedName(name); ok {
		name = plain
	}
	if sym, _ := MemberChain(sc.Index, sc.Semantics, name); sym != nil && sc.Semantics.PositionallyNamed(sym) && sc.Semantics.QualifiedNameOf(sym) == name {
		return []*symbols.Symbol{sym}
	}
	return nil
}
