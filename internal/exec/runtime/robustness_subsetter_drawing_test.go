package runtime

import (
	"errors"
	"maps"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// A feature with a `default` holds what the required feature subsetting it does, in every read order, though
// the collection above is bound to that feature: the default only stands where nothing populates it.
func TestRuntimeRobustnessDefaultedSubsetOfBoundCollection(t *testing.T) {
	t.Parallel()
	const source = " part source : Node [1] :> items :> selected;"
	cases := []struct {
		name, body string
		held       map[string]string
	}{
		{"default null", "part items : Node [*] = source; part selected :> items default null;" + source,
			map[string]string{"items": "[s]", "selected": "[s]"}},
		{"subsetted in the other order", "part items : Node [*] = source; part selected :> items default null; part source : Node [1] :> selected :> items;",
			map[string]string{"items": "[s]", "selected": "[s]"}},
		{"declared first", source + " part selected :> items default null; part items : Node [*] = source;",
			map[string]string{"items": "[s]", "selected": "[s]"}},
		{"a reference", "part items : Node [*] = source; ref part selected [*] :> items default null;" + source,
			map[string]string{"items": "[s]", "selected": "[s]"}},
		{"one value", "part items : Node [0..1] = source; part selected [0..1] :> items default null;" + source,
			map[string]string{"items": "s", "selected": "s"}},
		{"through a chain", "part items : Node [*] = source; part mid [*] :> items default null; part selected [*] :> mid default null;" + source,
			map[string]string{"items": "[s]", "mid": "[s]", "selected": "[s]"}},
		{"beside another subset", "part items : Node [*] = source; part selected [*] :> items default null; part also [*] :> items default null;" +
			" part source : Node [1] :> items :> selected :> also;",
			map[string]string{"items": "[s]", "selected": "[s]", "also": "[s]"}},
		{"a default stating another", "part other : Node; part items : Node [*] = (source, other); part selected [*] :> items default other;" + source,
			map[string]string{"items": "[s, o]", "selected": "[s]", "other": "o"}},
		{"read by a derived value", "part items : Node [*] = source; part selected [*] :> items default null; attribute n = SequenceFunctions::size(selected);" + source,
			map[string]string{"items": "[s]", "selected": "[s]", "n": "1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			paths := append(slices.Sorted(maps.Keys(tc.held)), "source")
			for _, order := range readOrders(paths) {
				held := readsOfBox(t, tc.body, order, nil)
				if held["other"] == held["source"] {
					t.Errorf("read order %v: source and other are one object, %s", order, held["source"])
				}
				objects := strings.NewReplacer("s", held["source"], "o", held["other"])
				for name, want := range tc.held {
					if want = objects.Replace(want); held[name] != want {
						t.Errorf("read order %v: %s = %s, want %s", order, name, held[name], want)
					}
				}
			}
		})
	}
}

// Two required features below a `default null` are both held by it, once each, where the collection above is
// bound to the two.
func TestRuntimeRobustnessDefaultedSubsetHoldsEachRequiredFeature(t *testing.T) {
	t.Parallel()
	const body = "part items : Node [*] = (a, b); part selected [*] :> items default null; part a : Node [1] :> items :> selected; part b : Node [1] :> items :> selected;"
	for _, order := range readOrders([]string{"items", "selected", "a", "b"}) {
		held := readsOfBox(t, body, order, nil)
		if want := "[" + held["a"] + ", " + held["b"] + "]"; held["a"] == held["b"] || held["selected"] != want || held["items"] != want {
			t.Errorf("read order %v: items = %s, selected = %s, want both %s", order, held["items"], held["selected"], want)
		}
	}
}

// Reading a collection again for a required feature it lacks lists no population past the element budget, whether
// the collection or that feature holds it.
func TestRuntimeRobustnessDefaultedSubsetReadAgainWithinTheElementBudget(t *testing.T) {
	const many = "[5000000]"
	for _, tc := range []struct {
		name, body string
		want       error
	}{
		{"the collection", "part other : Node [1]; part a { part items : Node [*] = if SequenceFunctions::size(b.selected) >= 0 ? other else other; } " +
			"part b { part selected : Node " + many + "; } part source : Node [1] :> a.items :> b.selected;", nil},
		{"the required feature", "part items : Node [*] = source; part selected [*] :> items default null; part source : Node " + many + " :> items :> selected;",
			ErrElementLimitExceeded},
	} {
		ctx, box, err := instantiateWithLibraries(t, "package test { part def Node; part def Box { "+tc.body+" } }", "test::Box")
		if err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err = box.GetFeatureValue(ctx, "source")
		runtime.ReadMemStats(&after)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: source: %v, want %v", tc.name, err, tc.want)
		}
		if grown := after.TotalAlloc - before.TotalAlloc; grown > 64<<20 {
			t.Errorf("%s: reading source allocated %d bytes", tc.name, grown)
		}
	}
}

// A write to the required feature is one the `default null` feature above it holds as well, whichever was read first.
func TestRuntimeRobustnessDefaultedSubsetOfBoundCollectionRewritten(t *testing.T) {
	t.Parallel()
	const body = "part y : Node; part items : Node [*] = source; part selected [*] :> items default null; part source : Node [1] :> items :> selected;"
	for _, order := range readOrders([]string{"items", "selected", "source", "y"}) {
		held := readsOfBox(t, body, order, func(ctx *Context, box *Instance) {
			y, err := box.GetFeatureValue(ctx, "y")
			if err != nil {
				t.Fatalf("read y: %v", err)
			}
			if err := box.SetFeatureValue(ctx, "source", y.HeldValue()); err != nil {
				t.Fatalf("write source: %v", err)
			}
		})
		if want := "[" + held["y"] + "]"; held["source"] != held["y"] || held["selected"] != want || held["items"] != want {
			t.Errorf("read order %v: source = %s, selected = %s, items = %s, want %s", order, held["source"], held["selected"], held["items"], want)
		}
	}
}

// The names a redefinition gives the features read one value each: inherited and redefined, the `default null`
// feature holds the required one below it under both.
func TestRuntimeRobustnessDefaultedSubsetOfBoundCollectionRedefined(t *testing.T) {
	t.Parallel()
	const body = "part def Base { part whole : Node [*]; part some [*] :> whole default null; } part kit : Base { " +
		"part items :>> whole = source; part selected :>> some; part source : Node [1] :> items :> selected; }"
	names := []string{"kit.whole", "kit.items", "kit.some", "kit.selected"}
	for _, order := range readOrders(append(slices.Clone(names), "kit.source")) {
		held := readsOfBox(t, body, order, nil)
		for _, name := range names {
			if want := "[" + held["kit.source"] + "]"; held[name] != want {
				t.Errorf("read order %v: %s = %s, want %s", order, name, held[name], want)
			}
		}
	}
}
