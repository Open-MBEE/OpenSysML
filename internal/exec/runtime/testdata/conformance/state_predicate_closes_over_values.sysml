// In a state, a feature bound to a predicate follows its source, and a predicate kept in a feature
// or passed to a calc reads what the machine and the state held where it was written.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;
	private import Base::*;

	calc def Count { in p; return : Integer = size((1..9)->select p); }

	state def Machine {
		attribute n : Integer := 0;
		attribute v : Integer = n;
		attribute held : Integer = size((1..9)->select { in x; x <= n });
		attribute kept : Anything[0..*] := null;
		attribute k : Integer := 0;
		attribute own : Integer := 0;

		entry; then running;
		state running {
			attribute w : Integer = n;
			entry action {
				first start;
				then assign n := 3;
				then assign kept := { in n : Integer; n <= w };
				then assign k := held * 10 + Count({ in n : Integer; n <= v });
				then assign n := 4;
				then assign k := k * 10 + held;
				then assign own := size((1..9)->select kept);
			}
		}
		transition first running then done;
	}
}
