// A step inheriting a perform by reference runs the redefinition of the action it names (SysML 7.17.6).
package P {
	private import ScalarValues::*;
	action def Base { out result : Integer; action b { out n : Integer default = 7; } perform action c ::> b; }
	action def Derived :> Base { action b2 :>> b { out :>> n = 70; } action c2 :>> c; action r { assign result := c2.n; } first c2 then r; }
}
