package runtime

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// TestRuntimeRobustnessSubsettedPool covers a subsetting feature drawing its values from what it
// subsets (KerML 1.1 §7.3.4.4), objects or values: too few there is a multiplicity violation; a write redraws it.
func TestRuntimeRobustnessSubsettedPool(t *testing.T) {
	t.Parallel()
	t.Run("under-populated subsetted collection is a multiplicity violation", testSubsettedPoolTooSmall)
	t.Run("a write to the subsetted collection redraws the subsetter", testSubsettedPoolRewritten)
	t.Run("too few subsetted values is a multiplicity violation", testSubsettedValuesTooFew)
	t.Run("a value the subsetter's type does not admit is not drawn", testSubsettedValueOfOtherType)
	t.Run("a write to the subsetted values redraws the subsetter", testSubsettedValuesRewritten)
	t.Run("a subsetted feature holding a default lends no value", testSubsettedDefaultNoPool)
	t.Run("a nonunique subsetter draws every occurrence", testSubsettedNonuniqueOccurrences)
	t.Run("false and 0 are two values to draw", testSubsettedFalseAndZero)
	t.Run("a value is drawn no more times than each subsetted feature holds it", testSubsettedOccurrencesOfEach)
	t.Run("a subsetted feature valued by its subsetter reads in either order", testSubsettedValuedBySubsetter)
	t.Run("a value that reads its subsetter to pick another object holds it in either order", testSubsettedValuePicksAnother)
	t.Run("a data subsetter valuing what it subsets is a cycle", testSubsettedValueCycle)
	t.Run("a subsetter named by a value draws again once that value is rewritten", testSubsettedValuedBySubsetterRewritten)
	t.Run("a subsetter named by a value stays among its values when another of them is rewritten", testSubsettedValuedBySubsetterMemberRewritten)
	t.Run("a subsetter draws again once the value naming it turns to a branch that does not", testSubsettedValueTurnsFromSubsetter)
	t.Run("a subsetter of the value naming it and of another feature is a multiplicity violation in either order", testSubsettedValuedBySubsetterAndAnother)
	t.Run("an optional or referential subsetter valuing what it subsets is a cycle on every read", testSubsettedValueCycleMakesNoObject)
	t.Run("an optional subsetter holding an object valuing what it subsets reads in every order", testSubsettedValuedByOptionalHoldingAnObject)
	t.Run("a lazily held collection populated from below is not listed", testSubsettedLazyPopulatedBelow)
	t.Run("a subsetter defaulting to no value below an empty feature is empty", testSubsettedDefaultingEmptyBelowEmpty)
	t.Run("a subsetter whose body supersedes its inherited value below an empty feature is a cycle", testSubsettedRedefinedBodyBelowEmpty)
	t.Run("a value no draw of the subsetter it reads agrees with is reported on every read", testSubsettedValueDisagrees)
}

const subsettedOccurrences = `package P {
	private import ScalarValues::*;
	part def Holder {
		attribute source : Integer [2] nonunique = (1, 1);
		attribute target : Integer [2] nonunique :> source;
		attribute mixed [2] = (false, 0);
		attribute both [2] :> mixed;
		attribute xs : Integer [3] nonunique = (1, 1, 3);
		attribute ys : Integer [3] nonunique = (1, 2, 3);
		attribute common : Integer [2] nonunique :> xs, ys;
	}
}`

