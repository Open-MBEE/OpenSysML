package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A model element bearing the identity library package's name hides that package from an annotation
// written beside it, so the notation built from the graph alone names the annotation's type from the
// root namespace: read back, the annotation is the identity it was and the element keeps its id.
func TestIdentityAnnotationReachesTheLibraryPastAShadowingName(t *testing.T) {
	t.Parallel()
	const (
		id      = "11111111-2222-3333-4444-555555555555"
		project = "    @$::IdentityMetadata::ProjectRef { projectId = \"proj-1\"; }\n"
	)
	for _, tc := range []struct{ name, body, written string }{
		{
			"inline beside a same-named action",
			"    action def A {\n        action IdentityMetadata;\n        action k {\n" +
				"            @$::IdentityMetadata::ElementId { id = \"" + id + "\"; }\n        }\n    }\n",
			"            @$::IdentityMetadata::ElementId { id = \"" + id + "\"; }\n",
		},
		{
			"inline under a same-named sibling of an enclosing namespace",
			"    part IdentityMetadata;\n    part x {\n        part k {\n" +
				"            @$::IdentityMetadata::ElementId { id = \"" + id + "\"; }\n        }\n    }\n",
			"            @$::IdentityMetadata::ElementId { id = \"" + id + "\"; }\n",
		},
		{
			"inline beside a same-named alias",
			"    part def Q;\n    alias IdentityMetadata for Q;\n    part k {\n" +
				"        @$::IdentityMetadata::ElementId { id = \"" + id + "\"; }\n    }\n",
			"        @$::IdentityMetadata::ElementId { id = \"" + id + "\"; }\n",
		},
		{
			"inline beside a same-named short name",
			"    part def <IdentityMetadata> Q;\n    part k {\n" +
				"        @$::IdentityMetadata::ElementId { id = \"" + id + "\"; }\n    }\n",
			"        @$::IdentityMetadata::ElementId { id = \"" + id + "\"; }\n",
		},
		{
			"about a bodiless action node",
			"    part def PD { attribute w; }\n    part p : PD;\n    action def A {\n        action IdentityMetadata;\n" +
				"        action n assign p.w := 1;\n" +
				"        metadata : $::IdentityMetadata::ElementId about n { id = \"" + id + "\"; }\n    }\n",
			"        metadata : $::IdentityMetadata::ElementId about n { id = \"" + id + "\"; }\n",
		},
		{
			"about a cross feature written in an end's head",
			"    part def A;\n    part def B;\n    connection def C {\n        part IdentityMetadata;\n" +
				"        end x1[0..1] defined by A item x : B {\n" +
				"            metadata : $::IdentityMetadata::ElementId about x1 { id = \"" + id + "\"; }\n        }\n" +
				"        end item y : A;\n    }\n",
			"            metadata : $::IdentityMetadata::ElementId about x1 { id = \"" + id + "\"; }\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package P {\n" + project + tc.body + "}\n"
			turtle := idTurtle(t, src)
			stated := "<urn:sysmlv2:element:" + id + ">\n"
			if !strings.Contains(string(turtle), stated) {
				t.Fatalf("the graph does not state the element under its declared id:\n%s", turtle)
			}
			structural := withoutTriples(t, withoutTriples(t, turtle, "sysx:sourceText"), "sysx:sourceTail")
			back := toNotation(t, structural)
			for _, want := range []string{project, tc.written} {
				if !strings.Contains(back, want) {
					t.Errorf("the notation does not write %q:\n%s", want, back)
				}
			}
			again, err := convert.Convert("m.sysml", []byte(back), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("the notation written back does not convert: %v\n%s", err, back)
			}
			if !strings.Contains(string(again), stated) {
				t.Errorf("the element lost its declared id on the way back:\n%s\nfrom\n%s", again, back)
			}
			second := toNotation(t, withoutTriples(t, withoutTriples(t, again, "sysx:sourceText"), "sysx:sourceTail"))
			if second != back {
				t.Errorf("the notation is not a fixed point:\n%s\nthen\n%s", back, second)
			}
		})
	}
}

// With nothing in the model named as the library package is, the annotations keep the spelling
// relative to that package, a nested or library-qualified use of the name included.
func TestIdentityAnnotationStaysPackageRelativeWithoutAShadowingName(t *testing.T) {
	t.Parallel()
	const src = `package P {
    @IdentityMetadata::ProjectRef { projectId = "proj-1"; }
    private import IdentityMetadata::*;
    part IdentityMetadataHolder;
    part k {
        @IdentityMetadata::ElementId { id = "11111111-2222-3333-4444-555555555555"; }
    }
}
`
	turtle := idTurtle(t, src)
	back := toNotation(t, withoutTriples(t, withoutTriples(t, turtle, "sysx:sourceText"), "sysx:sourceTail"))
	if back != src {
		t.Errorf("the identity annotations were not written relative to their package:\n%s", back)
	}
}
