package runtime

import (
	"errors"
	"fmt"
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
		// A collection listing the `default null` one gives the required feature none of its values: it makes its own.
		{"listed by the collection above", "part other : Node; part items : Node [*] = (other, selected); part selected [*] :> items default null;" + source,
			map[string]string{"items": "[o, s]", "selected": "[s]", "other": "o"}},
		{"listed first by the collection above", "part other : Node; part items : Node [*] = (selected, other); part selected [*] :> items default null;" + source,
			map[string]string{"items": "[s, o]", "selected": "[s]", "other": "o"}},
		{"listed by a nonunique collection above", "part other : Node; part items : Node [*] nonunique = (other, selected); part selected [*] :> items default null;" + source,
			map[string]string{"items": "[o, s]", "selected": "[s]", "other": "o"}},
		{"listed through a chain", "part other : Node; part items : Node [*] = (other, mid); part mid [*] :> items default null; part selected [*] :> mid default null;" + source,
			map[string]string{"items": "[o, s]", "mid": "[s]", "selected": "[s]", "other": "o"}},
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

// A value the collection above holds whatever the `default null` feature holds is one the required feature draws,
// and the `default null` feature then holds it: neither is unset by reading the other again.
func TestRuntimeRobustnessDefaultedSubsetReadByTheCollectionDrawnFrom(t *testing.T) {
	t.Parallel()
	for _, value := range []string{
		"if SequenceFunctions::size(selected) >= 0 ? other else other",
		"if SequenceFunctions::isEmpty(selected) ? other else selected",
		"if SequenceFunctions::isEmpty(selected) ? source else other",
	} {
		body := "part other : Node; part items : Node [*] = " + value + "; part selected [*] :> items default null; part source : Node [1] :> items :> selected;"
		for _, order := range readOrders([]string{"items", "selected", "source", "other"}) {
			held := readsOfBox(t, body, order, nil)
			if want := "[" + held["other"] + "]"; held["source"] != held["other"] || held["items"] != want || held["selected"] != want {
				t.Errorf("%s: read order %v: %v, want source to be other and both collections to hold it", value, order, held)
			}
		}
	}
	// The first value drawn is one the collection drops, replaces, or lists more or less often once it is drawn.
	for _, tc := range []struct{ kind, items, source, held string }{
		{"part", "[*] = if SequenceFunctions::isEmpty(selected) ? (other, more) else more", "more", "[m]"},
		{"part", "[*] = if SequenceFunctions::isEmpty(selected) ? other else more", "more", "[m]"},
		{"part", "[*] nonunique = if SequenceFunctions::isEmpty(selected) ? other else (other, other)", "other", "[o, o]"},
		{"ref part", "[*] nonunique = if SequenceFunctions::isEmpty(selected) ? other else (other, other)", "other", "[o, o]"},
		{"part", "[*] nonunique = if SequenceFunctions::isEmpty(selected) ? (other, other) else other", "other", "[o]"},
		// More is no less a value of the collection for being out of it while the other is tried, though an object of
		// source's own would do.
		{"part", "[*] = if SequenceFunctions::isEmpty(selected) ? (other, more) else if SequenceFunctions::includes(selected, other) ? null else " +
			"if SequenceFunctions::includes(selected, more) ? more else selected", "more", "[m]"},
		{"part", "[*] = if SequenceFunctions::isEmpty(selected) ? (other, more) else if SequenceFunctions::includes(selected, other) ? third else " +
			"if SequenceFunctions::includes(selected, more) ? more else selected", "more", "[m]"},
	} {
		body := "part other : Node; part more : Node; part third : Node; " + tc.kind + " items : Node " + tc.items + "; " + tc.kind + " selected [*] :> items default null; part source : Node [1] :> items :> selected;"
		for _, order := range readOrders([]string{"items", "selected", "source", "other", "more"}) {
			held := readsOfBox(t, body, order, nil)
			want := strings.NewReplacer("m", held["more"], "o", held["other"]).Replace(tc.held)
			if held["source"] != held[tc.source] || held["items"] != want || held["selected"] != "["+held["source"]+"]" {
				t.Errorf("%s items %s: read order %v: %v, want source to be %s, selected to hold it and items = %s", tc.kind, tc.items, order, held, tc.source, want)
			}
		}
	}
	// A value given up is classified by neither the required feature nor the `default null` one.
	for _, tc := range []struct{ value, selected string }{
		{"(other, more)", "selected"}, {"(other, more)", "selected : Special"}, {"other", "selected"}, {"other", "selected : Special"},
	} {
		body := "part def Special :> Node; part other : Node [1]; part more : Node [1]; part items : Node [*] = if SequenceFunctions::isEmpty(selected) ? " + tc.value +
			" else more; part " + tc.selected + " [*] :> items default null; part source : Special [1] :> items :> selected; " +
			"attribute drawn : ScalarValues::Boolean = more istype Special; attribute givenUp : ScalarValues::Boolean = other istype Special;"
		for _, order := range readOrders([]string{"items", "selected", "source", "other", "more"}) {
			held := readsOfBox(t, body, append(order, "drawn", "givenUp"), nil)
			if held["source"] != held["more"] || held["drawn"] != "true" || held["givenUp"] != "false" {
				t.Errorf("%s, %s: read order %v: %v, want source to be more, the one of the two that is a Special", tc.value, tc.selected, order, held)
			}
		}
	}
	const apart = "part other : Node [1]; part a { part items : Node [*] = if SequenceFunctions::size(b.selected) >= 0 ? other else other; } " +
		"part b { part selected : Node [*] default null; } part source : Node [1] :> a.items :> b.selected;"
	for _, first := range []string{"source", "a.items"} {
		held := readsOfBox(t, apart, []string{first, "source", "a.items", "b.selected", "other"}, nil)
		if want := "[" + held["other"] + "]"; held["source"] != held["other"] || held["a.items"] != want || held["b.selected"] != want {
			t.Errorf("%s read first: %v, want source to be other and both collections to hold it", first, held)
		}
	}
}

// A member of a population answers to the part that draws it, though nothing had it made before it was tried: to the
// part's type, what that adds, redefines and asserts, and what the part's own body redefines.
func TestRuntimeRobustnessDefaultedSubsetClassifiesTheMemberDrawn(t *testing.T) {
	t.Parallel()
	const special = "part source : Special [1] :> items :> selected;"
	for _, tc := range []struct {
		name, value, source string
		want                map[string]string
	}{
		{"its type", "other else pool#(1500)", special, map[string]string{"special": "true", "tag": "2", "fallback": "20", "extra": "77"}},
		{"its body", "other else pool#(1500)", "part source : Node [1] :> items :> selected { attribute :>> tag = 3; }", map[string]string{"special": "false", "tag": "3", "fallback": "10"}},
		{"listed at first", "(other, pool) else pool#(1500)", special, map[string]string{"special": "true", "tag": "2", "fallback": "20", "extra": "77"}},
		{"after the population", "other else if SequenceFunctions::includes(selected, other) ? pool else if SequenceFunctions::includes(selected, pool#(1500)) ? pool#(1500) else null", special,
			map[string]string{"special": "true", "tag": "2", "fallback": "20", "extra": "77"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			model := "package test { part def Node { attribute tag : ScalarValues::Integer default 1; attribute fallback : ScalarValues::Integer default 10; } " +
				"part def Special :> Node { attribute :>> tag = 2; attribute :>> fallback default 20; attribute added : ScalarValues::Integer = 77; assert constraint tagged { tag == 2 } } " +
				"part def Box { part other : Node [1]; part pool : Node [2000]; part items : Node [*] = if SequenceFunctions::isEmpty(selected) ? " + tc.value +
				"; part selected [*] :> items default null; " + tc.source + " attribute drawn : ScalarValues::Boolean = source == pool#(1500); " +
				"attribute special : ScalarValues::Boolean = pool#(1500) istype Special; attribute tag : ScalarValues::Integer = pool#(1500).tag; " +
				"attribute fallback : ScalarValues::Integer = pool#(1500).fallback; attribute extra : ScalarValues::Integer = source.added; } }"
			for _, order := range readOrders([]string{"items", "selected", "source"}) {
				ctx, box, err := instantiateWithLibraries(t, model, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				for _, name := range order {
					if _, err := box.GetFeatureValue(ctx, name); err != nil {
						t.Fatalf("read order %v: read %s: %v", order, name, err)
					}
				}
				for name, want := range tc.want {
					if fv, err := box.GetFeatureValue(ctx, name); err != nil || FormatValue(fv.HeldValue()) != want {
						t.Errorf("read order %v: %s = %v, %v, want %s", order, name, fv, err, want)
					}
				}
				if fv, err := box.GetFeatureValue(ctx, "drawn"); err != nil || FormatValue(fv.HeldValue()) != "true" {
					t.Errorf("read order %v: drawn = %v, %v, want source to be pool#(1500)", order, fv, err)
				}
				source, _ := ctx.Instance(heldObjects(box.FeatureValues["source"].HeldValue())[0])
				report, err := ctx.ValidateObject(source, nil)
				if err != nil || report.Status() != ValidationHolds || (len(report.Verdicts) == 1) != (tc.want["special"] == "true") {
					t.Errorf("read order %v: validating source = %+v, %v, want the constraint a Special asserts, if it is one, to hold", order, report.Verdicts, err)
				}
			}
		})
	}
}

// A member of a population given up is undone with its type. One made only to be tried is gone, and what reading the
// collection made before anything was tried stays: the members it named of a population, whose first is made with it.
func TestRuntimeRobustnessDefaultedSubsetUndoesTheMemberGivenUp(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, value string
		live        []string
		members     []int
	}{
		{"listed at first", "if SequenceFunctions::isEmpty(selected) ? (pool#(1500), ok) else if SequenceFunctions::includes(selected, ok) ? ok else null", []string{"ok"}, []int{1, 1500}},
		{"reached in a try", "if SequenceFunctions::isEmpty(selected) ? other else if SequenceFunctions::includes(selected, other) ? (pool#(1500), ok) else " +
			"if SequenceFunctions::includes(selected, ok) ? ok else null", []string{"other", "ok"}, nil},
		{"reached in a try with its population", "if SequenceFunctions::isEmpty(selected) ? other else if SequenceFunctions::includes(selected, other) ? (pool, ok) else " +
			"if SequenceFunctions::includes(selected, ok) ? ok else null", []string{"other", "ok"}, nil},
	} {
		body := "part def Special :> Node; part other : Node [1]; part ok : Node [1]; part pool : Node [2000]; part items : Node [*] = " + tc.value +
			"; part selected [*] :> items default null; part source : Special [1] :> items :> selected; attribute drawn : ScalarValues::Boolean = source == ok and ok istype Special; " +
			"attribute givenUp : ScalarValues::Boolean = pool#(1500) istype Special or pool#(1) istype Special or other istype Special;"
		for _, order := range readOrders([]string{"items", "selected", "source"}) {
			ctx, box, err := instantiateWithLibraries(t, "package test { part def Node; part def Box { "+body+" } }", "test::Box")
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			for _, name := range order {
				if _, err := box.GetFeatureValue(ctx, name); err != nil {
					t.Fatalf("%s: read order %v: read %s: %v", tc.name, order, name, err)
				}
			}
			live := map[int64]bool{box.ID: true}
			for _, name := range tc.live {
				for _, id := range heldObjects(box.FeatureValues[name].HeldValue()) {
					live[id] = true
				}
			}
			for _, member := range tc.members {
				id, _ := elementsOf(box.FeatureValues["pool"].HeldValue())[member-1].Object()
				live[id] = true
			}
			if !maps.Equal(live, liveIDs(ctx)) {
				t.Errorf("%s: read order %v: live %v, want the box with %v and members %v: %v", tc.name, order, liveIDs(ctx), tc.live, tc.members, live)
			}
			for name, want := range map[string]string{"drawn": "true", "givenUp": "false"} {
				if fv, err := box.GetFeatureValue(ctx, name); err != nil || FormatValue(fv.HeldValue()) != want {
					t.Errorf("%s: read order %v: %s = %v, %v, want %s", tc.name, order, name, fv, err, want)
				}
			}
		}
	}
}

// A value the collection lists only once another is given up is drawn whatever holds its object: that was made while the
// other was tried, so is made again.
func TestRuntimeRobustnessDefaultedSubsetDrawsWhatATryMade(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, far, owned, first, then string }{
		{"a member past those made of a required population", "", "part pool : Node [2000];", "pool#(1)", "pool#(1500)"},
		{"a part of a part", "part def Hub { part in : Node; }", "part hub : Hub;", "other", "hub.in"},
		{"a part of the package", "part far : Node;", "", "other", "far"},
		{"a part of a part of the package", "part far { part in : Node; }", "", "other", "far.in"},
		{"a member of a population of the package", "part far : Node [2000];", "", "far#(1)", "far#(1500)"},
		{"a variant", "variation part def Kit :> Node { variant part big : Node; }", "part kit : Kit = Kit::big;", "other", "kit"},
		{"a part of a variant", "variation part def Kit { variant part big { part in : Node; } }", "part kit : Kit = Kit::big;", "other", "kit.in"},
		{"a constructed part of the package", "part far : Node = new Node();", "", "other", "far"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			model := "package test { part def Node; " + tc.far + " part def Box { " + tc.owned + " part other : Node; " +
				"part items : Node [*] = if SequenceFunctions::isEmpty(selected) ? " + tc.first + " else " + tc.then +
				"; part selected [*] :> items default null; part source : Node [1] :> items :> selected; attribute drawn : ScalarValues::Boolean = source == " + tc.then + "; } }"
			for _, order := range readOrders([]string{"items", "selected", "source"}) {
				ctx, box, err := instantiateWithLibraries(t, model, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				held := map[string]string{}
				for _, name := range append(order, "drawn") {
					fv, err := box.GetFeatureValue(ctx, name)
					if err != nil {
						t.Fatalf("read order %v: read %s: %v", order, name, err)
					}
					held[name] = FormatValue(fv.HeldValue())
				}
				if want := "[" + held["source"] + "]"; held["drawn"] != "true" || held["items"] != want || held["selected"] != want {
					t.Errorf("read order %v: %v, want source to be %s and both collections to hold it", order, held, tc.then)
				}
			}
		})
	}
}

