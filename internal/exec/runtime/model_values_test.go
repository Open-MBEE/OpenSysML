package runtime

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

const modelValuesSource = `package M {
    private import ScalarValues::*;
    part def Q { attribute w : Integer = 2; }
    part def P {
        attribute x : Integer;
        attribute y : Integer = x + 3;
        attribute z : Integer default 5;
        part q : Q;
        part qs : Q[2];
        action act { attribute step : Integer = 1; }
    }
    part def Sub :> P { attribute :>> x = 10; }
    abstract part def Base { attribute x : Integer; attribute y : Integer = x + 1; }
    part def Leaf :> Base { :>> x = 2; }
    part p : P { attribute :>> x = 5; }
    part holder { part inner : P { :>> x = 1; } attribute s : Integer = inner.y * 2; }
    part def Node { part child : Node[0..1]; attribute v : Integer = 1; }
    part def Bad {
        attribute u : Integer;
        attribute zero : Integer = 0;
        attribute open : Real = 10 / u;
        attribute dz : Real = 1 / zero;
        attribute a : Real = b + 1;
        attribute b : Real = a + 1;
    }
    part bad : Bad { :>> u = 0; }
    attribute top : Real = 1 / 0;
    attribute str : String = "hi";
    attribute unvalued : Integer;
    action def Act { attribute n : Integer = 1; }
    calc def Twice { in k : Integer; return : Integer = k * 2; }
}
`

// readModelValues lists what ReadModelValues visits under the root named fqn, each
// as `path = value` or `path ! error`.
func readModelValues(t *testing.T, ctx *Context, idx *symbols.Index, fqn string) []string {
	t.Helper()
	var out []string
	err := ctx.ReadModelValues(lookupOne(t, idx, fqn), func(read ModelValue) bool {
		path := strings.Join(read.Path, ".")
		if read.Err != nil {
			out = append(out, path+" ! "+read.Err.Error())
		} else {
			out = append(out, path+" = "+FormatValue(read.Value))
		}
		return true
	})
	if err != nil {
		t.Fatalf("ReadModelValues(%s): %v", fqn, err)
	}
	return out
}

// TestReadModelValuesReadsEachContextWithItsRedefinitions checks that a formula is
// evaluated where it is held, through nested and multi-valued parts.
func TestReadModelValuesReadsEachContextWithItsRedefinitions(t *testing.T) {
	ctx, idx := libraryModelContext(t, modelValuesSource)
	for fqn, want := range map[string][]string{
		"M::Q":      {"w = 2"},
		"M::P":      {"y = <undetermined>", "z = 5", "q.w = 2", "qs.w = [2, 2]"},
		"M::Sub":    {"x = 10", "y = 13", "z = 5", "q.w = 2", "qs.w = [2, 2]"},
		"M::Base":   {"y = <undetermined>"},
		"M::Leaf":   {"x = 2", "y = 3"},
		"M::p":      {"x = 5", "y = 8", "z = 5", "q.w = 2", "qs.w = [2, 2]"},
		"M::holder": {"inner.x = 1", "inner.y = 4", "inner.z = 5", "inner.q.w = 2", "inner.qs.w = [2, 2]", "s = 8"},
		"M::Node":   {"v = 1"},
		"M::str":    {` = "hi"`},
	} {
		if got := readModelValues(t, ctx, idx, fqn); !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", fqn, got, want)
		}
	}
}

// TestReadModelValuesTellsUnboundInputsFromFailures checks that an unbound input is
// undetermined while a division by zero and a cycle are errors of their own value.
func TestReadModelValuesTellsUnboundInputsFromFailures(t *testing.T) {
	ctx, idx := libraryModelContext(t, modelValuesSource)
	got := readModelValues(t, ctx, idx, "M::Bad")
	want := []string{"zero = 0", "open = <undetermined>", "dz ! ", "a ! ", "b ! "}
	if len(got) != len(want) {
		t.Fatalf("M::Bad: got %q, want prefixes %q", got, want)
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("M::Bad[%d] = %q, want prefix %q", i, got[i], want[i])
		}
	}
	for _, fragment := range []string{"division by zero", "cyclic feature value dependency"} {
		if !strings.Contains(strings.Join(got, "\n"), fragment) {
			t.Errorf("M::Bad reports no %q: %q", fragment, got)
		}
	}
	bound := strings.Join(readModelValues(t, ctx, idx, "M::bad"), "\n")
	if !strings.Contains(bound, "open ! ") || !strings.Contains(bound, "u = 0") {
		t.Errorf("M::bad binds the divisor to zero, so open must fail: %q", bound)
	}
	top := readModelValues(t, ctx, idx, "M::top")
	if len(top) != 1 || !strings.Contains(top[0], "division by zero") {
		t.Errorf("M::top = %q, want a division by zero", top)
	}
}

