package runtime

import (
	"errors"
	"maps"
	"strings"
	"testing"
)

// A nested state's attribute reads another of that state whatever order the two are declared in
// (KerML 1.1 §7.4.11 Feature Values), so a reader and the attribute it reads hold one object.
func TestNestedStateAttributesInitializeInReadOrder(t *testing.T) {
	const results = `item def X; state def Base { attribute x : X; attribute y : X default = new X(); } `
	const machine = `state def Machine { attribute r1 : X; attribute r2 : X; entry; then s; `
	const read = `entry action { assign r1 := x; assign r2 := y; } } }`
	for name, model := range map[string]string{
		"redefining binding reads a later inherited default": machine + `state s : Base { attribute :>> x : X = y; ` + read,
		"redefining default reads a later inherited default": machine + `state s : Base { attribute :>> x : X default = y; ` + read,
		"binding declared before the default it reads":       machine + `state s { attribute x : X = y; attribute y : X default = new X(); ` + read,
		"default declared before the default it reads":       machine + `state s { attribute x : X default = y; attribute y : X default = new X(); ` + read,
		"binding declared after the default it reads":        machine + `state s { attribute y : X default = new X(); attribute x : X = y; ` + read,
		"default declared after the default it reads":        machine + `state s { attribute y : X default = new X(); attribute x : X default = y; ` + read,
		"binding reads a binding declared after it":          machine + `state s { attribute x : X = z; attribute z : X = y; attribute y : X default = new X(); ` + read,
		"state one level deeper": `state def Machine { attribute r1 : X; attribute r2 : X; entry; then o; state o { entry; then s;
			state s { attribute x : X = y; attribute y : X default = new X(); ` + read + ` }`,
	} {
		t.Run(name, func(t *testing.T) {
			data := runStateMachine(t, "Machine", "package test { "+results+model+" }").StateData()
			first, ok := data["r1"].Object()
			if second, also := data["r2"].Object(); !ok || !also || first != second {
				t.Errorf("x = %v and y = %v, want one object", data["r1"], data["r2"])
			}
		})
	}
}

// nestedAttributes are the values of the one nested state of exec that owns attributes.
func nestedAttributes(t *testing.T, exec *StateExecutor) map[string]Value {
	t.Helper()
	if len(exec.stateAttrs) != 1 {
		t.Fatalf("%d states own attributes, want 1", len(exec.stateAttrs))
	}
	for _, data := range exec.stateAttrs {
		return data
	}
	return nil
}

// objectIDs are the ids of the objects data holds, by attribute name.
func objectIDs(data map[string]Value) map[string]int64 {
	ids := map[string]int64{}
	for name, value := range data {
		if id, ok := value.Object(); ok {
			ids[name] = int64(id)
		}
	}
	return ids
}

// A nested state's attributes are valued in declaration order, a forward read valuing its
// attribute once and early, so the objects built are the ones the same body builds as a machine.
func TestNestedStateAttributesAreEvaluatedOnceAsTheMachineLevel(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want map[string]int64
	}{
		"no forward read": {
			body: `attribute a : X default = new X(); attribute b : X default = new X(); attribute c : X = a;`,
			want: map[string]int64{"a": 1, "b": 2, "c": 1},
		},
		"forward read by a binding": {
			body: `attribute x : X = y; attribute y : X default = new X(); attribute z : X default = new X();`,
			want: map[string]int64{"x": 1, "y": 1, "z": 2},
		},
		"forward read by a default": {
			body: `attribute w : X default = new X(); attribute x : X default = y; attribute y : X default = new X();
				attribute z : X default = new X();`,
			want: map[string]int64{"w": 1, "x": 2, "y": 2, "z": 3},
		},
		"forward read by two readers": {
			body: `attribute p : X default = y; attribute q : X = y; attribute y : X default = new X();
				attribute z : X default = new X();`,
			want: map[string]int64{"p": 1, "q": 1, "y": 1, "z": 2},
		},
	} {
		t.Run(name, func(t *testing.T) {
			nested := runStateMachine(t, "Machine", `package test { item def X;
				state def Machine { entry; then s; state s { `+tc.body+` } } }`)
			if got := objectIDs(nestedAttributes(t, nested)); !maps.Equal(got, tc.want) {
				t.Errorf("nested state objects = %v, want %v", got, tc.want)
			}
			machine := runStateMachine(t, "Machine", `package test { item def X;
				state def Machine { `+tc.body+` entry; then s; state s; } }`)
			if got := objectIDs(machine.StateData()); !maps.Equal(got, tc.want) {
				t.Errorf("machine objects = %v, want %v", got, tc.want)
			}
		})
	}
}

