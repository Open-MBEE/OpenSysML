package symbols

import (
	"fmt"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestIndexWildcardImportBookkeepingAllocatesLinearly(t *testing.T) {
	const docs = 800
	scopes := make([]*Scope, docs)
	names := make([]string, docs)
	for i := range scopes {
		names[i] = fmt.Sprintf("p%04d.sysml", i)
		src := fmt.Sprintf("package P%04d { private import Lib::*; attribute a : Real; }", i)
		scopes[i] = Build(parser.New(source.New(names[i], []byte(src))).ParseFile())
	}
	result := testing.Benchmark(func(b *testing.B) {
		for b.Loop() {
			idx := NewIndex()
			for i, scope := range scopes {
				idx.AddDocumentScopeWithKind(names[i], nil, scope, source.KindSysML)
			}
			for _, name := range names {
				idx.removeDocument(name, false)
			}
		}
	})
	perDoc := result.AllocedBytesPerOp() / docs
	t.Logf("indexing and removing wildcard imports allocated %d bytes per document", perDoc)
	if perDoc > 5_000 {
		t.Fatalf("indexing and removing wildcard imports allocated %d bytes per document; want at most 5000", perDoc)
	}
}

func TestRemoveSnapshotDocumentKeepsOtherImportContributions(t *testing.T) {
	base := roundTrip(t, frozenBase(t, map[string]string{
		"lib.sysml":  "package Lib { part def Item; }",
		"keep.sysml": "public import Lib::*; package Shared { public import Lib::*; }",
		"drop.sysml": "public import Lib::*; filter @Safety; package Shared { filter @Safety; public import Lib::*; }",
	}))
	idx := NewOverlay(base)
	idx.RemoveDocument("drop.sysml")

	item := lookupOne(t, idx, "Lib::Item")
	for _, ns := range []string{"", "Shared"} {
		if filters := idx.NamespaceFiltersOf(ns); len(filters) != 0 {
			t.Errorf("%q kept the removed document's filters: %v", ns, filters)
		}
		if imports := idx.WildcardImportsOf(ns); len(imports) != 1 {
			t.Errorf("%q has %d wildcard imports, want the other document's import", ns, len(imports))
		}
		if filters := base.NamespaceFiltersOf(ns); len(filters) != 1 {
			t.Errorf("%q in the frozen base has %d filters, want its original filter", ns, len(filters))
		}
	}
	if routes := idx.ReexportGates("", "Shared::Item", item, ""); len(routes) != 1 || len(routes[0]) != 0 {
		t.Errorf("Shared::Item has routes %v, want the surviving unconditional route", routes)
	}
}
