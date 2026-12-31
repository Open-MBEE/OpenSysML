// A part definition that states `satisfy requirement` with no `by` asserts the
// requirement of each of its objects as the subject (SysML v2 §7.21.4), at all times.
package test {
	private import ScalarValues::*;

	requirement def Bounded {
		subject c : Counter;
		require constraint { c.n <= c.cap }
	}

	part def Counter {
		attribute n : Integer := 0;
		attribute cap : Integer default = 2;
		satisfy requirement bounded : Bounded;

		action run {
			first start;
			then action a { assign n := 1; }
			then action b { assign n := 5; }
			then action c { assign n := 0; }
			then done;
		}
	}

	part tight : Counter;
	part roomy : Counter {
		attribute :>> cap = 9;
	}
}
