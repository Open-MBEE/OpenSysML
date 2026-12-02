package export_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

const interchangeSource = `package Garage {
	part def Wheel;
	part def Car {
		part wheel : Wheel[4];
	}
}
`

func interchangeElements(t *testing.T, options export.APIJSONOptions) ([]byte, []map[string]json.RawMessage) {
	t.Helper()
	return interchangeElementsOf(t, interchangeSource, options)
}

func interchangeElementsOf(t *testing.T, source string, options export.APIJSONOptions) ([]byte, []map[string]json.RawMessage) {
	t.Helper()
	graph, err := convert.ModelGraph(
		[]convert.Input{{Name: "garage.sysml", Data: []byte(source)}}, convert.Options{ID: export.IDUUID})
	if err != nil {
		t.Fatal(err)
	}
	document, err := export.WriteAPIJSONWithOptions(graph, options)
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]json.RawMessage
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	return document, elements
}

// KerML 10.4.1: an element of the interchange form carries its uuid, its metaclass and
// properties of that metaclass, and nothing of the mapping's own.
func TestAPIJSONInterchangeStatesOnlyMetaclassProperties(t *testing.T) {
	t.Parallel()
	uuid := regexp.MustCompile(`^"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}"$`)
	_, elements := interchangeElements(t, export.APIJSONOptions{Interchange: true})
	if len(elements) == 0 {
		t.Fatal("no elements")
	}
	for _, element := range elements {
		var metaclass string
		if err := json.Unmarshal(element["@type"], &metaclass); err != nil {
			t.Fatal(err)
		}
		if !uuid.Match(element["@id"]) {
			t.Errorf("%s: @id %s is no uuid", metaclass, element["@id"])
		}
		for key := range element {
			if key == "@id" || key == "@type" {
				continue
			}
			if _, declared := ontology.PropertyOf(metaclass, key); !declared {
				t.Errorf("%s %s states %q, which %s does not declare", metaclass, element["@id"], key, metaclass)
			}
		}
	}
}

// KerML 10.4.5: a derived property is stated even when it has no value, a multi-valued
// one as [] and a single-valued one as null, and the inherited members are stated.
func TestAPIJSONInterchangeStatesEmptyAndInheritedDerivedProperties(t *testing.T) {
	t.Parallel()
	_, elements := interchangeElements(t, export.APIJSONOptions{Interchange: true})
	var wheel, car map[string]json.RawMessage
	for _, element := range elements {
		switch string(element["declaredName"]) {
		case `"Wheel"`:
			wheel = element
		case `"Car"`:
			car = element
		}
	}
	if wheel == nil || car == nil {
		t.Fatal("Wheel or Car is not in the document")
	}
	for property, want := range map[string]string{
		"ownedFeature": "[]", "ownedUsage": "[]", "documentation": "[]", "ownedConjugator": "null", "shortName": "null",
	} {
		if got := string(bytes.TrimSpace(wheel[property])); got != want {
			t.Errorf("Wheel.%s = %q, want %s", property, got, want)
		}
	}
	for _, property := range []string{"feature", "inheritedFeature", "membership", "member", "ownedPart"} {
		value, stated := car[property]
		if !stated || !strings.Contains(string(value), `"@id"`) {
			t.Errorf("Car.%s = %q, want references", property, value)
		}
	}
}

// The option changes nothing unless given: the default form keeps the mapping's keys.
func TestAPIJSONInterchangeLeavesTheDefaultFormAlone(t *testing.T) {
	t.Parallel()
	document, _ := interchangeElements(t, export.APIJSONOptions{})
	if !bytes.Contains(document, []byte(`"sysx:`)) {
		t.Error("the default form lost its sysx: keys")
	}
}

