package export_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// behavioralModels are the models whose whole point is behavior: every action
// node, loop, conditional, state and transition the mapping covers.
var behavioralModels = []string{"action_nodes", "loops_conditionals", "state_machine", "then_after_members"}

// The fidelity contract for behavior: a model that states behavior comes back
// from RDF as the same bytes it was written as, not merely as a graph that says
// something similar.
func TestBehavioralModelsComeBackByteIdentical(t *testing.T) {
	t.Parallel()
	for _, name := range behavioralModels {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join("testdata", "convert", name+".sysml")
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			turtle, err := convert.Convert(path, src, convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			back, err := convert.Convert(name+".ttl", turtle, convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation: %v", err)
			}
			if string(back) != string(src) {
				t.Errorf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
			}
		})
	}
}

// Each action node has a metaclass of its own, so the graph says which node it
// is rather than leaving the reader to parse the notation back out of a literal.
func TestActionNodeMetaclasses(t *testing.T) {
	t.Parallel()
	for _, want := range []string{
		"sysml:Membership", "sysx:declaredKeyword \"first\"", "sysx:declaredKeyword \"done\"",
		"sysml:ForkNode", "sysml:JoinNode", "sysml:MergeNode", "sysml:DecisionNode",
		"sysml:AssignmentActionUsage", "sysml:SendActionUsage",
		"sysml:TerminateActionUsage", "sysml:SuccessionAsUsage",
	} {
		turtle := toTurtle(t, filepath.Join("testdata", "convert", "action_nodes.sysml"))
		if !strings.Contains(turtle, want) {
			t.Errorf("the graph should type a node as %s:\n%s", want, turtle)
		}
	}
}

// The loop and conditional metaclasses, likewise: a `while`, a `loop`, a `for`
// and an `if` are told apart by their type and their conditions, not by text.
func TestLoopAndConditionalMetaclasses(t *testing.T) {
	t.Parallel()
	turtle := toTurtle(t, filepath.Join("testdata", "convert", "loops_conditionals.sysml"))
	for _, want := range []string{
		"sysml:WhileLoopActionUsage", "sysml:ForLoopActionUsage", "sysml:IfActionUsage",
		"sysx:branchKind \"then\"", "sysml:ParameterMembership", "sysx:whileCondition", "sysx:untilCondition",
		"sysml:loopVariable", "sysx:collection",
	} {
		if !strings.Contains(turtle, want) {
			t.Errorf("the graph should carry %s:\n%s", want, turtle)
		}
	}
}

// A state machine's structure is in the graph as its own elements: the states,
// their subactions, the regions that hold them and the transitions between.
func TestStateMachineMetaclasses(t *testing.T) {
	t.Parallel()
	turtle := toTurtle(t, filepath.Join("testdata", "convert", "state_machine.sysml"))
	for _, want := range []string{
		"sysml:StateUsage", "sysml:StateSubactionMembership", "sysml:TransitionUsage",
		"sysx:Pseudostate",
		"sysx:subactionKind", "sysml:triggerAction", "sysml:AcceptActionUsage",
		"sysml:payloadParameter", `sysml:kind "trigger"`, "sysx:guard",
		"sysml:source", "sysml:target",
	} {
		if !strings.Contains(turtle, want) {
			t.Errorf("the graph should carry %s:\n%s", want, turtle)
		}
	}
}

// Each shape of each behavioral statement round trips on its own, so a failure
// names the notation that broke rather than a whole model.
func TestBehavioralStatementsRoundTrip(t *testing.T) {
	t.Parallel()
	actions := map[string]string{
		"initial node":                    "first start;",
		"guarded initial":                 "first start if speed > 0 then brake;",
		"final node":                      "done;",
		"fork":                            "fork split;",
		"join":                            "join sync;",
		"merge":                           "merge gather;",
		"decision":                        "decide pick;",
		"perform":                         "perform brake;",
		"action node":                     "action Brake;",
		"assignment":                      "assign log := speed;",
		"assigned expression":             "assign log := speed + 1;",
		"send to":                         "send Command() to antenna;",
		"send via":                        "send Command() via antenna;",
		"accept":                          "accept when speed > 0;",
		"action accept":                   "action watch accept when speed > 0;",
		"terminate":                       "terminate;",
		"terminate a node":                "terminate brake;",
		"terminate usage":                 "action stop terminate;",
		"terminate usage of a node":       "action stop[1] terminate brake;",
		"typed terminate usage of a node": "action stop[1] : Brake terminate brake;",
		"then terminate usage of a node":  "then action stop terminate brake;",
		"terminate usage with a body":     "action stop terminate brake {\n            doc /* why */\n        }",
		"then terminate":                  "then terminate;",
		"then terminate node":             "then action stop terminate;",
		"body terminate":                  "action stop {\n            terminate stop;\n        }",
		"succession":                      "succession first brake then finish;",
		"first then":                      "first brake then finish;",
		"first then body":                 "first brake then finish {\n            attribute delay;\n        }",
		"edge succession":                 "done;\n        succession first brake then finish;",
		"while loop":                      "while speed > 0 {\n            perform brake;\n        }",
		"loop":                            "loop {\n            perform brake;\n        }",
		"loop until":                      "loop {\n            perform brake;\n        } until speed > 0;",
		"for loop":                        "for idx in 1..10 {\n            perform brake;\n        }",
		"if":                              "if speed > 0 {\n            perform brake;\n        }",
		"if else":                         "if speed > 0 {\n            perform brake;\n        } else {\n            perform brake;\n        }",
		"else if":                         "if speed > 0 {\n            perform brake;\n        } else if speed > 1 {\n            perform brake;\n        }",
	}
	for name, statement := range actions {
		t.Run(name, func(t *testing.T) {
			src := "package P {\n    attribute def Command;\n    port def Radio;\n    action def Brake;\n" +
				"    action def Drive {\n        in attribute speed;\n        attribute log;\n" +
				"        port antenna : Radio;\n        action brake : Brake;\n        " +
				statement + "\n    }\n}\n"
			checkRoundTrip(t, src)
		})
	}
}

// The members of a state body round trip in each of the shapes the notation
// allows: a subaction stated with braces, with a single action, or empty.
func TestStateMembersRoundTrip(t *testing.T) {
	t.Parallel()
	members := map[string]string{
		"entry succession":               "entry;\n        then launch;",
		"start state":                    "state launch;",
		"substate":                       "state waiting;",
		"empty entry":                    "entry;",
		"entry action":                   "entry perform Warm;",
		"entry braced":                   "entry {\n            perform Warm;\n        }",
		"entry do braced":                "entry do {\n            perform Warm;\n        }",
		"anonymous action":               "entry action {\n            perform Warm;\n        }",
		"do action":                      "do action running : Warm;",
		"exit action":                    "exit perform Warm;",
		"choice":                         "choice pick;",
		"junction":                       "junction meet;",
		"fork pseudostate":               "fork split;",
		"join pseudostate":               "join sync;",
		"shallow history":                "shallow history last;",
		"deep history":                   "deep history deepest;",
		"history synonym":                "history last;",
		"nested state":                   "state working {\n            entry perform Warm;\n        }",
		"nested transition":              "state working {\n            state a;\n            transition first a then a;\n        }",
		"nested substates":               "state working {\n            state first_gear;\n            state second_gear;\n        }",
		"nested regions":                 "state working parallel {\n            state left {\n                state stopped;\n            }\n            state right {\n                state moving;\n            }\n        }",
		"nested full body":               "state working {\n            entry perform Warm;\n            do action spin : Warm;\n            exit perform Warm;\n            state deeper;\n        }",
		"unordered subactions":           "state working {\n            do action spin : Warm;\n            entry perform Warm;\n        }",
		"transition first":               "transition first idle then idle;",
		"named transition":               "transition go first idle then idle;",
		"trigger":                        "transition first idle accept sig : Signal then idle;",
		"guard":                          "transition first idle if speed > 0 then idle;",
		"effect":                         "transition first idle do action stop : Warm then idle;",
		"target transition":              "then idle;",
		"target transition multiplicity": "then [2] idle;",
		"target transition body":         "then idle {\n            perform Warm;\n        }",
		"entry transition":               "entry; then idle;",
		"source succession":              "then state busy;",
	}
	for name, member := range members {
		t.Run(name, func(t *testing.T) {
			src := "package P {\n    attribute def Signal;\n    action def Warm;\n" +
				"    state def Machine {\n        in attribute speed;\n        state idle;\n        " +
				member + "\n    }\n}\n"
			checkRoundTrip(t, src)
		})
	}
}

