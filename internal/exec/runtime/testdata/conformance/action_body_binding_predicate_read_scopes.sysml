package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	// A predicate's read of a body feature is followed wherever the feature lives:
	// declared without a value, in the enclosing body, or rewritten on each pass of a loop.
	action act {
		attribute unset : Integer;
		attribute n : Integer := 0;
		attribute fromUnset : Integer = size((1..5)->select{in x; x <= unset});
		attribute count : Integer = size((1..5)->select{in x; x <= n});
		attribute twice : Integer = count * 2;
		out attribute passes : Integer := 0;
		out attribute nested : Integer;

		first start;
		then assign unset := 2;
		then loop action step {
			assign n := n + 1;
			then assign passes := passes * 10 + count;
		} until n >= 3;
		then action inner {
			attribute above : Integer = size((1..5)->reject{in x; x <= n});
			attribute before : Integer := above;
			assign n := 4;
			then assign nested := before * 10 + above;
		}
		then done;
	}
}
