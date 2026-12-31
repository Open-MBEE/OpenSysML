package model

import (
	"bytes"
	"maps"
	"path/filepath"
	"slices"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	checkws "github.com/Open-MBEE/OpenSysML/internal/check/workspace"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// Workspace is the single source of truth for a server/REPL session: the
// document set plus the global symbol index. Mutations are serialized under a
// write lock; reads take a read lock.
type Workspace struct {
	mu   sync.RWMutex
	docs map[string]*Document
	// changes counts the times each name's document was installed or removed,
	// so a batch can tell a name changed under it even when it is absent again.
	changes map[string]uint64
	// batches counts the batches reserved and not yet committed; removed holds the
	// names removed meanwhile, whose counts are kept until the last one commits.
	batches int
	removed map[string]struct{}
	onDisk  map[string][]byte // last-known on-disk bytes, used when a doc is not open
	open    map[string]bool   // names with an authoritative open buffer
	// kinds is the language of each open buffer whose name does not tell it,
	// a notebook's cells opened as one SysML document.
	kinds map[string]source.Kind
	index *symbols.Index
	// library is every library file the index held at construction, so a displaced
	// one can come back; libraryRoots names their top-level packages.
	library      map[string]libraryFile
	libraryRoots map[string]bool
	// libBase is the frozen library index the index overlays, nil for a caller-built
	// one; libAlone and libCatalog are the library alone, made on first use.
	libBase    *symbols.Index
	libAlone   *symbols.Index
	libCatalog *identity.Catalog
	libOnce    sync.Once
	diagCache  map[string][]diag.Diagnostic
	// stamps numbers each document's latest fresh analysis: a document re-analyzed
	// because an edit dropped what its analysis read gets a new number, and one
	// whose cached analysis still holds keeps its own (see AnalysisStamp).
	stamps   map[string]uint64
	analyses uint64
	// refs is the reverse reference index, built per document on demand and
	// dropped per document on a change (see refindex.go).
	refs *refIndex
	// generation counts the changes to the documents and their analysis so far.
	generation uint64
	// resolver and model are the one resolver and semantic model every analysis
	// and query of this workspace shares; what they memoize is owned by the
	// document it was computed for and dropped when that document or one it
	// read changes. Made on first use (see semanticsLocked).
	resolver *resolve.Resolver
	model    *semantics.Model
	gathers  *passes.Gathers
	// elementIDs is the table renderings read element ids from, opened at elementIDsGen;
	// elementIDsKnown tells an opened table that is nil from one not opened yet.
	elementIDs      view.ElementIDs
	elementIDsGen   uint64
	elementIDsKnown bool
	// regatherPending queues the documents whose gathers an invalidate dropped,
	// replayed on the next read; settling bars a settle re-entering itself.
	regatherPending map[string]bool
	settling        bool
	// analysis is the options every document of this workspace is analyzed under,
	// so one session asks one question of all its files.
	analysis passes.Options
	// disabledLints holds the codes of the lints this workspace's diagnostics
	// leave out; they are computed and recorded whatever it holds.
	disabledLints map[string]bool
	// enabledLints holds the codes of the opt-in lints its diagnostics keep.
	enabledLints map[string]bool
	// everyLint judges every lint whatever the selection, for a reader that
	// applies selections of its own to one analysis (UnfilteredDiagnostics).
	everyLint bool
	// libSource yields the text of the library files the index was built from,
	// nil when the index came without one; libDocs caches them parsed.
	libSource libs.Source
	// libText answers spans of libSource's files, each file read once for the workspace.
	libText source.Lookup
	libDocs map[string]*Document
	// standIns maps a workspace document that is a version of a bundled library
	// file to that file, which it displaces from the index (see standInLocked);
	// displaced keeps the mark of each bundled file a workspace document
	// displaced, by standing in for it or by taking its name, for when it comes back.
	standIns  map[string]string
	displaced map[string]symbols.LibraryDocument
	// findings caches WorkspaceFindings for the generation it was computed at.
	findings []checkws.Finding
	// dependencies lists the documents of the installed projects in use, nil when none is stated.
	dependencies  func() map[string]bool
	findingsGen   uint64
	findingsKnown bool

	// workers is how many documents OpenAll and DiagnosticsAll work on at once.
	workers int
	// batched names the diagCache entries a batch computed: in contexts of their
	// own, so any change drops them all, with what each analysis read of the
	// index for the record written from it — nil where the batch recorded none.
	batched map[string]*resolve.Reads
	// alone names the documents an edit to another took a batch's diagnostics
	// from: analyzed over the resolver since, which keeps what no edit moved.
	alone map[string]bool
	// records is the cache the workspace reads closed documents' interface
	// records from and writes the ones it analyzes to; nil holds every document
	// loaded.
	records *libs.Cache
}

// libraryFile is a library file as indexed: its parsed root, language and mark.
type libraryFile struct {
	root   *ast.RootNamespace
	kind   source.Kind
	record symbols.LibraryDocument
}

// Option configures a workspace at construction.
type Option func(*Workspace)

// WithConformanceMode analyzes this workspace's documents at mode.
func WithConformanceMode(mode diag.ConformanceMode) Option {
	return func(w *Workspace) { w.analysis.Conformance = mode }
}

// WithDisabledLints leaves the lints with these codes (see passes.LintCodes)
// out of this workspace's diagnostics.
func WithDisabledLints(codes ...string) Option {
	return func(w *Workspace) { w.disabledLints = lintSet(codes) }
}

// WithEnabledLints keeps the opt-in lints with these codes (see
// passes.IsOptInLint) in this workspace's diagnostics; a disabled lint stays out.
func WithEnabledLints(codes ...string) Option {
	return func(w *Workspace) { w.enabledLints = lintSet(codes) }
}

// WithEveryLintJudged judges every lint whatever this workspace's selection, so
// UnfilteredDiagnostics answers any selection a reader applies to it.
func WithEveryLintJudged() Option {
	return func(w *Workspace) { w.everyLint = true }
}

// WithLibrarySource names the source the index's library documents were read
// from, so LibraryDocument can serve their text. It must serve the bytes the
// index was built from, or the index's spans address the wrong text.
func WithLibrarySource(src libs.Source) Option {
	return func(w *Workspace) { w.libSource = src }
}

// WithRecordCache has the workspace hold closed documents as the interface
// records cache holds for their content, and write the records of the documents
// it analyzes to it. Records are filed under the identity of the library the
// index holds (Index.LibraryIdentity); without a cache, or over an index whose
// library identity is unknown, every document is held loaded.
func WithRecordCache(cache *libs.Cache) Option {
	return func(w *Workspace) { w.records = cache }
}

// SetRecordCache has the workspace hold closed documents as the interface
// records cache holds for their content from here on, and write the records of
// the documents it analyzes to it; nil holds every document loaded. The
// documents held are as they are: a recorded one stays recorded.
func (w *Workspace) SetRecordCache(cache *libs.Cache) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.records = cache
}

// NewWorkspace returns a workspace with stdlib pre-loaded into the global index.
// Stdlib files are loaded from embedded sources (or OPENSYSML_LIBRARY_PATH if set).
// Without options it analyzes in the default conformance mode.
func NewWorkspace(opts ...Option) *Workspace {
	base, src := libs.SharedLibrary()
	opts = append([]Option{WithLibrarySource(src)}, opts...)
	return NewWorkspaceWithIndex(symbols.NewOverlay(base), opts...)
}

