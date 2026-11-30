package export_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// An unnamed assignment, which no `about` can name, states its declared id in the body it ends in, and a
// node in an `if` branch or a loop body has its id honoured there; both come back from the graph alone.
func TestActionNodeDeclaredIDWithoutANameOrInABranch(t *testing.T) {
	const (
		inline = `@IdentityMetadata::ElementId { id = "11111111-2222-3333-4444-555555555555"; }`
		about  = `metadata : IdentityMetadata::ElementId about n { id = "11111111-2222-3333-4444-555555555555"; }`
	)
	for _, tc := range []struct{ name, body, metaclass string }{
		{"unnamed typed assignment",
			"action : Act assign p.w := 1 {\n            " + inline + "\n        }", "AssignmentActionUsage"},
		{"bare assignment",
			"assign p.w := 1 {\n            " + inline + "\n        }", "AssignmentActionUsage"},
		{"bare assignment between two others",
			"assign p.w := 0;\n        assign p.w := 1 {\n            " + inline + "\n        }\n        assign p.w := 2;", "AssignmentActionUsage"},
		{"unnamed assignment with a member",
			"action : Act assign p.w := 1 {\n            " + inline + "\n            action inner;\n        }", "AssignmentActionUsage"},
		{"unnamed assignment in a branch",
			"action m if p.w > 0 {\n            assign p.w := 1 {\n                " + inline + "\n            }\n        }", "AssignmentActionUsage"},
		{"unnamed assignment in a loop body",
			"while p.w < 3 {\n            assign p.w := 1 {\n                " + inline + "\n            }\n        }", "AssignmentActionUsage"},
		{"named assignment in a branch",
			"action m if p.w > 0 {\n            " + about + "\n            action n : Act assign p.w := 1;\n        }", "AssignmentActionUsage"},
		{"named assignment in the branch of an unnamed conditional",
			"if p.w > 0 {\n            " + about + "\n            action n : Act assign p.w := 1;\n        }", "AssignmentActionUsage"},
		{"named assignment in an else branch",
			"action m if p.w > 0 {\n            action n;\n        } else {\n            " + about + "\n            action n : Act assign p.w := 1;\n        }", "AssignmentActionUsage"},
		{"named conditional in a branch",
			"action m if p.w > 0 {\n            " + about + "\n            action n if true {\n                action x;\n            }\n        }", "IfActionUsage"},
		{"named assignment in a loop body",
			"while p.w < 3 {\n            " + about + "\n            action n : Act assign p.w := 1;\n        }", "AssignmentActionUsage"},
		{"action in a branch",
			"action m if p.w > 0 {\n            action n : Act {\n                " + inline + "\n            }\n        }", "ActionUsage"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package P {\n    @IdentityMetadata::ProjectRef { projectId = \"proj-1\"; }\n" +
				"    part def PD {\n        attribute w : ScalarValues::Integer;\n    }\n    part p : PD;\n    action def Act;\n    action def A {\n        " +
				tc.body + "\n    }\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			stated := "<urn:sysmlv2:element:11111111-2222-3333-4444-555555555555>\n    a sysml:" + tc.metaclass + " ;"
			if !strings.Contains(string(turtle), stated) {
				t.Fatalf("the graph does not state the node as one %s with its declared id:\n%s", tc.metaclass, turtle)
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
		})
	}
}

// An action usage declared in an `if` branch under an `about` annotation there keeps the id it declares.
func TestAboutAnnotationInABranchStatesTheID(t *testing.T) {
	src := "package P {\n    @IdentityMetadata::ProjectRef { projectId = \"proj-1\"; }\n    action def Act;\n    action def A {\n" +
		"        action m if true {\n            action n : Act;\n" +
		"            metadata : IdentityMetadata::ElementId about n { id = \"11111111-2222-3333-4444-555555555555\"; }\n        }\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	stated := "<urn:sysmlv2:element:11111111-2222-3333-4444-555555555555>\n    a sysml:ActionUsage ;"
	if !strings.Contains(string(turtle), stated) {
		t.Fatalf("the graph does not state the action under its declared id:\n%s", turtle)
	}
	back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v", err)
	}
	again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("the notation written back does not convert: %v\n%s", err, back)
	}
	if !strings.Contains(string(again), stated) {
		t.Errorf("the action lost its declared id on the way back:\n%s", back)
	}
}

