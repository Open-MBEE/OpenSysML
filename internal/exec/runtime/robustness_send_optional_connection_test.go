package runtime

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// TestRuntimeRobustnessSendOptionalConnection: a send through a port only an empty optional
// connection usage names fails as a typed error naming the port; never delivered or dropped.
func TestRuntimeRobustnessSendOptionalConnection(t *testing.T) {
	t.Parallel()
	t.Run("unbound_optional_connection_is_unroutable", testUnboundOptionalConnectionIsUnroutable)
	t.Run("optional_connection_with_a_subsetter_routes", testOptionalConnectionWithASubsetterRoutes)
	t.Run("optional_connection_bound_to_a_required_one_holds_it", testOptionalConnectionBoundToARequiredOneHoldsIt)
	t.Run("send_reads_no_connection_off_its_port", testSendReadsNoConnectionOffItsPort)
	t.Run("bound_optional_connection_keeps_its_subsetter", testBoundOptionalConnectionKeepsItsSubsetter)
	t.Run("bound_optional_connection_with_an_empty_subsetter_holds_the_required_one", testBoundOptionalConnectionWithAnEmptySubsetter)
	t.Run("bound_optional_connection_keeps_an_indirect_subsetter", testBoundOptionalConnectionKeepsAnIndirectSubsetter)
	t.Run("bound_optional_connection_subsetter_chains", testBoundOptionalConnectionSubsetterChains)
	t.Run("unbound_optional_behavior_connection_is_unroutable", testUnboundOptionalBehaviorConnectionIsUnroutable)
	t.Run("optional_behavior_connection_with_a_subsetter_routes", testOptionalBehaviorConnectionWithASubsetterRoutes)
	t.Run("selected_optional_variant_connection_routes", testSelectedOptionalVariantConnectionRoutes)
	t.Run("unselected_optional_variant_connection_is_unroutable", testUnselectedOptionalVariantConnectionIsUnroutable)
	t.Run("selected_required_variant_connection_routes", testSelectedRequiredVariantConnectionRoutes)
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
			interface wired [1] :> link connect operator.outp to system.inp;
			interface real [1] connect operator.outp to system.inp;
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
			interface real [1] connect operator.outp to system.inp;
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
			interface wired [1] :> mid connect operator.outp to system.inp;
			interface real [1] connect operator.outp to system.inp;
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

// Rule: a connection holds what the connections subsetting it hold, in every read order: one held to a single connector shares it with
// them, one stating no multiplicity adds theirs to its own; connections bound to each other are one feature, so each holds the other's.
func testBoundOptionalConnectionSubsetterChains(t *testing.T) {
	const ends = " connect operator.outp to system.inp;"
	chains := []struct {
		name, link string
		realMany   string
		subsetters []string
		in         string
		allEmpty   bool
		bound      bool
		connectors int
		box, tail  string
	}{
		{name: "required", subsetters: []string{"w :> link"}},
		{name: "required_many", subsetters: []string{"w [1..*] :> link"}},
		{name: "required_under_many", realMany: " [1..*]", subsetters: []string{"w :> link"}},
		{name: "required_under_optional", realMany: " [0..1]", subsetters: []string{"w :> link"}},
		{name: "required_under_both", subsetters: []string{"w :> link", "x :> real"}},
		{name: "required_under_both_optional", realMany: " [0..*]", subsetters: []string{"w :> link", "x :> real"}, connectors: 2},
		{name: "required_chain_under_both", subsetters: []string{"w :> link", "v :> w", "x :> real", "y :> x"}},
		{name: "optional", subsetters: []string{"a [0..1] :> link"}, allEmpty: true},
		{name: "optional_many", subsetters: []string{"a [0..*] :> link"}, allEmpty: true},
		{name: "optional_required", subsetters: []string{"a [0..1] :> link", "w :> a"}},
		{name: "optional_optional", subsetters: []string{"a [0..1] :> link", "b [0..1] :> a"}, allEmpty: true},
		{name: "required_optional", subsetters: []string{"w :> link", "a [0..1] :> w"}},
		{name: "required_required", subsetters: []string{"w :> link", "v :> w"}},
		{name: "required_required_required", subsetters: []string{"w :> link", "v :> w", "u :> v"}},
		{name: "required_optional_required", subsetters: []string{"w :> link", "a [0..1] :> w", "v :> a"}},
		{name: "two_required", subsetters: []string{"w :> link", "v :> link"}},
		{name: "two_required_under_many", realMany: " [0..*]", subsetters: []string{"w :> link", "v :> link"}, connectors: 2},
		{name: "two_required_under_a_required", subsetters: []string{"w :> link", "v :> w", "u :> w"}},
		{name: "optional_optional_required", subsetters: []string{"a [0..1] :> link", "b [0..1] :> a", "w :> b"}},
		{name: "optional_optional_optional", subsetters: []string{"a [0..1] :> link", "b [0..1] :> a", "c [0..1] :> b"}, allEmpty: true},
		{name: "two_optional", subsetters: []string{"a [0..1] :> link", "b [0..1] :> link"}, allEmpty: true},
		{name: "two_optional_one_over_required", subsetters: []string{"a [0..1] :> link", "b [0..1] :> link", "w :> b"}},
		{name: "diamond_required", subsetters: []string{"a [0..1] :> link", "b [0..1] :> link", "w :> a, b"}},
		{name: "diamond_optional", subsetters: []string{"a [0..1] :> link", "b [0..1] :> link", "c [0..1] :> a, b"}, allEmpty: true},
		{name: "single_optional_link", link: "[0..1]", subsetters: []string{"a [0..1] :> link", "w :> a"}},
		{
			name: "optional_bound", subsetters: []string{"a [0..1] :> link"}, bound: true,
			in: "interface other" + ends + " bind a = other;",
		},
		{
			name: "optional_bound_beside_required", subsetters: []string{"a [0..1] :> link", "w :> link"}, bound: true,
			in: "interface other" + ends + " bind a = other;",
		},
		{
			name: "required_bound", subsetters: []string{"a :> link"}, bound: true,
			in: "interface other" + ends + " bind a = other;",
		},
		{name: "declared_elsewhere", in: "part sub { interface far :> link" + ends + " }"},
		{name: "declared_elsewhere_below_optional", subsetters: []string{"a [0..1] :> link"}, in: "part sub { interface far :> a" + ends + " }"},
		{
			name: "redefined_as_required", subsetters: []string{"a [0..1] :> link"}, box: "test::Wired",
			tail: "part def Wired :> Box { interface :>> a [1]" + ends + " }",
		},
		{
			name: "required_in_a_specialization", subsetters: []string{"a [0..1] :> link"}, box: "test::Wired",
			tail: "part def Wired :> Box { interface w :> a" + ends + " }",
		},
	}
	// Each chain is read with its connections stating no multiplicity, which hold their own connector and their
	// subsetters', and with those stating [1], which hold the one connector their required subsetters hold.
	type form struct {
		chain int
		one   bool
	}
	var forms []form
	for i := range chains {
		forms = append(forms, form{i, false}, form{i, true})
	}
	for _, f := range forms {
		chain, stated := chains[f.chain], "bare"
		if f.one {
			stated = "one"
			chain.in = strings.NewReplacer("interface other", "interface other [1]", "interface far", "interface far [1]").Replace(chain.in)
			chain.tail = strings.Replace(chain.tail, "interface w :>", "interface w [1] :>", 1)
			if chain.realMany == "" {
				chain.realMany = " [1]"
			}
		}
		t.Run(stated+"/"+chain.name, func(t *testing.T) {
			link, box := chain.link, chain.box
			if link == "" {
				link = "[0..*]"
			}
			if box == "" {
				box = "test::Box"
			}
			var body strings.Builder
			fmt.Fprintf(&body, `
	package test {
		item def Ping;
		port def Wire { in item request : Ping; }
		part def Box {
			part system { port inp : Wire; }
			part operator { port outp : ~Wire; }
			interface link %s%s
			interface real%s%s
			bind link = real;
			%s
`, link, ends, chain.realMany, ends, chain.in)
			names := []string{"link", "real"}
			subsetted := map[string][]string{}
			for _, sub := range chain.subsetters {
				name, above, _ := strings.Cut(sub, " :> ")
				if f.one && !strings.Contains(name, " ") {
					sub = name + " [1] :> " + above
				}
				fmt.Fprintf(&body, "\t\t\tinterface %s%s\n", sub, ends)
				name = strings.Fields(name)[0]
				names = append(names, name)
				subsetted[name] = strings.Split(above, ", ")
			}
			if chain.bound {
				names = append(names, "other")
			}
			src := body.String() + "\t\t}\n\t\t" + chain.tail + "\n\t}"
			// link and real hold the same connectors, a chain of optional subsetters none, no subsetter
			// one outside a connection it subsets, and every read order shares connectors alike.
			want, shape := max(chain.connectors, 1), ""
			for _, order := range readOrders(names) {
				ctx, inst, err := instantiateInSource(t, src, box)
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				held := map[string][]string{}
				for _, name := range order {
					fv, err := inst.GetFeatureValue(ctx, name)
					if err != nil {
						t.Fatalf("read order %v: %s: %v", order, name, err)
					}
					for _, elem := range elementsOf(fv.HeldValue()) {
						held[name] = append(held[name], FormatValue(elem))
					}
					slices.Sort(held[name])
				}
				if f.one && len(held["real"]) != want || len(held["real"]) == 0 || !slices.Equal(held["link"], held["real"]) {
					t.Errorf("read order %v: link = %v, real = %v, want the same %d", order, held["link"], held["real"], want)
				}
				if chain.bound && (f.one && len(held["a"]) != 1 || len(held["a"]) == 0 || !slices.Equal(held["a"], held["other"])) {
					t.Errorf("read order %v: a = %v, want the connector it is bound to, %v", order, held["a"], held["other"])
				}
				sharing := ""
				for _, name := range names {
					for _, other := range names {
						sharing += fmt.Sprint(len(held[name]), slices.Equal(held[name], held[other]), " ")
					}
				}
				if shape == "" {
					shape = sharing
				}
				if sharing != shape {
					t.Errorf("read order %v shares connectors unlike read order %v: %v", order, names, held)
				}
				for name, above := range subsetted {
					if chain.allEmpty && len(held[name]) != 0 {
						t.Errorf("read order %v: %s = %v, want none", order, name, held[name])
					}
					for _, pool := range above {
						if slices.ContainsFunc(held[name], func(c string) bool { return !slices.Contains(held[pool], c) }) {
							t.Errorf("read order %v: %s = %v outside %s = %v", order, name, held[name], pool, held[pool])
						}
					}
				}
			}
		})
	}
}

// readOrders returns every order of names.
func readOrders(names []string) [][]string {
	if len(names) <= 1 {
		return [][]string{slices.Clone(names)}
	}
	var orders [][]string
	for i, first := range names {
		for _, rest := range readOrders(slices.Delete(slices.Clone(names), i, i+1)) {
			orders = append(orders, append([]string{first}, rest...))
		}
	}
	return orders
}

const optionalBehaviorConnectionHead = `
	package test {
		item def Ping;
		port def Wire { in item request : Ping; }
		part def Box {
			part system {
				port inp : Wire;
			}
			part operator {
				port outp : ~Wire;
			}
			perform action go {
				interface link [0..*] connect operator.outp to system.inp;
`

const optionalBehaviorConnectionTail = `
				first start;
				then action p send new Ping() via operator.outp;
				then done;
			}
		}
	}`

// testUnboundOptionalBehaviorConnectionIsUnroutable: the connection an action declares holds
// no connector in its performance either.
func testUnboundOptionalBehaviorConnectionIsUnroutable(t *testing.T) {
	_, _, err := instantiateInSource(t, optionalBehaviorConnectionHead+optionalBehaviorConnectionTail, "test::Box")
	if !errors.Is(err, errUnroutableSend) {
		t.Fatalf("err = %v, want errUnroutableSend", err)
	}
	if !strings.Contains(err.Error(), `"operator.outp"`) {
		t.Errorf("err = %v, want it to name the port", err)
	}
}

// testOptionalBehaviorConnectionWithASubsetterRoutes: a subsetting connection in the same action is present.
func testOptionalBehaviorConnectionWithASubsetterRoutes(t *testing.T) {
	src := optionalBehaviorConnectionHead + `
				interface wired :> link connect operator.outp to system.inp;` + optionalBehaviorConnectionTail
	if _, _, err := instantiateInSource(t, src, "test::Box"); err != nil {
		t.Fatalf("instantiate: %v", err)
	}
}

// variantConnectionSource is a part with a variant connection joining the port it sends through and one that
// does not, each declared with the given multiplicity; the part selects the named one.
func variantConnectionSource(multiplicity, selected string) string {
	return `
	package test {
		item def Ping;
		port def Wire { in item request : Ping; }
		part def Router {
			port inp : Wire;
			port outp : ~Wire;
			perform action go {
				first start;
				then action p send new Ping() via outp;
				then done;
			}
			variation interface link {
				variant interface direct ` + multiplicity + ` connect outp to inp;
				variant interface other ` + multiplicity + ` connect inp to inp;
			}
		}
		part def Box {
			part router : Router {
				ref :>> link = link::` + selected + `;
			}
		}
	}`
}

// testSelectedOptionalVariantConnectionRoutes: a selected variant is the connector its selection realizes, which
// a read of the variation holds, so the send routes over it as the read shows it.
func testSelectedOptionalVariantConnectionRoutes(t *testing.T) {
	ctx, box, err := instantiateInSource(t, variantConnectionSource("[0..*]", "direct"), "test::Box")
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	router, err := box.GetFeatureValue(ctx, "router")
	if err != nil {
		t.Fatalf("router: %v", err)
	}
	id, _ := router.HeldValue().Object()
	inst, _ := ctx.Instance(id)
	link, err := inst.GetFeatureValue(ctx, "link")
	if err != nil || link.Value.Kind != ValVariant {
		t.Fatalf("link = %v, %v, want the selected variant's connector", link, err)
	}
}

// testUnselectedOptionalVariantConnectionIsUnroutable: a variant its owner did not select joins nothing.
func testUnselectedOptionalVariantConnectionIsUnroutable(t *testing.T) {
	_, _, err := instantiateInSource(t, variantConnectionSource("[0..*]", "other"), "test::Box")
	if !errors.Is(err, errUnroutableSend) {
		t.Fatalf("err = %v, want errUnroutableSend", err)
	}
}

// testSelectedRequiredVariantConnectionRoutes: the same variant required to hold a connector routes.
func testSelectedRequiredVariantConnectionRoutes(t *testing.T) {
	if _, _, err := instantiateInSource(t, variantConnectionSource("[1]", "direct"), "test::Box"); err != nil {
		t.Fatalf("instantiate: %v", err)
	}
}
