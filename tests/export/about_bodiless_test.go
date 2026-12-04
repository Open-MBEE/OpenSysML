package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A usage declared without a body whose id an `about` annotation beside it declares comes back
// without one: the annotation is written beside it again, so the graph of the notation is the same.
func TestBodilessUsageUnderAnAboutAnnotationStaysBodiless(t *testing.T) {
	const about = `metadata : IdentityMetadata::ElementId about n { id = "11111111-2222-3333-4444-555555555555"; }`
	for _, tc := range []struct{ name, body, usage, metaclass string }{
		{"in an if branch", "action m if true {\n            action n : Act;\n            " + about + "\n        }", "action n : Act;", "ActionUsage"},
		{"annotation first", "action m if true {\n            " + about + "\n            action n : Act;\n        }", "action n : Act;", "ActionUsage"},
		{"untyped", "action m if true {\n            action n;\n            " + about + "\n        }", "action n;", "ActionUsage"},
		{"part", "action m if true {\n            part n : W;\n            " + about + "\n        }", "part n : W;", "PartUsage"},
		{"in an else branch", "action m if true {\n            action k;\n        } else {\n            action n : Act;\n            " + about + "\n        }", "action n : Act;", "ActionUsage"},
		{"in a while body", "action m while false {\n            action n : Act;\n            " + about + "\n        }", "action n : Act;", "ActionUsage"},
		{"in a for body", "action m for i in (1, 2) {\n            action n : Act;\n            " + about + "\n        }", "action n : Act;", "ActionUsage"},
		{"in a definition body", "action n : Act;\n        " + about, "action n : Act;", "ActionUsage"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package P {\n    @IdentityMetadata::ProjectRef { projectId = \"proj-1\"; }\n    action def Act;\n" +
				"    part def W {\n        attribute w : ScalarValues::Integer;\n    }\n    action def A {\n        part p : W;\n        " +
				tc.body + "\n    }\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			stated := "<urn:sysmlv2:element:11111111-2222-3333-4444-555555555555>\n    a sysml:" + tc.metaclass + " ;"
			if !strings.Contains(string(turtle), stated) {
				t.Fatalf("the graph does not state the usage as one %s with its declared id:\n%s", tc.metaclass, turtle)
			}
			// The lines closing a body are layout as its text is: the annotation is written at the body's head.
			structural := func(turtle []byte) []byte {
				return withoutTriples(t, withoutTriples(t, turtle, "sysx:sourceText"), "sysx:sourceTail")
			}
			stripped := structural(turtle)
			back, err := convert.Convert("m.ttl", stripped, convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation: %v", err)
			}
			for _, want := range []string{tc.usage + "\n", about + "\n"} {
				if !strings.Contains(string(back), want) {
					t.Errorf("the notation written from the graph does not hold %q:\n%s", want, back)
				}
			}
			if n := strings.Count(string(back), "IdentityMetadata::ElementId"); n != 1 {
				t.Errorf("the notation written from the graph states the id %d times:\n%s", n, back)
			}
			again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("the notation written back does not convert: %v\n%s", err, back)
			}
			if got := structural(again); string(got) != string(stripped) {
				t.Errorf("the graph of the notation written back differs:\n%s", linesOnlyIn(string(stripped), string(got)))
			}
		})
	}
}

// linesOnlyIn lists the lines of a that b does not hold and those of b that a does not.
func linesOnlyIn(a, b string) string {
	count := map[string]int{}
	for _, line := range strings.Split(a, "\n") {
		count[line]++
	}
	var out []string
	for _, line := range strings.Split(b, "\n") {
		if count[line] == 0 {
			out = append(out, "+ "+line)
			continue
		}
		count[line]--
	}
	for _, line := range strings.Split(a, "\n") {
		if count[line] > 0 {
			count[line]--
			out = append(out, "- "+line)
		}
	}
	return strings.Join(out, "\n")
}

// A transition's effect written as a named assignment or send is that node under its name, and comes
// back from the graph alone (SysML.xtext TransitionAssignmentActionUsage, TransitionSendActionUsage).
func TestNamedTransitionEffectNodeComesBackFromTheGraphAlone(t *testing.T) {
	for _, tc := range []struct{ name, effect, metaclass string }{
		{"assignment", "do action e assign x := 5", "AssignmentActionUsage"},
		{"assignment ending in a body", "do action e assign x := 5 {\n            doc /* why */\n        }", "AssignmentActionUsage"},
		{"send", "do action e send Alert() to op", "SendActionUsage"},
		{"performed action", "do action e", "PerformActionUsage"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package R {\n    item def Alert;\n    part def Op;\n    state def M {\n        attribute x : ScalarValues::Integer := 0;\n" +
				"        ref op : Op;\n        state a;\n        state b;\n        transition first a " + tc.effect + " then b;\n    }\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			stripped := withoutTriples(t, turtle, "sysx:sourceText")
			if !strings.Contains(string(stripped), "    a sysml:"+tc.metaclass+" ;\n") {
				t.Errorf("the graph states no %s:\n%s", tc.metaclass, stripped)
			}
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
				t.Errorf("the graph of the notation written back differs:\n%s", linesOnlyIn(string(stripped), string(got)))
			}
		})
	}
}