func occurrencesRead(t *testing.T, name string) []Value {
	t.Helper()
	idx, _, ctx := buildRuntimeWithLibraries(t, "<subsetted-occurrences>", parseAndBuild(t, subsettedOccurrences))
	inst, err := ctx.Instantiate(oneSymbol(t, idx, "P::Holder"))
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	fv, err := inst.GetFeatureValue(ctx, name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return elementsOf(fv.HeldValue())
}

func testSubsettedNonuniqueOccurrences(t *testing.T) {
	if got := occurrencesRead(t, "target"); len(got) != 2 || FormatValue(got[0]) != "1" || FormatValue(got[1]) != "1" {
		t.Errorf("target = %v, want (1, 1), both occurrences source holds", got)
	}
}

func testSubsettedOccurrencesOfEach(t *testing.T) {
	if got := occurrencesRead(t, "common"); len(got) != 2 || FormatValue(got[0]) != "1" || FormatValue(got[1]) != "3" {
		t.Errorf("common = %v, want (1, 3): ys holds 1 once", got)
	}
}

func testSubsettedFalseAndZero(t *testing.T) {
	if got := occurrencesRead(t, "both"); len(got) != 2 || FormatValue(got[0]) != "false" || FormatValue(got[1]) != "0" {
		t.Errorf("both = %v, want (false, 0)", got)
	}
}

const subsettedValues = `package P {
	private import ScalarValues::*;
	part def Holder {
		attribute one : Integer [1] = 1;
		attribute two : Integer [2] :> one;
		attribute rl : Real = 4.5;
		attribute ri : Integer [1] :> rl;
		attribute coll : Integer [0..*] = (1, 2);
		attribute pick : Integer [1] :> coll;
		attribute d : Integer default 5;
		attribute e : Integer [0..1] :> d;
	}
}`

func subsettedValuesHolder(t *testing.T) (*Context, *Instance) {
	t.Helper()
	idx, _, ctx := buildRuntimeWithLibraries(t, "<subsetted-values>", parseAndBuild(t, subsettedValues))
	inst, err := ctx.Instantiate(oneSymbol(t, idx, "P::Holder"))
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	return ctx, inst
}

func testSubsettedValuesTooFew(t *testing.T) {
	ctx, inst := subsettedValuesHolder(t)
	if fv, err := inst.GetFeatureValue(ctx, "two"); !errors.Is(err, ErrMultiplicityViolation) {
		t.Fatalf("two = %v, %v; want %v", fv, err, ErrMultiplicityViolation)
	}
}

func testSubsettedValueOfOtherType(t *testing.T) {
	ctx, inst := subsettedValuesHolder(t)
	if fv, err := inst.GetFeatureValue(ctx, "ri"); !errors.Is(err, ErrMultiplicityViolation) {
		t.Fatalf("ri = %v, %v; want %v, 4.5 being no Integer", fv, err, ErrMultiplicityViolation)
	}
}

func testSubsettedValuesRewritten(t *testing.T) {
	ctx, inst := subsettedValuesHolder(t)
	read := func() Value {
		fv, err := inst.GetFeatureValue(ctx, "pick")
		if err != nil {
			t.Fatalf("pick: %v", err)
		}
		return fv.HeldValue()
	}
	if pick := read(); !ctx.equalValues(pick, integerValue(1)) {
		t.Fatalf("pick = %s, want 1, the first value coll holds", FormatValue(pick))
	}
	if err := inst.SetFeatureValue(ctx, "coll", sequenceOf([]Value{integerValue(3), integerValue(2)})); err != nil {
		t.Fatalf("write coll: %v", err)
	}
	if pick := read(); !ctx.equalValues(pick, integerValue(3)) {
		t.Errorf("pick = %s after coll := (3, 2), want 3, the first value coll now holds", FormatValue(pick))
	}
}

func testSubsettedDefaultNoPool(t *testing.T) {
	ctx, inst := subsettedValuesHolder(t)
	fv, err := inst.GetFeatureValue(ctx, "e")
	if err != nil {
		t.Fatalf("e: %v", err)
	}
	if got := elementsOf(fv.HeldValue()); len(got) != 0 && got[0].Kind != ValUndetermined {
		t.Errorf("e = %s, want no value: d holds only a default", FormatValue(fv.HeldValue()))
	}
}

const subsettedPoolTooSmall = `package P {
	item def Node;
	part def Holder {
		item x : Node;
		item coll : Node [1] = x;
		item two : Node [2] :> coll;
	}
}`

func testSubsettedPoolTooSmall(t *testing.T) {
	idx, _, ctx := buildRuntime(t, "<subsetted-pool-too-small>", parseAndBuild(t, subsettedPoolTooSmall))
	inst, err := ctx.Instantiate(oneSymbol(t, idx, "P::Holder"))
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	fv, err := inst.GetFeatureValue(ctx, "two")
	if !errors.Is(err, ErrMultiplicityViolation) {
		t.Fatalf("two = %v, %v; want %v", fv, err, ErrMultiplicityViolation)
	}
	coll, err := inst.GetFeatureValue(ctx, "coll")
	if err != nil || len(elementsOf(coll.HeldValue())) != 1 {
		t.Errorf("coll = %v, %v; want the one object it declares", coll, err)
	}
}

const subsettedPoolRewritten = `package P {
	item def Node;
	part def Holder {
		item x : Node;
		item y : Node;
		item z : Node;
		item coll : Node [0..*] = (x, y);
		item pick : Node [1] :> coll;
	}
}`

func testSubsettedPoolRewritten(t *testing.T) {
	idx, _, ctx := buildRuntime(t, "<subsetted-pool-rewritten>", parseAndBuild(t, subsettedPoolRewritten))
	inst, err := ctx.Instantiate(oneSymbol(t, idx, "P::Holder"))
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	object := func(name string) Value {
		fv, err := inst.GetFeatureValue(ctx, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return fv.HeldValue()
	}
	x, y, z := object("x"), object("y"), object("z")
	if pick := object("pick"); !ctx.equalValues(pick, x) {
		t.Fatalf("pick = %s, want x, the first value coll holds", FormatValue(pick))
	}
	if err := inst.SetFeatureValue(ctx, "coll", sequenceOf([]Value{z, y})); err != nil {
		t.Fatalf("write coll: %v", err)
	}
	pick := object("pick")
	if !ctx.equalValues(pick, z) {
		t.Errorf("pick = %s after coll := (z, y), want z, the first value coll now holds", FormatValue(pick))
	}
	if ctx.equalValues(pick, x) {
		t.Errorf("pick still holds x, which coll no longer holds")
	}
}

const subsettedValuedBySubsetter = `package P {
	part def Node;
	part def Holder {
		part components : Node [*] = myComponent;
		part myComponent [1] subsets components;
		part x : Node;
		part members : Node [*] = (x, extra);
		part extra [1] subsets members;
		part y : Node;
		part chosen : Node [*] = if sel == x ? x else y;
		part sel [1] subsets chosen;
		attribute flag : ScalarValues::Boolean = true;
		part switched : Node [*] = if flag ? picked else x;
		part picked [1] subsets switched;
		attribute vals : ScalarValues::Integer [*] = (1, pick);
		attribute pick : ScalarValues::Integer [1] :> vals;
	}
}`

// testSubsettedValuedBySubsetter reads a subsetted feature whose value is its own subsetter before
// and after that subsetter: neither order is a cycle, and both hold the one object the subsetter makes.
func testSubsettedValuedBySubsetter(t *testing.T) {
	for _, order := range [][2]string{{"components", "myComponent"}, {"myComponent", "components"}, {"members", "extra"}, {"extra", "members"}} {
		t.Run(order[0]+" first", func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<subsetted-valued-by-subsetter>", parseAndBuild(t, subsettedValuedBySubsetter))
			inst, err := ctx.Instantiate(oneSymbol(t, idx, "P::Holder"))
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			held := map[string][]Value{}
			for _, name := range order {
				fv, err := inst.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				held[name] = elementsOf(fv.HeldValue())
			}
			subsetted, subsetter := held["components"], held["myComponent"]
			if subsetted == nil {
				subsetted, subsetter = held["members"], held["extra"]
			}
			if len(subsetter) != 1 || subsetter[0].Kind != ValInstance {
				t.Fatalf("subsetter = %v, want one object", subsetter)
			}
			if len(subsetted) == 0 || !ctx.equalValues(subsetted[len(subsetted)-1], subsetter[0]) {
				t.Errorf("subsetted = %v, want it to end with the subsetter's object %s", subsetted, FormatValue(subsetter[0]))
			}
		})
	}
}

// testSubsettedValueCycle reads a feature valued by a data subsetter, which makes no value of its
// own and can only draw from that feature: the dependency is a real cycle, reported as one by both
// features whichever is read first, on every read.
func testSubsettedValueCycle(t *testing.T) {
	for _, order := range [][]string{{"vals", "pick"}, {"pick", "vals"}} {
		t.Run(order[0]+" first", func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<subsetted-value-cycle>", parseAndBuild(t, subsettedValuedBySubsetter))
			inst, err := ctx.Instantiate(oneSymbol(t, idx, "P::Holder"))
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			for read := 1; read <= 3; read++ {
				for _, name := range order {
					if fv, err := inst.GetFeatureValue(ctx, name); !errors.Is(err, ErrCyclicFeatureValue) {
						t.Errorf("read %d: %s = %v, %v; want %v", read, name, fv, err, ErrCyclicFeatureValue)
					}
				}
			}
		})
	}
}

