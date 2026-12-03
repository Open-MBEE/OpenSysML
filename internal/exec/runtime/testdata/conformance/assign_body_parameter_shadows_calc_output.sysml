// A parameter of an assignment is the assignment's own feature: one named as an
// output of the calculation performing it leaves that output alone.
package test {
	private import ScalarValues::*;

	calc def Shadowed {
		in n : Integer;
		out a : Integer;
		out b : Integer;
		assign a := n + 1;
		then assign b := 0 { in a : Integer default 40; assign b := a + n; }
	}

	part h {
		calc cs : Shadowed { in n = 5; }
		attribute sa : Integer = cs.a;
		attribute sb : Integer = cs.b;
	}
}
