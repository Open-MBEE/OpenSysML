// A bound feature of a loop body whose source changed after it was stated is read at its current
// value inside `exists` and `select`, as it is outside them, past an outer feature of its name and a
// parameter of the predicate named as its source.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	action deriving {
		out attribute matched : Integer := 0;
		out attribute picked : Integer := 0;
		out attribute chained : Integer := 0;
		out attribute stated : Integer := 0;
		out attribute found : Boolean := false;
		out attribute qualified : Integer := 0;
		out attribute unqualified : Integer := 0;
		out attribute v : Integer := 0;

		first start;
		then assign v := 100;
		then loop action body {
			attribute v : Integer = matched;
			assign matched := matched + 1;
		} until (1..5)->exists { in x; x == body.v and x >= 2 };
		then loop action body2 {
			attribute v : Integer = picked;
			assign picked := picked + 1;
		} until size((1..5)->select { in x; x <= body2.v }) >= 2;
		then loop action body3 {
			attribute w : Integer := chained;
			attribute v : Integer = w;
			attribute u : Integer = v * 2;
			assign w := w + 1;
			assign chained := chained + 1;
		} until (1..9)->exists { in x; x == body3.u and x >= 4 };
		then loop action body4 {
			attribute v : Integer = stated;
			assign stated := stated + 1;
			then assign found := (1..5)->exists { in x; x == body4.v and x >= 3 };
		} until stated >= 3;
		then loop action body5 {
			attribute v : Integer = qualified;
			assign qualified := qualified + 1;
		} until qualified >= 5 or (7..7)->exists { in qualified; qualified == body5.v + 5 };
		then loop action body6 {
			attribute hit : Boolean := false;
			attribute v : Integer = unqualified;
			assign unqualified := unqualified + 1;
			then assign hit := (7..7)->exists { in unqualified; unqualified == v + 5 };
		} until unqualified >= 5 or body6.hit;
		then done;
	}
}
