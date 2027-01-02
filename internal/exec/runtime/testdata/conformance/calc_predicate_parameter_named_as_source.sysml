// A calculation reads a bound feature inside `select` from its own source, whose name the predicate's
// parameter shares.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;
	calc deriving {
		attribute n : Integer := 0;
		attribute k : Integer := 0;
		loop action body {
			attribute v : Integer = n;
			assign n := n + 1;
			assign k := k * 10 + size((1..5)->select { in n; n <= v });
		} until n >= 4;
		return : Integer = k;
	}
}
