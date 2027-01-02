// The analysis is invoked by one step of Use while another is able to act: the
// invocation is evaluated in one piece, its own steps in either order.
package test {
	private import ScalarValues::*;

	analysis def An {
		return : Integer;
		attribute x : Integer := 1;
		action s1 { assign x := x * 10; }
		action s2 { assign x := x + 2; }
		x
	}

	action def Use {
		out attribute r : Integer := 0;
		action z;
		assign r := An();
	}
}
