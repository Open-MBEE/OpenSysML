package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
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

// namespaceChainSwapHead is the looping receiver with two operators and a trigger that has
// test::relay run the behavior it accepts Swap in.
var namespaceChainSwapHead = strings.Replace(namespaceEndpointHead, "then counted;", "then waiting;", 1) + `
		item def Swap;
		part system : Receiver; part operator : Operator; part other : Operator;
		part def Trigger { perform action fire { first start; then action tell send new Swap() to relay; then done; } }
		part trigger : Trigger;
		interface link connect source.outp to system.inp;
`

// namespaceChainSteps instantiates each named usage of src in turn, or reads test::source, and
// checks what test::system has heard after it and whether that object's send was unroutable.
func namespaceChainSteps(t *testing.T, src string, steps []supplyStep) (*symbols.Index, *Context) {
	t.Helper()
	idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, src))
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
	return idx, ctx
}

// A chain ending at a reference valued by a sibling follows an assignment to that sibling,
// whether or not the bound reference was read before it.
func TestRuntimeRobustnessSendViaNamespaceChainSiblingAssigned(t *testing.T) {
	relay := `part def Relay {
			ref part target : Operator [0..1] default = operator;
			ref part sender : Operator [0..1] = target;
			perform action swap { first start; then action w accept Swap; then assign target := other; then done; } }
		part relay : Relay;
		`
	for form, source := range map[string]string{
		"bound":  `ref part source : Operator [0..1]; bind source = relay.sender;`,
		"valued": `ref part source : Operator [0..1] = relay.sender;`,
	} {
		for order, steps := range map[string][]supplyStep{
			"assigned_first": {{"trigger", 1, false}},
			"read_first":     {{"operator", 1, false}, {"trigger", 2, false}},
		} {
			t.Run(form+"/"+order, func(t *testing.T) {
				namespaceChainSteps(t, namespaceChainSwapHead+relay+source+" }", steps)
			})
		}
	}
}

// A chain through a reference a behavior assigned after the bound reference was read ends at
// the sender the newly held part gives; the part held before no longer supplies one.
func TestRuntimeRobustnessSendViaNamespaceChainReassignedAfterRead(t *testing.T) {
	hub := `part def Relay { ref part sender : Operator [0..1]; }
		part early : Relay { ref part redefines sender = other; }
		part late : Relay { ref part redefines sender = operator; }
		part def Hub { ref part relay : Relay = early;
			perform action swap { first start; then assign relay := late; then done; } }
		part hub : Hub;
		`
	steps := []supplyStep{{"other", 1, false}, {"hub", 1, false}, {"operator", 2, false}, {"other", 2, true}}
	for form, source := range map[string]string{
		"bound":  `ref part source : Operator [0..1]; bind source = hub.relay.sender;`,
		"valued": `ref part source : Operator [0..1] = hub.relay.sender;`,
	} {
		t.Run(form, func(t *testing.T) {
			namespaceChainSteps(t, namespaceChainSwapHead+hub+source+" }", steps)
		})
	}
}

// A reference valued by one sender and bound to a chain a behavior assigned another has two
// supplies that disagree: the assigned sender's send fails with the conflict and reaches nothing.
func TestRuntimeRobustnessSendViaNamespaceChainConflictingBindings(t *testing.T) {
	idx, ctx := namespaceChainSteps(t, namespaceChainSwapHead+`
		part def Relay { ref part sender : Operator [0..1] = operator;
			perform action swap { first start; then action w accept Swap; then assign sender := other; then done; } }
		part relay : Relay;
		ref part source : Operator [0..1] = operator; bind source = relay.sender; }`,
		[]supplyStep{{"operator", 1, false}, {"trigger", 1, false}})
	other, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::other"))
	if err != nil {
		t.Fatalf("read other: %v", err)
	}
	if err := startFailure(ctx, other); !errors.Is(err, errBindingConflict) {
		t.Errorf("the assigned sender's send: %v, want errBindingConflict", err)
	}
}

