package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A usage declared without a body whose id an `about` annotation beside it declares comes back
// without one: the annotation is written beside it again, so the graph of the notation is the same.
func TestBodilessUsageUnderAnAboutAnnotationStaysBodiless(t *testing.T) {
	t.Parallel()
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
		{"flow with a payload", "part c {\n            port a;\n            port b;\n            flow n of W from a to b;\n            " + about + "\n        }", "flow n of W from a to b;", "FlowUsage"},
		{"end with a multiplicity", "connection def C {\n            end [1] part n : W;\n            " + about + "\n            end part g : W;\n        }", "end [1] part n : W;", "PartUsage"},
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
	t.Parallel()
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
	t.Parallel()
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

// A named transition's named effect declared without a body and with its id `about` it keeps none:
// the annotation says the effect by the transition's name.
func TestBodilessEffectUnderAnAboutAnnotationStaysBodiless(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, about, transition string }{
		{"send effect", "t::e", "transition t first a do action e send Alert() to op then b;"},
		{"assignment effect", "t::e", "transition t first a do action e assign x := 5 then b;"},
		{"performed effect", "t::e", "transition t first a do action e : Act then b;"},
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

// An `about` annotation names the first member of a name alone, so a later member saying the same name
// keeps its id in a body of its own, whatever kind of member it is.
func TestMembersSharingANameKeepTheirOwnIDs(t *testing.T) {
	t.Parallel()
	const id = "@IdentityMetadata::ElementId { id = \"id-n2\"; }"
	const about = "metadata : IdentityMetadata::ElementId about n { id = \"id-n1\"; }"
	for _, tc := range []struct{ name, first, second string }{
		{"parts", "part n;", "part n {\n            " + id + "\n        }"},
		{"assignments", "action n assign x := 1;", "action n assign x := 2 {\n            " + id + "\n        }"},
		{"sends", "action n send Alert() to op;", "action n send Alert() to op {\n            " + id + "\n        }"},
		{"a send after a part", "part n;", "action n send Alert() to op {\n            " + id + "\n        }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package R {\n    item def Alert;\n    part def Op;\n    action def A {\n        " + about + "\n" +
				"        attribute x : ScalarValues::Integer;\n        ref op : Op;\n        " + tc.first + "\n        " + tc.second + "\n    }\n}\n"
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
			if string(back) != src {
				t.Errorf("the notation written from the graph is not the source:\n%s\nwant\n%s", back, src)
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

// `about t::e` names an effect of the first transition called t alone, so an effect of a later transition
// saying the same name keeps its id in a body of its own.
func TestEffectsOfTransitionsSharingANameKeepTheirOwnIDs(t *testing.T) {
	t.Parallel()
	const src = "package R {\n    action def Act;\n    state def S {\n" +
		"        metadata : IdentityMetadata::ElementId about t::e { id = \"id-e1\"; }\n        state a;\n        state b;\n" +
		"        transition t first a do action e : Act then b;\n" +
		"        transition t first b do action e : Act {\n            @IdentityMetadata::ElementId { id = \"id-e2\"; }\n        } then a;\n    }\n}\n"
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
	if string(back) != src {
		t.Errorf("the notation written from the graph is not the source:\n%s\nwant\n%s", back, src)
	}
	again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("the notation written back does not convert: %v\n%s", err, back)
	}
	if got := structural(again); string(got) != string(stripped) {
		t.Errorf("the graph of the notation written back differs:\n%s", linesOnlyIn(string(stripped), string(got)))
	}

	// The later effect's id declared `about` it in its transition's body is kept as well, in the effect's body.
	const local = "package R {\n    action def Act;\n    state def S {\n        state a;\n        state b;\n" +
		"        transition t first a do action e : Act then b {\n            metadata : IdentityMetadata::ElementId about e { id = \"id-e1\"; }\n        }\n" +
		"        transition t first b do action e : Act then a {\n            metadata : IdentityMetadata::ElementId about e { id = \"id-e2\"; }\n        }\n    }\n}\n"
	turtle, err = convert.Convert("m.sysml", []byte(local), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	back, err = convert.Convert("m.ttl", structural(turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v", err)
	}
	again, err = convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("the notation written back does not convert: %v\n%s", err, back)
	}
	for _, id := range []string{"id-e1", "id-e2"} {
		if !strings.Contains(string(again), "sysml:elementId \""+id+"\" ;") {
			t.Errorf("the effect's id %s is lost:\n%s", id, back)
		}
	}
}

// An if action has no body of its own for an identity annotation, so one whose name an earlier member
// says, which `about` cannot reach, is refused rather than written under that member's id.
func TestIfActionSharingANameWithADeclaredIDIsRefused(t *testing.T) {
	t.Parallel()
	const src = "package R {\n    action def A {\n        action n if true {\n            action k1;\n        }\n" +
		"        action n if true {\n            action k2;\n        }\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	stripped := string(withoutTriples(t, turtle, "sysx:sourceText"))
	const second = "elmt:R__A___401\n"
	if strings.Count(stripped, "\n\n"+second) != 1 {
		t.Fatalf("the second if action is not where expected:\n%s", stripped)
	}
	declared := strings.Replace(stripped, "\n\n"+second, "\n\n"+second+"    sysx:declaredId \"true\"^^xsd:boolean ;\n", 1)
	back, err := convert.Convert("m.ttl", []byte(declared), convert.FormatTurtle, convert.FormatSysML)
	if err == nil || !strings.Contains(err.Error(), "its notation has no place for an identity annotation") {
		t.Errorf("the if action was not refused: %v\n%s", err, back)
	}
}

// A graph that does not say an id was declared `about` its element, as one written before the graph
// said so or one whose id was minted since, declares the id in the element's body.
func TestIDNotSaidAboutItsElementIsDeclaredInItsBody(t *testing.T) {
	t.Parallel()
	const want = "    part def Wheel {\n        @IdentityMetadata::ElementId { id = \"w-1\"; }\n    }\n"
	const src = "package P {\n    metadata : IdentityMetadata::ElementId about Wheel { id = \"w-1\"; }\n    part def Wheel;\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(turtle), "sysx:declaredIdAbout \"true\"^^xsd:boolean") {
		t.Fatalf("the graph does not say the id was declared about its element:\n%s", turtle)
	}
	stripped := withoutTriples(t, withoutTriples(t, withoutTriples(t, turtle, "sysx:sourceText"), "sysx:sourceTail"), "sysx:declaredIdAbout")
	back, err := convert.Convert("m.ttl", stripped, convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(back), want) || strings.Contains(string(back), "about") {
		t.Errorf("the id was not declared in the element's body:\n%s", back)
	}
}

// A graph written before it said an id was declared `about` its element, read with its source text, is
// written back as that text has it: the id is still `about` the element, which gains no body.
func TestSourceTextStandsWhereTheGraphDoesNotSayTheIDIsAboutItsElement(t *testing.T) {
	t.Parallel()
	const src = "package P {\n    metadata : IdentityMetadata::ElementId about Wheel { id = \"w-1\"; }\n    part def Wheel;\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:declaredIdAbout"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatal(err)
	}
	if string(back) != src {
		t.Errorf("the source text was not written back:\n%s", back)
	}
}

// An id declared `about` its element is written back `about` it, whatever the element is and whether or not it
// has a body, so the graph of the notation read back states what the first one did, sysx:declaredIdAbout included.
func TestIDDeclaredAboutItsElementIsAFixedPoint(t *testing.T) {
	t.Parallel()
	about := func(name string) string {
		return "metadata : IdentityMetadata::ElementId about " + name + " { id = \"stable\"; }"
	}
	state := func(members string) string {
		return "state def S {\n        " + members + "\n        " + about("n") + "\n        state a;\n        state b;\n    }"
	}
	structural := func(t *testing.T, turtle []byte) []byte {
		for _, predicate := range []string{"sysx:sourceText", "sysx:sourceTail", "sysx:sourceLine", "sysx:sourceColumn", "sysx:sourceEndLine", "sysx:sourceEndColumn"} {
			turtle = withoutTriples(t, turtle, predicate)
		}
		return turtle
	}
	for _, row := range []struct{ name, member string }{
		{"definition with a member", about("n") + "\n    part def n {\n        attribute r;\n    }"},
		{"action with a member", "action def A {\n        " + about("n") + "\n        action n : Act {\n            action inner;\n        }\n    }"},
		{"action with empty braces", "action def A {\n        " + about("n") + "\n        action n : Act {\n        }\n    }"},
		{"constraint with an expression", "part def Q {\n        " + about("n") + "\n        constraint n {\n            1 < 2\n        }\n    }"},
		{"decision node", "action def A {\n        " + about("n") + "\n        decide n;\n    }"},
		{"fork node", "action def A {\n        " + about("n") + "\n        fork n;\n    }"},
		{"flow with a payload", "part def Q {\n        port a;\n        port b;\n        flow n of W from a to b;\n        " + about("n") + "\n    }"},
		{"entry action", state("entry action n : Act;")},
		{"do action", state("do action n : Act;")},
		{"exit action", state("exit action n : Act;")},
		{"exit action with a body", state("exit action n : Act {\n            action inner;\n        }")},
		{"transition's own id", state("transition n first a then b;")},
		{"unnamed redefinition said by its inherited name", "part def Q :> W {\n        :>> n;\n        " + about("n") + "\n    }"},
	} {
		src := "package P {\n    action def Act;\n    part def W {\n        attribute n;\n    }\n    " + row.member + "\n}\n"
		first, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
		if err != nil {
			t.Fatalf("%s: %v", row.name, err)
		}
		for _, read := range []struct {
			name  string
			graph func(*testing.T, []byte) []byte
		}{
			{"with its source text", func(_ *testing.T, turtle []byte) []byte { return turtle }},
			{"from the graph alone", structural},
		} {
			t.Run(row.name+"/"+read.name, func(t *testing.T) {
				graph := first
				for _, hop := range []string{"second", "third"} {
					back, err := convert.Convert("m.ttl", read.graph(t, graph), convert.FormatTurtle, convert.FormatSysML)
					if err != nil {
						t.Fatal(err)
					}
					if !strings.Contains(string(back), about("n")) || strings.Contains(string(back), "@IdentityMetadata") {
						t.Fatalf("the id is not written back about its element:\n%s", back)
					}
					again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
					if err != nil {
						t.Fatal(err)
					}
					if got, want := string(structural(t, again)), string(structural(t, graph)); got != want {
						t.Fatalf("the %s graph is not the one before it:\n%s\nread back as:\n%s", hop, linesOnlyIn(want, got), back)
					}
					graph = again
				}
			})
		}
	}
}
