package metamodel

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A class is incomplete while its KerML base is absent, whether the document's
// name, its recorded kind or only its text says it is KerML.
func TestCompletenessFollowsTheDocumentLanguage(t *testing.T) {
	const src = "package P { class C; }\n"
	for _, tc := range []struct {
		label, name string
		kind        source.Kind
	}{
		{"named KerML", "model.kerml", source.KindKerML},
		{"recorded KerML", "buffer", source.KindKerML},
		{"unrecorded KerML text", "buffer", source.KindUnknown},
	} {
		t.Run(tc.label, func(t *testing.T) {
			p := parser.New(source.NewWithKind(tc.name, []byte(src), tc.kind))
			root := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("parse: %v", p.Diagnostics)
			}
			idx := symbols.NewIndex()
			idx.AddDocumentWithKind(tc.name, root, tc.kind)
			r := resolve.New(idx)
			m := semantics.NewModel(r)
			r.SetModel(m)
			r.ResolveDocument(tc.name, root)
			e := New(r, m)
			syms := idx.LookupQualified("P::C")
			if len(syms) != 1 {
				t.Fatalf("P::C resolves to %d symbols", len(syms))
			}
			if e.completeSupertypes(syms[0]) {
				t.Error("supertypes are complete without the library base Occurrences::Occurrence")
			}
			reason := e.structureMemberCompletenessReason(syms[0])
			if reason.Category != ReasonUnresolvedReference || !strings.Contains(reason.Detail, "Occurrences::Occurrence") {
				t.Errorf("completeness reason = %+v, want the missing base Occurrences::Occurrence", reason)
			}
			if value, ok := e.Property(ElementOf(syms[0]), "Type", "input"); ok && value.Success {
				t.Errorf("Type::input = %+v, want no value while the base is absent", value)
			}
		})
	}
}
