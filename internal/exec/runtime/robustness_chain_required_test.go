package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A chain through an action parameter reads a large required collection without listing its members.
func TestRuntimeRobustnessChainThroughAParameterLeavesRequiredMembersUnlisted(t *testing.T) {
	const model = `package test { private import ScalarValues::*; private import SequenceFunctions::*;
		part def Node;
		part def Box { part o : Node; part p : Node; part many : Node [1000000000]; part w : Node [0..1]; part s : Node [0..1] :> w; }
		part h : Box;
		action def Wr { in b : Box; out n : Integer [*]; out k : Node [*]; out r : Node [*];
			first start;
			then assign %s; then assign b.w := b.p; then assign b.s := b.o; then assign r := b.w;
			then done;
		}
		action wr : Wr { in b = h; }
	}`
	const apart = "feature value h.w: multiplicity violation: w holds p, s holds o"
	for _, tc := range []struct {
		read string
		want error
	}{
		{read: "n := size(b.many)"},
		{read: "n := b.many->size()"},
		{read: "n := if isEmpty(b.many) ? 0 else 1"},
		// Every member is a value of k, so the element budget refuses them as it does read from h.
		{read: "k := b.many", want: ErrElementLimitExceeded},
		{read: "k := h.many", want: ErrElementLimitExceeded},
	} {
		idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, fmt.Sprintf(model, tc.read)))
		sym := findSymbolByName(idx.DocumentRoot("<test>"), "wr", ast.DefAction)
		if sym == nil {
			t.Fatal("action wr not found")
		}
		_, err := ctx.ExecuteAction(sym)
		switch {
		case tc.want != nil && !errors.Is(err, tc.want):
			t.Errorf("%s: %v, want %v", tc.read, err, tc.want)
		case tc.want == nil && (err == nil || !strings.HasSuffix(err.Error(), apart)):
			t.Errorf("%s: %v, want %q", tc.read, err, apart)
		}
	}
}

// A chain over several objects charges the required members it lists before listing them.
func TestRuntimeRobustnessChainOverObjectsChargesRequiredMembers(t *testing.T) {
	src := `package test { private import SequenceFunctions::*; part def Node; part def Box { part many : Node [1000000000]; }
		part def Holder { part bs : Box [2]; attribute n = size(bs.many); } }`
	ctx, inst, err := instantiateWithLibraries(t, src, "test::Holder")
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	if _, err := inst.GetFeatureValue(ctx, "n"); !errors.Is(err, ErrElementLimitExceeded) {
		t.Errorf("n: %v, want %v", err, ErrElementLimitExceeded)
	}
}

// Counting a large required collection read off a usage lists none of its members.
func TestRuntimeRobustnessCountOfALargeRequiredCollectionListsNoMember(t *testing.T) {
	src := `package test { private import SequenceFunctions::*; part def Node;
		part def Box { part many : Node [1000000000]; attribute n = size(many); } }`
	ctx, inst, err := instantiateWithLibraries(t, src, "test::Box")
	if err != nil {
		t.Fatalf("instantiate: %v", err)
	}
	val, err := inst.GetFeatureValue(ctx, "n")
	if err != nil || FormatValue(val.HeldValue()) != "1000000000" {
		t.Errorf("n = %v, %v, want 1000000000", val, err)
	}
}
