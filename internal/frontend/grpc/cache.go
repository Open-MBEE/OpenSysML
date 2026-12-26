package grpc

import (
	"container/list"
	"fmt"
	goruntime "runtime"
	"slices"
	"sync"

	checkws "github.com/Open-MBEE/OpenSysML/internal/check/workspace"
	"github.com/Open-MBEE/OpenSysML/internal/doc/querytranslate"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/symbolfacts"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/symbolfacts/elementform"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// CachedDocument is one parsed document of a model.
type CachedDocument struct {
	Root   *ast.RootNamespace
	Source *source.SourceFile // For diagnostic line/col mapping
	// ParseDiags are the parse's errors, for the consumers that refuse a
	// document that did not parse.
	ParseDiags []parser.Diagnostic
	// Diagnostics are what the document reports, as the workspace reports a
	// document's: the parse's errors and warnings as the passes present them,
	// and the passes' own findings when the model parsed clean and was analyzed.
	Diagnostics []diag.Diagnostic
	// Unfiltered is Diagnostics before the default lint selection was applied,
	// every lint finding kept, so a request selecting lints of its own is
	// answered from it; nil when the document was not analyzed.
	Unfiltered []diag.Diagnostic
	Warnings   []string
	// parseWarnings are the parser's warnings, kept on documents parsed here
	// so the parse can be stored losslessly.
	parseWarnings []parser.Diagnostic
	// proto is Diagnostics and Warnings converted to protobuf, once per document;
	// a lineage hands the same cell to the next model when neither changed.
	proto *protoDiagnostics
}

// protoDiagnostics is one document's diagnostics as protobuf, built once (capability
// filter applied) and shared read-only by every response that reports them.
type protoDiagnostics struct {
	once  sync.Once
	diags []*pb.Diagnostic
}

// newCachedDocument is a document whose diagnostics are converted at most once.
func newCachedDocument(root *ast.RootNamespace, sf *source.SourceFile, parseDiags []parser.Diagnostic,
	diagnostics []diag.Diagnostic, warnings []string) *CachedDocument {
	return &CachedDocument{
		Root: root, Source: sf, ParseDiags: parseDiags, Diagnostics: diagnostics,
		Warnings: append([]string(nil), warnings...), proto: &protoDiagnostics{},
	}
}

// lintSelected is the document's diagnostics under a lint selection: the lints
// disabled left out and the opt-in ones enabled kept (passes.WithoutLints).
func (d *CachedDocument) lintSelected(disabled, enabled map[string]bool) []diag.Diagnostic {
	all := d.Unfiltered
	if all == nil {
		all = d.Diagnostics
	}
	return passes.WithoutLints(all, disabled, enabled)
}

// protoDiagnostics is the document's diagnostics as build converts them, built on
// first use and shared read-only across responses: never mutate a returned message.
func (d *CachedDocument) protoDiagnostics(build func(*CachedDocument) []*pb.Diagnostic) []*pb.Diagnostic {
	if d.proto == nil {
		return build(d)
	}
	d.proto.once.Do(func() { d.proto.diags = build(d) })
	return d.proto.diags
}

// CachedModel holds parsed model data with semantic analysis results
type CachedModel struct {
	// Documents are the model's documents, at least one, in the order the parse
	// request named them. They share Index, so a name one declares resolves in
	// another and an import between them is satisfied.
	Documents []*CachedDocument
	Index     *symbols.Index // For symbol lookups by FQN
	Library   libs.Source    // the files the library in Index was built from, for their spans' text
	// Mode is the conformance strictness the parse request asked for; an edit's
	// notation is judged at the same strictness.
	Mode diag.ConformanceMode
	// Findings are what is wrong with the model's documents taken together, a
	// library package two of them declare; each names the document it is on,
	// which may be a library document rather than one of Documents.
	Findings []checkws.Finding
	// analysis is what a model answered from a lineage records of its
	// documents' analyses, for ParseSourcesResponse.affected; nil for a model
	// parsed fresh (lineage.go).
	analysis *analysisSnapshot

	// Prepared export state belongs to this immutable model, never its lineage.
	exportOnce  sync.Once
	exportModel *export.PreparedModel

	symCtxOnce sync.Once
	symCtx     *symbolfacts.Context
	// elementIDs reads what a conversion of the model writes as each element's
	// elementId, which a query reports (queryEval.elementID).
	elementIDsOnce sync.Once
	elementIDs     *export.ElementIDReader
	// elementReaderValue evaluates the metamodel over the model's symbols for
	// GetElementProperties, built on first use.
	elementReaderOnce  sync.Once
	elementReaderValue *elementReader
	// impliedElementReaderValue is the same over the model with its implied relationships
	// included, for a request stating include_implied.
	impliedElementReaderOnce  sync.Once
	impliedElementReaderValue *elementReader
	// propertyTable is the reflective property table the query translator
	// reads, built once per model.
	queryTableOnce sync.Once
	propertyTable  *querytranslate.Table

	// idle are the workers requests have given back, warm with what they resolved.
	idleMu sync.Mutex
	idle   []*analysis.Worker

	// objects are the objects Instantiate created for the model, one population a
	// principal (heldOwner), each on a runtime of its own that outlives the requests.
	objectsMu sync.Mutex
	objects   map[string]*heldObjects
	// objectsClock orders the populations by use, for the one to release at the bound.
	objectsClock uint64
}

// maxIdleWorkers bounds the warm workers a model keeps: as many as can run at once, so a
// burst of requests does not leave the model holding a worker per request in the burst.
func maxIdleWorkers() int { return goruntime.GOMAXPROCS(0) }

// worker takes a model-derived runtime part for one request: an idle one, warm from the requests
// it served, else a new one. It memoizes into plain maps, so a request holds it alone until release.
func (m *CachedModel) worker() (*analysis.Worker, func()) {
	m.idleMu.Lock()
	var w *analysis.Worker
	if n := len(m.idle); n > 0 {
		w, m.idle = m.idle[n-1], m.idle[:n-1]
	}
	m.idleMu.Unlock()
	if w == nil {
		model, _ := m.Semantics()
		w = &analysis.Worker{Model: model}
	}
	// A name a request fails to resolve is the request's error, not the model's: drop it on release.
	resolver := w.Model.Resolver()
	diags := len(resolver.Diagnostics)
	return w, func() {
		if len(resolver.Diagnostics) > diags {
			resolver.Diagnostics = resolver.Diagnostics[:diags]
		}
		m.idleMu.Lock()
		m.idle = append(m.idle, w)
		if bound := maxIdleWorkers(); len(m.idle) > bound {
			clear(m.idle[bound:])
			m.idle = m.idle[:bound]
		}
		m.idleMu.Unlock()
	}
}

// Semantics is the model-derived runtime part as an analysis.Model builds one.
func (m *CachedModel) Semantics() (*runtime.Model, error) {
	resolver := resolve.New(m.Index)
	sem := passes.NewTypedModel(resolver)
	sem.SetSourceText(cachedSourceText(m))
	model := runtime.NewModel(sem, resolver)
	model.SetExpressionParser(lower.ExpressionReader(parser.ParseOneExpression, model.Resolver()))
	for _, doc := range m.graphDocuments() {
		model.RegisterSource(doc.Source)
	}
	return model, nil
}

// The graph and its ID readers need identical source order. The library's
// diagnostic model already holds its documents directly.
func (m *CachedModel) graphDocuments() []*CachedDocument {
	if library, ok := m.Library.(*userLibrarySource); ok && m.Index.Base() != nil {
		return slices.Concat(library.documents, m.Documents)
	}
	return m.Documents
}

func (m *CachedModel) exportLibrary() *export.Library {
	if m.Library == nil {
		return nil
	}
	base := m.Index.Base()
	if base == nil && m.Index.Frozen() {
		base = m.Index
	}
	return export.LibraryOf(base, m.Library)
}

// Primary is the document a model is named by: the only one of a single-document
// model, and the first named of a multi-document one, whose root namespace is
// where a name with nothing else to resolve against is looked up.
func (m *CachedModel) Primary() *CachedDocument {
	return m.Documents[0]
}

// DocumentRoots are the root scopes of the model's documents, in order, skipping
// any the index does not hold.
func (m *CachedModel) DocumentRoots() []*symbols.Scope {
	roots := make([]*symbols.Scope, 0, len(m.Documents))
	for _, doc := range m.Documents {
		if root := m.Index.DocumentRoot(doc.Source.Name()); root != nil {
			roots = append(roots, root)
		}
	}
	return roots
}

// document is the source of the model's document named name, nil when none is.
func (m *CachedModel) document(name string) *source.SourceFile {
	if name == "" {
		return nil
	}
	for _, doc := range m.Documents {
		if doc.Source.Name() == name {
			return doc.Source
		}
	}
	return nil
}

// PrimaryRoot is the root scope of the document the model is named by.
func (m *CachedModel) PrimaryRoot() *symbols.Scope {
	return m.Index.DocumentRoot(m.Primary().Source.Name())
}

// SoleDocument is the model's one document, for an operation defined on a single
// document's own source, such as writing it back out. A model of several
// documents is refused rather than answered about one of them.
func (m *CachedModel) SoleDocument() (*CachedDocument, error) {
	if len(m.Documents) > 1 {
		return nil, statusErrorf(connect.CodeFailedPrecondition,
			"this operation is defined on one document, and the model has %d: "+
				"name the document to operate on by parsing it on its own", len(m.Documents))
	}
	return m.Primary(), nil
}

// SymbolContext returns the conversion context for this model, building it on
// first use. Name resolution and the semantic relations derived from it are
// memoized in it, so every symbol converted from one cached model shares one.
func (m *CachedModel) SymbolContext() *symbolfacts.Context {
	m.symCtxOnce.Do(func() {
		m.symCtx = NewSymbolContext(m.Index)
		m.symCtx.Semantics.SetSourceText(cachedSourceText(m))
		m.symCtx.Positional = symbolfacts.NewPositional(m.Index, m.positionalDocuments)
		if m.Library != nil {
			m.symCtx.Positional.WithLibrary(m.Library.Read)
		}
		m.symCtx.ElementForm = func() symbolfacts.ElementForm { return elementform.New(m.elementIDReader()) }
		m.symCtx.LibraryName = func(id string) (string, bool) { return m.exportLibrary().ElementName(id) }
	})
	return m.symCtx
}

// positionalDocuments pairs each document of the model with its root scope,
// for the positional identities of its unnamed declarations.
func (m *CachedModel) positionalDocuments() []symbolfacts.PositionalDocument {
	sources := m.graphDocuments()
	docs := make([]symbolfacts.PositionalDocument, 0, len(sources))
	for _, doc := range sources {
		if doc == nil || doc.Source == nil {
			continue
		}
		root := m.Index.DocumentRoot(doc.Source.Name())
		if root == nil {
			continue
		}
		docs = append(docs, symbolfacts.PositionalDocument{File: doc.Source, Root: doc.Root, Scope: root})
	}
	return docs
}

// lockedIdentities names and resolves a metaobject's element through the model's symbol context,
// each under the context's lock. A conversion evaluates the features it reads, which may run as
// long as a tool does, so the lock is held per element and never across the conversion.
type lockedIdentities struct{ sc *symbolfacts.Context }

func (l lockedIdentities) ElementIdentity(sym *symbols.Symbol) string {
	defer l.sc.Lock()()
	return l.sc.ElementIdentity(sym)
}

func (l lockedIdentities) ResolveElement(id string, sem *semantics.Model) []*symbols.Symbol {
	defer l.sc.Lock()()
	return l.sc.ResolveElement(id, sem)
}

// valueToProto converts a value of the model, naming a metaobject's element by the id the
// symbol context gives it.
func (m *CachedModel) valueToProto(rt *runtime.Context, value runtime.Value) *pb.Value {
	return protoconv.ValueToProtoWith(rt, value, m.Index, lockedIdentities{m.SymbolContext()})
}

// instanceGraphToProto converts the instances reachable from inst as valueToProto converts a value.
func (m *CachedModel) instanceGraphToProto(rt *runtime.Context, inst *runtime.Instance) protoconv.InstanceGraph {
	return protoconv.InstanceGraphToProtoWithin(rt, inst, m.Index, protoconv.DefaultGraphBounds(), lockedIdentities{m.SymbolContext()})
}

// protoToRuntimeValue reads a value a client sent, resolving a metaobject's element by the id
// valueToProto names it.
func (m *CachedModel) protoToRuntimeValue(rt *runtime.Context, pv *pb.Value, sem *semantics.Model) (runtime.Value, error) {
	return protoconv.ProtoToRuntimeValueWith(rt, pv, m.Index, sem, lockedIdentities{m.SymbolContext()})
}

// LookupSymbol reads a string stated without a lookup kind (symbolfacts.Context.Lookup), under
// the symbol context's lock: the member walk memoizes into the shared semantic model.
func (m *CachedModel) LookupSymbol(id string) []*symbols.Symbol {
	sc := m.SymbolContext()
	defer sc.Lock()()
	return sc.LookupElement(id)
}

// LookupNamedMember resolves a symbol id, a member a subtype inherits included
// (Sub::inherited), under the symbol context's lock: the member walk memoizes
// into the shared semantic model.
func (m *CachedModel) LookupNamedMember(id string) []*symbols.Symbol {
	sc := m.SymbolContext()
	defer sc.Lock()()
	return sc.LookupMember(id)
}

// LookupDeclared resolves a symbol id as a declared name, else as the id the service reports
// its element under (symbolfacts.Context.LookupDeclared), under the symbol context's lock.
func (m *CachedModel) LookupDeclared(id string) []*symbols.Symbol {
	sc := m.SymbolContext()
	defer sc.Lock()()
	return sc.LookupDeclared(id)
}

// LookupDeclaredMember is LookupDeclared with an inherited member (Sub::inherited) read as
// a name too (symbolfacts.Context.LookupDeclaredMember), under the symbol context's lock.
func (m *CachedModel) LookupDeclaredMember(id string) []*symbols.Symbol {
	sc := m.SymbolContext()
	defer sc.Lock()()
	return sc.LookupDeclaredMember(id)
}

// ResolveQualifiedName resolves a qualified name and nothing else (see
// symbolfacts.Context.ResolveName), under the symbol context's lock.
func (m *CachedModel) ResolveQualifiedName(name string) []*symbols.Symbol {
	sc := m.SymbolContext()
	defer sc.Lock()()
	return sc.ResolveName(name)
}

// ResolveQualifiedMemberName is ResolveQualifiedName with an alias answered as its
// membership (see symbolfacts.Context.ResolveMemberName).
func (m *CachedModel) ResolveQualifiedMemberName(name string) []*symbols.Symbol {
	sc := m.SymbolContext()
	defer sc.Lock()()
	return sc.ResolveMemberName(name)
}

// ResolveMemberSegments resolves the segments of a qualified name from the root, an alias answered
// as its membership, under the symbol context's lock: no segment is spelled and read again.
func (m *CachedModel) ResolveMemberSegments(segments []string) []*symbols.Symbol {
	sc := m.SymbolContext()
	defer sc.Lock()()
	return sc.Resolver.ResolveGlobalMembers(segments)
}

// LookupElementID finds the element the service reports under an id and nothing else
// (see symbolfacts.Context.LookupID), under the symbol context's lock.
func (m *CachedModel) LookupElementID(id string) []*symbols.Symbol {
	sc := m.SymbolContext()
	defer sc.Lock()()
	return sc.LookupID(id)
}

// UnrecordedID is symbolfacts.Context.UnrecordedID under the symbol context's lock.
func (m *CachedModel) UnrecordedID(id string) error {
	sc := m.SymbolContext()
	defer sc.Lock()()
	return sc.UnrecordedID(id)
}

// ResolveName reads a string stated without a lookup kind as a qualified name from the root
// first, then as an id (see symbolfacts.Context.Resolve), under the symbol context's lock.
func (m *CachedModel) ResolveName(name string) []*symbols.Symbol {
	sc := m.SymbolContext()
	defer sc.Lock()()
	return sc.Resolve(name)
}

// ResolveMemberName is ResolveName with an alias answered as its membership
// (see symbolfacts.Context.ResolveMember).
func (m *CachedModel) ResolveMemberName(name string) []*symbols.Symbol {
	sc := m.SymbolContext()
	defer sc.Lock()()
	return sc.ResolveMember(name)
}

// Cache is an LRU cache for parsed models keyed by content hash
type Cache struct {
	mu      sync.RWMutex
	maxSize int
	items   map[string]*list.Element
	lruList *list.List
}

type cacheEntry struct {
	key   string
	value *CachedModel
}

// NewCache creates a cache with the specified max size. It returns an error if
// maxSize is not positive.
func NewCache(maxSize int) (*Cache, error) {
	if maxSize <= 0 {
		return nil, fmt.Errorf("cache maxSize must be positive, got %d", maxSize)
	}
	return &Cache{
		maxSize: maxSize,
		items:   make(map[string]*list.Element),
		lruList: list.New(),
	}, nil
}

// Get retrieves a model from cache, returns (model, true) on hit
func (c *Cache) Get(hash string) (*CachedModel, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	elem, ok := c.items[hash]
	if !ok {
		return nil, false
	}

	c.lruList.MoveToFront(elem)
	entry := elem.Value.(*cacheEntry)
	return entry.value, true
}

// Peek retrieves a model without refreshing its LRU position: a transient parse
// reuses a kept answer and resolves a base hash without changing eviction.
func (c *Cache) Peek(hash string) (*CachedModel, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	elem, ok := c.items[hash]
	if !ok {
		return nil, false
	}
	return elem.Value.(*cacheEntry).value, true
}

// Put adds a model to cache, evicting LRU if at capacity
func (c *Cache) Put(hash string, model *CachedModel) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Check if already exists
	if elem, ok := c.items[hash]; ok {
		c.lruList.MoveToFront(elem)
		elem.Value.(*cacheEntry).value = model
		return
	}
	c.insert(hash, model)
}

