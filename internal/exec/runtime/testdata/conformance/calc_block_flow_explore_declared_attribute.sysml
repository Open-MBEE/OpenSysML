package test {
	private import ScalarValues::*;

	// The branch's attribute reads `y`, so no succession leaves it before or after the write of `y`.
	calc def Ord {
		return : Integer;
		attribute y : Integer := 1;
		attribute r : Integer := 0;
		assign y := 10;
		if true {
			attribute v : Integer := y;
			assign r := 5;
			then assign r := r + v;
		}
		r
	}

	action def Use {
		out attribute r : Integer := 0;
		assign r := Ord();
	}
}