// A reference valued by and bound to one chain, written with and without its package, has one
// supply: the sender a behavior assigned to the chain's end is delivered, with no conflict.
func TestRuntimeRobustnessSendViaNamespaceChainQualified(t *testing.T) {
	relay := `part def Relay { ref part sender : Operator [0..1] = operator;
			perform action swap { first start; then action w accept Swap; then assign sender := other; then done; } }
		part relay : Relay;
		`
	for form, source := range map[string]string{
		"valued qualified, bound plain": `ref part source : Operator [0..1] = test::relay.sender; bind source = relay.sender;`,
		"valued qualified":              `ref part source : Operator [0..1] = test::relay.sender;`,
	} {
		t.Run(form, func(t *testing.T) {
			namespaceChainSteps(t, namespaceChainSwapHead+relay+source+" }",
				[]supplyStep{{"operator", 1, false}, {"trigger", 2, false}})
		})
	}
}

// A send over another connection starts no sender: the part a reassigned chain now ends at
// stays dormant until it is made, and its own send is then delivered.
func TestRuntimeRobustnessSendViaNamespaceChainReassignedDormant(t *testing.T) {
	hub := `part spare : Receiver; part third : Operator;
		part def Relay { ref part sender : Operator [0..1]; }
		part early : Relay { ref part redefines sender = other; }
		part late : Relay { ref part redefines sender = third; }
		part def Hub { ref part relay : Relay = early;
			perform action swap { first start; then assign relay := late; then done; } }
		part hub : Hub;
		interface side connect operator.outp to spare.inp;
		`
	steps := []supplyStep{{"other", 1, false}, {"hub", 1, false}, {"operator", 1, false}, {"third", 2, false}}
	for form, source := range map[string]string{
		"bound":  `ref part source : Operator [0..1]; bind source = hub.relay.sender;`,
		"valued": `ref part source : Operator [0..1] = hub.relay.sender;`,
	} {
		t.Run(form, func(t *testing.T) {
			idx, ctx := namespaceChainSteps(t, namespaceChainSwapHead+hub+source+" }", steps)
			spare, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::spare"))
			if err != nil {
				t.Fatalf("read spare: %v", err)
			}
			if got := heardBy(t, ctx, spare, "m"); got != 1 {
				t.Errorf("spare heard %d, want 1", got)
			}
		})
	}
}

// A send over another connection starts no part to learn what an unvalued reference holds:
// the relay whose behavior would assign the chain's end stays dormant, and so does its sender.
func TestRuntimeRobustnessSendViaNamespaceChainUnvaluedDormant(t *testing.T) {
	idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, namespaceEndpointHead+`
		part system : Receiver; part spare : Receiver; part operator : Operator; part lone : Operator;
		part def Relay { ref part sender : Operator [0..1];
			perform action pin { first start; then assign sender := operator; then done; } }
		part relay : Relay;
		ref part source : Operator [0..1]; bind source = relay.sender;
		interface link connect source.outp to system.inp;
		interface side connect lone.outp to spare.inp; }`))
	made, err := ctx.Instantiate(oneSymbol(t, idx, "test::lone"))
	if err != nil {
		t.Fatalf("Instantiate(lone): %v", err)
	}
	if err := startFailure(ctx, made); err != nil {
		t.Errorf("the unrelated send: %v", err)
	}
	for _, name := range []string{"relay", "operator"} {
		if started := ctx.occurrences[oneSymbol(t, idx, "test::"+name)]; len(started) != 0 {
			t.Errorf("the unrelated send started %s: objects %v", name, started)
		}
	}
	for name, want := range map[string]int64{"spare": 1, "system": 0} {
		receiver, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::"+name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if got := heardBy(t, ctx, receiver, "m"); got != want {
			t.Errorf("%s heard %d, want %d", name, got, want)
		}
	}
}

// A reference valued by a chain written with its package joins each object made of the usage
// the chain ends at, as one valued by the plain chain does, read first or not.
func TestRuntimeRobustnessSendViaNamespaceChainQualifiedValue(t *testing.T) {
	src := namespaceChainSwapHead + `
		part def Relay { ref part sender : Operator [0..1] = operator; }
		part relay : Relay;
		ref part source : Operator [0..1] = test::relay.sender; }`
	for order, steps := range map[string][]supplyStep{
		"instantiated": {{"operator", 1, false}, {"operator", 2, false}, {"operator", 3, false}},
		"read first":   {{"read", 1, false}, {"operator", 2, false}, {"operator", 3, false}},
	} {
		t.Run(order, func(t *testing.T) { namespaceChainSteps(t, src, steps) })
	}
}

