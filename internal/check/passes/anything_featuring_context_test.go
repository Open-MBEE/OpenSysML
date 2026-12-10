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

// A multiplicity has the featuring types of its feature (KerML checkMultiplicityTypeFeaturing), so
// a classifier the feature lacks is no match for the Base::Anything the feature names.
func TestMultiplicityDomainIsNotMatchedThroughAnything(t *testing.T) {
	const multiplicity = "multiplicity-featuring-type"
	runFeaturingRows(t, []featuringRow{
		{"owned feature featured by Anything/inline", "class A { feature g featured by Base::Anything { multiplicity m [1]; } }\n\tfeaturing A::g::m by T;", multiplicity, 1},
		{"owned feature featured by Anything/standalone", "class A { feature g { multiplicity m [1]; } }\n\tfeaturing A::g by Base::Anything;\n\tfeaturing A::g::m by T;", multiplicity, 1},
		{"package feature featured by Anything", "feature g featured by Base::Anything { multiplicity m [1]; }\n\tfeaturing g::m by T;", multiplicity, 1},
		{"owned feature featured by Anything, multiplicity by the owner", "class A { feature g featured by Base::Anything { multiplicity m [1]; } }\n\tfeaturing A::g::m by A;", multiplicity, 0},
	})
}

// A variable feature keeps its owning type's restriction beside the featuring types it declares
// (KerML 8.3.3.3.4 isFeaturedWithin), Base::Anything included.
func TestVariableFeatureKeepsItsOwnersRestriction(t *testing.T) {
	const reference, connector = "feature-reference-featuring-types", "connector-type-featuring"
	runFeaturingRows(t, []featuringRow{
		{"Anything/inline, from another type", "class A { var feature g featured by Base::Anything; }\n\tclassifier B { feature v = A::g; }", reference, 1},
		{"Anything/standalone, from another type", "class A { var feature g; }\n\tfeaturing A::g by Base::Anything;\n\tclassifier B { feature v = A::g; }", reference, 1},
		{"Anything/inline, from the package", "class A { var feature g featured by Base::Anything; }\n\tfeature v = A::g;", reference, 1},
		{"Anything/inline, connector end", "class A { var feature g featured by Base::Anything; }\n\tclassifier B { feature y; connector c from y to A::g; }", connector, 1},
		{"T/inline, from a T that is not the owner", "class A { var feature g featured by T; }\n\tclassifier B specializes T { feature v = A::g; }", reference, 1},
		{"Anything/inline, from the owner and a specialization", "class A { var feature g featured by Base::Anything; feature v = g; }\n\tclassifier C specializes A { feature w = g; }", reference, 0},
	})
}