// NewWorkspaceWithIndex returns a workspace over a caller-built index, for a
// consumer whose resource set is not the bundled standard library. The options
// travel with the resource set, so any index is analyzed under the asked mode.
// The library files the index holds are the workspace's library, whatever
// their tier: a workspace document may stand in for one or take its name.
func NewWorkspaceWithIndex(idx *symbols.Index, opts ...Option) *Workspace {
	w := &Workspace{
		docs:         map[string]*Document{},
		changes:      map[string]uint64{},
		removed:      map[string]struct{}{},
		onDisk:       map[string][]byte{},
		open:         map[string]bool{},
		kinds:        map[string]source.Kind{},
		index:        idx,
		library:      map[string]libraryFile{},
		libraryRoots: map[string]bool{},
		libBase:      idx.Base(),
		diagCache:    map[string][]diag.Diagnostic{},
		stamps:       map[string]uint64{},
		libDocs:      map[string]*Document{},
		standIns:     map[string]string{},
		displaced:    map[string]symbols.LibraryDocument{},
		workers:      DefaultWorkers(),
		batched:      map[string]*resolve.Reads{},
		alone:        map[string]bool{},
		analysis:     passes.Options{ModelHygiene: true},
	}
	for _, name := range idx.Documents() {
		record := idx.LibraryDocumentOf(name)
		if !record.Tier.Library() {
			continue
		}
		scope := idx.DocumentRoot(name)
		if scope == nil {
			continue
		}
		root, ok := scope.Node().(*ast.RootNamespace)
		if !ok {
			continue
		}
		w.library[name] = libraryFile{root: root, kind: idx.DocumentKind(name), record: record}
		names, _ := identity.RootPackageNames(root)
		for _, pkg := range names {
			w.libraryRoots[pkg] = true
		}
	}
	for _, opt := range opts {
		opt(w)
	}
	w.libText = libs.Text(w.libSource)
	w.setJudgedLints(w.selectedJudgedLints())
	return w
}

// selectedJudgedLints reports which of the lints judged only on request the lint selection
// keeps: unused-definition gathers every workspace document again after each edit, and
// redefinition-outside-inheritance resolves the members of every type a feature is declared in.
func (w *Workspace) selectedJudgedLints() libs.JudgedLints {
	kept := func(code string) bool {
		return w.everyLint || w.enabledLints[code] && !w.disabledLints[code]
	}
	return libs.JudgedLints{
		UnusedDefinitions:               kept(passes.CodeUnusedDefinition),
		RedefinitionsOutsideInheritance: kept(passes.CodeRedefinitionOutsideInheritance),
	}
}

// judgedLints are the lints judged only on request that this workspace's analysis judges.
func (w *Workspace) judgedLints() libs.JudgedLints {
	return libs.JudgedLints{
		UnusedDefinitions:               w.analysis.UnusedDefinitions,
		RedefinitionsOutsideInheritance: w.analysis.RedefinitionsOutsideInheritance,
	}
}

func (w *Workspace) setJudgedLints(judged libs.JudgedLints) {
	w.analysis.UnusedDefinitions = judged.UnusedDefinitions
	w.analysis.RedefinitionsOutsideInheritance = judged.RedefinitionsOutsideInheritance
}

// selectLintsLocked applies a change of the lint selection. One that starts or
// stops a lint judged only on request is re-analyzed, as a conformance mode change
// is; any other is filtered from what analysis found. Caller holds the write lock.
func (w *Workspace) selectLintsLocked(set func()) {
	set()
	judged := w.selectedJudgedLints()
	if judged == w.judgedLints() {
		return
	}
	w.hydrateAllLocked()
	w.setJudgedLints(judged)
	w.invalidateAllLocked()
}

// libraryAlone is an index of the library files alone, with their catalog: the
// overlaid base when it holds them all, else one built once from the files.
func (w *Workspace) libraryAlone() (*symbols.Index, *identity.Catalog) {
	w.libOnce.Do(func() {
		w.libAlone = w.libBase
		if !w.baseHoldsLibrary() {
			names := make([]string, 0, len(w.library))
			for name := range w.library {
				names = append(names, name)
			}
			slices.Sort(names)
			idx := symbols.NewIndex()
			for _, name := range names {
				file := w.library[name]
				idx.AddDocumentWithKind(name, file.root, file.kind)
				idx.MarkLibraryDocument(name, file.record)
			}
			idx.ExpandWildcardImports()
			w.libAlone = idx
		}
		w.libCatalog = identity.LibraryCatalog(w.libAlone)
	})
	return w.libAlone, w.libCatalog
}

// baseHoldsLibrary reports whether the frozen base holds the library files and no
// others: a base may hold unmarked files too, and an overlay may shadow or remove one.
func (w *Workspace) baseHoldsLibrary() bool {
	if w.libBase == nil {
		return false
	}
	held := 0
	for _, name := range w.libBase.Documents() {
		file, ok := w.library[name]
		if !ok || !w.libBase.IsLibraryDocument(name) ||
			w.libBase.DocumentRoot(name).Node() != file.root ||
			w.libBase.DocumentKind(name) != file.kind ||
			w.libBase.LibraryDocumentOf(name) != file.record {
			return false
		}
		held++
	}
	return held == len(w.library)
}

// baseShows reports whether the frozen base holds the named document as the
// workspace's index shows it: same root, language and library record.
func (w *Workspace) baseShows(name string) bool {
	if w.libBase == nil {
		return false
	}
	root := w.libBase.DocumentRoot(name)
	if root == nil {
		return false
	}
	shown := w.index.DocumentRoot(name)
	return shown != nil && shown.Node() == root.Node() &&
		w.libBase.DocumentKind(name) == w.index.DocumentKind(name) &&
		w.libBase.LibraryDocumentOf(name) == w.index.LibraryDocumentOf(name)
}

// ConformanceMode reports the strictness this workspace judges notation at.
func (w *Workspace) ConformanceMode() diag.ConformanceMode {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.analysis.Conformance
}

// SetConformanceMode switches the mode for a live session — an LSP client
// changing its setting, a REPL user asking the strict question — and drops the
// cached diagnostics, which answered the other question. A document held as
// its interface record stores the diagnostics of the mode it was recorded
// under, so each is hydrated first: its tree answers the new mode.
func (w *Workspace) SetConformanceMode(mode diag.ConformanceMode) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.analysis.Conformance == mode {
		return
	}
	w.hydrateAllLocked()
	w.analysis.Conformance = mode
	w.invalidateAllLocked()
}

// DisabledLints reports the codes of the lints this workspace leaves out of its
// diagnostics, sorted.
func (w *Workspace) DisabledLints() []string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return slices.Sorted(maps.Keys(w.disabledLints))
}

// SetDisabledLints replaces the lints this workspace leaves out of its
// diagnostics with codes; none enables every lint. A code that names no lint is
// an error, and leaves the setting as it was. A lint is filtered from what
// analysis found, so nothing is re-analyzed unless unused-definition starts or stops.
func (w *Workspace) SetDisabledLints(codes []string) error {
	if err := passes.CheckLintCodes(codes); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.selectLintsLocked(func() { w.disabledLints = lintSet(codes) })
	return nil
}

