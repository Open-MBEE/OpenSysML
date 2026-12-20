package grpc

import (
	"container/list"
	"context"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// A lineage is the incremental workspace behind the models one client parses
// over and over: the same documents, by name, at one conformance mode, with
// some of their content changed between calls (an editor's model, a build
// that recompiles after an edit). ParseSources is answered from it when it
// holds the request's documents, so a call re-parses only the documents whose
// content changed and re-analyzes only those and the documents that depend on
// them; the workspace drops exactly that set (#316, #637).
//
// A cached model must not change once its hash is handed out, and the
// workspace is edited by the next call. So the model a lineage answers with
// is a detached copy: the documents' trees and the diagnostics as they stood,
// on an index of the model's own (model.Workspace.Detach).
//
// Incremental equals fresh: a model answered from a lineage has the documents,
// diagnostics and index a fresh parse of the same documents would have
// (lineage_test.go). A model whose documents do not all parse clean is never
// answered from a lineage: the fresh path does not analyze it at all.
type lineage struct {
	mu sync.Mutex
	// fresh is set for a document set the fresh path must answer: one holding a
	// version of a bundled library file, which the workspace marks with the
	// library's tier and a fresh parse does not (see parseFromLineage).
	// standIns holds those documents' contents: once one changes, the set is
	// noted afresh, so it can be answered from a workspace again.
	fresh    bool
	standIns map[string]string
	ws       *model.Workspace  // nil until the document set is parsed a second time
	library  libs.Source       // the files the workspace's library was built from
	held     map[string]string // document name to the content the workspace holds
	versions int               // the version the next update is given
	// answered is each document of the model last answered, with the stamp of its
	// analysis; the next model shares its converted diagnostics when both are unchanged.
	answered map[string]answeredDocument
	// sharedFacts names the audit unions and model gathers the restored analyses
	// read and the workspace has not rebuilt yet (restoreSharedFacts).
	sharedFacts []string
}

// restoreSharedFacts rebuilds the shared facts restored analyses read, over the
// documents they were read from: called before those documents change, so the
// change can tell a reader of a moving fact from one that did not read it.
// The caller holds l.mu.
func (l *lineage) restoreSharedFacts() {
	if len(l.sharedFacts) == 0 {
		return
	}
	l.ws.RestoreSharedFacts(l.sharedFacts)
	l.sharedFacts = nil
}

// answeredDocument is one document of the model a lineage last answered.
type answeredDocument struct {
	doc   *CachedDocument
	stamp uint64
}

// lineages holds the most recently used lineages, a few at most: a lineage
// holds a workspace's trees and caches, and a service serves few clients.
type lineages struct {
	mu    sync.Mutex
	limit int
	order *list.List // most recently used first; values are *lineageEntry
	byKey map[string]*list.Element
}

type lineageEntry struct {
	key string
	l   *lineage
}

// maxLineages bounds the lineages a service keeps.
const maxLineages = 4

func newLineages(limit int) *lineages {
	return &lineages{limit: limit, order: list.New(), byKey: map[string]*list.Element{}}
}

// lineageKey names the lineage of a document set: the conformance mode and the
// documents' names and languages, in any order.
func lineageKey(inputs []sourceInput, mode diag.ConformanceMode) string {
	parts := make([]string, len(inputs))
	for i, input := range inputs {
		parts[i] = input.name + "\x00" + input.cacheLanguage()
	}
	sort.Strings(parts)
	return mode.String() + "\x01" + strings.Join(parts, "\x01")
}

// get is the lineage for key, created by create when none is held; the least
// recently used one goes when the limit is reached.
func (ls *lineages) get(key string, create func() *lineage) (*lineage, bool) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	if el, ok := ls.byKey[key]; ok {
		ls.order.MoveToFront(el)
		return el.Value.(*lineageEntry).l, true
	}
	l := create()
	ls.byKey[key] = ls.order.PushFront(&lineageEntry{key: key, l: l})
	for ls.order.Len() > ls.limit {
		oldest := ls.order.Back()
		ls.order.Remove(oldest)
		delete(ls.byKey, oldest.Value.(*lineageEntry).key)
	}
	return l, false
}

// drop forgets the lineage for key, so the next request of its documents
// starts a fresh one.
func (ls *lineages) drop(key string) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	if el, ok := ls.byKey[key]; ok {
		ls.order.Remove(el)
		delete(ls.byKey, key)
	}
}

