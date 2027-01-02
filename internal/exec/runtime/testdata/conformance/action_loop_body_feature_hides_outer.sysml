// A feature a loop body declares answers for its name over the action's own same-named one, whatever
// was assigned to that: through the body's name, unqualified, and inside `exists` and `select`.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	action hiding {
		attribute n : Integer := 0;
		out attribute v : Integer := 100;
		out attribute bound : Integer := 0;
		out attribute assigned : Integer := 0;
		out attribute qualified : Integer := 0;
		out attribute unqualified : Integer := 0;
		out attribute matched : Integer := 0;
		out attribute picked : Integer := 0;

		first start;
		then loop action body {
			assign bound := bound + 1;
			attribute v : Integer = bound;
		} until body.v >= 3;
		then loop action body2 {
			assign assigned := assigned + 1;
			attribute v : Integer := 0;
			assign v := assigned;
		} until body2.v >= 3;
		then loop action body3 {
			assign n := n + 1;
			attribute v : Integer = n;
			assign qualified := qualified + body3.v;
			assign unqualified := unqualified + v;
		} until n >= 3;
		then loop action body4 {
			assign matched := matched + 1;
			attribute v : Integer = matched;
		} until (1..3)->exists { in x; x == body4.v and x >= 2 };
		then loop action body5 {
			assign picked := picked + 1;
			attribute v : Integer = picked;
		} until size((1, 2, 3)->select { in x; x <= body5.v }) >= 2;
		then done;
	}
}