// EnabledLints reports the codes of the opt-in lints this workspace keeps in
// its diagnostics, sorted.
func (w *Workspace) EnabledLints() []string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return slices.Sorted(maps.Keys(w.enabledLints))
}

// SetEnabledLints replaces the opt-in lints this workspace keeps in its
// diagnostics with codes; none leaves every opt-in lint out. A code that names
// no lint is an error, and leaves the setting as it was; one naming a lint on by
// default changes nothing, and a disabled lint stays out either way.
func (w *Workspace) SetEnabledLints(codes []string) error {
	if err := passes.CheckLintCodes(codes); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.selectLintsLocked(func() { w.enabledLints = lintSet(codes) })
	return nil
}

// lintSet is codes as a set, nil for none.
func lintSet(codes []string) map[string]bool {
	if len(codes) == 0 {
		return nil
	}
	set := make(map[string]bool, len(codes))
	for _, code := range codes {
		set[code] = true
	}
	return set
}

// NewIndexWithStdlib returns an index carrying the standard library for a
// consumer that resolves library names outside a workspace — the REPL's
// runtime, which has to resolve the measurement unit a quantity expression
// names. It shares the one library index every model reads, and hands out the
// source holding the bytes that index was built from.
func NewIndexWithStdlib() (*symbols.Index, libs.Source) {
	base, src := libs.SharedLibrary()
	return symbols.NewOverlay(base), src
}

// Open registers an authoritative open buffer for name and reindexes it. A
// buffer holding the text of a document already parsed, as the editor opens a
// file the folder scan indexed, is only marked open: the index is as it would be.
func (w *Workspace) Open(name string, content []byte, version int) {
	w.setOpenBuffer(name, content, version)
}

// OpenWithKind is Open for a buffer whose language its name does not tell: the
// buffer is parsed as kind for as long as it is open.
func (w *Workspace) OpenWithKind(name string, content []byte, version int, kind source.Kind) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.kinds[name] = kind
	w.setOpenBufferLocked(name, content, version)
}

// setOpenBuffer records a copy of an open buffer and reindexes it, unless the
// loaded document already holds that text in that language, when only the
// version moves.
func (w *Workspace) setOpenBuffer(name string, content []byte, version int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.setOpenBufferLocked(name, content, version)
}

// setOpenBufferLocked is setOpenBuffer for a caller that holds the write lock.
func (w *Workspace) setOpenBufferLocked(name string, content []byte, version int) {
	w.open[name] = true
	held := w.docs[name]
	sameKind := held != nil && (w.kinds[name] == source.KindUnknown || w.kinds[name] == held.Kind())
	if held != nil && sameKind && !held.Recorded() && bytes.Equal(held.Content, content) {
		if held.Version != version {
			versioned := *held
			versioned.Version = version
			w.docs[name] = &versioned
		}
		w.changes[name]++
		return
	}
	w.reindexLocked(name, bytes.Clone(content), version)
}

// Update replaces the open buffer content for name and reindexes.
func (w *Workspace) Update(name string, content []byte, version int) {
	w.setOpenBuffer(name, content, version)
}

// Parsed is one document OpenParsedAll installs: a tree parsed elsewhere over
// Content, of Kind. A nil Root has the text parsed instead.
type Parsed struct {
	Name          string
	Content       []byte
	Version       int
	Kind          source.Kind
	Root          *ast.RootNamespace
	ParseDiags    []parser.Diagnostic
	ParseWarnings []parser.Diagnostic
}

// OpenParsed installs a tree parsed elsewhere as an open buffer over content,
// without parsing it again; the caller supplies the tree of these bytes and kind.
func (w *Workspace) OpenParsed(name string, content []byte, version int, kind source.Kind,
	root *ast.RootNamespace, parseDiags, parseWarnings []parser.Diagnostic) {
	w.OpenParsedAll([]Parsed{{Name: name, Content: content, Version: version, Kind: kind,
		Root: root, ParseDiags: parseDiags, ParseWarnings: parseWarnings}})
}

// OpenParsedAll is OpenParsed over the documents as one batch: added to the index
// in order, wildcard imports expanded once. Same result as opening them one by one.
func (w *Workspace) OpenParsedAll(parsed []Parsed) {
	if len(parsed) == 0 {
		return
	}
	docs, kinds := make([]*Document, len(parsed)), make([]source.Kind, len(parsed))
	for i, in := range parsed {
		root, parseDiags, parseWarnings, kind := in.Root, in.ParseDiags, in.ParseWarnings, in.Kind
		if root == nil {
			// No tree to install: parse the text rather than index an empty scope.
			sf := newDocumentSource(in.Name, in.Content, kind)
			p := parser.New(sf)
			root, parseDiags, parseWarnings, kind = p.ParseFile(), p.Diagnostics, p.Warnings, sf.Kind()
		}
		docs[i], kinds[i] = newParsedDocument(in.Name, in.Content, in.Version, kind, root, parseDiags, parseWarnings), kind
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	names := make([]string, len(docs))
	for i, doc := range docs {
		names[i] = doc.Name
		w.open[doc.Name] = true
		w.kinds[doc.Name] = kinds[i]
		w.docs[doc.Name] = doc
		w.changes[doc.Name]++
		w.installLocked(doc)
	}
	w.index.ExpandWildcardImports()
	w.invalidateLocked(names...)
}

// SetOnDisk records a copy of the bytes a file holds on disk. If the document is
// not open, it becomes the active content and the document is reindexed.
func (w *Workspace) SetOnDisk(name string, content []byte) {
	content = bytes.Clone(content)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.onDisk[name] = content
	if !w.open[name] {
		w.holdOnDiskLocked(name, content)
	}
}

// OnDisk returns a copy of the bytes last recorded as name's file on disk, and
// whether any were.
func (w *Workspace) OnDisk(name string) ([]byte, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	content, ok := w.onDisk[name]
	return bytes.Clone(content), ok
}

// HoldsOnDisk reports whether bytes are recorded as name's file on disk.
func (w *Workspace) HoldsOnDisk(name string) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	_, ok := w.onDisk[name]
	return ok
}

// OnDiskEquals reports whether content is the bytes recorded as name's file on
// disk, comparing in place; false when none are recorded.
func (w *Workspace) OnDiskEquals(name string, content []byte) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	held, ok := w.onDisk[name]
	return ok && bytes.Equal(held, content)
}

// DeleteOnDisk forgets the on-disk bytes recorded for name. An open document
// keeps its authoritative buffer; a closed one leaves the document set.
func (w *Workspace) DeleteOnDisk(name string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.onDisk, name)
	if !w.open[name] {
		w.removeLocked(name)
	}
}

// IsOpen reports whether name has an authoritative open buffer.
func (w *Workspace) IsOpen(name string) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.open[name]
}

// OpenNames returns a snapshot of the names with an open buffer.
func (w *Workspace) OpenNames() []string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	names := make([]string, 0, len(w.open))
	for name := range w.open {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Close drops the open buffer for name; the document reverts to on-disk content
// if any, otherwise it is removed. A document whose buffer holds what the file
// does is demoted to its interface record where one is to be had (see
// demoteLocked), releasing its tree.
func (w *Workspace) Close(name string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.open, name)
	delete(w.kinds, name)
	disk, ok := w.onDisk[name]
	if !ok {
		w.removeLocked(name)
		return
	}
	if doc := w.docs[name]; doc != nil && bytes.Equal(doc.Content, disk) && w.demoteLocked(name, doc) {
		return
	}
	w.holdOnDiskLocked(name, disk)
}