// A graph the notation has no words for is reported, naming the element — a
// notation that quietly dropped a graph's steps would be worse than a refusal.
func TestUnsupportedBehavioralShapesAreReported(t *testing.T) {
	t.Parallel()
	prologue := "@prefix elmt: <urn:sysmlv2:element:> .\n" +
		"@prefix sysml: <https://www.omg.org/spec/SysML#> .\n" +
		"@prefix sysx: <urn:opensysml:sysml:> .\n" +
		"@prefix xsd: <http://www.w3.org/2001/XMLSchema#> .\n\n" +
		"elmt:P a sysml:Package ; sysml:qualifiedName \"P\" ; sysml:declaredName \"P\" ;\n" +
		"    sysx:memberIndex \"0\"^^xsd:integer ; sysx:hasBody \"true\"^^xsd:boolean .\n\n" +
		"elmt:P::A a sysml:ActionDefinition ; sysml:qualifiedName \"P::A\" ;\n" +
		"    sysml:owningNamespace elmt:P ; sysml:declaredName \"A\" ;\n" +
		"    sysx:memberIndex \"0\"^^xsd:integer ; sysx:hasBody \"true\"^^xsd:boolean .\n\n"
	member := func(name, metaclass, extra string) string {
		return "elmt:P::A::" + name + " a " + metaclass + " ;\n" +
			"    sysml:qualifiedName \"P::A::" + name + "\" ; sysml:owningNamespace elmt:P::A ;\n" +
			"    sysx:memberIndex \"0\"^^xsd:integer ;\n" + extra +
			"    sysx:hasBody \"false\"^^xsd:boolean .\n\n"
	}
	models := map[string]struct{ src, names string }{
		"a succession that names no end": {
			src:   prologue + member("edge", "sysml:SuccessionAsUsage", ""),
			names: "does not name both of the members it sequences",
		},
		"a branch written with `if` that states no guard": {
			src: prologue + member("edge", "sysml:SuccessionAsUsage",
				"    sysml:targetFeature \"other\" ; sysx:declaredKeyword \"if\" ;\n"),
			names: "sysx:guard",
		},
		"a state subaction of no stated kind": {
			src:   prologue + member("sub", "sysml:StateSubactionMembership", ""),
			names: "sysx:subactionKind",
		},
		"a pseudostate of no stated kind": {
			src:   prologue + member("pick", "sysx:Pseudostate", ""),
			names: "sysx:pseudostateKind",
		},
		"a pseudostate of a kind no notation writes": {
			src:   prologue + member("into", "sysx:Pseudostate", "    sysx:pseudostateKind \"entry\" ;\n"),
			names: `sysx:pseudostateKind "entry"`,
		},
	}
	for name, model := range models {
		t.Run(name, func(t *testing.T) {
			_, err := convert.Convert("m.ttl", []byte(model.src), convert.FormatTurtle, convert.FormatSysML)
			var unsupported *export.UnsupportedError
			if !errors.As(err, &unsupported) {
				t.Fatalf("want an UnsupportedError, got %v", err)
			}
			if !strings.Contains(err.Error(), model.names) {
				t.Errorf("the refusal should name the node: %v", err)
			}
		})
	}
}

// A `then` sequences from the member before it that is not an edge — past the
// connectors (flow, bind, connect, interface, allocate, succession) and the
// transitions, and past the members that declare no action at all — the way the
// parser reads it. The graph alone, without the text each member was written
// as, has to bring every such `then` back where it stood.
func TestThenComesBackPastTheMembersTheParserSkips(t *testing.T) {
	t.Parallel()
	path := filepath.Join("testdata", "convert", "then_after_members.sysml")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	turtle := toTurtle(t, path)
	back, err := convert.Convert("m.ttl", withoutSourceText(t, []byte(turtle)), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v", err)
	}
	if string(back) != string(src) {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
	again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle again: %v", err)
	}
	if string(again) != turtle {
		t.Errorf("the second hop changed the graph\n--- first ---\n%s\n--- second ---\n%s", turtle, again)
	}
}

// A usage that declares no name answers to the feature that names it, so a
// `then` after `perform walk;` or `action redefines walk;` sequences from walk.
func TestThenSequencesFromTheNameAnUnnamedUsageAnswersTo(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"perform":    "    action walk : Step;\n    action def A {\n        perform walk;\n        then action b : Step;\n    }\n",
		"redefines":  "    action def Base {\n        action walk : Step;\n    }\n    action def A specializes Base {\n        action redefines walk;\n        then action b : Step;\n    }\n",
		"named":      "    action def A {\n        action walk : Step;\n        then action b : Step;\n    }\n",
		"introduced": "    action walk : Step;\n    action run : Step;\n    action def A {\n        perform walk;\n        then perform run;\n        then action b : Step;\n    }\n",
	} {
		t.Run(name, func(t *testing.T) {
			src := "package P {\n    action def Step;\n" + body + "}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
			}
			if string(back) != src {
				t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
			}
		})
	}
}

func TestThenBeforeUnnamedAssignmentRoundTrips(t *testing.T) {
	t.Parallel()
	src := "package P {\n    action A {\n        attribute x : Integer;\n        action a;\n        then assign x := 1;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	back, err := convert.Convert("m.ttl", withoutSourceText(t, turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s--- got ---\n%s", src, back)
	}
}

// A `then` after `first start;` sequences from the member `start` names, the
// one the initial node links to, so the graph reads back unchanged.
func TestThenAfterFirstSequencesFromTheMemberTheStartNames(t *testing.T) {
	t.Parallel()
	src := "package P {\n    use case enter;\n    use case drive {\n        ref redefines start {\n            doc /* pre */\n        }\n" +
		"        first start;\n        then include enter;\n        then done;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	// `first start;` is a Membership of the start; the `then` after it
	// sequences from that same member.
	for _, want := range []string{"sysx:declaredKeyword \"first\" ;\n    sysml:memberElement elmt:P__drive__start", "sysml:sourceFeature elmt:P__drive__start"} {
		if n := strings.Count(string(turtle), want); n != 1 {
			t.Fatalf("the initial node and the then after it should state %s once, found %d:\n%s", want, n, turtle)
		}
	}
	back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
}

// A declared terminate action usage states the occurrence it terminates as the statement does,
// so it keeps `brake` from the graph alone, wherever its multiplicity and typing stand.
func TestTerminateUsageKeepsItsTargetFromTheMappingAlone(t *testing.T) {
	t.Parallel()
	src := "package P {\n    action def T;\n    action def Drive {\n        action brake;\n" +
		"        action stop[1] terminate brake;\n        action cease[1] : T terminate brake;\n" +
		"        action quit : T terminate brake;\n" +
		"        first start;\n        then action halt terminate brake;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	if n := strings.Count(string(turtle), "sysx:expression expr:"); n != 4 {
		t.Errorf("want each terminate usage to state its target as sysx:expression, found %d:\n%s", n, turtle)
	}
	stripped := withoutSourceText(t, turtle)
	back, err := convert.Convert("m.ttl", stripped, convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v\n%s", err, turtle)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
	again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle again: %v", err)
	}
	if string(withoutSourceText(t, again)) != string(stripped) {
		t.Errorf("the graph of the notation read back differs from the first")
	}
}

