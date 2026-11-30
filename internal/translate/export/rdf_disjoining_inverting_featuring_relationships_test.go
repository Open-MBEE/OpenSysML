package export

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

const ownedEndSource = `package K {
	classifier A { feature q : B; }
	classifier B;
	classifier X disjoint from A, B;
	feature f : A;
	feature g : B inverse of f;
	feature h featured by A, B;
	feature k disjoint from f.q;
}
`

// Each target of `disjoint from`, `inverse of` and `featured by` is a relationship the declared
// element owns, in target order (KerML.xtext OwnedDisjoining, OwnedFeatureInverting, OwnedTypeFeaturing).
func TestDisjoiningInvertingAndFeaturingClausesMaterializeOneRelationshipEach(t *testing.T) {
	graph := typeOperandGraph(t, ownedEndSource)
	for _, c := range []struct {
		owner, metaclass, suffix, source, owning, target, owned string
		targets                                                 []string
	}{
		{"K__X", "Disjoining", "_dj", "typeDisjoined", pOwningType, "disjoiningType", "ownedDisjoining", []string{"K__A", "K__B"}},
		{"K__g", "FeatureInverting", "_iv", "featureInverted", pOwningFeature, "invertingFeature", "ownedFeatureInverting", []string{"K__f"}},
		{"K__h", "TypeFeaturing", "_tf", "featureOfType", "owningFeatureOfType", "featuringType", "ownedTypeFeaturing", []string{"K__A", "K__B"}},
	} {
		owner := elmt(c.owner)
		relations := ownedRelationsOf(graph, owner, c.metaclass)
		if owned := graph.Objects(owner, rdf.SysML+c.owned); len(relations) != len(c.targets) || len(owned) != len(relations) {
			t.Fatalf("%s owns the %ss %v (%s %v), want one per target", c.owner, c.metaclass, relations, c.owned, owned)
		}
		for i, target := range c.targets {
			if relations[i] != elmt(c.owner+c.suffix+string(rune('0'+i))) {
				t.Errorf("%s's %s %d is %s", c.owner, c.metaclass, i, relations[i].Value)
			}
			assertReaches(t, graph, relations[i], owner, c.source, c.owning, pSource, pOwningRelatedElement)
			assertReaches(t, graph, relations[i], elmt(target), c.target, pTarget)
		}
	}
	// A chain target is the chain Feature its Disjoining owns (KerML.xtext OwnedDisjoining, OwnedFeatureChain).
	disjoinings := ownedRelationsOf(graph, elmt("K__k"), "Disjoining")
	if len(disjoinings) != 1 {
		t.Fatalf("k owns the Disjoinings %v, want one", disjoinings)
	}
	assertReaches(t, graph, disjoinings[0], rdf.ExpressionIRI(elmt("K__k"), "chain0"), "disjoiningType", pOwnedRelatedElement)
	// A keyword-first TypeFeaturing states featuringType as its own end, and owns no other for it.
	standalone := typeOperandGraph(t, "package K {\n\tclassifier B;\n\tfeature g;\n\tfeaturing T of g by B;\n}\n")
	if owned := ownedRelationsOf(standalone, elmt("K__T"), "TypeFeaturing"); len(owned) != 0 {
		t.Errorf("the TypeFeaturing T owns the TypeFeaturings %v, want none", owned)
	}
	notation, err := ToSysML(graph)
	if err != nil {
		t.Fatalf("ToSysML: %v", err)
	}
	for _, clause := range []string{"X disjoint from A, B", "g : B inverse of f", "h featured by A, B", "k disjoint from f.q"} {
		if !strings.Contains(string(notation), clause) {
			t.Errorf("the graph alone does not write `%s`:\n%s", clause, notation)
		}
	}
}

