package model

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A tree parsed elsewhere and installed without parsing gives the workspace the
// same document, index and diagnostics as opening the same text normally.
func TestOpenParsedMatchesOpeningTheSameText(t *testing.T) {
	const name, text = "a.sysml", "package A { part def Wheel; part w : Wheel; }\n"
	fresh := NewWorkspaceWithIndex(symbols.NewIndex())
	fresh.OpenWithKind(name, []byte(text), 1, source.KindSysML)
	want := fresh.Document(name)

	sf := source.NewWithKind(name, []byte(text), source.KindSysML)
	p := parser.New(sf)
	root := p.ParseFile()
	parsed := NewWorkspaceWithIndex(symbols.NewIndex())
	parsed.OpenParsed(name, []byte(text), 1, source.KindSysML, root, p.Diagnostics, p.Warnings)
	got := parsed.Document(name)

	if got == nil || got.AST != root {
		t.Fatal("the pre-parsed tree was not installed")
	}
	if got.Digest() != want.Digest() || got.Kind() != want.Kind() || got.Version != want.Version {
		t.Fatalf("installed document differs from one opened normally: %+v vs %+v", got, want)
	}
	if len(got.ParseDiagnostics) != len(want.ParseDiagnostics) || len(got.TopMembers()) != len(want.TopMembers()) {
		t.Fatalf("parsed facts differ: %d/%d diagnostics, %d/%d members",
			len(got.ParseDiagnostics), len(want.ParseDiagnostics), len(got.TopMembers()), len(want.TopMembers()))
	}
	for _, fqn := range []string{"A", "A::Wheel", "A::w"} {
		if len(parsed.LookupQualified(fqn)) == 0 || len(parsed.LookupQualified(fqn)) != len(fresh.LookupQualified(fqn)) {
			t.Errorf("%q resolves differently in the installed workspace", fqn)
		}
	}
}

// A nil tree is a caller with nothing to install: the text is parsed instead of
// indexing an empty document.
func TestOpenParsedWithNoTreeParsesTheText(t *testing.T) {
	const name, text = "b.sysml", "package B { part x; }\n"
	ws := NewWorkspaceWithIndex(symbols.NewIndex())
	ws.OpenParsed(name, []byte(text), 0, source.KindSysML, nil, nil, nil)
	doc := ws.Document(name)
	if doc == nil || doc.AST == nil || len(doc.TopMembers()) == 0 {
		t.Fatal("a nil tree left no usable document")
	}
	if len(ws.LookupQualified("B::x")) == 0 {
		t.Fatal("the text parsed on the fallback was not indexed")
	}
}

// A batch of parsed trees gives the same index as installing them one by one,
// whichever of an importer and the namespace it imports comes first.
func TestOpenParsedAllMatchesOpeningOneByOne(t *testing.T) {
	texts := []struct{ name, text string }{
		{"user.sysml", "package User { import Lib::*; part w : Wheel; }\n"},
		{"lib.sysml", "package Lib { import Base::*; part def Wheel; }\n"},
		{"base.sysml", "package Base { part def Axle; }\n"},
	}
	batch := make([]Parsed, len(texts))
	single, batched := NewWorkspaceWithIndex(symbols.NewIndex()), NewWorkspaceWithIndex(symbols.NewIndex())
	for i, in := range texts {
		p := parser.New(source.NewWithKind(in.name, []byte(in.text), source.KindSysML))
		root := p.ParseFile()
		single.OpenParsed(in.name, []byte(in.text), i, source.KindSysML, root, p.Diagnostics, p.Warnings)
		q := parser.New(source.NewWithKind(in.name, []byte(in.text), source.KindSysML))
		batch[i] = Parsed{Name: in.name, Content: []byte(in.text), Version: i, Kind: source.KindSysML,
			Root: q.ParseFile(), ParseDiags: q.Diagnostics, ParseWarnings: q.Warnings}
	}
	batched.OpenParsedAll(batch)
	for _, fqn := range []string{"User::Wheel", "User::Axle", "Lib::Axle", "User::w", "Base::Axle"} {
		if got, want := len(batched.LookupQualified(fqn)), len(single.LookupQualified(fqn)); got == 0 || got != want {
			t.Errorf("%q resolves to %d symbols in the batch, %d one by one", fqn, got, want)
		}
	}
	for _, in := range texts {
		if !batched.IsOpen(in.name) {
			t.Errorf("%s is not an open buffer", in.name)
		}
		if got, want := len(batched.Diagnostics(in.name)), len(single.Diagnostics(in.name)); got != want {
			t.Errorf("%s has %d diagnostics in the batch, %d one by one", in.name, got, want)
		}
	}
}
