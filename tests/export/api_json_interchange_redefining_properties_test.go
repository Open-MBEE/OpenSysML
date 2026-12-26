package export_test

import (
	"encoding/json"
	"reflect"
	"strconv"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

const redefiningPropertiesModel = `package N {
    part def P;
    port def Pt;
    assoc A0 { end a : P; end b : P; feature note : P; }
    connection def C { end p : P; end q : P; part inner : P; }
    interface def I { end x : Pt; end y : Pt; }
    connection def Empty;
    enum def Color { red; green; }
    enum def NoValues;
    requirement def R;
    requirement r1 : R;
    use case u1;
    part host : P {
        satisfy r1;
        satisfy requirement sr : R;
        satisfy Missing;
        use case top { include u1; include use case inc2; include Nowhere; }
    }
    part def Counter {
        attribute count : ScalarValues::Integer := 0;
        part sub { attribute n : ScalarValues::Integer; }
        action incr { assign count := count + 1; }
        action deep { assign sub.n := 1; }
        action bad { assign Gone := 1; }
        action badLink { assign sub.n.missing := 1; }
        action badMiddle { assign sub.missing.n := 1; }
        action stop { terminate; }
        action stopIt { terminate sub; }
    }
    rep asJava language "java" /* class N {} */
    part def W { rep inner language "c" /* struct W; */ }
}
`

// interchangeProperties answers the property of each element of a metaclass as qualified names, nil for
// null and "absent" where left out; an unnamed element is keyed by its owner and its position there.
func interchangeProperties(t *testing.T, source, metaclass, property string) map[string]any {
	t.Helper()
	document, err := convert.ConvertWith("m.sysml", []byte(source),
		convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]map[string]any, len(elements))
	for _, element := range elements {
		byID[element["@id"].(string)] = element
	}
	var spell func(value any) any
	spell = func(value any) any {
		switch value := value.(type) {
		case []any:
			out := make([]any, 0, len(value))
			for _, member := range value {
				out = append(out, spell(member))
			}
			return out
		case map[string]any:
			element := byID[value["@id"].(string)]
			if name, ok := element["qualifiedName"].(string); ok {
				return name
			}
			return element["@type"]
		}
		return value
	}
	out, unnamed := map[string]any{}, map[string]int{}
	for _, element := range elements {
		if element["@type"] != metaclass {
			continue
		}
		key, _ := element["qualifiedName"].(string)
		if owner, ok := element["owner"].(map[string]any); ok && element["declaredName"] == nil {
			key, _ = byID[owner["@id"].(string)]["qualifiedName"].(string)
			unnamed[key]++
			key += "/" + metaclass + "#" + strconv.Itoa(unnamed[key])
		}
		if value, stated := element[property]; stated {
			out[key] = spell(value)
		} else {
			out[key] = "absent"
		}
	}
	return out
}