// A relationship that disagrees with the collapsed clause beside it, or that is missing while
// its sibling is stated, is refused rather than decided by the collapsed form.
func TestDisjoiningInvertingAndFeaturingDisagreementIsRefused(t *testing.T) {
	second := elmt("K__X_dj1")
	for name, edit := range map[string]func(graph *rdf.Graph) *rdf.Graph{
		"an edited disjoiningType": func(graph *rdf.Graph) *rdf.Graph {
			return replacingObject(graph, second, "disjoiningType", elmt("K__X"))
		},
		"an edited invertingFeature": func(graph *rdf.Graph) *rdf.Graph {
			return replacingObject(graph, elmt("K__g_iv0"), "invertingFeature", elmt("K__h"))
		},
		"an edited featuringType": func(graph *rdf.Graph) *rdf.Graph {
			return replacingObject(graph, elmt("K__h_tf1"), "featuringType", elmt("K__X"))
		},
		"an edited typeDisjoined": func(graph *rdf.Graph) *rdf.Graph {
			return replacingObject(graph, second, "typeDisjoined", elmt("K__B"))
		},
		"a removed Disjoining": func(graph *rdf.Graph) *rdf.Graph {
			out := rdf.NewGraph()
			for _, triple := range graph.Triples() {
				if triple.Subject != second && triple.Object != second {
					out.AddTriple(triple)
				}
			}
			return out
		},
	} {
		if notation, err := ToSysML(edit(typeOperandGraph(t, ownedEndSource))); err == nil {
			t.Errorf("%s is written back, want it refused:\n%s", name, notation)
		}
	}
}

// An element-form document from another tool states the relationships by their standard ends
// alone; reading it derives the clause each owner's head writes.
func TestExternalDisjoiningInvertingAndFeaturingElementsDeriveTheOwnerClause(t *testing.T) {
	const doc = `[
		{"@type":"Package","@id":"k","declaredName":"K","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_a"},{"@id":"m_x"},{"@id":"m_f"},{"@id":"m_g"}]},
		{"@type":"OwningMembership","@id":"m_a","isImpliedIncluded":false,"memberElement":{"@id":"a"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"OwningMembership","@id":"m_x","isImpliedIncluded":false,"memberElement":{"@id":"x"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"OwningMembership","@id":"m_f","isImpliedIncluded":false,"memberElement":{"@id":"f"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"OwningMembership","@id":"m_g","isImpliedIncluded":false,"memberElement":{"@id":"g"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"Classifier","@id":"a","declaredName":"A","isImpliedIncluded":false},
		{"@type":"Feature","@id":"f","declaredName":"f","isImpliedIncluded":false},
		{"@type":"Classifier","@id":"x","declaredName":"X","isImpliedIncluded":false,
		 "ownedRelationship":[{"@id":"d"}]},
		{"@type":"Disjoining","@id":"d","isImpliedIncluded":false,
		 "typeDisjoined":{"@id":"x"},"disjoiningType":{"@id":"a"},"owningRelatedElement":{"@id":"x"}},
		{"@type":"Feature","@id":"g","declaredName":"g","isImpliedIncluded":false,
		 "ownedRelationship":[{"@id":"i"},{"@id":"t"}]},
		{"@type":"FeatureInverting","@id":"i","isImpliedIncluded":false,
		 "featureInverted":{"@id":"g"},"invertingFeature":{"@id":"f"},"owningRelatedElement":{"@id":"g"}},
		{"@type":"TypeFeaturing","@id":"t","isImpliedIncluded":false,
		 "featureOfType":{"@id":"g"},"featuringType":{"@id":"a"},"owningRelatedElement":{"@id":"g"}}
	]`
	normative := deriveToolkitGraph(t, []byte(doc))
	for _, want := range []struct{ owner, clause, target string }{
		{"x", "disjointFrom", "a"}, {"g", "inverseOf", "f"}, {"g", "featuringType", "a"},
	} {
		got := objects(normative, elmt(want.owner).Value, want.clause)
		if len(got) != 1 || got[0] != elmt(want.target) {
			t.Errorf("%s %s = %v, want %s", want.owner, want.clause, got, want.target)
		}
	}
}

// The graph alone writes the clauses in the order the head spelled them, not the canonical one.
func TestDisjoiningInvertingAndFeaturingClausesKeepTheirSpelledOrder(t *testing.T) {
	for _, want := range []string{
		"h featured by A inverse of f disjoint from g",
		"h inverse of f disjoint from g featured by A",
		"h disjoint from g featured by A inverse of f",
	} {
		graph := typeOperandGraph(t, "package K {\n\tclassifier A;\n\tfeature f; feature g;\n\tfeature "+want+";\n}\n")
		notation, err := ToSysML(graph)
		if err != nil {
			t.Fatalf("ToSysML: %v", err)
		}
		if !strings.Contains(string(notation), want) {
			t.Errorf("the graph alone does not write `%s`:\n%s", want, notation)
		}
	}
}