// testSubsettedValuePicksAnother reads a feature whose value tests its subsetter and names another
// object: in either order the feature holds that object and the subsetter draws it.
func testSubsettedValuePicksAnother(t *testing.T) {
	for _, order := range [][2]string{{"chosen", "sel"}, {"sel", "chosen"}} {
		t.Run(order[0]+" first", func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<subsetted-value-picks-another>", parseAndBuild(t, subsettedValuedBySubsetter))
			inst, err := ctx.Instantiate(oneSymbol(t, idx, "P::Holder"))
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			object := func(name string) Value {
				fv, err := inst.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				return fv.HeldValue()
			}
			object(order[0])
			object(order[1])
			y := object("y")
			if got := object("sel"); !ctx.equalValues(got, y) {
				t.Errorf("sel = %s, want y, the one object chosen holds", FormatValue(got))
			}
			if got := elementsOf(object("chosen")); len(got) != 1 || !ctx.equalValues(got[0], y) {
				t.Errorf("chosen = %v, want y alone", got)
			}
		})
	}
}

// testSubsettedValuedBySubsetterRewritten writes the subsetted feature after either read order:
// the subsetter then holds what the feature now holds, not the object it made for the old value.
func testSubsettedValuedBySubsetterRewritten(t *testing.T) {
	for _, order := range [][2]string{{"components", "myComponent"}, {"myComponent", "components"}} {
		t.Run(order[0]+" first", func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<subsetted-valued-by-subsetter-rewritten>", parseAndBuild(t, subsettedValuedBySubsetter))
			inst, err := ctx.Instantiate(oneSymbol(t, idx, "P::Holder"))
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			object := func(name string) Value {
				fv, err := inst.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				return fv.HeldValue()
			}
			object(order[0])
			object(order[1])
			x := object("x")
			if err := inst.SetFeatureValue(ctx, "components", sequenceOf([]Value{x})); err != nil {
				t.Fatalf("write components: %v", err)
			}
			if got := object("myComponent"); !ctx.equalValues(got, x) {
				t.Errorf("myComponent = %s after components := (x), want x, the one value components now holds", FormatValue(got))
			}
		})
	}
}

