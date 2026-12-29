package export_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// `first c then j;` is a succession with or without the keyword (§7.13.5), so the `then` after it sequences
// from `j` (§7.17.4); a graph sequencing it from `c`, as an older export does, is refused, not re-sequenced.
func TestThenAfterFirstThenSequencesFromTheNearestOccurrence(t *testing.T) {
	t.Parallel()
	for name, head := range map[string]string{
		"first":            "first c then j;",
		"succession first": "succession first c then j;",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "package P {\n    action def A {\n        action c;\n        action j;\n        " + head + "\n        then action d;\n    }\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			const stated, older = "sysml:sourceFeature elmt:P__A__j", "sysml:sourceFeature elmt:P__A__c"
			if strings.Count(string(turtle), stated) != 1 || strings.Count(string(turtle), older) != 1 {
				t.Fatalf("the graph should state c -> j and j -> d:\n%s", turtle)
			}
			if back := structuralRoundTrip(t, "m", turtle); string(back) != src {
				t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
			}
			moved := strings.Replace(string(turtle), stated, older, 1)
			_, err = convert.Convert("m.ttl", withoutTriples(t, []byte(moved), "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
			var unsupported *export.UnsupportedError
			if !errors.As(err, &unsupported) {
				t.Fatalf("want an UnsupportedError for a `then` sequenced from c, got %v", err)
			}
		})
	}
}

// The graph's reader looks past a usage written with a direction, as the parser does; a `subject`, `actor`
// or `stakeholder` is written with none and stays the source, though the graph states it `in`.
func TestThenIsReadPastAParameterInTheGraph(t *testing.T) {
	t.Parallel()
	const def, body = "action def Step;\n    part def Vehicle;\n    ", "action c;\n        action j;\n        "
	skipped := []string{
		"in p;", "out p;", "inout p;", "in p : Vehicle;", "out p : Vehicle;", "inout p : Vehicle;", "return p;",
		"in attribute p;", "in action p : Step;", "in item p;", "in part p : Vehicle;",
	}
	cases := map[string]struct{ owner, body, source string }{
		"parameter alone": {"action def A", body + "out p;\n        then action d;", "j"},
		"parameter last":  {"action def A", body + "first c then j;\n        inout p;\n        then action d;", "j"},
		"subject":         {"use case def A", "subject v : Vehicle;\n        " + body + "first c then j;\n        then action d;", "j"},
		"subject source":  {"use case def A", body + "subject v : Vehicle;\n        first c then j;\n        then action d;", "v"},
		"actor":           {"use case def A", body + "actor r : Vehicle;\n        first c then j;\n        then action d;", "r"},
		// A requirement's body is no behavior's, so its succession reads back with the keyword.
		"stakeholder": {"requirement def A", "action c;\n        action j;\n        stakeholder s : Vehicle;\n        succession first c then j;\n        then action d;", "s"},
	}
	for _, parameter := range skipped {
		for _, head := range []string{"first c then j;", "succession first c then j;"} {
			cases[parameter+" "+head] = struct{ owner, body, source string }{"action def A", body + parameter + "\n        " + head + "\n        then action d;", "j"}
		}
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "package P {\n    " + def + c.owner + " {\n        " + c.body + "\n    }\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			if stated := "sysml:sourceFeature elmt:P__A__" + c.source; !strings.Contains(string(turtle), stated) {
				t.Fatalf("the graph should sequence d from %s:\n%s", c.source, turtle)
			}
			if back := structuralRoundTrip(t, "m", turtle); string(back) != src {
				t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
			}
		})
	}
}

// A graph that records no spelling states no source for the `then`, so the reader infers it past the parameter.
func TestThenSourceIsInferredPastAParameter(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ owner, member string }{
		"in":      {"action def A", "in p;"},
		"out":     {"action def A", "out p;"},
		"inout":   {"action def A", "inout p;"},
		"return":  {"action def A", "return p;"},
		"subject": {"use case def A", "subject v;"},
		"actor":   {"use case def A", "actor r;"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "package P {\n    " + c.owner + " {\n        action j;\n        " + c.member + "\n        then action d;\n    }\n}\n"
			if back := interchangeRoundTrip(t, src); back != src {
				t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
			}
		})
	}
}

// A normative graph owns `in action p` through a ParameterMembership: no source either, and read back with its
// direction, without which the parser would sequence `d` from `p`.
func TestThenIsReadPastAnActionParameterOfANormativeGraph(t *testing.T) {
	t.Parallel()
	for _, direction := range []string{"in", "out", "inout"} {
		t.Run(direction, func(t *testing.T) {
			t.Parallel()
			src := "package P {\n    action def Step;\n    action def A {\n        action c;\n        action j;\n        " + direction +
				" action p : Step;\n        first c then j;\n        then action d;\n    }\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			const owned, normative = "elmt:P__A__p_om\n    a sysml:FeatureMembership", "elmt:P__A__p_om\n    a sysml:ParameterMembership"
			if strings.Count(string(turtle), owned) != 1 {
				t.Fatalf("the graph should own p through one FeatureMembership:\n%s", turtle)
			}
			graph := withoutTriples(t, []byte(strings.Replace(string(turtle), owned, normative, 1)), "sysx:sourceText")
			back, err := convert.Convert("m.ttl", graph, convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation: %v", err)
			}
			if string(back) != src {
				t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
			}
			again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle again: %v", err)
			}
			if !bytes.Equal(again, turtle) {
				t.Fatalf("the notation read back states a different model:\n%s", again)
			}
		})
	}
}