// An element-form document states a nested feature's derived featuringType, its owning type
// included; only the TypeFeaturing the feature owns is its `featured by` clause.
func TestExternalDerivedFeaturingTypeIsNotAFeaturedByClause(t *testing.T) {
	const doc = `[
		{"@type":"Package","@id":"k","declaredName":"K","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_a"},{"@id":"m_b"}]},
		{"@type":"OwningMembership","@id":"m_a","isImpliedIncluded":false,"memberElement":{"@id":"a"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"OwningMembership","@id":"m_b","isImpliedIncluded":false,"memberElement":{"@id":"b"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"Classifier","@id":"a","declaredName":"A","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_h"},{"@id":"m_n"}]},
		{"@type":"Classifier","@id":"b","declaredName":"B","isImpliedIncluded":false},
		{"@type":"FeatureMembership","@id":"m_h","isImpliedIncluded":false,"memberElement":{"@id":"h"},"membershipOwningNamespace":{"@id":"a"}},
		{"@type":"FeatureMembership","@id":"m_n","isImpliedIncluded":false,"memberElement":{"@id":"n"},"membershipOwningNamespace":{"@id":"a"}},
		{"@type":"Feature","@id":"n","declaredName":"n","isImpliedIncluded":false,"featuringType":[{"@id":"a"}]},
		{"@type":"Feature","@id":"h","declaredName":"h","isImpliedIncluded":false,
		 "featuringType":[{"@id":"a"},{"@id":"b"}],"ownedRelationship":[{"@id":"t"}]},
		{"@type":"TypeFeaturing","@id":"t","isImpliedIncluded":false,
		 "featureOfType":{"@id":"h"},"featuringType":{"@id":"b"},"owningRelatedElement":{"@id":"h"}}
	]`
	normative := deriveToolkitGraph(t, []byte(doc))
	if got := objects(normative, elmt("h").Value, "featuringType"); len(got) != 1 || got[0] != elmt("b") {
		t.Errorf("h featuringType = %v, want b alone", got)
	}
	if got := objects(normative, elmt("n").Value, "featuringType"); len(got) != 0 {
		t.Errorf("n featuringType = %v, want none", got)
	}
}

// A sparse membership names its feature by ownedMemberFeature alone; the owning type it gives
// the feature is still derived, and a root connector's is the type that owns the features it relates.
func TestExternalFeaturingTypeDerivedThroughSparseEndsIsNotAFeaturedByClause(t *testing.T) {
	const doc = `[
		{"@type":"Package","@id":"k","declaredName":"K","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_a"},{"@id":"m_c"}]},
		{"@type":"OwningMembership","@id":"m_a","isImpliedIncluded":false,"memberElement":{"@id":"a"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"OwningMembership","@id":"m_c","isImpliedIncluded":false,"memberElement":{"@id":"c"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"Classifier","@id":"a","declaredName":"A","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_x"},{"@id":"m_y"}]},
		{"@type":"FeatureMembership","@id":"m_x","isImpliedIncluded":false,"ownedMemberFeature":{"@id":"x"},"membershipOwningNamespace":{"@id":"a"}},
		{"@type":"FeatureMembership","@id":"m_y","isImpliedIncluded":false,"ownedMemberFeature":{"@id":"y"},"membershipOwningNamespace":{"@id":"a"}},
		{"@type":"Feature","@id":"x","declaredName":"x","isImpliedIncluded":false,"featuringType":[{"@id":"a"}]},
		{"@type":"Feature","@id":"y","declaredName":"y","isImpliedIncluded":false,"featuringType":[{"@id":"a"}]},
		{"@type":"Connector","@id":"c","declaredName":"c","isImpliedIncluded":false,
		 "featuringType":[{"@id":"a"}],"relatedFeature":[{"@id":"x"},{"@id":"y"}]}
	]`
	normative := deriveToolkitGraph(t, []byte(doc))
	for _, feature := range []string{"x", "y", "c"} {
		if got := objects(normative, elmt(feature).Value, "featuringType"); len(got) != 0 {
			t.Errorf("%s featuringType = %v, want none", feature, got)
		}
	}
}

