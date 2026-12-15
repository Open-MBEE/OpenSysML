package export_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A connector with one end that resolves to nothing relates the end that does, at the position it was written
// at, whatever its kind and named or not: relatedFeature is derived end by end (KerML 8.3.4.5.3).
func TestConnectorWithUnresolvedEndRelatesItsResolvedEnd(t *testing.T) {
	t.Parallel()
	const src = `package P {
	part def Structure {
		part a; part b;
		connection namedConnection connect a to missing;
		connection namedConnectionSource connect missing to b;
		connect a to missing;
		connect missing to b;
		interface namedInterface connect a to missing;
		interface connect a to missing;
		binding namedBinding bind a = missing;
		bind a = missing;
		bind missing = b;
	}
	action def Behavior {
		action a; action b;
		succession namedSuccession first a then missing;
		succession namedSuccessionSource first missing then b;
		succession first a then missing;
		first a then missing;
		first missing then b;
		message namedMessage from a to missing;
		message from a to missing;
	}
	action def Shorthand { action a; first a; then missing; }
	action def AfterMember { action a; then missing; }
	state def Machine { state a; then missing; }
}
`
	out, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(out, &elements); err != nil {
		t.Fatalf("decode: %v", err)
	}
	byID := map[string]map[string]any{}
	for _, element := range elements {
		byID[element["@id"].(string)] = element
	}
	names := func(value any) []string {
		var out []string
		add := func(item any) {
			ref, _ := item.(map[string]any)
			id, _ := ref["@id"].(string)
			name, _ := byID[id]["name"].(string)
			out = append(out, name)
		}
		switch v := value.(type) {
		case map[string]any:
			add(v)
		case []any:
			for _, item := range v {
				add(item)
			}
		}
		return out
	}
	one := func(got []string, want string) bool { return len(got) == 1 && got[0] == want }
	counts := map[string]int{}
	for _, element := range elements {
		kind, _ := element["@type"].(string)
		switch kind {
		case "ConnectionUsage", "InterfaceUsage", "BindingConnectorAsUsage", "SuccessionAsUsage", "FlowUsage":
		default:
			continue
		}
		owner := names(element["owner"])
		if len(owner) != 1 {
			continue
		}
		counts[kind]++
		where := owner[0] + " " + kind + " " + names(map[string]any{"@id": element["@id"]})[0]
		related := names(element["relatedFeature"])
		source, target := names(element["sourceFeature"]), names(element["targetFeature"])
		if len(related) != 1 || (related[0] != "a" && related[0] != "b") {
			t.Errorf("%s: relatedFeature %v, want the one end that resolves", where, related)
			continue
		}
		if got := names(element["relatedElement"]); !one(got, related[0]) {
			t.Errorf("%s: relatedElement %v, want %v", where, got, related)
		}
		// The resolved end keeps the position it was written at: the first is the source, the second the target.
		wantSource, wantTarget := []string{related[0]}, []string(nil)
		if related[0] == "b" {
			wantSource, wantTarget = nil, []string{"b"}
		}
		if !slices.Equal(source, wantSource) || !slices.Equal(target, wantTarget) {
			t.Errorf("%s: sourceFeature %v, targetFeature %v; want %v and %v", where, source, target, wantSource, wantTarget)
		}
		if got, gotTarget := names(element["source"]), names(element["target"]); !slices.Equal(got, wantSource) || !slices.Equal(gotTarget, wantTarget) {
			t.Errorf("%s: source %v, target %v; want %v and %v", where, got, gotTarget, wantSource, wantTarget)
		}
	}
	want := map[string]int{"ConnectionUsage": 4, "InterfaceUsage": 2, "BindingConnectorAsUsage": 3, "SuccessionAsUsage": 8, "FlowUsage": 2}
	for kind, n := range want {
		if counts[kind] != n {
			t.Errorf("%d %s in the model, want %d", counts[kind], kind, n)
		}
	}
}
