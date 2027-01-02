// Each depth of the recursion writes n of the depth around it beside that depth's
// own steps, which no succession orders it after: the count the outermost depth
// ends with is open, though Derived's own flow has one step able to act at a time.
package test {
	private import ScalarValues::*;

	action def Rec {
		in k : Integer;
		out n : Integer default = 0;
		action d;
		if k > 0 {
			action rec : Rec {
				in k = k - 1;
				action y { assign n := n + 1; }
			}
		}
	}

	action def Derived {
		out result : Integer;
		action a : Rec { in k = 2; }
		action r { assign result := a.n; }
		first a then r;
	}
}
