package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	state Machine {
		attribute source : Integer := 1;
		attribute observed : Integer := 0;

		entry; then active;
		state active {
			attribute live : Integer = size((1..9)->select{in x; x <= source}) * 2;
			entry {
				assign source := 5;
				assign observed := live;
			}
		}
		state done;
		transition first active accept when observed > 0 then done;
	}
}
