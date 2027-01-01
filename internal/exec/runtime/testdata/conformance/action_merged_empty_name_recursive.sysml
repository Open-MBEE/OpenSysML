// A step merging the body of a type named by the empty name performs it at every depth of a recursion.
// The writes of one depth are unordered, so the case pins the schedule it was recorded under.
package P {
	private import ScalarValues::*;
	action def '' { in k : Integer; out n : Integer default = 0; action d; if k > 0 { action rec : '' { in k = k - 1; action y { assign n := n + 1; } } } }
	action def Derived { out result : Integer; action a2 : '' { in k = 2; } action r { assign result := a2.n; } first a2 then r; }
}
