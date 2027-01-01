package model

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// Input is one document a batch opens: the name it is indexed under, its text
// and its version. Kind is optional; when unknown the name determines it. A
// Transient input is a buffer no file holds, the REPL's transcript: it is never
// read from or written to the record cache.
type Input struct {
	Name      string
	Content   []byte
	Version   int
	Kind      source.Kind
	Transient bool
}

// DefaultWorkers is the worker count a workspace starts with: one per CPU the
// process may run on.
func DefaultWorkers() int { return runtime.GOMAXPROCS(0) }

// ErrWorkers is the error for a worker count below one.
var ErrWorkers = errors.New("workspace: the worker count must be a positive integer")

// Workers reports how many documents a batch parses and analyzes at once.
func (w *Workspace) Workers() int {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.workers
}

// SetWorkers sets how many documents a batch parses and analyzes at once. The
// result of a batch is the same at any count; a count below one is an error.
func (w *Workspace) SetWorkers(n int) error {
	if n < 1 {
		return fmt.Errorf("%w: %d", ErrWorkers, n)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.workers = n
	return nil
}

// OpenAll opens the inputs as one batch: parsed on the workers, added to the index
// in order, wildcard imports expanded once. Same result as opening them one by one
// as the batch starts: a document changed by another caller meanwhile keeps that change.
//
// Over a record cache, an input whose content the cache holds a record for is
// held as that record, a closed file, where the record's provenance holds among
// the documents opened (see libs.Provenance); the others, and the records that
// do not hold, are parsed.
func (w *Workspace) OpenAll(inputs []Input) {
	w.installBatch(context.Background(), inputs, true)
}

// SetOnDiskAll is SetOnDisk over the inputs as one batch: the files' content is
// recorded for them all, and those without an open buffer are parsed on the
// workers, added to the index in order and wildcard imports expanded once, as
// OpenAll does; an open buffer stays authoritative. Version is each file's
// document version, zero as SetOnDisk gives it.
func (w *Workspace) SetOnDiskAll(ctx context.Context, inputs []Input) {
	if ctx.Err() != nil {
		return
	}
	w.installBatch(ctx, w.recordOnDisk(inputs), false)
}

// recordOnDisk records each input's content as its file's, and returns the
// inputs whose name has no open buffer, each of the kind of the document it replaces.
func (w *Workspace) recordOnDisk(inputs []Input) []Input {
	w.mu.Lock()
	defer w.mu.Unlock()
	closed := make([]Input, 0, len(inputs))
	for _, in := range inputs {
		w.onDisk[in.Name] = bytes.Clone(in.Content)
		if w.open[in.Name] {
			continue
		}
		if held := w.docs[in.Name]; held != nil && in.Kind == source.KindUnknown {
			in.Kind = held.Kind()
		}
		closed = append(closed, in)
	}
	return closed
}

// installBatch parses the inputs on the workers and installs them as one batch,
// open when open says so; once ctx ends nothing more is parsed or installed.
func (w *Workspace) installBatch(ctx context.Context, inputs []Input, open bool) {
	if len(inputs) == 0 {
		return
	}
	was := w.reserveBatch(inputs)
	recs, keys := w.cachedRecords(inputs)
	docs := make([]batchDoc, len(inputs))
	ParallelFor(w.Workers(), len(inputs), func(i int) {
		if ctx.Err() != nil {
			return
		}
		in := inputs[i]
		if rec := recs[i]; rec != nil {
			if scope, err := symbols.BuildRecorded(rec.Scope, rec.Name); err == nil {
				docs[i] = batchDoc{rec: rec, key: keys[i], scope: scope, content: bytes.Clone(in.Content), version: in.Version}
				return
			}
		}
		docs[i] = batchDoc{doc: newDocument(in.Name, bytes.Clone(in.Content), in.Version, in.Kind)}
	})
	w.commitBatch(ctx, was, docs, open)
}

// batchDoc is one document a batch installs: parsed, or built from its record,
// with the key the record was found under.
type batchDoc struct {
	doc     *Document
	rec     *libs.InterfaceRecord
	key     string
	scope   *symbols.Scope
	content []byte
	version int
}

func (d batchDoc) name() string {
	if d.doc != nil {
		return d.doc.Name
	}
	return d.rec.Name
}

// cachedRecords is the cache's record of each input and its key, nil where none
// answers what is asked: read outside the lock, so no reader waits on the disk.
func (w *Workspace) cachedRecords(inputs []Input) ([]*libs.InterfaceRecord, []string) {
	recs := make([]*libs.InterfaceRecord, len(inputs))
	keys := make([]string, len(inputs))
	// The write lock: LibraryIdentity memoizes in the index on first use.
	w.mu.Lock()
	cache, analysis, workers := w.records, w.analysis, w.workers
	var identity string
	var known bool
	if cache != nil {
		identity, known = w.index.LibraryIdentity()
	}
	judged := w.judgedLints()
	w.mu.Unlock()
	if !known {
		return recs, keys
	}
	ParallelFor(workers, len(inputs), func(i int) {
		in := inputs[i]
		if in.Transient {
			return
		}
		keys[i] = cache.InterfaceKey(in.Name, in.Content, identity, analysis.Conformance, judged)
		if rec, ok := cache.LoadInterface(keys[i]); ok && recordAccepted(rec, analysis) == nil {
			if rec.Kind == inputKind(in) {
				recs[i] = rec
			}
		}
	})
	return recs, keys
}

func inputKind(in Input) source.Kind {
	if in.Kind != source.KindUnknown {
		return in.Kind
	}
	return source.KindOf(in.Name)
}

// reserveBatch is each input's name's change count as the batch starts, which commitBatch
// installs over and ends: a name opened and removed meanwhile is absent, but its count has moved.
func (w *Workspace) reserveBatch(inputs []Input) map[string]uint64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.batches++
	was := make(map[string]uint64, len(inputs))
	for _, in := range inputs {
		was[in.Name] = w.changes[in.Name]
	}
	return was
}

