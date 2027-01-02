package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	// Each binding reads `n` only from inside a predicate body, so it must follow
	// the write to `n` as a binding that reads it directly does.
	action act {
		attribute n : Integer := 0;
		attribute selected : Integer = size((1..5)->select{in x; x <= n});
		attribute selectedDot : Integer = size((1..5).?{in x; x <= n});
		attribute rejected : Integer = size((1..5)->reject{in x; x <= n});
		attribute collected : Integer = size((1..5)->collect{in x; x + n}->select{in y; y > 5});
		attribute selectedOne : Integer = (1..5)->selectOne{in x; x >= n};
		attribute anyEqual : Boolean = (1..5)->exists{in x; x == n};
		attribute allAbove : Boolean = (1..5)->forAll{in x; x > n};
		attribute nearest : Integer = (1..5)->minimize{in x; (x - n) * (x - n)};
		attribute largest : Integer = (1..5)->maximize{in x; x * n};
		attribute reduced : Integer = (1..5)->reduce{in a; in b; a + b + n};
		attribute direct : Integer = n * 2;
		out attribute r : Integer;

		first start;
		then action write { assign n := 3; }
		then action read {
			assign r := selected + selectedDot + rejected + collected + selectedOne
				+ nearest + largest + reduced + direct;
		}
		then done;
	}
}
