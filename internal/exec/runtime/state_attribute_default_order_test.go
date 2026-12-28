package runtime

import (
	"errors"
	"testing"
)

// A default is evaluated once, when the first reader needs it, whatever slot its
// attribute holds: a redefinition is lowered after the inherited attributes that read it.
func TestStateAttributeDefaultsAreEvaluatedOnceInReadOrder(t *testing.T) {
	for name, tc := range map[string]struct {
		model   string
		objects map[string]int64
		ints    map[string]int64
	}{
		"inherited default reads the redefinition": {
			model: `state def Base { attribute a default = 1; attribute b default = a + 1; }
				state def Machine :> Base { attribute :>> a default = 5; entry; then s; state s; }`,
			ints: map[string]int64{"a": 5, "b": 6},
		},
		"inherited default reads an object-valued redefinition": {
			model: `state def Base { attribute a : X default = new X(); attribute b : X default = a; }
				state def Machine :> Base { attribute :>> a default = new X(); entry; then s; state s; }`,
			objects: map[string]int64{"a": 1, "b": 1},
		},
		"redefinition reads an own attribute": {
			model: `state def Base { attribute a : X; attribute b : X default = a; }
				state def Machine :> Base {
					attribute c : X default = new X(); attribute :>> a default = c; entry; then s; state s; }`,
			objects: map[string]int64{"a": 1, "b": 1, "c": 1},
		},
		"default reads an attribute declared after it": {
			model: `state def Machine {
				attribute b : X default = a; attribute a : X default = new X(); entry; then s; state s; }`,
			objects: map[string]int64{"a": 1, "b": 1},
		},
		"each default builds its own object": {
			model: `state def Machine {
				attribute b : X default = new X(); attribute a : X default = new X(); entry; then s; state s; }`,
			objects: map[string]int64{"b": 1, "a": 2},
		},
		"inherited default reads the package attribute a derived machine has a namesake of": {
			model: `attribute x = 1; state def Base { attribute b default = x + 1; }
				state def Machine :> Base { attribute x default = 9; entry; then s; state s; }`,
			ints: map[string]int64{"b": 2, "x": 9},
		},
		"inherited default reads the attribute it names by qualified name, not the one hiding it": {
			model: `state def Base { attribute v default = 1; attribute b default = Base::v; }
				state def Machine :> Base { attribute v default = 5; entry; then s; state s; }`,
			ints: map[string]int64{"b": 1, "v": 5},
		},
		"inherited default reads a feature of the package part a derived machine has a namesake of": {
			model: `part def P { attribute n = 4; } part x : P; state def Base { attribute b default = x.n; }
				state def Machine :> Base { attribute x default = 9; entry; then s; state s; }`,
			ints: map[string]int64{"b": 4, "x": 9},
		},
		"binding read by a redefinition follows the attribute it read before its turn": {
			model: `state def Base { attribute a default = 1; attribute b default = a; }
				state def Machine :> Base {
					attribute live = input + 1; attribute input default = 3; attribute :>> a default = live;
					entry; then s; state s { entry action { assign input := 7; } } }`,
			ints: map[string]int64{"live": 8, "input": 7, "a": 4, "b": 4},
		},
		"inherited binding reads the package attribute the default reading it is a namesake of": {
			model: `attribute c = 1; state def Base { attribute k = c + 1; }
				state def Machine :> Base { attribute c default = k; entry; then s; state s; }`,
			ints: map[string]int64{"c": 2},
		},
		"inherited default reads the hidden inherited attribute declared after it": {
			model: `state def Base { attribute b : X default = v; attribute v : X default = new X(); }
				state def Machine :> Base { attribute v : X default = new X(); entry; then s; state s; }`,
			objects: map[string]int64{"b": 1, "Base::v": 1, "v": 2},
		},
		"own default reads by qualified name the inherited attribute it hides": {
			model: `state def Base { attribute a default = 1; }
				state def Machine :> Base { attribute a default = Base::a + 1; entry; then s; state s; }`,
			ints: map[string]int64{"Base::a": 1, "a": 2},
		},
		"own default reads the hidden inherited attribute through a default its own reads": {
			model: `state def Base { attribute a default = 1; }
				state def Machine :> Base {
					attribute b default = Base::a; attribute a default = b + 1; entry; then s; state s; }`,
			ints: map[string]int64{"Base::a": 1, "b": 1, "a": 2},
		},
		"own default reads by qualified name the hidden inherited attribute, not the one declared after it": {
			model: `state def Base { attribute a default = 1; }
				state def Machine :> Base {
					attribute b default = Base::a; attribute a default = 5; entry; then s; state s; }`,
			ints: map[string]int64{"Base::a": 1, "b": 1, "a": 5},
		},
		"inherited binding reads the package attribute a pending attribute is a namesake of": {
			model: `attribute a = 100; state def Base { attribute b = a + 1; }
				state def Machine :> Base {
					attribute c default = b; attribute a default = 5; entry; then s; state s; }`,
			ints: map[string]int64{"b": 101, "c": 101, "a": 5},
		},
		"inherited binding reads a feature of the package part a pending attribute is a namesake of": {
			model: `part def P { attribute n = 4; } part x : P; state def Base { attribute b = x.n; }
				state def Machine :> Base {
					attribute c default = b; attribute x default = 9; entry; then s; state s; }`,
			ints: map[string]int64{"b": 4, "c": 4, "x": 9},
		},
		"inherited default reads the attribute redefining two bases": {
			model: `state def A { attribute a default = 1; attribute b default = a + 1; }
				state def B { attribute a default = 2; }
				state def Machine :> A, B {
					attribute a :>> A::a, B::a default = 5; entry; then s; state s; }`,
			ints: map[string]int64{"a": 5, "b": 6},
		},
		"default reads by qualified name an attribute declared after it": {
			model: `state def Machine { attribute b : X default = Machine::v; attribute v : X default = new X();
				entry; then s; state s; }`,
			objects: map[string]int64{"b": 1, "v": 1},
		},
		"inherited default reads by qualified name the hidden inherited attribute declared after it": {
			model: `state def Base { attribute b : X default = Base::v; attribute v : X default = new X(); }
				state def Machine :> Base { attribute v : X default = new X(); entry; then s; state s; }`,
			objects: map[string]int64{"b": 1, "Base::v": 1, "v": 2},
		},
		"inherited default reads the attribute redefining two bases that a namesake hides": {
			model: `state def A { attribute a default = 1; attribute b default = a + 1; }
				state def B { attribute a default = 2; }
				state def AB :> A, B { attribute a :>> A::a, B::a default = 5; }
				state def Machine :> AB { attribute a default = 9; entry; then s; state s; }`,
			ints: map[string]int64{"a": 9, "AB::a": 5, "b": 6},
		},
		"binding read by a default follows the attribute it read before its turn": {
			model: `state def Machine {
				attribute c default = b; attribute b = a + 1; attribute a default = 3;
				entry; then s; state s { entry action { assign a := 10; } } }`,
			ints: map[string]int64{"a": 10, "b": 11, "c": 4},
		},
	} {
		t.Run(name, func(t *testing.T) {
			data := runStateMachine(t, "Machine", "package test { item def X; "+tc.model+" }").StateData()
			for attr, want := range tc.objects {
				if got, ok := data[attr].Object(); !ok || got != want {
					t.Errorf("%s = %v, want object #%d", attr, data[attr], want)
				}
			}
			for attr, want := range tc.ints {
				if got := intValue(t, data, attr); got != want {
					t.Errorf("%s = %d, want %d", attr, got, want)
				}
			}
		})
	}
}

