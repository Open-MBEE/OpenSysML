package passes

import (
	"slices"
	"testing"
)

func TestDependentStandaloneFeaturingPreservesAccessibility(t *testing.T) {
	const src = `package P {
		class Receiver;
		class Domain;
		feature receiver : Receiver;
		feature extension { feature nested; }
		feature view subsets receiver.extension;
		featuring view::nested by Domain;
		featuring extension by Receiver;
	`
	if errs := w8cLibraryErrorsIn(t, "<t>.kerml", src+"}"); len(errs) != 0 {
		t.Fatalf("valid dependent featuring: %v", errs)
	}
	use := src + `class Other {
		feature reference = view::nested;
		feature local;
		connector c from local to view::nested;
	} }`
	for _, code := range []string{"feature-reference-featuring-types", "connector-type-featuring"} {
		if got := memberDiagnostics(t, "<t>.kerml", use, code); !slices.Equal(got, []string{"view::nested"}) {
			t.Errorf("%s: reported %v, want [view::nested]", code, got)
		}
	}
}

// The owning type of a feature stays one of its featuring types beside the declared ones (KerML 8.3.3.3.4
// checkFeatureFeatureMembershipTypeFeaturing), and Feature::isFeaturedWithin asks for all of them.
func TestOwningTypeStaysAFeaturingTypeBesideDeclaredOnes(t *testing.T) {
	const reference, connector = "feature-reference-featuring-types", "connector-type-featuring"
	inline := "class A { feature g featured by T; }"
	standalone := "class A { feature g; }\n\tfeaturing A::g by T;"
	for _, tc := range []struct {
		name, decl, use, code string
		want                  []string
	}{
		{"reference whose feature gains T/inline", inline, "classifier B { feature v = A::g; }\n\tfeaturing B::v by T;", reference, []string{"A::g"}},
		{"reference whose feature gains T/standalone", standalone, "classifier B { feature v = A::g; }\n\tfeaturing B::v by T;", reference, []string{"A::g"}},
		{"reference from a T that is not an A/inline", inline, "classifier B specializes T { feature v = A::g; }", reference, []string{"A::g"}},
		{"reference from a T that is not an A/standalone", standalone, "classifier B specializes T { feature v = A::g; }", reference, []string{"A::g"}},
		{"connector end from a T that is not an A/inline", inline, "classifier B specializes T { feature y; connector from y to A::g; }", connector, []string{"A::g"}},
		{"connector end from a T that is not an A/standalone", standalone, "classifier B specializes T { feature y; connector from y to A::g; }", connector, []string{"A::g"}},
		{"reference from a T that is an A/inline", inline, "classifier B specializes T, A { feature v = g; }", reference, nil},
		{"reference from a T that is an A/standalone", standalone, "classifier B specializes T, A { feature v = g; }", reference, nil},
		{"connector end from a T that is an A/standalone", standalone, "classifier B specializes T, A { feature y; connector from y to g; }", connector, nil},
		{"T specializes the owner", "class A { feature g featured by TA; }\n\tclassifier TA specializes A, T;", "classifier B { feature v = A::g; }\n\tfeaturing B::v by TA;", reference, nil},
		{"a member feature is not featured by its owner", "class A { member feature g featured by T; }", "classifier B specializes T { feature v = A::g; }", reference, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package P {\n\tclassifier T;\n\t" + tc.decl + "\n\t" + tc.use + "\n}"
			if errs := w8cLibraryErrorsIn(t, "<t>.kerml", src); len(tc.want) == 0 && len(errs) != 0 {
				t.Fatalf("want no errors, got %v", errs)
			}
			if got := memberDiagnostics(t, "<t>.kerml", src, tc.code); !slices.Equal(got, tc.want) {
				t.Errorf("%s: reported %v, want %v", tc.code, got, tc.want)
			}
		})
	}
}

// A feature that gains a featuring type by a `featuring` declaration of its own can access a feature
// that type alone features: Feature::canAccess asks for one of the accessing feature's featuring types.
func TestFeatureGainingAFeaturingTypeCanAccessWhatThatTypeFeatures(t *testing.T) {
	for _, tc := range []struct{ name, use string }{
		{"reference", "classifier B { feature v = g; }\n\tfeaturing B::v by T;"},
		{"subsetting", "classifier B { feature v subsets g; }\n\tfeaturing B::v by T;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package P {\n\tclassifier T;\n\tfeature g featured by T;\n\t" + tc.use + "\n}"
			if errs := w8cLibraryErrorsIn(t, "<t>.kerml", src); len(errs) != 0 {
				t.Errorf("want no errors, got %v", errs)
			}
		})
	}
	// A connector that gains T is still featured by B, and its ends must be featured within every
	// featuring type of the connector (KerML 8.3.4.5.3 checkConnectorTypeFeaturing).
	src := "package P {\n\tclassifier T;\n\tfeature g featured by T; feature h featured by T;\n\tclassifier B { connector c from g to h; }\n\tfeaturing B::c by T;\n}"
	if got := memberDiagnostics(t, "<t>.kerml", src, "connector-type-featuring"); !slices.Equal(got, []string{"g", "h"}) {
		t.Errorf("connector-type-featuring: reported %v, want [g h]", got)
	}
}

