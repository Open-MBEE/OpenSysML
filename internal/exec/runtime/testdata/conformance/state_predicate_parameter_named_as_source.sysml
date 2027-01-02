// A state's entry reads a bound feature inside `select` from its own source, whose name the
// predicate's parameter shares.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;
	state def Machine {
		attribute n : Integer := 0;
		attribute k : Integer := 0;

		entry action {
			loop action body {
				attribute v : Integer = n;
				assign n := n + 1;
				then assign k := k * 10 + size((1..5)->select { in n; n <= v });
			} until n >= 4;
		}
		then done;
	}
}
