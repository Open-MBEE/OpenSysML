// In a calculation, a feature bound to a predicate follows its source, read through the name of
// the loop body holding it too, and a predicate passed to a calc reads a bound feature's own source.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	calc closing {
		attribute n : Integer := 0;
		attribute v : Integer = n;
		attribute below : Integer = size((1..9)->select { in x; x <= n });
		loop action body {
			attribute held : Boolean = (1..5)->exists { in x; x <= n and x == 3 };
			assign n := n + 1;
		} until body.held or n >= 7;
		return : Integer = n * 100 + below * 10 + Count({ in n : Integer; n <= v });
	}

	calc def Count { in p; return : Integer = size((1..9)->select p); }
}