// Remove deletes the document entirely (open buffer, on-disk cache, and index).
func (w *Workspace) Remove(name string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.open, name)
	delete(w.kinds, name)
	delete(w.onDisk, name)
	w.removeLocked(name)
}

// reindexLocked reparses name and incrementally updates the global index.
// Caller must hold the write lock.
func (w *Workspace) reindexLocked(name string, content []byte, version int) {
	kind := w.kinds[name]
	if held := w.docs[name]; held != nil && kind == source.KindUnknown {
		kind = held.Kind()
	}
	doc := newDocument(name, content, version, kind)
	w.docs[name] = doc
	w.changes[name]++
	w.installLocked(doc)
	w.index.ExpandWildcardImports()
	w.invalidateLocked(name)
}

// installLocked indexes doc over its built scope, displacing the bundled library
// file of its name and standing in for the one it is a version of; the caller
// expands wildcard imports once its documents are in. Caller holds the write lock.
func (w *Workspace) installLocked(doc *Document) {
	w.displaceLocked(doc.Name)
	w.index.AddDocumentScopeWithKind(doc.Name, doc.AST, doc.Scope, doc.Kind()) // removes stale entries first
	w.standInLocked(doc.Name, doc)
}

// removeLocked drops name from the document set and index. Caller holds the lock.
func (w *Workspace) removeLocked(name string) {
	delete(w.docs, name)
	delete(w.stamps, name)
	delete(w.alone, name)
	if w.batches > 0 {
		w.changes[name]++
		w.removed[name] = struct{}{}
	} else {
		delete(w.changes, name)
	}
	w.index.RemoveDocument(name)
	w.releaseStandInLocked(name)
	w.restoreLocked(name)
	w.invalidateLocked(name)
}

// invalidateLocked drops what the replacement of names made stale: the resolver
// and model entries they and their dependents own, transitively, with their
// diagnostics and reverse references, and every batch-computed diagnostic.
// Caller holds the write lock.
func (w *Workspace) invalidateLocked(names ...string) {
	w.dropBatchedLocked(names)
	if w.resolver == nil {
		w.invalidateAllLocked()
		return
	}
	w.generation++
	ch := w.index.TakeChanges()
	if ch.Docs == nil {
		ch.Docs = map[string]bool{}
	}
	if ch.Names == nil {
		ch.Names = map[string]bool{}
	}
	for _, name := range names {
		ch.Docs[name] = true
		delete(w.diagCache, name)
		w.refs.drop(name)
	}
	dropped := w.resolver.Invalidate(ch)
	// The gathers the drop took are replayed by the next read that needs them
	// (settleGathersLocked), not inside the edit.
	if w.regatherPending == nil {
		w.regatherPending = map[string]bool{}
	}
	for doc := range ch.Docs {
		w.regatherPending[doc] = true
	}
	for _, doc := range dropped {
		delete(w.diagCache, doc)
		w.refs.drop(doc)
		if gathered, ok := resolve.GatheredDoc(doc); ok {
			w.regatherPending[gathered] = true
		}
	}
	w.hydrateStaleLocked(ch)
}

// settleGathersLocked runs the regather cascade the invalidations queued: what
// a regathered union now says differently drops the judgments that read it,
// until nothing more moves. Caller holds the write lock.
func (w *Workspace) settleGathersLocked() {
	if w.settling || w.resolver == nil || len(w.regatherPending) == 0 {
		return
	}
	w.settling = true
	defer func() { w.settling = false }()
	regather := w.regatherPending
	w.regatherPending = nil
	for len(regather) > 0 {
		changed := w.gathers.Regather(w.contextLocked(), regather)
		if len(changed) == 0 {
			return
		}
		names := make(map[string]bool, len(changed))
		for _, n := range changed {
			names[n] = true
		}
		ch := symbols.Changes{Names: names}
		dropped := w.resolver.Invalidate(ch)
		regather = map[string]bool{}
		for _, doc := range dropped {
			delete(w.diagCache, doc)
			w.refs.drop(doc)
			if gathered, ok := resolve.GatheredDoc(doc); ok {
				regather[gathered] = true
			}
		}
		w.hydrateStaleLocked(ch)
		for doc := range w.regatherPending {
			regather[doc] = true
		}
		w.regatherPending = nil
	}
}

// dropBatchedLocked forgets the diagnostics batches computed: all but changed are analyzed alone
// from here on, changed by a batch again. Caller holds the write lock.
func (w *Workspace) dropBatchedLocked(changed []string) {
	for _, name := range changed {
		delete(w.alone, name)
	}
	for name := range w.batched {
		delete(w.diagCache, name)
		if !slices.Contains(changed, name) {
			w.alone[name] = true
		}
	}
	w.batched = map[string]*resolve.Reads{}
}

// contextLocked is a pass context over the workspace's shared semantic state,
// for work done between analyses. Caller holds the write lock.
func (w *Workspace) contextLocked() *passes.Context {
	ctx := passes.NewContextWithOptions("", source.KindSysML, w.index, nil, w.analysis)
	w.sharedLocked().Share(ctx)
	return ctx
}

// batchContextLocked is contextLocked sharing the gathers of batch's workers
// instead of the workspace's, for reading back what its analyses read. Caller
// holds the write lock.
func (w *Workspace) batchContextLocked(batch *passes.Batch) *passes.Context {
	ctx := passes.NewContextWithOptions("", source.KindSysML, w.index, nil, w.analysis)
	resolver, sem := w.semanticsLocked()
	passes.Shared{Resolver: resolver, Model: sem, Gathers: batch.Gathers}.Share(ctx)
	return ctx
}

// invalidateAllLocked drops every cached answer, for a change that moves them
// all: the conformance mode. Caller holds the write lock.
func (w *Workspace) invalidateAllLocked() {
	w.diagCache = map[string][]diag.Diagnostic{}
	w.batched = map[string]*resolve.Reads{}
	w.refs = nil
	w.regatherPending = nil
	w.generation++
	if w.resolver != nil {
		w.resolver.InvalidateAll()
		w.gathers.Reset()
	}
	w.index.TakeChanges()
}

// Diagnostics returns the analysis diagnostics for name, computing them lazily
// (and caching) on first request after a change. Returns nil for unknown docs.
func (w *Workspace) Diagnostics(name string) []diag.Diagnostic {
	w.mu.Lock()
	defer w.mu.Unlock()
	doc := w.docs[name]
	if doc == nil {
		return nil
	}
	return passes.WithoutLints(w.diagnosticsLocked(name, doc), w.disabledLints, w.enabledLints)
}

// UnfilteredDiagnostics is Diagnostics with every lint finding kept, for a
// reader applying a lint selection of its own (passes.WithoutLints).
func (w *Workspace) UnfilteredDiagnostics(name string) []diag.Diagnostic {
	w.mu.Lock()
	defer w.mu.Unlock()
	doc := w.docs[name]
	if doc == nil {
		return nil
	}
	return w.diagnosticsLocked(name, doc)
}

