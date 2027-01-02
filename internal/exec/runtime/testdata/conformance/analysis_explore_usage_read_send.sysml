// A send's payload reads the result of an analysis usage whose two steps no
// succession orders: the argument takes the usage whole, and no order fails.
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

	attribute def Msg { attribute v : Integer; }
	part rx;

	action def Use {
		out attribute r : Integer := 0;
		send new Msg(v = u.result) to rx;
	}
}
