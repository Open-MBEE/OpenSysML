package identity

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// LibrarySnapshot identifies declarations in one immutable library.
type LibrarySnapshot struct {
	digest string
	ids    map[*symbols.Symbol]string
	byID   map[string]*symbols.Symbol
}

type librarySnapshotKey struct{}

// SnapshotOf returns nil if idx is not a frozen, identifiable library.
func SnapshotOf(idx *symbols.Index) *LibrarySnapshot {
	if idx == nil || !idx.Frozen() || !idx.HasLibrary() {
		return nil
	}
	digest, known := idx.LibraryIdentity()
	if !known {
		return nil
	}
	return idx.Derived(librarySnapshotKey{}, func() any {
		return librarySnapshotOf(idx, digest)
	}).(*LibrarySnapshot)
}

// Digest is the identity of the library's documents, independent of their paths.
func (s *LibrarySnapshot) Digest() string { return s.digest }

// ID returns sym's stable identity within this snapshot, or "" if it has none.
func (s *LibrarySnapshot) ID(sym *symbols.Symbol) string { return s.ids[sym] }

// Symbol returns the declaration with id, or nil when the snapshot has none.
func (s *LibrarySnapshot) Symbol(id string) *symbols.Symbol { return s.byID[id] }

func librarySnapshotOf(idx *symbols.Index, digest string) *LibrarySnapshot {
	s := &LibrarySnapshot{digest: digest, ids: map[*symbols.Symbol]string{}, byID: map[string]*symbols.Symbol{}}
	ambiguous := map[string]bool{}
	for _, name := range idx.Documents() {
		doc := idx.LibraryDocumentOf(name)
		if !doc.Tier.Library() {
			return nil
		}
		kind := idx.DocumentKind(name)
		ordinals := map[string]int{}
		for _, sym := range symbols.CollectSymbols(idx.DocumentRoot(name)) {
			if sym.DocName != name || sym.DeclSpan.Len <= 0 {
				continue
			}
			declaration := fmt.Sprintf("%d:%d:%s:%d:%d:%s", kind, doc.Tier, doc.Digest, sym.DeclSpan.Offset, sym.DeclSpan.Len, sym.Kind)
			ordinal := ordinals[declaration]
			ordinals[declaration]++
			id := fmt.Sprintf("%s:%d", declaration, ordinal)
			if ambiguous[id] {
				continue
			}
			if previous := s.byID[id]; previous != nil {
				delete(s.ids, previous)
				delete(s.byID, id)
				ambiguous[id] = true
				continue
			}
			s.ids[sym], s.byID[id] = id, sym
		}
	}
	return s
}