// Add caches model under hash unless the hash is already cached, and returns
// the model cached under it: two parses of one model racing to the cache end
// up sharing the one entry, and the objects held on it, rather than replacing it.
func (c *Cache) Add(hash string, model *CachedModel) *CachedModel {
	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.items[hash]; ok {
		c.lruList.MoveToFront(elem)
		return elem.Value.(*cacheEntry).value
	}
	c.insert(hash, model)
	return model
}

// insert adds a new entry under the write lock, evicting the LRU at capacity.
func (c *Cache) insert(hash string, model *CachedModel) {
	// Evict if at capacity
	if c.lruList.Len() >= c.maxSize {
		oldest := c.lruList.Back()
		if oldest != nil {
			c.lruList.Remove(oldest)
			delete(c.items, oldest.Value.(*cacheEntry).key)
		}
	}

	// Add new entry
	entry := &cacheEntry{key: hash, value: model}
	elem := c.lruList.PushFront(entry)
	c.items[hash] = elem
}

// modelFindings reports the documents taken together as a workspace holding them does: a version
// of a bundled library file stands in for that file, which the index here holds beside it.
func modelFindings(idx *symbols.Index, documents []*CachedDocument) []checkws.Finding {
	return checkws.FindingsStoodIn(idx, textDigests(documents), libraryVersions(idx, documents))
}

