package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// The visibility written before `return` is the one of the ReturnParameterMembership (KerML
// ReturnFeatureMember, SysML ReturnParameterMember), in the graph and back in the notation.
func TestReturnParameterKeepsItsVisibility(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ file, head string }{
		{"m.kerml", "function"},
		{"m.sysml", "calc def"},
	} {
		src := "package T {\n    " + tt.head + " A {\n        private return x;\n    }\n    " +
			tt.head + " B {\n        protected return y;\n    }\n    " + tt.head + " C {\n        return z;\n    }\n}\n"
		turtle, back := graphOnlyRoundTrip(t, tt.file, []byte(src))
		graph, err := rdf.ParseTurtle(turtle)
		if err != nil {
			t.Fatal(err)
		}
		for membership, want := range map[string]string{"T__A__x_om": "private", "T__B__y_om": "protected", "T__C__z_om": ""} {
			subject := rdf.IRI("urn:sysmlv2:element:" + membership)
			if class := graph.Type(subject); class != rdf.SysML+"ReturnParameterMembership" {
				t.Errorf("%s: %s is a %q", tt.file, membership, class)
			}
			if got, _ := graph.Lexical(subject, rdf.SysML+"visibility"); got != want {
				t.Errorf("%s: %s states visibility %q, want %q", tt.file, membership, got, want)
			}
		}
		for _, want := range []string{"        private return x", "        protected return y", "        return z"} {
			if !strings.Contains(string(back), want) {
				t.Errorf("%s: the notation should contain %q:\n%s", tt.file, want, back)
			}
		}
		elements, err := convert.Convert(tt.file, []byte(src), convert.FormatSysML, convert.FormatAPIJSON)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`"visibility": "private"`, `"visibility": "protected"`} {
			if got := strings.Count(string(elements), want); got != 1 {
				t.Errorf("%s: %d memberships with %s, want 1", tt.file, got, want)
			}
		}
	}
}
