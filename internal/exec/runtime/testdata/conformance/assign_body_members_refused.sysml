package test {
	private import ScalarValues::*;

	// The members an assignment's body declares are not performed, so an
	// assignment that declares one is refused rather than run without it.
	action counter {
		attribute number : Integer = 0;
		attribute other : Integer = 0;

		assign number := 1 {
			assign other := 2;
		}
	}
}
