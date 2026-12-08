package main

import (
	"strings"
	"testing"
)

// A root of a standard library package's name is warned of in the terms that hold: a name
// starting with it reads the loaded declaration, in every form a root takes, and not the library's.
func TestValidateWarnsThatARootOfALibraryNameIsTheOneRead(t *testing.T) {
	binary := buildCLI(t)
	const warning = "` has the name of a standard library package: a name starting with it that no nearer declaration or import answers resolves to this declaration here, and another tool may resolve it to the library's"
	for _, tc := range []struct {
		name, root, decl, own, library string
	}{
		{"package", "ScalarValues", "package ScalarValues { part def Mine; }", "ScalarValues::Mine", "ScalarValues::Real"},
		{"library package", "ScalarValues", "library package ScalarValues { part def Mine; }", "ScalarValues::Mine", "ScalarValues::Real"},
		{"short name", "Requirements", "package <Requirements> Reqs { part def Mine; }", "Requirements::Mine", "Requirements::RequirementCheck"},
		{"alias", "Views", "package P { part def Mine; }\nalias Views for P;", "Views::Mine", "Views::View"},
		{"alias short name", "Views", "package P { part def Mine; }\nalias <Views> V for P;", "Views::Mine", "Views::View"},
		{"definition", "Parts", "part def Parts { part def Mine; }", "Parts::Mine", "Parts::Part"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := checkFiles(t, binary, map[string]string{"m.sysml": tc.decl + "\npackage Use { part x : " + tc.own + "; }\n"}, "-validate")
			wantReport(t, got, 0, "warning[library-root-name]: Root namespace `"+tc.root+warning, "no errors")
			if n := strings.Count(got.output(), "library-declared-twice"); n != 0 {
				t.Errorf("a replaced library package is reported as declared twice:\n%s", got.output())
			}
			got = checkFiles(t, binary, map[string]string{"m.sysml": tc.decl + "\npackage Use { part x : " + tc.library + "; }\n"}, "-validate")
			wantReport(t, got, 2, "warning[library-root-name]", "unresolved reference: "+tc.library)
		})
	}
}

// The warning speaks of names no nearer declaration or import answers: one that does is read first.
func TestValidateReadsANearerNameBeforeARootOfALibraryName(t *testing.T) {
	binary := buildCLI(t)
	const model = "package ScalarValues { part def Mine; }\npackage Other { package ScalarValues { part def Theirs; } }\n" +
		"package Use { private import Other::*; part x : ScalarValues::"
	got := checkFiles(t, binary, map[string]string{"m.sysml": model + "Theirs; }\n"}, "-validate")
	wantReport(t, got, 0, "that no nearer declaration or import answers resolves to this declaration here", "no errors")
	got = checkFiles(t, binary, map[string]string{"m.sysml": model + "Mine; }\n"}, "-validate")
	wantReport(t, got, 2, "warning[library-root-name]", "unresolved reference: ScalarValues::Mine")
}
