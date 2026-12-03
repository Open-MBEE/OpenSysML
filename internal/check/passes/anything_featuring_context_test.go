package passes

import "testing"

// featuringRow is one model in `package P { classifier T; … }` and the diagnostics of one code it reports.
type featuringRow struct {
	name, body, code string
	want             int
}

func runFeaturingRows(t *testing.T, rows []featuringRow) {
	t.Helper()
	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			src := "package P {\n\tclassifier T;\n\t" + tc.body + "\n}"
			if errs := w8cLibraryErrorsIn(t, "<t>.kerml", src); tc.want == 0 && len(errs) != 0 {
				t.Fatalf("want no errors, got %v", errs)
			}
			if got := memberDiagnostics(t, "<t>.kerml", src, tc.code); len(got) != tc.want {
				t.Errorf("%s: reported %v, want %d", tc.code, got, tc.want)
			}
		})
	}
}

// Base::Anything named as a featuring type is still a featuring type of the feature naming it: a
// connector it features reaches no feature a type owns, and a multiplicity shares it with its feature.
func TestAnythingStaysAFeaturingContextOfTheFeatureNamingIt(t *testing.T) {
	const connector, multiplicity = "connector-type-featuring", "multiplicity-featuring-type"
	ends := "class A { feature x; feature y; connector c"
	runFeaturingRows(t, []featuringRow{
		{"owned connector featured by Anything/inline", ends + " featured by Base::Anything from x to y; }", connector, 2},
		{"owned connector featured by Anything/standalone", ends + " from x to y; }\n\tfeaturing A::c by Base::Anything;", connector, 2},
		{"owned connector featured by T/standalone", ends + " from x to y; }\n\tfeaturing A::c by T;", connector, 2},
		{"owned connector", ends + " from x to y; }", connector, 0},
		{"multiplicity of a feature featured by Anything/inline", "feature g featured by Base::Anything { multiplicity m [1]; }\n\tfeaturing g::m by Base::Anything;", multiplicity, 0},
		{"multiplicity of a feature featured by Anything/standalone", "feature g { multiplicity m [1]; }\n\tfeaturing g by Base::Anything;\n\tfeaturing g::m by Base::Anything;", multiplicity, 0},
		{"multiplicity of an owned feature featured by Anything/inline", "class A { feature g featured by Base::Anything { multiplicity m [1]; } }\n\tfeaturing A::g::m by Base::Anything;", multiplicity, 0},
		{"multiplicity of an owned feature featured by Anything/standalone", "class A { feature g { multiplicity m [1]; } }\n\tfeaturing A::g by Base::Anything;\n\tfeaturing A::g::m by Base::Anything;", multiplicity, 0},
		{"multiplicity of a feature featured by T", "feature g featured by T { multiplicity m [1]; }\n\tfeaturing g::m by T;", multiplicity, 0},
		{"multiplicity featured by Anything of a feature featured by T", "feature g featured by T { multiplicity m [1]; }\n\tfeaturing g::m by Base::Anything;", multiplicity, 1},
	})
}

// A chain no type owns is featured by the featuring types of the first feature it chains, whether
// or not it also names Base::Anything (KerML 8.3.3.3.4 deriveFeatureFeaturingType).
func TestPackageLevelChainKeepsItsFirstLinksFeaturingTypes(t *testing.T) {
	const reference, connector = "feature-reference-featuring-types", "connector-type-featuring"
	a := "class A { feature a { feature b; } }\n\t"
	runFeaturingRows(t, []featuringRow{
		{"reference/standalone Anything", a + "feature c chains A::a.b;\n\tfeaturing c by Base::Anything;\n\tfeature v = c;", reference, 1},
		{"reference/inline Anything", a + "feature c chains A::a.b featured by Base::Anything;\n\tfeature v = c;", reference, 1},
		{"reference/no featuring", a + "feature c chains A::a.b;\n\tfeature v = c;", reference, 1},
		{"connector end/standalone Anything", a + "feature c chains A::a.b; feature h;\n\tfeaturing c by Base::Anything;\n\tconnector k from h to c;", connector, 1},
		{"reference from the first link's owner", "class A { feature a { feature b; } feature v = c; }\n\tfeature c chains A::a.b;\n\tfeaturing c by Base::Anything;", reference, 0},
		{"reference from a specialization of the first link's owner", a + "feature c chains A::a.b;\n\tclassifier C specializes A { feature w = c; }", reference, 0},
	})
}
