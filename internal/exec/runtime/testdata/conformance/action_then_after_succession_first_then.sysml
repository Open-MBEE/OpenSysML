// The `succession` keyword may be omitted (SysML v2 §7.13.5), so written out it gives the
// model of action_then_after_first_then: the `then` after it runs from `j`.
package test {
	private import ScalarValues::*;

	action run {
		out attribute log : Integer := 0;
		first start;
		then action c { assign log := log * 10 + 1; }
		action j { assign log := log * 10 + 2; }
		succession first c then j;
		then action d { assign log := log * 10 + 3; }
	}
}