// A feature no type owns keeps the featuring types of the first feature it chains beside the ones it
// declares (KerML 8.3.3.3.4 deriveFeatureFeaturingType), for the clause and the declaration alike.
func TestDeclaredFeaturingTypeKeepsTheChainedFeaturesTypes(t *testing.T) {
	const reference, connector = "feature-reference-featuring-types", "connector-type-featuring"
	inline := "class H { member feature c chains A::a.b featured by T; }"
	standalone := "class H { member feature c chains A::a.b; }\n\tfeaturing H::c by T;"
	for _, tc := range []struct {
		name, decl, use, code string
		want                  []string
	}{
		{"reference from a T that is not an A/inline", inline, "classifier B specializes T { feature v = H::c; }", reference, []string{"H::c"}},
		{"reference from a T that is not an A/standalone", standalone, "classifier B specializes T { feature v = H::c; }", reference, []string{"H::c"}},
		{"connector end from a T that is not an A/inline", inline, "classifier B specializes T { feature y; connector from y to H::c; }", connector, []string{"H::c"}},
		{"connector end from a T that is not an A/standalone", standalone, "classifier B specializes T { feature y; connector from y to H::c; }", connector, []string{"H::c"}},
		{"reference from a T that is an A/inline", inline, "classifier B specializes T, A { feature v = H::c; }", reference, nil},
		{"reference from a T that is an A/standalone", standalone, "classifier B specializes T, A { feature v = H::c; }", reference, nil},
		{"connector end from a T that is an A/standalone", standalone, "classifier B specializes T, A { feature y; connector from y to H::c; }", connector, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package P {\n\tclassifier T;\n\tclass A { feature a { feature b; } }\n\t" + tc.decl + "\n\t" + tc.use + "\n}"
			if errs := w8cLibraryErrorsIn(t, "<t>.kerml", src); len(tc.want) == 0 && len(errs) != 0 {
				t.Fatalf("want no errors, got %v", errs)
			}
			if got := memberDiagnostics(t, "<t>.kerml", src, tc.code); !slices.Equal(got, tc.want) {
				t.Errorf("%s: reported %v, want %v", tc.code, got, tc.want)
			}
		})
	}
}

// Base::Anything as a declared featuring type restricts nothing: every type is compatible with it, and
// a feature no type features is featured within it (KerML 8.3.3.3.4 isFeaturedWithin).
func TestAnythingAsADeclaredFeaturingTypeRestrictsNothing(t *testing.T) {
	use := "feature v = g;\n\tfeature w subsets g;\n\tclassifier C { feature x = g; feature y; connector from y to g; }"
	for _, tc := range []struct{ name, decl string }{
		{"inline", "feature g featured by Base::Anything;"},
		{"standalone", "feature g;\n\tfeaturing g by Base::Anything;"},
		{"owned/standalone", "class A { feature g; feature x = g; }\n\tfeaturing A::g by Base::Anything;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package P {\n\t" + tc.decl + "\n\t" + use + "\n}"
			if tc.name == "owned/standalone" {
				src = "package P {\n\t" + tc.decl + "\n}"
			}
			if errs := w8cLibraryErrorsIn(t, "<t>.kerml", src); len(errs) != 0 {
				t.Errorf("want no errors, got %v", errs)
			}
		})
	}
	// The owning type still restricts a feature that also declares Anything.
	src := "package P {\n\tclass A { feature g; }\n\tfeaturing A::g by Base::Anything;\n\tclassifier B { feature v = A::g; }\n}"
	if got := memberDiagnostics(t, "<t>.kerml", src, "feature-reference-featuring-types"); !slices.Equal(got, []string{"A::g"}) {
		t.Errorf("reported %v, want [A::g]", got)
	}
}

// A `featuring` declaration neither drops the featuring types a `member` chain takes from the first
// feature it chains nor makes a package-level feature inaccessible by naming Base::Anything.
func TestStandaloneFeaturingOnAChainAndByAnything(t *testing.T) {
	const reference, connector = "feature-reference-featuring-types", "connector-type-featuring"
	chain := "class A { feature f { feature g; } member feature h chains f.g; }\n\tfeaturing A::h by T;\n\t"
	for _, tc := range []struct {
		name, body, code string
		want             []string
	}{
		{"reference to a member chain from a T that is not an A", chain + "class B specializes T { feature v = A::h; }", reference, []string{"A::h"}},
		{"connector end at a member chain from a T that is not an A", chain + "class B specializes T { feature y; connector from y to A::h; }", connector, []string{"A::h"}},
		{"package-level reference to a feature featured by Anything", "feature g; featuring g by Base::Anything; feature v = g;", reference, nil},
		{"package-level connector to a feature featured by Anything", "feature g; feature h; featuring g by Base::Anything; connector c from g to h;", connector, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package P {\n\tclassifier T;\n\t" + tc.body + "\n}"
			if errs := w8cLibraryErrorsIn(t, "<t>.kerml", src); len(tc.want) == 0 && len(errs) != 0 {
				t.Fatalf("want no errors, got %v", errs)
			}
			if got := memberDiagnostics(t, "<t>.kerml", src, tc.code); !slices.Equal(got, tc.want) {
				t.Errorf("%s: reported %v, want %v", tc.code, got, tc.want)
			}
		})
	}
}
