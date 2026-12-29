//go:build review_repro

package semanticrepro_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/metamodel"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestMetamodelCompletenessUsesRecordedDocumentKind(t *testing.T) {
	const src = "package P { class C; }\n"
	// A buffer whose name infers no language, parsed and recorded as KerML.
	sf := source.NewWithKind("buffer", []byte(src), source.KindKerML)
	p := parser.New(sf)
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	idx := symbols.NewIndex()
	idx.AddDocumentWithKind("buffer", root, source.KindKerML)
	r := resolve.New(idx)
	m := semantics.NewModel(r)
	r.SetModel(m)
	r.ResolveDocument("buffer", root)
	e := metamodel.New(r, m)
	c := idx.LookupQualified("P::C")[0]
	value, ok := e.Property(metamodel.ElementOf(c), "Type", "input")
	reason, _ := e.Explain(metamodel.ElementOf(c), "Type", "input")
	t.Logf("document kind = %v, source.KindOf(name)=%v, Property(ok)=%v Success=%v reason=%+v", idx.DocumentKind("buffer"), source.KindOf("buffer"), ok, value.Success, reason)
	// Without the library Occurrences::Occurrence, the recorded KerML kind implies
	// that base and completeness must fail and record the missing base.
	if ok && value.Success {
		t.Fatalf("completeMembers treated the KerML class as complete even though its kind base Occurrences::Occurrence is absent (reason=%+v)", reason)
	}
}
