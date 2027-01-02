// A read through a named body (`outer.step.v`) takes the step that body declares, past the
// same-named step of a loop or branch nested in it, in an `until` and in an assignment.
package test {
	private import ScalarValues::*;

	action nested {
		out attribute passes : Integer := 0;
		out attribute rounds : Integer := 0;
		out attribute total : Integer := 0;
		out attribute taken : Integer := 0;
		attribute inBranch : Integer := 0;

		first start;
		then loop action outer {
			action step { out v : Integer = 100; }
			then loop action inner {
				assign passes := passes + 1;
				then action step { out v : Integer = passes; }
			} until outer.step.v >= 100 or passes >= 5;
		} until true;

		then loop action outer2 {
			first start;
			then assign rounds := rounds + 1;
			then action step { out v : Integer = 100 * rounds; }
			then loop action inner {
				first start;
				then assign total := total + 1;
				then action step { out v : Integer = total; }
			} until inner.step.v >= outer2.step.v / 50;
		} until outer2.step.v >= 200;

		then loop action outer3 {
			action step { out v : Integer = 100; }
			then if true action inner {
				assign inBranch := inBranch + 1;
				then action step { out v : Integer = inBranch; }
				then assign taken := outer3.step.v;
			}
		} until true;
		then done;
	}
}
