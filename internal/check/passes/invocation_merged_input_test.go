package passes

import (
	"fmt"
	"strings"
	"testing"
)

// An input redefining an input of each of several general calcs is one parameter of
// the call, as lowering has it (KerML 7.4.7.2), so a value it binds leaves none unbound.
func TestInvocationInputRedefiningSeveralGenerals(t *testing.T) {
	src := `package P {
		private import ScalarValues::*;
		calc def First { in x : Integer[1]; return r : Integer = x; }
		calc def Next { in y : Integer[1]; }
		calc def Defaulted { in d : Integer default = 3; }
		calc def BothInOrder :> First, Next { in : Integer = 9; }
		calc def BothByName :> First, Next { in z :>> x, y = 9; }
		calc def Inherits :> First, Defaulted { in w :>> x, d; }
		calc def Open :> First, Next { in v :>> x, y; }
		attribute a : Integer = BothInOrder();
		attribute b : Integer = BothByName();
		attribute c : Integer = BothByName(z = 4);
		attribute e : Integer = Inherits();
		attribute f : Integer = Open(5);
		%s
	}`
	wantLibraryClean(t, fmt.Sprintf(src, ""))
	wantLibraryWarning(t, fmt.Sprintf(src, `attribute g : Integer = Open();`),
		CodeUnboundParameter, "Open leaves parameter v unbound")
	wantLibraryDiag(t, fmt.Sprintf(src, `attribute g : Integer = Open(1, 2);`),
		"invocation-argument", "Open takes 1 argument(s), found 2")
}

// A merged input's call is checked in the order the runtime binds its slots, so a call
// validates exactly when its positional arguments reach inputs of their types.
func TestInvocationMergedInputsFollowTheLoweredOrder(t *testing.T) {
	src := `package P {
		private import ScalarValues::*;
		calc def F { in a : Integer; in s : String; return r : Integer = a; }
		calc def N { in p : Integer; in b : Boolean; }
		calc def M :> F, N { in x :>> a, p; }
		calc def V :> F, N { in x :>> a, p; in y :>> s, b; }
		attribute v : Integer = V(4, "a");
		%s
	}`
	wantLibraryClean(t, fmt.Sprintf(src, `attribute m : Integer = M(4, true, "a");`))
	diags := libraryDiags(t, fmt.Sprintf(src, `attribute m : Integer = M(4, "a", true);`))
	want := []string{"argument 2 of M expects Boolean, found String", "argument 3 of M expects String, found Boolean"}
	if len(diags) != len(want) {
		t.Fatalf("expected %d diagnostics, got %v", len(want), diags)
	}
	for i, w := range want {
		if diags[i].Code != "invocation-argument" || !strings.Contains(diags[i].Message, w) {
			t.Fatalf("diagnostic %d = %s %q, want invocation-argument containing %q", i, diags[i].Code, diags[i].Message, w)
		}
	}
}