// parseFromLineage answers a parse of inputs from the lineage of their
// documents, or reports false when the fresh path should answer it: the first
// parse of a document set only notes the set, so a one-off parse never pays
// for a workspace it will not reuse, and a document that does not parse clean
// leaves the model to the fresh path, which does not analyze it.
func (s *Service) parseFromLineage(ctx context.Context, inputs []sourceInput, mode diag.ConformanceMode) (*CachedModel, bool, error) {
	key := lineageKey(inputs, mode)
	l, _ := s.lineages.get(key, func() *lineage { return &lineage{held: map[string]string{}} })
	l.mu.Lock()
	defer l.mu.Unlock()
	// The wait for the lineage may have outlasted the caller.
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}

	if !s.bringLineageCurrent(l, inputs, mode) {
		return nil, false, nil
	}

	// A document that versions a bundled library file is indexed by the
	// workspace under the library's tier, which changes what the passes report
	// about it; a fresh parse indexes it as the request's own. The set is
	// answered fresh while those documents stay as they are, so the two never
	// disagree.
	standIns := map[string]string{}
	for _, input := range inputs {
		if l.ws.StandsIn(input.name) {
			standIns[input.name] = input.content
		}
	}
	if len(standIns) > 0 {
		l.fresh, l.standIns, l.ws, l.held, l.answered, l.sharedFacts = true, standIns, nil, nil, nil, nil
		return nil, false, nil
	}
	names := make([]string, len(inputs))
	for i, input := range inputs {
		names[i] = input.name
		if doc := l.ws.Document(input.name); doc == nil || len(doc.ParseDiagnostics) > 0 {
			return nil, false, nil
		}
	}
	// One document at a time, in the workspace's shared context, which records
	// what each analysis read: an edit then drops only the documents whose reads
	// it changed. DiagnosticsAll analyzes in contexts of their own, which any
	// edit drops entirely, so it is not incremental.
	diagnostics := make([][]diag.Diagnostic, len(names))
	unfiltered := make([][]diag.Diagnostic, len(names))
	for i, name := range names {
		// A caller gone stops here; the workspace keeps what it analyzed for the next call.
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		diagnostics[i] = l.ws.Diagnostics(name)
		unfiltered[i] = l.ws.UnfilteredDiagnostics(name)
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	detached, err := l.ws.Detach()
	if err != nil {
		// A workspace that cannot be detached is not trusted for the next call.
		s.lineages.drop(key)
		return nil, false, nil
	}

	documents := make([]*CachedDocument, len(inputs))
	for i, input := range inputs {
		doc := l.ws.Document(input.name)
		documents[i] = newCachedDocument(doc.AST, detached.Source(input.name), doc.ParseDiagnostics,
			diagnostics[i], input.warnings)
		documents[i].Unfiltered = unfiltered[i]
	}
	stamps := make(map[string]uint64, len(names))
	for _, name := range names {
		stamps[name] = l.ws.AnalysisStamp(name)
	}
	l.shareConvertedDiagnostics(documents, stamps)
	return &CachedModel{
		Documents: documents, Index: detached.Index(), Library: l.library, Mode: mode, Findings: l.ws.WorkspaceFindings(),
		analysis: &analysisSnapshot{workspace: l.ws, stamps: stamps, scoped: declaresIdentityScope(inputs)},
	}, true, nil
}

// parsedInput is input's parsed tree as the document a workspace installs at version.
func parsedInput(input sourceInput, doc *CachedDocument, version int) model.Parsed {
	return model.Parsed{Name: input.name, Content: []byte(input.content), Version: version, Kind: input.kind,
		Root: doc.Root, ParseDiags: doc.ParseDiags, ParseWarnings: doc.parseWarnings}
}

