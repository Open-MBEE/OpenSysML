package repl

import (
	"strings"
	"testing"
)

// TestValidateInstantiatesTheUsage checks that %validate creates and keeps an
// object of a usage no object is held under, so a second %validate and
// %features read the same one.
func TestValidateInstantiatesTheUsage(t *testing.T) {
	s := loadFixture(t, validateFixture)

	out := run(t, s, "%validate car")
	wantsInOrder(t, out,
		"✓ assert constraint massOk holds (on test::car ID: 1)",
		"✗ assert constraint pressureOk fails (on test::car.wheels[1] ID: 4)",
		"✗ test::car is not valid: 4 of 8 assertions fail",
	)
	wants(t, run(t, s, "%validate car"), "✓ assert constraint massOk holds (on test::car ID: 1)")
	wants(t, run(t, s, "%features car"), "ID: 1")
	if got := WorstStatus(s.ValidateObject("test::car")); got != VerdictFails {
		t.Errorf("status = %v, want fails", got)
	}
}

// TestValidateInstantiatesTheUsageAPathStartsFrom checks that a path into a usage
// instantiates the usage that holds the part and validates the part in it.
func TestValidateInstantiatesTheUsageAPathStartsFrom(t *testing.T) {
	for _, ref := range []string{"car.engine", "test::car.engine.injector"} {
		s := loadFixture(t, validateFixture)
		out := run(t, s, "%validate "+ref)
		wants(t, out, "(on test::car.engine", "ID: 3)")
		if strings.Contains(out, "massOk") {
			t.Errorf("%%validate %s swept the car's own assertion:\n%s", ref, out)
		}
		wants(t, run(t, s, "%features car"), "ID: 1")
	}
}

// TestValidateInstantiatesTheDeclarationAQualifiedNameResolvesTo checks that a
// `::` name, which names a declaration rather than a path through an object, gets
// an object of that declaration as %instantiate gives it one, not its owner's part.
func TestValidateInstantiatesTheDeclarationAQualifiedNameResolvesTo(t *testing.T) {
	s := loadFixture(t, validateFixture)
	out := run(t, s, "%validate test::car::engine")
	wants(t, out, "(on test::Car::engine ID: 1)")
	if strings.Contains(out, "test::car.engine") {
		t.Errorf("the declaration's object was reported as the car's part:\n%s", out)
	}
	wants(t, run(t, s, "%features car"), `error: no instance of "test::car"`)
}

// TestValidateDoesNotInstantiateADefinition checks that a definition, which names
// no one object, and a reference that reaches no feature are still refused, the
// latter keeping the object made to look for it.
func TestValidateDoesNotInstantiateADefinition(t *testing.T) {
	s := loadFixture(t, validateFixture)
	wants(t, run(t, s, "%validate test::Car"), `error: no instance of "test::Car" (use %instantiate first)`)
	wants(t, run(t, s, "%validate test::Car.engine"), `error: no instance of "test::Car" (use %instantiate first)`)
	if got := s.heldObjects(); got != 0 {
		t.Errorf("a refused %%validate left %d objects held", got)
	}
	wants(t, run(t, s, "%validate car.nosuch"), "error:", "nosuch")
}