// libraryVersions names, by each document that is a version of a bundled library file, that file.
// Only a document whose every root has a library package's name is judged, as a model's rarely has.
func libraryVersions(idx *symbols.Index, documents []*CachedDocument) map[string]string {
	var versions map[string]string
	var resolver *resolve.Resolver
	var sem *semantics.Model
	for _, d := range documents {
		if d.Source == nil || !namesLibraryPackages(idx, d.Root) {
			continue
		}
		if resolver == nil {
			resolver = resolve.New(idx)
			sem = semantics.NewModel(resolver)
			resolver.SetModel(sem)
		}
		name := d.Source.Name()
		if library := identity.LibraryVersion(sem, resolver, name); library != "" && library != name {
			if versions == nil {
				versions = map[string]string{}
			}
			versions[name] = library
		}
	}
	return versions
}

// namesLibraryPackages reports whether every root of the parsed document is a package a
// library document of the index declares a package of the name of.
func namesLibraryPackages(idx *symbols.Index, root *ast.RootNamespace) bool {
	names, ok := identity.RootPackageNames(root)
	if !ok || len(names) == 0 {
		return false
	}
	for _, name := range names {
		if !slices.ContainsFunc(idx.LookupLibrary(name), func(sym *symbols.Symbol) bool {
			return sym.Kind == symbols.SymbolPackage && idx.IsLibraryDocument(sym.DocName)
		}) {
			return false
		}
	}
	return true
}

// textDigests answers the text digest of each of the documents by name, "" for another:
// the first of a name, digested once however often it is asked for.
func textDigests(documents []*CachedDocument) func(doc string) string {
	var byName map[string]*CachedDocument
	digests := map[string]string{}
	return func(doc string) string {
		if byName == nil {
			byName = make(map[string]*CachedDocument, len(documents))
			for _, d := range documents {
				if d.Source == nil {
					continue
				}
				if _, held := byName[d.Source.Name()]; !held {
					byName[d.Source.Name()] = d
				}
			}
		}
		digest, known := digests[doc]
		if d := byName[doc]; !known && d != nil {
			digest = symbols.TextDigest(d.Source.Bytes())
			digests[doc] = digest
		}
		return digest
	}
}
