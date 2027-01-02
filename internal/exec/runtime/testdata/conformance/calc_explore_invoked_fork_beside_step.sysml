// An assignment invokes a calculation whose flow forks into two branches writing one
// attribute while another step of Use is able to act: the order of the branches is open.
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
		action z;
		assign r := K();
	}
}
