// The usage is read by a guard while another step of Use is able to act: the guard
// takes the usage whole, so no order of the two resumes the branch inside it.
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
		if an.result > 20 { assign r := 1; } else { assign r := 2; }
	}
}
