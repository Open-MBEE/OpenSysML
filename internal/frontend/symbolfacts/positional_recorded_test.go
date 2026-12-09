package symbolfacts

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// positionalOver is the positional identities of a model of one document over library.
func positionalOver(library *symbols.Index, src libs.Source, text string) *Positional {
	idx := symbols.NewOverlay(library)
	file := source.New("model.sysml", []byte(text))
	root := parser.New(file).ParseFile()
	idx.AddDocument(file.Name(), root)
	docs := func() []PositionalDocument {
		return []PositionalDocument{{File: file, Root: root, Scope: idx.DocumentRoot(file.Name())}}
	}
	return NewPositional(idx, docs).WithLibrary(src.Read)
}

// The names a library index records are the ones each model derives from the library's text, in
// whatever order its documents are asked about, and a model declaring a library package's name
// derives them itself.
func TestRecordedLibraryPositionalMatchesDerived(t *testing.T) {
	src := libs.BundledSource()
	library := symbols.NewIndex()
	if err := libs.NewLoader(src, nil).LoadAll(library); err != nil {
		t.Fatal(err)
	}
	library.Freeze()
	var declared []*symbols.Symbol
	var walk func(scope *symbols.Scope)
	walk = func(scope *symbols.Scope) {
		if scope == nil {
			return
		}
		declared = append(declared, scope.AllMembers()...)
		for _, child := range scope.Children() {
			walk(child)
		}
	}
	docs := library.Documents()
	slices.Reverse(docs)
	for _, doc := range docs {
		walk(library.DocumentRoot(doc))
	}

	const model = "package Listing { part def Tank; part : Tank; }"
	derived := positionalOver(library, src, model)
	want := make(map[*symbols.Symbol]string)
	byName := make(map[string]*symbols.Symbol)
	for _, sym := range declared {
		if name := derived.Of(sym); name != "" {
			want[sym] = name
			if other := byName[name]; other != nil && other != sym {
				t.Errorf("%s names two library declarations", name)
			}
			byName[name] = sym
		}
	}
	if len(want) < 1000 {
		t.Fatalf("the library derives %d positional names; expected its unnamed members", len(want))
	}

	recorded, err := naming.LibraryPositional(library, src.Read)
	if err != nil {
		t.Fatal(err)
	}
	if len(recorded) != len(want) {
		t.Errorf("recorded %d names, a model derives %d", len(recorded), len(want))
	}
	for sym, name := range want {
		if recorded[sym] != name {
			t.Errorf("%s: recorded as %q", name, recorded[sym])
		}
	}

	library.RecordPositional(recorded)
	read := positionalOver(library, src, model)
	shadowing := positionalOver(library, src, "package ScalarValues { part def Tank; }")
	for sym, name := range want {
		if got := read.Of(sym); got != name {
			t.Errorf("%s: read from the record as %q", name, got)
		}
		if got := read.Symbol(name); got != sym {
			t.Errorf("%s: the record names %v", name, got)
		}
	}
	if read.libraryResolver != nil {
		t.Error("a model reading the record resolved the library")
	}
	for _, sym := range declared[:200] {
		shadowing.Of(sym)
	}
	if shadowing.libraryResolver == nil {
		t.Error("a model declaring a library package's name read the record")
	}
}
