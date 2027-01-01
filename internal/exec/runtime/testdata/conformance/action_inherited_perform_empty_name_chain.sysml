// The empty name is a name: a step inheriting a perform of a part's action named by it performs it.
package P {
	private import ScalarValues::*;
	part def V { action '' { out n : Integer = 7; } }
	action def Base { out result : Integer; part v : V; perform action c ::> v.''; }
	action def Derived :> Base { action c2 :>> c; action r { assign result := c2.n; } first c2 then r; }
}
