package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// sourceTextFreeRoundTrip converts src to Turtle, writes it back from the graph alone and
// requires the source and, on a second hop, the same graph.
func sourceTextFreeRoundTrip(t *testing.T, src string) {
	t.Helper()
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	stripped := withoutTriples(t, turtle, "sysx:sourceText")
	back, err := convert.Convert("m.ttl", stripped, convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v", err)
	}
	if string(back) != src {
		t.Errorf("the notation written from the graph is not the source:\n%s\nwant\n%s", back, src)
	}
	again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("the notation written back does not convert: %v\n%s", err, back)
	}
	if got := withoutTriples(t, again, "sysx:sourceText"); string(got) != string(stripped) {
		t.Errorf("the graph of the notation written back differs:\n%s\nwant\n%s", got, stripped)
	}
}

// A member of an unnamed assignment's or send's body that holds a reference is written back from the graph.
func TestUnnamedStatementBodyMemberReferenceRoundTrips(t *testing.T) {
	const action = "package R {\n    part def P;\n    part def Sig;\n    action def A {\n" +
		"        attribute number : ScalarValues::Integer;\n        in part tgt : P;\n%s    }\n}\n"
	const machine = "package R {\n    part def P;\n    state def M {\n" +
		"        attribute number : ScalarValues::Integer;\n        state a;\n        state b;\n%s    }\n}\n"
	for _, tc := range []struct{ name, in, members string }{
		{"assignment_typed_member", action, "        assign number := 1 {\n            part q : P;\n        }\n"},
		{"assignment_nested_assignment", action, "        assign number := 2 {\n            assign number := 3;\n        }\n"},
		{"effect_typed_member", machine, "        transition first a do assign number := 1 {\n            part q : P;\n        } then b;\n"},
		{"effect_nested_assignment", machine, "        transition first a do assign number := 1 {\n            assign number := 3;\n        } then b;\n"},
		{"send_typed_member", action, "        send Sig() to tgt {\n            part q : P;\n        }\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sourceTextFreeRoundTrip(t, strings.Replace(tc.in, "%s", tc.members, 1))
		})
	}
}

// A bare send in the body of an action written as an assignment is a node of its own, so the id it
// declares names it in the graph and comes back from the graph alone.
func TestSendInNamedAssignmentBodyKeepsDeclaredID(t *testing.T) {
	const src = "package R {\n    part def P;\n    part def Sig;\n    action def A {\n" +
		"        attribute number : ScalarValues::Integer;\n        in part tgt : P;\n" +
		"        action setIt assign number := 1 {\n            send Sig() to tgt {\n" +
		"                @IdentityMetadata::ElementId { id = \"send-id\"; }\n            }\n        }\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	if !strings.Contains(string(turtle), "sysml:elementId \"send-id\"") {
		t.Errorf("the send's declared id is not its element id in the graph")
	}
	sourceTextFreeRoundTrip(t, src)
}

// An assignment's value invoked with a body, and an assignment's own body, are told apart again in
// the notation written from the graph alone: it converts, and to the same graph.
func TestAssignmentBodyFormsRoundTrip(t *testing.T) {
	const call = "F { in i : ScalarValues::Integer; i }"
	for _, statement := range []string{
		"assign x := (" + call + ");",
		"assign x := " + call + ";",
		"assign x := if c ? " + call + " else 0;",
		"assign x := if c ? (" + call + ") else 0;",
		"assign x := if c ? 0 else " + call + ";",
		"assign x := F { in i : ScalarValues::Integer; };",
		"assign x := (F { in i : ScalarValues::Integer; });",
		"assign x := if x > 0 ? F { in i : ScalarValues::Integer; } else 0;",
		"assign x := if x > 0 ? (F { in i : ScalarValues::Integer; }) else 0;",
		"assign x := if c ? " + call + " else " + call + " {\n            in p;\n            doc /* note */\n        }",
		"assign x := " + call + " { in p; doc /* note */ }",
		"assign x := x { in p; doc /* note */ }",
		"assign x := x { in p; action a { action b; } }",
		"assign x := x { in p; assign x := x { in q; doc /* note */ } }",
		"action n assign x := x { in p; doc /* note */ }",
		"action n /* note */ send m to t { in m : P; }",
		"action n /* a */ /* b */ send m to t { in m : P; }",
		"action n // note\n            send m to t { in m : P; }",
		"action n /* note */ assign x := x { in p; doc /* note */ }",
		"action n /* note */ assign x := " + call + ";",
	} {
		t.Run(statement, func(t *testing.T) {
			src := "package R {\n    part def P;\n    calc def F {\n        in g;\n        return : ScalarValues::Integer;\n    }\n" +
				"    action def A {\n        in part t : P;\n        attribute x : ScalarValues::Integer;\n" +
				"        attribute c : ScalarValues::Boolean;\n        " + statement + "\n    }\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			stripped := withoutLayout(t, turtle)
			back, err := convert.Convert("m.ttl", stripped, convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation: %v", err)
			}
			again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("the notation written back does not convert: %v\n%s", err, back)
			}
			if got := withoutLayout(t, again); string(got) != string(stripped) {
				t.Errorf("the graph of the notation written back differs:\n%s\nwant\n%s\nfrom\n%s", got, stripped, back)
			}
		})
	}
}
