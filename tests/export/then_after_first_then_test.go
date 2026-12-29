package export_test

import (
	"errors"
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

// A normative graph owns `in action p` through a ParameterMembership, which makes it no source either.
func TestThenIsReadPastAnActionParameterOfANormativeGraph(t *testing.T) {
	t.Parallel()
	const src = "package P {\n    action def Step;\n    action def A {\n        action c;\n        action j;\n        in action p : Step;\n        first c then j;\n        then action d;\n    }\n}\n"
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
	if !strings.Contains(string(back), "first c then j;\n        then action d;") {
		t.Fatalf("the `then` should still follow the succession:\n%s", back)
	}
}