// The interchange form states each body member's derived edges back to the expression
// that owns it; reading one refuses the cycle instead of following it without end.
func TestAPIJSONInterchangeExpressionBodyCycleIsRefused(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"expression_body_members.sysml", "expression_body_order.sysml"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source, err := os.ReadFile(filepath.Join("testdata", "convert", name))
			if err != nil {
				t.Fatal(err)
			}
			document, err := convert.ConvertWith(name, source, convert.FormatSysML, convert.FormatAPIJSON,
				convert.Options{Interchange: true})
			if err != nil {
				t.Fatal(err)
			}
			_, err = convert.Convert("model.json", document, convert.FormatAPIJSON, convert.FormatSysML)
			var unsupported *export.UnsupportedError
			if !errors.As(err, &unsupported) {
				t.Fatalf("expected an UnsupportedError, got %v", err)
			}
		})
	}
}

const interchangeDerivedSource = `package Derived {
	private import ScalarValues::*;
	// a note of the source layout
	metadata def Reviewed;
	part def Engine {
		attribute mass : Integer;
		attribute doubled = mass * 2;
		attribute fixed = 2 + 3;
		constraint light { mass < 5 }
		assert light;
		action run { action step; }
		perform run;
		@Reviewed;
	}
	action def Drive { action steer; }
	calc def Twice { in x : Integer; calc inner : Twice; x * 2 }
	package Selected {
		public import Derived::*;
		filter @Reviewed;
	}
}
`

// interchangeTyped returns the elements of one metaclass, in document order.
func interchangeTyped(t *testing.T, elements []map[string]json.RawMessage, metaclass string) []map[string]json.RawMessage {
	t.Helper()
	var typed []map[string]json.RawMessage
	for _, element := range elements {
		if string(element["@type"]) == `"`+metaclass+`"` {
			typed = append(typed, element)
		}
	}
	if len(typed) == 0 {
		t.Fatalf("the document holds no %s", metaclass)
	}
	return typed
}

// interchangeNamed maps each element's @id to its declaredName, "" for an unnamed one.
func interchangeNamed(t *testing.T, elements []map[string]json.RawMessage) map[string]string {
	t.Helper()
	names := map[string]string{}
	for _, element := range elements {
		var id string
		if err := json.Unmarshal(element["@id"], &id); err != nil {
			t.Fatal(err)
		}
		var name *string
		if raw, stated := element["declaredName"]; stated {
			if err := json.Unmarshal(raw, &name); err != nil {
				t.Fatal(err)
			}
		}
		if name != nil {
			names[id] = *name
		} else {
			names[id] = ""
		}
	}
	return names
}

// interchangeReferences reads a property as the names of the document's elements it
// references; a reference out of the document reads as "<library>".
func interchangeReferences(t *testing.T, names map[string]string, raw json.RawMessage) []string {
	t.Helper()
	type reference struct {
		ID string `json:"@id"`
	}
	var many []reference
	if err := json.Unmarshal(raw, &many); err != nil {
		var one *reference
		if err := json.Unmarshal(raw, &one); err != nil {
			t.Fatalf("%s is no reference: %v", raw, err)
		}
		if one != nil {
			many = []reference{*one}
		}
	}
	var out []string
	for _, ref := range many {
		name, held := names[ref.ID]
		if !held {
			name = "<library>"
		}
		out = append(out, name)
	}
	return out
}

