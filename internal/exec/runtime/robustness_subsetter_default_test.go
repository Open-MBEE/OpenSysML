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
		t.Run(tc.name, func(t *testing.T) {
			for _, order := range readOrders(tc.paths) {
				held := readsOfBox(t, tc.body, order, nil)
				for _, path := range tc.paths[1:] {
					if held[path] != held[tc.paths[0]] {
						t.Errorf("read order %v: %s = %s, want the object of %s, %s", order, path, held[path], tc.paths[0], held[tc.paths[0]])
					}
				}
			}
		})
	}
}

// A binding whose ends each state the one link every value has by default equates the connectors it
// binds, as with no multiplicity: their required subsetters hold one connector in every read order.
func TestRuntimeRobustnessBindingEndsOfOneShareConnector(t *testing.T) {
	t.Parallel()
	const decls = "part a : Node; part b : Node; connection def L { end p : Node; end q : Node; } " +
		"connection real : L [1] connect a to b; connection link : L [1] connect a to b; " +
		"connection r : L :> real; connection l : L :> link; "
	paths := []string{"r", "l", "real", "link"}
	for _, binding := range []string{"binding bind [1] link = [1] real;", "bind link = real;"} {
		t.Run(binding, func(t *testing.T) {
			for _, order := range readOrders(paths) {
				held := readsOfBox(t, decls+binding, order, nil)
				for _, path := range paths[1:] {
					if held[path] != held["r"] {
						t.Errorf("read order %v: %s = %s, want the connector of r, %s", order, path, held[path], held["r"])
					}
				}
			}
		})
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
		t.Run(tc.name, func(t *testing.T) {
			for _, order := range readOrders([]string{"v", "w"}) {
				held := readsOfBox(t, tc.body, order, nil)
				if held["w"] != "["+held["v"]+"]" || strings.Contains(held["v"], "unknown") {
					t.Errorf("read order %v: v = %s, w = %s, want w holding only v's value", order, held["v"], held["w"])
				}
				if tc.v != "" && (held["v"] != tc.v || held["w"] != tc.w) {
					t.Errorf("read order %v: v = %s, w = %s, want %s and %s", order, held["v"], held["w"], tc.v, tc.w)
				}
			}
		})
	}
}

// A reference written after drawing one of the values a `default` of many states holds the written object,
// and the subsetted feature that object in place of the default, whichever was read first.
func TestRuntimeRobustnessWriteAfterDrawingCollectionDefault(t *testing.T) {
	const body = "part y : Node; part z : Node; part w : Node [*] default z; ref part v : Node :> w;"
	for _, order := range [][]string{{"v", "w", "y", "z"}, {"w", "v", "y", "z"}} {
		t.Run(strings.Join(order, ","), func(t *testing.T) {
			held := readsOfBox(t, body, order, func(ctx *Context, box *Instance) {
				y, err := box.GetFeatureValue(ctx, "y")
				if err != nil {
					t.Fatalf("read y: %v", err)
				}
				if err := box.SetFeatureValue(ctx, "v", y.HeldValue()); err != nil {
					t.Fatalf("write v: %v", err)
				}
			})
			if want := "[" + held["y"] + "]"; held["v"] != held["y"] || held["w"] != want || held["z"] == held["y"] {
				t.Errorf("v = %s, w = %s, want %s and %s", held["v"], held["w"], held["y"], want)
			}
		})
	}
}

// A `default` of many values yields to the values a subsetter contributes: a repeated data value
// is held again where the feature is nonunique.
func TestRuntimeRobustnessCollectionDefaultKeepsRepeatedValues(t *testing.T) {
	const integer = "ScalarValues::Integer"
	cases := []struct{ name, body, w, v string }{
		{"nonunique repeats", "attribute w : " + integer + " [*] nonunique default 1; attribute v : " + integer + " [2] nonunique :> w = (2, 2);", "[2, 2]", "[2, 2]"},
		{"nonunique in place of the default", "attribute w : " + integer + " [*] nonunique default 1; attribute v : " + integer + " :> w = 1;", "[1]", "[1]"},
		{"unique in place of the default", "attribute w : " + integer + " [*] default 1; attribute v : " + integer + " :> w = 1;", "[1]", "[1]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, order := range readOrders([]string{"w", "v"}) {
				held := readsOfBox(t, tc.body, order, nil)
				if held["w"] != tc.w || held["v"] != tc.v {
					t.Errorf("read order %v: w = %s, v = %s, want %s and %s", order, held["w"], held["v"], tc.w, tc.v)
				}
			}
		})
	}
}