// releaseBatchLocked ends a reservation; once none is left, the counts of the
// names removed under them and still absent are dropped. Caller holds the write lock.
func (w *Workspace) releaseBatchLocked() {
	if w.batches--; w.batches > 0 {
		return
	}
	for name := range w.removed {
		if w.docs[name] == nil {
			delete(w.changes, name)
		}
	}
	clear(w.removed)
}

// commitBatch installs the parsed and recorded documents whose name is as the
// batch reserved it; a name changed since keeps its newer state. A record whose
// provenance or key does not hold once the batch is in is parsed in its place.
func (w *Workspace) commitBatch(ctx context.Context, was map[string]uint64, docs []batchDoc, open bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	defer w.releaseBatchLocked()
	var installed, recorded []string
	for _, d := range docs {
		if ctx.Err() != nil {
			// What is in stays, finished below as a whole batch is.
			break
		}
		name := d.name()
		if w.changes[name] != was[name] {
			continue
		}
		if d.doc != nil {
			if open {
				w.open[name] = true
			}
			w.docs[name] = d.doc
			w.changes[name]++
			w.installLocked(d.doc)
		} else {
			w.installRecordedLocked(d.rec, d.scope, d.content, d.version)
			recorded = append(recorded, name)
		}
		was[name] = w.changes[name]
		installed = append(installed, name)
	}
	if len(installed) == 0 {
		return
	}
	w.index.ExpandWildcardImports()
	w.invalidateLocked(installed...)
	if len(recorded) == 0 {
		return
	}
	src := w.sourcesLocked()
	byName := make(map[string]batchDoc, len(docs))
	for _, d := range docs {
		byName[d.name()] = d
	}
	var stale []string
	for _, name := range recorded {
		doc := w.docs[name]
		if !doc.Recorded() {
			continue
		}
		// A library version among the documents moves the identity the key names.
		if key, ok := w.recordKeyLocked(name, doc.Content); !ok || key != byName[name].key || !byName[name].rec.Provenance.Valid(src) {
			stale = append(stale, name)
		}
	}
	if len(stale) == 0 {
		return
	}
	parsed := make([]*Document, len(stale))
	ParallelFor(w.workers, len(stale), func(i int) {
		held := w.docs[stale[i]]
		parsed[i] = newDocument(held.Name, held.Content, held.Version, held.Kind())
	})
	for i, name := range stale {
		w.docs[name] = parsed[i]
		w.changes[name]++
		w.installLocked(parsed[i])
	}
	w.index.ExpandWildcardImports()
	w.invalidateLocked(stale...)
}

// rebuildForBatchLocked drops what the resolver keeps when a batch will analyze more of names than it
// keeps, as on a reload, so one batch takes them all. Records are read over the resolver, which stays.
func (w *Workspace) rebuildForBatchLocked(names []string) {
	if w.resolver == nil || w.records != nil || len(w.regatherPending) == 0 {
		return
	}
	batch, kept := 0, len(w.diagCache)
	for _, name := range names {
		if _, cached := w.diagCache[name]; w.docs[name] == nil || cached {
			continue
		}
		if w.alone[name] {
			kept++
		} else {
			batch++
		}
	}
	if batch > 1 && batch > kept {
		w.invalidateAllLocked()
		clear(w.alone)
	}
}