// No object made while a value is tried outlives its refusal: in these models the objects made are those the values
// read in the end have or read, and a limit admitting just those is not met.
func TestRuntimeRobustnessDefaultedSubsetKeepsNoObjectOfATry(t *testing.T) {
	t.Parallel()
	const own = "if SequenceFunctions::isEmpty(selected) ? other else if SequenceFunctions::includes(selected, other) ? more else "
	for _, tc := range []struct {
		name, value string
		live        []string
		readLast    string
	}{
		{"the value listed next", "if SequenceFunctions::isEmpty(selected) ? other else more", []string{"more", "other"}, ""},
		{"the value left out for a while", "if SequenceFunctions::isEmpty(selected) ? (other, more) else if SequenceFunctions::includes(selected, other) ? null else " +
			"if SequenceFunctions::includes(selected, more) ? more else selected", []string{"more", "other"}, ""},
		{"its own object, more refused", own + "if selected.wrong ? null else selected", []string{"other", "source"}, ""},
		// The last value of items reads more, which is no object left from trying it.
		{"its own object, more read", own + "if SequenceFunctions::includes(selected, more) ? null else selected", []string{"more", "other", "source"}, "more"},
	} {
		body := "part other : Node; part more : Node { attribute :>> wrong = true; } part items : Node [*] = " + tc.value +
			"; part selected : Node [*] :> items default null; part source : Node [1] :> items :> selected;"
		for _, order := range readOrders([]string{"items", "selected", "source"}) {
			for _, short := range []int{0, 1} {
				ctx, box, err := instantiateWithLibraries(t, "package test { part def Node { attribute wrong : ScalarValues::Boolean default false; } part def Box { "+body+" } }", "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				before := len(ctx.instances)
				ctx.SetMaxInstances(before + len(tc.live) - short)
				for _, name := range order {
					fv, err := box.GetFeatureValue(ctx, name)
					if short > 0 && !errors.Is(err, ErrInstanceLimitExceeded) || short == 0 && err != nil {
						t.Errorf("%s: read order %v, room for %d: %s = %v, %v", tc.name, order, len(tc.live)-short, name, fv, err)
					}
				}
				if short > 0 {
					continue
				}
				live := map[int64]bool{box.ID: true}
				for _, name := range tc.live {
					for _, id := range heldObjects(box.FeatureValues[name].HeldValue()) {
						live[id] = true
					}
				}
				if len(live) != before+len(tc.live) || !maps.Equal(live, liveIDs(ctx)) {
					t.Errorf("%s: read order %v: live %v, want the box with %v: %v", tc.name, order, liveIDs(ctx), tc.live, live)
				}
				// Read by items for source's own object to be in it, more is made after that object, not in a try before it.
				if tc.readLast != "" {
					source, last := heldObjects(box.FeatureValues["source"].HeldValue()), heldObjects(box.FeatureValues[tc.readLast].HeldValue())
					if len(source) != 1 || len(last) != 1 || last[0] <= source[0] {
						t.Errorf("%s: read order %v: %s is %v, want it made after source, %v", tc.name, order, tc.readLast, last, source)
					}
				}
			}
		}
	}
}

func liveIDs(ctx *Context) map[int64]bool {
	live := make(map[int64]bool, len(ctx.instances))
	for id := range ctx.instances {
		live[id] = true
	}
	return live
}

// Where no value of the required feature agrees with the collection above reading the `default null` one, each
// feature reports it on every read.
func TestRuntimeRobustnessDefaultedSubsetWithoutAConsistentValue(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]error{
		"if SequenceFunctions::isEmpty(selected) ? other else null":                                                               ErrCyclicFeatureValue,
		"if SequenceFunctions::includes(selected, other) ? null else if SequenceFunctions::isEmpty(selected) ? source else other": ErrCyclicFeatureValue,
		"(source, selected)": ErrUniquenessViolation,
	} {
		body := "part other : Node; part items : Node [*] = " + value + "; part selected [*] :> items default null; part source : Node [1] :> items :> selected;"
		for _, order := range readOrders([]string{"items", "selected", "source"}) {
			ctx, box, err := instantiateWithLibraries(t, "package test { part def Node; part def Box { "+body+" } }", "test::Box")
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			for _, name := range slices.Concat(order, order) {
				if fv, err := box.GetFeatureValue(ctx, name); !errors.Is(err, want) {
					t.Errorf("%s: read order %v: %s = %v, %v, want %v", value, order, name, fv, err, want)
				}
			}
		}
	}
}

