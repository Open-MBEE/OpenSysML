package runtime

import (
	"errors"
	"maps"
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

// An enclosing body's default has no value for an attribute of a state nested in it, so a nested
// default reading back closes no cycle: both stay undetermined, and no default is evaluated twice.
func TestNestedStateAttributeReadFromTheEnclosingBodyIsUndetermined(t *testing.T) {
	for name, tc := range map[string]struct{ model, outer, inner string }{
		"the machine": {
			model: `state def Machine { attribute m default = s.a; entry; then s; state s { attribute a default = m; } }`,
			outer: "m", inner: "s.a",
		},
		"the enclosing state": {
			model: `state def Machine { entry; then o; state o { attribute p default = s.a; entry; then s;
				state s { attribute a default = p; } } }`,
			outer: "o.p", inner: "o.s.a",
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, sym := loadState(t, "package test { "+tc.model+" }", "Machine")
			exec, err := newStateExecutor(ctx, sym, nil)
			if err != nil {
				t.Fatalf("newStateExecutor: %v", err)
			}
			data := exec.StateData()
			if data[tc.outer].Kind != ValUndetermined || data[tc.inner].Kind != ValUndetermined {
				t.Errorf("%s = %v and %s = %v, want both undetermined", tc.outer, data[tc.outer], tc.inner, data[tc.inner])
			}
		})
	}
}
