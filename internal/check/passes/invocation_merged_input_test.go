package passes

import (
	"fmt"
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

// An input stating a redefinition is still the input at its position in the other general,
// so the call has the two inputs the signature lists rather than a third bound out of order.
func TestInvocationInputRedefiningByClauseAndPosition(t *testing.T) {
	wantLibraryDiag(t, `package P {
		private import ScalarValues::*;
		calc def R1 { in a2 : Integer; in a3 : String; }
		calc def R4 { in a5 : Integer; }
		calc def D9 :> R4, R1 { in x10 :>> a5; in x11 :>> a3; x10 }
		attribute v : Integer = D9(1, "s", 3);
	}`, "invocation-argument", "D9 takes 2 argument(s), found 3")
}
