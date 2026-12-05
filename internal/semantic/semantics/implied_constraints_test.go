package semantics

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// impliedConstraintNames is the sorted, distinct constraints requiring the implied relationships of sym.
func impliedConstraintNames(t *testing.T, m *Model, sym *symbols.Symbol) []string {
	t.Helper()
	var out []string
	for _, rel := range append(slices.Clone(m.ImpliedRelationships(sym)), m.ImpliedMemberships(sym)...) {
		c, constrained, ok := m.ImpliedConstraint(rel)
		if !ok || constrained == nil {
			t.Fatalf("%s: implied %v relationship has no constraint", sym.Name, rel.Implicit.Kind)
		}
		out = append(out, c.Specification.String()+" "+c.Name)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func TestImpliedConstraintLibraryTargetsResolve(t *testing.T) {
	m, _ := buildModelWithStdlib(t, "package P;")
	seen := map[libraryConstraint]bool{}
	for _, c := range libraryConstraints {
		if m.libSymbol(c.target) == nil {
			t.Errorf("%s: library element %s does not resolve", c.name, c.target)
		}
		if seen[c] {
			t.Errorf("%s is listed twice for %s", c.name, c.target)
		}
		seen[c] = true
	}
}

func TestEveryIncludedImpliedRelationshipHasAConstraint(t *testing.T) {
	for name, kind := range impliedElementFixtures {
		t.Run(name, func(t *testing.T) {
			m, root := impliedFixtureModel(t, name, kind)
			m.IncludeImpliedRelationships()
			count := 0
			walkWithHeld(m, root, func(sym *symbols.Symbol) {
				for _, rel := range append(slices.Clone(m.ImpliedRelationships(sym)), m.ImpliedMemberships(sym)...) {
					count++
					c, constrained, ok := m.ImpliedConstraint(rel)
					if !ok || c.Name == "" || constrained == nil {
						t.Errorf("%s at %v: implied %v relationship has no constraint", sym.Name, sym.DeclSpan, rel.Implicit.Kind)
					}
				}
			})
			if count == 0 {
				t.Fatal("the fixture includes no implied relationship")
			}
		})
	}
}

func TestImpliedConstraintOfWrittenElements(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "c.sysml", source.KindSysML, `package P {
	part def V { attribute mass = 1; attribute size; part wheel; }
	attribute def A;
	occurrence def O { occurrence inner; }
	action def Act { in x; out y; }
	action def Sub :> Act { in x1; out y1; }
	requirement def R { subject s : V; }
	requirement def R2 :> R { subject s2; }
	variation part def Choice { variant part one; }
}`)
	m.IncludeImpliedRelationships()
	want := map[string][]string{
		"P::V":           {"SysML checkPartDefinitionSpecialization"},
		"P::A":           {"KerML checkDataTypeSpecialization"},
		"P::V::size":     {"KerML checkFeatureFeatureMembershipTypeFeaturing", "SysML checkAttributeUsageSpecialization"},
		"P::V::wheel":    {"KerML checkFeatureFeatureMembershipTypeFeaturing", "SysML checkPartUsageSubpartSpecialization"},
		"P::O::inner":    {"KerML checkFeatureFeatureMembershipTypeFeaturing", "SysML checkOccurrenceUsageSuboccurrenceSpecialization"},
		"P::Sub::x1":     {"KerML checkFeatureFeatureMembershipTypeFeaturing", "KerML checkFeatureParameterRedefinition"},
		"P::R2::s2":      {"KerML checkFeatureFeatureMembershipTypeFeaturing", "KerML checkFeatureParameterRedefinition"},
		"P::Choice::one": {"SysML checkPartUsageSpecialization", "SysML checkUsageVariationDefinitionSpecialization"},
	}
	for path, names := range want {
		if got := impliedConstraintNames(t, m, nestedSym(t, root, path)); !slices.Equal(got, names) {
			t.Errorf("%s: constraints %v, want %v", path, got, names)
		}
	}
	mass := impliedConstraintNames(t, m, nestedSym(t, root, "P::V::mass"))
	for _, name := range []string{"KerML checkFeatureValuationSpecialization", "KerML checkFeatureValueBindingConnector"} {
		if !slices.Contains(mass, name) {
			t.Errorf("P::V::mass: constraints %v lack %s", mass, name)
		}
	}
}

func TestImpliedConstraintOfKerMLFeatures(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "c.kerml", source.KindKerML, `package P {
	datatype D;
	class C { feature d : D; feature o : C; }
	struct S { feature s : S; }
	assoc Link { end feature a : C; end feature b : C; }
	assoc Sub specializes Link { end feature a1 : C; end feature b1 : C; }
}`)
	m.IncludeImpliedRelationships()
	want := map[string][]string{
		"P::D":    {"KerML checkDataTypeSpecialization"},
		"P::C::d": {"KerML checkFeatureDataValueSpecialization", "KerML checkFeatureFeatureMembershipTypeFeaturing"},
		"P::C::o": {"KerML checkFeatureFeatureMembershipTypeFeaturing", "KerML checkFeatureOccurrenceSpecialization"},
		"P::S::s": {"KerML checkFeatureFeatureMembershipTypeFeaturing", "KerML checkFeatureObjectSpecialization"},
	}
	for path, names := range want {
		if got := impliedConstraintNames(t, m, nestedSym(t, root, path)); !slices.Equal(got, names) {
			t.Errorf("%s: constraints %v, want %v", path, got, names)
		}
	}
	if got := impliedConstraintNames(t, m, nestedSym(t, root, "P::Sub::a1")); !slices.Contains(got, "KerML checkFeatureEndRedefinition") {
		t.Errorf("P::Sub::a1: constraints %v lack the end redefinition", got)
	}
}

