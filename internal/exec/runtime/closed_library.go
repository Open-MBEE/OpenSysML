package runtime

import (
	"reflect"

	"github.com/Open-MBEE/OpenSysML/internal/ir/bir"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

type closedLibraryKey struct{ typing reflect.Type }

type closedLibrary struct {
	form     *bir.LibrarySnapshot
	ids      *identity.LibrarySnapshot
	reverse  map[*symbols.Symbol]map[*symbols.Symbol]bool
	reads    map[*symbols.Symbol]*resolve.Reads
	segments map[string]map[*symbols.Symbol]symbols.SegmentUse
}

type libraryRecorder struct {
	*closedLibrary
	owner *symbols.Symbol
}

func (r *libraryRecorder) ReadElement(target *symbols.Symbol) {
	if r.owner == nil || target == nil || target == r.owner {
		return
	}
	dependents := r.reverse[target]
	if dependents == nil {
		dependents = map[*symbols.Symbol]bool{}
		r.reverse[target] = dependents
	}
	dependents[r.owner] = true
}

func (r *libraryRecorder) record() *resolve.Reads {
	if r.owner == nil {
		return nil
	}
	reads := r.reads[r.owner]
	if reads == nil {
		reads = &resolve.Reads{}
		r.reads[r.owner] = reads
	}
	return reads
}

func (r *libraryRecorder) ReadName(name string) {
	if reads := r.record(); reads != nil {
		reads.Names = append(reads.Names, name)
	}
}

func (r *libraryRecorder) ReadNamespace(name string) {
	if reads := r.record(); reads != nil && name != "" {
		reads.Namespaces = append(reads.Namespaces, name)
	}
}

func (r *libraryRecorder) ReadDocument(doc string) {
	if reads := r.record(); reads != nil {
		reads.Docs = append(reads.Docs, doc)
	}
}

func (r *libraryRecorder) ReadSegmentUse(segment string, use symbols.SegmentUse) {
	if r.owner != nil {
		uses := r.segments[segment]
		if uses == nil {
			uses = make(map[*symbols.Symbol]symbols.SegmentUse)
			r.segments[segment] = uses
		}
		uses[r.owner] |= use
	}
}

func (r *libraryRecorder) ReadAllNames() {
	if reads := r.record(); reads != nil {
		reads.All = true
	}
}

func (ctx *Context) closedLibrary(base *symbols.Index) *closedLibrary {
	ids := identity.SnapshotOf(base)
	if ids == nil {
		return nil
	}
	key := closedLibraryKey{typing: ctx.model.semantics.ArgumentTypingType()}
	return base.Derived(key, func() any {
		lib := &closedLibrary{ids: ids, reverse: map[*symbols.Symbol]map[*symbols.Symbol]bool{}, reads: map[*symbols.Symbol]*resolve.Reads{}, segments: map[string]map[*symbols.Symbol]symbols.SegmentUse{}}
		rec := &libraryRecorder{closedLibrary: lib}
		resolver := resolve.New(base.Observing(rec))
		sem := semantics.NewModel(resolver)
		if !ctx.model.semantics.InstallArgumentTyping(resolver, sem) {
			return (*closedLibrary)(nil)
		}
		var roots []*symbols.Scope
		for _, doc := range base.Documents() {
			roots = append(roots, base.DocumentRoot(doc))
		}
		content := newClosedContent(NewContext(NewModel(sem, resolver), DefaultMaxSteps))
		model, elements, err := lower.CloseElements(resolver, symbols.CollectSymbols(roots...), content,
			func(sym *symbols.Symbol) { rec.owner = sym }, rec.ReadElement)
		if err != nil {
			return (*closedLibrary)(nil)
		}
		keys := make([]string, len(elements))
		for i, sym := range elements {
			keys[i] = ids.ID(sym)
		}
		lib.form, err = bir.NewLibrarySnapshot(ids.Digest(), model, keys)
		if err != nil {
			return (*closedLibrary)(nil)
		}
		return lib
	}).(*closedLibrary)
}

func (lib *closedLibrary) tainted(idx *symbols.Index, sem *semantics.Model) map[*symbols.Symbol]bool {
	changes := idx.OverlayChanges()
	tainted := map[*symbols.Symbol]bool{}
	var queue []*symbols.Symbol
	add := func(sym *symbols.Symbol) {
		if sym != nil && !tainted[sym] {
			tainted[sym] = true
			queue = append(queue, sym)
		}
	}
	for _, sym := range sem.AboutAnnotatedSymbols() {
		if lib.ids.ID(sym) != "" {
			add(sym)
		}
	}
	for _, sym := range sem.WorkspaceFeaturedSymbols() {
		add(sym)
	}
	for sym, reads := range lib.reads {
		if reads.Stale(changes) {
			add(sym)
		}
	}
	base := idx.Base()
	for name := range changes.Names {
		segment := symbols.LastSegment(name)
		readers := lib.segments[segment]
		if len(readers) == 0 {
			continue
		}
		if len(base.RegisteredUnder(name)) != 0 {
			for sym := range readers {
				add(sym)
			}
			continue
		}
		unaffected := map[symbols.SegmentUse]bool{}
		for sym, use := range readers {
			same, checked := unaffected[use]
			if !checked {
				same = symbols.SegmentUses{segment: use}.UnaffectedByAddition(base, idx, name)
				unaffected[use] = same
			}
			if !same {
				add(sym)
			}
		}
	}
	for len(queue) > 0 {
		sym := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for dependent := range lib.reverse[sym] {
			add(dependent)
		}
	}
	return tainted
}
