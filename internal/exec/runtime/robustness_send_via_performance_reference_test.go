package runtime

import (
	"errors"
	"strings"
	"testing"
)

// TestRuntimeRobustnessSendViaPerformanceReference: `send … via owner.ctl` through a reference of
// the definition performed leaves the bound object's port; unbound, it fails naming the reference.
func TestRuntimeRobustnessSendViaPerformanceReference(t *testing.T) {
	t.Run("bound_reference_routes_over_the_referenced_parts_connection", testSendViaBoundPerformanceReference)
	t.Run("delayed_send_routes_the_same", testDelayedSendViaBoundPerformanceReference)
	t.Run("reference_bound_to_another_part_leaves_that_parts_port", testSendViaPerformanceReferenceToAnotherPart)
	t.Run("unbound_reference_is_named", testSendViaUnboundPerformanceReference)
	t.Run("unbound_reference_is_named_when_delayed", testDelayedSendViaUnboundPerformanceReference)
	t.Run("reference_holding_several_objects_is_refused_with_its_value", testSendViaPerformanceReferenceHoldingSeveral)
	t.Run("accept_via_a_reference_holding_no_object_hears_nothing", testAcceptViaPerformanceReferenceHoldingNone)
	t.Run("inherited_connector_end_is_not_taken_by_a_same_named_reference", testInheritedConnectorEndKeepsItsOwnFeature)
	t.Run("inline_state_usage_still_delivers", testSendViaInlineStatePortStillDelivers)
	t.Run("ref_port_bound_at_the_exhibit_still_delivers", testSendViaBoundRefPortStillDelivers)
}

// performanceReferenceModel is a unit whose machine, written by machine and exhibited by
// exhibit, sends a command the receiver beside it counts over the connection on `u.ctl`.
func performanceReferenceModel(machine, exhibit string) string {
	return `package test {
		private import ScalarValues::*;
		item def Cmd;
		port def Cp { out item cmd : Cmd; }
		part def Unit {
			port ctl : Cp;
			` + machine + `
			` + exhibit + `
		}
		part def Receiver {
			port inp : ~Cp;
			exhibit state n {
				attribute heard : Integer = 0;
				entry; then waiting;
				state waiting;
				transition first waiting accept Cmd via inp
					do assign heard := heard + 1
					then waiting;
			}
		}
		part sys {
			part u : Unit;
			part r : Receiver;
			connect u.ctl to r.inp;
		}
	}`
}

const (
	referenceMachine = `state def Machine {
				ref part owner : Unit;
				entry; then idle;
				state idle;
				transition first idle do send new Cmd() via owner.ctl then sent;
				state sent;
			}`
	delayedReferenceMachine = `state def Machine {
				ref part owner : Unit;
				entry; then idle;
				state idle;
				transition first idle accept after 1 [SI::s] do send new Cmd() via owner.ctl then sent;
				state sent;
			}`
	boundToThis = `exhibit state m : Machine { ref part redefines owner = this; }`
)

// performanceReferenceRun instantiates test::sys of src and answers the run and its receiver.
func performanceReferenceRun(t *testing.T, src string) (*Context, *Instance, error) {
	t.Helper()
	ctx, sys, err := instantiateWithLibraries(t, src, "test::sys")
	if sys == nil {
		t.Fatalf("instantiate sys: %v", err)
	}
	fv, readErr := sys.GetFeatureValue(ctx, "r")
	if readErr != nil {
		t.Fatalf("read r: %v", readErr)
	}
	receiver, ok := ctx.Instance(soleElement(fv.HeldValue()).Instance)
	if !ok {
		t.Fatal("sys holds no receiver")
	}
	return ctx, receiver, err
}

func testSendViaBoundPerformanceReference(t *testing.T) {
	ctx, receiver, err := performanceReferenceRun(t, performanceReferenceModel(referenceMachine, boundToThis))
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	if got := heardBy(t, ctx, receiver, "n"); got != 1 {
		t.Fatalf("n.heard = %d, want 1: the send via owner.ctl crosses the connection on u.ctl", got)
	}
}

func testDelayedSendViaBoundPerformanceReference(t *testing.T) {
	ctx, receiver, err := performanceReferenceRun(t, performanceReferenceModel(delayedReferenceMachine, boundToThis))
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	if got := heardBy(t, ctx, receiver, "n"); got != 0 {
		t.Fatalf("n.heard = %d before the delay, want 0", got)
	}
	if _, err := ctx.Advance(2); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if got := heardBy(t, ctx, receiver, "n"); got != 1 {
		t.Fatalf("n.heard = %d after the delay, want 1", got)
	}
}