// A named TerminateActionUsage is a declaration whether or not the graph states
// sysx:hasBody, which a graph from another tool does not: the name alone keeps it
// `action stop terminate;`, the target its succession reaches.
func TestNamedTerminateUsageWithoutHasBodyKeepsItsName(t *testing.T) {
	t.Parallel()
	src := "package P {\n    action def Drive {\n        first start;\n        then stop;\n        action stop terminate;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	// stop's sysx:hasBody closes its description after declaredName; every other element keeps its own.
	var kept []string
	for _, line := range strings.Split(string(withoutSourceText(t, turtle)), "\n") {
		if strings.Contains(line, "sysx:hasBody") && len(kept) > 0 && strings.Contains(kept[len(kept)-1], `sysml:declaredName "stop"`) {
			kept[len(kept)-1] = strings.TrimSuffix(kept[len(kept)-1], " ;") + " ."
			continue
		}
		kept = append(kept, line)
	}
	foreign := strings.Join(kept, "\n")
	if strings.Count(foreign, "sysx:hasBody") != strings.Count(string(turtle), "sysx:hasBody")-1 {
		t.Fatalf("want stop's sysx:hasBody alone dropped:\n%s", foreign)
	}
	back, err := convert.Convert("m.ttl", []byte(foreign), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v\n%s", err, foreign)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
}

// The `first` end of an action body's `first a then b;` is the source of that
// succession, linked to the member it names; the one-ended `first start;`
// beside it links the start the action inherits from the library, under the
// normative id of Actions::Action::start. Both read back unchanged.
func TestFirstThenLinksItsSourceLikeASuccession(t *testing.T) {
	t.Parallel()
	src := "package P {\n    action def Step;\n    action def A {\n        action a : Step;\n        action b : Step;\n" +
		"        first start;\n        first a then b;\n        succession first a then b;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	if n := strings.Count(string(turtle), "sysml:sourceFeature elmt:P__A__a"); n != 2 {
		t.Fatalf("`first a then b` should link a as its source twice, found %d:\n%s", n, turtle)
	}
	if !strings.Contains(string(turtle), "sysml:referencedFeature elmt:P__A__a") {
		t.Fatalf("`succession first a then b` should link a through its end:\n%s", turtle)
	}
	if !strings.Contains(string(turtle), "sysml:memberElement <urn:sysmlv2:element:9a0d2905-0f9c-5bb4-af74-9780d6db1817>") {
		t.Fatalf("`first start;` should link the start the action inherits:\n%s", turtle)
	}
	if strings.Contains(string(turtle), `sysml:memberElement "start"`) {
		t.Fatalf("`first start;` should not carry its start as text:\n%s", turtle)
	}
	back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
}

// `first a then b;` is a SuccessionAsUsage owning its two ends
// (SysML-textual-bnf SuccessionAsUsage, :714-718): each a ConnectorEnd under
// an EndFeatureMembership whose ReferenceSubsetting references the feature it
// names (ConnectorEnd, :693-696), as `succession first a then b;` is. The
// source of `first start then a;` is the library's Actions::Action::start.
// The graph alone reads back as the notation, and in the API's JSON each
// succession's connectorEnd lists both ends.
func TestFirstThenOwnsItsConnectorEnds(t *testing.T) {
	t.Parallel()
	src := "package P {\n    action def Step;\n    action def A {\n        action a : Step;\n        action b : Step;\n" +
		"        first start then a;\n        first a then b;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	graph := string(turtle)
	for _, want := range []string{
		"sysml:referencedFeature elmt:P__A__a",
		"sysml:referencedFeature elmt:P__A__b",
		// Actions::Action::start, by its normative id.
		"sysml:referencedFeature <urn:sysmlv2:element:9a0d2905-0f9c-5bb4-af74-9780d6db1817>",
	} {
		if !strings.Contains(graph, want) {
			t.Errorf("the graph should state %q:\n%s", want, graph)
		}
	}
	if n := declaredOfType(graph, "EndFeatureMembership"); n != 4 {
		t.Errorf("the two successions should own two ends each, found %d end memberships:\n%s", n, graph)
	}
	back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}

	doc, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(doc, &elements); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, e := range elements {
		id, _ := e["@id"].(string)
		ids[id] = true
	}
	successions := 0
	for _, e := range elements {
		if e["@type"] != "SuccessionAsUsage" {
			continue
		}
		successions++
		ends, _ := e["connectorEnd"].([]any)
		if len(ends) != 2 {
			t.Errorf("%v: connectorEnd %v, want two ends", e["@id"], e["connectorEnd"])
			continue
		}
		for _, end := range ends {
			if id, _ := end.(map[string]any)["@id"].(string); !ids[id] {
				t.Errorf("%v: connector end %v is not in the output", e["@id"], end)
			}
		}
	}
	if successions != 2 {
		t.Errorf("want two SuccessionAsUsages, found %d", successions)
	}
	if _, err := convert.Convert("m.json", doc, convert.FormatAPIJSON, convert.FormatSysML); err != nil {
		t.Errorf("the API JSON did not read back: %v", err)
	}
}

// A `first a then b` whose connector ends and sysml:sourceFeature/targetFeature
// name different features is refused, with or without its source text: the
// notation states each end once, so writing one would drop the other.
func TestFirstThenWithDisagreeingEndsIsRefused(t *testing.T) {
	t.Parallel()
	src := "package P {\n    action def Step;\n    action def A {\n        action a : Step;\n        action b : Step;\n" +
		"        action c : Step;\n        first a then b;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	const succession = "elmt:P__A___403"
	// retarget rewrites b as c in the blocks whose subject edit selects.
	retarget := func(graph string, edit func(subject string) bool) string {
		blocks := strings.Split(graph, "\n\n")
		for i, block := range blocks {
			if subject, _, _ := strings.Cut(block, "\n"); edit(subject) {
				block = strings.ReplaceAll(block, "elmt:P__A__b ", "elmt:P__A__c ")
				blocks[i] = strings.ReplaceAll(block, `\"P__A__b\"`, `\"P__A__c\"`)
			}
		}
		edited := strings.Join(blocks, "\n\n")
		if edited == graph {
			t.Fatalf("nothing was retargeted:\n%s", graph)
		}
		return edited
	}
	for _, tc := range []struct {
		name string
		edit func(subject string) bool
		want string
	}{
		{"edited end", func(subject string) bool { return strings.HasPrefix(subject, "expr:P__A___403_pend1") }, "references <urn:sysmlv2:element:P__A__c> and its sysml:targetFeature is <urn:sysmlv2:element:P__A__b>"},
		{"edited targetFeature", func(subject string) bool { return subject == succession }, "references <urn:sysmlv2:element:P__A__b> and its sysml:targetFeature is <urn:sysmlv2:element:P__A__c>"},
	} {
		for _, graph := range []struct {
			name   string
			turtle string
		}{
			{"with source text", string(turtle)},
			{"graph only", string(withoutTriples(t, turtle, "sysx:sourceText"))},
		} {
			t.Run(tc.name+", "+graph.name, func(t *testing.T) {
				_, err := convert.Convert("m.ttl", []byte(retarget(graph.turtle, tc.edit)), convert.FormatTurtle, convert.FormatSysML)
				var unsupported *export.UnsupportedError
				if !errors.As(err, &unsupported) || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("expected the disagreement to be refused with %q, got %v", tc.want, err)
				}
			})
		}
	}
}

