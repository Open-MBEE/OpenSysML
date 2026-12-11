package semantics

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

func fqnsOf(m *Model, syms []*symbols.Symbol) string {
	names := make([]string, 0, len(syms))
	for _, s := range syms {
		names = append(names, m.fqnOf(s))
	}
	return strings.Join(names, " ")
}

// FeatureTypeSetWithImplied is KerML §8.3.3.3.4 deriveFeatureType over the
// implied specializations too: a part typed by an item definition is also typed
// by Parts::Part through the implied Parts::parts subsetting (SysML v2 §7.10).
func TestFeatureTypeSetWithImpliedReachesTheKindsBaseDefinition(t *testing.T) {
	const src = `package P {
	item def I;
	part def PD;
	part p : I;
	part r : PD;
	part s;
	item def J { part q : I; }
	attribute a : ScalarValues::Real;
}`
	m, root := libraryModelWithDoc(t, "implied-types.sysml", src)
	cases := []struct {
		path        string
		declared    string
		withImplied string
	}{
		{path: "P::p", declared: "P::I", withImplied: "P::I Parts::Part"},
		{path: "P::J::q", declared: "P::I", withImplied: "P::I Parts::Part"},
		{path: "P::r", declared: "P::PD", withImplied: "P::PD"},
		{path: "P::s", declared: "Parts::Part", withImplied: "Parts::Part"},
		{path: "P::a", declared: "ScalarValues::Real", withImplied: "ScalarValues::Real"},
	}
	for _, tc := range cases {
		sym := nestedSym(t, root, tc.path)
		if got := fqnsOf(m, m.FeatureTypeSet(sym)); got != tc.declared {
			t.Errorf("FeatureTypeSet(%s) = %q, want %q", tc.path, got, tc.declared)
		}
		if got := fqnsOf(m, m.FeatureTypeSetWithImplied(sym)); got != tc.withImplied {
			t.Errorf("FeatureTypeSetWithImplied(%s) = %q, want %q", tc.path, got, tc.withImplied)
		}
	}
}

// The reflective Feature::type reads a typed feature's implied subsettings too (KerML
// §8.3.3.3.4 deriveFeatureType) and stays unanswered where no typing is reached.
func TestReflectiveFeatureTypesUnionTheImpliedSubsettingsTypes(t *testing.T) {
	const src = `package P {
	item def I;
	part def PD;
	part p : I;
	part r : PD;
	part s;
	part def Owner { part q : I; part sub :> q; }
	action def A {
		action a;
		action b;
		succession named : A first a then b;
	}
	action def B :> A {
		succession redefines named first a then b;
	}
	variation part v : PD { variant r; }
	metadata def Note { ref cited; }
	metadata note : Note { cited = r; }
}`
	m, root := libraryModelWithDoc(t, "reflective-implied-types.sysml", src)
	for _, tc := range []struct{ path, want string }{
		{"P::p", "P::I Parts::Part"},
		{"P::r", "P::PD"},
		{"P::s", "Parts::Part"},
		{"P::Owner::sub", "P::I Parts::Part"},
		{"P::A::named", "P::A Occurrences::HappensBefore"},
		{"P::B::named", "P::A Occurrences::HappensBefore"},
		{"P::v::r", "P::PD"},
		{"P::note::cited", "Base::Anything"},
	} {
		types, ok := m.ReflectiveFeatureTypes(nestedSym(t, root, tc.path))
		if got := fqnsOf(m, types); !ok || got != tc.want {
			t.Errorf("ReflectiveFeatureTypes(%s) = %q, %t; want %q", tc.path, got, ok, tc.want)
		}
	}
}

// A bare variant and a minted flow end reference-subset a feature, so they carry the implied
// types that feature has (KerML §8.3.3.3.4 deriveFeatureType).
func TestReflectiveFeatureTypesFollowTheReferencedFeaturesImpliedTypes(t *testing.T) {
	const src = `package P {
	item def I;
	part p : I;
	variation part vp : I { variant p; }
	port def PD;
	part tank : I { port outlet : PD; }
	part engine : I { port inlet : PD; }
	part ctx { flow g from tank.outlet to engine.inlet; }
}`
	m, root := libraryModelWithDoc(t, "referenced-implied-types.sysml", src)
	const want = "P::I Parts::Part"
	subjects := []*symbols.Symbol{nestedSym(t, root, "P::vp::p")}
	ends, _ := m.OwnedConnectorEnds(nestedSym(t, root, "P::ctx::g"))
	if len(ends) != 2 {
		t.Fatalf("flow g has %d ends, want 2", len(ends))
	}
	subjects = append(subjects, ends...)
	for _, sym := range subjects {
		types, ok := m.ReflectiveFeatureTypes(sym)
		if got := fqnsOf(m, types); !ok || got != want {
			t.Errorf("ReflectiveFeatureTypes(%s) = %q, %v; want %q", m.fqnOf(sym), got, ok, want)
		}
	}
}
