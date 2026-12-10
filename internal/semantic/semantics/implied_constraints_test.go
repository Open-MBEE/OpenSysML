package semantics

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
					if !ok || (c.Name == "") == (c.Clause == "") || constrained == nil {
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

// A type featuring is required by a type-featuring rule, whatever the featuring type is: the bounds of a
// multiplicity are featured by the library type that features their feature, not specialized from it.
func TestImpliedTypeFeaturingOfMultiplicityBoundsIsATypeFeaturingRule(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "f.kerml", source.KindKerML, `package F {
	feature f : Occurrences::Occurrence [1] featured by Occurrences::Occurrence;
	feature g : Occurrences::Occurrence [0..2] featured by Occurrences::Occurrence;
}`)
	m.IncludeImpliedRelationships()
	got := map[string]int{}
	walkWithHeld(m, root, func(sym *symbols.Symbol) {
		for _, rel := range m.ImpliedRelationships(sym) {
			if rel.Implicit.Kind != ast.RelFeaturedBy {
				continue
			}
			c, constrained, ok := m.ImpliedConstraint(rel)
			if !ok || constrained != sym || c.Specification != KerML || !strings.HasSuffix(c.Name, "TypeFeaturing") {
				t.Errorf("the type featuring of %v is required by %s %s", sym.DeclSpan, c.Specification, c.Name)
			}
			got[c.Name]++
		}
	})
	want := map[string]int{"checkMultiplicityTypeFeaturing": 2, "checkMultiplicityRangeExpressionTypeFeaturing": 3}
	if !maps.Equal(got, want) {
		t.Errorf("type featurings by rule: %v, want %v", got, want)
	}
}

// A source end written without a reference is attributed by the shape of its succession: a transition's
// to the transition's rule, stated of the transition, and a `then`'s to the clause of the shorthand.
func TestSuccessionSourceReferenceIsAttributedByItsShape(t *testing.T) {
	m, root := buildModelWithLibraryNamedKind(t, "s.sysml", source.KindSysML, `package P {
	attribute def Sig;
	action def Shorthand { action a1; action a2; first a1; then a2; }
	action def Declared { action a1; then action a2; }
	action def Guarded { action a1; decide d; succession g first d if true then a1; }
	state def Machine { state s1; state s2; transition t first s1 accept Sig then s2; }
}`)
	m.IncludeImpliedRelationships()
	transition := ImpliedConstraint{Specification: SysML, Name: "checkTransitionUsageSuccessionSourceSpecialization"}
	shorthand := ImpliedConstraint{Specification: SysML, Clause: "7.17.4 Succession Shorthands"}
	want := map[string]struct {
		constraint ImpliedConstraint
		metaclass  string
	}{
		"Shorthand": {shorthand, "SuccessionAsUsage"},
		"Declared":  {shorthand, "SuccessionAsUsage"},
		"Guarded":   {transition, "TransitionUsage"},
		"Machine":   {transition, "TransitionUsage"},
	}
	seen := map[string]bool{}
	var ends []*symbols.Symbol
	walkWithHeld(m, root, func(sym *symbols.Symbol) {
		if mc := m.MetaclassOf(sym); mc != nil && mc.Name == "SuccessionAsUsage" {
			ends = append(ends, m.SuccessionEndMembers(sym)...)
		}
	})
	for _, sym := range ends {
		if m.impliedSuccessionSourceEnd(sym) == nil {
			continue
		}
		owner := ""
		for at := sym; at != nil && owner == ""; at = m.ownerOf(at) {
			if _, ok := want[at.Name]; ok {
				owner = at.Name
			}
		}
		for _, rel := range m.ImpliedRelationships(sym) {
			if rel.Implicit.Kind != ast.RelReferences {
				continue
			}
			seen[owner] = true
			c, constrained, ok := m.ImpliedConstraint(rel)
			metaclass := ""
			if mc := m.MetaclassOf(constrained); mc != nil {
				metaclass = mc.Name
			}
			if !ok || c != want[owner].constraint || metaclass != want[owner].metaclass {
				t.Errorf("%s: the source reference is required by %+v of a %s, want %+v of a %s", owner, c, metaclass, want[owner].constraint, want[owner].metaclass)
			}
		}
	}
	if len(seen) != len(want) {
		t.Errorf("source references were found in %v, want one in each of %d owners", seen, len(want))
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