// A property that redefines one the element already answers is stated as that value (KerML 8.3.4.4.2,
// SysML 8.3.13.3, 8.3.14.2, 8.3.8.2, 8.3.21.10, 8.3.25.2); an unresolved name leaves it out.
func TestInterchangeStatesPropertiesThatRedefineADerivedOne(t *testing.T) {
	t.Parallel()
	list := func(names ...string) []any {
		out := make([]any, 0, len(names))
		for _, name := range names {
			out = append(out, name)
		}
		return out
	}
	cases := []struct {
		metaclass, property string
		want                map[string]any
	}{
		{"Association", "associationEnd", map[string]any{"N::A0": list("N::A0::a", "N::A0::b")}},
		{"ConnectionDefinition", "associationEnd", map[string]any{"N::C": list("N::C::p", "N::C::q"), "N::Empty": list()}},
		{"ConnectionDefinition", "connectionEnd", map[string]any{"N::C": list("N::C::p", "N::C::q"), "N::Empty": list()}},
		{"InterfaceDefinition", "connectionEnd", map[string]any{"N::I": list("N::I::x", "N::I::y")}},
		{"InterfaceDefinition", "interfaceEnd", map[string]any{"N::I": list("N::I::x", "N::I::y")}},
		{"EnumerationDefinition", "enumeratedValue", map[string]any{
			"N::Color": list("N::Color::red", "N::Color::green"), "N::NoValues": list(),
		}},
		{"IncludeUseCaseUsage", "useCaseIncluded", map[string]any{
			"N::host::top/IncludeUseCaseUsage#1": "N::u1", "N::host::top::inc2": "N::host::top::inc2",
			"N::host::top/IncludeUseCaseUsage#2": "absent",
		}},
		{"SatisfyRequirementUsage", "satisfiedRequirement", map[string]any{
			"N::host/SatisfyRequirementUsage#1": "N::r1", "N::host::sr": "N::host::sr", "N::host/SatisfyRequirementUsage#2": "absent",
		}},
		{"TextualRepresentation", "representedElement", map[string]any{"N::asJava": "N", "N::W::inner": "N::W"}},
	}
	for _, test := range cases {
		got := interchangeProperties(t, redefiningPropertiesModel, test.metaclass, test.property)
		for key := range got {
			if _, wanted := test.want[key]; !wanted {
				delete(got, key)
			}
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s::%s = %v, want %v", test.metaclass, test.property, got, test.want)
		}
	}
}

// An assignment's referent and target and a terminate's occurrence are read off the graph alone (SysML 8.3.17.5,
// 8.3.17.16); an unresolved referent leaves both assignment properties out.
func TestInterchangeStatesAssignmentAndTerminateArguments(t *testing.T) {
	t.Parallel()
	referent := interchangeProperties(t, redefiningPropertiesModel, "AssignmentActionUsage", "referent")
	target := interchangeProperties(t, redefiningPropertiesModel, "AssignmentActionUsage", "targetArgument")
	for _, test := range []struct {
		action           string
		referent, target any
	}{
		{"N::Counter::incr/AssignmentActionUsage#1", "N::Counter::count", nil},
		{"N::Counter::deep/AssignmentActionUsage#1", "N::Counter::sub::n", "FeatureReferenceExpression"},
		{"N::Counter::bad/AssignmentActionUsage#1", "absent", "absent"},
		// A chain with a link that resolves to nothing, last or in the middle, names no feature either.
		{"N::Counter::badLink/AssignmentActionUsage#1", "absent", "absent"},
		{"N::Counter::badMiddle/AssignmentActionUsage#1", "absent", "absent"},
	} {
		if referent[test.action] != test.referent || target[test.action] != test.target {
			t.Errorf("%s: referent %v, targetArgument %v; want %v, %v",
				test.action, referent[test.action], target[test.action], test.referent, test.target)
		}
	}
	terminated := interchangeProperties(t, redefiningPropertiesModel, "TerminateActionUsage", "terminatedOccurrenceArgument")
	if value, stated := terminated["N::Counter::stop/TerminateActionUsage#1"]; !stated || value != nil {
		t.Errorf("a bare terminate states %v, want null", value)
	}
	// The writer states `terminate sub` as an owned expression, not as the value of a parameter: left out.
	if value := terminated["N::Counter::stopIt/TerminateActionUsage#1"]; value != "absent" {
		t.Errorf("terminate with an owned expression states %v, want it left out", value)
	}
}