// A variable feature is featured within its owning type whatever featuring type it declares, while
// a feature that is not variable needs every featuring type to accept (KerML 8.3.3.3.4 isFeaturedWithin).
func TestVariableFeatureIsFeaturedWithinItsOwningType(t *testing.T) {
	const reference, connector = "feature-reference-featuring-types", "connector-type-featuring"
	const s = "Occurrences::Occurrence::snapshots"
	standalone := "\n\tfeaturing A::x by " + s + ";\n\tfeaturing A::y by " + s + ";"
	runFeaturingRows(t, []featuringRow{
		{"reference/only the referenced feature", "class A { var feature x featured by " + s + "; var feature y = x; }", reference, 0},
		{"reference/inline", "class A { var feature x featured by " + s + "; var feature y featured by " + s + " = x; }", reference, 0},
		{"reference/inline by T", "class A { var feature x featured by T; var feature y featured by T = x; }", reference, 0},
		{"reference/standalone", "class A { var feature x; var feature y = x; }" + standalone, reference, 0},
		{"reference/from a feature that is not variable", "class A { var feature x featured by " + s + "; feature v = x; }", reference, 0},
		{"reference/from a specialization of the owner", "class A { var feature x featured by T; }\n\tclass C specializes A { feature v = x; }", reference, 0},
		{"connector/inline", "class A { var feature x featured by " + s + "; var feature y featured by " + s + "; connector c from x to y; }", connector, 0},
		{"connector/standalone", "class A { var feature x; var feature y; connector c from x to y; }" + standalone, connector, 0},
		{"connector/by T", "class A { var feature x featured by T; var feature y featured by T; connector c from x to y; }", connector, 0},
		// A variable connector is featured by the snapshots of its owner, which do not specialize the owner.
		{"connector/variable, by T", "class A { var feature x featured by T; var feature y featured by T; var connector c from x to y; }", connector, 2},
		{"connector/variable, one end by T", "class A { var feature x featured by T; var feature y; var connector c from x to y; }", connector, 1},
		// The snapshots of A redefine Occurrence::snapshots, so they are compatible with it (KerML 8.4.4.3).
		{"connector/variable, by snapshots", "class A { var feature x featured by " + s + "; var feature y featured by " + s + "; var connector c from x to y; }", connector, 0},
		// A chain keeps the featuring types of the first feature it chains (KerML 8.3.3.3.4 featuringType).
		{"connector/variable, chain by snapshots from a feature by A", "class Q { feature m; }\n\tclass A { var feature a : Q featured by A; var feature y featured by " + s + "; var feature ch chains a.m featured by " + s + "; var connector c from ch to y; }", connector, 0},
		{"connector/variable, chain by snapshots from a feature by T", "class Q { feature m; }\n\tclass A { var feature a : Q featured by T; var feature y featured by " + s + "; var feature ch chains a.m featured by " + s + "; var connector c from ch to y; }", connector, 1},
		{"connector/variable, ends not variable by snapshots", "class A { feature x featured by " + s + "; feature y featured by " + s + "; var connector c from x to y; }", connector, 2},
		// A `member` connector has no owning type, so the declared A is its featuring type (KerML 8.4.4.1).
		{"connector/variable member by A, inline", "class A { var feature x featured by T; var feature y featured by T; member var connector c featured by A from x to y; }", connector, 0},
		{"connector/variable member by A, standalone", "class A { var feature x featured by T; var feature y featured by T; member var connector c from x to y; }\n\tfeaturing A::c by A;", connector, 0},
		{"connector/variable member by A, ends not variable", "class A { feature x featured by T; feature y featured by T; member var connector c featured by A from x to y; }", connector, 2},
		{"connector/variable, also by A", "class A { var feature x featured by T; var feature y featured by T; var connector c featured by A from x to y; }", connector, 2},
		{"connector/variable, no featuring", "class A { var feature x; var feature y; var connector c from x to y; }", connector, 0},
		{"reference/not variable, inline", "class A { feature x featured by " + s + "; feature y featured by " + s + " = x; }", reference, 1},
		{"reference/not variable, standalone", "class A { feature x; feature y = x; }" + standalone, reference, 1},
		{"connector/not variable, inline", "class A { feature x featured by " + s + "; feature y featured by " + s + "; connector c from x to y; }", connector, 2},
		{"connector/not variable, standalone", "class A { feature x; feature y; connector c from x to y; }" + standalone, connector, 2},
		{"reference/from a type that is not the owner", "class A { var feature x featured by T; }\n\tclassifier B specializes T { feature v = A::x; }", reference, 1},
	})
}

// A feature that subsets a declared chain accesses the first feature the chain leads through too
// (KerML deriveFeatureFeaturingType, validateSubsettingFeaturingTypes).
func TestSubsettingAPackageLevelChainReachesItsFirstLink(t *testing.T) {
	const subsetting = "subsetting-featuring-types"
	a := "class A { feature a { feature b; } }\n\tfeature c chains A::a.b;\n\t"
	runFeaturingRows(t, []featuringRow{
		{"from the package", a + "feature d subsets c;", subsetting, 1},
		{"from another type", a + "classifier B { feature d subsets c; }", subsetting, 1},
		{"from a specialization of the first link's owner", a + "classifier C specializes A { feature d subsets c; }", subsetting, 0},
	})
}