// TestReadModelValuesReadsBoundObjectsOfDifferentTypes checks that a part bound to
// objects of several types reads what its declared type holds across all of them and
// what a subtype adds across that subtype's objects, a failing formula among them.
func TestReadModelValuesReadsBoundObjectsOfDifferentTypes(t *testing.T) {
	ctx, idx := libraryModelContext(t, `package M {
    private import ScalarValues::*;
    part def Bare;
    part def Wheel :> Bare { attribute d : Real default = 1; }
    part def Geared :> Wheel { attribute inv : Real = 1 / d; }
    part def Spoked :> Wheel { attribute spokes : Integer = 32; part hub : Geared; }
    part def Car { part w : Wheel[3] = (new Wheel(), new Geared(d = 0), new Spoked()); }
    part def Cart { part w : Wheel[3] = (new Geared(d = 2), new Wheel(), new Geared(d = 4)); }
    part def Rack { part held : Bare[2] = (new Bare(), new Geared(d = 5)); }
}
`)
	car := readModelValues(t, ctx, idx, "M::Car")
	wantCar := []string{"w.d = [1, 0, 1]", "w.inv ! ", "w.spokes = 32", "w.hub.inv = 1.0", "w.hub.d = 1"}
	if len(car) != len(wantCar) {
		t.Fatalf("M::Car: got %q, want prefixes %q", car, wantCar)
	}
	for i := range wantCar {
		if !strings.HasPrefix(car[i], wantCar[i]) {
			t.Errorf("M::Car[%d] = %q, want prefix %q", i, car[i], wantCar[i])
		}
	}
	if !strings.Contains(car[1], "division by zero") {
		t.Errorf("M::Car reads the geared wheel's formula as %q, want a division by zero", car[1])
	}
	for fqn, want := range map[string][]string{
		"M::Cart": {"w.inv = [0.5, 0.25]", "w.d = [2, 1, 4]"},
		"M::Rack": {"held.inv = 0.2", "held.d = 5"},
	} {
		if got := readModelValues(t, ctx, idx, fqn); !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", fqn, got, want)
		}
	}
}

// TestReadModelValuesLeavesNoObjectOfADefinition checks that the object a definition
// is read through is abandoned and its identity handed back.
func TestReadModelValuesLeavesNoObjectOfADefinition(t *testing.T) {
	ctx, idx := libraryModelContext(t, modelValuesSource)
	next := ctx.ids.next
	for _, fqn := range []string{"M::P", "M::Sub", "M::Bad", "M::Node"} {
		readModelValues(t, ctx, idx, fqn)
		if ctx.ids.next != next {
			t.Errorf("reading %s took identities: next is %d, was %d", fqn, ctx.ids.next, next)
		}
		if n := len(ctx.instances); n != 0 {
			t.Errorf("reading %s left %d objects", fqn, n)
		}
		if n := len(ctx.occurrences); n != 0 {
			t.Errorf("reading %s left %d occurrences", fqn, n)
		}
	}
}

// TestModelRootIsStructureOrANamespaceLevelUsage checks that behaviors, functions,
// features nested in a definition and library declarations are not contexts.
func TestModelRootIsStructureOrANamespaceLevelUsage(t *testing.T) {
	ctx, idx := libraryModelContext(t, modelValuesSource)
	for fqn, want := range map[string]bool{
		"M::P": true, "M::p": true, "M::holder": true, "M::str": true, "M::unvalued": true,
		"M::Act": false, "M::Twice": false, "M::P::q": false, "M::P::y": false, "M": false,
		"ScalarValues::Integer": false,
	} {
		if got := ctx.ModelRoot(lookupOne(t, idx, fqn)); got != want {
			t.Errorf("ModelRoot(%s) = %v, want %v", fqn, got, want)
		}
	}
	if got := readModelValues(t, ctx, idx, "M::unvalued"); len(got) != 0 {
		t.Errorf("an attribute stating no value was read: %q", got)
	}
	if got := readModelValues(t, ctx, idx, "M::Act"); len(got) != 0 {
		t.Errorf("a behavior was read as a context: %q", got)
	}
}

