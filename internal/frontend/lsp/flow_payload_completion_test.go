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
