package model

import (
	"cmp"
	"context"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/check/edit"
	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ReferenceLocation is one written name segment in a workspace document, with
// the document text its span addresses (the bytes the index was built from).
type ReferenceLocation struct {
	Doc     string
	Content []byte
	Span    source.Span
}

// refEntry is a segment listed under an element: one it reaches, one whose name it
// writes (an alias's own name), or both when the name is the element's own.
// text is the name as written, telling a long-name spelling from a short one;
// ref and part locate the segment in its reference, for a rename's capture check.
type refEntry struct {
	ReferenceLocation
	text    string
	reached bool
	named   bool
	ref     resolve.Reference
	part    int
	// link is the prose link writing the segment, nil for one the notation writes.
	link *docplan.ProseReference
}

// unreadBody is a prose body that does not parse, whose links are not indexed.
type unreadBody struct {
	text string
	err  error
}

// refIndex maps every element (by symbols.KeyOf) to the segments in the
// workspace's documents — never the library's — that reach it or write its name,
// one table per document so a change drops only the documents it moved.
type refIndex struct {
	docs map[string]map[symbols.ElementKey][]refEntry
	// unread holds, per document, the prose bodies whose links the tables lack.
	unread map[string][]unreadBody
}

func newRefIndex() *refIndex {
	return &refIndex{docs: map[string]map[symbols.ElementKey][]refEntry{}, unread: map[string][]unreadBody{}}
}

// drop forgets doc's table; the next query rebuilds it. A nil index holds none.
func (x *refIndex) drop(doc string) {
	if x != nil {
		delete(x.docs, doc)
		delete(x.unread, doc)
	}
}

// add records segment part of ref, which reaches element and writes name (either
// may be nil), in doc's table; link is the prose link writing it, nil for notation.
func (x *refIndex) add(doc *Document, ref resolve.Reference, part int, element, name *symbols.Symbol, link *docplan.ProseReference) {
	seg := ref.QN.Parts[part]
	loc := ReferenceLocation{Doc: doc.Name, Content: doc.Content, Span: seg.Span}
	entries := x.docs[doc.Name]
	put := func(sym *symbols.Symbol, reached, named bool) {
		key := symbols.KeyOf(sym)
		entries[key] = append(entries[key], refEntry{ReferenceLocation: loc, text: seg.Text,
			reached: reached, named: named, ref: ref, part: part, link: link})
	}
	switch {
	case element == nil && name == nil:
		return
	case symbols.SameElement(element, name):
		put(element, true, true)
		return
	}
	if element != nil {
		put(element, true, false)
	}
	if name != nil {
		put(name, false, true)
	}
}

// referencesLocked returns the reverse-index entries for key across every
// document, in document then position order, building the table of each
// document a change has dropped. The references a document held as its
// interface record writes are in its body, which the record does not carry:
// the documents held as records are hydrated first, dependents invalidated as
// by an edit. Caller holds the write lock.
func (w *Workspace) referencesLocked(key symbols.ElementKey) ([]refEntry, error) {
	w.hydrateAllLocked()
	names := w.sortedDocNamesLocked()
	w.settleGathersLocked()
	if w.refs == nil {
		w.refs = newRefIndex()
	}
	var out []refEntry
	for _, name := range names {
		if w.refs.docs[name] == nil {
			w.indexReferencesLocked(w.docs[name])
		}
		out = append(out, w.refs.docs[name][key]...)
	}
	return out, nil
}

// indexReferencesLocked builds doc's reverse-index table, as a query owned by
// doc: the resolutions it memoizes and the table itself go when doc or a
// document it read changes.
func (w *Workspace) indexReferencesLocked(doc *Document) {
	w.refs.docs[doc.Name] = map[symbols.ElementKey][]refEntry{}
	if doc.Scope == nil {
		return
	}
	text := source.Lookup(w.sourceText())
	w.queryLocked(doc.Name, func(r *resolve.Resolver, sem *semantics.Model) {
		index := func(ref resolve.Reference, link *docplan.ProseReference) {
			if ref.QN == nil || len(ref.QN.Parts) == 0 {
				return
			}
			r.ResolveReference(ref)
			sel := invocationSelection(r, sem, ref)
			elements := segmentElements(r, ref, sel)
			written := segmentNames(r, sem, ref, sel)
			for i := range ref.QN.Parts {
				w.refs.add(doc, ref, i, elements[i], written[i], link)
			}
		}
		for _, ref := range resolve.References(doc.AST, doc.Scope) {
			index(ref, nil)
		}
		// The names the links of the document's prose bodies write (`sysml:A::B`).
		for _, rep := range kit.Symbols(nil, doc.Scope) {
			if rep.Kind != symbols.SymbolTextualRepresentation {
				continue
			}
			links, body, err := docplan.ProseReferences(w.analysisContext(), w.index, sem, r, rep, text)
			if err != nil {
				w.refs.unread[doc.Name] = append(w.refs.unread[doc.Name], unreadBody{text: body, err: err})
				continue
			}
			for _, link := range links {
				index(link.Reference, &link)
			}
		}
	})
	// A prose body's links are indexed after the notation's names: back to position order.
	for _, entries := range w.refs.docs[doc.Name] {
		slices.SortStableFunc(entries, func(a, b refEntry) int { return cmp.Compare(a.Span.Offset, b.Span.Offset) })
	}
}

// analysisContext is the context the workspace's analyses run under.
func (w *Workspace) analysisContext() context.Context {
	if ctx := w.analysis.Context; ctx != nil {
		return ctx
	}
	return context.Background()
}

// ReferencesTo returns every segment in the workspace's documents that reaches
// target or writes its name (an alias use counts for both), in document then
// position order. A document held as its interface record is hydrated first,
// since the references it writes are in its body, not its record.
func (w *Workspace) ReferencesTo(target *symbols.Symbol) ([]ReferenceLocation, error) {
	return w.referenceLocations(target, func(refEntry) bool { return true })
}

// RenameEdits are the replacements renaming name to newName at the segments NameReferencesTo lists:
// a prose link's name is rewritten as the link writes it, and one that cannot follow refuses the rename.
func (w *Workspace) RenameEdits(target *symbols.Symbol, name, newName string) ([]RenameEdit, error) {
	if target == nil {
		return nil, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	entries, err := w.referencesLocked(symbols.KeyOf(target))
	if err != nil {
		return nil, err
	}
	for _, doc := range w.sortedDocNamesLocked() {
		for _, body := range w.refs.unread[doc] {
			if docplan.LinksWrite(body.text, name) {
				return nil, edit.ProseUnread(doc, name, body.err)
			}
		}
	}
	var sites []edit.RenameSite
	for _, e := range entries {
		if e.named && e.text == name {
			sites = append(sites, edit.RenameSite{RenameOccurrence: edit.RenameOccurrence{Ref: e.ref, Part: e.part}, Doc: e.Doc, Link: e.link})
		}
	}
	edits, err := edit.RenameEdits(w.analysisContext(), source.Lookup(w.sourceText()), symbols.FQNOf(target), newName, sites)
	if err != nil {
		return nil, err
	}
	out := make([]RenameEdit, 0, len(edits))
	for _, e := range edits {
		out = append(out, RenameEdit{ReferenceLocation: ReferenceLocation{Doc: e.Doc, Content: w.docs[e.Doc].Content, Span: e.Span}, Text: e.Text})
	}
	return out, nil
}

// RenameEdit replaces the bytes at Span of a workspace document with Text.
type RenameEdit struct {
	ReferenceLocation
	Text string
}

// NameReferencesTo returns every segment in the workspace's documents that writes
// name as target's own name — what renaming that name edits. A segment spelling
// target's other name (short for long, or the reverse) still resolves after the
// rename and is left alone; an alias use is edited via the alias. A recorded
// document is hydrated first, as for ReferencesTo.
func (w *Workspace) NameReferencesTo(target *symbols.Symbol, name string) ([]ReferenceLocation, error) {
	return w.referenceLocations(target, func(e refEntry) bool { return e.named && e.text == name })
}

// referenceLocations answers a reverse-index query for target, building the index
// first when it is stale; the answer is a copy the caller owns.
func (w *Workspace) referenceLocations(target *symbols.Symbol, keep func(refEntry) bool) ([]ReferenceLocation, error) {
	if target == nil {
		return nil, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	entries, err := w.referencesLocked(symbols.KeyOf(target))
	if err != nil {
		return nil, err
	}
	out := make([]ReferenceLocation, 0, len(entries))
	for _, e := range entries {
		if keep(e) {
			out = append(out, e.ReferenceLocation)
		}
	}
	return out, nil
}

// RenameConflict reports why renaming target's name (long or short, as written)
// to newName is refused: the name already taken where target is declared, or a
// reference in any workspace document that would read another element afterwards.
// A recorded document is hydrated first, as for ReferencesTo.
func (w *Workspace) RenameConflict(target *symbols.Symbol, name, newName string) (*edit.RenameConflict, error) {
	if target == nil {
		return nil, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	entries, err := w.referencesLocked(symbols.KeyOf(target))
	if err != nil {
		return nil, err
	}
	var occurrences []edit.RenameOccurrence
	for _, e := range entries {
		if e.named && e.text == name {
			occurrences = append(occurrences, edit.RenameOccurrence{Ref: e.ref, Part: e.part})
		}
	}
	var conflict *edit.RenameConflict
	w.queryLocked(target.DocName, func(r *resolve.Resolver, sem *semantics.Model) {
		conflict = edit.CheckRename(r, sem, target, name, newName, occurrences)
	})
	return conflict, nil
}

// segmentElements is the element each segment of a resolved ref reaches (nil where
// unresolved); the last is the overload a call selects, nothing when several tie.
func segmentElements(r *resolve.Resolver, ref resolve.Reference, sel *semantics.InvocationSelection) []*symbols.Symbol {
	out := make([]*symbols.Symbol, len(ref.QN.Parts))
	for i := range ref.QN.Parts {
		if sym, ok := r.PartSymbol(ref.QN, i); ok {
			out[i] = sym
		}
	}
	last := len(out) - 1
	out[last] = calledDeclaration(sel, out[last])
	return out
}

// segmentNames is what each segment of a resolved ref writes rather than reaches: the alias
// for an alias name, the feature an unnamed one takes its name from (KerML 1.1 §8.3.3.3).
func segmentNames(r *resolve.Resolver, sem *semantics.Model, ref resolve.Reference, sel *semantics.InvocationSelection) []*symbols.Symbol {
	out := make([]*symbols.Symbol, len(ref.QN.Parts))
	for i := range ref.QN.Parts {
		if sym, ok := r.PartName(ref.QN, i); ok {
			out[i] = edit.NameWritten(sem, sym)
		}
	}
	// A written alias stays the name — the alias naming the overload the call selects,
	// when same-named aliases name several — unless the call is tied: then none is.
	last := len(out) - 1
	if _, aliased := r.PartAlias(ref.QN, last); !aliased || (sel != nil && sel.Ambiguous) {
		out[last] = calledDeclaration(sel, out[last])
	} else if element, _ := r.PartSymbol(ref.QN, last); sel != nil && sel.Selected != nil && element != sel.Selected {
		out[last] = selectedName(r, ref, sel.Selected)
	}
	return out
}
