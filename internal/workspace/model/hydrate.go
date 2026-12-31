package model

import (
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// Hydrate parses the named recorded document and holds it loaded: its record
// symbols are replaced by tree-backed ones, and its dependents are invalidated
// as by an edit. A loaded document is left as it is; ErrNoDocument names one
// the workspace does not hold.
func (w *Workspace) Hydrate(name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	doc := w.docs[name]
	if doc == nil {
		return fmt.Errorf("%w: %s", ErrNoDocument, name)
	}
	if !doc.Recorded() {
		return nil
	}
	w.hydrateLocked(name)
	w.index.ExpandWildcardImports()
	w.invalidateLocked(name)
	return nil
}

// Recorded reports whether the named document is held as its interface record.
func (w *Workspace) Recorded(name string) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.docs[name].Recorded()
}

// hydrateLocked parses the recorded document's text and installs the tree-backed
// document in its place; the caller expands wildcard imports and invalidates.
// Caller holds the write lock.
func (w *Workspace) hydrateLocked(name string) *Document {
	held := w.docs[name]
	doc := newDocument(name, held.Content, held.Version, held.Kind())
	w.docs[name] = doc
	w.changes[name]++
	w.installLocked(doc)
	return doc
}

// HydrateAll hydrates every document held as its record, for a consumer that
// reads the trees of them all; dependents are invalidated as by an edit.
func (w *Workspace) HydrateAll() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hydrateAllLocked()
}

// hydrateAllLocked hydrates every document held as its record, for a question
// over the bodies of them all: the references written in the workspace, a
// runtime over it. Caller holds the write lock.
func (w *Workspace) hydrateAllLocked() (hydrated bool) {
	var recorded []string
	for name, doc := range w.docs {
		if doc.Recorded() {
			recorded = append(recorded, name)
		}
	}
	if len(recorded) == 0 {
		return false
	}
	slices.Sort(recorded)
	parsed := make([]*Document, len(recorded))
	ParallelFor(w.workers, len(recorded), func(i int) {
		held := w.docs[recorded[i]]
		parsed[i] = newDocument(held.Name, held.Content, held.Version, held.Kind())
	})
	for i, name := range recorded {
		w.docs[name] = parsed[i]
		w.changes[name]++
		w.installLocked(parsed[i])
	}
	w.index.ExpandWildcardImports()
	w.invalidateLocked(recorded...)
	return true
}

// hydrateStaleLocked hydrates every recorded document whose recording analysis
// read something ch moved and is no longer answered as it was: the record's
// diagnostics and facts followed from what was read, as a live frame's memo
// does, and go the same way. A read the same documents, unchanged, still answer
// — one moved by a hydration, say — leaves the record holding. The hydrations
// are a change of their own, invalidated in turn. Caller holds the write lock.
func (w *Workspace) hydrateStaleLocked(ch symbols.Changes) {
	var stale []string
	var src *libs.Sources
	for name, doc := range w.docs {
		if !doc.Recorded() || ch.Docs[name] || !doc.recorded.provenance.Reads.Stale(ch) {
			continue
		}
		if src == nil {
			sources := w.sourcesLocked()
			src = &sources
		}
		if !doc.recorded.provenance.Valid(*src) {
			stale = append(stale, name)
		}
	}
	if len(stale) == 0 {
		return
	}
	slices.Sort(stale)
	for _, name := range stale {
		w.hydrateLocked(name)
	}
	w.index.ExpandWildcardImports()
	w.invalidateLocked(stale...)
}

// demoteLocked holds the loaded document as its interface record, releasing its
// tree, when a record of its content is to be had: the record cache's, where
// its provenance holds here, else one written from the analysis the workspace
// holds. It reports false when the document stays loaded: it stands in for a
// library file, has not been analyzed, or is unrecordable. Caller holds the
// write lock.
func (w *Workspace) demoteLocked(name string, doc *Document) bool {
	if doc.Recorded() {
		return true
	}
	if w.standIns[name] != "" {
		return false
	}
	rec := w.cachedRecordLocked(name, doc.Content, doc.Kind())
	if rec == nil {
		if _, ok := w.recordKeyLocked(name, doc.Content); !ok {
			return false
		}
		if _, analyzed := w.diagCache[name]; !analyzed {
			return false
		}
		var err error
		if rec, err = w.interfaceRecordLocked(name, doc, w.sourcesLocked()); err != nil {
			return false
		}
		w.storeRecordLocked(rec, doc.Content)
	}
	scope, err := symbols.BuildRecorded(rec.Scope, rec.Name)
	if err != nil {
		return false
	}
	w.installRecordedLocked(rec, scope, doc.Content, doc.Version)
	w.index.ExpandWildcardImports()
	w.invalidateLocked(name)
	return true
}

