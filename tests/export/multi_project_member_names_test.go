package export_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// TestExpressionMemberNamesInAModelOfSeveralProjects: the memberships an expression's parameters imply
// state their memberName under a project-qualified id as they do under a bare one.
func TestExpressionMemberNamesInAModelOfSeveralProjects(t *testing.T) {
	t.Parallel()
	const one = `package A {
	@IdentityMetadata::ProjectRef { projectId = "p1"; branch = "main"; }
	attribute n = 1 + 2;
}
`
	const two = one + `package B {
	@IdentityMetadata::ProjectRef { projectId = "p2"; branch = "main"; }
	part def C;
}
`
	for _, tc := range []struct{ name, notation, prefix string }{
		{"one project", one, rdf.Expression},
		{"two projects", two, rdf.Expression + rdf.ScopeQualifier("", "p1") + ":"},
	} {
		graph, err := convert.SysMLToRDF("model.sysml", []byte(tc.notation))
		if err != nil {
			t.Fatal(err)
		}
		for id, want := range map[string]string{"pin0_om": "x", "pin1_om": "y", "pout_om": "result"} {
			subject := rdf.IRI(tc.prefix + "A__n_pvalue_" + id)
			if got, _ := graph.Lexical(subject, rdf.SysML+"memberName"); got != want {
				t.Errorf("%s: %s has memberName %q, want %q", tc.name, subject.Value, got, want)
			}
		}
	}
}