// A sending reference that must hold one object and holds none carries no send: the send of
// an object its chain may end at fails on the shortfall, delivers nothing and starts no part.
func TestRuntimeRobustnessSendViaNamespaceChainUnvaluedShort(t *testing.T) {
	idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, namespaceEndpointHead+`
		part system : Receiver; part spare : Receiver; part operator : Operator;
		part def Relay { ref part sender : Operator; }
		part relay : Relay;
		ref part source : Operator; bind source = relay.sender;
		interface direct connect operator.outp to system.inp;
		interface relayed connect source.outp to spare.inp; }`))
	made, err := ctx.Instantiate(oneSymbol(t, idx, "test::operator"))
	if err != nil {
		t.Fatalf("Instantiate(operator): %v", err)
	}
	if err := startFailure(ctx, made); !errors.Is(err, ErrMultiplicityViolation) {
		t.Errorf("the send: %v, want ErrMultiplicityViolation: source holds no object", err)
	}
	if started := ctx.occurrences[oneSymbol(t, idx, "test::relay")]; len(started) != 0 {
		t.Errorf("the send started relay: objects %v", started)
	}
	for _, name := range []string{"system", "spare"} {
		receiver, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::"+name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if got := heardBy(t, ctx, receiver, "m"); got != 0 {
			t.Errorf("%s heard %d, want 0", name, got)
		}
	}
}

// A reassigned chain is followed through a reference on the way that was not read yet, to
// the sender the part it names holds.
func TestRuntimeRobustnessSendViaNamespaceChainReassignedThroughUnread(t *testing.T) {
	hub := `part third : Operator;
		part def Relay { ref part sender : Operator [0..1]; }
		part early : Relay { ref part redefines sender = other; }
		part late : Relay { ref part redefines sender = third; }
		part def Mid { ref part relay : Relay default = early; }
		part near : Mid; part far : Mid { ref part redefines relay = late; }
		part def Hub { ref part mid : Mid = near;
			perform action swap { first start; then assign mid := far; then done; } }
		part hub : Hub;
		`
	steps := []supplyStep{{"other", 1, false}, {"hub", 1, false}, {"third", 2, false}}
	for form, source := range map[string]string{
		"bound":  `ref part source : Operator [0..1]; bind source = hub.mid.relay.sender;`,
		"valued": `ref part source : Operator [0..1] = hub.mid.relay.sender;`,
	} {
		t.Run(form, func(t *testing.T) { namespaceChainSteps(t, namespaceChainSwapHead+hub+source+" }", steps) })
	}
}

// A chain ending at a reference that reference-subsets a valued sibling carries the send of the part
// the sibling names, before anything read the reference.
func TestRuntimeRobustnessSendViaNamespaceChainSubsetsSibling(t *testing.T) {
	relay := `part def Relay { ref part target : Operator [0..1] = operator; ref part sender : Operator [0..1] ::> target; }
		part relay : Relay;
		`
	for form, source := range map[string]string{
		"bound":  `ref part source : Operator [0..1]; bind source = relay.sender;`,
		"valued": `ref part source : Operator [0..1] = relay.sender;`,
	} {
		t.Run(form, func(t *testing.T) {
			namespaceChainSteps(t, namespaceChainSwapHead+relay+source+" }",
				[]supplyStep{{"operator", 1, false}, {"other", 1, true}})
		})
	}
}

// A sending reference short of its bound whose type excludes the sender blocks nothing: the
// send over the sender's own connection is delivered.
func TestRuntimeRobustnessSendViaNamespaceChainUnvaluedShortOtherType(t *testing.T) {
	idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, namespaceEndpointHead+`
		part def Pilot { port outp : ~Wire; }
		part system : Receiver; part spare : Receiver; part operator : Operator;
		part def Relay { ref part sender : Pilot; }
		part relay : Relay;
		ref part source : Pilot; bind source = relay.sender;
		interface direct connect operator.outp to system.inp;
		interface relayed connect source.outp to spare.inp; }`))
	made, err := ctx.Instantiate(oneSymbol(t, idx, "test::operator"))
	if err != nil {
		t.Fatalf("Instantiate(operator): %v", err)
	}
	if err := startFailure(ctx, made); err != nil {
		t.Errorf("the send: %v", err)
	}
	for name, want := range map[string]int64{"system": 1, "spare": 0} {
		receiver, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::"+name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if got := heardBy(t, ctx, receiver, "m"); got != want {
			t.Errorf("%s heard %d, want %d", name, got, want)
		}
	}
}

