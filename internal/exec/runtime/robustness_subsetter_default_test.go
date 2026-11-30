package runtime

import (
	"strings"
	"testing"
)

// readsOfBox instantiates a Box with the body and reads the dotted paths in order, each as text.
func readsOfBox(t *testing.T, body string, paths []string, between func(ctx *Context, box *Instance)) map[string]string {
	t.Helper()
	ctx, box, err := instantiateWithLibraries(t, "package test { part def Node; part def Box { "+body+" } }", "test::Box")
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	read := func(path string) string {
		holder := box
		names := strings.Split(path, ".")
		for _, name := range names[:len(names)-1] {
			fv, err := holder.GetFeatureValue(ctx, name)
			if err != nil {
				t.Fatalf("read %s of %s: %v", name, path, err)
			}
			id, _ := fv.HeldValue().Object()
			if holder, _ = ctx.Instance(id); holder == nil {
				t.Fatalf("read %s of %s: no object", name, path)
			}
		}
		fv, err := holder.GetFeatureValue(ctx, names[len(names)-1])
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		return FormatValue(fv.HeldValue())
	}
	held := map[string]string{}
	for _, path := range paths {
		held[path] = read(path)
	}
	if between != nil {
		between(ctx, box)
		for _, path := range paths {
			held[path] = read(path)
		}
	}
	return held
}

// A stated feature subsetted by a ring of features of another object, none stating a value, is one
// object with them in every read order: the ring is walked once.
func TestRuntimeRobustnessSubsetterRingOfAnotherObject(t *testing.T) {
	cases := []struct {
		name, body string
		paths      []string
	}{
		{"stated in a sibling object", "part y : Node; part bag { part w : Node = y; } part bench { part a : Node :> bag.w, b; part b : Node :> a; }",
			[]string{"bag.w", "bench.a", "bench.b"}},
		{"stated beside the ring's object", "part y : Node; part w : Node = y; part bench { part a : Node :> w, b; part b : Node :> a; }",
			[]string{"w", "bench.a", "bench.b"}},
	}
	for _, tc := range cases {
		for _, order := range readOrders(tc.paths) {
			t.Run(tc.name+"/"+strings.Join(order, ","), func(t *testing.T) {
				held := readsOfBox(t, tc.body, order, nil)
				for _, path := range tc.paths[1:] {
					if held[path] != held[tc.paths[0]] {
						t.Errorf("%s = %s, want the object of %s, %s", path, held[path], tc.paths[0], held[tc.paths[0]])
					}
				}
			})
		}
	}
}

// A binding whose ends each state the one link every value has by default equates the connectors it
// binds, as with no multiplicity: their required subsetters hold one connector in every read order.
func TestRuntimeRobustnessBindingEndsOfOneShareConnector(t *testing.T) {
	const decls = "part a : Node; part b : Node; connection def L { end p : Node; end q : Node; } " +
		"connection real : L [1] connect a to b; connection link : L [1] connect a to b; " +
		"connection r : L :> real; connection l : L :> link; "
	paths := []string{"r", "l", "real", "link"}
	for _, binding := range []string{"binding bind [1] link = [1] real;", "bind link = real;"} {
		for _, order := range readOrders(paths) {
			t.Run(binding+"/"+strings.Join(order, ","), func(t *testing.T) {
				held := readsOfBox(t, decls+binding, order, nil)
				for _, path := range paths[1:] {
					if held[path] != held["r"] {
						t.Errorf("%s = %s, want the connector of r, %s", path, held[path], held["r"])
					}
				}
			})
		}
	}
}
