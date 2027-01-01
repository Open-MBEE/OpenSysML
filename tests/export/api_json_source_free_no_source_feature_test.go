package export_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A document that leaves derived ends of a succession out still states the features it relates,
// and reads back to the graph of the whole document.
func TestSuccessionReadsBackFromInterchangeWithoutDerivedEnds(t *testing.T) {
	t.Parallel()
	models := []string{
		`package T { action x; action s { action a; then action b; } }`,
		`package T { action x; action s { perform x; then action b; } }`,
		`package T { action s { action a; action b; first a; then b; } }`,
		`package T { action s { first start; then action a; then done; } }`,
		`package T { action s { action a; then action b; then action c; } }`,
		`package T { action s { action a; then b; action b; } }`,
		`package T { action s { first start; then fork f; then a; then b; action a; action b; } }`,
		`package T { action def S { action a; then action b; then done; } }`,
		`package T { state t { entry; then a; state a; then b; state b; } }`,
		`package T { action s { action a; action b; first a then b; } }`,
		`package T { action s { action a; action b; succession l first a then b; } }`,
	}
	drops := []string{
		"sourceFeature", "targetFeature", "relatedFeature", "sourceFeature targetFeature", "sourceFeature source",
		"sourceFeature targetFeature relatedFeature source target relatedElement",
		"source", "target", "source target", "source target relatedElement",
		"source target sourceFeature", "source target targetFeature",
		"source target sourceFeature relatedElement", "source target targetFeature relatedElement",
		"source target sourceFeature relatedFeature", "source target targetFeature relatedFeature",
		"source target sourceFeature relatedFeature relatedElement", "source target targetFeature relatedFeature relatedElement",
	}
	readsBackWithout(t, models, "Succession", drops)
	// An end naming nothing declared states no element, so the other end's is the only one to leave out.
	readsBackWithout(t, []string{`package T { action s { action a; first a then x; } }`}, "Succession", []string{"source", "source relatedElement"})
	readsBackWithout(t, []string{`package T { action s { first x then c; action c; } }`}, "Succession", []string{"target", "target relatedElement"})
}

// A qualified end beside a `first` of its name still reads back where the document leaves derived
// collections of the succession out: the ones it keeps show the end was written with the qualified name.
func TestQualifiedEndBesideStartReadsBackFromInterchangeWithoutDerivedEnds(t *testing.T) {
	t.Parallel()
	models := []string{
		`package T { action b; action s { first b; first T::b then done; } }`,
		`package T { action a; action b; action s { first a; first T::a then b; } }`,
		`package T { action a; action s { first a; first T::a then T::a; } }`,
	}
	drops := []string{
		"relatedFeature", "source", "target", "source target", "source target relatedElement", "relatedFeature relatedElement",
	}
	readsBackWithout(t, models, "Succession", drops)
	readsBackWithout(t, models, "", []string{"multiplicity"})
}

// A document that leaves the derived names out names no link parameter of a transition, which is how a
// decision's branch owns its own: only a transition leaving the decision before it is then written as a branch.
func TestTransitionReadsBackFromInterchangeWithoutDerivedNames(t *testing.T) {
	t.Parallel()
	models := []string{
		`package T { attribute def Sig; state def S { state a; state b; transition first a accept Sig then b; } }`,
		`package T { attribute def Sig; state def S { state a; state b; transition t first a accept Sig then b; } }`,
		`package T { attribute def Sig; state def S { state a; accept Sig then b; state b; } }`,
		`package T { attribute def Sig; state def S { state a; state b; transition first a accept Sig if true do action x then b; } }`,
		`package T { state def S { state a; state b; transition first a then b; } }`,
		`package T { action s { action a; action b; first a if true then b; } }`,
		`package T { action s { action b; action a; first a if true then b; } }`,
		`package T { action s { action b; decide d; if true then b; else done; } }`,
	}
	readsBackWithout(t, models, "", []string{"name", "name qualifiedName"})
}