// testSubsettedValuedBySubsetterMemberRewritten rewrites x, which members' value names beside the
// subsetter: in either read order members then holds the new x and the object the subsetter held before.
func testSubsettedValuedBySubsetterMemberRewritten(t *testing.T) {
	for _, order := range [][2]string{{"members", "extra"}, {"extra", "members"}} {
		t.Run(order[0]+" first", func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<subsetted-valued-by-subsetter-member-rewritten>", parseAndBuild(t, subsettedValuedBySubsetter))
			inst, err := ctx.Instantiate(oneSymbol(t, idx, "P::Holder"))
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			object := func(name string) Value {
				fv, err := inst.GetFeatureValue(ctx, name)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				return fv.HeldValue()
			}
			object(order[0])
			object(order[1])
			before := object("extra")
			y := object("y")
			if err := inst.SetFeatureValue(ctx, "x", y); err != nil {
				t.Fatalf("write x: %v", err)
			}
			object(order[0])
			extra := object("extra")
			if !ctx.equalValues(extra, before) {
				t.Errorf("extra = %s after x := y, want the object it held before, %s", FormatValue(extra), FormatValue(before))
			}
			members := elementsOf(object("members"))
			if len(members) != 2 || !ctx.equalValues(members[0], y) || !ctx.equalValues(members[1], extra) {
				t.Errorf("members = %v after x := y, want y and the object extra holds, %s", members, FormatValue(extra))
			}
		})
	}
}