// A `first a then b` end with no ReferenceSubsetting or sysml:references
// target is refused, with or without its source text: the notation would
// invent the end's target from sysml:sourceFeature/targetFeature.
func TestFirstThenWithAnUntargetedEndIsRefused(t *testing.T) {
	t.Parallel()
	src := "package P {\n    action def Step;\n    action def A {\n        action a : Step;\n        action b : Step;\n" +
		"        first a then b;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	const subsetting = "P__A___402_pend1_prs"
	// untarget drops the second end's ReferenceSubsetting and every triple naming it.
	untarget := func(graph string) string {
		var blocks []string
		for _, block := range strings.Split(graph, "\n\n") {
			if strings.HasPrefix(block, "expr:"+subsetting+"\n") {
				continue
			}
			var kept []string
			for _, line := range strings.Split(block, "\n") {
				if !strings.Contains(line, subsetting) {
					kept = append(kept, line)
				}
			}
			for i := len(kept) - 1; i >= 0; i-- {
				if trimmed := strings.TrimRight(kept[i], "\n"); strings.HasSuffix(trimmed, " ;") {
					kept[i] = strings.TrimSuffix(trimmed, " ;") + " ."
					break
				} else if strings.HasSuffix(trimmed, " .") {
					break
				}
			}
			blocks = append(blocks, strings.Join(kept, "\n"))
		}
		edited := strings.Join(blocks, "\n\n")
		if edited == graph {
			t.Fatalf("nothing was untargeted:\n%s", graph)
		}
		return edited
	}
	for _, graph := range []struct {
		name   string
		turtle string
	}{
		{"with source text", string(turtle)},
		{"graph only", string(withoutTriples(t, turtle, "sysx:sourceText"))},
	} {
		t.Run(graph.name, func(t *testing.T) {
			_, err := convert.Convert("m.ttl", []byte(untarget(graph.turtle)), convert.FormatTurtle, convert.FormatSysML)
			var unsupported *export.UnsupportedError
			const want = "has no ReferenceSubsetting or sysml:references target"
			if !errors.As(err, &unsupported) || !strings.Contains(err.Error(), want) {
				t.Errorf("expected the untargeted end to be refused with %q, got %v", want, err)
			}
		})
	}
}

// A `first a then b` end declaring a name, or bounds on its source end, is
// refused, with or without its source text: the notation writes each end as
// the bare feature it names and bounds only on the target (`first a then
// [m] b`), so writing it would drop them. The declaring end is the one
// `succession first a then … b;` exports, at the same ids.
func TestFirstThenWithADeclaringEndIsRefused(t *testing.T) {
	t.Parallel()
	const prefix = "package P {\n    action def Step;\n    action def A {\n        action a : Step;\n        action b : Step;\n        "
	graph := func(t *testing.T, member string) string {
		t.Helper()
		turtle, err := convert.Convert("m.sysml", []byte(prefix+member+"\n    }\n}\n"), convert.FormatSysML, convert.FormatTurtle)
		if err != nil {
			t.Fatalf("to turtle: %v", err)
		}
		return string(turtle)
	}
	plain := graph(t, "first a then b;")
	// source and target are the ids the two ends are declared under, which the
	// blocks derived from them — bounds, references — embed bare as well.
	const source = "P__A___402_pend0"
	const target = "P__A___402_pend1"
	for _, tc := range []struct{ name, declaring, graft, into, want string }{
		{"bound", "succession first a then [2] b;", target, source, `declares "[2]"`},
		{"name", "succession first a then tgt ::> b;", target, target, `declares "tgt ::>"`},
	} {
		// Swap the plain end's blocks for the declaring end's, renaming every
		// id derived from the grafted end's to the end it stands in for.
		var declared []string
		for _, block := range strings.Split(graph(t, tc.declaring), "\n\n") {
			if strings.HasPrefix(block, "expr:"+tc.graft) {
				declared = append(declared, strings.ReplaceAll(block, tc.graft, tc.into))
			}
		}
		var blocks []string
		for _, block := range strings.Split(plain, "\n\n") {
			if !strings.HasPrefix(block, "expr:"+tc.into) {
				blocks = append(blocks, block)
			}
		}
		edited := []byte(strings.Join(append(blocks, declared...), "\n\n"))
		for _, form := range []struct {
			name   string
			turtle []byte
		}{
			{"with source text", edited},
			{"graph only", withoutTriples(t, edited, "sysx:sourceText")},
		} {
			t.Run(tc.name+", "+form.name, func(t *testing.T) {
				_, err := convert.Convert("m.ttl", form.turtle, convert.FormatTurtle, convert.FormatSysML)
				var unsupported *export.UnsupportedError
				if !errors.As(err, &unsupported) || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("expected the end to be refused with %q, got %v", tc.want, err)
				}
			})
		}
	}
}

// A member-attached `then done;` is one SuccessionAsUsage (SysML.xtext
// TargetSuccessionMember): its target end's ReferenceSubsetting reaches the
// library's Actions::Action::done, the same end `succession first x then done;`
// states outright — not a Membership the end would reference, which
// ReferenceSubsetting cannot target.
func TestThenDoneIsOneSuccessionToLibraryDone(t *testing.T) {
	t.Parallel()
	src := "package P {\n    action def Step;\n    action def A {\n        first start;\n" +
		"        then action a : Step;\n        then done;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	graph := string(turtle)
	done := "<urn:sysmlv2:element:0cdc3cd3-b06c-5c32-beda-0cf4ba164a64>"
	// The library's own FeatureMembership of done is named as a stub; nothing the model declares may own it.
	for _, block := range strings.Split(graph, "\n\n") {
		if strings.Contains(block, "sysml:memberElement "+done) && !strings.Contains(block, `sysml:isLibraryElement "true"`) {
			t.Errorf("`then done;` should state no Membership of the library's done:\n%s", block)
		}
	}
	if n := declaredOfType(graph, "SuccessionAsUsage"); n != 2 {
		t.Errorf("want the two `then` successions alone, found %d SuccessionAsUsage:\n%s", n, graph)
	}
	for _, want := range []string{
		"sysml:targetFeature " + done,
		"sysml:referencedFeature " + done,
		`sysx:endForm "then"`,
	} {
		if !strings.Contains(graph, want) {
			t.Errorf("the `then done` succession should state %s:\n%s", want, graph)
		}
	}
	if strings.Contains(graph, "sysx:targetMember") {
		t.Errorf("`then done;` has no member to target: it is an end of the succession:\n%s", graph)
	}
	back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
}

// The previous shape's output — a `done` Membership the succession targets
// through sysx:targetMember — still reads back as `then done;`.
func TestSupersededThenDoneMembershipReadsBack(t *testing.T) {
	t.Parallel()
	turtle, err := os.ReadFile(filepath.Join("testdata", "superseded", "then_done_membership.ttl"))
	if err != nil {
		t.Fatal(err)
	}
	// The fixture is the earlier exporter's graph of the one action def that ends in `then done;`.
	if !strings.Contains(string(turtle), "sysx:targetMember") {
		t.Fatal("the fixture no longer exhibits the superseded shape: no sysx:targetMember")
	}
	back, err := convert.Convert("old.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("the superseded shape should still convert: %v", err)
	}
	checkGolden(t, filepath.Join("testdata", "superseded", "then_done_membership.golden.sysml"), back)
}

func TestTransitionEndpointRepresentationsAgreeWhenEqual(t *testing.T) {
	t.Parallel()
	src := `package P {
	state def M {
		state s1;
		state s2;
		transition first s1 then s2;
	}
}
`
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	graph := string(turtle)
	transition := strings.Index(graph, "a sysml:TransitionUsage ;")
	if transition < 0 {
		t.Fatalf("the graph has no TransitionUsage:\n%s", graph)
	}
	const marker = "sysml:target "
	relative := strings.Index(graph[transition:], marker)
	if relative < 0 {
		t.Fatalf("the graph has no standard transition target:\n%s", turtle)
	}
	start := transition + relative
	end := strings.Index(graph[start:], " ;")
	if end < 0 {
		t.Fatalf("the transition target has no Turtle terminator:\n%s", turtle)
	}
	target := strings.TrimSpace(graph[start+len(marker) : start+end])
	needle := marker + target + " ;"
	position := transition + strings.Index(graph[transition:], needle)
	equal := string(turtle)[:position] +
		needle + "\n    sysml:targetFeature " + target + " ;" +
		string(turtle)[position+len(needle):]
	if _, err := convert.Convert("m.ttl", withoutSourceText(t, []byte(equal)), convert.FormatTurtle, convert.FormatSysML); err != nil {
		t.Fatalf("equal standard and legacy endpoints should import: %v\n%s", err, equal)
	}
}