// A document that leaves the derived name out of one link parameter alone states the others, and the
// transition that owns it still reads back as a transition.
func TestTransitionReadsBackFromInterchangeWithoutOneLinkParameterName(t *testing.T) {
	t.Parallel()
	models := []string{
		`package T { action s { action a; action b; first a if true then b; } }`,
		`package T { attribute def Sig; state t { entry; then a; state a; transition first a accept Sig then b; state b; } }`,
		`package T { attribute def Sig; state t { entry; then a; state a; accept Sig if true do action e then b; state b; } }`,
		`package T { attribute def Sig; state def S { entry; then a; state a; state b; transition first a accept Sig then b; transition first b accept Sig then a; } }`,
	}
	for _, model := range models {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			options := convert.Options{Interchange: true, ID: id}
			document, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, options)
			if err != nil {
				t.Fatal(err)
			}
			var whole []map[string]any
			if err := json.Unmarshal(document, &whole); err != nil {
				t.Fatal(err)
			}
			parameters := 0
			for at, parameter := range whole {
				if parameter["@type"] != "ReferenceUsage" || parameter["name"] != "transitionLinkSource" {
					continue
				}
				parameters++
				for _, drop := range []string{"name", "name qualifiedName"} {
					var elements []map[string]any
					if err := json.Unmarshal(document, &elements); err != nil {
						t.Fatal(err)
					}
					for _, property := range strings.Fields(drop) {
						delete(elements[at], property)
					}
					without, err := json.Marshal(elements)
					if err != nil {
						t.Fatal(err)
					}
					notation, _, err := convert.ModelNotation("m.json", without, convert.FormatAPIJSON, nil)
					if err != nil {
						t.Errorf("%s (%v): refused without %s of element %d: %v", model, id, drop, at, err)
						continue
					}
					again, err := convert.ConvertWith("m.sysml", notation, convert.FormatSysML, convert.FormatAPIJSON, options)
					if err != nil {
						t.Errorf("%s (%v) without %s of element %d: read back as %s, which does not convert: %v", model, id, drop, at, notation, err)
						continue
					}
					var back []map[string]any
					if err := json.Unmarshal(again, &back); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(whole, back) {
						t.Errorf("%s (%v) without %s of element %d: read back as another graph:\n%s", model, id, drop, at, notation)
					}
				}
			}
			if parameters == 0 {
				t.Fatalf("%s (%v): no link parameter", model, id)
			}
		}
	}
}

// readsBackWithout removes each set of properties from every element of a metaclass with the prefix, in
// the interchange document of each model under both id forms, and requires the graph of the whole document back.
func readsBackWithout(t *testing.T, models []string, prefix string, drops []string) {
	t.Helper()
	for _, model := range models {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			options := convert.Options{Interchange: true, ID: id}
			document, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, options)
			if err != nil {
				t.Fatal(err)
			}
			var whole []map[string]any
			if err := json.Unmarshal(document, &whole); err != nil {
				t.Fatal(err)
			}
			for _, drop := range drops {
				var elements []map[string]any
				if err := json.Unmarshal(document, &elements); err != nil {
					t.Fatal(err)
				}
				removed := 0
				for _, element := range elements {
					if metaclass, _ := element["@type"].(string); !strings.HasPrefix(metaclass, prefix) {
						continue
					}
					for _, property := range strings.Fields(drop) {
						if _, stated := element[property]; stated {
							delete(element, property)
							removed++
						}
					}
				}
				if removed == 0 {
					t.Fatalf("%s (%v): no element states %s", model, id, drop)
				}
				without, err := json.Marshal(elements)
				if err != nil {
					t.Fatal(err)
				}
				notation, _, err := convert.ModelNotation("m.json", without, convert.FormatAPIJSON, nil)
				if err != nil {
					t.Errorf("%s (%v): refused without %s: %v", model, id, drop, err)
					continue
				}
				again, err := convert.ConvertWith("m.sysml", notation, convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Errorf("%s (%v) without %s: read back as %s, which does not convert: %v", model, id, drop, notation, err)
					continue
				}
				var back []map[string]any
				if err := json.Unmarshal(again, &back); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(whole, back) {
					t.Errorf("%s (%v) without %s: read back as another graph:\n%s", model, id, drop, notation)
				}
			}
		}
	}
}

// A succession end whose qualified name reaches two elements relates no element: the document shows it by the
// one element its lists hold or, with both lists left out, by the two members of one name.
func TestEndNamingTwoElementsIsNotRelatedFromInterchangeWithoutDerivedEnds(t *testing.T) {
	t.Parallel()
	models := []string{
		`package T { action b; part b; action s { perform c; first T::b then c; then done; action a; } }`,
		`package T { action <b>; part b; action s { merge a; then done; first c then T::b; } }`,
		`package T { action b; part b; action s { merge a; then done; first c then T::b; } }`,
		`package T { action b; part b; action s { action c; action a; first T::b then c; then a; } }`,
	}
	drops := []string{
		"sourceFeature", "targetFeature", "relatedFeature sourceFeature", "relatedFeature targetFeature",
		"relatedFeature relatedElement", "relatedFeature relatedElement sourceFeature", "relatedFeature relatedElement targetFeature",
		"relatedFeature", "relatedElement sourceFeature", "relatedElement targetFeature", "sourceFeature targetFeature",
		"source relatedFeature", "target relatedFeature", "source target relatedFeature", "source target relatedFeature relatedElement",
		"sourceFeature source target", "targetFeature source target relatedFeature", "sourceFeature targetFeature source target relatedElement",
	}
	for _, model := range models {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			options := convert.Options{Interchange: true, ID: id}
			document, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, options)
			if err != nil {
				t.Fatal(err)
			}
			var whole []map[string]any
			if err := json.Unmarshal(document, &whole); err != nil {
				t.Fatal(err)
			}
			for _, drop := range drops {
				var elements []map[string]any
				if err := json.Unmarshal(document, &elements); err != nil {
					t.Fatal(err)
				}
				for _, element := range elements {
					if metaclass, _ := element["@type"].(string); strings.HasPrefix(metaclass, "Succession") {
						for _, property := range strings.Fields(drop) {
							delete(element, property)
						}
					}
				}
				without, err := json.Marshal(elements)
				if err != nil {
					t.Fatal(err)
				}
				notation, _, err := convert.ModelNotation("m.json", without, convert.FormatAPIJSON, nil)
				if err != nil {
					continue
				}
				again, err := convert.ConvertWith("m.sysml", notation, convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Errorf("%s (%v) without %s: read back as %s, which does not convert: %v", model, id, drop, notation, err)
					continue
				}
				var back []map[string]any
				if err := json.Unmarshal(again, &back); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(whole, back) {
					t.Errorf("%s (%v) without %s: written as another graph:\n%s", model, id, drop, notation)
				}
			}
		}
	}
}