// Defaults that read each other are a cyclic feature value, not a recursion, also
// when a redefinition closes the cycle.
func TestStateAttributeDefaultCycleIsReported(t *testing.T) {
	for name, model := range map[string]string{
		"own defaults": `state def Machine {
			attribute a default = b; attribute b default = a; entry; then s; state s; }`,
		"closed by a redefinition": `state def Base { attribute a default = b; attribute b default = 1; }
			state def Machine :> Base { attribute :>> b default = a; entry; then s; state s; }`,
		"closed by a redefinition an inherited default reads": `state def Base { attribute a default = 1; attribute b default = a + 1; }
			state def Machine :> Base { attribute :>> a default = b; entry; then s; state s; }`,
	} {
		t.Run(name, func(t *testing.T) {
			ctx, sym := loadState(t, "package test { "+model+" }", "Machine")
			if _, err := newStateExecutor(ctx, sym, nil); !errors.Is(err, ErrCyclicFeatureValue) {
				t.Fatalf("newStateExecutor error = %v, want ErrCyclicFeatureValue", err)
			}
		})
	}
}

// Bindings a nested state inherits read one hidden inherited object beside an attribute
// redefining the same-named attribute of several generals, as its body keeps that one held.
func TestNestedStateBindingsShareHiddenInheritedObject(t *testing.T) {
	const generals = `item def X;
		state def A { attribute a : X default = new X(); attribute p : X = a; attribute q : X = a; }
		state def B { attribute a : X default = new X(); }
		state def C { attribute a : X default = new X(); }
		state def AB :> A, B { attribute a : X :>> A::a, B::a default = new X(); } `
	const results = `attribute r1 : X; attribute r2 : X; `
	const read = `entry action { assign r1 := p; assign r2 := q; } `
	const redefining = `attribute a : X :>> A::a, B::a default = new X(); ` + read
	for name, model := range map[string]string{
		"redefined in the state":              `state def Machine { ` + results + `entry; then s; state s : A, B { ` + redefining + `} }`,
		"redefined in the state's definition": `state def Machine { ` + results + `entry; then s; state s : AB { ` + read + `} }`,
		"state one level deeper": `state def Machine { ` + results + `entry; then o;
			state o { entry; then s; state s : A, B { ` + redefining + `} } }`,
		"state inherited from a base machine": `state def BaseMachine { ` + results + `entry; then s; state s : A, B { ` + redefining + `} }
			state def Machine :> BaseMachine;`,
		"parallel machine": `state def Machine parallel { ` + results + `state s : A, B { ` + redefining + `} state u; }`,
		"three generals": `state def Machine { ` + results + `entry; then s;
			state s : A, B, C { attribute a : X :>> A::a, B::a, C::a default = new X(); ` + read + `} }`,
		"redefinition without a default": `state def Machine { ` + results + `entry; then s;
			state s : A, B { attribute a : X :>> A::a, B::a; ` + read + `} }`,
	} {
		t.Run(name, func(t *testing.T) {
			data := runStateMachine(t, "Machine", "package test { "+generals+model+" }").StateData()
			first, ok := data["r1"].Object()
			if second, also := data["r2"].Object(); !ok || !also || first != second {
				t.Errorf("p = %v and q = %v, want one object", data["r1"], data["r2"])
			}
		})
	}
}

