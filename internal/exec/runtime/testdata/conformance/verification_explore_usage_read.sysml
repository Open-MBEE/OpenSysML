// The one step of Use reads the result of a verification usage whose two steps no
// succession orders: the read takes the usage whole, its steps in either order.
package test {
	private import ScalarValues::*;

	verification def K {
		return : Integer;
		attribute x : Integer := 1;
		action s1 { assign x := x * 10; }
		action s2 { assign x := x + 2; }
		x
	}

	verification u : K;

	action def Use {
		out attribute r : Integer := 0;
		assign r := u.result;
	}
}
