// A calculation reads through a named body the step and the feature that body declares, past a
// nested loop's same-named step and the calculation's own same-named, assigned feature.
package test {
	private import ScalarValues::*;
	calc scopes {
		attribute passes : Integer := 0;
		attribute n : Integer := 0;
		attribute v : Integer := 100;
		loop action outer {
			action step { out v : Integer = 100; }
			then loop action inner {
				assign passes := passes + 1;
				then action step { out v : Integer = passes; }
			} until outer.step.v >= 100 or passes >= 5;
		} until true;
		loop action body {
			assign n := n + 1;
			attribute v : Integer = n;
		} until body.v >= 3;
		return : Integer = passes * 1000 + n * 100 + v;
	}
}
