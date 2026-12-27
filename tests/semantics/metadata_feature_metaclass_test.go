package semantics_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// A metadata feature nested in a KerML annotation is a MetadataFeature, not a
// MetadataUsage, whether the document's name, its recorded kind or only its
// text says it is KerML.
func TestNestedMetadataFeatureMetaclassFollowsTheDocumentLanguage(t *testing.T) {
	const kerml = `package P {
		metaclass OnlyUsage { :>> annotatedElement : SysML::MetadataUsage; }
		metaclass W { feature a : ScalarValues::Integer; }
		class C {
			@W {
				@OnlyUsage;
			}
		}
	}`
	const sysml = `package P {
		metadata def OnlyUsage { :>> annotatedElement : SysML::MetadataUsage; }
		metadata def W { attribute a : ScalarValues::Integer; }
		part def C {
			@W {
				@OnlyUsage;
			}
		}
	}`
	for _, tc := range []struct {
		label, name, src string
		kind             source.Kind
		want             string
		bad              bool
	}{
		{"named KerML", "explicit.kerml", kerml, source.KindKerML, "MetadataFeature", true},
		{"recorded KerML", "buffer", kerml, source.KindKerML, "MetadataFeature", true},
		{"unrecorded KerML text", "buffer", kerml, source.KindUnknown, "MetadataFeature", true},
		{"named SysML", "explicit.sysml", sysml, source.KindSysML, "", false},
		{"unrecorded SysML text", "buffer", sysml, source.KindUnknown, "", false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			p := parser.New(source.NewWithKind(tc.name, []byte(tc.src), tc.kind))
			root := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("parse: %v", p.Diagnostics)
			}
			idx := libs.NewModelIndex()
			idx.AddDocumentWithKind(tc.name, root, tc.kind)
			idx.ExpandWildcardImports()
			r := resolve.New(idx)
			m := semantics.NewModel(r)
			r.SetModel(m)
			syms := idx.LookupQualified("P::C")
			if len(syms) != 1 {
				t.Fatalf("P::C resolves to %d symbols", len(syms))
			}
			var members []ast.Node
			switch decl := syms[0].Decl.(type) {
			case *ast.Usage:
				members = decl.Members
			case *ast.Definition:
				members = decl.Members
			}
			var outer *ast.PrefixMetadata
			for _, member := range members {
				if mem, ok := member.(*ast.Membership); ok {
					if pm, ok := mem.Member.(*ast.PrefixMetadata); ok {
						outer = pm
					}
				}
			}
			if outer == nil || len(outer.Body) != 1 {
				t.Fatal("outer annotation not found")
			}
			body := syms[0].Scope.ChildFor(outer)
			if body == nil {
				t.Fatal("annotation body has no scope")
			}
			inner := outer.Body[0].(*ast.Membership).Member.(*ast.PrefixMetadata)
			got, bad := m.OwnerAnnotatedElementViolation(body, inner.Type)
			if got != tc.want || bad != tc.bad {
				t.Errorf("violation = %q, %v; want %q, %v", got, bad, tc.want, tc.bad)
			}
		})
	}
}
