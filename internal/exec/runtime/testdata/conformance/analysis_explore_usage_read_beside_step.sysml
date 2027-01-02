// The usage is read by one step of Use while another is able to act: the read takes
// the usage whole, so no order of the two deadlocks inside it.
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
		action z;
		assign r := an.result;
	}
}