func TestTransitionEndpointRepresentationsDisagreeAreRefused(t *testing.T) {
	t.Parallel()
	src := `package P {
	state def M {
		state s1;
		state s2;
		transition first s1 then s2;
	}
}
`
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	graph := string(turtle)
	transition := strings.Index(graph, "a sysml:TransitionUsage ;")
	if transition < 0 {
		t.Fatalf("the graph has no TransitionUsage:\n%s", graph)
	}
	const marker = "sysml:target "
	relative := strings.Index(graph[transition:], marker)
	if relative < 0 {
		t.Fatalf("the graph has no standard transition target:\n%s", graph)
	}
	start := transition + relative
	end := strings.Index(graph[start:], " ;")
	if end < 0 {
		t.Fatalf("the transition target has no Turtle terminator:\n%s", graph)
	}
	target := strings.TrimSpace(graph[start+len(marker) : start+end])
	needle := marker + target + " ;"
	position := transition + strings.Index(graph[transition:], needle)
	disagreeing := graph[:position] +
		needle + "\n    sysml:targetFeature elmt:P__M__s1 ;" +
		graph[position+len(needle):]
	_, err = convert.Convert("m.ttl", withoutSourceText(t, []byte(disagreeing)), convert.FormatTurtle, convert.FormatSysML)
	var unsupported *export.UnsupportedError
	if !errors.As(err, &unsupported) {
		t.Fatalf("want an UnsupportedError for disagreeing transition endpoints, got %v", err)
	}
	if !strings.Contains(err.Error(), "sourceFeature") && !strings.Contains(err.Error(), "targetFeature") {
		t.Fatalf("error should identify the legacy endpoint: %v", err)
	}
}

