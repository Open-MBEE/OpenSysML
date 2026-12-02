package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// namespaceBindingState is one way the class of test::source is bound beside the chain
// relay.sender: the member bound with it, the chain end's value and what the relay assigns.
type namespaceBindingState struct {
	// member is the usage bound with source and its binding, empty for the chain alone.
	member string
	// sender is the declared value of relay.sender; pins is what the relay assigns it on start.
	sender, pins string
	// source is the declared value of source itself.
	source string
	// rows is what each order of steps gives, see namespaceBindingRow.
	rows map[string]string
}

// namespaceBindingOrders is the steps of each order: "read" reads source, any other name makes
// a new object of that usage. The trigger has the relay assign its sender the part other.
var namespaceBindingOrders = map[string][]string{
	"read_first":               {"read", "read", "operator", "read"},
	"relay_first":              {"relay", "operator", "read"},
	"send_first":               {"operator", "read", "operator"},
	"read_then_reassigned":     {"read", "trigger", "other", "read"},
	"send_then_reassigned":     {"operator", "trigger", "other", "read"},
	"reassigned_then_read":     {"relay", "trigger", "read", "other"},
	"failed_read_then_relay":   {"read", "relay", "read"},
	"failed_read_then_trigger": {"read", "trigger", "read", "read"},
}

// namespaceBindingRow runs steps over src and tells each one's outcome and what system has
// heard after it: a read names what source holds, a made object tells how its send went.
// The row ends with what relay.sender holds.
func namespaceBindingRow(t *testing.T, src string, steps []string) string {
	t.Helper()
	idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, src))
	type outcome struct {
		text  string
		held  []*Instance
		heard int64
	}
	var outcomes []outcome
	for _, step := range steps {
		var out outcome
		if step == "read" {
			held, err := ctx.denotedSubsetObjects(oneSymbol(t, idx, "test::source"))
			var cyclic *cyclicBindingError
			switch {
			case errors.Is(err, errBindingConflict):
				out.text = "conflict"
			case errors.As(err, &cyclic):
				out.text = "cyclic"
			case err != nil:
				t.Fatalf("read source: %v", err)
			}
			out.held = held
		} else {
			made, err := ctx.Instantiate(oneSymbol(t, idx, "test::"+step))
			if err != nil {
				t.Fatalf("make %s: %v", step, err)
			}
			switch err := startFailure(ctx, made); {
			case err == nil:
				out.text = "started"
			case errors.Is(err, errUnroutableSend):
				out.text = "unroutable"
			case errors.Is(err, errBindingConflict):
				out.text = "conflict"
			default:
				out.text = "failed"
			}
		}
		system, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::system"))
		if err != nil {
			t.Fatalf("read system: %v", err)
		}
		out.heard = heardBy(t, ctx, system, "m")
		outcomes = append(outcomes, out)
	}
	// Each object is named by the order the reads met it, the chain's end at last among them.
	names := make(map[*Instance]string)
	name := func(held []*Instance) string {
		out := make([]string, len(held))
		for i, inst := range held {
			if names[inst] == "" {
				names[inst] = string(rune('a' + len(names)))
			}
			out[i] = names[inst]
		}
		return "[" + strings.Join(out, " ") + "]"
	}
	row := make([]string, len(outcomes), len(outcomes)+1)
	for i, out := range outcomes {
		if out.text == "" {
			out.text = name(out.held)
		}
		row[i] = fmt.Sprintf("%s %s %d", steps[i], out.text, out.heard)
	}
	end, _, err := ctx.chainEnd(oneSymbol(t, idx, "test::source").OwnerScope, []string{"relay", "sender"}, nil)
	if err != nil {
		t.Fatalf("read relay.sender: %v", err)
	}
	row = append(row, "relay.sender "+name(end))
	return strings.Join(row, ", ")
}

