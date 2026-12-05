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
		calc def Texts { in x : Integer[1]; in s : String[1]; }
		calc def Flags { in y : Integer[1]; in t : Boolean[1]; }
		calc def Typed :> Texts, Flags { in z :>> x, y; }
		attribute a : Integer = BothInOrder();
		attribute b : Integer = BothByName();
		attribute c : Integer = BothByName(z = 4);
		attribute e : Integer = Inherits();
		attribute f : Integer = Open(5);
		attribute h = Typed(4, true, "a");
		%s
	}`
	wantLibraryClean(t, fmt.Sprintf(src, ""))
	wantLibraryWarning(t, fmt.Sprintf(src, `attribute g : Integer = Open();`),
		CodeUnboundParameter, "Open leaves parameter v unbound")
	wantLibraryDiag(t, fmt.Sprintf(src, `attribute g = Typed(4, true, 5);`),
		"invocation-argument", "argument 3 of Typed expects String, found Natural")
	wantLibraryDiag(t, fmt.Sprintf(src, `attribute g : Integer = Open(1, 2);`),
		"invocation-argument", "Open takes 1 argument(s), found 2")
}