// An action body's initial node links the member its successor names.
func TestInitialSuccessorLinksAVertexOfTheMachine(t *testing.T) {
	t.Parallel()
	src := "package P {\n    action def A {\n        first start then walk;\n        action walk;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	if !strings.Contains(string(turtle), "sysml:targetFeature elmt:P__A__walk") {
		t.Errorf("the initial node should link its successor as elmt:P__A__walk:\n%s", turtle)
	}
	if strings.Contains(string(turtle), `sysml:targetFeature "`) {
		t.Errorf("no initial successor should be carried as text:\n%s", turtle)
	}
	back, err := convert.Convert("m.ttl", withoutSourceText(t, turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
}

// A state body's `first x then y;` is the succession `succession first x then
// y;` spells with its keyword: a SuccessionAsUsage in `firstThen` form, no
// initial node, whose ends reach a nested state or one in a sibling region and
// which the mapping alone writes back with the keyword.
func TestStateBodyFirstThenIsASuccession(t *testing.T) {
	t.Parallel()
	const machines = "    state def M {\n        entry;\n        then idle;\n        state idle;\n        %sfirst idle then nested;\n        state outer {\n            state nested;\n        }\n    }\n" +
		"    state def Q parallel {\n        state a {\n            state a1;\n        }\n        state b {\n            state b1;\n            %sfirst b1 then a1;\n        }\n    }\n"
	src := "package P {\n" + fmt.Sprintf(machines, "", "") + "}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	if strings.Contains(string(turtle), "sysx:InitialNode") {
		t.Errorf("a state body's `first x then y;` should map to no initial node:\n%s", turtle)
	}
	// The entry's `then idle;` is the third succession.
	if n := declaredOfType(string(turtle), "SuccessionAsUsage"); n != 3 {
		t.Errorf("want the two `first` successions and the entry's as SuccessionAsUsage, found %d:\n%s", n, turtle)
	}
	if n := strings.Count(string(turtle), `sysx:endForm "firstThen"`); n != 2 {
		t.Errorf("want both successions in firstThen form, found %d:\n%s", n, turtle)
	}
	back, err := convert.Convert("m.ttl", withoutSourceText(t, turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
	}
	if want := "package P {\n" + fmt.Sprintf(machines, "succession ", "succession ") + "}\n"; string(back) != want {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", want, back)
	}
	keyworded, err := convert.Convert("m.sysml", []byte(string(back)), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("keyworded spelling to turtle: %v", err)
	}
	if a, b := withoutSourceText(t, turtle), withoutSourceText(t, keyworded); string(a) != string(b) {
		t.Errorf("both spellings should map to one graph\n--- first ---\n%s\n--- succession first ---\n%s", a, b)
	}
}

// A declared terminate action usage and the terminate statement share one
// metaclass; the mapping alone tells them apart, so `action stop terminate;`
// keeps the name its successions reach and `terminate;` stays a statement.
func TestTerminateUsageKeepsItsNameFromTheMappingAlone(t *testing.T) {
	t.Parallel()
	src := "package P {\n    action def Drive {\n        first start;\n        then stop;\n        action stop terminate;\n        then action halt terminate;\n" +
		"        action brake {\n            terminate brake;\n            terminate;\n        }\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	if n := strings.Count(string(turtle), "a sysml:TerminateActionUsage ;"); n != 4 {
		t.Errorf("want two declared and two statement TerminateActionUsage, found %d:\n%s", n, turtle)
	}
	back, err := convert.Convert("m.ttl", withoutSourceText(t, turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
}

// A chained succession end links every segment: its root is an endpoint too, so
// a vertex nested anywhere in the machine is linked, not carried as its text.
func TestChainedSuccessionEndLinksItsRootAsAVertex(t *testing.T) {
	t.Parallel()
	src := "package P {\n    state def M {\n        entry;\n        then src;\n        state src;\n" +
		"        state outer {\n            state inner {\n                state deep;\n            }\n        }\n" +
		"        first src then outer.inner.deep;\n        succession first outer.inner.deep then src;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	if n := strings.Count(string(turtle), "sysml:chainingFeature elmt:P__M__outer, elmt:P__M__outer__inner, elmt:P__M__outer__inner__deep"); n != 2 {
		t.Errorf("want the root of both chained ends linked to the nested state, found %d:\n%s", n, turtle)
	}
	if strings.Contains(string(turtle), `sysml:chainingFeature "`) {
		t.Errorf("no end segment should be carried as text:\n%s", turtle)
	}
	back, err := convert.Convert("m.ttl", withoutSourceText(t, turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
	}
	if !strings.Contains(string(back), "first outer.inner.deep then src;") || !strings.Contains(string(back), "first src then outer.inner.deep;") {
		t.Errorf("the chained ends should be written back as chains:\n%s", back)
	}
}

// A source end that is only a name is no member of the body: a `then` whose
// graph names its source so is not folded beside a linked neighbour that merely
// declares the name, since another member may be what the name reaches. The
// encoder links the member the parser took the name from, a redefinition
// answering to that name, even beside a member declaring the same name.
func TestANameOnlySourceIsNotFoldedBesideASameNamedLinkedMember(t *testing.T) {
	t.Parallel()
	const positional = "sysx:sourceMember elmt:P__A___401"
	const linked = "sysml:sourceFeature elmt:P__A___401"
	src := "package P {\n    action def Step;\n    action def Base {\n        action walk : Step;\n    }\n" +
		"    action def A specializes Base {\n        action walk : Step;\n        action redefines Base::walk;\n        then action b : Step;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	// The parser names the source after the redefinition it follows, so that
	// member is linked, not the body's own walk the name would reach.
	if !strings.Contains(string(turtle), linked) || strings.Contains(string(turtle), "sysml:sourceFeature elmt:P__A__walk") ||
		strings.Contains(string(turtle), positional) {
		t.Fatalf("the source should link the redefinition the parser named it after:\n%s", turtle)
	}
	structuralRoundTrip(t, "m", turtle)
	edited := strings.Replace(string(withoutTriples(t, turtle, "sysx:sourceText")),
		linked, `sysml:sourceFeature "walk"`, 1)
	_, err = convert.Convert("m.ttl", []byte(edited), convert.FormatTurtle, convert.FormatSysML)
	var unsupported *export.UnsupportedError
	if !errors.As(err, &unsupported) {
		t.Fatalf("want an UnsupportedError for a name-only source beside a linked member, got %v", err)
	}
	if !strings.Contains(err.Error(), "sequences from the member written before the member it introduces") {
		t.Errorf("the refusal should say which order the graph states: %v", err)
	}

	// Without a member declaring the name, the name reaches the redefinition
	// before the `then`, which answers to it and is named by it: the source
	// links that member.
	const named = "sysml:sourceFeature elmt:P__A__walk"
	own := "package P {\n    action def Step;\n    action def Base {\n        action walk : Step;\n    }\n" +
		"    action def A specializes Base {\n        action w : Step;\n        action redefines walk;\n        then action b : Step;\n    }\n}\n"
	turtle, err = convert.Convert("m.sysml", []byte(own), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	if !strings.Contains(string(turtle), named) || strings.Contains(string(turtle), positional) {
		t.Fatalf("the source should link the redefinition the name reaches:\n%s", turtle)
	}
	back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v", err)
	}
	if string(back) != own {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", own, back)
	}
}

// A `then` folded into the member it introduces sequences from one member only,
// so a graph whose source end is any other member — an earlier action, or the
// flow the `then` is read past — cannot be written in that form and is refused.
func TestThenIsRefusedWhenTheGraphSequencesFromAnotherMember(t *testing.T) {
	t.Parallel()
	src := "package P {\n    item def Signal;\n    action def Step {\n        in item x : Signal;\n        out item y : Signal;\n    }\n" +
		"    action def A {\n        action x : Step;\n        action a : Step;\n        flow from a.y to b.x;\n        then action b : Step;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	// The flow before the `then` relates its own source, a, as well (its FlowEnd references
	// the feature before `.y`), so the succession's statement is the one in its block.
	const stated = "sysml:sourceFeature elmt:P__A__a"
	succession := elementBlock(t, string(turtle), "a sysml:SuccessionAsUsage ;", stated)
	if strings.Count(succession, stated) != 1 {
		t.Fatalf("the succession should state its source once as %s:\n%s", stated, turtle)
	}
	for name, source := range map[string]string{
		"an earlier action":       "elmt:P__A__x",
		"the flow written before": "elmt:P__A___402",
	} {
		t.Run(name, func(t *testing.T) {
			moved := strings.Replace(string(turtle), succession, strings.Replace(succession, stated, "sysml:sourceFeature "+source, 1), 1)
			checkThenIsRefusedWithSource(t, turtle, []byte(moved), source)
		})
	}
}

// elementBlock is the one Turtle block of turtle whose second line is typed
// and which states stated; none or several fail the test.
func elementBlock(t *testing.T, turtle, typed, stated string) string {
	t.Helper()
	var found []string
	for _, block := range strings.Split(turtle, "\n\n") {
		if lines := strings.SplitN(block, "\n", 3); len(lines) >= 2 && strings.TrimSpace(lines[1]) == typed && strings.Contains(block, stated) {
			found = append(found, block)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d blocks are typed %q and state %s, want one:\n%s", len(found), typed, stated, turtle)
	}
	return found[0]
}

// The non-feature members a `then` is read past are no source for it either: a
// graph that sequences from the documentation, nested definition or multiplicity
// written before the `then`, or from a feature written earlier still, is refused.
func TestThenIsRefusedWhenTheGraphSequencesFromANonFeature(t *testing.T) {
	t.Parallel()
	src := "package P {\n    action def Step;\n" +
		"    action def A {\n        action x : Step;\n        action a : Step;\n        doc /* a then b */\n        part def Inner;\n        multiplicity m [1];\n        then action b : Step;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	const stated = "sysml:sourceFeature elmt:P__A__a"
	if strings.Count(string(turtle), stated) != 1 {
		t.Fatalf("the succession should state its source once as %s:\n%s", stated, turtle)
	}
	back, err := convert.Convert("m.ttl", withoutSourceText(t, turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
	for name, source := range map[string]string{
		"an earlier action":                    "elmt:P__A__x",
		"the documentation written before":     "elmt:P__A___402",
		"the nested definition written before": "elmt:P__A__Inner",
		"the multiplicity written before":      "elmt:P__A__m",
	} {
		t.Run(name, func(t *testing.T) {
			moved := strings.Replace(string(turtle), stated, "sysml:sourceFeature "+source, 1)
			checkThenIsRefusedWithSource(t, turtle, []byte(moved), source)
		})
	}
}

// A comment in a state body is no feature: a `then` after it sequences from the
// state before, and a graph that sequences from the comment itself is refused.
func TestThenIsRefusedWhenTheGraphSequencesFromAStateBodyComment(t *testing.T) {
	t.Parallel()
	src := "package P {\n    state def S {\n        state x;\n        state a;\n        comment /* a precedes b */\n        then state b;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	const stated = "sysml:sourceFeature elmt:P__S__a"
	if strings.Count(string(turtle), stated) != 1 {
		t.Fatalf("the succession should state its source once as %s:\n%s", stated, turtle)
	}
	back, err := convert.Convert("m.ttl", withoutSourceText(t, turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
	for name, source := range map[string]string{
		"an earlier state":           "elmt:P__S__x",
		"the comment written before": "elmt:P__S___402",
	} {
		t.Run(name, func(t *testing.T) {
			moved := strings.Replace(string(turtle), stated, "sysml:sourceFeature "+source, 1)
			checkThenIsRefusedWithSource(t, turtle, []byte(moved), source)
		})
	}
}

// checkThenIsRefusedWithSource moves the stated source of the one succession
// in turtle to source, an element of the graph, and requires the refusal.
func checkThenIsRefusedWithSource(t *testing.T, turtle, moved []byte, source string) {
	t.Helper()
	if !strings.Contains(string(turtle), "\n"+source+"\n") {
		t.Fatalf("%s is not an element of the graph:\n%s", source, turtle)
	}
	_, err := convert.Convert("m.ttl", moved, convert.FormatTurtle, convert.FormatSysML)
	var unsupported *export.UnsupportedError
	if !errors.As(err, &unsupported) {
		t.Fatalf("want an UnsupportedError, got %v", err)
	}
	if !strings.Contains(err.Error(), "sequences from the member written before the member it introduces") {
		t.Errorf("the refusal should say which order the graph states: %v", err)
	}
}

// The `else` branch is marked with a term the SysML metamodel does not define,
// so it belongs to the OpenSysML namespace and is read from there on its own —
// without the branch's keyword having to say `else` as well.
func TestElseBranchIsMarkedUnderTheExtensionNamespace(t *testing.T) {
	t.Parallel()
	src := "package P {\n\taction def A {\n\t\tdecide d;\n\t\tif x then a;\n\t\telse b;\n\t\taction a;\n\t\taction b;\n\t\tattribute x : Boolean;\n\t}\n}"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	if !strings.Contains(string(turtle), "sysx:isElse") {
		t.Errorf("the `else` marker should be a sysx: term:\n%s", turtle)
	}
	if strings.Contains(string(turtle), "sysml:isElse") {
		t.Errorf("the SysML vocabulary defines no isElse:\n%s", turtle)
	}

	// The keyword the branch was written with is dropped, so `else` can only
	// come back from the marker itself.
	graph := strings.ReplaceAll(string(turtle), "sysx:declaredKeyword \"else\" ;", "")
	back, err := convert.Convert("m.ttl", []byte(graph), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v\n%s", err, graph)
	}
	if !strings.Contains(string(back), "else b;") {
		t.Errorf("the marker alone did not write the branch back:\n%s", back)
	}
}

// The `do` of a combined subaction is what it was written with, whether or not a
// space separates it from the body it introduces.
func TestSubactionDoSurvivesWithoutASpace(t *testing.T) {
	t.Parallel()
	for _, subaction := range []string{
		"entry do { perform Warm; }",
		"entry do{ perform Warm; }",
		"entry do{perform Warm;}",
		"entry /* a note */ do { perform Warm; }",
		"entry do/* a note */{ perform Warm; }",
	} {
		src := "package P {\n    action def Warm;\n    state def Machine {\n        state s {\n" +
			"            " + subaction + "\n        }\n    }\n}\n"
		turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
		if err != nil {
			t.Fatalf("to turtle: %v", err)
		}
		if !strings.Contains(string(turtle), "sysx:declaredKeyword \"entry do\"") {
			t.Fatalf("the `do` of %q was not recorded:\n%s", subaction, turtle)
		}
		// With its source text the graph comes back as written; without, as the
		// printer writes the keyword the graph recorded.
		if back, want := toNotation(t, turtle), src; back != want {
			t.Fatalf("%q did not come back as written:\n--- want ---\n%s--- got ---\n%s", subaction, want, back)
		}
		back := toNotation(t, withoutTriples(t, turtle, "sysx:sourceText"))
		if !strings.Contains(back, "entry do {") {
			t.Fatalf("%q lost its `do`:\n%s", subaction, back)
		}
		// The notation it comes back as is what the printer writes, so converting
		// that again must change nothing at all.
		checkRoundTrip(t, back)
	}
}

// checkRoundTrip converts a model to RDF and back, requiring the same notation
// and, converted again, the same graph.
func checkRoundTrip(t *testing.T, src string) {
	t.Helper()
	if p := parser.New(source.New("m.sysml", []byte(src))); len(p.ParseFile().Members) == 0 || len(p.Diagnostics) > 0 {
		t.Fatalf("the model itself does not parse: %v\n%s", p.Diagnostics, src)
	}
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	back, err := convert.Convert("m.ttl", turtle, convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v\n%s", err, turtle)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
	again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle again: %v", err)
	}
	if string(again) != string(turtle) {
		t.Errorf("round trip changed the graph\n--- first ---\n%s\n--- second ---\n%s", turtle, again)
	}
}

func toTurtle(t *testing.T, path string) string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	turtle, err := convert.Convert(path, src, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	return string(turtle)
}

// declaredOfType counts the elements of metaclass the model declares in turtle,
// leaving out the library stubs the graph names for the members its types inherit.
func declaredOfType(turtle, metaclass string) int {
	n := 0
	for _, block := range strings.Split(turtle, "\n\n") {
		if strings.Contains(block, "a sysml:"+metaclass+" ;") && !strings.Contains(block, `sysml:isLibraryElement "true"`) {
			n++
		}
	}
	return n
}

// A loop body written as the action it is (`while c action a { … }`) is the parameter the loop
// owns, not a second action wrapping it, and comes back as written from the mapping alone.
func TestLoopBodyWrittenAsAnActionIsTheLoopsParameter(t *testing.T) {
	t.Parallel()
	src := "package P {\n    private import ScalarValues::*;\n    action def A {\n        attribute count : Integer;\n" +
		"        action charge while count < 3 action charging {\n            action look;\n        }\n" +
		"        action spin loop action {\n            action again;\n        } until count > 9;\n" +
		"        action each for i : Integer in (1, 2, 3) action visit {\n            action see;\n        }\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	if strings.Contains(string(turtle), "sysx:isLoopBody") {
		t.Fatalf("a written body should not be wrapped in a second body action:\n%s", turtle)
	}
	if n := strings.Count(string(turtle), "\n    sysml:ownedMemberParameter elmt:"); n != 3 {
		t.Fatalf("each loop should own its written body as a parameter, found %d:\n%s", n, turtle)
	}
	back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
}

// A chained assignment target is split as SysML.xtext TargetBinding splits it: the target
// parameter owns the base through a FeatureValue, and the written target owns it no second time.
func TestChainedAssignmentTargetOwnsItsBaseOnce(t *testing.T) {
	t.Parallel()
	src := "package R {\n    part def PQ {\n        attribute q;\n        part r {\n            attribute s;\n        }\n    }\n" +
		"    action def A {\n        part p : PQ;\n        in v;\n        action two assign p.q := v;\n" +
		"        action three assign p.r.s := v;\n        action one assign v := 1;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	text := string(turtle)
	for _, want := range []string{
		"expr:R__A__two_ptargetParameter_pvalue_om\n    a sysml:FeatureValue ;",
		"expr:R__A__three_ptargetParameter_pvalue_om\n    a sysml:FeatureValue ;",
		"expr:R__A__two_ptargetParameter_pvalue\n    a sysml:FeatureReferenceExpression ;",
		// The written target is the FeatureChainMember the assignment owns (SysML.xtext
		// AssignmentNodeDeclaration), as the pilot exports it: a Membership, or the chain it owns.
		"expr:R__A__two_ptarget\n    a sysml:Membership ;",
		"expr:R__A__one_ptarget\n    a sysml:Membership ;",
		"expr:R__A__three_ptarget\n    a sysml:Feature ;",
		"expr:R__A__three_ptarget_om\n    a sysml:OwningMembership ;",
		"expr:R__A__three_ptarget_pfc1\n    a sysml:FeatureChaining ;",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the graph should state %q", want)
		}
	}
	for _, absent := range []string{
		"expr:R__A__two_ptarget_pa0", "expr:R__A__three_ptarget_pa0",
		"expr:R__A__one_ptargetParameter_pvalue", "expr:R__A__three_ptarget_pfc2",
		"expr:R__A__one_ptarget_om", "expr:R__A__two_ptarget_om", "_ptarget_pout", "_ptarget_preferent",
	} {
		if strings.Contains(text, absent) {
			t.Errorf("the graph should not state %q", absent)
		}
	}
	if t.Failed() {
		t.Fatalf("graph:\n%s", text)
	}
	back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v", err)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
}

// The chain a chained assignment target references is read after its base, so a chain in
// the value ending in the same feature after another operand keeps its own spelling.
func TestChainedAssignmentTargetBesideAChainOnAnInvocation(t *testing.T) {
	t.Parallel()
	src := "package T {\n    part def Counter {\n        attribute count : ScalarValues::Integer := 0;\n    }\n" +
		"    state def Counting {\n        part counter : Counter;\n    }\n" +
		"    calc def Increment {\n        in c : Counter;\n        return : Counter;\n        c\n    }\n" +
		"    action a {\n        state counting : Counting;\n" +
		"        assign counting.counter.count := Increment(counting.counter).count;\n    }\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation from the mapping alone: %v", err)
	}
	if string(back) != src {
		t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
	}
}

// A chained target's base that binds more loosely than the chain keeps its parentheses when the
// notation is rebuilt from the mapping alone.
func TestChainedAssignmentTargetKeepsItsBaseParentheses(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"(p ?? f).q", "(p ?? f).r.s", "(if true ? p else f).q"} {
		t.Run(target, func(t *testing.T) {
			src := "package T {\n    part def R {\n        attribute s : ScalarValues::Integer := 0;\n    }\n" +
				"    part def P {\n        part r : R;\n        attribute q : ScalarValues::Integer := 0;\n    }\n" +
				"    action a {\n        part p : P;\n        part f : P;\n        assign " + target + " := 1;\n    }\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation from the mapping alone: %v", err)
			}
			if string(back) != src {
				t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
			}
		})
	}
}