// A connector's endpoint default holds only where no type owns it and no TypeFeaturing features
// it (KerML checkConnectorTypeFeaturing): beside either, the type its ends share is a statement.
func TestExternalConnectorFeaturingTypeIsStatedBesideAnOwningTypeOrADeclaration(t *testing.T) {
	const doc = `[
		{"@type":"Package","@id":"k","declaredName":"K","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_a"},{"@id":"m_b"},{"@id":"m_d"}]},
		{"@type":"OwningMembership","@id":"m_a","isImpliedIncluded":false,"memberElement":{"@id":"a"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"OwningMembership","@id":"m_b","isImpliedIncluded":false,"memberElement":{"@id":"b"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"OwningMembership","@id":"m_d","isImpliedIncluded":false,"memberElement":{"@id":"d"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"Classifier","@id":"a","declaredName":"A","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_x"},{"@id":"m_y"}]},
		{"@type":"Classifier","@id":"b","declaredName":"B","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_c"}]},
		{"@type":"FeatureMembership","@id":"m_x","isImpliedIncluded":false,"memberElement":{"@id":"x"},"membershipOwningNamespace":{"@id":"a"}},
		{"@type":"FeatureMembership","@id":"m_y","isImpliedIncluded":false,"memberElement":{"@id":"y"},"membershipOwningNamespace":{"@id":"a"}},
		{"@type":"FeatureMembership","@id":"m_c","isImpliedIncluded":false,"memberElement":{"@id":"c"},"membershipOwningNamespace":{"@id":"b"}},
		{"@type":"Feature","@id":"x","declaredName":"x","isImpliedIncluded":false},
		{"@type":"Feature","@id":"y","declaredName":"y","isImpliedIncluded":false},
		{"@type":"Connector","@id":"c","declaredName":"c","isImpliedIncluded":false,
		 "featuringType":[{"@id":"b"},{"@id":"a"}],"relatedFeature":[{"@id":"x"},{"@id":"y"}]},
		{"@type":"Connector","@id":"d","declaredName":"d","isImpliedIncluded":false,
		 "featuringType":[{"@id":"b"},{"@id":"a"}],"relatedFeature":[{"@id":"x"},{"@id":"y"}],"ownedRelationship":[{"@id":"t"}]},
		{"@type":"TypeFeaturing","@id":"t","isImpliedIncluded":false,
		 "featureOfType":{"@id":"d"},"featuringType":{"@id":"b"},"owningRelatedElement":{"@id":"d"}}
	]`
	normative := deriveToolkitGraph(t, []byte(doc))
	if got := objects(normative, elmt("c").Value, "featuringType"); len(got) != 1 || got[0] != elmt("a") {
		t.Errorf("c featuringType = %v, want a alone: its owning type b is derived, a is stated", got)
	}
	if got := objects(normative, elmt("d").Value, "featuringType"); len(got) != 2 {
		t.Errorf("d featuringType = %v, want b its TypeFeaturing declares and a the list states", got)
	}
}