// A known limit, not intended behaviour: source = more agrees with this collection, but it lists more only while
// `selected` holds that very object, which the search does not try. The features report the cycle, never a wrong value.
func TestRuntimeRobustnessDefaultedSubsetKnownLimitValueNotFound(t *testing.T) {
	t.Parallel()
	const body = "part other : Node [1]; part more : Node [1]; part items : Node [*] = if SequenceFunctions::includes(selected, more) ? more else " +
		"if SequenceFunctions::isEmpty(selected) ? other else null; part selected [*] :> items default null; part source : Node [1] :> items :> selected;"
	for _, order := range readOrders([]string{"items", "selected", "source", "other", "more"}) {
		ctx, box, err := instantiateWithLibraries(t, "package test { part def Node; part def Box { "+body+" } }", "test::Box")
		if err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		for _, name := range slices.Concat(order, order) {
			var want error
			if name != "other" && name != "more" {
				want = ErrCyclicFeatureValue
			}
			if fv, err := box.GetFeatureValue(ctx, name); !errors.Is(err, want) {
				t.Errorf("read order %v: %s = %v, %v, want %v", order, name, fv, err, want)
			}
		}
	}
}

// A required feature refused the value it draws reports the object limit its own object meets: the value given up
// is undone once, leaving nothing journaled.
func TestRuntimeRobustnessDefaultedSubsetGivenUpAtTheObjectLimit(t *testing.T) {
	t.Parallel()
	for _, value := range []string{
		"(other, selected)",
		"if SequenceFunctions::isEmpty(selected) ? other else null",
		"if SequenceFunctions::isEmpty(selected) ? other else more",
	} {
		for _, first := range []string{"items", "selected", "source"} {
			body := "part other : Node; part more : Node; part items : Node [*] = " + value + "; part selected [*] :> items default null; part source : Node [1] :> items :> selected;"
			ctx, box, err := instantiateWithLibraries(t, "package test { part def Node; part def Box { "+body+" } }", "test::Box")
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			// Room for other alone.
			ctx.SetMaxInstances(len(ctx.instances) + 1)
			if fv, err := box.GetFeatureValue(ctx, first); !errors.Is(err, ErrInstanceLimitExceeded) {
				t.Errorf("%s: %s at the limit = %v, %v, want ErrInstanceLimitExceeded", value, first, fv, err)
			}
			if ctx.journals != 0 || len(ctx.journalWrites) != 0 {
				t.Errorf("%s: %s left %d journals and %d entries open", value, first, ctx.journals, len(ctx.journalWrites))
			}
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

// A collection reached while one value is tried is there for those tried after it, so a value far along a large one is
// found within the step limit, and one agreeing with none of its values is a cycle, not a limit met.
func TestRuntimeRobustnessDefaultedSubsetTriesEachValueOfALargeCollection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, value, drawn string }{
		{"a value after it", "if SequenceFunctions::isEmpty(selected) ? (pool, ok) else if SequenceFunctions::includes(selected, ok) ? ok else null", "ok"},
		{"its last value", "if SequenceFunctions::isEmpty(selected) ? pool else if SequenceFunctions::includes(selected, pool#(N)) ? pool#(N) else null", "pool#(N)"},
		{"a value after it, reached in a try", "if SequenceFunctions::isEmpty(selected) ? other else if SequenceFunctions::includes(selected, other) ? (pool, ok) else " +
			"if SequenceFunctions::includes(selected, ok) ? ok else null", "ok"},
		{"its last value, reached in a try", "if SequenceFunctions::isEmpty(selected) ? other else if SequenceFunctions::includes(selected, other) ? pool else " +
			"if SequenceFunctions::includes(selected, pool#(N)) ? pool#(N) else null", "pool#(N)"},
		{"none", "if SequenceFunctions::isEmpty(selected) ? pool else null", ""},
		{"none, reached in a try", "if SequenceFunctions::isEmpty(selected) ? other else if SequenceFunctions::includes(selected, other) ? pool else null", ""},
	} {
		for _, size := range []string{"92", "500", "2000"} {
			t.Run(tc.name+" of "+size, func(t *testing.T) {
				t.Parallel()
				sized := strings.NewReplacer("#(N)", "#("+size+")")
				body := "part pool : Node [" + size + "]; part other : Node; part ok : Node; part items : Node [*] = " + sized.Replace(tc.value) +
					"; part selected [*] :> items default null; part source : Node [1] :> items :> selected;"
				if tc.drawn != "" {
					body += " attribute drawn : ScalarValues::Boolean = source == " + sized.Replace(tc.drawn) + ";"
				}
				for _, order := range readOrders([]string{"items", "selected", "source"}) {
					ctx, box, err := instantiateWithLibraries(t, "package test { part def Node; part def Box { "+body+" } }", "test::Box")
					if err != nil {
						t.Fatalf("instantiate: %v", err)
					}
					if tc.drawn == "" {
						for _, name := range order {
							if fv, err := box.GetFeatureValue(ctx, name); !errors.Is(err, ErrCyclicFeatureValue) {
								t.Errorf("read order %v: %s = %v, %v, want %v", order, name, fv, err, ErrCyclicFeatureValue)
							}
						}
						continue
					}
					held := map[string]string{}
					for _, name := range append(order, "drawn") {
						fv, err := box.GetFeatureValue(ctx, name)
						if err != nil {
							t.Fatalf("read order %v: read %s: %v", order, name, err)
						}
						held[name] = FormatValue(fv.HeldValue())
					}
					if want := "[" + held["source"] + "]"; held["drawn"] != "true" || held["items"] != want || held["selected"] != want {
						t.Errorf("read order %v: %v, want source to be %s and both collections to hold it", order, held, tc.drawn)
					}
				}
			})
		}
	}
}

// The step limit bounds the search for a value in three ways: listing the collection, a step for each value given up,
// and what trying those spends together, which an expression going over the collection for each value reaches first.
func TestRuntimeRobustnessDefaultedSubsetSearchEndsAtTheStepLimit(t *testing.T) {
	t.Parallel()
	const (
		each  = "if SequenceFunctions::isEmpty(selected) ? (pool, ok) else if pool->ControlFunctions::exists { in x : Node; SequenceFunctions::includes(selected, x) } ? null else selected"
		first = "if SequenceFunctions::isEmpty(selected) ? (pool, ok) else if SequenceFunctions::includes(selected, ok) ? ok else null"
		tried = "if SequenceFunctions::isEmpty(selected) ? other else if SequenceFunctions::includes(selected, other) ? (pool, ok) else if SequenceFunctions::includes(selected, ok) ? ok else null"
	)
	for _, tc := range []struct {
		name, value string
		size        int
		want        error
	}{
		{"goes over 100 for each", each, 100, nil},
		{"goes over 500 for each", each, 500, nil},
		{"goes over 600 for each", each, 600, ErrStepLimitExceeded},
		{"goes over 3000 for each", each, 3000, ErrStepLimitExceeded},
		{"lists 4900 at first", first, 4900, nil},
		{"lists 5100 at first", first, 5100, ErrStepLimitExceeded},
		{"lists 9900 at first", first, 9900, ErrStepLimitExceeded},
		{"lists 12000 at first", first, 12000, ErrStepLimitExceeded},
		{"lists 9900 in a try", tried, 9900, nil},
		{"lists 12000 in a try", tried, 12000, ErrStepLimitExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, box, err := instantiateWithLibraries(t, fmt.Sprintf("package test { part def Node; part def Box { part pool : Node [%d]; part ok : Node; part other : Node; part items : Node [*] = %s; "+
				"part selected [*] :> items default null; part source : Node [1] :> items :> selected; attribute drawn : ScalarValues::Boolean = source == ok; } }", tc.size, tc.value), "test::Box")
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			if fv, err := box.GetFeatureValue(ctx, "source"); !errors.Is(err, tc.want) {
				t.Fatalf("source = %v, %v, want error %v", fv, err, tc.want)
			}
			if tc.want != nil {
				return
			}
			if fv, err := box.GetFeatureValue(ctx, "drawn"); err != nil || FormatValue(fv.HeldValue()) != "true" {
				t.Errorf("drawn = %v, %v, want source to be the value after the collection", fv, err)
			}
		})
	}
}

