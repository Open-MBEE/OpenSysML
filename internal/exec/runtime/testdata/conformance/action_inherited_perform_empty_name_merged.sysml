// A step inheriting one that merges the body of a type named by the empty name runs the merged body.
package P {
	private import ScalarValues::*;
	action def '' { out n : Integer = 7; action x { assign n := 9; } }
	action def Base { out result : Integer; action a : '' { action y { assign n := n + 1; } first x then y; } }
	action def Derived :> Base { action a2 :>> a; action r { assign result := a2.n; } first a2 then r; }
}
