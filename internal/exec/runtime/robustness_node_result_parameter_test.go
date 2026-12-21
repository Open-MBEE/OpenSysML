package runtime

import (
	"errors"
	"testing"
)

// A node that is a function may declare a `return` parameter; an action node may not, and is named in the refusal.
func TestRuntimeRobustnessNodeResultParameter(t *testing.T) {
	t.Run("use_case_node_declares_result", func(t *testing.T) {
		_, err := executeActionSource(t, "host", `package test {
			private import ScalarValues::*;
			action host {
				use case study { return r : Integer = 1; }
			}
		}`)
		if errors.Is(err, errActionResultParameter) {
			t.Fatalf("error = %v, want a use case node's result accepted", err)
		}
	})
	t.Run("action_node_declares_result", func(t *testing.T) {
		_, err := executeActionSource(t, "host", `package test {
			private import ScalarValues::*;
			action host {
				action <w> { return r : Integer = 1; }
			}
		}`)
		if !errors.Is(err, errActionResultParameter) {
			t.Fatalf("error = %v, want errActionResultParameter", err)
		}
		if want := "initialize action: action declares a return parameter: action node w declares `return r`; write `out r`"; err.Error() != want {
			t.Errorf("error = %q, want %q", err, want)
		}
	})
}
