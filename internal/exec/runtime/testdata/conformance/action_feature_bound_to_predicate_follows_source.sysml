// A feature bound to an expression holding a predicate is derived again once what the predicate
// reads has changed, as one bound to any other expression is.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	action following {
		out attribute tested : Integer := 0;
		out attribute counted : Integer := 0;
		out attribute chained : Integer := 0;
		out attribute nested : Integer := 0;
		out attribute chosen : Integer := 0;
		out attribute written : Integer := 0;
		attribute n : Integer := 0;
		attribute v : Integer = n;
		attribute below : Integer = size((1..9)->select { in x; x <= n });
		attribute twice : Integer = below * 2;
		attribute inner : Integer = size((1..9)->select { in n; (1..v)->exists { in y; y == n } });
		attribute choice : Integer = if (1..3)->exists { in x; x == n } ? n else 9;
		attribute replaced : Integer = size((1..9)->select { in x; x <= n });

		first start;
		then assign counted := below;
		then assign chosen := choice;
		then assign n := 2;
		then assign counted := counted * 10 + below;
		then assign chained := twice;
		then assign nested := inner;
		then assign chosen := chosen * 10 + choice;
		then assign replaced := replaced + 5;
		then assign n := 4;
		then assign counted := counted * 10 + below;
		then assign chained := chained * 10 + twice;
		then assign nested := nested * 10 + inner;
		then assign chosen := chosen * 10 + choice;
		then assign written := replaced;
		then loop action body {
			attribute held : Boolean = (1..5)->exists { in x; x <= tested and x == 3 };
			assign tested := tested + 1;
		} until body.held or tested >= 7;
	}
}
