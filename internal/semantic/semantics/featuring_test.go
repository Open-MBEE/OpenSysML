package semantics

import (
	"sort"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

const featuringFixture = `package F {
	private import Occurrences::*;
	feature top;
	class A { feature x; member feature m; member feature fm featured by B; }
	class B;
	class C specializes A {
		feature declared featured by B;
		feature h { feature k; }
		feature i subsets h { feature viaSubset redefines k; }
		feature j { feature unrelated; }
		feature chained chains h.k;
		class Inner { feature n; }
	}
	class Occ specializes Occurrence { var feature v; feature plain; }
	class Sub specializes Occ { var feature w { feature underVariable; } }
	class Holder { feature held : Occ; feature viaRef references held { feature inRef; } }
}
`

// featuringSymbol resolves a `::`-separated path below the fixture package.
func featuringSymbol(t *testing.T, root *symbols.Scope, path string) *symbols.Symbol {
	t.Helper()
	scope := root
	var sym *symbols.Symbol
	for _, name := range strings.Split("F::"+path, "::") {
		if scope == nil {
			t.Fatalf("%s: no scope at %s", path, name)
		}
		found, ok := scope.LookupLocal(name)
		if !ok {
			t.Fatalf("%s: %s not found", path, name)
		}
		sym, scope = found, found.Scope
	}
	return sym
}

func featuringNames(types []FeaturingType) string {
	names := make([]string, 0, len(types))
	for _, t := range types {
		switch {
		case t.IsAnything():
			names = append(names, "Anything")
		case t.Snapshots:
			names = append(names, "snapshots("+t.Type.Name+")")
		default:
			names = append(names, t.Type.Name)
		}
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// deriveFeatureFeaturingType (KerML 1.1 §8.3.3.3.4): the declared featuring types, the type a
// FeatureMembership implies (its snapshots for a variable feature) and the first chaining feature's.
func TestDerivedFeaturingTypes(t *testing.T) {
	want := map[string]string{
		"top":                   "",
		"A::x":                  "A",
		"A::m":                  "",
		"A::fm":                 "B",
		"C::declared":           "B,C",
		"C::h::k":               "h",
		"C::chained":            "C",
		"C::Inner::n":           "Inner",
		"Occ::v":                "snapshots(Occ)",
		"Occ::plain":            "Occ",
		"Sub::w::underVariable": "w",
	}
	for i, fixture := range reflectiveFixtures(t, "featuring.kerml", source.KindKerML, featuringFixture) {
		for path, names := range want {
			got := featuringNames(fixture.model.DerivedFeaturingTypes(featuringSymbol(t, fixture.root, path)))
			if got != names {
				t.Errorf("fixture %d: featuringType of %s = {%s}, want {%s}", i, path, got, names)
			}
		}
		if types := fixture.model.DerivedFeaturingTypes(featuringSymbol(t, fixture.root, "A")); types != nil {
			t.Errorf("fixture %d: a class has featuring types %v", i, types)
		}
	}
}

// Feature::canAccess (KerML 1.1 §8.3.3.3.4) walks the featuring types of featuring features: enclosing
// types' inherited features are reached, a nested classifier's owner is not, a variable's owning type is.
func TestCanAccess(t *testing.T) {
	cases := []struct {
		feature, target string
		want            bool
	}{
		{"C::declared", "A::x", true},
		{"C::h::k", "A::x", true},
		{"C::i::viaSubset", "C::h::k", true},
		{"C::j::unrelated", "C::h::k", false},
		{"C::Inner::n", "A::x", false},
		{"C::Inner::n", "top", true},
		{"top", "A::x", false},
		{"top", "A::m", true},
		{"A::fm", "A::x", false},
		{"Sub::w", "Occ::v", true},
		{"Sub::w", "Occ::plain", true},
		{"Sub::w::underVariable", "Occ::v", true},
		{"Sub::w::underVariable", "Occ::plain", true},
		{"Holder::viaRef::inRef", "Occ::v", true},
		{"Holder::viaRef::inRef", "Occ::plain", true},
		{"C::chained", "A::x", true},
		{"C::j::unrelated", "C::chained", true},
	}
	for i, fixture := range reflectiveFixtures(t, "featuring.kerml", source.KindKerML, featuringFixture) {
		for _, c := range cases {
			feature, target := featuringSymbol(t, fixture.root, c.feature), featuringSymbol(t, fixture.root, c.target)
			if got := fixture.model.CanAccess(feature, target); got != c.want {
				t.Errorf("fixture %d: %s canAccess %s = %v, want %v", i, c.feature, c.target, got, c.want)
			}
		}
	}
}

// validateRedefinitionFeaturingTypes (KerML 1.1 §8.3.3.3.8) compares the featuring types with
// Anything included, a variable feature's read as its owning type.
func TestRedefinitionFeaturingTypesDiffer(t *testing.T) {
	cases := []struct {
		redefining, redefined string
		want                  bool
	}{
		{"C::h", "A::x", true},
		{"A::m", "top", false},
		{"C::declared", "A::fm", true},
		{"A::fm", "A::fm", false},
		{"Sub::w", "Occ::v", true},
		{"Occ::v", "Occ::plain", true},
		{"Occ::plain", "Occ::v", true},
	}
	for i, fixture := range reflectiveFixtures(t, "featuring.kerml", source.KindKerML, featuringFixture) {
		for _, c := range cases {
			redefining, redefined := featuringSymbol(t, fixture.root, c.redefining), featuringSymbol(t, fixture.root, c.redefined)
			if got := fixture.model.RedefinitionFeaturingTypesDiffer(redefining, redefined); got != c.want {
				t.Errorf("fixture %d: %s vs %s differ = %v, want %v", i, c.redefining, c.redefined, got, c.want)
			}
		}
	}
}

// A standalone `featuring` declaration gives its feature the featuring type an inline `featured by`
// clause would (KerML 8.3.3.3.4 deriveFeatureFeaturingType), which 8.3.3.3.10 judges a subsetting by.
func TestFeaturingTypesReadStandaloneFeaturing(t *testing.T) {
	const src = `package F {
	classifier T;
	classifier U;
	feature plain;
	feature inline featured by T;
	feature standalone;
	featuring standalone by T;
	feature identified;
	featuring tf of identified by T;
	feature both featured by T;
	featuring both by U;
	featuring both by T;
	classifier A { member feature m; feature owned; }
	featuring A::m by T;
	featuring A::owned by T;
}
`
	want := map[string]string{
		"plain":      "",
		"inline":     "T",
		"standalone": "T",
		"identified": "T",
		"both":       "T,U",
		"A::m":       "T",
		"A::owned":   "A,T",
	}
	for i, fixture := range reflectiveFixtures(t, "standalone_featuring.kerml", source.KindKerML, src) {
		for path, names := range want {
			feature := featuringSymbol(t, fixture.root, path)
			if got := featuringNames(fixture.model.DerivedFeaturingTypes(feature)); got != names {
				t.Errorf("fixture %d: featuringType of %s = {%s}, want {%s}", i, path, got, names)
			}
		}
		declared := fixture.model.FeaturingTypes(featuringSymbol(t, fixture.root, "both"))
		if len(declared) != 2 || declared[0].Name != "T" || declared[1].Name != "U" {
			t.Errorf("fixture %d: FeaturingTypes(both) = %v, want T then U, each once", i, declared)
		}
	}
}

func TestDependentStandaloneFeaturing(t *testing.T) {
	const (
		first  = "featuring extension by Receiver;"
		second = "featuring sourceEdge of view::nested by Domain;"
		third  = "featuring targetEdge of dependent by view::nested;"
	)
	for _, tt := range []struct{ name, inline, featurings string }{
		{"inline", "featured by Receiver", second + third},
		{"forward", "", first + second + third},
		{"reverse", "", third + second + first},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := `package F {
				class Receiver;
				class Domain;
				feature receiver : Receiver;
				feature dependent;
				feature extension ` + tt.inline + ` { feature nested; }
				feature view subsets receiver.extension;
				` + tt.featurings + `
			}`
			for _, ready := range []bool{false, true} {
				m, root, r, doc := buildUnresolvedModel(t, "dependent.kerml", source.KindKerML, src)
				if ready {
					r.ResolveDocument("dependent.kerml", doc)
				}
				nested := featuringSymbol(t, root, "extension::nested")
				domain := featuringSymbol(t, root, "Domain")
				if got := m.StandaloneFeaturingTypes(nested); len(got) != 1 || got[0] != domain {
					t.Errorf("after document walk %v: standalone featuring types of nested = %v, want [Domain]", ready, got)
				}
				dependent := featuringSymbol(t, root, "dependent")
				if got := m.StandaloneFeaturingTypes(dependent); len(got) != 1 || got[0] != nested {
					t.Errorf("after document walk %v: standalone featuring types of dependent = %v, want [nested]", ready, got)
				}
				if !ready {
					r.ResolveDocument("dependent.kerml", doc)
				}
				if len(r.Diagnostics) != 0 {
					t.Errorf("after document walk %v: unexpected resolution diagnostics: %v", ready, r.Diagnostics)
				}
			}
		})
	}
}

func TestDependentStandaloneFeaturingThroughAlias(t *testing.T) {
	const src = `package F {
		class Receiver;
		class Domain;
		feature receiver : Receiver;
		feature extension { feature nested; }
		feature view subsets receiver.extension;
		feature dependent;
		alias Nested for view::nested;
		featuring Nested by Domain;
		featuring dependent by Nested;
		featuring extension by Receiver;
	}`
	m, root, r, doc := buildUnresolvedModel(t, "alias-featuring.kerml", source.KindKerML, src)
	nested := featuringSymbol(t, root, "extension::nested")
	domain := featuringSymbol(t, root, "Domain")
	if got := m.StandaloneFeaturingTypes(nested); len(got) != 1 || got[0] != domain {
		t.Errorf("standalone featuring types of nested = %v, want [Domain]", got)
	}
	if got := m.StandaloneFeaturingTypes(featuringSymbol(t, root, "dependent")); len(got) != 1 || got[0] != nested {
		t.Errorf("standalone featuring types of dependent = %v, want [nested]", got)
	}
	if got, ok := r.ResolveAliasTarget(featuringSymbol(t, root, "Nested")); !ok || got != nested {
		t.Errorf("alias after featuring lookup = %v, want nested", got)
	}
	r.ResolveDocument("alias-featuring.kerml", doc)
	if len(r.Diagnostics) != 0 {
		t.Errorf("unexpected resolution diagnostics: %v", r.Diagnostics)
	}
}

func TestDependentStandaloneFeaturingThroughShadowedAlias(t *testing.T) {
	const src = `package F {
		class Receiver;
		class Domain;
		feature receiver : Receiver;
		feature extension { feature nested; }
		feature view subsets receiver.extension;
		feature nested;
		package Inner {
			private import view::nested;
			alias Selected for nested;
			featuring Selected by Domain;
		}
		featuring extension by Receiver;
	}`
	m, root, r, doc := buildUnresolvedModel(t, "shadowed-featuring.kerml", source.KindKerML, src)
	outer := featuringSymbol(t, root, "nested")
	inner := featuringSymbol(t, root, "extension::nested")
	domain := featuringSymbol(t, root, "Domain")
	if got := m.StandaloneFeaturingTypes(outer); len(got) != 0 {
		t.Errorf("outer nested has standalone featuring types %v, want none", got)
	}
	if got := m.StandaloneFeaturingTypes(inner); len(got) != 1 || got[0] != domain {
		t.Errorf("imported nested has standalone featuring types %v, want [Domain]", got)
	}
	if got, ok := r.ResolveAliasTarget(featuringSymbol(t, root, "Inner::Selected")); !ok || got != inner {
		t.Errorf("Selected resolves to %v, want the imported nested", got)
	}
	r.ResolveDocument("shadowed-featuring.kerml", doc)
	if len(r.Diagnostics) != 0 {
		t.Errorf("unexpected resolution diagnostics: %v", r.Diagnostics)
	}
}

func TestConjugatedFeatureFeaturingTypes(t *testing.T) {
	const src = `package F {
		classifier Domain;
		feature original;
		feature inline conjugates original featured by Domain;
		feature standalone conjugates original;
		featuring standalone by Domain;
	}`
	m, root, r, doc := buildUnresolvedModel(t, "conjugated-featuring.kerml", source.KindKerML, src)
	r.ResolveDocument("conjugated-featuring.kerml", doc)
	if len(r.Diagnostics) != 0 {
		t.Fatalf("unexpected resolution diagnostics: %v", r.Diagnostics)
	}
	domain := featuringSymbol(t, root, "Domain")
	for _, name := range []string{"inline", "standalone"} {
		feature := featuringSymbol(t, root, name)
		if got := m.FeaturingTypes(feature); len(got) != 1 || got[0] != domain {
			t.Errorf("featuring types of %s = %v, want [Domain]", name, got)
		}
		if got := m.DerivedFeaturingTypes(feature); len(got) != 1 || got[0].Type != domain {
			t.Errorf("derived featuring types of %s = %v, want [Domain]", name, got)
		}
	}
}

func TestStandaloneFeaturingCyclesAndInvalidEnds(t *testing.T) {
	const src = `package F {
		class Receiver { feature probe; }
		class Domain;
		package NotAType;
		feature bridge;
		feature inline featured by Receiver;
		featuring bridge by Receiver;
		featuring invalidQualifiedEnd of bridge::probe by Domain;
		featuring invalidInlineQualifiedEnd of inline::probe by Domain;
		feature receiver : Receiver;
		feature extension { feature nested; }
		feature view subsets receiver.extension;
		featuring cycle of extension by view::nested;
		featuring wrongKind of extension by NotAType;
		featuring missingEnd of extension by Missing;
		featuring good of nestedInScope by Domain;
		feature nestedInScope;
	}`
	m, root, r, doc := buildUnresolvedModel(t, "invalid-featuring.kerml", source.KindKerML, src)
	r.ResolveDocument("invalid-featuring.kerml", doc)
	for _, name := range []string{"Receiver::probe", "extension"} {
		if got := m.StandaloneFeaturingTypes(featuringSymbol(t, root, name)); len(got) != 0 {
			t.Errorf("standalone featuring types of %s = %v, want none", name, got)
		}
	}
	if got := m.StandaloneFeaturingTypes(featuringSymbol(t, root, "nestedInScope")); len(got) != 1 || got[0] != featuringSymbol(t, root, "Domain") {
		t.Errorf("standalone featuring types of nestedInScope = %v, want [Domain]", got)
	}
	for _, name := range []string{"invalidQualifiedEnd", "invalidInlineQualifiedEnd", "cycle", "missingEnd"} {
		src, tgt := m.relationshipMemberEnds(featuringSymbol(t, root, name))
		if src != nil && tgt != nil {
			t.Errorf("%s unexpectedly resolves both ends: %v, %v", name, src, tgt)
		}
	}
}
