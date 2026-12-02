package runtime

import (
	"errors"
	"strings"
	"testing"
)

// A chain led by a reference ends at what the object the reference holds gives the feature.
func TestRuntimeRobustnessSendViaNamespaceChainLedByReference(t *testing.T) {
	file := parseAndBuild(t, namespaceEndpointHead+`
		part system : Receiver; part operator : Operator; part other : Operator;
		part def Relay { ref part sender : Operator default = other; }
		part actual : Relay { ref part redefines sender = operator; }
		ref part relay : Relay = actual;
		ref part source : Operator; bind source = relay.sender;
		interface link connect source.outp to system.inp; }`)
	idx, _, ctx := buildRuntime(t, "<test>", file)
	if _, err := instantiateReporting(ctx, oneSymbol(t, idx, "test::operator")); err != nil {
		t.Fatalf("instantiate operator: %v", err)
	}
	system, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::system"))
	if err != nil {
		t.Fatalf("read system: %v", err)
	}
	if got := heardBy(t, ctx, system, "m"); got != 1 {
		t.Errorf("system heard %d, want 1", got)
	}
}

// A chain through a reference a behavior assigned carries the send of the part it now reaches.
func TestRuntimeRobustnessSendViaNamespaceChainReassigned(t *testing.T) {
	head, _, _ := strings.Cut(namespaceEndpointHead, "part def Operator")
	head += `item def Go;
		part def Operator {
			port outp : ~Wire;
			perform action go {
				first start;
				then action w accept Go;
				then action p send new Ping() via outp;
				then done;
			}
		}
		part system : Receiver; part operator : Operator; part other : Operator;
		`
	for name, body := range map[string]string{
		"its_last_feature": `part def Relay { ref part sender : Operator = other;
			perform action swap {
				first start;
				then assign sender := operator;
				then action tell send new Go() to operator;
				then done;
			} }
		part relay : Relay;
		ref part source : Operator; bind source = relay.sender;`,
		"a_feature_on_the_way": `part def Relay { ref part sender : Operator [0..1]; }
		part early : Relay { ref part redefines sender = other; }
		part late : Relay { ref part redefines sender = operator; }
		part def Hub { ref part relay : Relay = early;
			perform action swap {
				first start;
				then assign relay := late;
				then action tell send new Go() to operator;
				then done;
			} }
		part relay : Hub;
		ref part source : Operator; bind source = relay.relay.sender;`,
	} {
		t.Run(name, func(t *testing.T) {
			file := parseAndBuild(t, head+body+`
		interface link connect source.outp to system.inp; }`)
			idx, _, ctx := buildRuntime(t, "<test>", file)
			if _, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::relay")); err != nil {
				t.Fatalf("instantiate relay: %v", err)
			}
			for _, b := range ctx.objectBehaviors {
				if b.Err != nil {
					t.Fatalf("behavior of object #%d: %v", b.Object.ID, b.Err)
				}
			}
			system, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::system"))
			if err != nil {
				t.Fatalf("read system: %v", err)
			}
			if got := heardBy(t, ctx, system, "m"); got != 1 {
				t.Errorf("system heard %d, want 1", got)
			}
		})
	}
}

// A reference a behavior assigned an object holds that object alone: a later object made of
// the same usage is not joined by the reference's connection.
func TestRuntimeRobustnessSendViaNamespaceChainAssignedPins(t *testing.T) {
	file := parseAndBuild(t, namespaceEndpointHead+`
		part system : Receiver; part operator : Operator;
		part def Relay { ref part sender : Operator [0..1];
			perform action pin { first start; then assign sender := operator; then done; } }
		part relay : Relay;
		ref part source : Operator [0..1]; bind source = relay.sender;
		interface link connect source.outp to system.inp; }`)
	idx, _, ctx := buildRuntime(t, "<test>", file)
	if _, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::relay")); err != nil {
		t.Fatalf("instantiate relay: %v", err)
	}
	made, err := ctx.Instantiate(oneSymbol(t, idx, "test::operator"))
	if err != nil {
		t.Fatalf("Instantiate(operator): %v", err)
	}
	if err := startFailure(ctx, made); !errors.Is(err, errUnroutableSend) {
		t.Errorf("the replacement's send: %v, want errUnroutableSend", err)
	}
}
