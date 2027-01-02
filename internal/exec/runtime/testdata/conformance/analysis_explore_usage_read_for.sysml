// A loop's sequence reads the result of an analysis usage whose two steps no
// succession orders: the sequence takes the usage whole, its steps in either order.
package test {
	private import ScalarValues::*;

	analysis def K {
		return : Integer;
		attribute x : Integer := 1;
		action s1 { assign x := x * 10; }
		action s2 { assign x := x + 2; }
		x
	}

	analysis u : K;

	action def Use {
		out attribute r : Integer := 0;
		for i in (1, u.result) { assign r := r + i; }
	}
}