// A `member` feature has no owning type (KerML 8.3.3.3.4): a member connector keeps its
// endpoint default, and the classifier a member feature states is not derived for it.
func TestExternalMemberFeatureHasNoOwningTypeToDeriveAFeaturingTypeFrom(t *testing.T) {
	const doc = `[
		{"@type":"Package","@id":"k","declaredName":"K","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_a"},{"@id":"m_b"}]},
		{"@type":"OwningMembership","@id":"m_a","isImpliedIncluded":false,"memberElement":{"@id":"a"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"OwningMembership","@id":"m_b","isImpliedIncluded":false,"memberElement":{"@id":"b"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"Classifier","@id":"a","declaredName":"A","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_x"},{"@id":"m_y"}]},
		{"@type":"Classifier","@id":"b","declaredName":"B","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_c"},{"@id":"m_f"}]},
		{"@type":"FeatureMembership","@id":"m_x","isImpliedIncluded":false,"memberElement":{"@id":"x"},"membershipOwningNamespace":{"@id":"a"}},
		{"@type":"FeatureMembership","@id":"m_y","isImpliedIncluded":false,"memberElement":{"@id":"y"},"membershipOwningNamespace":{"@id":"a"}},
		{"@type":"OwningMembership","@id":"m_c","isImpliedIncluded":false,"memberElement":{"@id":"c"},"membershipOwningNamespace":{"@id":"b"}},
		{"@type":"OwningMembership","@id":"m_f","isImpliedIncluded":false,"memberElement":{"@id":"f"},"membershipOwningNamespace":{"@id":"b"}},
		{"@type":"Feature","@id":"x","declaredName":"x","isImpliedIncluded":false},
		{"@type":"Feature","@id":"y","declaredName":"y","isImpliedIncluded":false},
		{"@type":"Feature","@id":"f","declaredName":"f","isImpliedIncluded":false,"featuringType":[{"@id":"b"}]},
		{"@type":"Connector","@id":"c","declaredName":"c","isImpliedIncluded":false,
		 "featuringType":[{"@id":"a"}],"relatedFeature":[{"@id":"x"},{"@id":"y"}]}
	]`
	normative := deriveToolkitGraph(t, []byte(doc))
	if got := objects(normative, elmt("c").Value, "featuringType"); len(got) != 0 {
		t.Errorf("c featuringType = %v, want none: a is the default its ends share", got)
	}
	if got := objects(normative, elmt("f").Value, "featuringType"); len(got) != 1 || got[0] != elmt("b") {
		t.Errorf("f featuringType = %v, want b: no FeatureMembership makes b its owning type", got)
	}
}

// A connector has one default featuring type (KerML checkConnectorTypeFeaturing): a list that
// states more than the one type its ends share is a statement, and an end featured only by a
// TypeFeaturing shares that type as one that states it does.
func TestExternalConnectorDefaultFeaturingTypeIsTheOneItsEndsShare(t *testing.T) {
	const head = `[
		{"@type":"Package","@id":"k","declaredName":"K","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_a"},{"@id":"m_q"},{"@id":"m_c"}]},
		{"@type":"OwningMembership","@id":"m_a","isImpliedIncluded":false,"memberElement":{"@id":"a"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"OwningMembership","@id":"m_q","isImpliedIncluded":false,"memberElement":{"@id":"q"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"OwningMembership","@id":"m_c","isImpliedIncluded":false,"memberElement":{"@id":"c"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"Classifier","@id":"q","declaredName":"Q","isImpliedIncluded":false},
		{"@type":"Classifier","@id":"a","declaredName":"A","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_x"},{"@id":"m_y"}]},`
	membership := func(kind string) string {
		return `
		{"@type":"` + kind + `","@id":"m_x","isImpliedIncluded":false,"memberElement":{"@id":"x"},"membershipOwningNamespace":{"@id":"a"}},
		{"@type":"` + kind + `","@id":"m_y","isImpliedIncluded":false,"memberElement":{"@id":"y"},"membershipOwningNamespace":{"@id":"a"}},`
	}
	end := func(id, more string) string {
		return `
		{"@type":"Feature","@id":"` + id + `","declaredName":"` + id + `","isImpliedIncluded":false` + more + `},`
	}
	featuring := func(id, feature, t string) string {
		return `
		{"@type":"TypeFeaturing","@id":"` + id + `","isImpliedIncluded":false,"featureOfType":{"@id":"` + feature + `"},
		 "featuringType":{"@id":"` + t + `"},"owningRelatedElement":{"@id":"` + feature + `"}},`
	}
	connector := func(types string) string {
		return `
		{"@type":"Connector","@id":"c","declaredName":"c","isImpliedIncluded":false,
		 "featuringType":[` + types + `],"relatedFeature":[{"@id":"x"},{"@id":"y"}]}
	]`
	}
	owned := `,"ownedRelationship":[{"@id":"tf_%s"}]`
	for name, tc := range map[string]struct {
		doc  string
		want []rdf.Term
	}{
		"two shared types are both stated": {
			head + membership("FeatureMembership") +
				end("x", `,"featuringType":[{"@id":"a"},{"@id":"q"}]`) + end("y", `,"featuringType":[{"@id":"a"},{"@id":"q"}]`) +
				connector(`{"@id":"a"},{"@id":"q"}`),
			[]rdf.Term{elmt("a"), elmt("q")},
		},
		"the default beside an unshared type is stated": {
			head + membership("FeatureMembership") + end("x", "") + end("y", "") + connector(`{"@id":"a"},{"@id":"q"}`),
			[]rdf.Term{elmt("a"), elmt("q")},
		},
		"member ends a TypeFeaturing features share its type": {
			head + membership("OwningMembership") +
				end("x", strings.Replace(owned, "%s", "x", 1)) + end("y", strings.Replace(owned, "%s", "y", 1)) +
				featuring("tf_x", "x", "a") + featuring("tf_y", "y", "a") + connector(`{"@id":"a"}`),
			nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := objects(deriveToolkitGraph(t, []byte(tc.doc)), elmt("c").Value, "featuringType")
			if len(got) != len(tc.want) {
				t.Fatalf("c featuringType = %v, want %v", got, tc.want)
			}
			for _, want := range tc.want {
				if !slices.Contains(got, want) {
					t.Errorf("c featuringType = %v, want %v", got, tc.want)
				}
			}
		})
	}
}

