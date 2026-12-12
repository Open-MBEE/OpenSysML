package model

import (
	"context"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// Opening a buffer that holds the text of a document the folder scan already
// parsed is not an edit: the index stands, nothing is invalidated, and only the
// document's version and open state move.
func TestOpenOfIndexedTextKeepsTheIndex(t *testing.T) {
	ws := NewWorkspace()
	src := []byte("package P { part def X; }")
	ws.SetOnDisk("a.sysml", src)
	ws.Diagnostics("a.sysml")
	gen := ws.Generation()

	ws.Open("a.sysml", src, 3)
	if ws.Generation() != gen {
		t.Fatalf("opening the indexed text moved the generation from %d to %d", gen, ws.Generation())
	}
	if _, cached := ws.diagCache["a.sysml"]; !cached {
		t.Fatal("opening the indexed text dropped its cached diagnostics")
	}
	doc := ws.Document("a.sysml")
	if doc == nil || doc.Version != 3 || doc.AST == nil {
		t.Fatalf("document after open = %+v, want version 3 with its tree", doc)
	}
	if !ws.IsOpen("a.sysml") {
		t.Fatal("the buffer is not open")
	}
	if syms := ws.LookupQualified("P::X"); len(syms) != 1 {
		t.Fatalf("P::X = %d symbols, want 1", len(syms))
	}

	ws.Open("a.sysml", []byte("package P { part def Y; }"), 4)
	if ws.Generation() == gen {
		t.Fatal("opening other text left the generation alone")
	}
	if syms := ws.LookupQualified("P::Y"); len(syms) != 1 {
		t.Fatalf("P::Y = %d symbols, want 1 from the buffer", len(syms))
	}
}

// A document held as its record is parsed when its text is opened: an open
// buffer answers with its tree, which a record has none of.
func TestOpenOfRecordedTextHydrates(t *testing.T) {
	cache, _ := recordCache(t)
	ws := NewWorkspace(WithRecordCache(cache))
	ws.SetOnDiskAll(context.Background(), []Input{{Name: "base.sysml", Content: hydrateBase}, {Name: "user.sysml", Content: hydrateUser}})
	if !ws.Recorded("base.sysml") {
		t.Fatal("base.sysml is not held as its record on a warm cache")
	}
	ws.Open("base.sysml", hydrateBase, 1)
	if ws.Recorded("base.sysml") {
		t.Fatal("the open buffer is still held as its record")
	}
	if doc := ws.Document("base.sysml"); doc == nil || doc.AST == nil || doc.Version != 1 {
		t.Fatalf("document after open = %+v, want version 1 with its tree", doc)
	}
}

// SetOnDiskAll holds the files as one batch: one invalidation for them all, an
// open buffer left authoritative with its file's content recorded for its close.
func TestSetOnDiskAllHoldsClosedFilesAsOneBatch(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("b.sysml", []byte("package Buf { part def B; }"), 1)
	ws.Diagnostics("b.sysml")
	gen := ws.Generation()

	ws.SetOnDiskAll(context.Background(), []Input{
		{Name: "a.sysml", Content: []byte("package A { part def X; }")},
		{Name: "b.sysml", Content: []byte("package Disk { part def D; }")},
		{Name: "c.sysml", Content: []byte("package C { private import A::*; part x : X; }")},
	})
	if ws.Generation() != gen+1 {
		t.Fatalf("the batch moved the generation from %d to %d, want one step", gen, ws.Generation())
	}
	for _, fqn := range []string{"A::X", "C::x", "Buf::B"} {
		if syms := ws.LookupQualified(fqn); len(syms) != 1 {
			t.Errorf("%s = %d symbols, want 1", fqn, len(syms))
		}
	}
	if syms := ws.LookupQualified("Disk::D"); len(syms) != 0 {
		t.Errorf("Disk::D = %d symbols, want none while the buffer is open", len(syms))
	}
	if ws.IsOpen("a.sysml") || ws.IsOpen("c.sysml") || !ws.IsOpen("b.sysml") {
		t.Fatal("the batch changed which documents are open")
	}
	if diags := ws.Diagnostics("c.sysml"); len(diags) != 0 {
		t.Fatalf("c.sysml reports %v, want A::X resolved from the same batch", messagesOf(diags))
	}

	ws.Close("b.sysml")
	if syms := ws.LookupQualified("Disk::D"); len(syms) != 1 {
		t.Fatalf("Disk::D = %d symbols after the close, want the file's content", len(syms))
	}
}

// A disk batch keeps the kind a document was opened under, as SetOnDisk does:
// a file of an unconventional extension stays the language it was declared.
func TestSetOnDiskAllKeepsTheHeldKind(t *testing.T) {
	ws := NewWorkspace()
	first := []byte("package P { part def X; }")
	ws.OpenAll([]Input{{Name: "model.json", Content: first, Version: 1, Kind: source.KindSysML}})
	ws.SetOnDisk("model.json", first)
	ws.Close("model.json")
	if kind := ws.Document("model.json").Kind(); kind != source.KindSysML {
		t.Fatalf("kind after close = %v, want SysML", kind)
	}

	ws.SetOnDiskAll(context.Background(), []Input{{Name: "model.json", Content: []byte("package P { part def Y; }")}})
	doc := ws.Document("model.json")
	if doc.Kind() != source.KindSysML {
		t.Errorf("kind after the disk batch = %v, want SysML", doc.Kind())
	}
	if len(doc.ParseDiagnostics) != 0 {
		t.Errorf("the disk batch parsed the file as another language: %v", doc.ParseDiagnostics)
	}
	if syms := ws.LookupQualified("P::Y"); len(syms) != 1 {
		t.Errorf("P::Y = %d symbols after the disk batch, want 1", len(syms))
	}
}

// A batch holding a version of a library file beside a recorded document
// re-derives the record's key once the version is in: the record was found
// under the library's identity as the batch started, and an edited version
// moves it, even where the document reads nothing of the file. A byte-identical
// version leaves the identity, so the key, and the record: the version answers
// as the library document it stands in for, which no record attributes.
func TestSetOnDiskAllRecordsFollowTheLibraryVersion(t *testing.T) {
	user := []byte("package Craft { part def Sat; attribute mass = 1.5; }")
	cache, err := libs.NewCacheIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	keyOf := func(w *Workspace) string {
		w.mu.Lock()
		defer w.mu.Unlock()
		key, ok := w.recordKeyLocked("user.sysml", user)
		if !ok {
			t.Fatal("the library identity is unknown: user.sysml has no record key")
		}
		return key
	}
	warm := NewWorkspace(WithRecordCache(cache))
	warm.OpenAll([]Input{{Name: "user.sysml", Content: user, Version: 1}})
	if diags := warm.DiagnosticsAll([]string{"user.sysml"}); len(diags[0]) != 0 {
		t.Fatalf("user.sysml over the bundled library: %v", messagesOf(diags[0]))
	}
	written := keyOf(warm)
	if _, ok := cache.LoadInterface(written); !ok {
		t.Fatal("user.sysml was not recorded over the bundled library")
	}
	lib := warm.LibraryDocument(scalarValues)
	if lib == nil {
		t.Fatalf("%s not bundled", scalarValues)
	}

	same := NewWorkspace(WithRecordCache(cache))
	same.SetOnDiskAll(context.Background(), []Input{{Name: "user.sysml", Content: user}, {Name: "copy.kerml", Content: lib.Content}})
	if got := same.StandsInFor("copy.kerml"); got != scalarValues {
		t.Fatalf("StandsInFor(copy) = %q, want %q", got, scalarValues)
	}
	if keyOf(same) != written {
		t.Error("an unchanged version of the library moved the key of user.sysml's record")
	}
	if !same.Recorded("user.sysml") {
		t.Error("an unchanged version of the library parsed user.sysml, whose record still holds")
	}

	edited := strings.Replace(string(lib.Content), "datatype Real ", "datatype Reel ", 1)
	if edited == string(lib.Content) {
		t.Fatal("Real is not declared where expected")
	}
	ws := NewWorkspace(WithRecordCache(cache))
	ws.SetOnDiskAll(context.Background(), []Input{{Name: "user.sysml", Content: user}, {Name: "copy.kerml", Content: []byte(edited)}})
	if got := ws.StandsInFor("copy.kerml"); got != scalarValues {
		t.Fatalf("StandsInFor(edited copy) = %q, want %q", got, scalarValues)
	}
	if keyOf(ws) == written {
		t.Fatal("the edited version left the library identity: the fixture is vacuous")
	}
	if ws.Recorded("user.sysml") {
		t.Error("user.sysml is held as the record written under the bundled library the version displaced")
	}
	if doc := ws.Document("user.sysml"); doc == nil || doc.AST == nil {
		t.Error("user.sysml was not parsed in the record's place")
	}
}

// A disk batch whose context has ended neither indexes nor records its files:
// whoever asked for them is gone.
func TestSetOnDiskAllStopsOnceItsContextEnds(t *testing.T) {
	ws := NewWorkspace()
	gen := ws.Generation()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	ws.SetOnDiskAll(ctx, []Input{{Name: "a.sysml", Content: []byte("package A { part def X; }")}})
	if doc := ws.Document("a.sysml"); doc != nil {
		t.Errorf("a.sysml was indexed by a batch whose context had ended")
	}
	if _, ok := ws.OnDisk("a.sysml"); ok {
		t.Errorf("a.sysml was recorded by a batch whose context had ended")
	}
	if ws.Generation() != gen {
		t.Errorf("the batch moved the generation from %d to %d, want it left alone", gen, ws.Generation())
	}
}

// endsAfter is a context that ends once Err has been asked a number of times.
type endsAfter struct {
	context.Context
	asks int
}

func (c *endsAfter) Err() error {
	if c.asks == 0 {
		return context.Canceled
	}
	c.asks--
	return nil
}

// A batch whose context ends while it parses installs nothing: what it did not
// parse is not there to install.
func TestInstallBatchStopsParsingOnceItsContextEnds(t *testing.T) {
	ws := NewWorkspace()
	if err := ws.SetWorkers(1); err != nil {
		t.Fatal(err)
	}
	gen := ws.Generation()
	ws.installBatch(&endsAfter{Context: context.Background(), asks: 2}, []Input{
		{Name: "a.sysml", Content: []byte("package A { part def X; }")},
		{Name: "b.sysml", Content: []byte("package B { part def Y; }")},
		{Name: "c.sysml", Content: []byte("package C { part def Z; }")},
	}, false)

	for _, name := range []string{"a.sysml", "b.sysml", "c.sysml"} {
		if ws.Document(name) != nil {
			t.Errorf("%s was installed by a batch whose context ended while it parsed", name)
		}
	}
	if ws.Generation() != gen {
		t.Errorf("the batch moved the generation from %d to %d, want it left alone", gen, ws.Generation())
	}
}

// A batch whose context ends while it installs keeps what is already in, as
// consistent as a whole batch leaves it, and installs nothing more.
func TestCommitBatchStopsWhereItsContextEnds(t *testing.T) {
	ws := NewWorkspace()
	inputs := []Input{
		{Name: "a.sysml", Content: []byte("package A { part def X; }")},
		{Name: "b.sysml", Content: []byte("package B { private import A::*; part x : X; }")},
		{Name: "c.sysml", Content: []byte("package C { part def Y; }")},
	}
	was := ws.reserveBatch(inputs)
	docs := make([]batchDoc, len(inputs))
	for i, in := range inputs {
		docs[i] = batchDoc{doc: newDocument(in.Name, in.Content, in.Version, in.Kind)}
	}
	gen := ws.Generation()
	ws.commitBatch(&endsAfter{Context: context.Background(), asks: 2}, was, docs, false)

	if ws.Generation() != gen+1 {
		t.Errorf("the batch moved the generation from %d to %d, want one step", gen, ws.Generation())
	}
	if diags := ws.Diagnostics("b.sysml"); len(diags) != 0 {
		t.Errorf("b.sysml reports %v, want A::X resolved from the documents installed", messagesOf(diags))
	}
	if doc := ws.Document("c.sysml"); doc != nil {
		t.Error("c.sysml was installed after the batch's context ended")
	}
	if syms := ws.LookupQualified("C::Y"); len(syms) != 0 {
		t.Errorf("C::Y = %d symbols, want none", len(syms))
	}
}