// KerML 8.3.4.7.3: an Expression of the interchange form states whether it is model-level
// evaluable: a literal and an operator over literals are, a reference to a feature of a type is not.
func TestAPIJSONInterchangeStatesModelLevelEvaluability(t *testing.T) {
	t.Parallel()
	_, elements := interchangeElementsOf(t, interchangeDerivedSource, export.APIJSONOptions{Interchange: true})
	for _, literal := range interchangeTyped(t, elements, "LiteralInteger") {
		if got := string(literal["isModelLevelEvaluable"]); got != "true" {
			t.Errorf("LiteralInteger.isModelLevelEvaluable = %q, want true", got)
		}
	}
	for _, reference := range interchangeTyped(t, elements, "FeatureReferenceExpression") {
		if got := string(reference["isModelLevelEvaluable"]); got != "false" {
			t.Errorf("FeatureReferenceExpression.isModelLevelEvaluable = %q, want false for a feature of a type", got)
		}
	}
	evaluable := map[string]int{}
	for _, operator := range interchangeTyped(t, elements, "OperatorExpression") {
		var name string
		if err := json.Unmarshal(operator["operator"], &name); err != nil {
			t.Fatal(err)
		}
		if string(operator["instantiatedType"]) == "" || string(operator["instantiatedType"]) == "null" {
			t.Errorf("OperatorExpression %s states no instantiatedType", name)
		}
		evaluable[name+" "+string(operator["isModelLevelEvaluable"])]++
	}
	want := map[string]int{"+ true": 1, "* false": 2, "< false": 1, "@ true": 1}
	if len(evaluable) != len(want) {
		t.Fatalf("OperatorExpression evaluability = %v, want %v", evaluable, want)
	}
	for key, count := range want {
		if evaluable[key] != count {
			t.Errorf("OperatorExpression evaluability = %v, want %v", evaluable, want)
		}
	}
	for _, calculation := range interchangeTyped(t, elements, "CalculationDefinition") {
		if got := string(calculation["isModelLevelEvaluable"]); got != "false" {
			t.Errorf("CalculationDefinition.isModelLevelEvaluable = %q, want false outside the Kernel Function Library", got)
		}
	}
}

// The usages that reference another state it under the property their metaclass
// declares, and a definition states the steps and calculations it features.
func TestAPIJSONInterchangeStatesDerivedReferences(t *testing.T) {
	t.Parallel()
	_, elements := interchangeElementsOf(t, interchangeDerivedSource, export.APIJSONOptions{Interchange: true})
	names := interchangeNamed(t, elements)
	single := func(metaclass, property, want string) {
		t.Helper()
		for _, element := range interchangeTyped(t, elements, metaclass) {
			got := interchangeReferences(t, names, element[property])
			if len(got) != 1 || got[0] != want {
				t.Errorf("%s.%s = %v, want %s", metaclass, property, got, want)
			}
		}
	}
	single("PerformActionUsage", "performedAction", "run")
	single("PerformActionUsage", "eventOccurrence", "run")
	single("AssertConstraintUsage", "assertedConstraint", "light")
	single("MetadataUsage", "metaclass", "Reviewed")
	contains := func(metaclass, name, property, want string) {
		t.Helper()
		for _, element := range interchangeTyped(t, elements, metaclass) {
			if string(element["declaredName"]) != `"`+name+`"` {
				continue
			}
			for _, got := range interchangeReferences(t, names, element[property]) {
				if got == want {
					return
				}
			}
			t.Errorf("%s %s.%s = %s, want a reference to %s", metaclass, name, property, element[property], want)
			return
		}
		t.Errorf("the document holds no %s %s", metaclass, name)
	}
	contains("ActionDefinition", "Drive", "action", "steer")
	contains("CalculationDefinition", "Twice", "calculation", "inner")
	for _, element := range interchangeTyped(t, elements, "Package") {
		if string(element["declaredName"]) != `"Selected"` {
			continue
		}
		var conditions []json.RawMessage
		if err := json.Unmarshal(element["filterCondition"], &conditions); err != nil || len(conditions) != 1 {
			t.Errorf("Package.filterCondition = %s, want its one filter expression", element["filterCondition"])
		}
	}
	for _, constraint := range interchangeTyped(t, elements, "ConstraintUsage") {
		if _, stated := constraint["predicate"]; !stated {
			t.Error("ConstraintUsage states no predicate")
		}
	}
	for _, metadata := range interchangeTyped(t, elements, "MetadataUsage") {
		if _, stated := metadata["owningAnnotatingRelationship"]; !stated {
			t.Error("MetadataUsage states no owningAnnotatingRelationship")
		}
	}
}

