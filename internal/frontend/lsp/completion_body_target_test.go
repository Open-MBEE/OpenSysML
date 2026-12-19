package lsp

import (
	"strings"
	"testing"
)

// A usage in a flow's or message's body is offered each redefinition strict validation accepts, with a
// word after the cursor that the choice replaces too, and the definition's payload its flow redefines.
func TestCompletionInAFlowBodyOffersWhatStrictValidationAccepts(t *testing.T) {
	t.Parallel()
	const model = `package Delivery {
	item def Fuel;
	flow def Carry { end s; end t; ref item payload; }
	part def Pump {
		item base : Fuel;
		action a { out o : Fuel; }
		action b { in i : Fuel; }
		%HEADER% item z :>> |%WORD%; }
	}
}
`
	for _, tc := range []struct {
		header string
		want   []string
	}{
		{"flow f of p : Fuel from a.o to b.i", []string{"a", "b", "f"}},
		{"message f of p : Fuel from a to b", []string{"a", "b", "f"}},
		{"flow f : Carry of :>> payload from a.o to b.i", []string{"payload"}},
		{"flow f : Carry from a.o to b.i { item :>> payload; }", []string{"payload"}},
	} {
		for _, word := range []string{"", "payload", "later"} {
			src := strings.NewReplacer("%HEADER%", strings.TrimSuffix(tc.header+" {", "} {"), "%WORD%", word).Replace(model)
			before, after, _ := strings.Cut(src, "|")
			labels := completionAt(t, before+after, before)
			for _, name := range tc.want {
				if _, ok := labels[name]; !ok {
					t.Errorf("%s, before %q: %s is not offered", tc.header, word, name)
				}
				if errs := strictErrors(before + name + strings.TrimPrefix(after, word)); len(errs) != 0 {
					t.Errorf("%s, before %q: %s is refused: %v", tc.header, word, name, errs)
				}
			}
		}
	}
	// The pilot refuses a message typed by a flow definition that declares ends, whatever its body.
	src := strings.NewReplacer("%HEADER%", "message f : Carry of :>> payload from a to b {", "%WORD%", "payload").Replace(model)
	if errs := strictErrors(strings.Replace(src, "|", "", 1)); len(errs) != 1 || !strings.HasPrefix(errs[0], "connector-ends: f has 4 ends") {
		t.Errorf("the message typed by Carry reports %v, want its ends refused", errs)
	}
}