// Every nested-state attribute holds its value when the executor is built: no evaluation is
// left to a first read at run time, so a snapshot has no pending attribute to carry.
func TestNestedStateAttributesAreInitializedBeforeTheRun(t *testing.T) {
	ctx, sym := loadState(t, `package test { item def X; state def Machine { entry; then s;
		state s { attribute x : X = y; attribute w : X default = x; attribute y : X default = new X(); } } }`, "Machine")
	exec, err := newStateExecutor(ctx, sym, nil)
	if err != nil {
		t.Fatalf("newStateExecutor: %v", err)
	}
	if exec.initializingState != nil {
		t.Error("a nested state is still being initialized after newStateExecutor")
	}
	if got, want := objectIDs(nestedAttributes(t, exec)), map[string]int64{"x": 1, "w": 1, "y": 1}; !maps.Equal(got, want) {
		t.Errorf("objects before the run = %v, want %v", got, want)
	}
}

// Nested-state attributes that read each other in a cycle are a cyclic feature value, as a
// machine's are: the read neither recurses nor falls back to evaluating the default again.
func TestNestedStateAttributeCycleIsReported(t *testing.T) {
	for name, model := range map[string]string{
		"default with default": `state def Machine { entry; then s;
			state s { attribute a default = b; attribute b default = a; } }`,
		"binding with default": `state def Machine { entry; then s;
			state s { attribute a = b; attribute b default = a; } }`,
		"default with binding": `state def Machine { entry; then s;
			state s { attribute a default = b; attribute b = a; } }`,
		"self": `state def Machine { entry; then s; state s { attribute a default = a; } }`,
		"through three": `state def Machine { entry; then s;
			state s { attribute a default = b; attribute b default = c; attribute c default = a; } }`,
		"closed by a redefinition": `state def Base { attribute a default = b; attribute b default = 1; }
			state def Machine { entry; then s; state s : Base { attribute :>> b default = a; } }`,
	} {
		t.Run(name, func(t *testing.T) {
			ctx, sym := loadState(t, "package test { "+model+" }", "Machine")
			if _, err := newStateExecutor(ctx, sym, nil); !errors.Is(err, ErrCyclicFeatureValue) {
				t.Fatalf("newStateExecutor error = %v, want ErrCyclicFeatureValue", err)
			}
		})
	}
}

// Known limit, pinned and not the specified result: an enclosing body's default reads an attribute of
// a state nested in it as undetermined, so the two close no cycle and each default is evaluated once.
func TestNestedStateAttributeReadFromTheEnclosingBodyIsAKnownLimit(t *testing.T) {
	for name, tc := range map[string]struct {
		model        string
		undetermined []string
		objects      map[string]int64
	}{
		"machine default reads nested": {
			model: `state def Machine { attribute m : X default = s.a; entry; then s;
				state s { attribute a : X default = new X(); attribute z : X default = new X(); } }`,
			undetermined: []string{"m"},
			objects:      map[string]int64{"s.a": 1, "s.z": 2},
		},
		"machine default and nested default read each other": {
			model: `state def Machine { attribute m default = s.a; entry; then s;
				state s { attribute a default = m; attribute z : X default = new X(); } }`,
			undetermined: []string{"m", "s.a"},
			objects:      map[string]int64{"s.z": 1},
		},
		"enclosing state default reads nested": {
			model: `state def Machine { entry; then o; state o { attribute p : X default = s.a; entry; then s;
				state s { attribute a : X default = new X(); attribute z : X default = new X(); } } }`,
			undetermined: []string{"o.p"},
			objects:      map[string]int64{"o.s.a": 1, "o.s.z": 2},
		},
		"enclosing state default and nested default read each other": {
			model: `state def Machine { entry; then o; state o { attribute p default = s.a; entry; then s;
				state s { attribute a default = p; attribute z : X default = new X(); } } }`,
			undetermined: []string{"o.p", "o.s.a"},
			objects:      map[string]int64{"o.s.z": 1},
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, sym := loadState(t, "package test { item def X; "+tc.model+" }", "Machine")
			exec, err := newStateExecutor(ctx, sym, nil)
			if err != nil {
				t.Fatalf("newStateExecutor: %v", err)
			}
			data := exec.StateData()
			for _, key := range tc.undetermined {
				if data[key].Kind != ValUndetermined {
					t.Errorf("%s = %v, want undetermined", key, data[key])
				}
			}
			if got := objectIDs(data); !maps.Equal(got, tc.objects) {
				t.Errorf("objects = %v, want %v", got, tc.objects)
			}
		})
	}
}

