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

// A clause qualified by a general names that general's input, by name or short name, and not
// a like-named input of another general, which stays an input of the call.
func TestInvocationInputRedefiningByQualifiedClause(t *testing.T) {
	wantLibraryClean(t, `package P {
		private import ScalarValues::*;
		calc def S1 { in a : Integer; in <p> one : String; }
		calc def S2 { in <p> two : Integer; in t : Integer; }
		calc def N1 { in a : Integer; in q : String; }
		calc def N2 { in q : Integer; in t : Integer; }
		calc def ByShort :> S1, S2 { in x : Integer :>> S2::p; x }
		calc def ByShortSwapped :> S2, S1 { in x : Integer :>> S2::p; x }
		calc def ByName :> N1, N2 { in x : Integer :>> N2::q; x }
		calc def ByNameSwapped :> N2, N1 { in x : Integer :>> N2::q; x }
		attribute a : Integer = ByShort(1, "s", 3);
		attribute b : Integer = ByShortSwapped(1, 3, "s");
		attribute c : Integer = ByName(1, "s", 3);
		attribute d : Integer = ByNameSwapped(1, 3, "s");
	}`)
}

// A qualifier that is an alias names the general the alias stands for, whatever the alias is
// called: the clause redefines that general's input, and position decides in the other.
func TestInvocationInputRedefiningThroughAlias(t *testing.T) {
	wantLibraryClean(t, `package P {
		private import ScalarValues::*;
		package Q { calc def R1 { in a : Integer; in p : String; } }
		calc def R2 { in b : Boolean; in p : Integer; }
		alias R1 for R2;
		alias Other for R2;
		calc def ByLikeNamedAlias :> Q::R1, R2 { in x : Integer :>> R1::p; x }
		calc def ByAlias :> Q::R1, R2 { in x : Integer :>> Other::p; x }
		attribute a : Integer = ByLikeNamedAlias(1, "s", true);
		attribute b : Integer = ByAlias(1, "s", true);
	}`)
}

// A qualifier is read from the generals outward and never from the calculation's own inputs
// (KerML 8.2.3.5.1): an input with the name of a general does not hide that general in the
// input's own clause.
func TestInvocationInputNamedAsItsQualifier(t *testing.T) {
	wantLibraryClean(t, `package P {
		private import ScalarValues::*;
		calc def First { in a : Integer; in p : String; }
		calc def Second { in p : Integer; in t : Integer; }
		calc def Named :> First, Second { in Second : Integer :>> Second::p; Second * 10 + t }
		attribute a : Integer = Named(1, "s", 3);
	}`)
}

// Like-named inputs inherited through several generals are one input, bound where the first of
// them stands: the call is checked in the order the run binds it.
func TestInvocationInputsInheritedThroughSeveralGenerals(t *testing.T) {
	wantLibraryClean(t, `package P {
		private import ScalarValues::*;
		calc def Base { in p : Integer; in s : String; }
		calc def A :> Base { }
		calc def B { in p : Integer; }
		calc def Swapped { in s : String; in p : Integer; }
		calc def C :> A, B { p }
		calc def E :> A, Swapped { p }
		attribute c : Integer = C(1, "s");
		attribute e : Integer = E(1, "s");
	}`)
}
