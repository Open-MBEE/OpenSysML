// A calculation's loop reads a bound feature of its named body at its current value inside `exists`,
// after the feature's source changed.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	calc deriving {
		attribute n : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
		} until (1..5)->exists { in x; x == body.v and x >= 2 };
		return : Integer = n;
	}
}