// A snapshot taken once the machine has started carries every nested-state attribute's value,
// none being left pending, so restoring it brings back the objects the attributes held.
func TestNestedStateAttributesSurviveSnapshotRestore(t *testing.T) {
	ctx, sym := loadState(t, `package test { item def X; state def Machine { entry; then s;
		state s { attribute x : X = y; attribute w : X default = x; attribute y : X default = new X();
			do action { assign y := new X(); assign w := new X(); } } } }`, "Machine")
	exec, err := newStateExecutor(ctx, sym, nil)
	if err != nil {
		t.Fatalf("newStateExecutor: %v", err)
	}
	if err := exec.initialize(); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	want := map[string]int64{"s.x": 1, "s.w": 1, "s.y": 1}
	if got := objectIDs(exec.StateData()); !maps.Equal(got, want) {
		t.Fatalf("objects at start = %v, want %v", got, want)
	}
	snapshot, err := exec.snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if err := exec.RunToCompletion(); err != nil {
		t.Fatalf("run to completion: %v", err)
	}
	if got := objectIDs(exec.StateData()); maps.Equal(got, want) {
		t.Fatalf("objects after the run = %v, want them reassigned", got)
	}
	snapshot.Restore()
	if got := objectIDs(exec.StateData()); !maps.Equal(got, want) {
		t.Errorf("objects after restore = %v, want %v", got, want)
	}
}

// A value names the feature its name resolves to where it is written (KerML 1.0 §8.2.3.5), so an inherited
// one naming a package attribute does not read an attribute of that name the bodies around it declare.
func TestStateAttributeValueReadsTheFeatureItsNameResolvesTo(t *testing.T) {
	const base = `attribute g : Integer = 7; state def Base { attribute y : Integer default = g; } `
	for name, tc := range map[string]struct {
		model string
		want  map[string]string
	}{
		"nested state binding reads the default": {
			base + `state def Machine { entry; then s; state s : Base { attribute g : Integer = y; } }`,
			map[string]string{"s.g": "7", "s.y": "7"},
		},
		"nested state declares the name": {
			`attribute k = 10; state def Base { attribute a default = k; }
				state def Machine { entry; then s; state s : Base { attribute k = 99; } }`,
			map[string]string{"s.a": "10", "s.k": "99"},
		},
		"enclosing state binds the name": {
			base + `state def Machine { entry; then o; state o { attribute g = 99; entry; then s; state s : Base; } }`,
			map[string]string{"o.g": "99", "o.s.y": "7"},
		},
		"enclosing state defaults the name": {
			base + `state def Machine { entry; then o; state o { attribute g default = 99; entry; then s; state s : Base; } }`,
			map[string]string{"o.g": "99", "o.s.y": "7"},
		},
		"enclosing state binds the name a pending attribute reads": {
			base + `state def Machine { entry; then o;
				state o { attribute g = 1; entry; then s; state s : Base { attribute h = y; } } }`,
			map[string]string{"o.g": "1", "o.s.y": "7", "o.s.h": "7"},
		},
		"machine declares the name": {
			base + `state def Machine { attribute g = 99; entry; then s; state s : Base; }`,
			map[string]string{"g": "99", "s.y": "7"},
		},
		"machine binding reads the default": {
			base + `state def Machine :> Base { attribute g = y; entry; then s; state s; }`,
			map[string]string{"g": "7", "y": "7"},
		},
		"nested state binding reads the inherited binding": {
			`attribute g : Integer = 7; state def Base { attribute y : Integer = g; }
				state def Machine { entry; then s; state s : Base { attribute g : Integer = y; } }`,
			map[string]string{"s.g": "7", "s.y": "7"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, sym := loadState(t, "package test { private import ScalarValues::*; "+tc.model+" }", "Machine")
			exec, err := newStateExecutor(ctx, sym, nil)
			if err != nil {
				t.Fatalf("newStateExecutor: %v", err)
			}
			got := map[string]string{}
			for key, value := range exec.StateData() {
				got[key] = FormatValue(value)
			}
			if !maps.Equal(got, tc.want) {
				t.Errorf("attributes = %v, want %v", got, tc.want)
			}
		})
	}
}

