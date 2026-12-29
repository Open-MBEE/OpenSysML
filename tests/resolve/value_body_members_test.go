package resolve_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// A feature valued by a body expression, with no specialization or direction of its own,
// specializes the value's result, which specializes the body (KerML 8.3.3.3.4
// checkFeatureValuationSpecialization, 8.3.4.8.5
// checkFeatureReferenceExpressionResultSpecialization, 8.4.4.9.3), so a chain through the
// feature reads the body's public members at any depth and through another valued feature.
func TestChainThroughBodyValuedFeatureReadsTheBodysMembers(t *testing.T) {
	got := resolvedWithModel(t, `package N {
	part def Vehicle { part mount; }
	part vehicle : Vehicle {
		mount = { part pin { attribute d = 3; } part clip; private part hidden; };
		withParam = { in k; part q; k };
		viaOther = mount;
	}
	part redefining { :>> vehicle.mount.pin; }
	part subsetting { ref r :> vehicle.mount.pin.d; }
	part second { ref r :> vehicle.mount.clip; }
	part parameterized { ref r :> vehicle.withParam.q; }
	part throughValue { ref r :> vehicle.viaOther.pin; }
	attribute read = vehicle.mount.pin.d;
	part hiddenMember { ref r :> vehicle.mount.hidden; }
	part missingMember { ref r :> vehicle.mount.missing; }
}`)
	want := []string{"unresolved member: hidden", "unresolved member: missing"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics = %q, want %q", got, want)
	}
}

// The valuation implies no specialization for a feature that declares one, is directed, or holds
// the value as a default, so none of them inherits the body's members.
func TestBodyValuedFeatureWithoutValuationSpecializationReadsNoBodyMembers(t *testing.T) {
	got := resolvedWithModel(t, `package N {
	part def Vehicle { part mount; }
	part vehicle : Vehicle {
		typed : Vehicle = { part a; };
		:>> mount = { part b; };
		defaulted default { part c; };
	}
	action act { in directed = { part d; }; }
	part viaTyped { ref r :> vehicle.typed.a; }
	part viaRedefinition { ref r :> vehicle.mount.b; }
	part viaDefault { ref r :> vehicle.defaulted.c; }
	part viaDirected { ref r :> act.directed.d; }
}`)
	want := []string{"unresolved member: a", "unresolved member: b", "unresolved member: c", "unresolved member: d"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics = %q, want %q", got, want)
	}
}

// A member the feature declares itself hides the one of that name its value's body holds, for the
// feature and for whatever inherits from it; the body's other members are still inherited.
func TestDeclaredMemberHidesTheValueBodysMemberOfItsName(t *testing.T) {
	got := resolvedWithModel(t, `package N {
	part base = { part pin { part inBody; } part extra; } { part pin { part declared; } }
	part sub :> base;
	part own { ref r :> base.pin.declared; }
	part inherited { ref r :> sub.pin.declared; }
	part other { ref r :> sub.extra; }
	part hiddenOwn { ref r :> base.pin.inBody; }
	part hiddenInherited { ref r :> sub.pin.inBody; }
}`)
	want := []string{"unresolved member: inBody", "unresolved member: inBody"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics = %q, want %q", got, want)
	}
}

// The members enumerated for a feature are the ones a lookup by name answers: the public members of
// the body it is valued with are among them, for the feature and for one that inherits from it.
func TestMembersOfABodyValuedFeatureListTheBodysMembers(t *testing.T) {
	p := parser.New(source.New("app.sysml", []byte(`package N {
	part mount = { part pin; private part hidden; attribute d = 3; } { part own; }
	part sub :> mount;
	part typed : N::T = { part unread; };
	part def T;
}`)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	idx := libs.NewModelIndex()
	idx.AddDocument("app.sysml", root)
	idx.ExpandWildcardImports()
	r := resolve.New(idx)
	model := semantics.NewModel(r)
	r.SetModel(model)
	r.ResolveDocument("app.sysml", root)

	for _, tc := range []struct {
		owner string
		want  []string
		lacks []string
	}{
		{"N::mount", []string{"own", "pin", "d"}, []string{"hidden"}},
		{"N::sub", []string{"own", "pin", "d"}, []string{"hidden"}},
		{"N::typed", nil, []string{"unread"}},
	} {
		syms := idx.LookupQualified(tc.owner)
		if len(syms) != 1 {
			t.Fatalf("%s: %d symbols", tc.owner, len(syms))
		}
		listed := map[string]bool{}
		for _, member := range model.MembersOf(syms[0]) {
			listed[model.EffectiveNameOf(member)] = true
		}
		names := map[string]bool{}
		for _, name := range model.MemberNames(syms[0]) {
			names[name] = true
		}
		for _, name := range tc.want {
			if _, ok := model.LookupMember(syms[0], name); !ok || !listed[name] || !names[name] {
				t.Errorf("%s: member %s: looked up %v, listed %v, named %v", tc.owner, name, ok, listed[name], names[name])
			}
		}
		for _, name := range tc.lacks {
			if _, ok := model.LookupMember(syms[0], name); ok || listed[name] {
				t.Errorf("%s: %s is a member: looked up %v, listed %v", tc.owner, name, ok, listed[name])
			}
		}
	}
}
