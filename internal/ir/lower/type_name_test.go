package lower

import (
	"reflect"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A record's type name says what the reference it was lowered from says: the same
// spellings, and a reference built back from it has the same segments.
func TestTypeNameKeepsWhatTheReferenceWrites(t *testing.T) {
	t.Parallel()
	for name, qn := range map[string]*ast.QualifiedName{
		"one segment": {Parts: []ast.NameSegment{{Text: "Ping"}}},
		"qualified":   {Parts: []ast.NameSegment{{Text: "Alerts"}, {Text: "Warning"}}},
		"global":      {Global: true, Parts: []ast.NameSegment{{Text: "Alerts"}, {Text: "Warning"}}},
		"chained":     {Parts: []ast.NameSegment{{Text: "S2"}, {Text: "S3", Chained: true}}},
		"quoted":      {Parts: []ast.NameSegment{{Text: "a::b"}, {Text: "c d"}}},
		"no segment":  {},
	} {
		got := typeNameOf(qn)
		if !got.Written() || got.Named() != (len(qn.Parts) > 0) {
			t.Errorf("%s: written %v, named %v", name, got.Written(), got.Named())
		}
		if got.Text() != qn.Text() || got.Qualified() != ast.QualifiedText(qn) || got.Notation() != ast.QualifiedNameText(qn) || got.Path() != FeaturePath(qn) {
			t.Errorf("%s: spelled %q, %q, %q, %q", name, got.Text(), got.Qualified(), got.Notation(), got.Path())
		}
		if got.Last() != endSegment(qn) {
			t.Errorf("%s: last segment %q, want %q", name, got.Last(), endSegment(qn))
		}
		back := got.Reference()
		if back.Global != qn.Global || len(back.Parts) != len(qn.Parts) {
			t.Fatalf("%s: read back as %+v", name, back)
		}
		for i, part := range qn.Parts {
			if back.Parts[i].Text != part.Text || back.Parts[i].Chained != part.Chained {
				t.Errorf("%s: segment %d read back as %+v, want %+v", name, i, back.Parts[i], part)
			}
		}
	}
	none := typeNameOf(nil)
	if none.Written() || none.Named() || none.Reference() != nil || !reflect.DeepEqual(none, TypeName{}) {
		t.Errorf("no reference lowers to %+v", none)
	}
	if none.Text() != "" || none.Qualified() != "" || none.Notation() != "" || none.Last() != "" || none.Path() != "" {
		t.Errorf("no reference is spelled %q, %q, %q, %q, %q", none.Text(), none.Qualified(), none.Notation(), none.Last(), none.Path())
	}
}