// AnalyzedContent returns a document's diagnostics together with the content
// they were computed against, so an edit cannot split the two. Reports whether
// the document exists.
func (w *Workspace) AnalyzedContent(name string) ([]byte, []diag.Diagnostic, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	doc := w.docs[name]
	if doc == nil {
		return nil, nil, false
	}
	return doc.Content, passes.WithoutLints(w.diagnosticsLocked(name, doc), w.disabledLints, w.enabledLints), true
}

// diagnosticsLocked analyzes doc, caching the result. Caller holds the lock.
func (w *Workspace) diagnosticsLocked(name string, doc *Document) []diag.Diagnostic {
	if doc.Recorded() {
		return doc.recorded.diagnostics
	}
	for {
		w.settleGathersLocked()
		if cached, ok := w.diagCache[name]; ok {
			return cached
		}
		diags, _, trees := w.analyze(name, doc, nil)
		// What the analysis read of a record's missing tree is short: analyze over the trees.
		if trees && w.hydrateAllLocked() {
			continue
		}
		w.diagCache[name] = diags
		w.stampLocked(name)
		return diags
	}
}

// stampLocked gives name's fresh analysis a number of its own. Caller holds the write lock.
func (w *Workspace) stampLocked(name string) {
	w.analyses++
	w.stamps[name] = w.analyses
}

// AnalysisStamp numbers name's current analysis: it changes exactly when the
// document is analyzed afresh, which happens only after an edit dropped what
// the previous analysis read (the document's own text, a name it resolved, a
// gather it took part in). Two reads of one stamp therefore saw one analysis,
// over the same inputs. Zero for a document not analyzed since it was opened
// or last changed.
func (w *Workspace) AnalysisStamp(name string) uint64 {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if _, analyzed := w.diagCache[name]; !analyzed {
		return 0
	}
	return w.stamps[name]
}

// analyze runs the passes over doc: in the workspace's shared context without a
// batch, else in a context of its own, reading the index, the analysis options
// and the batch only, so documents can be analyzed at once; the reads returned
// are that context's (the shared one's are the resolver's, see ReadsOf).
func (w *Workspace) analyze(name string, doc *Document, batch *passes.Batch) (diags []diag.Diagnostic, reads *resolve.Reads, trees bool) {
	parseDiags := parser.AsDiagnostics(doc.ParseDiagnostics, doc.ParseWarnings)
	if batch != nil {
		return passes.AnalyzeInBatch(name, doc.Kind(), doc.AST, parseDiags, w.index, w.analysis, batch)
	}
	diags, trees = passes.AnalyzeShared(name, doc.Kind(), doc.AST, parseDiags, w.analysis, w.sharedLocked())
	return diags, nil, trees
}

// LookupQualified resolves a fully-qualified name against the global index under
// the read lock and returns a copy of the matching symbols, so callers never
// touch the shared index concurrently with a reindex. This is the safe read path
// for consumers (LSP/REPL); the raw index is intentionally not exposed.
func (w *Workspace) LookupQualified(fqn string) []*symbols.Symbol {
	w.mu.RLock()
	defer w.mu.RUnlock()
	syms := w.index.LookupQualified(fqn)
	if len(syms) == 0 {
		return nil
	}
	out := make([]*symbols.Symbol, len(syms))
	copy(out, syms)
	return out
}

// StateGraph lowers the state machine sym declares through the workspace's
// shared resolver, so library-typed members the lowering reads — StateMachines
// metadata among them — resolve as the runtime's lowering resolves them.
func (w *Workspace) StateGraph(sym *symbols.Symbol) (*lower.StateGraph, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	scope := sym.Scope
	if scope == nil {
		scope = sym.OwnerScope
	}
	var graph *lower.StateGraph
	var err error
	w.queryLocked("", func(resolver *resolve.Resolver, _ *semantics.Model) {
		graph, err = lower.ToStateGraphWithEndpoints(sym.Decl, scope, lower.NewLibraryStateTypes(resolver))
	})
	return graph, err
}

// ActionGraph lowers the action sym declares through the workspace's shared
// resolver, so the metadata the lowering reads — a succession's Probability —
// resolves as the runtime's lowering resolves it.
func (w *Workspace) ActionGraph(sym *symbols.Symbol) (*lower.ActionGraph, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	scope := sym.Scope
	if scope == nil {
		scope = sym.OwnerScope
	}
	var graph *lower.ActionGraph
	var err error
	w.queryLocked("", func(resolver *resolve.Resolver, _ *semantics.Model) {
		graph, err = lower.ToActionGraphWith(sym.Decl, scope, resolver)
	})
	return graph, err
}

// TopLevelSymbols returns the symbols declared at the root of the index as seen
// from the document named doc: the standard library's top-level packages and
// every document's top-level declarations. This is the read path for completion,
// which offers library names that no open document declares.
func (w *Workspace) TopLevelSymbols(doc string) []*symbols.Symbol {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []*symbols.Symbol
	w.queryLocked(doc, func(resolver *resolve.Resolver, _ *semantics.Model) {
		out = resolver.AdmittedTopLevel(doc, w.index.TopLevelBindings(doc))
	})
	return out
}