// A VariantMembership is an OwningMembership, not a FeatureMembership (SysML 8.3.6.5): a
// variant has no owning type, so the variation it states as a featuring type is a statement.
func TestExternalVariantFeaturingTypeIsNotDerivedFromItsVariation(t *testing.T) {
	const head = `[
		{"@type":"Package","@id":"k","declaredName":"K","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_a"},{"@id":"m_z"}]},
		{"@type":"OwningMembership","@id":"m_a","isImpliedIncluded":false,"memberElement":{"@id":"a"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"OwningMembership","@id":"m_z","isImpliedIncluded":false,"memberElement":{"@id":"z"},"membershipOwningNamespace":{"@id":"k"}},
		{"@type":"PartDefinition","@id":"z","declaredName":"Z","isImpliedIncluded":false},`
	variant := func(owner, types string) string {
		return `
		{"@type":"VariantMembership","@id":"m_v","isImpliedIncluded":false,"ownedVariantUsage":{"@id":"v"},"membershipOwningNamespace":{"@id":"` + owner + `"}},
		{"@type":"PartUsage","@id":"v","declaredName":"v","isImpliedIncluded":false,"featuringType":[` + types + `]}
	]`
	}
	const definition = `
		{"@type":"PartDefinition","@id":"a","declaredName":"A","isImpliedIncluded":false,"isVariation":true,
		 "ownedMembership":[{"@id":"m_v"}]},`
	const usage = `
		{"@type":"PartDefinition","@id":"a","declaredName":"A","isImpliedIncluded":false,
		 "ownedMembership":[{"@id":"m_u"}]},
		{"@type":"FeatureMembership","@id":"m_u","isImpliedIncluded":false,"memberElement":{"@id":"u"},"membershipOwningNamespace":{"@id":"a"}},
		{"@type":"PartUsage","@id":"u","declaredName":"u","isImpliedIncluded":false,"isVariation":true,
		 "ownedMembership":[{"@id":"m_v"}]},`
	for name, tc := range map[string]struct {
		doc  string
		want []rdf.Term
	}{
		"a variation definition":                {head + definition + variant("a", `{"@id":"a"}`), []rdf.Term{elmt("a")}},
		"a variation definition beside another": {head + definition + variant("a", `{"@id":"a"},{"@id":"z"}`), []rdf.Term{elmt("a"), elmt("z")}},
		"a variation usage":                     {head + usage + variant("u", `{"@id":"u"}`), []rdf.Term{elmt("u")}},
	} {
		t.Run(name, func(t *testing.T) {
			got := objects(deriveToolkitGraph(t, []byte(tc.doc)), elmt("v").Value, "featuringType")
			if len(got) != len(tc.want) {
				t.Fatalf("v featuringType = %v, want %v", got, tc.want)
			}
			for _, want := range tc.want {
				if !slices.Contains(got, want) {
					t.Errorf("v featuringType = %v, want %v", got, tc.want)
				}
			}
		})
	}
}
