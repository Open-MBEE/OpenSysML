package export_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// `first c then j;` is a SuccessionAsUsage whether or not `succession` is written (SysML v2 §7.13.5), and a
// succession is no occurrence, so the `then` after either spelling sequences from `j` (§7.17.4). The graph
// states that source, gives the notation back without the source text, and a graph that sequences the
// `then` from `c`, as one exported before the two spellings agreed does, is refused, not re-sequenced.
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

// A usage written with a direction is a parameter, no node a `then` sequences from, so the graph's reader
// looks past it as the parser does; a `subject`, `actor` or `stakeholder` is written with none and stays the
// source, though the graph states it `in`.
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
