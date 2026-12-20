package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// supplyStep is one event of a supply case: what it does and what the receiver has heard after.
type supplyStep struct {
	// do is "read" (the sending reference is read) or the usage to make a new object of.
	do string
	// heard is what system has counted once the step is done.
	heard int64
	// unroutable has the step's object fail to send: no connection carries it.
	unroutable bool
}

// A sending reference carries the send of the object it holds, and of each later object made of
// the usage its declarations bind it to; a constructed or assigned object binds it to no usage.
func TestRuntimeRobustnessSendViaNamespaceSupply(t *testing.T) {
	head := strings.Replace(namespaceEndpointHead, "then counted;", "then waiting;", 1) + `
		item def Swap;
		part system : Receiver; part operator : Operator; part other : Operator;
		part def Trigger { perform action fire { first start; then action tell send new Swap() to relay; then done; } }
		part trigger : Trigger;
		interface link connect source.outp to system.inp;
`
	swap := `perform action swap { first start; then action w accept Swap; then assign sender := other; then done; }`
	chained := `ref part source : Operator [0..1]; bind source = relay.sender;`
	instantiated := []supplyStep{{"operator", 1, false}, {"operator", 2, false}, {"operator", 3, false}}
	readFirst := []supplyStep{{"read", 1, false}, {"operator", 2, false}, {"operator", 3, false}}
	newRelay := []supplyStep{{"operator", 1, false}, {"relay", 1, false}, {"operator", 2, false}, {"read", 2, false}}
	// An assignment has the chain end at the assigned object alone, whatever it was declared with,
	// and the binding follows it though the reference, already read, still shows the first operator.
	reassigned := []supplyStep{{"operator", 1, false}, {"trigger", 2, false}, {"operator", 2, true}, {"other", 2, true}, {"read", 2, false}}
	for _, form := range []struct {
		name, body string
		events     map[string][]supplyStep
	}{
		{"bound_to_the_usage", `ref part source : Operator [0..1]; bind source = operator;`,
			map[string][]supplyStep{"instantiated": instantiated, "read_first": readFirst}},
		{"valued_by_the_usage", `ref part source : Operator = operator;`,
			map[string][]supplyStep{"instantiated": instantiated, "read_first": readFirst}},
		{"defaulted_to_the_usage", `ref part source : Operator default = operator;`,
			map[string][]supplyStep{"instantiated": instantiated, "read_first": readFirst}},
		{"bound_to_a_chain", `part def Relay { ref part target : Operator [0..1]; ref part sender : Operator [0..1] = target; }
		part relay : Relay { ref part redefines target = operator; }
		` + chained,
			map[string][]supplyStep{"instantiated": instantiated, "read_first": readFirst, "a_new_relay": newRelay}},
		{"valued_by_a_chain", `part def Relay { ref part target : Operator [0..1]; ref part sender : Operator [0..1] = target; }
		part relay : Relay { ref part redefines target = operator; }
		ref part source : Operator [0..1] = relay.sender;`,
			map[string][]supplyStep{"instantiated": instantiated, "read_first": readFirst, "a_new_relay": newRelay}},
		{"a_chain_ending_at_a_value", `part def Relay { ref part sender : Operator [0..1] = operator; ` + swap + ` }
		part relay : Relay;
		` + chained,
			map[string][]supplyStep{"instantiated": instantiated, "read_first": readFirst, "a_new_relay": newRelay, "reassigned": reassigned}},
		{"a_chain_ending_at_a_redefined_default", `part def Relay { ref part sender : Operator [0..1] default = other; ` + swap + ` }
		part relay : Relay { ref part redefines sender = operator; }
		` + chained,
			map[string][]supplyStep{"instantiated": instantiated, "read_first": readFirst, "a_new_relay": newRelay, "reassigned": reassigned}},
		{"a_chain_ending_at_a_default", `part def Relay { ref part sender : Operator [0..1] default = operator; ` + swap + ` }
		part relay : Relay;
		` + chained,
			map[string][]supplyStep{"instantiated": instantiated, "read_first": readFirst, "a_new_relay": newRelay, "reassigned": reassigned}},
		{"a_chain_led_by_a_constructed_part", `part def Relay { ref part sender : Operator [0..1] = operator; }
		ref part relay : Relay = new Relay();
		` + chained,
			map[string][]supplyStep{"instantiated": instantiated, "read_first": readFirst}},
		// The assigned operator is made by the relay's own behavior; none made later is held.
		{"a_chain_ending_at_an_assigned_reference", `part def Relay { ref part sender : Operator [0..1];
			perform action pin { first start; then assign sender := operator; then done; } }
		part relay : Relay;
		` + chained,
			map[string][]supplyStep{
				"instantiated": {{"relay", 1, false}, {"operator", 1, true}, {"operator", 1, true}},
				"read_first":   {{"read", 1, false}, {"relay", 1, false}, {"operator", 1, true}},
				"a_new_relay":  {{"relay", 1, false}, {"relay", 1, false}, {"operator", 1, true}, {"read", 1, false}},
			}},
		// The constructed operator is no object of the usage: an operator made of it is not held.
		{"a_constructed_value", `ref part source : Operator = new Operator();`,
			map[string][]supplyStep{
				"instantiated": {{"operator", 0, true}, {"read", 1, false}, {"operator", 1, true}},
				"read_first":   {{"read", 1, false}, {"read", 1, false}, {"operator", 1, true}},
			}},
	} {
		t.Run(form.name, func(t *testing.T) {
			for event, steps := range form.events {
				t.Run(event, func(t *testing.T) {
					file := parseAndBuild(t, head+form.body+" }")
					idx, _, ctx := buildRuntime(t, "<test>", file)
					for n, step := range steps {
						at := fmt.Sprintf("step %d (%s)", n+1, step.do)
						if step.do == "read" {
							if _, err := ctx.denotedSubsetObjects(oneSymbol(t, idx, "test::source")); err != nil {
								t.Fatalf("%s: %v", at, err)
							}
						} else {
							made, err := ctx.Instantiate(oneSymbol(t, idx, "test::"+step.do))
							if err != nil {
								t.Fatalf("%s: %v", at, err)
							}
							if err := startFailure(ctx, made); errors.Is(err, errUnroutableSend) != step.unroutable || (err != nil && !step.unroutable) {
								t.Errorf("%s: the send of object #%d: %v, want unroutable %t", at, made.ID, err, step.unroutable)
							}
						}
						system, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::system"))
						if err != nil {
							t.Fatalf("%s: read system: %v", at, err)
						}
						if got := heardBy(t, ctx, system, "m"); got != step.heard {
							t.Errorf("%s: system heard %d, want %d", at, got, step.heard)
						}
					}
				})
			}
		})
	}
}
