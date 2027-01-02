// A state's entry reads a bound feature of a named loop body at its current value inside `exists`,
// after the feature's source changed.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	state def Machine {
		attribute n : Integer := 0;

		entry action {
			loop action body {
				attribute v : Integer = n;
				assign n := n + 1;
			} until (1..5)->exists { in x; x == body.v and x >= 2 };
		}
		then done;
	}
}