// DiagnosticsAll returns the named documents' diagnostics in the order named (nil for an unknown name),
// analyzing the uncached ones on the workers, or alone those an edit to another took a batch's from.
func (w *Workspace) DiagnosticsAll(names []string) [][]diag.Diagnostic {
	w.mu.Lock()
	defer w.mu.Unlock()
	// The workers share one gather of the workspace-wide audits, made on first use.
	// Pending regathers settle first, so no cached entry they would drop is served.
	var out [][]diag.Diagnostic
	var pending []string
	var batch *passes.Batch
	w.rebuildForBatchLocked(names)
	alone := w.analyzeAloneLocked(names)
	for {
		w.settleGathersLocked()
		out, pending = w.servedLocked(names)
		if len(pending) == 1 && w.resolver != nil {
			// One document has no workers to spread over; the resolver is in use.
			w.diagnosticsLocked(pending[0], w.docs[pending[0]])
			alone = append(alone, pending[0])
			continue
		}
		if len(pending) == 0 {
			break
		}
		var again bool
		if batch, again = w.analyzeBatchLocked(pending); !again {
			break
		}
	}
	if len(pending) > 0 {
		w.writeRecordsLocked(pending, batch)
	}
	w.writeRecordsAloneLocked(alone)
	for i, name := range names {
		if doc := w.docs[name]; out[i] == nil && doc != nil && !doc.Recorded() {
			out[i] = w.diagCache[name]
		}
		out[i] = passes.WithoutLints(out[i], w.disabledLints, w.enabledLints)
	}
	return out
}

// analyzeAloneLocked analyzes, one at a time, the uncached named documents an edit
// to another took a batch's diagnostics from, and returns their names.
func (w *Workspace) analyzeAloneLocked(names []string) []string {
	var alone []string
	for _, name := range names {
		doc := w.docs[name]
		if doc == nil || doc.Recorded() || !w.alone[name] {
			continue
		}
		w.settleGathersLocked()
		if _, cached := w.diagCache[name]; !cached {
			w.diagnosticsLocked(name, doc)
			alone = append(alone, name)
		}
	}
	return alone
}

// servedLocked returns the recorded or cached diagnostics of the named documents in
// the order named, and the names, each once, of those that have neither.
func (w *Workspace) servedLocked(names []string) (out [][]diag.Diagnostic, pending []string) {
	out = make([][]diag.Diagnostic, len(names))
	queued := map[string]bool{}
	for i, name := range names {
		doc := w.docs[name]
		if doc == nil {
			continue
		}
		if doc.Recorded() {
			out[i] = doc.recorded.diagnostics
		} else if cached, ok := w.diagCache[name]; ok {
			out[i] = cached
		} else if !queued[name] {
			queued[name] = true
			pending = append(pending, name)
		}
	}
	return out, pending
}

// analyzeBatchLocked analyzes the pending documents on the workers and caches the results;
// again reports that trees were hydrated instead and the batch has to be made anew.
func (w *Workspace) analyzeBatchLocked(pending []string) (batch *passes.Batch, again bool) {
	batch = &passes.Batch{Documents: pending, Gathers: passes.NewGathers(), Source: w.sourceText(), Record: w.records != nil}
	passes.PrepareBatch(w.index, batch)
	analyzed := make([][]diag.Diagnostic, len(pending))
	reads := make([]*resolve.Reads, len(pending))
	trees := make([]bool, len(pending))
	ParallelFor(w.workers, len(pending), func(i int) {
		analyzed[i], reads[i], trees[i] = w.analyze(pending[i], w.docs[pending[i]], batch)
	})
	// What an analysis read of a record's missing tree is short: analyze over the trees.
	if slices.Contains(trees, true) && w.hydrateAllLocked() {
		return batch, true
	}
	for i, name := range pending {
		w.diagCache[name] = analyzed[i]
		w.batched[name] = reads[i]
		w.stampLocked(name)
	}
	return batch, false
}

// ParallelFor runs fn(i) for every i below n on up to workers goroutines, and
// returns once every call has; it is how a batch spreads its documents.
func ParallelFor(workers, n int, fn func(i int)) {
	workers = min(workers, n)
	if workers <= 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				fn(i)
			}
		}()
	}
	wg.Wait()
}