// sysx:hasBody is stated on the assignment that ends in a body and on no other, in Turtle and in the
// api-json element form; the interchange form, which holds only metaclass properties, never states it.
func TestAssignmentStatesHasBodyOnlyWithABody(t *testing.T) {
	const src = "package P {\n    action def A {\n        attribute x : ScalarValues::Integer;\n" +
		"        assign x := 1;\n        assign x := 2 {\n            doc /* why */\n        }\n    }\n}\n"

	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	var stated []string
	for _, block := range strings.Split(string(turtle), "\n\n") {
		if !strings.Contains(block, "    a sysml:AssignmentActionUsage ;") {
			continue
		}
		switch {
		case strings.Contains(block, `sysx:hasBody "true"^^xsd:boolean`):
			stated = append(stated, "true")
		case strings.Contains(block, "sysx:hasBody"):
			stated = append(stated, "other")
		default:
			stated = append(stated, "absent")
		}
	}
	if got := strings.Join(stated, ","); got != "absent,true" {
		t.Errorf("turtle states sysx:hasBody on the two assignments as %s, want absent,true:\n%s", got, turtle)
	}

	for _, form := range []struct {
		name    string
		options export.APIJSONOptions
		want    string
	}{
		{"api-json", export.APIJSONOptions{}, "absent,true"},
		{"interchange", export.APIJSONOptions{Interchange: true}, "absent,absent"},
	} {
		t.Run(form.name, func(t *testing.T) {
			document, elements := interchangeElementsOf(t, src, form.options)
			var stated []string
			for _, element := range elements {
				if string(element["@type"]) != `"AssignmentActionUsage"` {
					continue
				}
				if value, ok := element["sysx:hasBody"]; ok {
					stated = append(stated, string(value))
				} else {
					stated = append(stated, "absent")
				}
			}
			slices.Sort(stated)
			if got := strings.Join(stated, ","); got != form.want {
				t.Errorf("the elements state sysx:hasBody on the two assignments as %s, want %s:\n%s", got, form.want, document)
			}
		})
	}
}

// A transition's effect assignment ends in a body as any other does: the graph states sysx:hasBody on it
// and on no bodiless effect, the id its body declares is honoured, and the notation comes back from the
// graph alone with the transition's `then` after the body.
func TestTransitionEffectAssignmentBodyRoundTrips(t *testing.T) {
	const src = "package P {\n    @IdentityMetadata::ProjectRef { projectId = \"proj-1\"; }\n    state def S {\n" +
		"        attribute x : ScalarValues::Integer;\n        state idle;\n        state ready;\n" +
		"        transition first idle do assign x := 1 {\n" +
		"            @IdentityMetadata::ElementId { id = \"11111111-2222-3333-4444-555555555555\"; }\n" +
		"        } then ready;\n" +
		"        transition first ready do assign x := 2 {\n        } then idle {\n            doc /* own */\n        }\n" +
		"        transition first idle do assign x := 3 then ready;\n    }\n}\n"

	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	if stated := "<urn:sysmlv2:element:11111111-2222-3333-4444-555555555555>\n    a sysml:AssignmentActionUsage ;"; !strings.Contains(string(turtle), stated) {
		t.Errorf("the graph does not state the effect assignment under its declared id:\n%s", turtle)
	}
	var stated []string
	for _, block := range strings.Split(string(turtle), "\n\n") {
		if !strings.Contains(block, "    a sysml:AssignmentActionUsage ;") {
			continue
		}
		switch {
		case strings.Contains(block, `sysx:hasBody "true"^^xsd:boolean`):
			stated = append(stated, "true")
		case strings.Contains(block, "sysx:hasBody"):
			stated = append(stated, "other")
		default:
			stated = append(stated, "absent")
		}
	}
	slices.Sort(stated)
	if got := strings.Join(stated, ","); got != "absent,true,true" {
		t.Errorf("turtle states sysx:hasBody on the three effect assignments as %s, want absent,true,true:\n%s", got, turtle)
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

	document, elements := interchangeElementsOf(t, src, export.APIJSONOptions{})
	stated = stated[:0]
	for _, element := range elements {
		if string(element["@type"]) != `"AssignmentActionUsage"` {
			continue
		}
		if value, ok := element["sysx:hasBody"]; ok {
			stated = append(stated, string(value))
		} else {
			stated = append(stated, "absent")
		}
	}
	slices.Sort(stated)
	if got := strings.Join(stated, ","); got != "absent,true,true" {
		t.Errorf("the elements state sysx:hasBody on the three effect assignments as %s, want absent,true,true:\n%s", got, document)
	}
}
