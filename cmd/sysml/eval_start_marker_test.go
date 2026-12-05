package main

import "testing"

// A `first step;` marker is a Membership of the action it names and hides none: the
// action is read through the marker's name whether its body declares or inherits it.
func TestEvalReadsTheActionAStartMarkerNames(t *testing.T) {
	binary := buildCLI(t)
	for name, model := range map[string]string{
		"owned": `package P {
    action def Derived { action step { attribute x = 5; } first step; }
    action d : Derived;
}`,
		"inherited": `package P {
    action def Base { action step { attribute x = 5; } }
    action def Derived :> Base { first step; }
    action d : Derived;
}`,
	} {
		t.Run(name, func(t *testing.T) {
			wantReport(t, check(t, binary, model, "-e", "P::d.step.x"), 0, "= 5")
		})
	}
}
