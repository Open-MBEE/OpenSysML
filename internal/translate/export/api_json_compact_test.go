package export

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

func TestCompactReferenceKeysAreExact(t *testing.T) {
	tests := []struct {
		name             string
		source           string
		literalType      string
		literalValue     any
		referenceLiteral bool
	}{
		{
			name:         "string",
			source:       `package P { attribute a = "x"; }`,
			literalType:  "LiteralString",
			literalValue: "x",
		},
		{
			name:         "integer",
			source:       `package P { attribute a = 3; }`,
			literalType:  "LiteralInteger",
			literalValue: json.Number("3"),
		},
		{
			name:         "boolean",
			source:       `package P { attribute a = true; }`,
			literalType:  "LiteralBoolean",
			literalValue: true,
		},
		{
			name:             "reference",
			source:           `package P { attribute b; attribute a = b; }`,
			referenceLiteral: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			file := source.New("compact.sysml", []byte(test.source))
			graph, err := ToRDF(file, parser.New(file).ParseFile())
			if err != nil {
				t.Fatal(err)
			}
			document, err := WriteAPIJSONCompact(graph, CompactAPIJSONOptions{})
			if err != nil {
				t.Fatal(err)
			}
			var compact struct {
				IDs           []string         `json:"ids"`
				ReferenceKeys []string         `json:"referenceKeys"`
				Elements      []map[string]any `json:"elements"`
			}
			decoder := json.NewDecoder(bytes.NewReader(document))
			decoder.UseNumber()
			if err := decoder.Decode(&compact); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(compact.ReferenceKeys, "ownedRelatedElement") {
				t.Errorf("referenceKeys %v omit ownedRelatedElement", compact.ReferenceKeys)
			}

			var literalID string
			var featureValue any
			for i, element := range compact.Elements {
				elementType, _ := element["@type"].(string)
				if test.referenceLiteral && strings.HasPrefix(elementType, "Literal") {
					if _, carriesValue := element["value"]; carriesValue {
						t.Errorf("%s literal carries value: %#v", elementType, element)
					}
				}
				if elementType == test.literalType {
					if i < len(compact.IDs) {
						literalID = compact.IDs[i]
					}
					if element["value"] != test.literalValue {
						t.Errorf("%s.value = %#v, want %#v", test.literalType, element["value"], test.literalValue)
					}
				}
				if element["@type"] == "FeatureValue" {
					featureValue = element["value"]
				}
			}
			if !test.referenceLiteral {
				if slices.Contains(compact.ReferenceKeys, "value") {
					t.Errorf("referenceKeys includes value for a literal: %v", compact.ReferenceKeys)
				}
				if literalID == "" {
					t.Fatalf("no %s element in compact output", test.literalType)
				}
				reference, ok := featureValue.(map[string]any)
				handle, handleOK := reference["@id"].(json.Number)
				if !ok || len(reference) != 1 || !handleOK {
					t.Fatalf("FeatureValue.value = %#v, want an @id handle", featureValue)
				}
				index, err := handle.Int64()
				if err != nil || index < 0 || int(index) >= len(compact.IDs) {
					t.Fatalf("FeatureValue.value handle %q is invalid", handle)
				}
				if compact.IDs[index] != literalID {
					t.Errorf("FeatureValue.value points to %q, want %q", compact.IDs[index], literalID)
				}
				return
			}

			if !slices.Contains(compact.ReferenceKeys, "value") {
				t.Errorf("referenceKeys omits value when it carries only references: %v", compact.ReferenceKeys)
			}
			handle, ok := featureValue.(json.Number)
			if !ok {
				t.Fatalf("FeatureValue.value = %#v, want a bare handle", featureValue)
			}
			index, err := handle.Int64()
			if err != nil || index < 0 || int(index) >= len(compact.IDs) {
				t.Fatalf("FeatureValue.value handle %q is invalid", handle)
			}
		})
	}
}

