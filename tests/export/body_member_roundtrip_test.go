package export_test

import (
	"os"
	"path/filepath"
	"regexp"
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
	t.Parallel()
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
	t.Parallel()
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

// An assignment's value invoked with a body in its argument list, and an assignment's own body, are
// told apart again in the notation written from the graph alone: it converts, and to the same graph.
func TestAssignmentBodyFormsRoundTrip(t *testing.T) {
	t.Parallel()
	const call = "F({ in i : ScalarValues::Integer; i })"
	for _, statement := range []string{
		"assign x := (" + call + ");",
		"assign x := " + call + ";",
		"assign x := if c ? " + call + " else 0;",
		"assign x := if c ? (" + call + ") else 0;",
		"assign x := if c ? 0 else " + call + ";",
		"assign x := F({ in i : ScalarValues::Integer; });",
		"assign x := if x > 0 ? F({ in i : ScalarValues::Integer; }) else 0;",
		"assign x := if c ? { in i : ScalarValues::Integer; i } else 0;",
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

// A graph stating a name invoked with a bare body as an assignment's value is written
// `F({ … })`, the form that reads back, as an attribute's value is.
func TestAssignmentValueBodyCallIsWrittenInParentheses(t *testing.T) {
	t.Parallel()
	bareArgument := regexp.MustCompile(`(?m)^(expr:\S*_pvalue\S*_pin0_om\n    a sysml:ParameterMembership ;\n)`)
	for _, value := range []string{
		"F({ in i : ScalarValues::Integer; i })",
		"F({ in i : ScalarValues::Integer; })",
		"1 + F({ in i : ScalarValues::Integer; i })",
		"if c ? F({ in i : ScalarValues::Integer; i }) else 0",
		"F({ in i : ScalarValues::Integer; F({ in j : ScalarValues::Integer; j }) })",
		"F({ in i : ScalarValues::Integer; }) + 1",
		"F({ in i : ScalarValues::Integer; }) * 2",
		"F({ in i : ScalarValues::Integer; }) ?? 0",
		"F({ in i : ScalarValues::Integer; }) == 1",
		"F({ in i : ScalarValues::Integer; }).g",
		"(F({ in i : ScalarValues::Integer; })) + 1",
		"if c ? (F({ in i : ScalarValues::Integer; })) else 0",
		"if c ? 0 else F({ in i : ScalarValues::Integer; })",
	} {
		for _, head := range []string{"assign", "action n assign"} {
			t.Run(head+" "+value, func(t *testing.T) {
				src := "package R {\n    calc def F {\n        in g;\n        return : ScalarValues::Integer;\n    }\n" +
					"    action def A {\n        attribute x : ScalarValues::Integer;\n        attribute c : ScalarValues::Boolean;\n" +
					"        attribute y : ScalarValues::Integer = F({ in i : ScalarValues::Integer; i });\n" +
					"        " + head + " x := " + value + ";\n    }\n}\n"
				turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
				if err != nil {
					t.Fatalf("to turtle: %v", err)
				}
				stripped := withoutLayout(t, turtle)
				if !bareArgument.Match(stripped) {
					t.Fatalf("the graph states no argument of the value's invocation:\n%s", stripped)
				}
				// The one operand written without parentheses is private, unlike an argument list's.
				bare := bareArgument.ReplaceAll(stripped, []byte("$1    sysml:visibility \"private\" ;\n"))
				elements, err := convert.Convert("m.ttl", bare, convert.FormatTurtle, convert.FormatAPIJSON)
				if err != nil {
					t.Fatalf("to the API element form: %v", err)
				}
				for _, route := range []struct {
					name   string
					data   []byte
					format convert.Format
				}{{"m.ttl", bare, convert.FormatTurtle}, {"m.json", elements, convert.FormatAPIJSON}} {
					back, err := convert.Convert(route.name, route.data, route.format, convert.FormatSysML)
					if err != nil {
						t.Fatalf("%s back to notation: %v", route.name, err)
					}
					// Parentheses around the invocation alone state nothing, and are not written.
					written := strings.NewReplacer("(F(", "F(", "}))", "})").Replace(value)
					if !strings.Contains(string(back), "x := "+written) {
						t.Errorf("%s: got\n%s\nwant the assignment's value written %s", route.name, back, written)
					}
					if !strings.Contains(string(back), "y : ScalarValues::Integer = F({ in i") {
						t.Errorf("%s: got\n%s\nwant the attribute's value written in parentheses", route.name, back)
					}
					again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
					if err != nil {
						t.Fatalf("%s: the notation written back does not convert: %v\n%s", route.name, err, back)
					}
					if lost, gained := tripleSetDiff(t, stripped, withoutLayout(t, again)); len(lost)+len(gained) > 0 {
						t.Errorf("%s: the notation written back states another graph\n--- lost ---\n%s\n--- gained ---\n%s", route.name, lost, gained)
					}
				}
			})
		}
	}
}

// A graph stating a call with one private body argument and no receiver, as older notation did
// (`G { in i; i }`), is written `G({ … })` wherever the call stands in a body within a value.
func TestBodyWithinAssignmentValueRoundTrips(t *testing.T) {
	t.Parallel()
	emptyBody := regexp.MustCompile(`(?m)^(expr:\S*_pin0_pvalue_pin0_om\n    a sysml:ParameterMembership ;\n)`)
	bareResult := regexp.MustCompile(`(?m)^(expr:\S*_presult_pin0_om\n    a sysml:ParameterMembership ;\n)`)
	// Braces after a name in a parameter's value are the parameter's own body, not the name's.
	privateValueBody := func(t *testing.T, graph []byte) []byte {
		if !emptyBody.Match(graph) {
			t.Fatalf("the graph states no argument of the parameter value's invocation:\n%s", graph)
		}
		return emptyBody.ReplaceAll(graph, []byte("$1    sysml:visibility \"private\" ;\n"))
	}
	memberValue := regexp.MustCompile(`(?m)^(expr:\S*_pm\d+_pvalue_pin0_om\n    a sysml:ParameterMembership ;\n)`)
	privateMemberBody := func(t *testing.T, graph []byte) []byte {
		if !memberValue.Match(graph) {
			t.Fatalf("the graph states no argument of the member value's invocation:\n%s", graph)
		}
		return memberValue.ReplaceAll(graph, []byte("$1    sysml:visibility \"private\" ;\n"))
	}
	for _, tc := range []struct {
		name, value string
		// stated is the graph a converter reads, made from the one the notation states.
		stated func(t *testing.T, graph []byte) []byte
	}{
		{"parameter value", "F({ in k = G({ in i : ScalarValues::Integer; i }); k })", privateValueBody},
		{"empty body in a parameter value", "F({ in k = G({}); k })", privateValueBody},
		{"parameter body after a value", "F({ in k = x { doc /* d */ } k })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"parameter in a parameter's body", "F({ in k { in a; } k })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"parameter in a parameter's body after a value", "F({ in k = x { in a; } k })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"valued parameter in a parameter's body", "F({ in k = x { in a = 1; } k })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"attribute in a parameter's body", "F({ in k = x { attribute a; } k })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"attribute in a member's body", "F({ attribute a { attribute q = 1; } a })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"parameter in a member's body", "F({ attribute a { in i; } a })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"valued parameter in a member's body after its value", "F({ attribute a = x { in i = 1; } a })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"documentation in a member's body after its value", "F({ attribute a = x { doc /* d */ } a })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"member with no kind", "F({ a; a })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"member with no kind and a body", "F({ a { attribute q = 1; } 1 })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"member with no kind and a value", "F({ a = 1; a })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"member with no kind subsetting", "F({ a subsets x { } a })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"member with no kind, typed", "F({ a : ScalarValues::Integer = 1; a })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"member with no kind and a multiplicity", "F({ a[1]; a })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"member with no kind, typed with a default", "F({ a : ScalarValues::Integer default = 1; a })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"member with no kind, typed and subsetting", "F({ a : ScalarValues::Integer subsets x; a })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"member with no kind after the shorthand parameter", "F({ in a : ScalarValues::Integer; b : ScalarValues::Integer; a + b })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"member with no kind, ordered", "F({ a[1..*] ordered; a })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"member with no kind, nonunique", "F({ a[1..*] nonunique; a })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"member with no kind ending the body", "F({ G { in a = 1; } })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"sibling read in a member's body", "F({ attribute a { attribute q = 1; attribute r = q; } 1 })", func(_ *testing.T, graph []byte) []byte { return graph }},
		{"attribute value", "F({ attribute a = G({ in i : ScalarValues::Integer; i }); })", privateMemberBody},
		{"attribute in result", "F({ in k; attribute a = G({ in i : ScalarValues::Integer; i }); a })", privateMemberBody},
		{"result", "F({ in k; G({ in i : ScalarValues::Integer; i }) })", func(t *testing.T, graph []byte) []byte {
			if !bareResult.Match(graph) {
				t.Fatalf("the graph states no argument of the result's invocation:\n%s", graph)
			}
			// The one operand written without parentheses is private, unlike an argument list's.
			return bareResult.ReplaceAll(graph, []byte("$1    sysml:visibility \"private\" ;\n"))
		}},
	} {
		// An attribute's own value holds the same body.
		for _, head := range []string{"assign x :=", "action n assign x :=", "attribute z ="} {
			t.Run(head+" "+tc.name, func(t *testing.T) {
				src := "package R {\n    calc def F {\n        in g;\n        return : ScalarValues::Integer;\n    }\n" +
					"    calc def G {\n        in h;\n        return : ScalarValues::Integer;\n    }\n" +
					"    action def A {\n        attribute x : ScalarValues::Integer;\n" +
					"        " + head + " " + tc.value + ";\n    }\n}\n"
				turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
				if err != nil {
					t.Fatalf("to turtle: %v", err)
				}
				stripped := withoutLayout(t, turtle)
				stated := tc.stated(t, stripped)
				elements, err := convert.Convert("m.ttl", stated, convert.FormatTurtle, convert.FormatAPIJSON)
				if err != nil {
					t.Fatalf("to the API element form: %v", err)
				}
				for _, route := range []struct {
					name   string
					data   []byte
					format convert.Format
				}{{"m.ttl", stated, convert.FormatTurtle}, {"m.json", elements, convert.FormatAPIJSON}} {
					back, err := convert.Convert(route.name, route.data, route.format, convert.FormatSysML)
					if err != nil {
						t.Fatalf("%s back to notation: %v", route.name, err)
					}
					if string(back) != src {
						t.Errorf("%s: got\n%s\nwant\n%s", route.name, back, src)
					}
					again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
					if err != nil {
						t.Fatalf("%s: the notation written back does not convert: %v\n%s", route.name, err, back)
					}
					if lost, gained := tripleSetDiff(t, stripped, withoutLayout(t, again)); len(lost)+len(gained) > 0 {
						t.Errorf("%s: the notation written back states another graph\n--- lost ---\n%s\n--- gained ---\n%s", route.name, lost, gained)
					}
				}
			})
		}
	}
}

// A bare body argument after a receiver is written bare however its stored text spaces `{ in`:
// parentheses would make the argument public.
func TestBareBodyArgumentKeepsItsSpelling(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"{in i : ScalarValues::Integer; i}", "{  in i : ScalarValues::Integer; i}", "{/* c */ in i : ScalarValues::Integer; i}"} {
		t.Run(body, func(t *testing.T) {
			src := "package R {\n    calc def F {\n        in g;\n        return : ScalarValues::Integer;\n    }\n" +
				"    attribute z = (1, 2)->F " + body + ";\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			// Only the body keeps its stored text, so the invocation around it is rebuilt.
			var kept []string
			for _, line := range strings.Split(string(turtle), "\n") {
				if strings.Contains(line, "sysx:sourceText") && !strings.Contains(line, `sysx:sourceText "{`) {
					if strings.HasSuffix(strings.TrimSpace(line), ".") {
						kept[len(kept)-1] = strings.TrimSuffix(strings.TrimSpace(kept[len(kept)-1]), ";") + " ."
					}
					continue
				}
				kept = append(kept, line)
			}
			back, err := convert.Convert("m.ttl", []byte(strings.Join(kept, "\n")), convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation: %v", err)
			}
			if want := "attribute z = (1, 2)->F " + body + ";"; !strings.Contains(string(back), want) {
				t.Fatalf("got\n%s\nwant it to hold %q", back, want)
			}
		})
	}
}

// A body parameter's empty body is written back as one: `in k {}` and `in k;` each come back as
// written from a graph without source text. After a value the braces are the parameter's body
// too: `in k = G {}` is no call.
func TestEmptyBodyParameterBodyIsKept(t *testing.T) {
	t.Parallel()
	model := func(parameter string) string {
		return "package R {\n    calc def F {\n        in g;\n        return : ScalarValues::Integer;\n    }\n" +
			"    calc def G {\n        in h;\n        return : ScalarValues::Integer;\n    }\n" +
			"    action def A {\n        attribute x : ScalarValues::Integer;\n" +
			"        assign x := F({ " + parameter + " k });\n    }\n}\n"
	}
	graph := func(t *testing.T, src string) []byte {
		turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
		if err != nil {
			t.Fatalf("to turtle: %v\n%s", err, src)
		}
		return withoutLayout(t, turtle)
	}
	for _, parameter := range []string{"in k", "in k = G", "in k = x", "in k : ScalarValues::Integer"} {
		for _, end := range []string{" {}", ";"} {
			t.Run(parameter+end, func(t *testing.T) {
				src := model(parameter + end)
				stated := graph(t, src)
				if n := strings.Count(string(stated), "a sysml:InvocationExpression"); n != 1 {
					t.Fatalf("the graph states %d invocations, want the one of F:\n%s", n, stated)
				}
				elements, err := convert.Convert("m.ttl", stated, convert.FormatTurtle, convert.FormatAPIJSON)
				if err != nil {
					t.Fatalf("to the API element form: %v", err)
				}
				for _, route := range []struct {
					name   string
					data   []byte
					format convert.Format
				}{{"m.ttl", stated, convert.FormatTurtle}, {"m.json", elements, convert.FormatAPIJSON}} {
					back, err := convert.Convert(route.name, route.data, route.format, convert.FormatSysML)
					if err != nil {
						t.Fatalf("%s back to notation: %v", route.name, err)
					}
					if string(back) != src {
						t.Errorf("%s: got\n%s\nwant\n%s", route.name, back, src)
					}
					if lost, gained := tripleSetDiff(t, stated, graph(t, string(back))); len(lost)+len(gained) > 0 {
						t.Errorf("%s: the notation written back states another graph\n--- lost ---\n%s\n--- gained ---\n%s", route.name, lost, gained)
					}
				}
			})
		}
	}
}

// Release 0.13.0 accepted a name invoked with a bare body (`assign x := F { in i; i };`,
// `attribute z = F { in i; i };`). The graph it wrote reads back as `F({ in i; i })`, the form
// that parses today, with its stored source text and without.
func TestLegacyBareBodyCallGraphIsWrittenInParentheses(t *testing.T) {
	t.Parallel()
	legacy, err := os.ReadFile(filepath.Join("testdata", "legacy_bare_body_call.ttl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, stored := range []string{`assign x := F { in i; i };`, `attribute z = F { in i; i };`} {
		if !strings.Contains(string(legacy), stored) {
			t.Fatalf("the legacy fixture no longer stores %s", stored)
		}
	}
	for name, graph := range map[string][]byte{"with source text": legacy, "without source text": withoutSourceText(t, legacy)} {
		t.Run(name, func(t *testing.T) {
			back, err := convert.Convert("legacy.ttl", graph, convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("legacy graph refused: %v", err)
			}
			for _, want := range []string{"assign x := F({ in i; i });", "attribute z = F({ in i; i });"} {
				if !strings.Contains(string(back), want) {
					t.Errorf("got\n%s\nwant %s", back, want)
				}
			}
			if strings.Contains(string(back), "F { in") {
				t.Errorf("a bare body call is written:\n%s", back)
			}
			if _, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle); err != nil {
				t.Fatalf("the notation written back does not convert: %v\n%s", err, back)
			}
		})
	}
	// A graph stating the value as the old spelling's text, which no release wrote, is refused
	// rather than copied into notation that does not parse.
	value := "    sysml:value expr:P__A___401_pvalue ;\n    json:ownedRelationship"
	stripped := string(withoutSourceText(t, legacy))
	if strings.Count(stripped, value) != 1 {
		t.Fatal("the legacy fixture no longer states the assignment's value once")
	}
	text := strings.Replace(stripped, value, "    sysx:assignedValue \"F { in i; i }\" ;\n    json:ownedRelationship", 1)
	if back, err := convert.Convert("legacy.ttl", []byte(text), convert.FormatTurtle, convert.FormatSysML); err == nil {
		t.Fatalf("a value stated as unparseable text is written:\n%s", back)
	}

}
