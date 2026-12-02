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