// The normative SysML.json declares neither InvocationExpression::operand nor a note of
// the source layout: the interchange form states neither, and the default form keeps its notes.
func TestAPIJSONInterchangeLeavesOutWhatTheSchemaDoesNotDeclare(t *testing.T) {
	t.Parallel()
	hasNote := func(elements []map[string]json.RawMessage) bool {
		for _, element := range elements {
			if string(element["@type"]) == `"sysx:Note"` {
				return true
			}
		}
		return false
	}
	_, elements := interchangeElementsOf(t, interchangeDerivedSource, export.APIJSONOptions{Interchange: true})
	if hasNote(elements) {
		t.Error("the interchange form writes a sysx:Note")
	}
	for _, operator := range interchangeTyped(t, elements, "OperatorExpression") {
		if _, stated := operator["operand"]; stated {
			t.Error("an OperatorExpression of the interchange form states operand")
		}
		if _, stated := operator["argument"]; !stated {
			t.Error("an OperatorExpression of the interchange form states no argument")
		}
	}
	if _, elements := interchangeElementsOf(t, interchangeDerivedSource, export.APIJSONOptions{}); !hasNote(elements) {
		t.Error("the default form lost its sysx:Note")
	}
}

// SysML 8.3.19.3 and 8.3.20.4: a CalculationUsage and a ConstraintUsage are never
// model-level evaluable, whatever their result expression.
func TestAPIJSONInterchangeUsagesAreNotModelLevelEvaluable(t *testing.T) {
	t.Parallel()
	const source = `package P {
	calc c { 1 }
	constraint k { true }
}
`
	_, elements := interchangeElementsOf(t, source, export.APIJSONOptions{Interchange: true})
	for _, metaclass := range []string{"CalculationUsage", "ConstraintUsage"} {
		usages := interchangeTyped(t, elements, metaclass)
		if len(usages) != 1 {
			t.Fatalf("%d %s elements, want 1", len(usages), metaclass)
		}
		if got := string(usages[0]["isModelLevelEvaluable"]); got != "false" {
			t.Errorf("%s.isModelLevelEvaluable = %q, want false", metaclass, got)
		}
	}
}

// A referent many expressions share is walked once: a chain of bindings that each read
// the one before twice exports in time linear in its length.
func TestAPIJSONInterchangeSharedReferentsAreWalkedOnce(t *testing.T) {
	t.Parallel()
	var source strings.Builder
	source.WriteString("package P {\n\tattribute a0 = 1;\n")
	const bindings = 60
	for i := 1; i <= bindings; i++ {
		fmt.Fprintf(&source, "\tattribute a%d = a%d + a%d;\n", i, i-1, i-1)
	}
	source.WriteString("}\n")
	_, elements := interchangeElementsOf(t, source.String(), export.APIJSONOptions{Interchange: true})
	operators := interchangeTyped(t, elements, "OperatorExpression")
	if len(operators) != bindings {
		t.Fatalf("%d OperatorExpression elements, want %d", len(operators), bindings)
	}
	for _, operator := range operators {
		if got := string(operator["isModelLevelEvaluable"]); got != "true" {
			t.Errorf("OperatorExpression.isModelLevelEvaluable = %q, want true over package-level bindings", got)
		}
	}
}

// A referent whose answer a cycle cut short is still read once per path: each binding reads
// the previous one twice, and every one of them reaches the expression that reads itself.
func TestAPIJSONInterchangeCyclicReferentsAreReadOncePerPath(t *testing.T) {
	t.Parallel()
	var source strings.Builder
	source.WriteString("package P {\n\texpr x { x }\n\tfeature a0 = x + x;\n")
	const bindings = 60
	for i := 1; i <= bindings; i++ {
		fmt.Fprintf(&source, "\tfeature a%d = a%d + a%d;\n", i, i-1, i-1)
	}
	source.WriteString("}\n")
	_, elements := interchangeElementsOf(t, source.String(), export.APIJSONOptions{Interchange: true})
	operators := interchangeTyped(t, elements, "OperatorExpression")
	if len(operators) != bindings+1 {
		t.Fatalf("%d OperatorExpression elements, want %d", len(operators), bindings+1)
	}
	for _, operator := range operators {
		if got := string(operator["isModelLevelEvaluable"]); got != "true" {
			t.Errorf("OperatorExpression.isModelLevelEvaluable = %q, want true", got)
		}
	}
}