func TestSatisfySubjectChainValueInvokesNothing(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "s.sysml", source.KindSysML, `package P {
	requirement def R;
	part site { part lidar; }
	part ctx { requirement r : R; satisfy r by site.lidar; }
}`)
	m.IncludeImpliedRelationships()
	checked := false
	walkWithHeld(m, root, func(sym *symbols.Symbol) {
		if !isSatisfySubjectChainValue(sym) {
			return
		}
		checked = true
		if function := m.ExpressionFunction(sym); function != nil {
			t.Errorf("the subject value invokes %s", function.Name)
		}
		for _, rel := range m.ImpliedRelationships(sym) {
			if _, _, ok := m.ImpliedConstraint(rel); !ok {
				t.Errorf("implied %v relationship has no constraint", rel.Implicit.Kind)
			}
		}
	})
	if !checked {
		t.Fatal("no satisfy subject chain value was visited")
	}
}

// What the result of a FeatureReferenceExpression subsets for its referent is required by the expression's
// rule, whether the result shares the expression's node (a satisfy subject's chain) or the referent is a library element.
func TestReferenceExpressionResultSpecializationIsTheExpressionsRule(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "r.sysml", source.KindSysML, `package P {
	requirement def R;
	part def A { part b; }
	part ctx { part a : A; requirement r : R; satisfy r by a.b; }
	part q { attribute w = Parts::parts; ref u = Occurrences::occurrences; attribute k = Base::dataValues; attribute l = w; }
}`)
	m.IncludeImpliedRelationships()
	const want = "checkFeatureReferenceExpressionResultSpecialization"
	checked := 0
	walkWithHeld(m, root, func(sym *symbols.Symbol) {
		if sym.Expr == nil || sym.Expr.Role != symbols.ExpressionResult || sym.Expr.Owner == nil ||
			expressionElementMetaclassName(sym.Expr.Owner) != "FeatureReferenceExpression" {
			return
		}
		for _, rel := range m.ImpliedRelationships(sym) {
			if rel.Implicit.Kind != ast.RelSubsets {
				continue
			}
			checked++
			c, constrained, ok := m.ImpliedConstraint(rel)
			if !ok || c.Name != want || c.Specification != KerML || constrained != sym {
				t.Errorf("result subsetting at %v is required by %s %s, want KerML %s of the result", sym.DeclSpan, c.Specification, c.Name, want)
			}
		}
	})
	if checked != 5 {
		t.Fatalf("%d result subsettings were checked, want 5", checked)
	}
}

func TestSpecificationVersionsAreTheManifests(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "project", "constraint-manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Specifications map[string]struct{ Name, Version string }
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	for key, spec := range map[string]Specification{"kerml": KerML, "sysml": SysML} {
		if got := manifest.Specifications[key]; got.Name != spec.String() || got.Version != spec.Version() {
			t.Errorf("%s: the manifest names %s %s, the constraints %s %s", key, got.Name, got.Version, spec, spec.Version())
		}
	}
}
