package runtime

import (
	"errors"
	"strings"
	"testing"
)

// TestRuntimeRobustnessSendOptionalConnection: a send through a port only an empty optional
// connection usage names fails as a typed error naming the port; never delivered or dropped.
func TestRuntimeRobustnessSendOptionalConnection(t *testing.T) {
	t.Run("unbound_optional_connection_is_unroutable", testUnboundOptionalConnectionIsUnroutable)
	t.Run("optional_connection_with_a_subsetter_routes", testOptionalConnectionWithASubsetterRoutes)
	t.Run("optional_connection_bound_to_a_required_one_holds_it", testOptionalConnectionBoundToARequiredOneHoldsIt)
	t.Run("send_reads_no_connection_off_its_port", testSendReadsNoConnectionOffItsPort)
	t.Run("bound_optional_connection_keeps_its_subsetter", testBoundOptionalConnectionKeepsItsSubsetter)
	t.Run("bound_optional_connection_with_an_empty_subsetter_holds_the_required_one", testBoundOptionalConnectionWithAnEmptySubsetter)
	t.Run("bound_optional_connection_keeps_an_indirect_subsetter", testBoundOptionalConnectionKeepsAnIndirectSubsetter)
}

const optionalConnectionHead = `
	package test {
		item def Ping;
		port def Wire { in item request : Ping; }
		part def Box {
			part system {
				port inp : Wire;
			}
			part operator {
				port outp : ~Wire;
				perform action go {
					first start;
					then action p send new Ping() via outp;
					then done;
				}
			}
			interface link [0..*] connect operator.outp to system.inp;
`

// testUnboundOptionalConnectionIsUnroutable: `[0..*]` with nothing binding it holds no connector.
func testUnboundOptionalConnectionIsUnroutable(t *testing.T) {
	_, _, err := instantiateInSource(t, optionalConnectionHead+"}\n}", "test::Box")
	if !errors.Is(err, errUnroutableSend) {
		t.Fatalf("err = %v, want errUnroutableSend", err)
	}
	if !strings.Contains(err.Error(), `"outp"`) {
		t.Errorf("err = %v, want it to name the port", err)
	}
}

// testOptionalConnectionWithASubsetterRoutes: a subsetting connection makes the same usage present.
func testOptionalConnectionWithASubsetterRoutes(t *testing.T) {
	src := optionalConnectionHead + `
			interface wired :> link connect operator.outp to system.inp;
		}
	}`
	if _, _, err := instantiateInSource(t, src, "test::Box"); err != nil {
		t.Fatalf("instantiate: %v", err)
	}
}

// testOptionalConnectionBoundToARequiredOneHoldsIt: neither end of the binding reads empty,
// whichever is read first, and the send routes.
func testOptionalConnectionBoundToARequiredOneHoldsIt(t *testing.T) {
	src := optionalConnectionHead + `
			interface real connect operator.outp to system.inp;
			bind link = real;
		}
	}`
	for _, order := range [][]string{{"link", "real"}, {"real", "link"}} {
		ctx, inst, err := instantiateInSource(t, src, "test::Box")
		if err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		for _, name := range order {
			fv, err := inst.GetFeatureValue(ctx, name)
			if err != nil {
				t.Fatalf("read %s first of %v: %v", name, order, err)
			}
			if n := ElementCount(fv.HeldValue()); n != 1 {
				t.Errorf("read order %v: %s holds %d connectors, want 1", order, name, n)
			}
		}
	}
}

// testSendReadsNoConnectionOffItsPort: routing a send derives only the optional connections
// joining its port, so a bound pair elsewhere makes no connector for it.
func testSendReadsNoConnectionOffItsPort(t *testing.T) {
	src := optionalConnectionHead + `
			part a { port p : ~Wire; }
			part b { port q : Wire; }
			interface spare [0..*] connect a.p to b.q;
			interface fixed connect a.p to b.q;
			bind spare = fixed;
			interface wired :> link connect operator.outp to system.inp;
		}
	}`
	_, inst, err := instantiateInSource(t, src, "test::Box")
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	for _, name := range []string{"spare", "fixed"} {
		if inst.FeatureValues[name].Materialized {
			t.Errorf("%s was read by a send over another port", name)
		}
	}
}