// Omitted makes the writer evaluate every derived property, so it is the reference the document
// written without evaluating the dropped ones must match.
func TestCompactOmitDerivedMatchesEvaluatedDocument(t *testing.T) {
	sources := map[string]string{
		"parts": `package P {
			attribute def Mass; port def Plug { in item power; out item status; }
			part def Vehicle { attribute mass : Mass; port plug : Plug; part wheel [4]; }
			part car : Vehicle { :>> mass; part spare :> wheel; }
			part grid { port outlet : ~Plug; } connect car.plug to grid.outlet;
		}`,
		"behavior": `package B {
			action def Drive { in speed; out distance; first start; then action go { in speed; } then done; }
			state def Modes { entry; then off; state off; state on; transition first off accept Drive then on; }
		}`,
		"requirements": `package R {
			part def Car { attribute mass = .01; }
			requirement def Light { subject car : Car; require constraint { car.mass <= 2.5 } }
			calc def Twice { in x; return y = 2 * x; } attribute twice = Twice(3);
		}`,
		"expression parameters": `package E {
			attribute def Real;
			calc def Scaled { in x : Real; { in y : Real; private attribute k : Real = 2; y * k + x } }
		}`,
	}
	keeps := map[string][]string{
		"none":         nil,
		"redefined":    {"memberName"},
		"names":        {"qualifiedName", "name", "ownedMemberName"},
		"over stated":  {"ownedMember", "featuringType", "input", "type"},
		"with members": {"definition", "directedFeature", "ownedElement"},
	}
	decode := func(t *testing.T, graph *rdf.Graph, opts CompactAPIJSONOptions) any {
		t.Helper()
		document, err := WriteAPIJSONCompact(graph, opts)
		if err != nil {
			t.Fatal(err)
		}
		var decoded any
		if err := json.Unmarshal(document, &decoded); err != nil {
			t.Fatal(err)
		}
		return decoded
	}
	for name, text := range sources {
		file := source.New(name+".sysml", []byte(text))
		graph, err := ToRDF(file, parser.New(file).ParseFile())
		if err != nil {
			t.Fatal(err)
		}
		for kept, keep := range keeps {
			for _, stubs := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/stubs=%t", name, kept, stubs), func(t *testing.T) {
					opts := CompactAPIJSONOptions{OmitDerived: true, KeepDerived: keep, IncludeLibraryStubs: stubs}
					skipped := decode(t, graph, opts)
					opts.Omitted = func(APIJSONOmission) {}
					if evaluated := decode(t, graph, opts); !reflect.DeepEqual(skipped, evaluated) {
						t.Errorf("document differs from the one written with every derived property evaluated")
					}
				})
			}
		}
	}
}

func TestCompactSkipsOnlyDroppedCompletedProperties(t *testing.T) {
	if compactSkipsCompleted(CompactAPIJSONOptions{}, nil) != nil {
		t.Error("a document that keeps derived properties skips some")
	}
	if compactSkipsCompleted(CompactAPIJSONOptions{OmitDerived: true, Omitted: func(APIJSONOmission) {}}, nil) != nil {
		t.Error("a caller told of omissions has properties skipped")
	}
	skips := compactSkipsCompleted(CompactAPIJSONOptions{OmitDerived: true}, map[string]bool{"memberName": true})
	if !skips("PartUsage", "directedFeature") {
		t.Error("PartUsage::directedFeature is evaluated although it is dropped")
	}
	if skips("OwningMembership", "ownedMemberName") {
		t.Error("ownedMemberName is skipped although the kept memberName takes its value")
	}
}

// The document is the same whether or not the dropped properties are evaluated, so only the work
// done shows that they are not.
func TestCompactOmitDerivedAllocatesLessThanEvaluatedDocument(t *testing.T) {
	var text strings.Builder
	text.WriteString("package P { port def Plug { in item power; } part def Unit { port plug : Plug; }\n")
	for i := range 20 {
		fmt.Fprintf(&text, "part def Unit%d :> Unit { part inner : Unit; } part unit%d : Unit%d;\n", i, i, i)
	}
	text.WriteString("}")
	file := source.New("units.sysml", []byte(text.String()))
	graph, err := ToRDF(file, parser.New(file).ParseFile())
	if err != nil {
		t.Fatal(err)
	}
	allocations := func(opts CompactAPIJSONOptions) float64 {
		return testing.AllocsPerRun(3, func() {
			if _, err := WriteAPIJSONCompact(graph, opts); err != nil {
				t.Fatal(err)
			}
		})
	}
	skipped := allocations(CompactAPIJSONOptions{OmitDerived: true})
	evaluated := allocations(CompactAPIJSONOptions{OmitDerived: true, Omitted: func(APIJSONOmission) {}})
	if skipped > 0.8*evaluated {
		t.Errorf("%.0f allocations without the dropped properties, %.0f with every one evaluated", skipped, evaluated)
	}
}
