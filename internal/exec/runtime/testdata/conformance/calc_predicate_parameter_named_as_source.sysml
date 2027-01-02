// A calculation's result reads a bound feature inside `select` from its own source, which changed
// after the feature was stated and whose name the predicate's parameter shares.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;
	calc deriving {
		attribute n : Integer := 0;
		attribute v : Integer = n;
		loop action body {
			assign n := n + 1;
		} until n >= 3;
		return : Integer = size((1..5)->select { in n; n <= v });
	}
}