// testBoundOptionalConnectionKeepsItsSubsetter: the connector of a required subsetter is the
// one the optional connection and its bound counterpart hold, in every read order.
func testBoundOptionalConnectionKeepsItsSubsetter(t *testing.T) {
	src := optionalConnectionHead + `
			interface wired :> link connect operator.outp to system.inp;
			interface real connect operator.outp to system.inp;
			bind link = real;
		}
	}`
	for _, order := range [][]string{
		{"link", "real", "wired"}, {"real", "link", "wired"}, {"wired", "link", "real"}, {"wired", "real", "link"},
	} {
		ctx, inst, err := instantiateInSource(t, src, "test::Box")
		if err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		held := map[string]string{}
		for _, name := range order {
			fv, err := inst.GetFeatureValue(ctx, name)
			if err != nil {
				t.Fatalf("read order %v: %s: %v", order, name, err)
			}
			elems := elementsOf(fv.HeldValue())
			if len(elems) != 1 {
				t.Fatalf("read order %v: %s holds %d connectors, want 1", order, name, len(elems))
			}
			held[name] = FormatValue(elems[0])
		}
		if held["wired"] != held["link"] || held["real"] != held["link"] {
			t.Errorf("read order %v: link = %s, real = %s, wired = %s, want one connector", order, held["link"], held["real"], held["wired"])
		}
	}
}

// testBoundOptionalConnectionWithAnEmptySubsetter: a subsetter that may hold none gives the
// optional connection nothing, so the binding still identifies it with the required connector.
func testBoundOptionalConnectionWithAnEmptySubsetter(t *testing.T) {
	src := optionalConnectionHead + `
			interface wired [0..1] :> link connect operator.outp to system.inp;
			interface real connect operator.outp to system.inp;
			bind link = real;
		}
	}`
	for _, order := range [][]string{{"link", "real"}, {"real", "link"}, {"wired", "link", "real"}} {
		ctx, inst, err := instantiateInSource(t, src, "test::Box")
		if err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		for _, name := range order {
			fv, err := inst.GetFeatureValue(ctx, name)
			if err != nil {
				t.Fatalf("read order %v: %s: %v", order, name, err)
			}
			if n := ElementCount(fv.HeldValue()); name != "wired" && n != 1 {
				t.Errorf("read order %v: %s holds %d connectors, want 1", order, name, n)
			}
		}
	}
}

// testBoundOptionalConnectionKeepsAnIndirectSubsetter: a required connection subsetting the
// optional one through another optional one still gives it its connector.
func testBoundOptionalConnectionKeepsAnIndirectSubsetter(t *testing.T) {
	src := optionalConnectionHead + `
			interface mid [0..1] :> link connect operator.outp to system.inp;
			interface wired :> mid connect operator.outp to system.inp;
			interface real connect operator.outp to system.inp;
			bind link = real;
		}
	}`
	for _, order := range [][]string{
		{"link", "real", "mid", "wired"},
		{"real", "link", "mid", "wired"},
		{"wired", "mid", "link", "real"},
		{"mid", "link", "real", "wired"},
	} {
		ctx, inst, err := instantiateInSource(t, src, "test::Box")
		if err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		held := map[string]string{}
		for _, name := range order {
			fv, err := inst.GetFeatureValue(ctx, name)
			if err != nil {
				t.Fatalf("read order %v: %s: %v", order, name, err)
			}
			elems := elementsOf(fv.HeldValue())
			if len(elems) != 1 {
				t.Fatalf("read order %v: %s holds %d connectors, want 1", order, name, len(elems))
			}
			held[name] = FormatValue(elems[0])
		}
		for _, name := range []string{"real", "mid", "wired"} {
			if held[name] != held["link"] {
				t.Errorf("read order %v: link = %s, %s = %s, want one connector", order, held["link"], name, held[name])
			}
		}
	}
}