// An inherited default reads the attribute redefining a same-named attribute of several
// generals also where a namesake of the machine hides that attribute.
func TestInheritedDefaultReadsHiddenAttributeRedefiningSeveralGenerals(t *testing.T) {
	const reader = `state def A { attribute a default = 1; attribute b default = a + 1; } `
	const generals = `state def B { attribute a default = 2; } state def C { attribute a default = 3; }
		state def AB :> A, B { attribute a :>> A::a, B::a default = 5; } `
	const body = ` entry; then s; state s; }`
	for name, model := range map[string]string{
		"namesake without a default": reader + generals + `state def Machine :> AB { attribute a;` + body,
		"namesake one level below": reader + generals + `state def Mid :> AB;
			state def Machine :> Mid { attribute a default = 9;` + body,
		"namesake two levels below": reader + generals + `state def Mid :> AB; state def Low :> Mid;
			state def Machine :> Low { attribute a default = 9;` + body,
		"namesake between": reader + generals + `state def Mid :> AB { attribute a default = 9; }
			state def Machine :> Mid {` + body,
		"namesake from a sibling base": reader + generals + `state def S { attribute a default = 9; }
			state def Machine :> AB, S {` + body,
		"read by a binding": `state def A { attribute a default = 1; attribute b = a + 1; } ` + generals +
			`state def Machine :> AB { attribute a default = 9;` + body,
		"three generals": reader + generals + `state def ABC :> A, B, C { attribute a :>> A::a, B::a, C::a default = 5; }
			state def Machine :> ABC { attribute a default = 9;` + body,
	} {
		t.Run(name, func(t *testing.T) {
			data := runStateMachine(t, "Machine", "package test { "+model+" }").StateData()
			if got := intValue(t, data, "b"); got != 6 {
				t.Errorf("b = %d, want 6", got)
			}
		})
	}
}

// Inherited defaults and bindings read one object where the machine's attribute redefining a
// same-named attribute of several generals has no value of its own: a general's stays held.
func TestInheritedReadsShareObjectUnderValuelessRedefinitionOfSeveralGenerals(t *testing.T) {
	const others = `item def X { attribute n default = 1; }
		state def B { item a : X default = new X(); } state def C { item a : X default = new X(); } `
	const defaults = `state def A { item a : X default = new X(); item b : X default = a; item c : X default = a; } `
	const bindings = `state def A { item a : X default = new X(); item b : X = a; item c : X = a; } `
	const ab = `state def AB :> A, B { item a : X :>> A::a, B::a; } `
	const abc = `state def ABC :> A, B, C { item a : X :>> A::a, B::a, C::a; } `
	const body = ` attribute r; entry action { assign b.n := 7; assign r := c.n; } then s; state s; }`
	const namesake = `state def Machine :> AB { item a : X default = new X();`
	for name, model := range map[string]string{
		"defaults":                        defaults + ab + `state def Machine :> AB {` + body,
		"bindings":                        bindings + ab + `state def Machine :> AB {` + body,
		"redefined in the machine":        defaults + `state def Machine :> A, B { item a : X :>> A::a, B::a;` + body,
		"three generals":                  defaults + abc + `state def Machine :> ABC {` + body,
		"defaults under a namesake":       defaults + ab + namesake + body,
		"bindings under a namesake":       bindings + ab + namesake + body,
		"namesake without a default":      defaults + ab + `state def Machine :> AB { item a : X;` + body,
		"namesake between":                defaults + ab + `state def Mid :> AB { item a : X default = new X(); } state def Machine :> Mid {` + body,
		"namesake from a sibling base":    defaults + ab + `state def S { item a : X default = new X(); } state def Machine :> AB, S {` + body,
		"three generals under a namesake": defaults + abc + `state def Machine :> ABC { item a : X default = new X();` + body,
	} {
		t.Run(name, func(t *testing.T) {
			data := runStateMachine(t, "Machine", "package test { "+others+model+" }").StateData()
			first, ok := data["b"].Object()
			if second, also := data["c"].Object(); !ok || !also || first != second {
				t.Errorf("b = %v and c = %v, want one object", data["b"], data["c"])
			}
			if got := intValue(t, data, "r"); got != 7 {
				t.Errorf("c.n = %d after b.n := 7, want 7", got)
			}
		})
	}
}
