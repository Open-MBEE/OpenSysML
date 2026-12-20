package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// namespaceEndpointHead declares the receiver and sender definitions the endpoint cases use.
const namespaceEndpointHead = `
	package test {
		private import ScalarValues::*;
		item def Ping;
		port def Wire { in item request : Ping; }
		part def Receiver {
			port inp : Wire;
			exhibit state m {
				attribute heard : Integer = 0;
				entry; then waiting;
				state waiting;
				state counted;
				transition first waiting accept Ping via inp
					do assign heard := heard + 1
					then counted;
			}
		}
		part def Operator {
			port outp : ~Wire;
			perform action go {
				first start;
				then action p send new Ping() via outp;
				then done;
			}
		}
`

// A package's connection joins the usages its ends name however they are spelled: qualified,
// aliased, imported, in another package, or through a reference holding the usage's object.
func TestRuntimeRobustnessSendViaNamespaceEndpoint(t *testing.T) {
	cases := []struct {
		name, body, sender string
		receivers          int
	}{
		{"a_qualified_end", `part system : Receiver; part operator : Operator;
		interface link connect test::operator.outp to test::system.inp; }`, "test::operator", 1},
		{"an_aliased_end", `part system : Receiver; part operator : Operator;
		alias sys for system;
		interface link connect operator.outp to sys.inp; }`, "test::operator", 1},
		{"an_imported_end", `package Other { part system : test::Receiver; }
		private import Other::*; part operator : Operator;
		interface link connect operator.outp to system.inp; }`, "test::operator", 1},
		{"a_reference_bound_by_value", `part system : Receiver; part operator : Operator;
		ref part destination : Receiver [1] = system;
		interface link connect operator.outp to destination.inp; }`, "test::operator", 1},
		{"a_reference_collection_bound_by_value", `part real : Receiver [2]; part operator : Operator;
		ref part systems : Receiver [2] = real;
		interface link connect operator.outp to systems.inp; }`, "test::operator", 2},
		{"a_sending_reference_bound_by_value", `part system : Receiver; part operator : Operator;
		ref part source : Operator = operator;
		interface link connect source.outp to system.inp; }`, "test::operator", 1},
		{"a_sending_collection_the_sender_subsets", `part system : Receiver;
		part operators : Operator [0..2]; part operator : Operator :> operators;
		interface link connect operators.outp to system.inp; }`, "test::operator", 1},
		{"a_sending_reference_valued_with_a_sequence", `part system : Receiver;
		part operator : Operator; part second : Operator;
		ref part sources : Operator [2] = (operator, second);
		interface link connect sources.outp to system.inp; }`, "test::operator", 1},
		{"a_sending_reference_bound_to_a_feature_chain", `part system : Receiver; part operator : Operator;
		part def Relay { ref part sender : Operator; }
		part relay : Relay { ref part redefines sender = operator; }
		ref part source : Operator; bind source = relay.sender;
		interface link connect source.outp to system.inp; }`, "test::operator", 1},
		{"a_sending_reference_bound_to_a_chain_ending_at_a_redefined_reference", `part system : Receiver;
		part operator : Operator; part other : Operator; part spare : Receiver;
		part def Relay { ref part sender : Operator default = other; }
		part relay : Relay { ref part redefines sender = operator; }
		ref part source : Operator; bind source = relay.sender;
		interface aside connect other.outp to spare.inp;
		interface link connect source.outp to system.inp; }`, "test::operator", 1},
		{"a_sending_reference_bound_to_a_chain_through_a_redefined_sibling", `part system : Receiver;
		part operator : Operator; part other : Operator; part spare : Receiver;
		part def Relay { ref part target : Operator default = other; ref part sender : Operator = target; }
		part relay : Relay { ref part redefines target = operator; }
		ref part source : Operator; bind source = relay.sender;
		interface aside connect other.outp to spare.inp;
		interface link connect source.outp to system.inp; }`, "test::operator", 1},
		{"ends_in_a_nested_package", `package Inner { part system : Receiver; part operator : Operator; }
		interface link connect Inner::operator.outp to Inner::system.inp; }`, "test::Inner::operator", 1},
		{"a_connection_in_a_nested_package", `part system : Receiver;
		package Inner { part operator : Operator;
			interface link connect operator.outp to system.inp; } }`, "test::Inner::operator", 1},
		{"ends_in_sibling_packages", `package A { part system : Receiver; } package B { part operator : Operator; }
		package W { interface link connect B::operator.outp to A::system.inp; } }`, "test::B::operator", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			file := parseAndBuild(t, namespaceEndpointHead+c.body)
			idx, _, ctx := buildRuntime(t, "<test>", file)
			if _, err := instantiateReporting(ctx, oneSymbol(t, idx, c.sender)); err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			receivers := 0
			for _, inst := range ctx.instances {
				if _, receives := inst.FeatureValues["m"]; !receives {
					continue
				}
				receivers++
				if got := heardBy(t, ctx, inst, "m"); got != 1 {
					t.Errorf("object #%d of %s heard %d, want 1", inst.ID, SymbolText(inst.Type), got)
				}
			}
			if receivers != c.receivers {
				t.Errorf("receivers = %d, want %d", receivers, c.receivers)
			}
		})
	}

	// A connection joins the usages it names, not same-named usages of another package.
	t.Run("another_packages_same_named_usages_are_not_joined", func(t *testing.T) {
		src := namespaceEndpointHead + `
		package A { part system : Receiver; part operator : Operator;
			interface link connect operator.outp to system.inp; }
		package B { part system : Receiver; part operator : Operator; } }`
		_, _, err := instantiateInSource(t, src, "test::B::operator")
		if !errors.Is(err, errUnroutableSend) {
			t.Fatalf("err = %v, want errUnroutableSend", err)
		}
	})

	// A connection led by a reference the sender does not supply is not asked for its objects.
	t.Run("an_unrelated_sending_reference_starts_no_part", func(t *testing.T) {
		file := parseAndBuild(t, namespaceEndpointHead+`
		part system : Receiver; part spare : Receiver;
		part operator : Operator; part other : Operator;
		ref part source : Operator = other;
		interface direct connect operator.outp to system.inp;
		interface relayed connect source.outp to spare.inp; }`)
		idx, _, ctx := buildRuntime(t, "<test>", file)
		if _, err := instantiateReporting(ctx, oneSymbol(t, idx, "test::operator")); err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		for _, name := range []string{"test::other", "test::spare"} {
			if ids := ctx.occurrences[oneSymbol(t, idx, name)]; len(ids) != 0 {
				t.Errorf("occurrences[%s] = %v, want none: the send does not concern it", name, ids)
			}
		}
	})

	// Nor is one whose value constructs an object, or that a binding joins to a feature chain
	// neither led by the sender nor ending at a feature it supplies.
	t.Run("an_unrelated_sending_reference_starts_no_object", func(t *testing.T) {
		for name, source := range map[string]string{
			"a_constructor_value": `ref part source : Operator = new Operator();`,
			"a_bound_feature_chain": `part def Relay { part sender : Operator; } part relay : Relay;
		ref part source : Operator; bind source = relay.sender;`,
			"a_chain_led_by_a_constructed_reference": `part def Relay { part sender : Operator; }
		ref part relay : Relay = new Relay();
		ref part source : Operator; bind source = relay.sender;`,
			"a_chain_value_ending_at_another_sender": `part other : Operator;
		part def Relay { ref part sender : Operator; } part relay : Relay { ref part redefines sender = other; }
		ref part source : Operator [0..1] = relay.sender;`,
			"a_chain_ending_at_a_reference_redefined_to_another_sender": `part other : Operator;
		part def Relay { ref part sender : Operator; } part relay : Relay { ref part redefines sender = other; }
		ref part source : Operator; bind source = relay.sender;`,
			"a_chain_through_a_sibling_redefined_to_another_sender": `part other : Operator;
		part def Relay { ref part target : Operator; ref part sender : Operator = target; }
		part relay : Relay { ref part redefines target = other; }
		ref part source : Operator; bind source = relay.sender;`,
		} {
			t.Run(name, func(t *testing.T) {
				file := parseAndBuild(t, namespaceEndpointHead+`
		part system : Receiver; part spare : Receiver; part operator : Operator;
		`+source+`
		interface direct connect operator.outp to system.inp;
		interface relayed connect source.outp to spare.inp; }`)
				idx, _, ctx := buildRuntime(t, "<test>", file)
				if _, err := instantiateReporting(ctx, oneSymbol(t, idx, "test::operator")); err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				if got := len(ctx.objectBehaviors); got != 2 {
					t.Errorf("behaviors started = %d, want the operator's and its receiver's alone", got)
				}
				if ids := ctx.occurrences[oneSymbol(t, idx, "test::spare")]; len(ids) != 0 {
					t.Errorf("occurrences[test::spare] = %v, want none: the send does not concern it", ids)
				}
			})
		}
	})

	// An object a reference's value constructs starts once the reference holds it, so its
	// send is routed over a connection led by that reference or by a usage it supplies.
	t.Run("a_constructed_object_sends_through_the_reference_holding_it", func(t *testing.T) {
		for name, body := range map[string]string{
			"its_own_reference": `ref part source : Operator = new Operator();
		interface link connect source.outp to system.inp; }`,
			"a_collection_it_subsets": `ref part sources : Operator [0..2];
		ref part source : Operator :> sources = new Operator();
		interface link connect sources.outp to system.inp; }`,
		} {
			t.Run(name, func(t *testing.T) {
				file := parseAndBuild(t, namespaceEndpointHead+"part system : Receiver;\n"+body)
				idx, _, ctx := buildRuntime(t, "<test>", file)
				held, err := ctx.denotedSubsetObjects(oneSymbol(t, idx, "test::source"))
				if err != nil || len(held) != 1 {
					t.Fatalf("read source = %v, %v, want the constructed object", held, err)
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
	})

	// A reference read first starts the sender its binding's chain reaches, whose send is
	// then routed while the reference is still taking that value.
	t.Run("a_reference_read_first_routes_its_senders_send", func(t *testing.T) {
		for name, source := range map[string]string{
			"bound_to_a_chain":  `ref part source : Operator [0..1]; bind source = relay.sender;`,
			"valued_by_a_chain": `ref part source : Operator [0..1] = relay.sender;`,
		} {
			t.Run(name, func(t *testing.T) {
				file := parseAndBuild(t, namespaceEndpointHead+`
		part system : Receiver; part operator : Operator;
		part def Relay { ref part target : Operator [0..1]; ref part sender : Operator [0..1] = target; }
		part relay : Relay { ref part redefines target = operator; }
		`+source+`
		interface link connect source.outp to system.inp; }`)
				idx, _, ctx := buildRuntime(t, "<test>", file)
				held, err := ctx.denotedSubsetObjects(oneSymbol(t, idx, "test::source"))
				if err != nil || len(held) != 1 {
					t.Fatalf("read source = %v, %v, want the operator", held, err)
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
	})

	// Each object made of the usage a reference is valued with sends over the reference's
	// connection, whether the reference was read before the first of them or after.
	t.Run("a_reference_joins_each_object_made_of_the_usage_it_names", func(t *testing.T) {
		counting := strings.Replace(namespaceEndpointHead, "then counted;", "then waiting;", 1)
		for name, body := range map[string]string{
			"bound_to_a_chain": `part def Relay { ref part target : Operator [0..1]; ref part sender : Operator [0..1] = target; }
		part relay : Relay { ref part redefines target = operator; }
		ref part source : Operator [0..1]; bind source = relay.sender;`,
			"valued_by_a_chain": `part def Relay { ref part target : Operator [0..1]; ref part sender : Operator [0..1] = target; }
		part relay : Relay { ref part redefines target = operator; }
		ref part source : Operator [0..1] = relay.sender;`,
			"valued_by_the_usage": `ref part source : Operator = operator;`,
		} {
			for _, readFirst := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/read_first_%t", name, readFirst), func(t *testing.T) {
					file := parseAndBuild(t, counting+`
		part system : Receiver; part operator : Operator;
		`+body+`
		interface link connect source.outp to system.inp; }`)
					idx, _, ctx := buildRuntime(t, "<test>", file)
					want := int64(0)
					if readFirst {
						if _, err := ctx.denotedSubsetObjects(oneSymbol(t, idx, "test::source")); err != nil {
							t.Fatalf("read source: %v", err)
						}
						want++
					}
					for range 2 {
						made, err := ctx.Instantiate(oneSymbol(t, idx, "test::operator"))
						if err != nil {
							t.Fatalf("Instantiate(operator): %v", err)
						}
						if err := startFailure(ctx, made); err != nil {
							t.Fatalf("the send of object #%d: %v", made.ID, err)
						}
						want++
						system, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::system"))
						if err != nil {
							t.Fatalf("read system: %v", err)
						}
						if got := heardBy(t, ctx, system, "m"); got != want {
							t.Errorf("system heard %d, want %d", got, want)
						}
					}
				})
			}
		}
	})

	// A collection read first starts the sender subsetting it, whose send is then routed
	// while the collection is still taking its members in.
	t.Run("a_collection_read_first_routes_its_subsetters_send", func(t *testing.T) {
		for _, connect := range []string{"operator.outp", "operators.outp"} {
			t.Run(connect, func(t *testing.T) {
				file := parseAndBuild(t, namespaceEndpointHead+`
		part system : Receiver;
		part operators : Operator [0..2]; part operator : Operator :> operators;
		interface link connect `+connect+` to system.inp; }`)
				idx, _, ctx := buildRuntime(t, "<test>", file)
				members, err := ctx.denotedSubsetObjects(oneSymbol(t, idx, "test::operators"))
				if err != nil || len(members) != 1 {
					t.Fatalf("read operators = %v, %v, want one member", members, err)
				}
				if err := startFailure(ctx, members[0]); err != nil {
					t.Fatalf("the member's send: %v", err)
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
	})

	// An object a read made for a reference nothing supplies is still no receiver.
	t.Run("a_read_unsupplied_reference_receives_nothing", func(t *testing.T) {
		file := parseAndBuild(t, namespaceEndpointHead+`
		part operator : Operator;
		ref part systems : Receiver [1];
		interface link connect operator.outp to systems.inp; }`)
		idx, _, ctx := buildRuntime(t, "<test>", file)
		if _, err := ctx.occurrenceOf(oneSymbol(t, idx, "test::systems")); err != nil {
			t.Fatalf("read systems: %v", err)
		}
		_, err := instantiateReporting(ctx, oneSymbol(t, idx, "test::operator"))
		if !errors.Is(err, errUnroutableSend) {
			t.Fatalf("err = %v, want errUnroutableSend", err)
		}
	})

	// A send over a package's connection brings its peer into being, which performs its own
	// behavior as the peer inside a part does; a part that sends nothing starts no peer.
	t.Run("a_send_starts_the_peer_it_reaches_as_inside_a_part", func(t *testing.T) {
		const sendingBack = `part back : Receiver {
			perform action reply { first start; then action p send new Ping() via inp; then done; }
		}`
		const link = `part operator : Operator; interface link connect operator.outp to back.inp;`
		for _, c := range []struct {
			name, body, target string
			heard              int64
		}{
			{"in_a_package", sendingBack + link + `}`, "test::back", 1},
			{"in_a_part", `part holder {` + sendingBack + link + `} }`, "test::holder", 1},
			{"in_a_package_sending_nothing", `part back : Receiver;` + link + `}`, "test::back", 0},
		} {
			t.Run(c.name, func(t *testing.T) {
				ctx, _, err := instantiateWithLibraries(t, namespaceEndpointHead+c.body, c.target)
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				var heard int64
				for _, inst := range ctx.instances {
					if inst.FeatureValues["m"] != nil {
						heard += heardBy(t, ctx, inst, "m")
					}
				}
				if heard != c.heard {
					t.Errorf("heard = %d, want %d: only the peer's own send is heard", heard, c.heard)
				}
			})
		}
	})

	// References subsetting each other are refused as the cycle they are, not walked forever.
	t.Run("references_subsetting_each_other_are_refused", func(t *testing.T) {
		src := namespaceEndpointHead + `
		part operator : Operator;
		ref part a : Receiver [0..1] :> b;
		ref part b : Receiver [0..1] :> a;
		interface link connect operator.outp to a.inp; }`
		_, _, err := instantiateInSource(t, src, "test::operator")
		if !errors.Is(err, ErrCyclicFeatureValue) {
			t.Fatalf("err = %v, want ErrCyclicFeatureValue", err)
		}
	})
}
