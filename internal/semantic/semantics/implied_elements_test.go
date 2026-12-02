package semantics

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// impliedElementFixtures are the fixtures of the pilot's including export, by notation.
var impliedElementFixtures = map[string]source.Kind{
	"rows.kerml": source.KindKerML, "rows.sysml": source.KindSysML,
	"expressions.sysml": source.KindSysML, "triggers.sysml": source.KindSysML,
}

// walkWithHeld visits every element under root, the elements held for implied relationships included.
func walkWithHeld(m *Model, root *symbols.Scope, visit func(sym *symbols.Symbol)) {
	seen := map[*symbols.Symbol]bool{}
	var walk func(sym *symbols.Symbol)
	walk = func(sym *symbols.Symbol) {
		if sym == nil || seen[sym] {
			return
		}
		seen[sym] = true
		visit(sym)
		owned, _ := m.ReflectiveElements(sym, "ownedElement")
		owned = append(slices.Clone(owned), m.MultiplicityBounds(sym)...)
		if transitionSuccessionPart(sym) {
			owned = append(owned, m.SuccessionEndMembers(sym)...)
		}
		for _, child := range append(owned, impliedOwnedElements(m, sym)...) {
			if child.Implicit == nil {
				walk(child)
			}
		}
		for _, rel := range m.ImpliedRelationships(sym) {
			if m.ImpliedRelationshipOwning(rel.Implicit.Member) == rel {
				walk(rel.Implicit.Member)
			}
		}
	}
	root.WalkDeclarations(func(sym *symbols.Symbol) {
		if sym.OwnerScope == root {
			walk(sym)
		}
	})
}

func impliedFixtureModel(t *testing.T, name string, kind source.Kind) (*Model, *symbols.Scope) {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", "implied_relationships", name))
	if err != nil {
		t.Fatal(err)
	}
	return buildModelWithLibraryNamedKind(t, name, kind, string(src))
}

func reflectedBool(t *testing.T, m *Model, sym *symbols.Symbol, feature string) bool {
	t.Helper()
	value, ok := m.ReflectiveFeatureValue(sym, feature)
	if !ok || value.Kind != symbols.FilterValueBool {
		t.Fatalf("%s of %v is no Boolean", feature, symbols.KeyOf(sym))
	}
	return value.Bool
}

// Element::ownedRelationship holds no implied relationship and no element states
// isImpliedIncluded unless the model includes them (KerML 8.3.2.1).
func TestImpliedRelationshipsAreNotReflectedByDefault(t *testing.T) {
	for name, kind := range impliedElementFixtures {
		m, root := impliedFixtureModel(t, name, kind)
		walkWithHeld(m, root, func(sym *symbols.Symbol) {
			if sym.Inclusion != nil {
				return
			}
			if reflectedBool(t, m, sym, "isImpliedIncluded") {
				t.Errorf("%s: %v states isImpliedIncluded", name, symbols.KeyOf(sym))
			}
			for _, rel := range m.OwnedRelationships(sym) {
				if rel.ImpliedRelationship() {
					t.Errorf("%s: %v owns an implied relationship", name, symbols.KeyOf(sym))
				}
			}
		})
	}
}

