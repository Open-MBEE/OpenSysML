package export

import (
	"strings"
	"testing"
)

// specializedPayloadFlows are flows whose payload states a specialization beside or instead of
// its typing, named and unnamed, as the notation writer spells each one.
var specializedPayloadFlows = []string{
	"flow f1 of redefines payload : Fuel from a.o to b.i;",
	"flow f2 of redefines payload from a.o to b.i;",
	"flow f3 of subsets base : Fuel from a.o to b.i;",
	"flow f4 of : Fuel redefines payload from a.o to b.i;",
	"flow f5 of p redefines payload : Fuel from a.o to b.i;",
	"flow f6 of p : Fuel redefines payload from a.o to b.i;",
	"flow f7 of p subsets base : Fuel from a.o to b.i;",
	"flow f8 of p subsets base from a.o to b.i;",
	"flow f9 of <s> p redefines payload : Fuel from a.o to b.i;",
	"flow f10 of [1] redefines payload from a.o to b.i;",
	"flow f11 of redefines payload[1] : Fuel from a.o to b.i;",
	"flow f12 of redefines payload : Fuel[1] from a.o to b.i;",
	"flow f13 of p[1] redefines payload : Fuel from a.o to b.i;",
	"flow f14 of p : Fuel, Cargo redefines payload from a.o to b.i;",
	"flow f15 of : Fuel, Cargo from a.o to b.i;",
	"flow f16 of references base from a.o to b.i;",
	"flow f17 of p references base : Fuel from a.o to b.i;",
	"flow f18 of redefines payload = cargo from a.o to b.i;",
	"flow f19 of redefines payload default = cargo from a.o to b.i;",
	"flow f20 of redefines payload : Fuel[1] ordered nonunique from a.o to b.i;",
	"flow f21 of [1] ordered : Fuel from a.o to b.i;",
	"flow f22 of <s> : Fuel from a.o to b.i;",
	"flow f23 of <s> redefines payload from a.o to b.i;",
	"flow f24 of p = cargo from a.o to b.i;",
	"flow f25 of = cargo from a.o to b.i;",
	"succession flow f26 of redefines payload : Fuel from a.o to b.i;",
	"message m1 of redefines payload : Fuel from a to b;",
	"message m2 of p subsets base : Fuel from a to b;",
}

// Without source text a payload that states a specialization is written back as declared, so the
// notation exports again to the graph it was written from.
func TestSpecializedFlowPayloadIsWrittenFromTheGraphAlone(t *testing.T) {
	src := "package M {\n    item def Fuel;\n    item def Cargo;\n    part def P {\n" +
		"        item base : Fuel;\n        item cargo : Fuel;\n" +
		"        action a { out o : Fuel; }\n        action b { in i : Fuel; }\n"
	for _, flow := range specializedPayloadFlows {
		src += "        " + flow + "\n"
	}
	src += "    }\n}\n"
	notation, err := ToSysML(withoutSourceLayout(normativeGraph(t, src)))
	if err != nil {
		t.Fatalf("ToSysML: %v", err)
	}
	for _, want := range specializedPayloadFlows {
		if !strings.Contains(string(notation), want) {
			t.Errorf("notation lacks %q", want)
		}
	}
	if t.Failed() {
		t.Logf("notation:\n%s", notation)
	}
	again, err := ToSysML(withoutSourceLayout(normativeGraph(t, string(notation))))
	if err != nil {
		t.Fatalf("ToSysML of the written notation: %v", err)
	}
	if string(again) != string(notation) {
		t.Errorf("second hop differs:\n%s\nfirst:\n%s", again, notation)
	}
}