// Memory allocated for a required feature drawing from a collection grows with the collection, not with its square.
func TestRuntimeRobustnessDefaultedSubsetCostGrowsWithTheCollection(t *testing.T) {
	for name, value := range map[string]string{
		"reached in a try":          "if SequenceFunctions::isEmpty(selected) ? other else pool",
		"listed from the first":     "if SequenceFunctions::isEmpty(selected) ? (other, pool) else pool",
		"each value tried and none": "if SequenceFunctions::isEmpty(selected) ? other else if SequenceFunctions::includes(selected, other) ? pool else null",
	} {
		var last uint64
		for _, size := range []int{1000, 2000, 4000, 8000} {
			ctx, box, err := instantiateWithLibraries(t, fmt.Sprintf("package test { part def Node; part def Box { part other : Node; part pool : Node [%d]; part items : Node [*] = %s; "+
				"part selected [*] :> items default null; part source : Node [1] :> items :> selected; } }", size, value), "test::Box")
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			if _, err = box.GetFeatureValue(ctx, "source"); err != nil && !errors.Is(err, ErrCyclicFeatureValue) {
				t.Errorf("%s: source with %d: %v", name, size, err)
			}
			runtime.ReadMemStats(&after)
			grown := after.TotalAlloc - before.TotalAlloc
			if last != 0 && grown > 3*last {
				t.Errorf("%s: reading source allocated %d bytes with %d values, %d with half of them", name, grown, size, last)
			}
			last = grown
		}
	}
}

