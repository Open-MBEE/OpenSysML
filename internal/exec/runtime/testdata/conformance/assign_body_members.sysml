package test {
	private import ScalarValues::*;

	// The members an assignment's body declares are its own steps: they are
	// performed, and then the write is made, so it reads what they wrote.
	action counter {
		attribute number : Integer := 0;
		attribute other : Integer := 0;
		attribute third : Integer := 0;
		attribute fourth : Integer := 0;
		attribute fifth : Integer := 0;

		assign number := other + 1 {
			assign other := 2;
			action nested { assign third := 5; }
		}
		then action named assign fourth := fifth + 1 {
			assign fifth := number;
		}
	}
}
