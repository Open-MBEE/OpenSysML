package lsp

import (
	"strings"
	"testing"
)

// Where a flow's payload names what it is typed by, subsets, redefines or references, completion offers
// the features the flow inherits, `payload` among them, whether or not a sibling flow parses.
func TestCompletionOffersPayloadToAFlowPayloadSpecialization(t *testing.T) {
	const head = "package M { item def Fuel; part def P { part a { out o : Fuel; } part b { in i : Fuel; }\n"
	for _, tc := range []struct {
		name, body, marker string
		want               bool
	}{
		{"beside a sibling redefining flow", "flow f1 of q redefines payload : Fuel from a.o to b.i;\n flow f2 of :>> }", "f2 of :>> ", true},
		{"beside a sibling flow redefining payload itself", "flow q redefines payload : Fuel;\n flow of :>> }", " of :>> ", true},
		{"payload typing beside a sibling redefining flow", "flow f1 of q redefines payload : Fuel from a.o to b.i;\n flow f2 of p : }", "f2 of p : ", true},
		{"with no sibling", "flow f2 of :>> }", "of :>> ", true},
		{"before the ends", "flow f2 of :>> from a.o to b.i; }", "of :>> ", true},
		{"named payload", "flow f2 of p :>> ; }", "of p :>> ", true},
		{"keyword spelling", "flow f2 of p redefines ; }", "redefines ", true},
		{"second target", "flow f2 of p :> q, ; }", "q, ", true},
		{"subsetting", "flow f2 of :> }", "of :> ", true},
		{"reference subsetting", "flow f2 of ::> }", "of ::> ", true},
		{"message", "message of :>> }", "of :>> ", true},
		{"named payload before its type", "flow f2 of p :>>  : Fuel from a.o to b.i; }", "of p :>> ", true},
		{"unnamed flow before its ends", "flow of :>> from a.o to b.i; }", "of :>> ", true},
		{"unnamed flow before its end", "flow of :>> ; }", "of :>> ", true},
		{"at the end of the target a named payload redefines", "flow f2 of p :>> payload : Fuel from a.o to b.i; }", ":>> payload", true},
		{"after the target a named payload redefines", "flow f2 of p :>> payload, ; }", "payload, ", true},
		{"payload typing", "flow f2 of p : }", "of p : ", true},
		{"type of a payload that redefines it", "flow f2 of q redefines payload : ; }", "payload : ", false},
		{"type of a payload that subsets it", "flow f2 of q subsets payload : ; }", "payload : ", true},
		{"flow's own redefinition", "flow f2 :>> }", "f2 :>> ", false},
		{"after the ends", "flow f2 of p :>> payload from }", "from ", false},
		{"another usage", "item x :>> }", "x :>> ", false},
		{"partial name", "flow f2 of :>> pay }", ":>> pay", true},
		{"second type", "flow f2 of p : Fuel, ; }", "Fuel, ", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := head + " " + tc.body + " }\n"
			if strings.Count(src, tc.marker) != 1 {
				t.Fatalf("marker %q is not unique in %q", tc.marker, src)
			}
			items := completionAt(t, src, tc.marker)
			if _, ok := items["payload"]; ok != tc.want {
				t.Errorf("payload offered = %t, want %t", ok, tc.want)
			}
			if _, ok := items["Fuel"]; !ok {
				t.Error("the names in scope are no longer offered")
			}
		})
	}
}

// A usage being written is not offered as the feature it itself subsets, redefines or references, a
// flow's payload included; what the flow inherits still is.
func TestCompletionDoesNotOfferADeclarationToItself(t *testing.T) {
	const head = "package M { item def Fuel; item base; part def P { part a { out o : Fuel; } part b { in i : Fuel; }\n"
	for _, tc := range []struct{ name, body, marker, self, kept string }{
		{"payload of an unnamed flow before its ends", "flow of p :>  from a.o to b.i; }", "of p :> ", "p", "payload"},
		{"payload of a named flow before its ends", "flow f2 of p :>  from a.o to b.i; }", "of p :> ", "p", "payload"},
		{"payload before the flow's end", "flow f2 of p :> ; }", "of p :> ", "p", "payload"},
		{"payload of an unterminated flow", "flow f2 of p :> }", "of p :> ", "p", "payload"},
		{"payload redefinition", "flow f2 of p :>>  from a.o to b.i; }", "of p :>> ", "p", "payload"},
		{"payload's second target", "flow of p :> payload,  from a.o to b.i; }", "payload, ", "p", "payload"},
		{"message payload", "message of p :>  from a to b; }", "of p :> ", "p", "payload"},
		{"flow", "flow f2 :> ; }", "f2 :> ", "f2", "a"},
		{"usage at package level", "} item x :>  ;", "x :> ", "x", "base"},
		{"usage in a part", "part y { item x :>  ; } }", "x :> ", "x", "y"},
		{"usage in an action", "action y { item x :>  ; } }", "x :> ", "x", "y"},
		{"keyword spelling", "item x subsets  ; }", "x subsets ", "x", "base"},
		{"redefinition", "item x :>>  ; }", "x :>> ", "x", "base"},
		{"second target", "item x :> base,  ; }", "base, ", "x", "base"},
		{"partial name", "item x :> ba; }", ":> ba", "x", "base"},
		{"unterminated", "item x :> }", "x :> ", "x", "base"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := completionAt(t, head+" "+tc.body+" }\n", tc.marker)
			if _, ok := items[tc.self]; ok {
				t.Errorf("%s is offered to itself", tc.self)
			}
			if _, ok := items[tc.kept]; !ok {
				t.Errorf("%s is no longer offered", tc.kept)
			}
		})
	}
}

// Elsewhere a usage is offered by its name: as a type, in its own value, in its body and to its siblings.
func TestCompletionOffersADeclarationOutsideItsOwnTargets(t *testing.T) {
	const head = "package M { item def Fuel; part def P {\n"
	for _, tc := range []struct{ name, body, marker string }{
		{"a sibling's target", "item x; item z :> ; }", "z :> "},
		{"a later statement", "item x :> z; item z; ref r = ; }", "r = "},
		{"its own type", "item x : ; }", "x : "},
		{"a payload's own type", "flow f2 of x : ; }", "of x : "},
		{"a type after its own target", "item x :> y : ; }", "y : "},
		{"its own value", "attribute x : Fuel = ; }", "Fuel = "},
		{"its own body", "part x : Fuel {  } }", "Fuel { "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := completionAt(t, head+" "+tc.body+" }\n", tc.marker)["x"]; !ok {
				t.Error("x is no longer offered")
			}
		})
	}
}
