// In a calculation, a feature bound to a predicate follows its source, and a predicate kept in a
// feature or passed to a calc reads what the body held where it was written.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	calc closing {
		attribute n : Integer := 0;
		attribute v : Integer = n;
		attribute held : Integer = size((1..9)->select { in x; x <= n });
		attribute kept := null;
		attribute k : Integer := 0;
		assign n := 3;
		assign kept := { in n : Integer; n <= v };
		assign k := held;
		assign n := 4;
		assign k := k * 10 + held;
		assign k := k * 10 + size((1..9)->select kept);
		return : Integer = k * 10 + Count({ in n : Integer; n <= v });
	}

	calc def Count { in p; return : Integer = size((1..9)->select p); }
}