// A write to the required feature, or to one beside it, is one the `default null` feature above it holds the
// result of, as it held the required feature before, whichever was read first.
func TestRuntimeRobustnessDefaultedSubsetOfBoundCollectionRewritten(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, value, write, items string }{
		{"the required feature", "source", "source", "[s]"},
		{"the required feature beside another", "(other, selected)", "source", "[o, s]"},
		{"another", "(other, selected)", "other", "[o, s]"},
		{"another beside the required feature", "(source, other)", "other", "[s, o]"},
	} {
		body := "part y : Node; part other : Node; part items : Node [*] = " + tc.value + "; part selected [*] :> items default null; part source : Node [1] :> items :> selected;"
		for _, order := range readOrders([]string{"items", "selected", "source", "other"}) {
			check := func(when string, held map[string]string) {
				items := strings.NewReplacer("s", held["source"], "o", held["other"]).Replace(tc.items)
				if held["items"] != items || held["selected"] != "["+held["source"]+"]" || held["source"] == held["other"] {
					t.Errorf("%s: read order %v, %s the write: %v, want items = %s and selected holding source", tc.name, order, when, held, items)
				}
			}
			check("before", readsOfBox(t, body, order, nil))
			held := readsOfBox(t, body, append(slices.Clone(order), "y"), func(ctx *Context, box *Instance) {
				y, err := box.GetFeatureValue(ctx, "y")
				if err != nil {
					t.Fatalf("read y: %v", err)
				}
				if err := box.SetFeatureValue(ctx, tc.write, y.HeldValue()); err != nil {
					t.Fatalf("write %s: %v", tc.write, err)
				}
			})
			if held[tc.write] != held["y"] {
				t.Errorf("%s: read order %v: %s = %s after the write, want %s", tc.name, order, tc.write, held[tc.write], held["y"])
			}
			check("after", held)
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