// testSendViaPerformanceReferenceToAnotherPart: the reference decides the port, not the
// performer: a machine of the unconnected unit whose `owner` is the connected one delivers.
func testSendViaPerformanceReferenceToAnotherPart(t *testing.T) {
	src := `package test {
		private import ScalarValues::*;
		item def Cmd;
		port def Cp { out item cmd : Cmd; }
		part def Unit { port ctl : Cp; }
		state def Machine {
			ref part owner : Unit;
			entry; then idle;
			state idle;
			transition first idle do send new Cmd() via owner.ctl then sent;
			state sent;
		}
		part def Driver {
			ref part target : Unit;
			exhibit state m : Machine { ref part redefines owner = target; }
		}
		part def Receiver {
			port inp : ~Cp;
			exhibit state n {
				attribute heard : Integer = 0;
				entry; then waiting;
				state waiting;
				transition first waiting accept Cmd via inp
					do assign heard := heard + 1
					then waiting;
			}
		}
		part sys {
			part u : Unit;
			part r : Receiver;
			part d : Driver { ref part redefines target = u; }
			connect u.ctl to r.inp;
		}
	}`
	ctx, receiver, err := performanceReferenceRun(t, src)
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	if got := heardBy(t, ctx, receiver, "n"); got != 1 {
		t.Fatalf("n.heard = %d, want 1", got)
	}
}

func testSendViaUnboundPerformanceReference(t *testing.T) {
	_, _, err := performanceReferenceRun(t, performanceReferenceModel(referenceMachine, `exhibit state m : Machine;`))
	checkUnboundPerformanceReference(t, err)
}

func testDelayedSendViaUnboundPerformanceReference(t *testing.T) {
	ctx, _, err := performanceReferenceRun(t, performanceReferenceModel(delayedReferenceMachine, `exhibit state m : Machine;`))
	if err != nil {
		t.Fatalf("instantiate: %v, want the failure when the delay elapses", err)
	}
	_, err = ctx.Advance(2)
	checkUnboundPerformanceReference(t, err)
}

func checkUnboundPerformanceReference(t *testing.T, err error) {
	t.Helper()
	var unbound *unboundViaReferenceError
	if !errors.As(err, &unbound) || !errors.Is(err, errUninitializedFeatureValue) {
		t.Fatalf("err = %v, want an unboundViaReferenceError wrapping errUninitializedFeatureValue", err)
	}
	if errors.Is(err, errUnroutableSend) {
		t.Errorf("err = %v, want no routing failure", err)
	}
	if unbound.Name != "owner" || unbound.Path != "owner.ctl" {
		t.Errorf("unbound = %+v, want reference owner leading owner.ctl", unbound)
	}
	if !strings.Contains(err.Error(), `reference "owner"`) {
		t.Errorf("err = %v, want it to name the reference", err)
	}
}

func testSendViaInlineStatePortStillDelivers(t *testing.T) {
	src := performanceReferenceModel("", `exhibit state m {
				entry; then idle;
				state idle;
				transition first idle do send new Cmd() via ctl then sent;
				state sent;
			}`)
	ctx, receiver, err := performanceReferenceRun(t, src)
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	if got := heardBy(t, ctx, receiver, "n"); got != 1 {
		t.Fatalf("n.heard = %d, want 1", got)
	}
}

func testSendViaBoundRefPortStillDelivers(t *testing.T) {
	src := performanceReferenceModel(`state def Machine {
				ref port cmdPort : Cp;
				entry; then idle;
				state idle;
				transition first idle do send new Cmd() via cmdPort then sent;
				state sent;
			}`, `exhibit state m : Machine { ref port redefines cmdPort = ctl; }`)
	ctx, receiver, err := performanceReferenceRun(t, src)
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	if got := heardBy(t, ctx, receiver, "n"); got != 1 {
		t.Fatalf("n.heard = %d, want 1", got)
	}
}

