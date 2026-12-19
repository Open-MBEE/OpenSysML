package runtime

import (
	"errors"
	"strings"
	"testing"
)

// namespaceConnectionHead declares two parts at package level: a sender with a port
// the performed action sends through, and a receiver whose machine counts what arrives.
const namespaceConnectionHead = `
	package test {
		private import ScalarValues::*;
		item def Ping;
		port def Wire { in item request : Ping; }
		part system {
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
		part operator {
			port outp : ~Wire;
			perform action go {
				first start;
				then action p send new Ping() via outp;
				then done;
			}
		}
`

// A `send … via p` of a part declared in a package routes over the connections that package
// declares at its own level, as over those a type declares; with none it stays unroutable.
func TestRuntimeRobustnessSendViaNamespaceConnection(t *testing.T) {
	t.Run("a_package_level_interface_delivers_the_send", func(t *testing.T) {
		src := namespaceConnectionHead + `
		interface link connect operator.outp to system.inp;
	}`
		file := parseAndBuild(t, src)
		idx, _, ctx := buildRuntime(t, "<test>", file)
		if _, err := instantiateReporting(ctx, oneSymbol(t, idx, "test::operator")); err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		ids := ctx.occurrences[oneSymbol(t, idx, "test::system")]
		if len(ids) != 1 {
			t.Fatalf("occurrences[system] = %v, want the receiver the connection reaches", ids)
		}
		system, ok := ctx.Instance(ids[0])
		if !ok {
			t.Fatalf("system object #%d not found", ids[0])
		}
		if got := heardBy(t, ctx, system, "m"); got != 1 {
			t.Fatalf("system.m.heard = %d, want 1: the send did not arrive", got)
		}
	})

	t.Run("a_receiving_end_that_is_a_collection_delivers_to_every_member", func(t *testing.T) {
		src := strings.Replace(namespaceConnectionHead, "part system {", "part systems [2] {", 1) + `
		interface link connect operator.outp to systems.inp;
	}`
		file := parseAndBuild(t, src)
		idx, _, ctx := buildRuntime(t, "<test>", file)
		if _, err := instantiateReporting(ctx, oneSymbol(t, idx, "test::operator")); err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		ids := ctx.occurrences[oneSymbol(t, idx, "test::systems")]
		if len(ids) != 2 {
			t.Fatalf("occurrences[systems] = %v, want the two receivers the connection reaches", ids)
		}
		for i, id := range ids {
			system, ok := ctx.Instance(id)
			if !ok {
				t.Fatalf("systems object #%d not found", id)
			}
			if got := heardBy(t, ctx, system, "m"); got != 1 {
				t.Errorf("systems#%d.m.heard = %d, want 1: the send did not arrive", i+1, got)
			}
		}
	})

	// A reference nothing supplies holds no object, whatever its bound: none is made to receive.
	for name, bound := range map[string]string{"one": "", "two": " [2]", "up_to_two": " [0..2]"} {
		t.Run("a_reference_nothing_supplies_receives_nothing/"+name, func(t *testing.T) {
			src := strings.Replace(namespaceConnectionHead, "part system {", "part def Receiver {", 1) + `
		ref part systems : Receiver` + bound + `;
		interface link connect operator.outp to systems.inp;
	}`
			_, _, err := instantiateInSource(t, src, "test::operator")
			if !errors.Is(err, errUnroutableSend) {
				t.Fatalf("err = %v, want errUnroutableSend: no object stands for an unsupplied reference", err)
			}
		})
	}

	t.Run("a_reference_collection_a_part_subsets_delivers_to_that_part", func(t *testing.T) {
		src := strings.Replace(namespaceConnectionHead, "part system {", "part def Receiver {", 1) + `
		ref part systems : Receiver [0..2];
		part system : Receiver [1] :> systems;
		interface link connect operator.outp to systems.inp;
	}`
		file := parseAndBuild(t, src)
		idx, _, ctx := buildRuntime(t, "<test>", file)
		if _, err := instantiateReporting(ctx, oneSymbol(t, idx, "test::operator")); err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		ids := ctx.occurrences[oneSymbol(t, idx, "test::system")]
		if len(ids) != 1 {
			t.Fatalf("occurrences[system] = %v, want the part that subsets the reference", ids)
		}
		system, ok := ctx.Instance(ids[0])
		if !ok {
			t.Fatalf("system object #%d not found", ids[0])
		}
		if got := heardBy(t, ctx, system, "m"); got != 1 {
			t.Fatalf("system.m.heard = %d, want 1: the send did not arrive", got)
		}
	})

	// A reference holds what subsets it and no more: no object is made to fill its lower bound,
	// so the shortfall is the multiplicity violation the same declarations are inside a part.
	t.Run("a_reference_collection_short_of_its_bound_gains_no_receiver", func(t *testing.T) {
		src := strings.Replace(namespaceConnectionHead, "part system {", "part def Receiver {", 1) + `
		ref part systems : Receiver [2];
		part system : Receiver [1] :> systems;
		interface link connect operator.outp to systems.inp;
	}`
		file := parseAndBuild(t, src)
		idx, _, ctx := buildRuntime(t, "<test>", file)
		_, err := instantiateReporting(ctx, oneSymbol(t, idx, "test::operator"))
		if !errors.Is(err, ErrMultiplicityViolation) {
			t.Fatalf("err = %v, want ErrMultiplicityViolation: one part supplies a reference of two", err)
		}
		receiver := oneSymbol(t, idx, "test::Receiver")
		for _, inst := range ctx.instances {
			if inst.Type == oneSymbol(t, idx, "test::systems") || inst.Type == receiver {
				t.Errorf("object #%d of %s was made for the reference's lower bound", inst.ID, SymbolText(inst.Type))
			}
		}
	})

	// A reference nothing supplies contributes no object to the reference it subsets.
	t.Run("a_reference_an_unsupplied_reference_subsets_receives_nothing", func(t *testing.T) {
		src := strings.Replace(namespaceConnectionHead, "part system {", "part def Receiver {", 1) + `
		ref part systems : Receiver [0..1];
		ref part system : Receiver [1] :> systems;
		interface link connect operator.outp to systems.inp;
	}`
		_, _, err := instantiateInSource(t, src, "test::operator")
		if !errors.Is(err, errUnroutableSend) {
			t.Fatalf("err = %v, want errUnroutableSend: no object stands for an unsupplied reference", err)
		}
	})

	t.Run("without_a_connection_the_send_is_unroutable", func(t *testing.T) {
		src := namespaceConnectionHead + `
	}`
		_, _, err := instantiateInSource(t, src, "test::operator")
		if !errors.Is(err, errUnroutableSend) {
			t.Fatalf("err = %v, want errUnroutableSend", err)
		}
	})
}

