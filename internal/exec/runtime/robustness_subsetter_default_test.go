package runtime

import (
	"errors"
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

// A required feature making no object of its own below a `default` of many values holds one of the
// values the default states, in either read order, and adds none beside them.
func TestRuntimeRobustnessRequiredSubsetterDrawsCollectionDefault(t *testing.T) {
	cases := []struct{ name, body, v, w string }{
		{"reference", "part z : Node; part w : Node [*] default z; ref part v : Node :> w;", "", ""},
		{"attribute", "attribute w : ScalarValues::Integer [*] default 1; attribute v : ScalarValues::Integer :> w;", "1", "[1]"},
	}
	for _, tc := range cases {
		for _, order := range readOrders([]string{"v", "w"}) {
			t.Run(tc.name+"/"+strings.Join(order, ","), func(t *testing.T) {
				held := readsOfBox(t, tc.body, order, nil)
				if held["w"] != "["+held["v"]+"]" || strings.Contains(held["v"], "unknown") {
					t.Errorf("v = %s, w = %s, want w holding only v's value", held["v"], held["w"])
				}
				if tc.v != "" && (held["v"] != tc.v || held["w"] != tc.w) {
					t.Errorf("v = %s, w = %s, want %s and %s", held["v"], held["w"], tc.v, tc.w)
				}
			})
		}
	}
}

// A `default` of many values holds beside it every value a subsetter contributes: a repeated data
// value again where the feature is nonunique, once where it is not.
func TestRuntimeRobustnessCollectionDefaultKeepsRepeatedValues(t *testing.T) {
	const integer = "ScalarValues::Integer"
	cases := []struct{ name, body, w, v string }{
		{"nonunique repeats", "attribute w : " + integer + " [*] nonunique default 1; attribute v : " + integer + " [2] nonunique :> w = (2, 2);", "[1, 2, 2]", "[2, 2]"},
		{"nonunique repeats the default", "attribute w : " + integer + " [*] nonunique default 1; attribute v : " + integer + " :> w = 1;", "[1, 1]", "[1]"},
		{"unique holds the default once", "attribute w : " + integer + " [*] default 1; attribute v : " + integer + " :> w = 1;", "[1]", "[1]"},
	}
	for _, tc := range cases {
		for _, order := range readOrders([]string{"w", "v"}) {
			t.Run(tc.name+"/"+strings.Join(order, ","), func(t *testing.T) {
				held := readsOfBox(t, tc.body, order, nil)
				if held["w"] != tc.w || held["v"] != tc.v {
					t.Errorf("w = %s, v = %s, want %s and %s", held["w"], held["v"], tc.w, tc.v)
				}
			})
		}
	}
}

// A write to a feature that a `default` of many values read reports no cycle on the feature holding
// that default beside a subsetter's value: a `default` is stated once, and never reads the subsetter.
func TestRuntimeRobustnessCollectionDefaultSourceWrite(t *testing.T) {
	const body = "attribute s : ScalarValues::Integer = 1; attribute w : ScalarValues::Integer [*] default s; " +
		"attribute v : ScalarValues::Integer :> w = 7;"
	for _, order := range readOrders([]string{"w", "v"}) {
		t.Run(strings.Join(order, ","), func(t *testing.T) {
			held := readsOfBox(t, body, order, func(ctx *Context, box *Instance) {
				if err := box.SetFeatureValue(ctx, "s", constInt(5)); err != nil {
					t.Fatalf("write s: %v", err)
				}
			})
			if held["w"] != "[1, 7]" || held["v"] != "[7]" {
				t.Errorf("w = %s, v = %s, want [1, 7] and [7]", held["w"], held["v"])
			}
		})
	}
}

// A data value a subsetter states that the subsetted feature's type admits none like is a type mismatch on
// reads of both, in either order, whether the subsetted feature holds one value or many.
func TestRuntimeRobustnessSubsetterValueOfAnotherType(t *testing.T) {
	cases := []struct{ name, body string }{
		{"one value", `attribute w : ScalarValues::Integer; attribute v : ScalarValues::String :> w = "x";`},
		{"many values", `attribute w : ScalarValues::Integer [*]; attribute v : ScalarValues::String :> w = "x";`},
		{"through a feature between", `attribute w : ScalarValues::Integer [*]; attribute u [*] :> w; attribute v : ScalarValues::String :> u = "x";`},
	}
	for _, tc := range cases {
		for _, order := range readOrders([]string{"w", "v"}) {
			t.Run(tc.name+"/"+strings.Join(order, ","), func(t *testing.T) {
				ctx, box, err := instantiateWithLibraries(t, "package test { part def Box { "+tc.body+" } }", "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				for _, name := range order {
					if _, err := box.GetFeatureValue(ctx, name); !errors.Is(err, ErrTypeMismatch) {
						t.Errorf("read %s: %v, want a type mismatch", name, err)
					}
				}
			})
		}
	}
}