// testSubsettedValueTurnsFromSubsetter rewrites the condition of a value naming its subsetter in one
// branch only: in either read order, the value then holds x and the subsetter draws x from it.
func testSubsettedValueTurnsFromSubsetter(t *testing.T) {
	for _, order := range [][2]string{{"switched", "picked"}, {"picked", "switched"}} {
		for _, after := range [][2]string{{"switched", "picked"}, {"picked", "switched"}} {
			t.Run(order[0]+" first, then "+after[0]+" first", func(t *testing.T) {
				idx, _, ctx := buildRuntimeWithLibraries(t, "<subsetted-value-turns-from-subsetter>", parseAndBuild(t, subsettedValuedBySubsetter))
				inst, err := ctx.Instantiate(oneSymbol(t, idx, "P::Holder"))
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				object := func(name string) Value {
					fv, err := inst.GetFeatureValue(ctx, name)
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					return fv.HeldValue()
				}
				object(order[0])
				object(order[1])
				if err := inst.SetFeatureValue(ctx, "flag", boolValue(false)); err != nil {
					t.Fatalf("write flag: %v", err)
				}
				object(after[0])
				object(after[1])
				x := object("x")
				if got := object("picked"); !ctx.equalValues(got, x) {
					t.Errorf("picked = %s after flag := false, want x, the one object switched now holds", FormatValue(got))
				}
				if got := elementsOf(object("switched")); len(got) != 1 || !ctx.equalValues(got[0], x) {
					t.Errorf("switched = %v after flag := false, want x alone", got)
				}
			})
		}
	}
}

const subsettedValuedBySubsetterAndAnother = `package P {
	part def Node;
	part def Holder {
		part x : Node;
		part pool : Node [*] = selected;
		part fixed : Node [*] = x;
		part selected [1] subsets pool, fixed;
	}
}`

// testSubsettedValuedBySubsetterAndAnother reads a subsetter of a feature valued by it and of one
// holding another object: no value is in both, which either first read reports rather than answers.
func testSubsettedValuedBySubsetterAndAnother(t *testing.T) {
	for _, first := range []string{"selected", "pool"} {
		t.Run(first+" first", func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<subsetted-valued-by-subsetter-and-another>", parseAndBuild(t, subsettedValuedBySubsetterAndAnother))
			inst, err := ctx.Instantiate(oneSymbol(t, idx, "P::Holder"))
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			if fv, err := inst.GetFeatureValue(ctx, first); !errors.Is(err, ErrMultiplicityViolation) {
				t.Fatalf("%s = %v, %v; want %v", first, fv, err, ErrMultiplicityViolation)
			}
		})
	}
}

const subsettedValueCycleMakesNoObject = `package P {
	part def Node;
	part def Holder {
		part pool : Node [*] = s;
		part s [0..1] subsets pool;
		part x : Node;
		part listed : Node [*] = (x, r);
		ref part r [1] subsets listed;
		part many : Node [*] = m;
		part m [*] subsets many;
		part some : Node [*] = b;
		part b [0..2] subsets some;
		part any : Node [*] = n;
		part n [0..*] subsets any;
	}
}`