// A name no frame holds is still read from the running machine's occurrence or the object exhibiting it,
// whatever body declares the name as another feature: an inherited default naming a port reads the bound port.
func TestStateAttributeValueReadsThePortItsNameResolvesTo(t *testing.T) {
	const head = `package test { private import ScalarValues::*;
		port def P { attribute v : Integer default = 1; }
		port def Other { attribute w : Integer default = 9; } `
	const inner = `state def Inner { attribute y default = p.v; } `
	type portCase struct{ model, key, want string }
	cases := map[string]portCase{}
	for _, typ := range []string{"P", "Integer", "Other"} {
		decl := `attribute p : ` + typ + `; `
		for bound, exhibit := range map[string]string{
			"bind":         `exhibit state m : Machine; bind m.p = q; `,
			"redefinition": `exhibit state m : Machine { port :>> p = q; } `,
		} {
			machine := func(body string) string { return `state def Machine { port p : P; ` + inner + body + ` } ` }
			tug := func(own string) string { return `part def Tug { port q : P { :>> v = 5; } ` + own + exhibit + `}` }
			name := " declares the name as " + typ + ", port bound by " + bound
			cases["inheriting state"+name] = portCase{
				machine(`entry; then s; state s : Inner { `+decl+`}`) + tug(""), "s.y", "5"}
			cases["enclosing state"+name] = portCase{
				machine(`entry; then o; state o { `+decl+`entry; then s; state s : Inner; }`) + tug(""), "o.s.y", "5"}
			cases["exhibiting part"+name] = portCase{
				machine(`entry; then s; state s : Inner;`) + tug(decl), "s.y", "5"}
		}
		cases["machine declares the name as "+typ+", port of the part"] = portCase{
			`part def Tug { port p : P { :>> v = 5; } ` + inner +
				`state def Machine { ` + decl + `entry; then s; state s : Inner; } exhibit state m : Machine; }`, "s.y", "5"}
	}
	const other = `part def Tug { port sp : P { attribute :>> v = 42; } exhibit state m : Machine { port :>> p = sp; } }`
	const plain = `part def Tug { port q : P { :>> v = 5; } exhibit state m : Machine { port :>> p = q; } }`
	const bound = `part def Tug { port q : P { :>> v = 5; } exhibit state m : Machine; bind m.p = q; }`
	inheriting := func(decl string) string {
		return `state def Machine { port p : P; ` + inner + `entry; then s; state s : Inner { ` + decl + ` } } `
	}
	enclosing := func(port, decl string) string {
		return `state def Machine { ` + port + inner + `entry; then o; state o { ` + decl + ` entry; then s; state s : Inner; } } `
	}
	cases["inheriting state, another port redefines"] = portCase{inheriting(`attribute p : Integer;`) + other, "s.y", "42"}
	cases["inheriting state binds the name, another port redefines"] = portCase{inheriting(`attribute p : Integer = 99;`) + other, "s.y", "42"}
	cases["inheriting state binds the name, port bound by bind"] = portCase{inheriting(`attribute p : Integer = 99;`) + bound, "s.y", "5"}
	cases["enclosing state, another port redefines"] = portCase{
		enclosing(`port p : P; `, `attribute p : Integer;`) + other, "o.s.y", "42"}
	cases["enclosing state binds the name, port bound by redefinition"] = portCase{
		enclosing(`port p : P; `, `attribute p : Integer = 99;`) + plain, "o.s.y", "5"}
	cases["enclosing state, the port defaults its value"] = portCase{
		enclosing(`port p : P { :>> v default = 1; } `, `attribute p : Integer;`) + plain, "o.s.y", "5"}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, tug, err := instantiateInSource(t, head+tc.model+" }", "test::Tug")
			if err != nil {
				t.Fatalf("instantiate: %v", err)
			}
			behavior, ok := tug.ExhibitedState()
			if !ok {
				t.Fatal("Tug exhibits no machine")
			}
			if got := FormatValue(behavior.State.StateData()[tc.key]); got != tc.want {
				t.Errorf("%s = %s, want %s, the bound port's value", tc.key, got, tc.want)
			}
		})
	}
	// The port and the port bound to it fix different values for one feature, a binding conflict
	// (KerML 1.0 §7.3.4.6) that only a read of the bound port reports.
	t.Run("enclosing state, the port fixes another value than the bound port", func(t *testing.T) {
		model := enclosing(`port p : P { :>> v = 1; } `, `attribute p : Integer;`) + plain
		if _, _, err := instantiateInSource(t, head+model+" }", "test::Tug"); !errors.Is(err, errBindingConflict) {
			t.Fatalf("instantiate: %v, want errBindingConflict", err)
		} else if !strings.Contains(err.Error(), "q.v") {
			t.Errorf("instantiate: %v, want the conflict at q.v", err)
		}
	})
}
