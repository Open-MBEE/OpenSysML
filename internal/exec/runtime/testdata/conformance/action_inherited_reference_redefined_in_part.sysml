// A perform by reference inherited in a part runs the action the specialized part redefines.
package P {
	private import ScalarValues::*;
	part def Sys { action b { out n : Integer default = 7; } action run { out result : Integer; perform action c ::> b; } action run2 :> run { action c2 :>> c; action r { assign result := c2.n; } first c2 then r; } }
	part def Sub :> Sys { action b2 :>> b { out :>> n = 70; } }
	action def Derived { out result : Integer; part s : Sub; perform action d ::> s.run2; action q { assign result := d.result; } first d then q; }
}
