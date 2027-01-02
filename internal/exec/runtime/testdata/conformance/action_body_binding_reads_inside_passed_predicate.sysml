package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	calc def Count { in p; return : Integer = size((1..9)->select p); }
	calc def CountHeld { in p; attribute kept = (1..9)->select p; return : Integer = size(kept); }

	// A bound feature follows a write to a feature read by a predicate it passes to a calculation.
	action act {
		attribute n : Integer := 0;
		attribute count : Integer = Count({ in x : Integer; x <= n });
		attribute countHeld : Integer = CountHeld({ in x : Integer; x <= n });
		out attribute before : Integer := 0;
		out attribute after : Integer := 0;

		first start;
		then assign before := count * 10 + countHeld;
		then assign n := 3;
		then assign after := count * 10 + countHeld;
	}
}