// holdOnDiskLocked holds the closed document name with the content its file
// has: as the record cache's record of that content, where the workspace has
// one whose provenance holds once the record is among the documents held (a
// record's reads are answered by its own document too), else parsed. Caller
// holds the write lock.
func (w *Workspace) holdOnDiskLocked(name string, content []byte) {
	kind := source.KindUnknown
	if held := w.docs[name]; held != nil {
		kind = held.Kind()
	}
	if rec := w.acceptedRecordLocked(name, content, kind); rec != nil {
		if scope, err := symbols.BuildRecorded(rec.Scope, rec.Name); err == nil {
			w.installRecordedLocked(rec, scope, content, 0)
			w.index.ExpandWildcardImports()
			w.invalidateLocked(name)
			if rec.Provenance.Valid(w.sourcesLocked()) {
				return
			}
		}
	}
	w.reindexLocked(name, content, 0)
}

// acceptedRecordLocked is the record cache's record of the named content, when
// the workspace has a cache and the record answers its question; whether its
// provenance holds is the caller's to check among the documents it holds it
// with. Caller holds the write lock.
func (w *Workspace) acceptedRecordLocked(name string, content []byte, kind source.Kind) *libs.InterfaceRecord {
	if w.records == nil {
		return nil
	}
	if kind == source.KindUnknown {
		kind = source.KindOf(name)
	}
	key, ok := w.recordKeyLocked(name, content)
	if !ok {
		return nil
	}
	rec, ok := w.records.LoadInterface(key)
	if !ok || rec.Kind != kind || w.recordAcceptedLocked(rec) != nil {
		return nil
	}
	return rec
}

// cachedRecordLocked is the record cache's record of the named content, when
// the workspace has a cache, the record answers its question and its
// provenance holds among the documents held. Caller holds the write lock.
func (w *Workspace) cachedRecordLocked(name string, content []byte, kind source.Kind) *libs.InterfaceRecord {
	rec := w.acceptedRecordLocked(name, content, kind)
	if rec == nil || !rec.Provenance.Valid(w.sourcesLocked()) {
		return nil
	}
	return rec
}

// storeRecordLocked writes rec to the record cache, when the workspace has one.
// A cache that cannot be written is no cache: the record is held in memory only.
func (w *Workspace) storeRecordLocked(rec *libs.InterfaceRecord, content []byte) {
	if key, ok := w.recordKeyLocked(rec.Name, content); ok {
		_ = w.records.StoreInterface(key, rec)
	}
}

// recordKeyLocked is the record cache's key for the named content in this
// workspace: the identity of the library its index holds and its conformance
// mode are the key's. There is none without a cache, or while the index's
// library identity is unknown (a library document stating no text digest may
// hold anything, so no record can be filed under it).
func (w *Workspace) recordKeyLocked(name string, content []byte) (string, bool) {
	if w.records == nil {
		return "", false
	}
	identity, ok := w.index.LibraryIdentity()
	if !ok {
		return "", false
	}
	return w.records.InterfaceKey(name, content, identity, w.analysis.Conformance, w.judgedLints()), true
}

// WriteRecord writes the named loaded document's interface record to the
// record cache, analyzing it first if it has not been: for a document just
// saved, so a later workspace holds it as its record. Without a cache, or for
// a recorded document, it does nothing; an unrecordable document is an error.
func (w *Workspace) WriteRecord(name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	doc := w.docs[name]
	if doc == nil {
		return fmt.Errorf("%w: %s", ErrNoDocument, name)
	}
	if w.records == nil || doc.Recorded() {
		return nil
	}
	rec, err := w.interfaceRecordLocked(name, doc, w.sourcesLocked())
	if err != nil {
		return err
	}
	w.storeRecordLocked(rec, doc.Content)
	return nil
}

// writeRecordsLocked writes the records of the named loaded documents batch
// just analyzed to the record cache, when the workspace has one; a document
// that cannot be recorded is left out. Provenance is attributed over the
// gathers the batch's workers shared, which already hold the unions the
// analyses read. Caller holds the write lock.
func (w *Workspace) writeRecordsLocked(names []string, batch *passes.Batch) {
	if w.records == nil {
		return
	}
	w.writeRecordsOverLocked(names, w.sourcesOverLocked(w.batchContextLocked(batch)))
}

// writeRecordsAloneLocked is writeRecordsLocked for documents analyzed over
// the workspace's resolver. Caller holds the write lock.
func (w *Workspace) writeRecordsAloneLocked(names []string) {
	if w.records == nil || len(names) == 0 {
		return
	}
	w.writeRecordsOverLocked(names, w.sourcesLocked())
}

func (w *Workspace) writeRecordsOverLocked(names []string, src libs.Sources) {
	for _, name := range names {
		doc := w.docs[name]
		if doc == nil || doc.Recorded() {
			continue
		}
		if rec, err := w.interfaceRecordLocked(name, doc, src); err == nil {
			w.storeRecordLocked(rec, doc.Content)
		}
	}
}
