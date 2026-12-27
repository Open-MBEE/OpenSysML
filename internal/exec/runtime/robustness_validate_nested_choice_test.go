package runtime

import (
	"strings"
	"testing"
	"time"
)

// Each choice of a deeply nested value is asked once what it takes, so the failing branch
// beside it is still reported and the time does not grow with the square of the depth.
func TestRuntimeRobustnessValidateNestedChoice(t *testing.T) {
	const depth = 1000
	src := `package test {
	private import ScalarValues::*;

	attribute def Sample {
		attribute number : Integer;
		assert constraint positive { number > 0 }
	}

	part example {
		attribute unset : Integer;
		attribute flag : Boolean = true;
		attribute deep[*] = (` + strings.Repeat("(if flag ? ", depth) + "new Sample(1)" +
		strings.Repeat(" else 1)", depth) + `, if flag ? new Sample(unset + 1) else 1);
	}
}`
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, src))
	example, err := ctx.Instantiate(lookupOne(t, idx, "test::example"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	start := time.Now()
	report, err := ctx.ValidateObject(example, nil)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("validating %d nested choices took %v", depth, elapsed)
	}
	if len(report.Unread) != 1 || !strings.HasPrefix(report.Unread[0].Error(), "deep:") {
		t.Errorf("unread = %q, want the value of deep", report.Unread)
	}
	if report.Valid() {
		t.Error("valid = true, want the unread value to leave it unshown")
	}
}
