// A branch of Use invokes a calculation whose fork has the same three branch names and
// the same step number as the fork of Use: a witness tells the two orders apart.
package test {
	private import ScalarValues::*;

	calc def K {
		return : Integer;
		attribute x : Integer := 1;
		first start;
		then fork f;
		then s1;
		then s2;
		then s3;
		action s1 { assign x := x * 10; }
		action s2 { assign x := x + 2; }
		action s3 { assign x := x - 1; }
		join j;
		first s1 then j;
		first s2 then j;
		first s3 then j;
		first j then done;
		x
	}

	action def Use {
		out attribute r : Integer := 0;
		out attribute q : Integer := 1;
		out attribute p : Integer := 1;
		first start;
		then fork f;
		then s1;
		then s2;
		then s3;
		action s1 { assign r := K(); }
		action s2 { assign q := q + 2; }
		action s3 { assign p := p + 4; }
		join j;
		first s1 then j;
		first s2 then j;
		first s3 then j;
		first j then done;
	}
}
