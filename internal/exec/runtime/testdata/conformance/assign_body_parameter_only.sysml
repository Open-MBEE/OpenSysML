package test {
	private import ScalarValues::*;

	// The value of an assignment reads the parameters its body declares, whether or
	// not the body performs a step as well.
	action counter {
		attribute a : Integer := 0;
		attribute b : Integer := 0;
		attribute c : Integer := 0;
		attribute d : Integer := 0;
		attribute loc : Integer := 3;
		action named assign a := p + 1 { in p : Integer = 5; }
		then action defaulted assign b := p + 1 { in p : Integer default loc; }
		then action stepped assign c := p + d { in p : Integer = 5; assign d := 2; }
	}
}
