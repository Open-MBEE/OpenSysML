package grpc

import (
	"slices"
	"testing"
)

// An assignment's referent is the feature named after its target, the last of a chain (SysML v2
// 8.3.17.5 deriveAssignmentActionUsageReferent).
func TestElementPropertiesReadAnAssignmentReferent(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package P {
    private import ScalarValues::*;
    part def Q { attribute n : Integer; part q : Q; }
    action def A {
        attribute count : Integer;
        attribute other : Integer;
        part q : Q;
        action direct assign count := 1;
        action chained assign q.n := 2;
        action deep assign q.q.n := other + 1;
        action plain;
    }
    part def Monitor {
        attribute count : Integer;
        action supervise { action nested assign count := 1; }
    }
}`)
	for _, c := range []struct {
		assignment string
		want       []string
	}{
		{"P__A__direct", []string{"P__A__count"}},
		{"P__A__chained", []string{"P__Q__n"}},
		{"P__A__deep", []string{"P__Q__n"}},
		{"P__Monitor__supervise__nested", []string{"P__Monitor__count"}},
	} {
		property := r.property(c.assignment, "referent")
		if property.Unsupported != "" {
			t.Errorf("%s: referent is unsupported: %s", c.assignment, property.Unsupported)
			continue
		}
		if got := propertyElementIDs(property.Values); !slices.Equal(got, c.want) {
			t.Errorf("%s: referent = %v, want %v", c.assignment, got, c.want)
		}
	}
	// The property is AssignmentActionUsage's alone: another action declares none.
	if property := r.property("P__A__plain", "referent"); property.Unsupported == "" {
		t.Errorf("P__A__plain: referent = %v, want it undeclared", property.Values)
	}
}

// An assignment written as a bare statement, with no declared action usage, answers its referent too.
func TestElementPropertiesReadAStatementAssignmentReferent(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package P {
    private import ScalarValues::*;
    action def A { attribute count : Integer; assign count := 1; }
}`)
	var assignments []string
	for _, id := range propertyElementIDs(r.property("P__A", "ownedFeature").Values) {
		if id != "P__A__count" {
			assignments = append(assignments, id)
		}
	}
	if len(assignments) != 1 {
		t.Fatalf("P__A owns %v beside count, want its assignment alone", assignments)
	}
	if got := propertyElementIDs(r.property(assignments[0], "referent").Values); !slices.Equal(got, []string{"P__A__count"}) {
		t.Errorf("%s: referent = %v, want P__A__count", assignments[0], got)
	}
}

// A target that names no feature has no referent: a chain whose member its operand lacks does not
// fall back to a name in scope, and a definition is not a feature.
func TestElementPropertiesReadNoReferentOfABrokenAssignment(t *testing.T) {
	t.Parallel()
	r := parseForElementPropertiesWithErrors(t, `package P {
    private import ScalarValues::*;
    part def Q { attribute n : Integer; }
    action def A {
        attribute count : Integer;
        part q : Q;
        action broken assign q.count := 1;
        action typed assign Q := 1;
    }
}`)
	for _, assignment := range []string{"P__A__broken", "P__A__typed"} {
		property := r.property(assignment, "referent")
		if property.Unsupported != "" {
			t.Errorf("%s: referent is unsupported: %s", assignment, property.Unsupported)
		}
		if got := propertyElementIDs(property.Values); len(got) != 0 {
			t.Errorf("%s: referent = %v, want none", assignment, got)
		}
	}
}