// An end naming a member of another body reaches one element where a sibling shares only a name the end is
// not written with: the member's short name, or a name the sibling declares beside the shared short name.
func TestEndPastSiblingOfAnotherNameReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	models := []string{
		`package T { action <k> b; part k; action s { action c; first T::b then c; } }`,
		`package T { action <k> b; part k; action s { action c; first c then T::b; } }`,
		`package T { action <k> b; part <k> d; action s { action c; first T::b then c; } }`,
		`package T { action <k> b; part <k> d; action s { action c; first b then c; } }`,
		`package T { action <k> b; part <k> d; action s { action c; first c then T::b; } }`,
		`package T { action <b> q; part b; action s { action c; first T::q then c; } }`,
		`package T { action <b> q; part b; action s { action c; first c then T::q; } }`,
	}
	for _, model := range models {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			sourceFreeSameValues(t, id, model)
		}
	}
	drops := []string{
		"source", "target", "sourceFeature", "targetFeature", "source target", "relatedFeature relatedElement",
		"source target sourceFeature relatedFeature relatedElement", "source target targetFeature relatedFeature relatedElement",
	}
	readsBackWithout(t, models, "Succession", drops)
}

// An end naming a member of another body relates that member where the other end names nothing declared:
// the document lists one related element because the ends name one, not because the end relates none.
func TestEndOfAnotherBodyBesideUndeclaredEndReadsBackFromInterchangeWithoutDerivedEnds(t *testing.T) {
	t.Parallel()
	sources := []string{
		`package T { action b; action s { first T::b then x; } }`,
		`package T { action b; action s { first b then x; } }`,
		`package T { action <k> b; part k; action s { first T::b then x; } }`,
	}
	readsBackWithout(t, sources, "Succession", []string{
		"source", "source sourceFeature", "source relatedFeature", "source relatedElement", "source sourceFeature relatedFeature",
	})
	readsBackWithout(t, []string{`package T { action b; action s { action c; first T::b then x; then c; } }`}, "Succession", []string{
		"source", "source relatedFeature", "source relatedElement",
	})
	readsBackWithout(t, []string{`package T { action b; action s { first x then T::b; } }`}, "Succession", []string{
		"target", "target targetFeature", "target relatedFeature", "target relatedElement", "target targetFeature relatedFeature",
	})
}

// An end naming one of two members of a name in another body reads back where the document relates the member
// by it: a simple name reaches the first of them, an inherited one too, and only a qualified name reaches both.
func TestEndNamingFirstOfTwoMembersOfAnotherBodyReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	for _, model := range []string{
		`package T { action def Base { action a; action b; part b; } action s : Base { first a then b; } }`,
		`package T { action b; part b; action s { first b then c; } }`,
		`package T { part b; action b; action s { first c then b; } }`,
		`package T { action b; part b; action s { action c; then b; } }`,
		`package T { action <b> bb; action b; action s { first bb then c; } }`,
		`package T { action o { action b; fork b; action s { first b then b; } } }`,
	} {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			sourceFreeSameValues(t, id, model)
		}
	}
}

// Two members of one name in a succession's own body leave its ends related: a document that leaves most
// derived ends out reads back, as the simple name reaches the member the end references.
func TestEndNamingOwnBodyNamesakeReadsBackFromInterchangeWithoutDerivedEnds(t *testing.T) {
	t.Parallel()
	models := []string{
		`package T { action s { action a; attribute a; action b; first a then b; } }`,
		`package T { action s { action <k> b; part k; action c; first b then c; } }`,
		`package T { action s { action <k> b; action <k> c; first b then c; } }`,
	}
	readsBackWithout(t, models, "Succession", []string{
		"targetFeature source target relatedFeature relatedElement", "sourceFeature targetFeature source target relatedFeature relatedElement",
	})
}

