// A loop's `until` and a body's statements read the step or feature the named body declares,
// past same-named ones of the loop run within it, inside a predicate, and in this iteration alone.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	action scopes {
		out attribute inner : Integer := 0;
		out attribute got : Integer := 0;
		out attribute matched : Integer := 0;
		out attribute repeats : Integer := 0;
		attribute candidates : Integer[*] = (1, 2, 3);

		first start;

		// The inner body's own `s` is not the step `outer.s` names.
		then loop action outer {
			action s { out v : Integer = 10; }
			then loop action nested {
				first start;
				then action s { assign inner := inner + 1; out v : Integer = inner; }
				then assign got := outer.s.v;
				then done;
			} until outer.s.v >= 10 or inner >= 5;
		} until true;

		// A predicate of the condition reads the iteration's values.
		then loop action matching {
			attribute limit : Integer := 0;
			assign matched := matched + 1;
			assign limit := matched;
		} until candidates->exists { in x : Integer; x == matching.limit and x == 2 } or matched >= 5;

		// A repeated step answers with this iteration's performances.
		then loop action repeating {
			action step[2] { assign repeats := repeats + 1; out v : Integer = 7; }
		} until size(repeating.step.v) >= 3 or repeats >= 6;

		then done;
	}
}