// A chained target's qualified link is never rebuilt as another feature, with its
// source text or from the mapping alone.
func TestChainedAssignmentTargetNeverWritesAnotherFeature(t *testing.T) {
	t.Parallel()
	const r = "    part def R {\n        attribute s : ScalarValues::Integer := 0;\n    }\n"
	const b = "    part def B {\n        part r : R;\n    }\n"
	models := []struct{ name, defs, target string }{
		{"redundant qualifier", r + b + "    part def P specializes B {\n        attribute q : ScalarValues::Integer := 0;\n    }\n", "p.B::r.s"},
		{"redundant qualifier before two links", "    part def V {\n        attribute v : ScalarValues::Integer := 0;\n    }\n" +
			"    part def R {\n        part s : V;\n    }\n" + b + "    part def P specializes B {\n    }\n", "p.B::r.s.v"},
		{"redundant qualifier on the last link", r + b + "    part def P specializes B {\n        attribute q : ScalarValues::Integer := 0;\n    }\n", "p.P::q"},
		{"diamond", r + b + "    part def C {\n        part r : R;\n    }\n    part def P specializes B, C {\n    }\n", "p.C::r.s"},
		{"shadowed", r + b + "    part def P specializes B {\n        part r : R;\n    }\n", "p.B::r.s"},
		{"redefined under the same name", r + b + "    part def P specializes B {\n        part r redefines B::r;\n    }\n", "p.B::r.s"},
		{"redefined under a new name", r + b + "    part def R2 specializes R {\n        attribute t : ScalarValues::Integer := 0;\n    }\n" +
			"    part def P specializes B {\n        part r2 : R2 redefines r;\n    }\n", "p.B::r.s"},
	}
	for _, m := range models {
		t.Run(m.name, func(t *testing.T) {
			src := "package T {\n" + m.defs + "    action a {\n        part p : P;\n        assign " + m.target + " := 1;\n    }\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			for _, graph := range [][]byte{withoutTriples(t, turtle, "sysx:sourceText"), turtle} {
				back, err := convert.Convert("m.ttl", graph, convert.FormatTurtle, convert.FormatSysML)
				if err != nil {
					t.Fatalf("back to notation: %v", err)
				}
				again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
				if err != nil {
					t.Fatalf("the rebuilt notation to turtle: %v\n%s", err, back)
				}
				if want, got := chainingFeatures(turtle), chainingFeatures(again); got != want {
					t.Fatalf("the rebuilt target chains other features\n--- want ---\n%s\n--- got ---\n%s\n--- notation ---\n%s", want, got, back)
				}
			}
		})
	}
}

