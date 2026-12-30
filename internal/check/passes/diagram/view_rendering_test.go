package diagram_test

import (
	"strings"
	"testing"
)

func TestW8DViewWithSecondRendering(t *testing.T) {
	const src = `package P {
		view def V {
			render rendering r1;
			render rendering r2;
			rendering r3;
		}
		view v {
			render rendering r4;
			render rendering r5;
		}
	}`
	w8dWantLines(t, src, "only-one-view-rendering", 4, 9)
	for _, d := range only(w8dDiags(t, src), "only-one-view-rendering") {
		line := w8dLine(src, d.Span)
		wantDef := line == 4
		isDef := strings.Contains(d.Message, "view definition")
		if wantDef != isDef {
			t.Fatalf("line %d: unexpected message %q", line, d.Message)
		}
	}
}

// One `render` per view is legal, and plain rendering members are no view
// renderings however many a view owns.
func TestW8DSingleViewRenderingStaysSilent(t *testing.T) {
	const src = `package P {
		rendering def RD;
		view def V {
			render rendering r1 : RD;
			rendering r2 : RD;
			rendering r3 : RD;
		}
		view v : V {
			render rendering r4 : RD;
		}
	}`
	if diags := only(w8dDiags(t, src), "only-one-view-rendering"); len(diags) != 0 {
		t.Fatalf("single renderings reported: %v", diags)
	}
}

// The count takes in the renderings a view inherits (SysML v2 §8.3.26.7, §8.3.26.11): one it owns
// takes the place of those, and one inherited along two paths is one.
func TestViewRenderingCountsInheritedOnes(t *testing.T) {
	const src = `package P {
		rendering r1;
		rendering r2;
		view def A { render r1; }
		view def B { render r2; }
		view def Two :> A, B;
		view base : B;
		view two : A :> base;
		view def Own :> A, B { render r1; }
		view own : A { render r2; }
		view def Left :> A;
		view def Right :> A;
		view def Diamond :> Left, Right;
		view def Redefining :> A { render rendering q :>> r1; }
		view def Redefined :> A, Redefining;
		view def N { render rendering n; }
		view def Plain :> N, B { rendering x :>> n; }
		view def Replaced :> N { rendering x :>> n; }
		view def Through :> Replaced, B;
		view def Beside :> N, Replaced, B;
		view def Other :> N, B { rendering x; }
		view def OneOfThree :> N, A, B { rendering x :>> n; }
		view def Private :> N { private rendering x :>> n; }
		view def Lost :> Private, B;
		view def Kept :> Private, N, B;
		view def Hidden :> N { private render r1; }
		view def Beyond :> Hidden, B;
		view def Unnamed :> N, B { rendering :>> n; }
		view def Under :> A { render r2; }
		view def Implied :> A, Under;
		view implied : Implied;
		view def Twice :> Under { render r1; }
		view def ThroughTwo :> A, Under, Twice;
		view def Secret { private render r1; }
		view def Open :> Secret, B;
		view def Afresh :> Private { rendering y :>> N::n; }
		view def Past :> Afresh, N, B;
		view def Before :> N, B, Afresh;
		view def Hides :> Replaced { private rendering z :>> x; }
		view def Indirect :> Hides, N, B { rendering y :>> Replaced::x; }
		view def Renders :> N { render rendering m; }
		view def Overriding :> Renders { rendering x :>> m; }
		view def Again :> Overriding, B { rendering y :>> N::n; }
		view def Passed :> Renders, Again;
		view def Beneath :> Renders, B { rendering x :>> N::n; }
	}`
	w8dWantLines(t, src, "only-one-view-rendering", 6, 8, 21, 22, 25)
}

// A known limit: name lookup takes ra from Y, as rx redefines it, though H hides rx and KerML 1.1
// §8.3.3.1.10 leaves Y both ra and rb. The count follows lookup, so Y is accepted.
func TestViewRenderingCountFollowsLookupPastAHiddenOverride(t *testing.T) {
	const src = `package P {
		rendering def RD;
		view def A { render rendering ra : RD; }
		view def B { render rendering rb : RD; }
		view def X :> A { render rendering rx :>> ra; }
		view def H :> X { private render rendering rh : RD; }
		view def Y :> H, A, B;
		view def Two :> A, B;
		view def V { rendering v; render rendering rv : RD; }
		view def Without :> V { rendering w :>> rv; }
		view def Hiding :> V, Without, B { private render rendering h :>> V::v; }
		view def Last :> B, Hiding, V { rendering l :>> V::v; }
	}`
	w8dWantLines(t, src, "only-one-view-rendering", 8)
}