// testSubsettedValueCycleMakesNoObject reads a feature valued by an optional subsetter, and one valued
// by a referential subsetter, each of which makes no object: the cycle is reported in either order, each time.
func testSubsettedValueCycleMakesNoObject(t *testing.T) {
	for _, order := range [][2]string{{"pool", "s"}, {"s", "pool"}, {"listed", "r"}, {"r", "listed"}, {"many", "m"}, {"m", "many"}, {"some", "b"}, {"b", "some"}, {"any", "n"}, {"n", "any"}} {
		t.Run(order[0]+" first", func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<subsetted-value-cycle-makes-no-object>", parseAndBuild(t, subsettedValueCycleMakesNoObject))
			inst, err := ctx.Instantiate(oneSymbol(t, idx, "P::Holder"))
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			subsetted := order[0]
			if slices.Contains([]string{"s", "r", "m", "b", "n"}, subsetted) {
				subsetted = order[1]
			}
			for read := 1; read <= 3; read++ {
				for _, name := range order {
					fv, err := inst.GetFeatureValue(ctx, name)
					if name == subsetted && !errors.Is(err, ErrCyclicFeatureValue) {
						t.Errorf("read %d: %s = %v, %v; want %v", read, name, fv, err, ErrCyclicFeatureValue)
					}
					if name != subsetted && err == nil {
						t.Errorf("read %d: %s = %s, want an error rather than a value drawn from a cycle", read, name, FormatValue(fv.HeldValue()))
					}
				}
			}
		})
	}
}