// MembersOnPath returns the members visible on the element that path names from
// scope — the members of a usage's type included, since typing is a
// generalization edge — so that completion after `v.` offers what `v` has.
// Segments after the first are looked up as members of the previous one; an
// unresolved segment yields no members. A chained path (`v.`) offers each feature as the chain
// reads it and none the chain refuses.
func (w *Workspace) MembersOnPath(scope *symbols.Scope, path []string, chained bool) []*symbols.Symbol {
	if scope == nil || len(path) == 0 {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []*symbols.Symbol
	w.queryLocked(symbols.DocNameOf(scope), func(resolver *resolve.Resolver, sem *semantics.Model) {
		sym, ok := resolver.ResolveName(scope, path[0], nil)
		if !ok || sym == nil {
			return
		}
		for _, seg := range path[1:] {
			next, ok := sem.LookupMember(sym, seg)
			if !ok && chained {
				next, ok = resolver.ChainMember(sym, seg)
			}
			if sym = next; !ok || sym == nil {
				return
			}
		}
		if target, ok := resolver.ResolveAliasTarget(sym); ok {
			sym = target
		}
		out = w.memberSymbolsLocked(resolver, sem, scope, sym)
		if chained {
			out = chainReadMembers(resolver, sem, sym, out)
		}
	})
	return out
}

// chainReadMembers replaces the features among members, and those sym's generals hold, by what a
// chain reads off sym under each one's name, dropping a name the chain does not resolve.
func chainReadMembers(resolver *resolve.Resolver, sem *semantics.Model, sym *symbols.Symbol, members []*symbols.Symbol) []*symbols.Symbol {
	// A member sym's namespace holds stays unless a general declares it and the chain refuses its name.
	inherited := map[*symbols.Symbol]bool{}
	var out []*symbols.Symbol
	judged := map[string]bool{}
	for _, general := range resolver.GeneralsClosure(sym) {
		for _, candidate := range sem.MembersOf(general) {
			if !candidate.IsFeature() {
				continue
			}
			inherited[candidate] = true
			// A feature its owner's notation implies is read by the name it derives (KerML 8.3.3.3.4).
			name := sem.EffectiveNameOf(candidate)
			if judged[name] {
				continue
			}
			judged[name] = true
			if read, ok := resolver.ChainMember(sym, name); ok && read != nil && !slices.Contains(out, read) {
				out = append(out, read)
			}
		}
	}
	for _, member := range members {
		if !inherited[member] && !slices.Contains(out, member) {
			out = append(out, member)
		}
	}
	return out
}

// MembersOf returns the members visible on sym as seen from scope, inherited ones included.
func (w *Workspace) MembersOf(scope *symbols.Scope, sym *symbols.Symbol) []*symbols.Symbol {
	if scope == nil || sym == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []*symbols.Symbol
	w.queryLocked(symbols.DocNameOf(scope), func(resolver *resolve.Resolver, sem *semantics.Model) {
		out = w.memberSymbolsLocked(resolver, sem, scope, sym)
	})
	return out
}

// AliasTarget returns the element sym names when it is an alias, else sym.
func (w *Workspace) AliasTarget(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil || sym.Kind != symbols.SymbolAlias {
		return sym
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	out := sym
	w.queryLocked(sym.DocName, func(resolver *resolve.Resolver, _ *semantics.Model) {
		if target, ok := resolver.ResolveAliasTarget(sym); ok && target != nil {
			out = target
		}
	})
	return out
}

// ImportedInto returns the elements the imports written in scope bring into it, each under its name.
func (w *Workspace) ImportedInto(scope *symbols.Scope) []*symbols.Symbol {
	if scope == nil || len(scope.Imports()) == 0 {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []*symbols.Symbol
	w.queryLocked(symbols.DocNameOf(scope), func(resolver *resolve.Resolver, _ *semantics.Model) {
		for _, imp := range scope.Imports() {
			out = append(out, resolver.ImportedElements(scope, imp)...)
		}
	})
	return out
}

// SpecializationSite is where a usage writes the target of a subsetting or redefinition.
type SpecializationSite struct {
	// Scope is the scope the target is written in, and Owner the type the usage is declared in.
	Scope *symbols.Scope
	Owner *symbols.Symbol
	// Declaring is the usage writing the target, nil when it declares no name.
	Declaring *symbols.Symbol
	// Redefining has the usage redefine the target rather than subset it.
	Redefining bool
	// Chained has the target end a feature chain, by which a subsetting reaches what Declaring
	// does not access itself.
	Chained bool
	// Qualified has the target follow a qualifier.
	Qualified bool
	// At is the offset of the target Declaring writes, the one being replaced.
	At int
}

// SpecializableBy keeps of features, each visible from the site's scope, those its usage may subset
// or, redefining, redefine in its owner with no error; what is no feature is kept.
func (w *Workspace) SpecializableBy(site SpecializationSite, features []*symbols.Symbol) []*symbols.Symbol {
	if site.Scope == nil {
		return features
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []*symbols.Symbol
	w.queryLocked(symbols.DocNameOf(site.Scope), func(resolver *resolve.Resolver, sem *semantics.Model) {
		targets := passes.NewUsageTargets(sem, w.index, resolver, site.Declaring, site.At)
		for _, named := range features {
			if site.takes(resolver, sem, targets, named) {
				out = append(out, named)
			}
		}
	})
	return out
}

// takes reports whether the site's usage may name named as its target with no error.
func (site SpecializationSite) takes(resolver *resolve.Resolver, sem *semantics.Model, targets *passes.UsageTargets, named *symbols.Symbol) bool {
	// An alias is judged as the element it names.
	feature := named
	if target, ok := resolver.ResolveAliasTarget(named); ok && target != named {
		feature = target
		if !target.IsFeature() && target.Kind != symbols.SymbolPackage && target.Kind != symbols.SymbolNamespace {
			return false
		}
	}
	if !feature.IsFeature() {
		return true
	}
	return site.takesFeature(resolver, sem, targets, feature, named.Name)
}

// takesFeature is takes for a feature, written by name.
func (site SpecializationSite) takesFeature(resolver *resolve.Resolver, sem *semantics.Model, targets *passes.UsageTargets, feature *symbols.Symbol, name string) bool {
	owner, declaring, redefining, chained := site.Owner, site.Declaring, site.Redefining, site.Chained
	// A redefinition names a member of its owner's supertypes, which no chain from the owner's own feature reaches.
	if chained && redefining {
		return false
	}
	// A feature the usage cannot access, or a constant one a varying usage names, is refused (KerML 8.3.3.3.9, 8.3.3.3.10).
	if declaring != nil && feature != declaring &&
		(!chained && !sem.CanAccess(declaring, feature) || !sem.KeepsConstancyNaming(declaring, feature, targets.Unwritten())) {
		return false
	}
	if !targets.Takes(feature, redefining) || redefining && !site.redefines(sem, feature) {
		return false
	}
	// Strict conformance has a redefinition name a member of its declaring type.
	return !redefining || chained ||
		!passes.RedefinitionResolvesToNothing(sem, resolver, redefinitionOwner(sem, owner, declaring), declaring, feature, name, site.Qualified)
}

// redefines reports whether the site's usage may redefine feature: it restates its direction,
// redefines an end as one, and is featured by another type.
func (site SpecializationSite) redefines(sem *semantics.Model, feature *symbols.Symbol) bool {
	owner, declaring := site.Owner, site.Declaring
	if !sem.RestatesDirection(owner, declaring, feature) || passes.EndRedefinedByNone(sem, owner, declaring, feature) {
		return false
	}
	return declaring == nil || sem.OwningType(feature) != sem.OwningType(declaring) &&
		sem.RedefinitionFeaturingTypesDiffer(declaring, feature)
}

// redefinitionOwner is the type that declares declaring, owner when it is not declared yet.
func redefinitionOwner(sem *semantics.Model, owner, declaring *symbols.Symbol) *symbols.Symbol {
	if declaring == nil {
		return owner
	}
	if typ := sem.OwningType(declaring); typ != nil {
		return typ
	}
	if declaring.OwnerScope != nil && declaring.OwnerScope.Owner() != nil {
		return declaring.OwnerScope.Owner()
	}
	return owner
}

// MembersOfSpecializable returns what declaring, being written in sym, may name from scope as what it
// redefines (a member of one of sym's supertypes, KerML 8.3.3.3.6) or else subsets (one sym has, declaring apart).
func (w *Workspace) MembersOfSpecializable(scope *symbols.Scope, sym, declaring *symbols.Symbol, redefining bool) []*symbols.Symbol {
	if scope == nil || sym == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []*symbols.Symbol
	w.queryLocked(symbols.DocNameOf(scope), func(resolver *resolve.Resolver, sem *semantics.Model) {
		if !redefining {
			out = w.withIndexedMembersLocked(resolver, scope, sym, sem.MembersOfSubsettable(sym, declaring))
			return
		}
		generals := sem.DirectSupertypes(sym)
		// The feature sym references passes its features on as a supertype does (KerML 8.3.3.3.9).
		if ref := sem.ReferencedFeature(sym); ref != nil {
			generals = append(slices.Clip(generals), ref)
		}
		for _, general := range generals {
			for _, member := range w.memberSymbolsLocked(resolver, sem, scope, general) {
				if sem.RedefinableIn(sym, declaring, member) {
					out = append(out, member)
				}
			}
		}
	})
	return out
}

// NameOf is the name sym is a member under: the declared one, or the one a feature
// declaring no name takes from the feature it redefines (KerML 8.3.3.3.4).
func (w *Workspace) NameOf(sym *symbols.Symbol) string {
	if sym == nil {
		return ""
	}
	if name := symbols.MemberName(sym); name != "" {
		return name
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var name string
	w.queryLocked(sym.DocName, func(_ *resolve.Resolver, sem *semantics.Model) {
		name = sem.EffectiveNameOf(sym)
	})
	return name
}

// ShortNameOf is the short name sym is referable by: the declared one, or the
// one a feature declaring no name takes from its naming feature.
func (w *Workspace) ShortNameOf(sym *symbols.Symbol) string {
	if sym == nil || sym.ShortName != "" {
		return symbolShortName(sym)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var short string
	w.queryLocked(sym.DocName, func(_ *resolve.Resolver, sem *semantics.Model) {
		short = sem.EffectiveShortNameOf(sym)
	})
	return short
}

func symbolShortName(sym *symbols.Symbol) string {
	if sym == nil {
		return ""
	}
	return sym.ShortName
}

// memberSymbolsLocked returns the members visible on sym as seen from scope.
// Callers hold the read lock.
func (w *Workspace) memberSymbolsLocked(resolver *resolve.Resolver, sem *semantics.Model,
	scope *symbols.Scope, sym *symbols.Symbol) []*symbols.Symbol {
	return w.withIndexedMembersLocked(resolver, scope, sym, slices.Clone(sem.MembersOf(sym)))
}

// withIndexedMembersLocked adds to members what sym has that its scope does not hold.
func (w *Workspace) withIndexedMembersLocked(resolver *resolve.Resolver, scope *symbols.Scope,
	sym *symbols.Symbol, members []*symbols.Symbol) []*symbols.Symbol {
	// A cached library symbol has no scope, and a package's own scope does not
	// hold what its imports brought in; both are reachable through the index,
	// as seen from the namespace the completion is requested in so that another
	// namespace's private imports stay hidden. An element the namespace's
	// filters reject is no member of it, so it is not offered either.
	if fqn := w.index.GetFQN(sym); fqn != "" {
		from := resolver.ReferringNamespaceFQN(scope)
		// What only the library's package of a loaded root's name imports is no member of that root.
		children := w.index.WithoutLibraryImportedChildren(sym, fqn, w.index.LookupDirectChildrenFrom(fqn, from))
		for _, child := range resolver.AdmittedChildrenOf(scope, fqn, children) {
			for _, read := range w.readBelow(resolver, scope, sym, child) {
				if !slices.Contains(members, read) {
					members = append(members, read)
				}
			}
		}
		// Where a filter decides an import's target the index registers no child,
		// and name lookup tells what each name it may bring is read as.
		for _, left := range resolver.LeftToLookupIn(scope, sym) {
			if !slices.Contains(members, left) {
				members = append(members, left)
			}
		}
	}
	// A feature `featured by` a type sym conforms to, visible in scope through an
	// import (StateActivity::isActive), is read as sym's member, so it is offered.
	return append(members, resolver.FeaturedMembersOf(scope, sym)...)
}

// readBelow returns what child's name reads as below sym: child, unless it is a library's member
// and sym a model namespace of the library's name, then the members sym has under that name.
func (w *Workspace) readBelow(resolver *resolve.Resolver, scope *symbols.Scope, sym, child *symbols.Symbol) []*symbols.Symbol {
	if w.index.IsLibraryDocument(sym.DocName) || !w.index.IsLibraryDocument(child.DocName) {
		return []*symbols.Symbol{child}
	}
	return resolver.MembersNamedIn(scope, sym, symbols.LastSegment(child.Name))
}

// semanticsLocked is the workspace's resolver with its model and argument typer, made
// on first use and kept for its life; it tracks per document what each entry read.
func (w *Workspace) semanticsLocked() (*resolve.Resolver, *semantics.Model) {
	w.ensureSemanticsLocked()
	w.settleGathersLocked()
	return w.resolver, w.model
}

// ensureSemanticsLocked makes the resolver and gathers a workspace owns on
// first semantic use, without settling gathers. Caller holds the write lock.
func (w *Workspace) ensureSemanticsLocked() *resolve.Resolver {
	if w.resolver == nil {
		resolver, sem := w.resolverOver(w.index)
		resolver.Track()
		w.resolver, w.model, w.gathers = resolver, sem, passes.NewGathers()
	}
	return w.resolver
}

// RestoreSharedFacts rebuilds the audit unions and model gathers a recorded
// analysis read, so a regather can invalidate readers of a fact that moved.
func (w *Workspace) RestoreSharedFacts(names []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	ctx := w.contextLocked()
	for _, name := range names {
		passes.Contributors(ctx, name)
	}
}

// RestoreAnalyzed installs a recorded analysis over the document's current tree:
// no passes run, and later index changes drop it by what the passes read.
func (w *Workspace) RestoreAnalyzed(name string, diagnostics []diag.Diagnostic, reads *resolve.Reads) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	doc := w.docs[name]
	if doc == nil || doc.Recorded() || len(doc.ParseDiagnostics) > 0 || reads == nil {
		return false
	}
	w.diagCache[name] = diagnostics
	if resolver := w.ensureSemanticsLocked(); !resolver.RestoreReads(name, *reads) {
		delete(w.diagCache, name)
		return false
	}
	w.stampLocked(name)
	return true
}

// sharedLocked is the workspace's semantic state as a pass context shares it.
// Caller holds the lock.
func (w *Workspace) sharedLocked() passes.Shared {
	resolver, sem := w.semanticsLocked()
	return passes.Shared{Resolver: resolver, Model: sem, Gathers: w.gathers, Source: w.sourceText()}
}

// resolverOver is a fresh resolver over idx with a semantic model attached: for
// the library alone, an edit's temporary index, or a read mid-way through an edit.
func (w *Workspace) resolverOver(idx *symbols.Index) (*resolve.Resolver, *semantics.Model) {
	resolver := resolve.New(idx)
	sem := passes.NewTypedModel(resolver)
	resolver.SetModel(sem)
	sem.SetSourceText(w.sourceText())
	return resolver, sem
}

// queryLocked runs f, a query made from doc ("" for none), over the workspace's
// resolver and model: quietly, so a failure it meets is still reported when doc
// is analyzed, and owned by doc, so doc's change drops what it memoized. Caller
// holds the write lock.
func (w *Workspace) queryLocked(doc string, f func(*resolve.Resolver, *semantics.Model)) {
	resolver, sem := w.semanticsLocked()
	resolver.Query(doc, func() { f(resolver, sem) })
}

// Document returns the current parsed document for name, or nil. The document is
// a snapshot: an update installs a new one, so it stays consistent after the lock.
func (w *Workspace) Document(name string) *Document {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.docs[name]
}

// DocumentNames returns a snapshot of the names of all known documents, sorted.
func (w *Workspace) DocumentNames() []string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	names := make([]string, 0, len(w.docs))
	for name := range w.docs {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// IsLibraryDocument reports whether name is a bundled library file, as opposed
// to a document of the workspace's own — a version of a library file included,
// whatever its mark in the index.
func (w *Workspace) IsLibraryDocument(name string) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	_, ok := w.libraryNameLocked(name)
	return ok
}

// libraryNameLocked is the index's name for the bundled library file name
// denotes, accepting the forward-slash form a URI carries where the source
// listed the file with the OS separator. A file the workspace holds is its own,
// and a bundled file a version displaced is still the library's. Caller holds
// the lock.
func (w *Workspace) libraryNameLocked(name string) (string, bool) {
	if w.docs[name] != nil {
		return "", false
	}
	if w.bundledLocked(name) {
		return name, true
	}
	if alt := filepath.FromSlash(name); alt != name && w.docs[alt] == nil && w.bundledLocked(alt) {
		return alt, true
	}
	return "", false
}

// bundledLocked reports whether name is a bundled library document: one the
// index marks, or one of the workspace's library a document displaced. Caller holds the lock.
func (w *Workspace) bundledLocked(name string) bool {
	if w.index.IsLibraryDocument(name) {
		return true
	}
	_, ok := w.library[name]
	return ok
}

// LibraryNames returns the relative paths of the bundled library files the
// workspace can serve through LibraryDocument, sorted; nil without a source.
func (w *Workspace) LibraryNames() []string {
	if w.libSource == nil {
		return nil
	}
	return w.libSource.List()
}

// LibraryDocument returns the parsed text of the named bundled library file,
// read from the source the index was built from, so its spans are the ones the
// index's symbols carry. It is nil for a name that is no library document and
// when the workspace has no library source. Library documents are read-only:
// they are never added to the index, which holds them already.
func (w *Workspace) LibraryDocument(name string) *Document {
	w.mu.RLock()
	name, isLibrary := w.libraryNameLocked(name)
	doc, cached := w.libDocs[name]
	w.mu.RUnlock()
	if !isLibrary {
		return nil
	}
	if cached {
		return doc
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	// The workspace may have taken the name between the locks; libraryDocumentLocked
	// reads the cache again for a document another reader loaded meanwhile.
	if name, isLibrary = w.libraryNameLocked(name); !isLibrary {
		return nil
	}
	return w.libraryDocumentLocked(name)
}

// ResolveQualifiedInDoc resolves a qualified name against the given scope using
// the workspace's symbol index. Used by the LSP layer for go-to-definition.
func (w *Workspace) ResolveQualifiedInDoc(name string, scope *symbols.Scope, qn *ast.QualifiedName) (*symbols.Symbol, bool) {
	return w.ResolveReferenceInDoc(name, resolve.Reference{Scope: scope, QN: qn})
}

// ReadQualifiedInDoc resolves qn as if it were written in scope. The answer is
// kept by scope and node, so a caller asking again passes the same node.
func (w *Workspace) ReadQualifiedInDoc(name string, scope *symbols.Scope, qn *ast.QualifiedName) (sym *symbols.Symbol, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.queryLocked(name, func(resolver *resolve.Resolver, _ *semantics.Model) {
		sym, ok = resolver.ReadQualified(scope, qn).Symbol()
	})
	return sym, ok
}

// ResolveReferenceInDoc resolves one name occurrence, which may be the target of
// a reference subsetting or a feature chain's member segment (see
// resolve.Reference).
func (w *Workspace) ResolveReferenceInDoc(name string, ref resolve.Reference) (*symbols.Symbol, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var sym *symbols.Symbol
	var ok bool
	w.queryLocked(name, func(resolver *resolve.Resolver, sem *semantics.Model) {
		sym, ok = resolver.ResolveReference(ref)
		if sel := invocationSelection(resolver, sem, ref); sel != nil {
			sym = calledDeclaration(sel, sym)
			ok = sym != nil
		}
	})
	return sym, ok
}

// AmbiguousInvocationInDoc returns the equally specific overloads an invocation's
// arguments leave tied, when ref is the name it calls; nil for any other reference
// and for a call that selects one declaration.
func (w *Workspace) AmbiguousInvocationInDoc(name string, ref resolve.Reference) []*symbols.Symbol {
	w.mu.Lock()
	defer w.mu.Unlock()
	var tied []*symbols.Symbol
	w.queryLocked(name, func(resolver *resolve.Resolver, sem *semantics.Model) {
		if sel := invocationSelection(resolver, sem, ref); sel != nil && sel.Ambiguous {
			tied = sel.Tied
		}
	})
	return tied
}

// invocationSelection is the overload selection for the call whose name ref is,
// nil for a reference that names no call.
func invocationSelection(resolver *resolve.Resolver, sem *semantics.Model, ref resolve.Reference) *semantics.InvocationSelection {
	if ref.Invocation == nil {
		return nil
	}
	return passes.SelectInvocation(resolver, sem, ref.Scope, ref.Invocation, semantics.CallSite(ref))
}

// calledDeclaration is what a call's name denotes once its arguments are read: the
// overload they select, nothing when several tie, else the name-only resolution.
func calledDeclaration(sel *semantics.InvocationSelection, nameOnly *symbols.Symbol) *symbols.Symbol {
	switch {
	case sel == nil:
		return nameOnly
	case sel.Ambiguous:
		return nil
	case sel.Selected != nil:
		return sel.Selected
	}
	return nameOnly
}

// ResolveQualifiedSegmentsInDoc resolves a qualified name and returns the symbol
// each of its segments denotes, so `A::B::C` yields the symbols for A, B and C.
// Entries are nil where a segment did not resolve. Used by rename, which must
// edit a name wherever it appears, qualifier positions included.
func (w *Workspace) ResolveQualifiedSegmentsInDoc(name string, scope *symbols.Scope, qn *ast.QualifiedName) []*symbols.Symbol {
	return w.ResolveReferenceSegmentsInDoc(name, resolve.Reference{Scope: scope, QN: qn})
}

// ResolveReferenceSegmentsInDoc is ResolveQualifiedSegmentsInDoc for one name
// occurrence (see ResolveReferenceInDoc).
func (w *Workspace) ResolveReferenceSegmentsInDoc(name string, ref resolve.Reference) []*symbols.Symbol {
	if ref.QN == nil || len(ref.QN.Parts) == 0 {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []*symbols.Symbol
	w.queryLocked(name, func(r *resolve.Resolver, sem *semantics.Model) {
		r.ResolveReference(ref)
		out = segmentElements(r, ref, invocationSelection(r, sem, ref))
	})
	return out
}

// ResolveReferenceNameSegmentsInDoc is ResolveReferenceSegmentsInDoc reporting
// what each segment's name *is* rather than the element it reaches, so a segment
// written as an alias name is the alias. Rename edits names, not elements.
func (w *Workspace) ResolveReferenceNameSegmentsInDoc(name string, ref resolve.Reference) []*symbols.Symbol {
	if ref.QN == nil || len(ref.QN.Parts) == 0 {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []*symbols.Symbol
	w.queryLocked(name, func(r *resolve.Resolver, sem *semantics.Model) {
		r.ResolveReference(ref)
		out = segmentNames(r, sem, ref, invocationSelection(r, sem, ref))
	})
	return out
}

// selectedName is the name a call's written last segment is once selected names
// the overload it runs: the first candidate alias for selected, else selected itself.
func selectedName(r *resolve.Resolver, ref resolve.Reference, selected *symbols.Symbol) *symbols.Symbol {
	for _, c := range r.InvocationCandidates(ref.Scope, ref.QN) {
		if target, ok := r.ResolveAliasTarget(c); ok && target == selected {
			return c
		}
	}
	return selected
}
