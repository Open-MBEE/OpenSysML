package export_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// connectorFeatureProperties pairs each Connector property with the Relationship property it redefines (KerML 8.3.4.5.1).
var connectorFeatureProperties = [][2]string{{"relatedFeature", "relatedElement"}, {"sourceFeature", "source"}, {"targetFeature", "target"}}

// connectorFeatureCase is one connector, the only one its owner declares (or a transition of its owner owns), and the features its ends reference in order:
// a member of the owner by name, or "chain" for the chain Feature an end owns.
type connectorFeatureCase struct {
	name, metaclass, body string
	related               []string
}

// connectorFeatures reads the six properties of the one connector of metaclass each case's owner declares, from the
// Turtle graph and from the API element form, each value named as the cases name it.
func connectorFeatures(t *testing.T, pkg, prelude string, cases []connectorFeatureCase) map[string]map[string][]string {
	t.Helper()
	var src strings.Builder
	fmt.Fprintf(&src, "package %s {\n%s\n", pkg, prelude)
	for _, tc := range cases {
		fmt.Fprintf(&src, "\t%s\n", strings.ReplaceAll(tc.body, "$", tc.name))
	}
	src.WriteString("}\n")
	turtle, err := convert.Convert("m.sysml", []byte(src.String()), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatalf("parse turtle: %v", err)
	}
	found := map[string]map[string][]string{}
	for _, tc := range cases {
		owner := rdf.IRI(rdf.Element + pkg + "__" + tc.name)
		var connectors []rdf.Term
		for _, triple := range graph.Triples() {
			if triple.Predicate.Value != rdf.SysML+"owner" {
				continue
			}
			// A transition owns the succession its `then` clause states.
			outer, _ := graph.Object(triple.Object, rdf.SysML+"owner")
			if triple.Object == owner || outer == owner {
				if kind, ok := graph.Object(triple.Subject, rdf.RDFType); ok && kind.Value == rdf.SysML+tc.metaclass {
					connectors = append(connectors, triple.Subject)
				}
			}
		}
		if len(connectors) != 1 {
			t.Fatalf("%s declares %d %s elements, want one", tc.name, len(connectors), tc.metaclass)
		}
		properties := map[string][]string{}
		for _, pair := range connectorFeatureProperties {
			for _, property := range pair {
				properties[property] = []string{}
				for _, term := range graph.Objects(connectors[0], rdf.SysML+property) {
					value := "literal " + term.Value
					if term.IsIRI() {
						value = strings.TrimPrefix(term.Value, owner.Value+"__")
						if kind, ok := graph.Object(term, rdf.RDFType); ok && kind.Value == rdf.SysML+"Feature" && graph.HasProperty(term, rdf.SysML+"ownedFeatureChaining") {
							value = "chain"
						}
					}
					properties[property] = append(properties[property], value)
				}
			}
		}
		found["turtle "+tc.name] = properties
	}

	document, err := export.WriteAPIJSON(graph)
	if err != nil {
		t.Fatalf("api-json: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatalf("api-json is not an element array: %v", err)
	}
	byID := map[string]map[string]any{}
	for _, element := range elements {
		byID[element["@id"].(string)] = element
	}
	id := func(value any) string {
		ref, _ := value.(map[string]any)
		text, _ := ref["@id"].(string)
		return text
	}
	for _, tc := range cases {
		qualified := pkg + "::" + tc.name
		var connectors []map[string]any
		for _, element := range elements {
			declaring := byID[id(element["owner"])]
			if element["@type"] == tc.metaclass &&
				(declaring["qualifiedName"] == qualified || byID[id(declaring["owner"])]["qualifiedName"] == qualified) {
				connectors = append(connectors, element)
			}
		}
		if len(connectors) != 1 {
			t.Fatalf("api-json %s declares %d %s elements, want one", tc.name, len(connectors), tc.metaclass)
		}
		properties := map[string][]string{}
		for _, pair := range connectorFeatureProperties {
			for _, property := range pair {
				properties[property] = []string{}
				values, list := connectors[0][property].([]any)
				if !list && connectors[0][property] != nil {
					values = []any{connectors[0][property]}
				}
				for _, value := range values {
					target := byID[id(value)]
					name, _ := target["qualifiedName"].(string)
					name = strings.TrimPrefix(name, qualified+"::")
					if target["@type"] == "Feature" && target["ownedFeatureChaining"] != nil {
						name = "chain"
					}
					properties[property] = append(properties[property], name)
				}
			}
		}
		found["api-json "+tc.name] = properties
	}
	return found
}

// checkConnectorFeatures holds each case's connector to KerML 8.3.4.5.3 in both forms: relatedFeature is what its ends
// reference in order, sourceFeature the first of them and targetFeature the rest, and relatedElement, source and target the same.
func checkConnectorFeatures(t *testing.T, pkg, prelude string, cases []connectorFeatureCase) {
	t.Helper()
	found := connectorFeatures(t, pkg, prelude, cases)
	for _, tc := range cases {
		related := tc.related
		if related == nil {
			related = []string{}
		}
		source, target := related, []string{}
		if len(related) > 1 {
			source, target = related[:1], related[1:]
		}
		for _, form := range []string{"turtle", "api-json"} {
			got := found[form+" "+tc.name]
			for i, want := range [][]string{related, source, target} {
				for _, property := range connectorFeatureProperties[i] {
					if strings.Join(got[property], ",") != strings.Join(want, ",") || len(got[property]) != len(want) {
						t.Errorf("%s %s: %s = %v, want %v", form, tc.name, property, got[property], want)
					}
				}
			}
		}
	}
}

// A connector with one end that resolves relates that end's feature alone, so it is the sourceFeature whichever end was
// written first and no targetFeature is left (KerML 8.3.4.5.3 deriveConnectorSourceFeature, deriveConnectorTargetFeature),
// for every connector kind, named or not.
func TestLoneResolvedEndIsTheSourceFeature(t *testing.T) {
	const prelude = `	port def Pt;
	action def Acquire { out image : Real; }
	action def Readout { in image : Real; }`
	cases := []connectorFeatureCase{
		{"ConnectionFirst", "ConnectionUsage", "part def $ { part a; part b; connection c connect a to missing; }", []string{"a"}},
		{"ConnectionSecond", "ConnectionUsage", "part def $ { part a; part b; connection c connect missing to b; }", []string{"b"}},
		{"ConnectionUnnamedFirst", "ConnectionUsage", "part def $ { part a; part b; connect a to missing; }", []string{"a"}},
		{"ConnectionUnnamedSecond", "ConnectionUsage", "part def $ { part a; part b; connect missing to b; }", []string{"b"}},
		{"ConnectionBoth", "ConnectionUsage", "part def $ { part a; part b; connect a to b; }", []string{"a", "b"}},
		{"ConnectionNeither", "ConnectionUsage", "part def $ { part a; part b; connect missing to absent; }", nil},
		{"InterfaceFirst", "InterfaceUsage", "part def $ { port a : Pt; port b : Pt; interface i connect a to missing; }", []string{"a"}},
		{"InterfaceSecond", "InterfaceUsage", "part def $ { port a : Pt; port b : Pt; interface i connect missing to b; }", []string{"b"}},
		{"InterfaceUnnamedSecond", "InterfaceUsage", "part def $ { port a : Pt; port b : Pt; interface missing to b; }", []string{"b"}},
		{"BindingFirst", "BindingConnectorAsUsage", "part def $ { part a; part b; binding g bind a = missing; }", []string{"a"}},
		{"BindingSecond", "BindingConnectorAsUsage", "part def $ { part a; part b; binding g bind missing = b; }", []string{"b"}},
		{"BindingUnnamedSecond", "BindingConnectorAsUsage", "part def $ { part a; part b; bind missing = b; }", []string{"b"}},
		{"AllocationSecond", "AllocationUsage", "part def $ { part a; part b; allocation l allocate missing to b; }", []string{"b"}},
		{"AllocationUnnamedSecond", "AllocationUsage", "part def $ { part a; part b; allocate missing to b; }", []string{"b"}},
		{"FlowFirst", "FlowUsage", "action def $ { action a : Acquire; action b : Readout; flow f from a.image to missing.image; }", []string{"a"}},
		{"FlowSecond", "FlowUsage", "action def $ { action a : Acquire; action b : Readout; flow f from missing.image to b.image; }", []string{"b"}},
		{"FlowUnnamedSecond", "FlowUsage", "action def $ { action a : Acquire; action b : Readout; flow missing.image to b.image; }", []string{"b"}},
		{"SuccessionFlowSecond", "SuccessionFlowUsage", "action def $ { action a : Acquire; action b : Readout; succession flow missing.image to b.image; }", []string{"b"}},
		{"MessageSecond", "FlowUsage", "part def $ { part a; part b; message m from missing to b; }", []string{"b"}},
		{"MessageUnnamedSecond", "FlowUsage", "part def $ { part a; part b; message from missing to b; }", []string{"b"}},
		{"SuccessionFirst", "SuccessionAsUsage", "action def $ { action a; action b; succession s first a then missing; }", []string{"a"}},
		{"SuccessionSecond", "SuccessionAsUsage", "action def $ { action a; action b; succession s first missing then b; }", []string{"b"}},
		{"SuccessionUnnamedFirst", "SuccessionAsUsage", "action def $ { action a; action b; first a then missing; }", []string{"a"}},
		{"SuccessionUnnamedSecond", "SuccessionAsUsage", "action def $ { action a; action b; first missing then b; }", []string{"b"}},
		{"SuccessionUnnamedNeither", "SuccessionAsUsage", "action def $ { action a; action b; first missing then absent; }", nil},
		{"SuccessionShorthandFirst", "SuccessionAsUsage", "action def $ { action a; then missing; }", []string{"a"}},
		{"SuccessionGuardedFirst", "SuccessionAsUsage", "action def $ { action a; decide d; succession g first d if true then missing; }", []string{"d"}},
		{"SuccessionGuardedSecond", "SuccessionAsUsage", "action def $ { action a; decide d; succession g first missing if true then a; }", []string{"a"}},
		{"TransitionFirst", "SuccessionAsUsage", "state def $ { state s1; state s2; transition t first s1 then missing; }", []string{"s1"}},
		{"TransitionSecond", "SuccessionAsUsage", "state def $ { state s1; state s2; transition t first missing then s2; }", []string{"s2"}},
		{"TransitionShorthandFirst", "SuccessionAsUsage", "action def $ { decide d; if true then missing; }", []string{"d"}},
	}
	checkConnectorFeatures(t, "Lone", prelude, cases)
}

// A succession to a chained target states the chain Feature its target end references as its targetFeature and target,
// in step with its relatedFeature (KerML 8.3.4.5.3), however the succession is written.
func TestChainedSuccessionTargetIsItsEndsChainFeature(t *testing.T) {
	const prelude = `	part def Driver { action ready; }`
	cases := []connectorFeatureCase{
		{"Named", "SuccessionAsUsage", "action def $ { part driver : Driver; action p; succession s first p then driver.ready; }", []string{"p", "chain"}},
		{"Unnamed", "SuccessionAsUsage", "action def $ { part driver : Driver; action p; first p then driver.ready; }", []string{"p", "chain"}},
		{"Shorthand", "SuccessionAsUsage", "action def $ { part driver : Driver; action p; then driver.ready; }", []string{"p", "chain"}},
		{"ShorthandAfterFirst", "SuccessionAsUsage", "action def $ { part driver : Driver; action p; first p; then driver.ready; }", []string{"p", "chain"}},
		{"Guarded", "SuccessionAsUsage", "action def $ { part driver : Driver; decide d; succession g first d if true then driver.ready; }", []string{"d", "chain"}},
		{"Transition", "SuccessionAsUsage", "action def $ { part driver : Driver; decide d; if true then driver.ready; }", []string{"d", "chain"}},
		{"UnresolvedSource", "SuccessionAsUsage", "action def $ { part driver : Driver; action p; first missing then driver.ready; }", []string{"chain"}},
	}
	checkConnectorFeatures(t, "Chained", prelude, cases)
}

// The notation is read back from the ends a succession owns, so a start or a target that resolves to nothing and a chained
// target come back as written although sourceFeature and targetFeature no longer carry them.
func TestPositionalSuccessionEndsComeBackFromTheGraphAlone(t *testing.T) {
	const src = `package Back {
	part def Driver { action ready; }
	action def Unresolved {
		action a;
		action b;
		first missing then b;
		first a then absent;
		then gone;
	}
	action def Chained {
		part driver : Driver;
		action p;
		first p then driver.ready;
		then driver.ready;
	}
}
`
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	back := backFromTheGraphAlone(t, string(turtle))
	for _, want := range []string{"first missing then b;", "first a then absent;", "then gone;", "first p then driver.ready;", "then driver.ready;"} {
		if !strings.Contains(back, want) {
			t.Errorf("the notation should read %q\n%s", want, back)
		}
	}
}

// An end naming a feature that resolves but that the graph links no element for (an interface's own end, `n ::> node.link`)
// still relates that feature, so the other end keeps its position as the target instead of moving up to the source.
func TestUnlinkedEndKeepsTheOtherEndsPosition(t *testing.T) {
	const prelude = `	port def Pt { out pub : ScalarValues::Real; in sub : ScalarValues::Real; }
	part def Hub { port topic : Pt; }
	part def Node { port link : Pt; }`
	cases := []connectorFeatureCase{{"Sys", "FlowUsage",
		"part def $ { part node : Node; part hub : Hub; interface wire connect (n ::> node.link, h ::> hub.topic) { flow feed from n.pub to h.topic.sub; } }", nil}}
	found := connectorFeatures(t, "Held", prelude, cases)
	for _, form := range []string{"turtle", "api-json"} {
		got := found[form+" Sys"]
		for property, want := range map[string]string{"relatedFeature": "chain", "relatedElement": "chain", "sourceFeature": "", "source": "", "targetFeature": "chain", "target": "chain"} {
			if strings.Join(got[property], ",") != want {
				t.Errorf("%s: %s = %v, want [%s]", form, property, got[property], want)
			}
		}
	}
}