// A root declared without a body has no owner's body for the annotation either: it is written ahead of it.
func TestBodilessRootUnderAnAboutAnnotationStaysBodiless(t *testing.T) {
	const src = "metadata : IdentityMetadata::ElementId about A { id = \"stable-a\"; }\npart def A;\n"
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
		t.Fatalf("the notation written from the graph is not the source:\n%s", back)
	}
	again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("the notation written back does not convert: %v", err)
	}
	if got := withoutTriples(t, again, "sysx:sourceText"); string(got) != string(stripped) {
		t.Errorf("the graph of the notation written back differs:\n%s", linesOnlyIn(string(stripped), string(got)))
	}
}

// A named transition, or its named effect, declared without a body and with its id `about` it keeps none:
// the annotation says the effect by the transition's name.
func TestBodilessTransitionAndEffectUnderAnAboutAnnotationStayBodiless(t *testing.T) {
	for _, tc := range []struct{ name, about, transition string }{
		{"send effect", "t::e", "transition t first a do action e send Alert() to op then b;"},
		{"assignment effect", "t::e", "transition t first a do action e assign x := 5 then b;"},
		{"performed effect", "t::e", "transition t first a do action e : Act then b;"},
		{"transition", "t", "transition t first a then b;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			about := "metadata : IdentityMetadata::ElementId about " + tc.about + " { id = \"stable-id\"; }"
			src := "package R {\n    item def Alert;\n    part def Op;\n    action def Act;\n    state def M {\n" +
				"        attribute x : ScalarValues::Integer := 0;\n        ref op : Op;\n        state a;\n        state b;\n        " +
				about + "\n        " + tc.transition + "\n    }\n}\n"
			structural := func(turtle []byte) []byte {
				return withoutTriples(t, withoutTriples(t, turtle, "sysx:sourceText"), "sysx:sourceTail")
			}
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			stripped := structural(turtle)
			back, err := convert.Convert("m.ttl", stripped, convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation: %v", err)
			}
			for _, want := range []string{tc.transition + "\n", about + "\n"} {
				if !strings.Contains(string(back), want) {
					t.Errorf("the notation written from the graph does not hold %q:\n%s", want, back)
				}
			}
			if n := strings.Count(string(back), "IdentityMetadata::ElementId"); n != 1 {
				t.Errorf("the notation written from the graph states the id %d times:\n%s", n, back)
			}
			again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("the notation written back does not convert: %v\n%s", err, back)
			}
			if got := structural(again); string(got) != string(stripped) {
				t.Errorf("the graph of the notation written back differs:\n%s", linesOnlyIn(string(stripped), string(got)))
			}
		})
	}
}

// An `about` annotation names the first member of a name alone, so members sharing one each keep
// their id in a body of their own even where the graph states them without one.
func TestBodilessMembersSharingANameKeepTheirOwnIDs(t *testing.T) {
	const src = "package R {\n    part def D {\n        part n {\n            @IdentityMetadata::ElementId { id = \"id-n1\"; }\n        }\n" +
		"        part n {\n            @IdentityMetadata::ElementId { id = \"id-n2\"; }\n        }\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	stripped := string(withoutTriples(t, withoutTriples(t, turtle, "sysx:sourceText"), "sysx:sourceTail"))
	blocks := strings.Split(stripped, "\n\n")
	bodiless := 0
	for i, block := range blocks {
		if strings.Contains(block, `sysml:declaredName "n"`) && strings.Contains(block, `sysx:hasBody "true"`) {
			blocks[i] = strings.Replace(block, `sysx:hasBody "true"`, `sysx:hasBody "false"`, 1)
			bodiless++
		}
	}
	if bodiless != 2 {
		t.Fatalf("the graph states %d members named n with a body, want 2:\n%s", bodiless, stripped)
	}
	back, err := convert.Convert("m.ttl", []byte(strings.Join(blocks, "\n\n")), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v", err)
	}
	if string(back) != src {
		t.Errorf("the notation written from the graph is not each member with its own id:\n%s", back)
	}
	again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("the notation written back does not convert: %v\n%s", err, back)
	}
	for _, id := range []string{"id-n1", "id-n2"} {
		if !strings.Contains(string(again), `sysml:elementId "`+id+`"`) {
			t.Errorf("the graph of the notation written back has lost the declared id %s", id)
		}
	}
}
