// A branch of Use invokes a calculation one of whose branches invokes another: the three
// forks share a step number and the names of their branches, two levels deep.
package test {
	private import ScalarValues::*;

	calc def L {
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

	calc def K {
		return : Integer;
		attribute x : Integer := 0;
		attribute y : Integer := 1;
		first start;
		then fork f;
		then s1;
		then s2;
		action s1 { assign x := L(); }
		action s2 { assign y := y + 2; }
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