// A referent read along two paths is walked once: each binding reads the two before it, and
// every one of them reaches an expression that reads itself, alone or through another.
func TestAPIJSONInterchangeCyclicReferentsAreWalkedOnceAcrossPaths(t *testing.T) {
	t.Parallel()
	const bindings = 40
	for name, cycle := range map[string]string{
		"self":   "\texpr x { x }\n\tfeature a0 = x + x;\n",
		"mutual": "\texpr x { y }\n\texpr y { x }\n\tfeature a0 = x + y;\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var source strings.Builder
			source.WriteString("package P {\n" + cycle + "\tfeature a1 = a0 + x;\n")
			for i := 2; i <= bindings; i++ {
				fmt.Fprintf(&source, "\tfeature a%d = a%d + a%d;\n", i, i-1, i-2)
			}
			source.WriteString("}\n")
			_, elements := interchangeElementsOf(t, source.String(), export.APIJSONOptions{Interchange: true})
			operators := interchangeTyped(t, elements, "OperatorExpression")
			if len(operators) != bindings+1 {
				t.Fatalf("%d OperatorExpression elements, want %d", len(operators), bindings+1)
			}
			for _, operator := range operators {
				if got := string(operator["isModelLevelEvaluable"]); got != "true" {
					t.Errorf("OperatorExpression.isModelLevelEvaluable = %q, want true", got)
				}
			}
		})
	}
}

// An answer a cycle cut short is not kept: read under x, f's body stops at x and f is a
// referent with no value, which is evaluable (KerML 8.3.4.8.5); read on its own, f's body
// reaches fn, which no model-level evaluation may call (KerML 8.3.4.7.4).
func TestAPIJSONInterchangeCycleAnswersAreNotKept(t *testing.T) {
	t.Parallel()
	const source = `package P {
	function fn { in a; return : Anything = a; }
	expr x { f }
	expr f { x + fn(1) }
	feature m = x + f;
	feature n = f + x;
}
`
	_, elements := interchangeElementsOf(t, source, export.APIJSONOptions{Interchange: true})
	operators := interchangeTyped(t, elements, "OperatorExpression")
	if len(operators) != 3 {
		t.Fatalf("%d OperatorExpression elements, want 3", len(operators))
	}
	// In document order: f's `x + fn(1)`, m's `x + f`, n's `f + x`.
	for i, want := range []string{"false", "true", "true"} {
		if got := string(operators[i]["isModelLevelEvaluable"]); got != want {
			t.Errorf("OperatorExpression %d isModelLevelEvaluable = %q, want %s", i, got, want)
		}
	}
}