// Whatever a chain-bound sending reference is bound with, and in whichever order the bindings
// are declared and the steps run, a read and a send agree on what the reference holds.
func TestRuntimeRobustnessSendViaNamespaceBindingStates(t *testing.T) {
	states := namespaceBindingStates()
	for name, state := range states {
		for order, steps := range namespaceBindingOrders {
			want, ok := state.rows[order]
			if !ok {
				continue
			}
			declared := map[string]string{"chain_first": "bind source = relay.sender; " + state.member}
			if state.member != "" {
				declared["member_first"] = state.member + " bind source = relay.sender;"
			}
			for declaration, bindings := range declared {
				t.Run(name+"/"+order+"/"+declaration, func(t *testing.T) {
					pins := ""
					if state.pins != "" {
						pins = "then assign sender := " + state.pins + "; "
					}
					src := namespaceChainSwapHead + `part def Pilot { port outp : ~Wire; }
		part def Relay { ref part sender : Operator [0..1]` + state.sender + `;
			perform action pin { first start; ` + pins + `then action w accept Swap; then assign sender := other; then done; } }
		part relay : Relay;
		ref part source : Operator [0..1]` + state.source + `; ` + bindings + ` }`
					if got := namespaceBindingRow(t, src, steps); got != want {
						t.Errorf("row is\n  %s\nwant\n  %s", got, want)
					}
				})
			}
		}
	}
}