// A chain ending at a reference that reference-subsets a sibling follows an assignment to
// that sibling, whether or not the bound reference was read before it.
func TestRuntimeRobustnessSendViaNamespaceChainReferencedSiblingAssigned(t *testing.T) {
	relay := `part def Relay {
			ref part target : Operator [0..1] default = operator;
			ref part sender : Operator [0..1] ::> target;
			perform action swap { first start; then action w accept Swap; then assign target := other; then done; } }
		part relay : Relay;
		`
	for form, source := range map[string]string{
		"bound":  `ref part source : Operator [0..1]; bind source = relay.sender;`,
		"valued": `ref part source : Operator [0..1] = relay.sender;`,
	} {
		for order, steps := range map[string][]supplyStep{
			"assigned_first": {{"trigger", 1, false}},
			"read_first":     {{"operator", 1, false}, {"trigger", 2, false}},
		} {
			t.Run(form+"/"+order, func(t *testing.T) {
				namespaceChainSteps(t, namespaceChainSwapHead+relay+source+" }", steps)
			})
		}
	}
}

// A sending reference short of its bound whose narrower type the sender may be held under
// still carries no send: the violation is reported and nothing is delivered.
func TestRuntimeRobustnessSendViaNamespaceChainUnvaluedShortNarrowerType(t *testing.T) {
	idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, namespaceEndpointHead+`
		part def Lead :> Operator;
		part system : Receiver; part spare : Receiver; part operator : Operator;
		part def Relay { ref part sender : Lead; }
		part relay : Relay;
		ref part source : Lead; bind source = relay.sender;
		interface direct connect operator.outp to system.inp;
		interface relayed connect source.outp to spare.inp; }`))
	made, err := ctx.Instantiate(oneSymbol(t, idx, "test::operator"))
	if err != nil {
		t.Fatalf("Instantiate(operator): %v", err)
	}
	if err := startFailure(ctx, made); !errors.Is(err, ErrMultiplicityViolation) {
		t.Errorf("the send: %v, want a multiplicity violation", err)
	}
	for _, name := range []string{"system", "spare"} {
		receiver, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::"+name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if got := heardBy(t, ctx, receiver, "m"); got != 0 {
			t.Errorf("%s heard %d, want 0", name, got)
		}
	}
}

// A reference read first holds the object the relay it starts assigns at the chain's end,
// the one whose send is routed through it.
func TestRuntimeRobustnessSendViaNamespaceChainAssignedByStartRead(t *testing.T) {
	relay := `part def Relay { ref part sender : Operator [0..1];
			perform action pin { first start; then assign sender := operator; then done; } }
		part relay : Relay;
		`
	for form, source := range map[string]string{
		"bound":  `ref part source : Operator [0..1]; bind source = relay.sender;`,
		"valued": `ref part source : Operator [0..1] = relay.sender;`,
	} {
		t.Run(form, func(t *testing.T) {
			idx, ctx := namespaceChainSteps(t, namespaceChainSwapHead+relay+source+" }", []supplyStep{{"read", 1, false}})
			for n := range 2 {
				held, err := ctx.denotedSubsetObjects(oneSymbol(t, idx, "test::source"))
				if err != nil {
					t.Fatalf("read %d of source: %v", n+1, err)
				}
				relay, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::relay"))
				if err != nil {
					t.Fatalf("read relay: %v", err)
				}
				sender := heldObjects(relay.FeatureValues["sender"].HeldValue())
				if len(held) != 1 || len(sender) != 1 || held[0].ID != sender[0] {
					t.Errorf("read %d: source holds %d object(s), relay.sender %v: want the same one", n+1, len(held), sender)
				}
			}
		})
	}
}

// namespaceChainHeard checks what system has counted.
func namespaceChainHeard(t *testing.T, idx *symbols.Index, ctx *Context, want int64) {
	t.Helper()
	system, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::system"))
	if err != nil {
		t.Fatalf("read system: %v", err)
	}
	if got := heardBy(t, ctx, system, "m"); got != want {
		t.Errorf("system heard %d, want %d", got, want)
	}
}