// testSubsettedValuedByOptionalHoldingAnObject reads a feature valued by an optional subsetter in every order:
// one object in each where it holds one, its own or a required feature's below it, and the cycle otherwise.
func testSubsettedValuedByOptionalHoldingAnObject(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		names      []string
		cycle      bool
	}{
		{"body binding a feature, single-valued", "part pool : Node = s; part s : Node [0..1] subsets pool { attribute :>> n = 1; }", []string{"pool", "s"}, false},
		{"body binding a feature, of many", "part pool : Node [*] = s; part s : Node [0..1] subsets pool { attribute :>> n = 1; }", []string{"pool", "s"}, true},
		{"populated from below, of many", "part pool : Node [*] = s; part s : Node [0..1] subsets pool; part r : Node :> s;", []string{"pool", "s", "r"}, false},
		{"many populated from below", "part pool : Node [*] = s; part s : Node [*] subsets pool; part r : Node :> s;", []string{"pool", "s", "r"}, false},
		{"abstract populated from below", "derived abstract part pool : Node [*] = s; abstract part s :> pool; part r [1] :> s;", []string{"pool", "s", "r"}, false},
		{"referential populated from below", "part pool : Node [*] = s; ref part s : Node [*] subsets pool; part r : Node :> s;", []string{"pool", "s", "r"}, false},
		{"many that nothing populates", "part pool : Node [*] = s; part s : Node [*] subsets pool;", []string{"pool", "s"}, true},
		{"abstract that nothing populates", "derived abstract part pool : Node [*] = s; abstract part s :> pool;", []string{"pool", "s"}, true},
		{"many below a feature valued by it", "part pool : Node [*] = s; part s : Node [*] subsets pool; part r : Node :> s = pool;", []string{"pool", "s", "r"}, true},
		{"many below a feature valued by a part", "part x : Node; part pool : Node [*] = s; part s : Node [*] subsets pool; part r : Node :> s = x;", []string{"pool", "s", "r", "x"}, false},
		{"body binding a feature, populated from below", "part pool : Node [*] = s; part s : Node [0..1] subsets pool { attribute :>> n = 1; } part r : Node :> s;", []string{"pool", "s", "r"}, false},
		{"body binding a feature, below a feature valued empty", "part pool : Node [*] = s; part s : Node [0..1] subsets pool { attribute :>> n = 1; } part r : Node [*] :> s = ();", []string{"pool", "s", "r"}, true},
		{"body binding a feature, below a feature valued by an empty one", "part empty : Node [0..1]; part pool : Node [*] = s; part s : Node [0..1] subsets pool { attribute :>> n = 1; } part r : Node [0..1] :> s = empty;", []string{"pool", "s", "r"}, true},
		{"valued by a part, below a feature valued empty", "part x : Node; part pool : Node [*] = s; part s : Node [*] subsets pool = x; part r : Node [*] :> s = ();", []string{"pool", "s", "x"}, false},
		{"many below a feature valued by it and a required one", "part pool : Node [*] = s; part s : Node [*] subsets pool; part a : Node [0..1] :> s = pool; part b : Node :> s;", []string{"pool", "s", "a", "b"}, false},
		{"many below a required feature and one valued by it", "part pool : Node [*] = s; part s : Node [*] subsets pool; part b : Node :> s; part a : Node [0..1] :> s = pool;", []string{"pool", "s", "a", "b"}, false},
		{"valued by a part beside a feature valued by the collection", "part x : Node; part pool : Node [*] = s; part a : Node [*] :> pool = pool; part s : Node [*] subsets pool = x; part r : Node [*] :> s = ();", []string{"pool", "s", "a", "x"}, false},
		{"valued by a part before a feature valued by the collection", "part x : Node; part pool : Node [*] = s; part s : Node [*] subsets pool = x; part a : Node [*] :> pool = pool; part r : Node [*] :> s = ();", []string{"pool", "s", "a", "x"}, false},
		{"abstract below a feature reading another cycle and a required one", "part u : Node [*] = v; part v : Node [*] = u; part pool : Node [*] = s; abstract part s : Node [*] :> pool; part bad : Node [*] :> s = u; part good : Node [1] :> s;", []string{"pool", "s"}, true},
		{"abstract below a required feature and one reading another cycle", "part u : Node [*] = v; part v : Node [*] = u; part pool : Node [*] = s; abstract part s : Node [*] :> pool; part good : Node [1] :> s; part bad : Node [*] :> s = u;", []string{"pool", "s"}, true},
		{"many below a feature valued empty", "part pool : Node [*] = s; part s : Node [*] subsets pool; part r : Node [*] :> s = ();", []string{"pool", "s", "r"}, true},
		{"many below an optional feature", "part pool : Node [*] = s; part s : Node [*] subsets pool; part r : Node [0..1] :> s;", []string{"pool", "s"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package test { part def Node { attribute n : ScalarValues::Integer; } part def Box { " + tc.body + " } }"
			for _, order := range readOrders(tc.names) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("instantiate: %v", err)
				}
				for read := range 3 {
					var held []Value
					for _, name := range order {
						fv, err := inst.GetFeatureValue(ctx, name)
						if tc.cycle {
							if !errors.Is(err, ErrCyclicFeatureValue) {
								t.Errorf("read order %v, read %d: %s: %v, want %v", order, read, name, err, ErrCyclicFeatureValue)
							}
							continue
						}
						if err != nil {
							t.Fatalf("read order %v, read %d: %s: %v", order, read, name, err)
						}
						held = append(held, elementsOf(fv.HeldValue())...)
					}
					if !tc.cycle && (len(held) != len(order) || slices.ContainsFunc(held, func(v Value) bool { return !ctx.equalValues(v, held[0]) })) {
						t.Errorf("read order %v, read %d: held %v, want one object in each", order, read, held)
					}
				}
			}
		})
	}
}

// testSubsettedDefaultingEmptyBelowEmpty reads a collection valued by a subsetter that defaults to no value
// below a feature holding none, in every declaration and read order: each is empty, with no cycle.
func testSubsettedDefaultingEmptyBelowEmpty(t *testing.T) {
	for _, value := range []string{"default null", "default ()"} {
		for _, below := range []string{"part r : Node [*] :> s = ();", "part empty : Node [0..1]; part r : Node [*] :> s = empty;"} {
			pool, sub := "part pool : Node [*] = s;", "part s : Node [*] subsets pool "+value+";"
			for _, body := range []string{pool + sub + below, sub + pool + below, below + sub + pool} {
				src := "package test { part def Node; part def Box { " + body + " } }"
				for _, order := range readOrders([]string{"pool", "s", "r"}) {
					ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
					if err != nil {
						t.Fatalf("%s: instantiate: %v", body, err)
					}
					for _, name := range append(order, order...) {
						if fv, err := inst.GetFeatureValue(ctx, name); err != nil || !isEmptyValue(fv.HeldValue()) {
							t.Errorf("%s: read order %v: %s: %v, want no value", body, order, name, err)
						}
					}
				}
			}
		}
	}
}

