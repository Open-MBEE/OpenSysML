// A perform by reference inherited through two definitions still runs the redefinition of its action.
package P {
	private import ScalarValues::*;
	action def Base { out result : Integer; action b { out n : Integer default = 7; } perform action c ::> b; }
	action def Mid :> Base { action c1 :>> c; }
	action def Derived :> Mid { action b2 :>> b { out :>> n = 70; } action c2 :>> c1; action r { assign result := c2.n; } first c2 then r; }
}
