package lower

import (
	"errors"
	"testing"
)

// The exported lowering entry points answer a nil symbol rather than panic on it.
func TestLoweringEntryPointsAnswerNil(t *testing.T) {
	dyn, err := ToStateSpaceDynamics(nil, nil, nil, nil)
	if dyn != nil || !errors.Is(err, ErrUnsupportedStateSpace) {
		t.Errorf("ToStateSpaceDynamics(nil) = %v, %v, want ErrUnsupportedStateSpace", dyn, err)
	}
	if kind := CalcKind(nil); kind != "calc" {
		t.Errorf("CalcKind(nil) = %q, want calc", kind)
	}
	if kind := PredicateKind(nil); kind != "requirement" {
		t.Errorf("PredicateKind(nil) = %q, want requirement", kind)
	}
}