// chainingFeatures are the sysml:chainingFeature statements of a Turtle document, in order.
func chainingFeatures(turtle []byte) string {
	var lines []string
	for _, line := range strings.Split(string(turtle), "\n") {
		if strings.Contains(line, "sysml:chainingFeature ") {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return strings.Join(lines, "\n")
}

// A message connects no ends, so a `then` after it sequences from it, and comes back
// from the mapping alone; a flow stating its ends is read past, as the parser reads it.
func TestThenSequencesFromAMessageBefore(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ body, source string }{
		"flow first in its body":     {"    occurrence def A {\n        flow f of Signal;\n        then occurrence b;\n    }\n", "f"},
		"message with events":        {"    part def A {\n        port p : Plug;\n        port q : Plug;\n        message m1 of Signal from p to q;\n        then message m2 of Signal from q to p;\n    }\n", "m1"},
		"message chain":              {"    part def A {\n        port p : Plug;\n        port q : Plug;\n        occurrence a;\n        message m1 of Signal from p to q;\n        then message m2 of Signal from q to p;\n        then occurrence b;\n    }\n", "m1"},
		"flow with no ends":          {"    occurrence def A {\n        occurrence a;\n        flow f of Signal;\n        then occurrence b;\n    }\n", "f"},
		"flow with ends":             {"    part def A {\n        port p : Plug;\n        port q : Plug;\n        occurrence a;\n        flow f of Signal from p to q;\n        then occurrence b;\n    }\n", "a"},
		"flow with ends in its body": {"    part def A {\n        port p : Plug;\n        port q : Plug;\n        occurrence a;\n        flow f of Signal {\n            end references p;\n            end references q;\n        }\n        then occurrence b;\n    }\n", "a"},
	} {
		t.Run(name, func(t *testing.T) {
			src := "package P {\n    port def Plug;\n    item def Signal;\n" + tt.body + "}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			if want := "sysml:sourceFeature elmt:P__A__" + tt.source + " ;"; !strings.Contains(string(turtle), want) {
				t.Fatalf("no succession states %q\n%s", want, turtle)
			}
			back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation from the mapping alone: %v\n%s", err, turtle)
			}
			if string(back) != src {
				t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", src, back)
			}
			again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle again: %v", err)
			}
			if string(again) != string(turtle) {
				t.Errorf("the second hop changed the graph\n--- first ---\n%s\n--- second ---\n%s", turtle, again)
			}
		})
	}
}

// The element form states no source for a `then`, so reading it back picks the member
// before it: the message, not the member a connector would be read past to.
func TestThenAfterAMessageThroughTheElementForm(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ body, want, source string }{
		"message with events": {
			"        message m1 of Signal from p to q;\n        then message m2 of Signal from q to p;\n        then occurrence b;\n",
			"        message m1 of Signal from p to q;\n        then message m2 of Signal from q to p;\n        then occurrence b;\n",
			"m1",
		},
		// The element form records no keyword, and an abstract flow stating no end is the same element.
		"message with no events": {
			"        message m1 of Signal;\n        then message m2 of Signal;\n        then occurrence b;\n",
			"        abstract flow m1 of Signal;\n        then abstract flow m2 of Signal;\n        then occurrence b;\n",
			"m1",
		},
		"unnamed messages": {
			"        message of Signal from p to q;\n        then message of Signal from q to p;\n",
			"        message of Signal from p to q;\n        then message of Signal from q to p;\n",
			"",
		},
		"succession flow with no ends": {
			"        succession flow s of Signal;\n        then occurrence b;\n",
			"        succession flow s of Signal;\n        then occurrence b;\n",
			"s",
		},
		"flow with ends is read past": {
			"        flow f of Signal from p.x to q.x;\n        then occurrence b;\n",
			"        flow f of Signal from p.x to q.x;\n        then occurrence b;\n",
			"a",
		},
		"message with ends in its body is read past": {
			"        message f of Signal {\n            end references p.x;\n            end references q.x;\n        }\n        then occurrence b;\n",
			"        abstract flow f of Signal {\n            end references p.x;\n            end references q.x;\n        }\n        then occurrence b;\n",
			"a",
		},
		"flow with ends in its body is read past": {
			"        flow f of Signal {\n            end references p.x;\n            end references q.x;\n        }\n        then occurrence b;\n",
			"        flow f of Signal {\n            end references p.x;\n            end references q.x;\n        }\n        then occurrence b;\n",
			"a",
		},
	} {
		t.Run(name, func(t *testing.T) {
			const head = "package P {\n    item def Signal;\n    port def Plug {\n        out item x : Signal;\n    }\n    part def A {\n        port p : Plug;\n        port q : Plug;\n        occurrence a;\n"
			src := head + tt.body + "    }\n}\n"
			opts := convert.Options{Interchange: true}
			document, err := convert.ConvertWith("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, opts)
			if err != nil {
				t.Fatalf("to the element form: %v", err)
			}
			back, err := convert.Convert("m.json", document, convert.FormatAPIJSON, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation: %v", err)
			}
			if want := head + tt.want + "    }\n}\n"; string(back) != want {
				t.Fatalf("the notation changed\n--- want ---\n%s\n--- got ---\n%s", want, back)
			}
			turtle, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			if want := "sysml:sourceFeature elmt:P__A__" + tt.source + " ;"; tt.source != "" && !strings.Contains(string(turtle), want) {
				t.Fatalf("no succession read back states %q\n%s", want, turtle)
			}
			again, err := convert.ConvertWith("m.sysml", back, convert.FormatSysML, convert.FormatAPIJSON, opts)
			if err != nil {
				t.Fatalf("to the element form again: %v", err)
			}
			if string(again) != string(document) {
				t.Errorf("the second hop changed the elements")
			}
		})
	}
}
