package repl

import (
	"strings"
	"testing"
)

// The commands that take a name read one under a model package of a library package's
// name as validation resolves it: unresolved where the model package brings no member.
func TestCommandsReadANameUnderAModelPackageOfALibraryNameAsValidationDoes(t *testing.T) {
	s := NewSession()
	s.Submit("package Other { part def Real { attribute mine = 1; } }")
	s.Submit("package ScalarValues { public import Other::Real; }")

	for _, command := range []string{"%print", "%metadata", "%instantiate"} {
		got := run(t, s, command+" ScalarValues::Integer")
		wants(t, got, "unresolved reference: ScalarValues::Integer")
	}
	got := run(t, s, "%print ScalarValues::Real")
	wants(t, got, "part def Real {", "attribute mine = 1;")
}

// A model package of a library package's name leaves evaluation its library types.
func TestEvaluationUnderAModelPackageOfALibraryNameKeepsTheLibraryTypes(t *testing.T) {
	s := NewSession()
	s.Submit("package ScalarValues { attribute def Integer; attribute def Real; }")
	s.Submit("package Use { attribute n : ScalarValues::Integer = 4; attribute x = 1 + 2; }")

	if got := run(t, s, "%eval Use::x"); !strings.Contains(got, "3") {
		t.Errorf("1 + 2 evaluates to:\n%s", got)
	}
	got := run(t, s, "%eval Use::n")
	wants(t, got, "type mismatch")
}

// A model package of a library package's name leaves an instance the library features its
// nested usages implicitly subset: they are the library's, not names read in the model.
func TestInstanceKeepsItsImpliedLibraryFeaturesBesideAModelPackageOfALibraryName(t *testing.T) {
	for _, tc := range []struct {
		name, shadow, body string
		reads              map[string]int
	}{
		{"Items", "package Items { item def Zed; }",
			"item def Fuel; part def Wheel; part def Car { part w : Wheel[2]; item f : Fuel; }",
			map[string]int{"subparts": 2, "subitems": 3}},
		{"Parts", "package Parts { part def Zed; }",
			"port def Plug; action def Drive; part def Car { port p : Plug; perform action d : Drive; }",
			map[string]int{"ownedPorts": 1, "performedActions": 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewSession()
			s.Submit(tc.shadow)
			s.Submit("package Garage { " + tc.body + " }")
			run(t, s, "%instantiate Garage::Car")
			for feature, want := range tc.reads {
				got := run(t, s, "%eval Garage::Car::"+feature)
				if n := strings.Count(got, "Instance(ID:"); n != want {
					t.Errorf("%s holds %d instances, want %d:\n%s", feature, n, want, got)
				}
			}
		})
	}
}