// A flow to a feature of an inherited action reads back beside a `first` of that action: the action is
// written by its simple name, which reaches what the source reached.
func TestFlowToInheritedActionBesideFirstReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	for _, model := range []string{
		`package T { item def I; action def K { action c { in y; } action k { in y; } } action s : K { action b { out x; } flow b.x to c.y; first c; } }`,
		`package T { item def I; action def K { action c { in y; } action k { in y; } } action s : K { action <b> bb { out x; } succession flow b.x to c.y; first c; } }`,
	} {
		sourceFreeSameValues(t, export.IDQualifiedName, model)
	}
}

// A trigger shows a transition, which a decision's branch has no notation for, where the document leaves
// the name out of every ReferenceUsage and states derived names elsewhere.
func TestTransitionWithTriggerReadsBackFromInterchangeWithoutReferenceUsageNames(t *testing.T) {
	t.Parallel()
	readsBackWithout(t, []string{
		`package T { attribute def Sig; state t { entry; then a; state a; transition tr first a accept s : Sig if s == s do action e then b; state b; } }`,
	}, "ReferenceUsage", []string{"name"})
}

// withoutSuccessionProperties is the interchange document of a model with properties removed from its successions.
func withoutSuccessionProperties(t *testing.T, id export.IDForm, model, drop string) (document []byte, whole any) {
	t.Helper()
	full, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(full, &elements); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(full, &whole); err != nil {
		t.Fatal(err)
	}
	for _, element := range elements {
		if metaclass, _ := element["@type"].(string); strings.HasPrefix(metaclass, "Succession") {
			for _, property := range strings.Fields(drop) {
				delete(element, property)
			}
		}
	}
	document, err = json.Marshal(elements)
	if err != nil {
		t.Fatal(err)
	}
	return document, whole
}

// A limit: `first T::b then x;` beside a `first b;`, its `source` left out, is the complete document of
// `succession first b then x;` there, which relates no element by that end, so the reader refuses both.
func TestEndBesideStartAndUndeclaredEndIsRefusedFromInterchangeWithoutSource(t *testing.T) {
	t.Parallel()
	for _, pair := range [][2]string{
		{`package T { action b; action s { first b; first T::b then x; } }`, `package T { action b; action s { first b; succession first b then x; } }`},
		{`package T { action b; action s { first T::b then x; first b; } }`, `package T { action b; action s { succession first b then x; first b; } }`},
	} {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			without, _ := withoutSuccessionProperties(t, id, pair[0], "source")
			twin, _ := withoutSuccessionProperties(t, id, pair[1], "")
			var left, stated any
			if err := json.Unmarshal(without, &left); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(twin, &stated); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(left, stated) {
				t.Errorf("%s (%v) without source is not the document of %s", pair[0], id, pair[1])
			}
			for _, document := range [][]byte{without, twin} {
				_, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
				if err == nil || !strings.Contains(err.Error(), "does not show whether one of its ends relates an element") {
					t.Errorf("%s (%v): want the refusal of a document that does not show the end, got %v", pair[0], id, err)
				}
			}
		}
	}
}

// A limit: an end named as a `first` of its body names its member, beside an end naming nothing declared, is
// refused while the document lists related features or elements; with both lists left out it no longer shows
// the end relates no element and is written with a name that reaches one.
func TestEndNamedAsStartBesideUndeclaredEndFromInterchangeWithoutRelatedLists(t *testing.T) {
	t.Parallel()
	for _, model := range []string{
		`package T { action <b>; action s { first b; first b then a; alias k1 for c; } }`,
		`package T { action <b>; action s { first b; first b; succession first b then a; } }`,
		`package T { action <b> bb; part p { perform action s { alias k1 for b; first b then T::c; first b; } } }`,
	} {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			for _, drop := range []string{"", "relatedFeature", "relatedElement", "source target relatedFeature", "sourceFeature relatedElement", "targetFeature relatedFeature"} {
				document, _ := withoutSuccessionProperties(t, id, model, drop)
				if notation, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil); err == nil {
					t.Errorf("%s (%v) without %q: written, where the document relates no element by the end:\n%s", model, id, drop, notation)
				}
			}
			for _, drop := range []string{"relatedFeature relatedElement", "source target relatedFeature relatedElement", "sourceFeature relatedFeature relatedElement"} {
				document, _ := withoutSuccessionProperties(t, id, model, drop)
				if _, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil); err != nil {
					t.Errorf("%s (%v) without %q: want the end written with a name that reaches its element, got %v", model, id, drop, err)
				}
			}
		}
	}
}
