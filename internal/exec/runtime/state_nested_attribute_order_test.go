package runtime

import (
	"errors"
	"testing"
)

// A nested state's attribute reads another attribute of that state whatever order the two
// are declared in: a feature value is the value of its feature, not of a position in the
// body (KerML 1.1 §7.4.11 Feature Values), so a reader and the attribute it reads hold one object.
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

// Nested-state defaults that read each other are a cyclic feature value, not a recursion.
func TestNestedStateAttributeDefaultCycleIsReported(t *testing.T) {
	ctx, sym := loadState(t, `package test { state def Machine { entry; then s;
		state s { attribute a default = b; attribute b default = a; } } }`, "Machine")
	if _, err := newStateExecutor(ctx, sym, nil); !errors.Is(err, ErrCyclicFeatureValue) {
		t.Fatalf("newStateExecutor error = %v, want ErrCyclicFeatureValue", err)
	}
}
