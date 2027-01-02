package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// The declaration a transition states before `first`, a payload's multiplicity and the body a
// terminate node ends in come back from the graph alone, and convert to the same graph again.
func TestTransitionAndAcceptFormsComeBackFromTheGraphAlone(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, member, states string }{
		{"named payload with a change trigger", "state def S {\n        attribute key : ScalarValues::Boolean;\n        state a;\n        state b;\n        transition first a accept Engage when key then b;\n    }", "sysml:AcceptActionUsage"},
		{"typed transition", "state def S {\n        state a;\n        state b;\n        transition t1 : T first a then b;\n    }", "sysml:ownedTyping"},
		{"transition with multiplicity and subsetting", "state def S {\n        state a;\n        state b;\n        transition t0 first a then b;\n        transition <t> t1 : T[1] ordered subsets t0 first a then b;\n    }", "sysml:isOrdered"},
		{"payload multiplicity", "action def A {\n        accept msg : M[1];\n    }", "sysml:upperBound"},
		{"payload multiplicity range, ordered", "action def A {\n        accept msg : M[0..*] ordered;\n    }", "sysml:isOrdered"},
		{"payload identified by its short name alone", "state def S {\n        attribute key : ScalarValues::Boolean;\n        state a;\n        state b;\n        transition first a accept <e> when key then b;\n    }", "sysml:AcceptActionUsage"},
		{"transition stating ordered without bounds", "state def S {\n        state a;\n        state b;\n        transition t1 ordered first a then b;\n    }", "sysml:isOrdered"},
		{"transition stating bounds with no typing", "state def S {\n        state a;\n        state b;\n        transition t0 first a then b;\n        transition t1 [2] nonunique subsets t0 first a then b;\n    }", "sysml:upperBound"},
		{"transition stating nonunique without bounds", "state def S {\n        state a;\n        state b;\n        transition t1 nonunique first a then b;\n    }", "sysml:isUnique"},
		{"payload stating nonunique without bounds", "action def A {\n        accept msg : M nonunique;\n    }", "sysml:isUnique"},
		{"untyped payload stating ordered", "item original : M;\n    item sig;\n    action def A {\n        accept msg subsets sig ordered;\n    }", "sysml:isOrdered"},
		{"untyped payload stating nonunique", "item original : M;\n    item sig;\n    action def A {\n        accept msg references sig nonunique;\n    }", "sysml:isUnique"},
		{"untyped payload stating bounds and both flags", "item original : M;\n    item sig;\n    action def A {\n        accept msg subsets sig[2] ordered nonunique;\n    }", "sysml:upperBound"},
		{"payload flag before a subsetting", "item original : M;\n    item sig;\n    action def A {\n        accept msg : M ordered subsets original;\n    }", "sysml:isOrdered"},
		{"payload bounds before a redefinition", "item original : M;\n    item sig;\n    action def A {\n        accept msg : M[1] redefines original;\n    }", "sysml:upperBound"},
		{"payload bounds and flag before a reference subsetting", "item original : M;\n    item sig;\n    action def A {\n        accept msg : M[1] ordered references original;\n    }", "sysml:isOrdered"},
		{"short-named payload bounds before a subsetting", "item original : M;\n    item sig;\n    action def A {\n        accept <m> : M[1] subsets original;\n    }", "sysml:upperBound"},
		{"short-named transition stating ordered", "state def S {\n        state a;\n        state b;\n        transition <t> ordered first a then b;\n    }", "sysml:isOrdered"},
		{"short-named transition stating bounds and nonunique", "state def S {\n        state a;\n        state b;\n        transition <t> [2] nonunique first a then b;\n    }", "sysml:isUnique"},
		{"transition trigger subsetting an event, ordered", "item original : M;\n    item sig;\n    state def S {\n        state a;\n        state b;\n        transition first a accept msg subsets sig ordered then b;\n    }", "sysml:isOrdered"},
		{"transition trigger with an unnamed subsetting and bounds", "item original : M;\n    item sig;\n    state def S {\n        state a;\n        state b;\n        transition first a accept subsets sig[1] then b;\n    }", "sysml:upperBound"},
		{"transition trigger identified by a short name, typed", "item original : M;\n    item sig;\n    state def S {\n        state a;\n        state b;\n        transition first a accept <e> : M ordered then b;\n    }", "sysml:isOrdered"},
		{"transition trigger with bounds before a redefinition", "item original : M;\n    item sig;\n    state def S {\n        state a;\n        state b;\n        transition first a accept <e> msg : M[1] redefines original then b;\n    }", "sysml:upperBound"},
		{"payload stating ordered without bounds", "action def A {\n        accept msg : M ordered;\n    }", "sysml:isOrdered"},
		{"terminate ending in a body", "action def A {\n        terminate {\n            action process;\n        }\n    }", "sysml:TerminateActionUsage"},
		{"terminate of a target ending in an empty body", "action def A {\n        action p;\n        terminate p {\n        }\n    }", "sysml:TerminateActionUsage"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := "package R {\n    item def M;\n    action def T;\n    " + tc.member + "\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			stripped := withoutTriples(t, withoutTriples(t, turtle, "sysx:sourceText"), "sysx:sourceTail")
			if !strings.Contains(string(stripped), tc.states) {
				t.Errorf("the graph states no %s:\n%s", tc.states, stripped)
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
			if got := withoutTriples(t, withoutTriples(t, again, "sysx:sourceText"), "sysx:sourceTail"); string(got) != string(stripped) {
				t.Errorf("the graph of the notation written back differs:\n%s", linesOnlyIn(string(stripped), string(got)))
			}
		})
	}
}