// testSubsettedRedefinedBodyBelowEmpty reads a collection valued by a subsetter whose body supersedes the
// value it inherits, below a feature holding none: nothing gives it a value, so each read is the cycle.
func testSubsettedRedefinedBodyBelowEmpty(t *testing.T) {
	const body = "{ attribute :>> n = 1; } part r : Node [0..1] :> s = (); }"
	for _, value := range []string{"= x", "default x", "default null", "default ()"} {
		for _, box := range []string{
			"part def Base { part x : Node; part pool : Node [*] = s; part s : Node [0..1] subsets pool " + value + "; } part def Box :> Base { part :>> s " + body,
			"part def Base { part x : Node; part s : Node [0..1] " + value + "; } part def Box :> Base { part pool : Node [*] = s; part :>> s subsets pool " + body,
		} {
			src := "package test { part def Node { attribute n : ScalarValues::Integer; } " + box + " }"
			for _, order := range readOrders([]string{"pool", "s"}) {
				ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
				if err != nil {
					t.Fatalf("%s: instantiate: %v", box, err)
				}
				for _, name := range append(order, order...) {
					if _, err := inst.GetFeatureValue(ctx, name); !errors.Is(err, ErrCyclicFeatureValue) {
						t.Errorf("%s: read order %v: %s: %v, want %v", box, order, name, err, ErrCyclicFeatureValue)
					}
				}
			}
		}
	}
}

// testSubsettedLazyPopulatedBelow reads a collection past the element budget that a required feature below
// populates, by size and by index: neither lists its members.
func testSubsettedLazyPopulatedBelow(t *testing.T) {
	for _, read := range []struct{ expr, want string }{
		{"size(box.items)", "1000001"},
		{"box.items#(1).n", "7"},
	} {
		model, resolver, root := parseAndBuildLibraryModel(t, `package test {
			private import SequenceFunctions::*;
			part def Node { attribute n : ScalarValues::Integer = 7; }
			part def Box { part items : Node [1000001]; part lead : Node [1] :> items; }
			part box : Box;
		}`)
		ctx := NewContext(typedModel(model, resolver), DefaultMaxSteps)
		for range 2 {
			got, err := evalIn(t, ctx, resolveSymbol(t, root, "test").Scope, read.expr)
			if err != nil || FormatValue(got) != read.want {
				t.Errorf("%s = %s, %v; want %s", read.expr, FormatValue(got), err, read.want)
			}
		}
	}
}

// testSubsettedValueDisagrees reads a value that tests its subsetter and names the object the test rules
// out, whatever the subsetter draws: no value of it agrees, which each read of either reports.
func testSubsettedValueDisagrees(t *testing.T) {
	src := "package test { part def Node; part def Box { part x : Node; part y : Node; " +
		"part chosen : Node [*] = if sel == y ? x else y; part sel : Node [1] subsets chosen; } }"
	for _, order := range readOrders([]string{"chosen", "sel"}) {
		ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
		if err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		for read := range 3 {
			for _, name := range order {
				_, err := inst.GetFeatureValue(ctx, name)
				if !errors.Is(err, ErrCyclicFeatureValue) || !strings.Contains(err.Error(), "no value sel draws from it agrees with it") {
					t.Errorf("read order %v, read %d: %s: %v, want %v naming sel", order, read, name, err, ErrCyclicFeatureValue)
				}
			}
		}
	}
}
