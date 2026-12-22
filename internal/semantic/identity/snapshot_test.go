package identity

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestSnapshotIdentityFollowsLibraryDeclarationsAcrossPaths(t *testing.T) {
	const library = "package Data { part def Item { attribute : Scalar; } attribute def Scalar; }"
	build := func(name, content string) *symbols.Index {
		idx := symbols.NewIndex()
		text := []byte(content)
		idx.AddDocument(name, parser.New(source.New(name, text)).ParseFile())
		idx.MarkLibraryDocument(name, symbols.LibraryDocument{Tier: symbols.TierSystems, Digest: symbols.TextDigest(text)})
		idx.Freeze()
		return idx
	}
	const original = "original.sysml"
	first := build(original, library)
	a := SnapshotOf(first)
	b := SnapshotOf(build("moved.sysml", library))
	c := SnapshotOf(build(original, library+" // changed"))
	if a == nil || b == nil || c == nil {
		t.Fatal("expected identifiable library snapshots")
	}
	if a.Digest() != b.Digest() || a.Digest() == c.Digest() {
		t.Fatalf("snapshot digests: original %q, moved %q, changed %q", a.Digest(), b.Digest(), c.Digest())
	}
	var anonymous bool
	for _, sym := range symbols.CollectSymbols(first.DocumentRoot(original)) {
		id := a.ID(sym)
		if id == "" || id == symbols.FQNOf(sym) || a.Symbol(id) != sym {
			t.Errorf("declaration %v does not have a reversible, non-name identity: %q", sym, id)
		}
		moved := b.Symbol(id)
		if moved == nil || moved.Kind != sym.Kind || moved.DeclSpan != sym.DeclSpan || b.ID(moved) != id {
			t.Errorf("identity %q did not survive relocation", id)
		}
		if c.Symbol(id) != nil {
			t.Errorf("identity %q names a declaration in the changed document", id)
		}
		anonymous = anonymous || !sym.Named()
	}
	if !anonymous {
		t.Fatal("fixture did not exercise an unnamed declaration")
	}
}

func TestSnapshotRefusesNonLibraryDocuments(t *testing.T) {
	idx := symbols.NewIndex()
	for _, name := range []string{"library.sysml", "model.sysml"} {
		text := []byte("package Data;")
		idx.AddDocument(name, parser.New(source.New(name, text)).ParseFile())
	}
	idx.MarkLibraryDocument("library.sysml", symbols.LibraryDocument{Tier: symbols.TierSystems, Digest: symbols.TextDigest([]byte("package Data;"))})
	idx.Freeze()
	if SnapshotOf(idx) != nil {
		t.Fatal("snapshot accepted a project document not covered by the digest")
	}
}

func TestSnapshotDoesNotIdentifyAmbiguousDeclarations(t *testing.T) {
	idx := symbols.NewIndex()
	text := []byte("package Data;")
	doc := symbols.LibraryDocument{Tier: symbols.TierSystems, Digest: symbols.TextDigest(text)}
	names := []string{"first.sysml", "second.sysml"}
	for _, name := range names {
		idx.AddDocument(name, parser.New(source.New(name, text)).ParseFile())
		idx.MarkLibraryDocument(name, doc)
	}
	idx.Freeze()
	snapshot := SnapshotOf(idx)
	if snapshot == nil {
		t.Fatal("the snapshot itself has an identity")
	}
	for _, name := range names {
		symbols := idx.DocumentRoot(name).Declarations()
		if len(symbols) != 1 {
			t.Fatalf("%s declares %d symbols, want one", name, len(symbols))
		}
		if got := snapshot.ID(symbols[0]); got != "" {
			t.Errorf("%s: ambiguous declaration has identity %q", name, got)
		}
	}
}
