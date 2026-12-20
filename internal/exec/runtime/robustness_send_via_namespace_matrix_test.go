package runtime

import (
	"errors"
	"testing"
)

// Every way a package holds a sender meets every way it holds a receiver, with the receiver
// read first or not and beside an unrelated connection on the same port names or not.
func TestRuntimeRobustnessSendViaNamespaceMatrix(t *testing.T) {
	t.Parallel()
	senders := []struct{ name, decl, end, sender string }{
		{"a_part", `part operator : Operator;`, "operator", "test::operator"},
		{"a_constructed_reference", `ref part operator : Operator = new Operator();`, "operator", "test::operator"},
		{"a_subsetted_collection", `part operators : Operator [0..2]; part one : Operator :> operators;`, "operators", "test::one"},
		{"a_valued_reference", `part one : Operator; ref part operator : Operator = one;`, "operator", "test::one"},
		{"a_bound_reference", `part one : Operator; ref part operator : Operator; bind operator = one;`, "operator", "test::one"},
	}
	receivers := []struct {
		name, decl string
		want       int
	}{
		{"a_part", `part system : Receiver;`, 1},
		{"a_collection", `part system : Receiver [2];`, 2},
		{"a_valued_reference", `part real : Receiver; ref part system : Receiver = real;`, 1},
		{"a_subsetted_reference", `ref part system : Receiver [0..2]; part real : Receiver :> system;`, 1},
		{"a_bound_reference", `part real : Receiver; ref part system : Receiver; bind system = real;`, 1},
		{"a_constructed_reference", `ref part system : Receiver = new Receiver();`, 1},
		{"an_unsupplied_reference", `ref part system : Receiver [0..1];`, 0},
	}
	const unrelated = `part other : Operator; part spare : Receiver;
		interface aside connect other.outp to spare.inp;`
	for _, s := range senders {
		for _, r := range receivers {
			for _, readFirst := range []bool{false, true} {
				for _, samePorts := range []bool{false, true} {
					name := s.name + "_to_" + r.name
					src := namespaceEndpointHead + s.decl + r.decl
					if readFirst {
						name += "_read_first"
					}
					if samePorts {
						name += "_beside_the_same_ports"
						src += unrelated
					}
					src += `interface link connect ` + s.end + `.outp to system.inp; }`
					t.Run(name, func(t *testing.T) {
						file := parseAndBuild(t, src)
						idx, _, ctx := buildRuntime(t, "<test>", file)
						if readFirst {
							if _, err := ctx.denotedSubsetObjects(oneSymbol(t, idx, "test::system")); err != nil {
								t.Fatalf("read system: %v", err)
							}
						}
						_, err := instantiateReporting(ctx, oneSymbol(t, idx, s.sender))
						if r.want == 0 {
							if !errors.Is(err, errUnroutableSend) {
								t.Fatalf("err = %v, want errUnroutableSend", err)
							}
						} else if err != nil {
							t.Fatalf("instantiate: %v", err)
						}
						var objects, heard int
						for _, inst := range ctx.instances {
							if inst.FeatureValues["m"] != nil {
								objects++
								heard += int(heardBy(t, ctx, inst, "m"))
							}
						}
						if objects != r.want || heard != r.want {
							t.Errorf("%d receivers heard %d pings, want %d hearing one each", objects, heard, r.want)
						}
						if !samePorts {
							return
						}
						for _, aside := range []string{"test::other", "test::spare"} {
							if ids := ctx.occurrences[oneSymbol(t, idx, aside)]; len(ids) != 0 {
								t.Errorf("occurrences[%s] = %v, want none: the send does not concern it", aside, ids)
							}
						}
					})
				}
			}
		}
	}
}
