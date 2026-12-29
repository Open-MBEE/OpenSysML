package runtime

import (
	"strings"
	"testing"
)

// TestRuntimeRobustnessBodyValueMember covers a feature chain evaluated through a feature
// valued with a `{ … }` body: a member that reads itself, and a read past a member's value.
func TestRuntimeRobustnessBodyValueMember(t *testing.T) {
	t.Run("body_member_reading_itself", testBodyMemberReadingItself)
	t.Run("member_of_a_body_members_scalar_value", testMemberOfABodyMembersScalarValue)
	t.Run("call_on_a_selection_out_of_range", testCallOnASelectionOutOfRange)
	t.Run("variant_of_a_selection", testVariantOfASelection)
}

// testCallOnASelectionOutOfRange: a member called on a value `#` selects past the last one
// reports the selection, rather than calling the member on the feature selected from.
func testCallOnASelectionOutOfRange(t *testing.T) {
	src := `
		package test {
			private import ScalarValues::*;
			calc def Seven { return : Integer = 7; }
			part holder { calc seven : Seven; }
			part def Rig { attribute called = holder#(2).seven(); }
		}
	`
	err := bodyMemberReadError(t, src, "called")
	if err == nil || !strings.Contains(err.Error(), "sequence index 2 is outside 1..1") {
		t.Errorf("expected an index out of range error, got: %v", err)
	}
}

// testVariantOfASelection: a variant is named through its variation usage, not through a
// value `#` selects from it, which is a member of what the usage selects.
func testVariantOfASelection(t *testing.T) {
	src := `
		package test {
			private import ScalarValues::*;
			part def Engine { attribute power : Integer; }
			variation part engine : Engine {
				variant part electric { attribute :>> power = 120; }
				variant part gas { attribute :>> power = 90; }
			}
			part def Rig { attribute selected = engine#(2).electric.power; }
		}
	`
	err := bodyMemberReadError(t, src, "selected")
	if err == nil || !strings.Contains(err.Error(), "variation has no variant selected: engine") {
		t.Errorf("expected a no-variant-selected error naming the variation, got: %v", err)
	}
}

// testBodyMemberReadingItself: a body member valued by a chain back to itself is a
// cyclic feature value, reported rather than recursed into.
func testBodyMemberReadingItself(t *testing.T) {
	src := `
		package test {
			part def Vehicle { part mount; }
			part vehicle : Vehicle {
				mount = { attribute a = vehicle.mount.a; };
			}
			part def Rig { attribute cyc = vehicle.mount.a; }
		}
	`
	err := bodyMemberReadError(t, src, "cyc")
	if err == nil || !strings.Contains(err.Error(), "cyclic feature value dependency: a") {
		t.Errorf("expected a cyclic feature value error naming a, got: %v", err)
	}
}

// testMemberOfABodyMembersScalarValue: the chain continues through the member's value,
// so a read past a scalar reports what that value is.
func testMemberOfABodyMembersScalarValue(t *testing.T) {
	src := `
		package test {
			part def Vehicle { part mount; }
			part vehicle : Vehicle {
				mount = { attribute b = 1; };
			}
			part def Rig { attribute past = vehicle.mount.b.c; }
		}
	`
	err := bodyMemberReadError(t, src, "past")
	if err == nil || !strings.HasSuffix(err.Error(), "cannot read member c of b: an Integer has no members") {
		t.Errorf("expected a member-of-value error naming the Integer, got: %v", err)
	}
}

// bodyMemberReadError reads the named feature of a test::Rig made from src and
// answers the failure of the read.
func bodyMemberReadError(t *testing.T, src, name string) error {
	t.Helper()
	ctx, inst, err := instantiateInSource(t, src, "test::Rig")
	if err != nil {
		t.Fatalf("instantiate test::Rig: %v", err)
	}
	fv, err := featureValueAtPath(t, ctx, inst, name)
	if err != nil {
		return err
	}
	_, err = fv.ReadValue(name)
	return err
}