// A part bound with the reference holds the assigned chain end too and its send is carried; a
// member that cannot hold it fails every read of the class, binds none, and carries no send.
func TestRuntimeRobustnessSendViaNamespaceChainAssignedByStartReadShared(t *testing.T) {
	relay := `part def Relay { ref part sender : Operator [0..1];
			perform action pin { first start; then assign sender := operator; then done; } }
		part relay : Relay; part def Pilot { port outp : ~Wire; }
		ref part source : Operator [0..1]; bind source = relay.sender;
		`
	t.Run("a_part", func(t *testing.T) {
		idx, ctx := namespaceChainSteps(t, namespaceChainSwapHead+relay+`part twin : Operator [0..1]; bind source = twin; }`, nil)
		for _, name := range []string{"source", "twin", "source"} {
			held, err := ctx.denotedSubsetObjects(oneSymbol(t, idx, "test::"+name))
			if err != nil {
				t.Fatalf("read %s: %v", name, err)
			}
			operator, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::operator"))
			if err != nil {
				t.Fatalf("read operator: %v", err)
			}
			if len(held) != 1 || held[0] != operator {
				t.Errorf("%s holds %d object(s), want the operator alone", name, len(held))
			}
		}
		namespaceChainHeard(t, idx, ctx, 1)
	})
	t.Run("a_member_of_another_type", func(t *testing.T) {
		idx, ctx := namespaceChainSteps(t, namespaceChainSwapHead+relay+`ref part pilot : Pilot [0..1]; bind source = pilot; }`, nil)
		for _, name := range []string{"source", "pilot", "source"} {
			if _, err := ctx.denotedSubsetObjects(oneSymbol(t, idx, "test::"+name)); !errors.Is(err, errBindingConflict) {
				t.Errorf("read %s: %v, want a binding conflict", name, err)
			}
		}
		namespaceChainHeard(t, idx, ctx, 0)
	})
	t.Run("a_part_of_another_type", func(t *testing.T) {
		idx, ctx := namespaceChainSteps(t, namespaceChainSwapHead+relay+`part pilot : Pilot [0..1]; bind source = pilot; }`, nil)
		if _, err := ctx.denotedSubsetObjects(oneSymbol(t, idx, "test::source")); !errors.Is(err, errBindingConflict) {
			t.Errorf("read source: %v, want a binding conflict", err)
		}
		namespaceChainHeard(t, idx, ctx, 0)
	})
	t.Run("the_reference_valued_by_the_chain_too", func(t *testing.T) {
		src := strings.Replace(namespaceChainSwapHead+relay+`}`, "ref part source : Operator [0..1];", "ref part source : Operator [0..1] = relay.sender;", 1)
		idx, ctx := namespaceChainSteps(t, src, nil)
		for range 2 {
			held, err := ctx.denotedSubsetObjects(oneSymbol(t, idx, "test::source"))
			if err != nil {
				t.Fatalf("read source: %v", err)
			}
			operator, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::operator"))
			if err != nil {
				t.Fatalf("read operator: %v", err)
			}
			if len(held) != 1 || held[0] != operator {
				t.Errorf("source holds %d object(s), want the operator alone", len(held))
			}
		}
		namespaceChainHeard(t, idx, ctx, 1)
	})
	for name, value := range map[string]string{"a_constructed_part": "", "a_constructed_part_the_chain_defaults_to": " = twin"} {
		t.Run(name, func(t *testing.T) {
			idx, ctx := namespaceChainSteps(t, namespaceChainSwapHead+`part def Relay { ref part sender : Operator [0..1]`+value+`;
			perform action pin { first start; then assign sender := twin; then done; } }
		part relay : Relay; ref part source : Operator [0..1];
		part twin : Operator [0..1] = new Operator(); bind source = twin; bind source = relay.sender; }`, nil)
			var first *Instance
			for _, name := range []string{"source", "twin", "source"} {
				held, err := ctx.denotedSubsetObjects(oneSymbol(t, idx, "test::"+name))
				if err != nil {
					t.Fatalf("read %s: %v", name, err)
				}
				if first == nil && len(held) == 1 {
					first = held[0]
				}
				if len(held) != 1 || held[0] != first {
					t.Errorf("%s holds %d object(s), want the one constructed part", name, len(held))
				}
			}
		})
	}
}
