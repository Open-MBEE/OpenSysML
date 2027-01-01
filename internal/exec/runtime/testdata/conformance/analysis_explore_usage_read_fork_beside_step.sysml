// The usage read states a fork whose two branches write one attribute, and another step
// of Use is able to act: the read takes the usage whole, the order of the branches open.
package test {
	private import ScalarValues::*;

	analysis def An {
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

	analysis an : An;

	action def Use {
		out attribute r : Integer := 0;
		action z;
		assign r := an.result;
	}
}
