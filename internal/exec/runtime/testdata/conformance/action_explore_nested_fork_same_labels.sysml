// A fork of Use and the fork of the calculation one of its branches invokes share a
// step number and the names of their branches: a witness tells the two orders apart.
package test {
	private import ScalarValues::*;

	calc def K {
		return : Integer;
		attribute x : Integer := 1;
		first start;
		then fork f;
		then s1;
		then s2;
		action s1 { assign x := x * 10; }
		action s2 { assign x := x + 2; }
		join j;
		first s1 then j;
		first s2 then j;
		first j then done;
		x
	}

	action def Use {
		out attribute r : Integer := 0;
		out attribute q : Integer := 1;
		first start;
		then fork f;
		then s1;
		then s2;
		action s1 { assign r := K(); }
		action s2 { assign q := q + 2; }
		join j;
		first s1 then j;
		first s2 then j;
		first j then done;
	}
}