// bringLineageCurrent notes inputs in l and reports whether l's workspace now holds them; a set first
// seen, or answered fresh for its library stand-ins, has none. The caller holds l.mu.
func (s *Service) bringLineageCurrent(l *lineage, inputs []sourceInput, mode diag.ConformanceMode) bool {
	switch {
	case l.fresh:
		for _, input := range inputs {
			if content, stood := l.standIns[input.name]; stood && content != input.content {
				// A library version changed: noted as if first seen, so the
				// next parse builds a workspace and checks it again.
				l.fresh, l.standIns, l.held = false, nil, map[string]string{}
				for _, input := range inputs {
					l.held[input.name] = input.content
				}
				break
			}
		}
		return false
	case l.ws == nil && len(l.held) == 0:
		// First seen: noted, answered fresh.
		for _, input := range inputs {
			l.held[input.name] = input.content
		}
		return false
	case l.ws == nil:
		// Seen again: install trees the parse cache holds so building the
		// workspace parses only the documents whose bytes no record holds.
		idx, library := s.libIndexes.get()
		l.ws = model.NewWorkspaceWithIndex(idx, model.WithConformanceMode(mode), model.WithLibrarySource(library), model.WithEveryLintJudged())
		l.library = library
		batch := make([]model.Parsed, len(inputs))
		for i, input := range inputs {
			doc, _ := s.parseDocument(input)
			batch[i] = parsedInput(input, doc, 0)
			l.held[input.name] = input.content
		}
		l.ws.OpenParsedAll(batch)
	default:
		var batch []model.Parsed
		for _, input := range inputs {
			if l.held[input.name] == input.content {
				continue
			}
			// An edit goes through the record-aware parser too, so a fresh
			// process can restore its tree instead of parsing it again.
			doc, _ := s.parseDocument(input)
			l.versions++
			batch = append(batch, parsedInput(input, doc, l.versions))
			l.held[input.name] = input.content
		}
		if len(batch) > 0 {
			l.restoreSharedFacts()
		}
		l.ws.OpenParsedAll(batch)
	}
	return true
}

// shareConvertedDiagnostics hands a document the converted diagnostics answered under
// its name before when stamp, source and warnings are unchanged, i.e. no edit reached it.
func (l *lineage) shareConvertedDiagnostics(documents []*CachedDocument, stamps map[string]uint64) {
	if l.answered == nil {
		l.answered = make(map[string]answeredDocument, len(documents))
	}
	for _, doc := range documents {
		name := doc.Source.Name()
		stamp := stamps[name]
		if last, ok := l.answered[name]; ok && stamp != 0 && last.stamp == stamp &&
			last.doc.Source == doc.Source && slices.Equal(last.doc.Warnings, doc.Warnings) {
			doc.proto = last.doc.proto
		}
		l.answered[name] = answeredDocument{doc: doc, stamp: stamp}
	}
}

// analysisSnapshot is which analysis of each document a model was answered
// with, as the lineage's workspace numbers them (model.Workspace.AnalysisStamp).
// A stamp changes exactly when the document is analyzed afresh, which happens
// only after an edit dropped something its analysis read; so a document with
// one stamp in two models of one workspace has one analysis in both, over the
// same text and the same resolution.
//
// scoped records that a document may declare an identity scope: whether the
// model's ids are qualified depends on how many scopes all of its documents
// declare (identity.ProjectRefFQN), so an edit to one can change what every
// document converts to without changing its analysis.
type analysisSnapshot struct {
	workspace *model.Workspace
	stamps    map[string]uint64
	scoped    bool
}

// declaresIdentityScope reports whether a document may declare an identity
// scope: one does so only through the ProjectRef metadata, which a document
// can apply, or alias, only by writing its name.
func declaresIdentityScope(inputs []sourceInput) bool {
	name := symbols.LastSegment(identity.ProjectRefFQN)
	for _, input := range inputs {
		if strings.Contains(input.content, name) {
			return true
		}
	}
	return false
}

// affectedDocuments names, in model's document order, the documents whose
// analysis may differ between base and model: every one, unless both were
// answered from one lineage's workspace and neither may declare an identity
// scope, and then those whose stamp differs, is zero, or base did not hold.
func affectedDocuments(base, model *CachedModel) []string {
	names := make([]string, len(model.Documents))
	for i, doc := range model.Documents {
		names[i] = doc.Source.Name()
	}
	if base == nil || base.analysis == nil || model.analysis == nil || base.analysis.workspace != model.analysis.workspace ||
		base.analysis.scoped || model.analysis.scoped {
		return names
	}
	affected := make([]string, 0, len(names))
	for _, name := range names {
		was, held := base.analysis.stamps[name]
		now := model.analysis.stamps[name]
		if !held || was == 0 || now == 0 || was != now {
			affected = append(affected, name)
		}
	}
	return affected
}