// Of the connections a package-level `variation interface` offers, only the selected variant's
// routes a send (SysML v2 §7.20), as for those a type declares; with no selection none does.
func TestRuntimeRobustnessSendViaNamespaceVariantConnection(t *testing.T) {
	src := namespaceConnectionHead + `
	part other {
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
	variation interface link {
		variant interface direct connect operator.outp to system.inp;
		variant interface indirect connect operator.outp to other.inp;
	}
}`
	// heard instantiates the sender under a selection and answers how many pings each receiver counted,
	// 0 for a receiver the send did not reach.
	heard := func(t *testing.T, selected string) (system, other int64, err error) {
		t.Helper()
		idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, src))
		if selected != "" {
			ctx.selectVariant(variantSelection{variation: oneSymbol(t, idx, "test::link")}, selected)
		}
		if _, err := instantiateReporting(ctx, oneSymbol(t, idx, "test::operator")); err != nil {
			return 0, 0, err
		}
		count := func(fqn string) int64 {
			var n int64
			for _, id := range ctx.occurrences[oneSymbol(t, idx, fqn)] {
				obj, ok := ctx.Instance(id)
				if !ok {
					t.Fatalf("%s object #%d not found", fqn, id)
				}
				n += heardBy(t, ctx, obj, "m")
			}
			return n
		}
		return count("test::system"), count("test::other"), nil
	}

	t.Run("no_selection_routes_no_variant", func(t *testing.T) {
		if _, _, err := heard(t, ""); !errors.Is(err, errUnroutableSend) {
			t.Fatalf("err = %v, want errUnroutableSend", err)
		}
	})
	for _, tt := range []struct {
		selected      string
		system, other int64
	}{
		{"direct", 1, 0},
		{"indirect", 0, 1},
	} {
		t.Run("selected_"+tt.selected, func(t *testing.T) {
			system, other, err := heard(t, tt.selected)
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			if system != tt.system || other != tt.other {
				t.Fatalf("system heard %d and other heard %d, want %d and %d", system, other, tt.system, tt.other)
			}
		})
	}
}
