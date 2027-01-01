// The guard of the one step of Use reads the result of an analysis usage whose two
// steps no succession orders: the guard takes the usage whole, its steps in either order.
package test {
	private import ScalarValues::*;

	analysis def An {
		return : Integer;
		attribute x : Integer := 1;
		action s1 { assign x := x * 10; }
		action s2 { assign x := x + 2; }
		x
	}

	analysis an : An;

	action def Use {
		out attribute r : Integer := 0;
		if an.result > 20 { assign r := 1; } else { assign r := 2; }
	}
}
