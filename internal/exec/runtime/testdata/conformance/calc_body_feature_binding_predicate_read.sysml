package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	calc def Recompute {
		in initial : Integer;
		attribute current : Integer := initial;
		attribute doubled : Integer = size((1..9)->select{in x; x <= current}) * 2;
		assign current := 6;
		return : Integer = doubled;
	}

	calc c : Recompute { in initial = 3; }
}