// A write to a feature that a `default` of many values names reports no cycle on the feature whose
// subsetter states a value: that value stands in place of the default.
func TestRuntimeRobustnessCollectionDefaultSourceWrite(t *testing.T) {
	const body = "attribute s : ScalarValues::Integer = 1; attribute w : ScalarValues::Integer [*] default s; " +
		"attribute v : ScalarValues::Integer :> w = 7;"
	for _, order := range [][]string{{"w", "v"}, {"v", "w"}} {
		t.Run(strings.Join(order, ","), func(t *testing.T) {
			held := readsOfBox(t, body, order, func(ctx *Context, box *Instance) {
				if err := box.SetFeatureValue(ctx, "s", constInt(5)); err != nil {
					t.Fatalf("write s: %v", err)
				}
			})
			if held["w"] != "[7]" || held["v"] != "[7]" {
				t.Errorf("w = %s, v = %s, want [7] and [7]", held["w"], held["v"])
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
		t.Run(tc.name, func(t *testing.T) {
			for _, order := range readOrders([]string{"w", "v"}) {
				ctx, box, err := instantiateWithLibraries(t, "package test { part def Box { "+tc.body+" } }", "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				for _, name := range order {
					if _, err := box.GetFeatureValue(ctx, name); !errors.Is(err, ErrTypeMismatch) {
						t.Errorf("read order %v: read %s: %v, want a type mismatch", order, name, err)
					}
				}
			}
		})
	}
}

// A `default` of many values read before a reference below it is written holds the written object
// in place of the default: the collection reads the reference again.
func TestRuntimeRobustnessCollectionReadBeforeSubsetterWrite(t *testing.T) {
	const body = "part y : Node; part z : Node; part w : Node [*] default z; ref part v : Node :> w;"
	paths := []string{"w", "y", "z"}
	var v string
	held := readsOfBox(t, body, paths, func(ctx *Context, box *Instance) {
		y, err := box.GetFeatureValue(ctx, "y")
		if err != nil {
			t.Fatalf("read y: %v", err)
		}
		if err := box.SetFeatureValue(ctx, "v", y.HeldValue()); err != nil {
			t.Fatalf("write v: %v", err)
		}
		written, err := box.GetFeatureValue(ctx, "v")
		if err != nil {
			t.Fatalf("read v: %v", err)
		}
		v = FormatValue(written.HeldValue())
	})
	if want := "[" + held["y"] + "]"; v != held["y"] || held["w"] != want || held["z"] == held["y"] {
		t.Errorf("v = %s, w = %s, want %s and %s", v, held["w"], held["y"], want)
	}
}

// A required reference draws from the feature it subsets that states its values, or from the binding
// that identifies it, not from a `default` it also subsets, which yields to the value it holds. One its
// owner binds whole states no multiplicity as one stating a value does, so it takes the collection's (SysML v2 §7.6.3).
func TestRuntimeRobustnessCollectionDefaultBesideAnotherSource(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, body string
		paths      []string
		many       bool
	}{
		{"a stated collection", "part y : Node; part z : Node; part f : Node [*] = (y); part w : Node [*] default z; ref part v : Node :> w, f;",
			[]string{"v", "w", "y", "z"}, false},
		{"a binding of the owner", "part y : Node; part bag { part z : Node; part w : Node [*] default z; ref part v : Node :> w; } bind bag.v = y;",
			[]string{"bag.v", "bag.w", "y", "bag.z"}, false},
		{"a binding", "part y : Node; part z : Node; part w : Node [*] default z; ref part v : Node :> w; bind v = y;",
			[]string{"v", "w", "y", "z"}, true},
		{"a stated value", "part y : Node; part z : Node; part w : Node [*] default z; ref part v : Node :> w = y;",
			[]string{"v", "w", "y", "z"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, order := range readOrders(tc.paths) {
				held := readsOfBox(t, tc.body, order, nil)
				v, w, y, z := held[tc.paths[0]], held[tc.paths[1]], held[tc.paths[2]], held[tc.paths[3]]
				want, wantV := "["+y+"]", y
				if tc.many {
					wantV = want
				}
				if v != wantV || w != want || z == y {
					t.Errorf("read order %v: v = %s, w = %s, want %s and %s", order, v, w, wantV, want)
				}
			}
		})
	}
}

// A `default null` states no value a required reference below it could draw: the collection holds
// what the reference gets from below.
func TestRuntimeRobustnessNullDefaultHoldsSubsetterValue(t *testing.T) {
	const body = "part w : Node [*] default null; ref part v : Node :> w; part u : Node :> v;"
	for _, order := range [][]string{{"w", "v", "u"}, {"w", "u", "v"}, {"v", "w", "u"}, {"v", "u", "w"}, {"u", "w", "v"}, {"u", "v", "w"}} {
		t.Run(strings.Join(order, ","), func(t *testing.T) {
			held := readsOfBox(t, body, order, nil)
			if held["v"] != held["u"] || held["w"] != "["+held["u"]+"]" {
				t.Errorf("v = %s, w = %s, want %s and [%s]", held["v"], held["w"], held["u"], held["u"])
			}
		})
	}
}

// A reference a binding identifies with a part holds that part's object in every read order, and so
// does a single-valued feature it subsets; a collection it subsets holds it as a value.
func TestRuntimeRobustnessBoundReferenceHoldsOtherEnd(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, body, w string }{
		{"alone", "part y : Node; ref part v : Node; bind v = y;", ""},
		{"optional", "part y : Node; ref part v : Node [0..1]; bind v = y;", ""},
		{"below a collection", "part y : Node; part w : Node [*]; ref part v : Node :> w; bind v = y;", "[%s]"},
		{"below a part", "part y : Node; part w : Node; ref part v : Node :> w; bind v = y;", "%s"},
		{"below a reference", "part y : Node; ref part w : Node; ref part v : Node :> w; bind v = y;", "%s"},
		{"below an optional part", "part y : Node; part w : Node [0..1]; ref part v : Node :> w; bind v = y;", "%s"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			paths := []string{"v", "y"}
			if tc.w != "" {
				paths = append(paths, "w")
			}
			for _, order := range readOrders(paths) {
				held := readsOfBox(t, tc.body, order, nil)
				// Below a collection it states no multiplicity, so it takes the collection's (SysML v2 §7.6.3).
				wantV := held["y"]
				if tc.w == "[%s]" {
					wantV = "[" + wantV + "]"
				}
				if held["v"] != wantV {
					t.Errorf("read order %v: v = %s, want the object of y, %s", order, held["v"], wantV)
				}
				if want := strings.Replace(tc.w, "%s", held["y"], 1); held["w"] != want {
					t.Errorf("read order %v: w = %s, want %s", order, held["w"], want)
				}
			}
		})
	}
}