// TestAPIJSONInterchangeCycleAnswersFollowThePath exports models whose cycles overlap, where a
// referent is read again with another referent it reads on the path, and compares every
// expression's isModelLevelEvaluable (t, f, or - when absent) with a walk that keeps no answer.
func TestAPIJSONInterchangeCycleAnswersFollowThePath(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, source, want string }{
		{
			name: "shared referent read deeper",
			source: "" +
				"feature top = s + 1;\n" +
				"feature s = p + q;\n" +
				"feature q = w + 1;\n" +
				"feature p = e + q;\n" +
				"expr w { p + fn(1) }\n" +
				"expr e { s }\n",
			want: "fttttttttttfftftt",
		},
		{
			name: "three cycles",
			source: "" +
				"feature top = s + 1;\n" +
				"feature s = p + q + r;\n" +
				"feature q = w + 1;\n" +
				"feature p = e + q;\n" +
				"feature r = g + p;\n" +
				"expr w { p + fn(1) }\n" +
				"expr e { s }\n" +
				"expr g { s + q }\n",
			want: "ftttttttttttttttfftftttttt",
		},
		{
			name: "read before and after the cut",
			source: "" +
				"feature before = s + 1;\n" +
				"feature top = s + 1;\n" +
				"feature s = p + q;\n" +
				"feature q = w + 1;\n" +
				"feature p = e + q;\n" +
				"expr w { p + fn(1) }\n" +
				"expr e { s }\n" +
				"feature after = s + q;\n" +
				"feature last = p + s;\n",
			want: "fttttttttttttfftftttttttt",
		},
		{
			name: "declarations reversed",
			source: "" +
				"expr e { s }\n" +
				"expr w { p + fn(1) }\n" +
				"feature p = e + q;\n" +
				"feature q = w + 1;\n" +
				"feature s = p + q;\n" +
				"feature top = s + 1;\n",
			want: "fttfftftttttttttt",
		},
		{
			name: "three cycles reversed",
			source: "" +
				"expr g { s + q }\n" +
				"expr e { s }\n" +
				"expr w { p + fn(1) }\n" +
				"feature r = g + p;\n" +
				"feature p = e + q;\n" +
				"feature q = w + 1;\n" +
				"feature s = p + q + r;\n" +
				"feature top = s + 1;\n" +
				"feature after = q + s;\n",
			want: "fttttttfftftttttttttttttttttt",
		},
		{
			name: "deeper referent first",
			source: "" +
				"feature top = s + 1;\n" +
				"feature s = q + p;\n" +
				"feature q = w + 1;\n" +
				"feature p = q + e;\n" +
				"expr w { p + fn(1) }\n" +
				"expr e { s }\n",
			want: "fttttttttttfftftt",
		},
		{
			name: "expressions only",
			source: "" +
				"feature top = s + 1;\n" +
				"expr s { p + q }\n" +
				"expr q { w + 1 }\n" +
				"expr p { e + q }\n" +
				"expr w { p + fn(1) }\n" +
				"expr e { s }\n",
			want: "ftttttttttttttfftftt",
		},
		{
			name: "mixed",
			source: "" +
				"expr e0 { f1 + f5 }\n" +
				"expr e2 { f0 + 1 }\n" +
				"feature f0 = e1 + e1;\n" +
				"feature f2 = e3 + e3;\n" +
				"expr e4 { f6 }\n" +
				"feature f3 = f5 + e1;\n" +
				"feature f6 = e0 + e3;\n" +
				"feature f4 = e4 + e1;\n" +
				"expr e3 { f4 + e3 }\n" +
				"feature f1 = e4 + e3;\n" +
				"expr e5 { fn(1) + e4 }\n" +
				"feature f5 = fn(1) + f3;\n" +
				"expr e1 { f1 + e3 }\n",
			want: "ffftftttttttttttffttttttttttttttffftffftttt",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			source := "package P {\nfunction fn { in a; return : Anything = a; }\n" + test.source + "}\n"
			_, elements := interchangeElementsOf(t, source, export.APIJSONOptions{Interchange: true})
			var got strings.Builder
			for _, element := range elements {
				if !strings.HasSuffix(string(element["@type"]), `Expression"`) {
					continue
				}
				switch string(element["isModelLevelEvaluable"]) {
				case "true":
					got.WriteByte('t')
				case "false":
					got.WriteByte('f')
				default:
					got.WriteByte('-')
				}
			}
			if got.String() != test.want {
				t.Errorf("isModelLevelEvaluable over the expressions = %s, want %s", got.String(), test.want)
			}
		})
	}
}

// The interchange form writes no note, so no element of it references one.
func TestAPIJSONInterchangeReferencesNoNote(t *testing.T) {
	t.Parallel()
	const source = `package P {
	state def S {
		entry; then fork1;
		fork fork1; // split
		state a;
	}
}
`
	document, _ := interchangeElementsOf(t, source, export.APIJSONOptions{Interchange: true})
	if !bytes.Contains(document, []byte(`"sysx:Pseudostate"`)) {
		t.Fatal("the fixture states no pseudostate")
	}
	if bytes.Contains(document, []byte(`"sysx:note"`)) {
		t.Error("an element of the interchange form references a note")
	}
	if document, _ := interchangeElementsOf(t, source, export.APIJSONOptions{}); !bytes.Contains(document, []byte(`"sysx:note"`)) {
		t.Error("the default form states no note for the pseudostate")
	}
}

