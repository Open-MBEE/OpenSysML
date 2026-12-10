package export_test

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// impliedForms converts a model text to the API element form without the implied relationships
// of the model and with them, each keyed by "@id".
func impliedForms(t *testing.T, name, text string) (without, with map[string]map[string]any) {
	t.Helper()
	form := func(implied bool) map[string]map[string]any {
		file := source.New(name, []byte(text))
		documents := []export.ModelDocument{{File: file, Root: parser.New(file).ParseFile()}}
		var graph *rdf.Graph
		var err error
		if implied {
			graph, _, err = export.ModelElementGraphIncludingImplied(documents, export.IDQualifiedName)
		} else {
			graph, err = export.ModelElementGraphWith(documents, export.IDQualifiedName)
		}
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{InheritedMembers: true})
		if err != nil {
			t.Fatal(err)
		}
		var elements []map[string]any
		if err := json.Unmarshal(encoded, &elements); err != nil {
			t.Fatal(err)
		}
		return elementsByID(elements)
	}
	return form(false), form(true)
}

// A relationship the model implies takes no derived value away: what an element answers for
// these properties without the implied relationships it answers with them (issue #2415).
func TestImpliedRelationshipsKeepDerivedValues(t *testing.T) {
	cases := []struct {
		name, file, text, metaclass string
		properties                  []string
		// same is false where the implied relationships add to the value, which must still be stated.
		same bool
	}{
		{
			name: "the function of an operator that is the test of an if",
			file: "if.sysml",
			text: `action def A {
	if selectedSensor != null {
		assign reading := selectedSensor.reading;
	}
}`,
			metaclass:  "OperatorExpression",
			properties: []string{"function"},
			same:       true,
		},
		{
			name: "the calculation definition of a loop test",
			file: "loop.sysml",
			text: `package P {
	action def AW specializes Actions::Action {
		action loop1 subsets Actions::Action::whileLoops {
			in calc redefines Actions::WhileLoopAction::whileTest { test1 }
			in action body1 redefines Actions::WhileLoopAction::body { }
			in calc redefines Actions::WhileLoopAction::untilTest { test2 }
		}
	}
}`,
			metaclass:  "CalculationUsage",
			properties: []string{"calculationDefinition", "function"},
			same:       true,
		},
		{
			name: "the ends of a binding, which subset each other in the library",
			file: "binding.kerml",
			text: `package Connectors {
	class A {
		feature a : A;
		feature b : A;
		binding a = b;
		binding ab of a = b;
		binding {
			end feature references a;
			end feature references b;
		}
	}
}`,
			metaclass:  "Feature",
			properties: []string{"type", "feature", "featureMembership", "inheritedFeature", "endFeature"},
		},
		{
			name: "the memberships a filtered import selects by metadata",
			file: "filter.sysml",
			text: `package Meta { metadata def Safety; }
package LibA { #Meta::Safety part belt; }
package ClientA {
	private import LibA::*[@Meta::Safety];
	part a :> belt;
}`,
			metaclass:  "Package",
			properties: []string{"importedMembership"},
			same:       true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			without, with := impliedForms(t, c.file, c.text)
			ids := make([]string, 0, len(without))
			for id := range without {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			compared := 0
			for _, id := range ids {
				element := without[id]
				if element["@type"] != c.metaclass {
					continue
				}
				for _, property := range c.properties {
					value := element[property]
					if list, isList := value.([]any); value == nil || isList && len(list) == 0 {
						continue
					}
					compared++
					included, answered := with[id][property]
					switch {
					case !answered || included == nil:
						t.Errorf("%s: %s = %v without the implied relationships, absent with them", id, property, value)
					case c.same && !reflect.DeepEqual(value, included):
						t.Errorf("%s: %s = %v without the implied relationships, %v with them", id, property, value, included)
					}
				}
			}
			if compared == 0 {
				t.Fatalf("no %s answers %v without the implied relationships", c.metaclass, c.properties)
			}
		})
	}
}