// TestReadModelValueReadsOnePathOrFindsNone checks the single read against the
// walk: a path the walk visits answers the same value, any other is not found.
func TestReadModelValueReadsOnePathOrFindsNone(t *testing.T) {
	ctx, idx := libraryModelContext(t, modelValuesSource)
	read := func(fqn string, path ...string) (string, bool) {
		t.Helper()
		value, found, err := ctx.ReadModelValue(lookupOne(t, idx, fqn), path)
		if err != nil {
			t.Fatalf("ReadModelValue(%s, %v): %v", fqn, path, err)
		}
		if !found {
			return "", false
		}
		if value.Err != nil {
			return "! " + value.Err.Error(), true
		}
		return FormatValue(value.Value), true
	}
	for _, c := range []struct {
		fqn  string
		path []string
		want string
	}{
		{"M::Sub", []string{"y"}, "13"},
		{"M::Leaf", []string{"y"}, "3"},
		{"M::P", []string{"qs", "w"}, "[2, 2]"},
		{"M::holder", []string{"inner", "y"}, "4"},
	} {
		if got, found := read(c.fqn, c.path...); !found || got != c.want {
			t.Errorf("%s %v = %q (found %v), want %q", c.fqn, c.path, got, found, c.want)
		}
	}
	if got, found := read("M::Bad", "dz"); !found || !strings.Contains(got, "division by zero") {
		t.Errorf("M::Bad dz = %q (found %v), want a division by zero", got, found)
	}
	for _, c := range []struct {
		fqn  string
		path []string
	}{
		{"M::P", []string{"x"}},
		{"M::P", []string{"q"}},
		{"M::P", []string{"nope"}},
		{"M::P", []string{"act", "step"}},
		{"M::P", []string{"y", "z"}},
		{"M::str", []string{"x"}},
		{"M::P", nil},
	} {
		if got, found := read(c.fqn, c.path...); found {
			t.Errorf("%s %v was read as %q, want not found", c.fqn, c.path, got)
		}
	}
}

// TestReadModelValuesStopsWhenTheVisitorDoes checks that a false answer ends the walk.
func TestReadModelValuesStopsWhenTheVisitorDoes(t *testing.T) {
	ctx, idx := libraryModelContext(t, modelValuesSource)
	visits := 0
	if err := ctx.ReadModelValues(lookupOne(t, idx, "M::Sub"), func(ModelValue) bool {
		visits++
		return false
	}); err != nil {
		t.Fatal(err)
	}
	if visits != 1 {
		t.Errorf("visited %d values after the visitor stopped, want 1", visits)
	}
}

// TestReadModelValuesReadsEachPathOnceAcrossBoundObjects checks that a part bound to
// objects holding different features reads every path any of them holds, once and
// across them all: a formula a subtype gives an inherited attribute, one a nested
// redefinition gives a later object alone, a name two subtypes each declare, and
// a part they each declare with a type of its own.
func TestReadModelValuesReadsEachPathOnceAcrossBoundObjects(t *testing.T) {
	ctx, idx := libraryModelContext(t, `package M {
    private import ScalarValues::*;
    part def Wheel { attribute d : Real default = 1; attribute r : Real; }
    part def Geared :> Wheel { attribute :>> r = 1 / d; }
    part def Car { part w : Wheel[2] = (new Wheel(r = 3), new Geared(d = 0)); }

    part def Hub { attribute d : Real default = 1; attribute r : Real; }
    part def Axle { part hub : Hub; }
    part plain : Axle;
    part broken : Axle { :>> hub.r = 1 / 0.0; }
    part def Truck { part axles : Axle[2] = (plain, broken); }

    part def Tyre { attribute d : Real default = 1; }
    part def Slick :> Tyre { attribute k : Real = 2; }
    part def Knobbly :> Tyre { attribute k : Real = 3; }
    part def Bike { part tyres : Tyre[3] = (new Slick(), new Knobbly(), new Slick()); }

    part def Disc { attribute x : Real = 1; }
    part def Drum { attribute y : Real = 2; }
    attribute def Metric { attribute p : Real = 5; }
    attribute def Imperial { attribute q : Real = 6; }
    part def Corner;
    part def Front :> Corner { part brake : Disc; attribute size : Metric; }
    part def Rear :> Corner { part brake : Drum; attribute size : Imperial; }
    part def Van { part corners : Corner[2] = (new Front(), new Rear()); }

    part def Left :> Corner { part brake : Disc[0..1]; }
    part def Right :> Corner { part brake : Drum[0..1]; }
    part def Kart { part corners : Corner[2] = (new Left(), new Right()); }
}
`)
	for fqn, want := range map[string][]string{
		"M::Car":   {"w.d = [1, 0]", "w.r ! "},
		"M::Truck": {"axles.hub.d = [1, 1]", "axles.hub.r ! "},
		"M::Bike":  {"tyres.k = [2, 3, 2]", "tyres.d = [1, 1, 1]"},
		// A part two subtypes each declare is read by the objects it holds in each.
		"M::Van": {"corners.brake.x = 1", "corners.brake.y = 2", "corners.size.p = 5", "corners.size.q = 6"},
		// One holding no object there is read by the type each of them declares for it.
		"M::Kart": {"corners.brake.x = []", "corners.brake.y = []"},
	} {
		got := readModelValues(t, ctx, idx, fqn)
		if len(got) != len(want) {
			t.Errorf("%s: got %q, want prefixes %q", fqn, got, want)
			continue
		}
		for i := range want {
			if !strings.HasPrefix(got[i], want[i]) {
				t.Errorf("%s[%d] = %q, want prefix %q", fqn, i, got[i], want[i])
			}
			if strings.HasSuffix(want[i], "! ") && !strings.Contains(got[i], "division by zero") {
				t.Errorf("%s[%d] = %q, want a division by zero", fqn, i, got[i])
			}
		}
	}
}