// externalInterchangeElements writes a toolkit export, read as a graph in the external form.
func externalInterchangeElements(t *testing.T, name string, options export.APIJSONOptions) []map[string]json.RawMessage {
	t.Helper()
	graph, err := export.ReadAPIJSON(toolkitFixture(t, name))
	if err != nil {
		t.Fatal(err)
	}
	document, err := export.WriteAPIJSONWithOptions(graph, options)
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]json.RawMessage
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	return elements
}

func TestAPIJSONInterchangeStatesDerivedPropertiesOfAnExternalGraph(t *testing.T) {
	t.Parallel()
	elements := externalInterchangeElements(t, "states.toolkit.compact.json", export.APIJSONOptions{Interchange: true})
	for _, element := range elements {
		for name, want := range map[string]string{"documentation": "[]", "shortName": "null"} {
			if got := string(element[name]); got != want {
				t.Errorf("%s %s: %s = %q, want %s", element["@type"], element["@id"], name, got, want)
			}
		}
		for _, name := range []string{"ownedElement", "textualRepresentation", "qualifiedName"} {
			if _, stated := element[name]; !stated {
				t.Errorf("%s %s: %s is not stated", element["@type"], element["@id"], name)
			}
		}
	}
	definitions := interchangeTyped(t, elements, "StateDefinition")
	for _, name := range []string{"ownedMember", "ownedFeature", "state"} {
		var references []json.RawMessage
		if err := json.Unmarshal(definitions[0][name], &references); err != nil || len(references) == 0 {
			t.Errorf("StateDefinition %s = %s, want the references the graph's memberships give", name, definitions[0][name])
		}
	}
}

func TestAPIJSONInterchangeLeavesTheDefaultFormOfAnExternalGraphAlone(t *testing.T) {
	t.Parallel()
	for _, element := range externalInterchangeElements(t, "states.toolkit.compact.json", export.APIJSONOptions{}) {
		for _, name := range []string{"documentation", "shortName", "ownedFeature", "textualRepresentation"} {
			if _, stated := element[name]; stated {
				t.Errorf("%s %s: the default form states %s", element["@type"], element["@id"], name)
			}
		}
	}
}

// A type the external writer states stands, though no typing of the graph gives it.
func TestAPIJSONInterchangeKeepsTheStatedTypesOfAnExternalGraph(t *testing.T) {
	t.Parallel()
	var source []map[string]json.RawMessage
	if err := json.Unmarshal(toolkitFixture(t, "p10.toolkit.full.json"), &source); err != nil {
		t.Fatal(err)
	}
	var extra json.RawMessage
	for _, element := range source {
		if string(element["@type"]) == `"PartDefinition"` {
			extra = json.RawMessage(`{"@id":` + string(element["@id"]) + `}`)
			break
		}
	}
	if extra == nil {
		t.Fatal("the fixture holds no PartDefinition")
	}
	want := map[string][]json.RawMessage{}
	for _, element := range source {
		var types []json.RawMessage
		if string(element["@type"]) != `"AttributeUsage"` || json.Unmarshal(element["type"], &types) != nil || len(types) == 0 {
			continue
		}
		types = append(types, extra)
		stated, err := json.Marshal(types)
		if err != nil {
			t.Fatal(err)
		}
		element["type"] = stated
		want[string(element["@id"])] = types
	}
	if len(want) == 0 {
		t.Fatal("the fixture holds no typed AttributeUsage")
	}
	document, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := export.ReadAPIJSON(document)
	if err != nil {
		t.Fatal(err)
	}
	written, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]json.RawMessage
	if err := json.Unmarshal(written, &elements); err != nil {
		t.Fatal(err)
	}
	for _, element := range elements {
		stated, ok := want[string(element["@id"])]
		if !ok {
			continue
		}
		var got []json.RawMessage
		if err := json.Unmarshal(element["type"], &got); err != nil || len(got) != len(stated) {
			t.Errorf("AttributeUsage %s: type = %s, want the %d types the export states", element["@id"], element["type"], len(stated))
		}
	}
}