// With implied relationships included, every element states isImpliedIncluded and owns all of its
// implied relationships after its written ones, each stating isImplied (validateElementIsImpliedIncluded).
func TestIncludedImpliedRelationshipsAreOwnedInOrder(t *testing.T) {
	for name, kind := range impliedElementFixtures {
		plain, plainRoot := impliedFixtureModel(t, name, kind)
		written := map[symbols.ElementKey][]symbols.ElementKey{}
		// No two elements share a key: a branch action and its wrapper, and the multiplicities of a flow's ends, have their own.
		elements := map[symbols.ElementKey]int{}
		walkWithHeld(plain, plainRoot, func(sym *symbols.Symbol) {
			elements[symbols.KeyOf(sym)]++
			for _, rel := range plain.OwnedRelationships(sym) {
				written[symbols.KeyOf(sym)] = append(written[symbols.KeyOf(sym)], symbols.KeyOf(rel))
			}
		})
		m, root := impliedFixtureModel(t, name, kind)
		m.IncludeImpliedRelationships()
		keys := map[symbols.ElementKey]bool{}
		implied := 0
		walkWithHeld(m, root, func(sym *symbols.Symbol) {
			key := symbols.KeyOf(sym)
			if !reflectedBool(t, m, sym, "isImpliedIncluded") {
				t.Errorf("%s: %v does not state isImpliedIncluded", name, key)
			}
			if elements[key] > 1 {
				t.Errorf("%s: %d elements share the identity %v", name, elements[key], key)
				elements[key] = 1
			}
			var stated []symbols.ElementKey
			var relationships, memberships []*symbols.Symbol
			for _, rel := range m.OwnedRelationships(sym) {
				if keys[symbols.KeyOf(rel)] {
					t.Errorf("%s: two relationships share the identity %v", name, symbols.KeyOf(rel))
				}
				keys[symbols.KeyOf(rel)] = true
				if reflectedBool(t, m, rel, "isImplied") != rel.ImpliedRelationship() {
					t.Errorf("%s: isImplied of %v disagrees with what it is", name, symbols.KeyOf(rel))
				}
				switch {
				case !rel.ImpliedRelationship():
					stated = append(stated, symbols.KeyOf(rel))
					if len(relationships) != 0 || len(memberships) != 0 {
						t.Errorf("%s: %v owns a written relationship after an implied one", name, key)
					}
				case rel.Implicit.Form == symbols.ImplicitMembership:
					memberships = append(memberships, rel)
				default:
					relationships = append(relationships, rel)
				}
				if rel.ImpliedRelationship() {
					implied++
					if owner, _ := m.ReflectiveElements(rel, "owningRelatedElement"); len(owner) != 1 || owner[0] != sym {
						t.Errorf("%s: %v is not owned by the element it is implied of", name, symbols.KeyOf(rel))
					}
				}
			}
			if sym.Inclusion == nil && !slices.Equal(stated, written[key]) {
				t.Errorf("%s: including implied relationships moves the written relationships of %v", name, key)
			}
			if !slices.Equal(relationships, m.ImpliedRelationships(sym)) {
				t.Errorf("%s: %v does not own its implied relationships in order", name, key)
			}
			if !slices.Equal(memberships, m.ImpliedMemberships(sym)) {
				t.Errorf("%s: %v does not own its implied memberships in order", name, key)
			}
			if sym.Inclusion != nil {
				// A held element is owned by the relationship targeting it, or through a membership.
				owning := m.OwningRelationship(sym)
				if owning == nil || !owning.ImpliedRelationship() || owning.Implicit.Member != sym ||
					!slices.Contains(m.OwnedRelationships(sym.Inclusion.Owner), owning) {
					t.Errorf("%s: no implied relationship of its owner owns %v", name, key)
				}
				holder := sym.Inclusion.Owner
				if owning != nil && owning.Implicit.Form != symbols.ImplicitMembership {
					holder = owning
				}
				if owned, _ := m.ReflectiveElements(holder, "ownedElement"); !slices.Contains(owned, sym) {
					t.Errorf("%s: %v is no ownedElement of what owns it", name, key)
				}
				if owner, _ := m.ReflectiveElements(sym, "owner"); len(owner) != 1 || owner[0] != sym.Inclusion.Owner {
					t.Errorf("%s: the owner of %v is not the element it is held for", name, key)
				}
			}
		})
		if implied == 0 {
			t.Errorf("%s: no implied relationship was reached", name)
		}
		// Identity is a function of the source alone: a second model gives every relationship the same key.
		again, againRoot := impliedFixtureModel(t, name, kind)
		again.IncludeImpliedRelationships()
		walkWithHeld(again, againRoot, func(sym *symbols.Symbol) {
			if elements[symbols.KeyOf(sym)] > 1 {
				return
			}
			for _, rel := range again.OwnedRelationships(sym) {
				if !keys[symbols.KeyOf(rel)] {
					t.Errorf("%s: %v is identified differently by a second model", name, symbols.KeyOf(rel))
				}
				delete(keys, symbols.KeyOf(rel))
			}
		})
		if len(keys) != 0 {
			t.Errorf("%s: a second model misses %d relationships", name, len(keys))
		}
	}
}

