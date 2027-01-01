// An asserted constraint reads the result of an analysis usage whose two steps no
// succession orders: it takes the usage whole, and fails in the order leaving 12.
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
		first start;
		then assert constraint c { u.result > 20 }
		then action ok { assign r := 1; }
		then done;
	}
}
