// The successions into a join are read past, so the `then` after them leaves the join:
// `d` runs once, after both branches.
package test {
	private import ScalarValues::*;

	action run {
		out attribute log : Integer := 0;
		attribute x : Integer := 0;
		attribute y : Integer := 0;
		first start;
		then fork f;
		then b;
		then c;
		action b { assign x := 1; }
		action c { assign y := 2; }
		join j;
		first b then j;
		first c then j;
		then action d { assign log := x * 10 + y; }
	}
}