// namespaceBindingStates is the binding states and the row each order of steps gives: per step,
// what a read of source holds or how the made object's send went, then what system has heard.
func namespaceBindingStates() map[string]namespaceBindingState {
	return map[string]namespaceBindingState{
		"unvalued": {
			pins: "operator",
			rows: map[string]string{
				"read_first":               "read [a] 1, read [a] 1, operator unroutable 1, read [a] 1, relay.sender [a]",
				"relay_first":              "relay started 1, operator unroutable 1, read [a] 1, relay.sender [a]",
				"send_first":               "operator unroutable 0, read [a] 0, operator unroutable 0, relay.sender [a]",
				"read_then_reassigned":     "read [a] 1, trigger started 2, other unroutable 2, read [a] 2, relay.sender [b]",
				"send_then_reassigned":     "operator unroutable 0, trigger started 1, other unroutable 1, read [a] 1, relay.sender [a]",
				"reassigned_then_read":     "relay started 1, trigger started 2, read [a] 2, other unroutable 2, relay.sender [b]",
				"failed_read_then_relay":   "read [a] 1, relay started 1, read [a] 1, relay.sender [a]",
				"failed_read_then_trigger": "read [a] 1, trigger started 2, read [a] 2, read [a] 2, relay.sender [b]",
			},
		},
		"an_optional_part": {
			member: `part twin : Operator [0..1]; bind source = twin;`,
			pins:   "operator",
			rows: map[string]string{
				"read_first":               "read [a] 1, read [a] 1, operator unroutable 1, read [a] 1, relay.sender [a]",
				"relay_first":              "relay started 1, operator unroutable 1, read [a] 1, relay.sender [a]",
				"send_first":               "operator unroutable 0, read [a] 0, operator unroutable 0, relay.sender [a]",
				"read_then_reassigned":     "read [a] 1, trigger started 2, other unroutable 2, read [a] 2, relay.sender [b]",
				"send_then_reassigned":     "operator unroutable 0, trigger started 1, other unroutable 1, read [a] 1, relay.sender [a]",
				"reassigned_then_read":     "relay started 1, trigger started 2, read [a] 2, other unroutable 2, relay.sender [b]",
				"failed_read_then_relay":   "read [a] 1, relay started 1, read [a] 1, relay.sender [a]",
				"failed_read_then_trigger": "read [a] 1, trigger started 2, read [a] 2, read [a] 2, relay.sender [b]",
			},
		},
		"an_optional_reference": {
			member: `ref part twin : Operator [0..1]; bind source = twin;`,
			pins:   "operator",
			rows: map[string]string{
				"read_first":               "read [a] 1, read [a] 1, operator unroutable 1, read [a] 1, relay.sender [a]",
				"relay_first":              "relay started 1, operator unroutable 1, read [a] 1, relay.sender [a]",
				"send_first":               "operator unroutable 0, read [a] 0, operator unroutable 0, relay.sender [a]",
				"read_then_reassigned":     "read [a] 1, trigger started 2, other unroutable 2, read [a] 2, relay.sender [b]",
				"send_then_reassigned":     "operator unroutable 0, trigger started 1, other unroutable 1, read [a] 1, relay.sender [a]",
				"reassigned_then_read":     "relay started 1, trigger started 2, read [a] 2, other unroutable 2, relay.sender [b]",
				"failed_read_then_relay":   "read [a] 1, relay started 1, read [a] 1, relay.sender [a]",
				"failed_read_then_trigger": "read [a] 1, trigger started 2, read [a] 2, read [a] 2, relay.sender [b]",
			},
		},
		"a_constructed_part_the_relay_assigns": {
			member: `part twin : Operator [0..1] = new Operator(); bind source = twin;`,
			pins:   "twin",
			rows: map[string]string{
				"read_first":               "read [a] 0, read [a] 0, operator unroutable 0, read [a] 0, relay.sender [a]",
				"relay_first":              "relay conflict 0, operator unroutable 0, read conflict 0, relay.sender []",
				"send_first":               "operator unroutable 0, read [a] 0, operator unroutable 0, relay.sender [a]",
				"read_then_reassigned":     "read [a] 0, trigger started 0, other unroutable 0, read [a] 0, relay.sender [b]",
				"send_then_reassigned":     "operator unroutable 0, trigger started 0, other unroutable 0, read conflict 0, relay.sender []",
				"reassigned_then_read":     "relay conflict 0, trigger started 0, read conflict 0, other unroutable 0, relay.sender []",
				"failed_read_then_relay":   "read [a] 0, relay started 0, read [a] 0, relay.sender [a]",
				"failed_read_then_trigger": "read [a] 0, trigger started 0, read [a] 0, read [a] 0, relay.sender [b]",
			},
		},
		"a_constructed_part_the_chain_is_valued_by": {
			member: `part twin : Operator [0..1] = new Operator(); bind source = twin;`,
			sender: ` = twin`,
			pins:   "twin",
			rows: map[string]string{
				"read_first":               "read [a] 1, read [a] 1, operator unroutable 1, read [a] 1, relay.sender [a]",
				"relay_first":              "relay started 1, operator unroutable 1, read [a] 1, relay.sender [a]",
				"send_first":               "operator unroutable 0, read [a] 1, operator unroutable 1, relay.sender [a]",
				"read_then_reassigned":     "read [a] 1, trigger started 1, other unroutable 1, read [a] 1, relay.sender [b]",
				"send_then_reassigned":     "operator unroutable 0, trigger started 1, other unroutable 1, read [a] 1, relay.sender [b]",
				"reassigned_then_read":     "relay started 1, trigger started 1, read [a] 1, other unroutable 1, relay.sender [b]",
				"failed_read_then_relay":   "read [a] 1, relay started 1, read [a] 1, relay.sender [a]",
				"failed_read_then_trigger": "read [a] 1, trigger started 1, read [a] 1, read [a] 1, relay.sender [b]",
			},
		},
		"a_constructed_part_apart_from_the_chain": {
			member: `part twin : Operator [0..1] = new Operator(); bind source = twin;`,
			pins:   "operator",
			rows: map[string]string{
				"read_first":               "read conflict 0, read conflict 0, operator conflict 0, read conflict 0, relay.sender [a]",
				"relay_first":              "relay started 0, operator conflict 0, read conflict 0, relay.sender [a]",
				"send_first":               "operator unroutable 0, read conflict 0, operator conflict 0, relay.sender [a]",
				"read_then_reassigned":     "read conflict 0, trigger started 0, other conflict 0, read conflict 0, relay.sender [a]",
				"send_then_reassigned":     "operator unroutable 0, trigger started 0, other conflict 0, read conflict 0, relay.sender [a]",
				"reassigned_then_read":     "relay started 0, trigger started 0, read conflict 0, other conflict 0, relay.sender [a]",
				"failed_read_then_relay":   "read conflict 0, relay started 0, read conflict 0, relay.sender [a]",
				"failed_read_then_trigger": "read conflict 0, trigger started 0, read conflict 0, read conflict 0, relay.sender [a]",
			},
		},
		"a_part_of_another_type": {
			member: `part twin : Pilot [0..1]; bind source = twin;`,
			pins:   "operator",
			rows: map[string]string{
				"read_first":               "read conflict 0, read conflict 0, operator conflict 0, read conflict 0, relay.sender [a]",
				"relay_first":              "relay started 0, operator conflict 0, read conflict 0, relay.sender [a]",
				"send_first":               "operator unroutable 0, read conflict 0, operator conflict 0, relay.sender [a]",
				"read_then_reassigned":     "read conflict 0, trigger started 0, other conflict 0, read conflict 0, relay.sender [a]",
				"send_then_reassigned":     "operator unroutable 0, trigger started 0, other conflict 0, read conflict 0, relay.sender [a]",
				"reassigned_then_read":     "relay started 0, trigger started 0, read conflict 0, other conflict 0, relay.sender [a]",
				"failed_read_then_relay":   "read conflict 0, relay started 0, read conflict 0, relay.sender [a]",
				"failed_read_then_trigger": "read conflict 0, trigger started 0, read conflict 0, read conflict 0, relay.sender [a]",
			},
		},
		"a_reference_of_another_type": {
			member: `ref part twin : Pilot [0..1]; bind source = twin;`,
			pins:   "operator",
			rows: map[string]string{
				"read_first":               "read conflict 0, read conflict 0, operator conflict 0, read conflict 0, relay.sender [a]",
				"relay_first":              "relay started 0, operator conflict 0, read conflict 0, relay.sender [a]",
				"send_first":               "operator unroutable 0, read conflict 0, operator conflict 0, relay.sender [a]",
				"read_then_reassigned":     "read conflict 0, trigger started 0, other conflict 0, read conflict 0, relay.sender [a]",
				"send_then_reassigned":     "operator unroutable 0, trigger started 0, other conflict 0, read conflict 0, relay.sender [a]",
				"reassigned_then_read":     "relay started 0, trigger started 0, read conflict 0, other conflict 0, relay.sender [a]",
				"failed_read_then_relay":   "read conflict 0, relay started 0, read conflict 0, relay.sender [a]",
				"failed_read_then_trigger": "read conflict 0, trigger started 0, read conflict 0, read conflict 0, relay.sender [a]",
			},
		},
		"valued_by_the_chain_too": {
			pins:   "operator",
			source: ` = relay.sender`,
			rows: map[string]string{
				"read_first":               "read [a] 1, read [a] 1, operator unroutable 1, read [a] 1, relay.sender [a]",
				"relay_first":              "relay started 1, operator unroutable 1, read [a] 1, relay.sender [a]",
				"send_first":               "operator unroutable 0, read [a] 0, operator unroutable 0, relay.sender [a]",
				"read_then_reassigned":     "read [a] 1, trigger started 2, other unroutable 2, read [a] 2, relay.sender [b]",
				"send_then_reassigned":     "operator unroutable 0, trigger started 1, other unroutable 1, read [a] 1, relay.sender [a]",
				"reassigned_then_read":     "relay started 1, trigger started 2, read [a] 2, other unroutable 2, relay.sender [b]",
				"failed_read_then_relay":   "read [a] 1, relay started 1, read [a] 1, relay.sender [a]",
				"failed_read_then_trigger": "read [a] 1, trigger started 2, read [a] 2, read [a] 2, relay.sender [b]",
			},
		},
		"a_chain_end_with_a_default": {
			sender: ` default = operator`,
			rows: map[string]string{
				"read_first":               "read [a] 1, read [a] 1, operator started 2, read [a] 2, relay.sender [a]",
				"relay_first":              "relay started 0, operator started 1, read [a] 1, relay.sender [a]",
				"send_first":               "operator started 1, read [a] 1, operator started 2, relay.sender [a]",
				"read_then_reassigned":     "read [a] 1, trigger started 2, other unroutable 2, read [a] 2, relay.sender [b]",
				"send_then_reassigned":     "operator started 1, trigger started 2, other unroutable 2, read [a] 2, relay.sender [b]",
				"reassigned_then_read":     "relay started 0, trigger started 1, read [a] 1, other unroutable 1, relay.sender [a]",
				"failed_read_then_relay":   "read [a] 1, relay started 1, read [a] 1, relay.sender []",
				"failed_read_then_trigger": "read [a] 1, trigger started 2, read [a] 2, read [a] 2, relay.sender [b]",
			},
		},
	}
}