// A document from another writer that states no referent has it read from the assignment's memberships: the
// first Feature a membership that is no FeatureMembership names, and none where it names a definition.
func TestInterchangeReadsAnAssignmentReferentFromItsMemberships(t *testing.T) {
	t.Parallel()
	const model = `package N {
    part def Counter {
        attribute count : ScalarValues::Integer := 0;
        action incr { assign count := count + 1; }
    }
}
`
	for _, test := range []struct {
		name, member string
		want         any
	}{
		{"feature", "N::Counter::count", "N::Counter::count"},
		{"definition", "N::Counter", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ids, names := map[string]string{}, map[string]string{}
			elements := externalInterchange(t, model, func(elements []map[string]any) {
				for _, element := range elements {
					if name, ok := element["qualifiedName"].(string); ok {
						ids[name] = element["@id"].(string)
					}
				}
				var assignment string
				for _, element := range elements {
					if element["@type"] == "AssignmentActionUsage" {
						assignment = element["@id"].(string)
						delete(element, "referent")
						delete(element, "targetArgument")
					}
				}
				edited := 0
				for _, element := range elements {
					owner := referenceIDs(element["owningRelatedElement"])
					if element["@type"] == "Membership" && len(owner) == 1 && owner[0] == assignment {
						element["memberElement"] = map[string]any{"@id": ids[test.member]}
						edited++
					}
				}
				if assignment == "" || edited != 1 {
					t.Fatalf("assignment %q with %d memberships naming its referent, want one", assignment, edited)
				}
			})
			for name, id := range ids {
				names[id] = name
			}
			for _, element := range elements {
				if element["@type"] != "AssignmentActionUsage" {
					continue
				}
				value, stated := element["referent"]
				var got any
				if reference := referenceIDs(value); len(reference) == 1 {
					got = names[reference[0]]
				}
				if !stated || got != test.want {
					t.Errorf("referent stated %t as %v (%v), want %v", stated, got, value, test.want)
				}
			}
		})
	}
}

// Metadata an assignment owns is a Feature under a membership that is no FeatureMembership, and is not the
// referent even where another writer lists it first (SysML 8.3.17.5: "not a MetadataFeature").
func TestInterchangeAssignmentReferentIsNotItsMetadata(t *testing.T) {
	t.Parallel()
	const model = `package N {
    metadata def M;
    part def Counter {
        attribute count : ScalarValues::Integer := 0;
        action incr { assign count := count + 1 { @M; } }
    }
}
`
	var count string
	elements := externalInterchange(t, model, func(elements []map[string]any) {
		types := map[string]any{}
		for _, element := range elements {
			types[element["@id"].(string)] = element["@type"]
			if element["qualifiedName"] == "N::Counter::count" {
				count = element["@id"].(string)
			}
		}
		moved := false
		for _, element := range elements {
			if element["@type"] != "AssignmentActionUsage" {
				continue
			}
			delete(element, "referent")
			delete(element, "targetArgument")
			owned := element["ownedRelationship"].([]any)
			for i, relationship := range owned {
				if id := referenceIDs(relationship); len(id) == 1 && types[id[0]] == "OwningMembership" {
					element["ownedRelationship"] = append([]any{relationship}, append(owned[:i:i], owned[i+1:]...)...)
					moved = true
					break
				}
			}
		}
		if !moved || count == "" {
			t.Fatalf("metadata membership moved first: %t, count %q", moved, count)
		}
	})
	for _, element := range elements {
		if element["@type"] != "AssignmentActionUsage" {
			continue
		}
		if got := referenceIDs(element["referent"]); len(got) != 1 || got[0] != count {
			t.Errorf("referent is %v, want the assigned feature %s", element["referent"], count)
		}
	}
}

// A library feature is named by reference, so its own relationships are not in the document; an assignment
// to one, directly or as the last link of a resolved chain, still states it.
func TestInterchangeAssignmentReferentMayBeALibraryFeature(t *testing.T) {
	t.Parallel()
	const model = `package N {
    part def P {
        part sub;
        action direct { assign done := null; }
        action qualified { assign Occurrences::Occurrence::startShot := null; }
        action chained { assign sub.startShot := null; }
    }
}
`
	document, err := convert.ConvertWith("m.sysml", []byte(model),
		convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	assignments := 0
	for _, element := range elements {
		if element["@type"] != "AssignmentActionUsage" {
			continue
		}
		assignments++
		if _, stated := element["referent"].(map[string]any); !stated {
			t.Errorf("assignment %v states referent %v, want the library feature", element["@id"], element["referent"])
		}
		if _, stated := element["targetArgument"]; !stated {
			t.Errorf("assignment %v states no targetArgument", element["@id"])
		}
	}
	if assignments != 3 {
		t.Fatalf("%d assignments, want 3", assignments)
	}
}