// testSendViaPerformanceReferenceHoldingSeveral: a reference holding two objects names no one
// port; the refusal shows what the reference holds.
func testSendViaPerformanceReferenceHoldingSeveral(t *testing.T) {
	src := performanceReferenceModel(`part a : Sub;
			part b : Sub;
			part def Sub { port ctl : Cp; }
			state def Machine {
				ref part owner : Sub[*];
				entry; then idle;
				state idle;
				transition first idle do send new Cmd() via owner.ctl then sent;
				state sent;
			}`, `exhibit state m : Machine { ref part redefines owner = (a, b); }`)
	_, _, err := performanceReferenceRun(t, src)
	var refused *sendTargetValueError
	if !errors.As(err, &refused) {
		t.Fatalf("err = %v, want a sendTargetValueError", err)
	}
	if refused.Name != "owner" || strings.Count(refused.Value, "instance") != 2 {
		t.Errorf("refused = %+v, want the two objects owner holds", refused)
	}
}

// acceptReferenceModel is a receiver with the members written by receiver beside a unit, in a
// sys with the members written by sys, which sends the receiver a command.
func acceptReferenceModel(receiver, sys string) string {
	return `package test {
		private import ScalarValues::*;
		item def Cmd;
		port def Cp { out item cmd : Cmd; }
		part def Unit { port ctl : Cp; }
		part def Receiver {
			port inp : ~Cp;
			` + receiver + `
		}
		part sys {
			part u : Unit;
			part r : Receiver;
			` + sys + `
		}
	}`
}

// acceptingMachine is a machine that accepts a command via the port of a unit its reference
// src, declared with multiplicity, never holds.
func acceptingMachine(multiplicity string) string {
	return `state def N {
				ref part src : Unit` + multiplicity + `;
				attribute heard : Integer = 0;
				entry; then waiting;
				state waiting;
				transition first waiting accept Cmd via src.ctl
					do assign heard := heard + 1
					then waiting;
			}
			exhibit state n : N;`
}

const acceptingAction = `action def Listen {
				ref part src : Unit;
				accept c : Cmd via src.ctl;
			}
			perform action listen : Listen;`

func testAcceptViaPerformanceReferenceHoldingNone(t *testing.T) {
	cases := []struct {
		name, receiver, sys string
		machine             bool
	}{
		{"unbound, sent to the receiver", acceptingMachine(""), `perform action tell { send new Cmd() to r; }`, true},
		{"unbound, sent to self", acceptingMachine("") + `
			perform action tell { send new Cmd() to self; }`, ``, true},
		{"unbound, sent over a connection", acceptingMachine(""), `connect u.ctl to r.inp;
			perform action tell { send new Cmd() via u.ctl; }`, true},
		{"unbound, accepted by an action", acceptingAction, `perform action tell { send new Cmd() to r; }`, false},
		{"optional and empty", acceptingMachine("[0..1]"), `perform action tell { send new Cmd() to r; }`, true},
	}
	for _, tc := range cases {
		ctx, receiver, err := performanceReferenceRun(t, acceptReferenceModel(tc.receiver, tc.sys))
		if err != nil {
			t.Errorf("%s: instantiate: %v, want the command to stop no run", tc.name, err)
			continue
		}
		if !tc.machine {
			continue
		}
		if got := heardBy(t, ctx, receiver, "n"); got != 0 {
			t.Errorf("%s: n.heard = %d, want 0: no port is named", tc.name, got)
		}
	}
}

// shadowedSinkModel is a machine Sub whose own reference sink, bound to the receiver r, shares
// its name with the part sink the connector inherited from Base ends at.
const shadowedSinkModel = `package test {
		private import ScalarValues::*;
		item def Cmd;
		port def Cp { out item cmd : Cmd; }
		part def Unit { port ctl : Cp; }
		part def Receiver {
			port inp : ~Cp;
			exhibit state n {
				attribute heard : Integer = 0;
				entry; then waiting;
				state waiting;
				transition first waiting accept Cmd via inp
					do assign heard := heard + 1
					then waiting;
			}
		}
		state def Base {
			in ref u : Unit;
			part sink : Receiver;
			connect u.ctl to sink.inp;
			entry; then idle;
			state idle;
			state sent;
		}
		state def Sub :> Base {
			ref part sink : Receiver;
			transition first idle do send new Cmd() via u.ctl then sent;
		}
		part sys {
			part unit : Unit;
			part r : Receiver;
			exhibit state m : Sub {
				in ref u = unit;
				ref part redefines sink = r;
			}
		}
	}`

func testInheritedConnectorEndKeepsItsOwnFeature(t *testing.T) {
	ctx, receiver, err := performanceReferenceRun(t, shadowedSinkModel)
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	if got := heardBy(t, ctx, receiver, "n"); got != 0 {
		t.Fatalf("r.n.heard = %d, want 0: Base's connector ends at Base's sink, not at the reference Sub names alike", got)
	}
}
