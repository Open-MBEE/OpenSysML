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

// A directioned usage is a parameter, no node a `then` sequences from, so the graph's reader looks past it
// as the parser does: after a succession, and with no succession between.
func TestThenIsReadPastAParameterInTheGraph(t *testing.T) {
	t.Parallel()
	for name, between := range map[string]string{
		"first":            "in p;\n        first c then j;",
		"succession first": "in p;\n        succession first c then j;",
		"parameter alone":  "out p;",
		"parameter last":   "first c then j;\n        inout p;",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "package P {\n    action def A {\n        action c;\n        action j;\n        " + between + "\n        then action d;\n    }\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			if back := structuralRoundTrip(t, "m", turtle); string(back) != src {
				t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
			}
		})
	}
}