// A loop's body and an `if`'s branch are action parameters too, written with no direction.
func TestLoopAndIfBodyParametersAreWrittenWithoutADirection(t *testing.T) {
	t.Parallel()
	for name, member := range map[string]string{
		"loop":    "loop action body {\n            perform q;\n        } until x > 5;",
		"while":   "action adv while x > 1 action advance {\n            perform q;\n        } until x > 5;",
		"for":     "for i in xs action each {\n            perform q;\n        }",
		"if":      "if x > 1 action inc {\n            perform q;\n        } else action dec {\n        }",
		"else if": "if x > 1 {\n            perform q;\n        } else if x > 0 action low {\n        }",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "package P {\n    action def A {\n        attribute x : ScalarValues::Integer;\n        attribute xs : ScalarValues::Integer[*];\n        action q;\n        " +
				member + "\n    }\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			if back := structuralRoundTrip(t, "m", turtle); string(back) != src {
				t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
			}
			if back := interchangeRoundTrip(t, src); back != src {
				t.Fatalf("the interchange form changed the notation\n--- want ---\n%s\n--- got ---\n%s", src, back)
			}
		})
	}
}

// A `then` whose graph states its source and no target targets the member after it, a parameter included:
// the inference looks past a parameter for the source only.
func TestThenTargetIsInferredAsADirectedMember(t *testing.T) {
	t.Parallel()
	const then, after = "action j;\n        then %s p;\n        action q;\n", "action j;\n        %s p;\n        then action q;\n"
	for name, c := range map[string]struct {
		metaclass, direction string
		ahead                bool
		want                 string
	}{
		"in action p":  {"ActionUsage", "in", true, fmt.Sprintf(then, "in action")},
		"out action p": {"ActionUsage", "out", true, fmt.Sprintf(then, "out action")},
		"in p":         {"ReferenceUsage", "in", true, fmt.Sprintf(then, "in")},
		// Listed after `p`, the succession has `q` alone after it: `p` is no source, so `j` leads to `q`.
		"listed after p": {"ActionUsage", "in", false, fmt.Sprintf(after, "in action")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			const src = "package P {\n    action def A {\n        action j;\n        then action p;\n        action q;\n    }\n}\n"
			document, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON)
			if err != nil {
				t.Fatalf("to api-json: %v", err)
			}
			back, err := convert.Convert("m.json", targetlessThen(t, document, c.metaclass, c.direction, c.ahead), convert.FormatAPIJSON, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation: %v", err)
			}
			if !strings.Contains(string(back), c.want) {
				t.Fatalf("want %q in the notation read back:\n%s", c.want, back)
			}
			again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
			if c.metaclass != "ActionUsage" {
				// Known limit, as before this pin: the parser sequences no reference usage and refuses `then in p;`.
				if err == nil || !strings.Contains(err.Error(), "cannot sequence a reference usage") {
					t.Fatalf("re-parsing %q should be refused as sequencing a reference usage, got: %v", c.want, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("to turtle again: %v", err)
			}
			target := "q"
			if c.ahead {
				target = "p"
			}
			for _, end := range []string{"sysml:sourceFeature elmt:P__A__j", "sysml:targetFeature elmt:P__A__" + target} {
				if strings.Count(string(again), end) != 1 {
					t.Fatalf("the notation read back should state %s once:\n%s", end, again)
				}
			}
		})
	}
}

// targetlessThen rewrites the element graph of `action j; then action p; action q;` as another tool states it:
// no extension property, `p` directed, and the succession, listed ahead of `p` or after it, with its target end empty.
func targetlessThen(t *testing.T, document []byte, metaclass, direction string, listedAhead bool) []byte {
	t.Helper()
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	id := func(v any) string {
		reference, _ := v.(map[string]any)
		name, _ := reference["@id"].(string)
		return name
	}
	const succession, target = "P__A___402", "P__A__p"
	ahead := func(list []any) []any {
		at := func(name string) int { return slices.IndexFunc(list, func(v any) bool { return id(v) == name }) }
		for _, suffix := range []string{"", "_om"} {
			if from, to := at(succession+suffix), at(target+suffix); listedAhead && from > to && to >= 0 {
				moved := list[from]
				list = slices.Insert(slices.Delete(list, from, from+1), to, moved)
			}
		}
		return list
	}
	var out []any
	found := false
	for _, element := range elements {
		if element["@type"] == "ReferenceSubsetting" && id(element["referencedFeature"]) == target {
			found = true
			continue
		}
		for key, value := range element {
			list, isList := value.([]any)
			switch {
			case strings.HasPrefix(key, "sysx:") || strings.HasPrefix(key, "opensysml:"):
				delete(element, key)
			case id(value) == succession+"_pend1_prs":
				element[key] = nil
			case isList:
				element[key] = ahead(slices.DeleteFunc(list, func(v any) bool { return id(v) == succession+"_pend1_prs" }))
			}
		}
		switch element["@id"] {
		case target:
			element["@type"], element["direction"], element["isComposite"] = metaclass, direction, false
		case succession:
			for _, key := range []string{"targetFeature", "target", "relatedFeature", "relatedElement"} {
				delete(element, key)
			}
		}
		out = append(out, element)
	}
	if !found {
		t.Fatalf("the graph should state the target end's reference to %s", target)
	}
	rewritten, err := json.Marshal(ahead(out))
	if err != nil {
		t.Fatal(err)
	}
	return rewritten
}
