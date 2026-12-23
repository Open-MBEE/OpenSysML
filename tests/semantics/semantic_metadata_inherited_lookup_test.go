package semantics_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// A semantic metadata keyword makes the annotated element specialize the
// keyword's baseType (SysML v2 §7.27.3, §7.27.4), so a name written in its body
// resolves to a member inherited from that base type. The specialization is
// found only by resolving the metadata type, which a name lookup in the body can
// start before it has finished.
func TestSemanticMetadataBaseTypeMembersResolveInAnnotatedBody(t *testing.T) {
	cases := []struct{ name, src string }{
		{"redefinition bound to an inherited member beside annotated metadata", `package P {
	private import Metaobjects::SemanticMetadata;
	part def Base { part a [*]; part b [*]; }
	metadata def M :> SemanticMetadata {
		:>> baseType = Base meta SysML::Definition;
	}
	metadata def Marker;
	#M part def X {
		part :>> a = b;
		#Marker part c : Base;
	}
}`},
		{"feature value naming an inherited member", `package P {
	private import Metaobjects::SemanticMetadata;
	part def Base { part b [*]; }
	metadata def M :> SemanticMetadata {
		:>> baseType = Base meta SysML::Definition;
	}
	#M part def X { part d = b; }
}`},
		{"usage-level semantic metadata", `package P {
	private import Metaobjects::SemanticMetadata;
	part def Base { part b [*]; }
	part base : Base;
	metadata def M :> SemanticMetadata {
		:>> baseType = base meta SysML::Usage;
	}
	#M part x { part d = b; }
}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			const name = "<t>.sysml"
			p := parser.New(source.New(name, []byte(tc.src)))
			root := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("parse diagnostics: %v", p.Diagnostics)
			}
			idx := libs.NewModelIndex()
			idx.AddDocument(name, root)
			idx.ExpandWildcardImports()
			r := resolve.New(idx)
			r.SetModel(semantics.NewModel(r))
			r.ResolveDocument(name, root)
			for _, d := range r.Diagnostics {
				t.Errorf("unexpected diagnostic: %s", d.Message)
			}
		})
	}
}