// With implied relationships included, the properties derived from them answer from the same
// elements: a held chain's chaining, a held connector's ends, featuringType, crossFeature.
func TestIncludedImpliedRelationshipsDeriveTheirProperties(t *testing.T) {
	seen := map[string]int{}
	for name, kind := range impliedElementFixtures {
		m, root := impliedFixtureModel(t, name, kind)
		m.IncludeImpliedRelationships()
		elements := func(sym *symbols.Symbol, feature string) []*symbols.Symbol {
			out, _ := m.ReflectiveElements(sym, feature)
			return out
		}
		walkWithHeld(m, root, func(sym *symbols.Symbol) {
			key := symbols.KeyOf(sym)
			if links := m.impliedChainingFeatures(sym); links != nil {
				seen["chain"]++
				if !slices.Equal(elements(sym, "chainingFeature"), links) || len(elements(sym, "ownedFeatureChaining")) != len(links) {
					t.Errorf("%s: held chain %v does not reflect its %d chaining features", name, key, len(links))
				}
			}
			if ends, _, ok := m.ImpliedBinding(sym); ok {
				seen["connector"]++
				if !reflectedBool(t, m, sym, "isImplied") {
					t.Errorf("%s: implied binding connector %v does not state isImplied", name, key)
				}
				if !slices.Equal(elements(sym, "connectorEnd"), ends[:]) || !slices.Equal(elements(sym, "ownedEndFeature"), ends[:]) {
					t.Errorf("%s: implied binding connector %v does not reflect its ends", name, key)
				}
				for _, end := range ends {
					if !reflectedBool(t, m, end, "isEnd") {
						t.Errorf("%s: end %v of an implied binding connector is no end", name, symbols.KeyOf(end))
					}
				}
			}
			// featuringType answers what is derived, a held chain's first link's types among them.
			derived := slices.Clone(m.FeaturingTypes(sym))
			for _, featuring := range m.DerivedFeaturingTypes(sym) {
				if target := m.featuringElement(featuring); target != nil && !slices.Contains(derived, target) {
					derived = append(derived, target)
				}
			}
			reflected := elements(sym, "featuringType")
			if (len(derived) != 0 || sym.Inclusion != nil) && !slices.Equal(reflected, derived) {
				t.Errorf("%s: featuringType of %v is not what is derived for it", name, key)
			}
			if links := m.impliedChainingFeatures(sym); len(links) > 0 {
				first := elements(links[0], "featuringType")
				if len(first) != 0 {
					seen["featured chain"]++
				}
				for _, featuring := range first {
					if !slices.Contains(reflected, featuring) {
						t.Errorf("%s: held chain %v lacks a featuringType of its first link", name, key)
					}
				}
			}
			if m.ImpliedRelationshipOwning(sym) != nil {
				seen["relationship-owned"]++
				if slices.Contains(elements(sym, "featuringType"), sym.Inclusion.Owner) {
					t.Errorf("%s: %v is featured by the element it is held for", name, key)
				}
			}
			for _, rel := range m.ImpliedRelationships(sym) {
				switch m.implicitMetaclassName(rel) {
				case "TypeFeaturing":
					seen["featuring"]++
					if !slices.Contains(elements(sym, "featuringType"), rel.Implicit.Member) {
						t.Errorf("%s: featuringType of %v omits its implied TypeFeaturing's", name, key)
					}
				case "CrossSubsetting":
					seen["crossing"]++
					if len(elements(sym, "crossFeature")) != 1 {
						t.Errorf("%s: %v has an implied CrossSubsetting and no crossFeature", name, key)
					}
				}
			}
		})
	}
	for _, kind := range []string{"chain", "connector", "featuring", "crossing", "relationship-owned", "featured chain"} {
		if seen[kind] == 0 {
			t.Errorf("no fixture exercises a %s", kind)
		}
	}
}

// A declared `featured by Base::Anything` stays a featuringType beside another declared type
// when implied relationships are included, as it is by default.
func TestIncludedImpliedRelationshipsKeepDeclaredAnythingFeaturing(t *testing.T) {
	const src = "package P { classifier C; feature f featured by Base::Anything, C { feature x; } feature h subsets f.x; }"
	names := func(included bool) []string {
		m, root := buildModelWithLibraryNamedKind(t, "anything.kerml", source.KindKerML, src)
		if included {
			m.IncludeImpliedRelationships()
		}
		var out []string
		walkWithHeld(m, root, func(sym *symbols.Symbol) {
			if sym.Name != "f" {
				return
			}
			featuring, _ := m.ReflectiveElements(sym, "featuringType")
			for _, t := range featuring {
				out = append(out, t.Name)
			}
		})
		return out
	}
	plain, included := names(false), names(true)
	if !slices.Equal(plain, []string{"Anything", "C"}) || !slices.Equal(included, plain) {
		t.Errorf("featuringType: by default %v, with implied relationships %v", plain, included)
	}
	// The chain f.x takes the featuring types of f, its first chaining feature.
	m, root := buildModelWithLibraryNamedKind(t, "anything.kerml", source.KindKerML, src)
	m.IncludeImpliedRelationships()
	chains := 0
	walkWithHeld(m, root, func(sym *symbols.Symbol) {
		for _, rel := range m.OwnedRelationships(sym) {
			for _, target := range elementsOf(m, rel, "target") {
				if len(m.ChainingFeatures(target)) == 0 {
					continue
				}
				chains++
				var got []string
				for _, t := range elementsOf(m, target, "featuringType") {
					got = append(got, t.Name)
				}
				if !slices.Equal(got, plain) {
					t.Errorf("featuringType of the chain f.x: %v, want %v", got, plain)
				}
			}
		}
	})
	if chains == 0 {
		t.Error("no chain was reached")
	}

	// A value expression at package level has no featuring type, so a chain through it takes
	// none from it: not the feature with the value, which only owns the expression.
	m, root = buildModelWithLibraryNamedKind(t, "value.kerml", source.KindKerML, "package P { feature v = 1 + 2; }")
	m.IncludeImpliedRelationships()
	chains = 0
	walkWithHeld(m, root, func(sym *symbols.Symbol) {
		if m.impliedChainingFeatures(sym) == nil {
			return
		}
		chains++
		var derived []*symbols.Symbol
		for _, featuring := range m.DerivedFeaturingTypes(sym) {
			derived = append(derived, m.featuringElement(featuring))
		}
		featuring := elementsOf(m, sym, "featuringType")
		if !slices.Equal(featuring, derived) || slices.ContainsFunc(featuring, func(t *symbols.Symbol) bool { return t.Name == "v" }) {
			t.Errorf("the featuring types of a binding chain of v are not the %d derived for it", len(derived))
		}
	})
	if chains == 0 {
		t.Error("no binding chain was reached")
	}
}

func elementsOf(m *Model, sym *symbols.Symbol, feature string) []*symbols.Symbol {
	out, _ := m.ReflectiveElements(sym, feature)
	return out
}
