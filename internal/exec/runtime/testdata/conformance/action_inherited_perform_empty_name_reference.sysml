// The empty name is a name: a step inheriting a perform by reference of it performs it.
package P {
	private import ScalarValues::*;
	action def Base { out result : Integer; action '' { out n : Integer = 7; } perform action c ::> ''; }
	action def Derived :> Base { action c2 :>> c; action r { assign result := c2.n; } first c2 then r; }
}
