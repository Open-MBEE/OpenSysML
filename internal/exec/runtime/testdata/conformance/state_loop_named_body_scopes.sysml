// A state's entry reads through a named body the step and the feature that body declares, past a
// nested loop's same-named step and the machine's own same-named, assigned feature.
package test {
	private import ScalarValues::*;
	state def Machine {
		attribute passes : Integer := 0;
		attribute n : Integer := 0;
		attribute sum : Integer := 0;
		attribute v : Integer := 100;

		entry action {
			assign v := 200;
			then loop action outer {
				action step { out v : Integer = 100; }
				then loop action inner {
					assign passes := passes + 1;
					then action step { out v : Integer = passes; }
				} until outer.step.v >= 100 or passes >= 5;
			} until true;
			then loop action body {
				assign n := n + 1;
				attribute v : Integer = n;
				assign sum := sum + body.v;
			} until body.v >= 3;
		}
		then done;
	}
}
