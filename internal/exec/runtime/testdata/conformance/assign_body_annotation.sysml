package test {
	private import ScalarValues::*;

	// A body that only annotates the assignment leaves it the write it states.
	action def Counter {
		attribute number : Integer := 0;

		assign number := number + 1 {
			doc /* The first count. */
			rep language "ocl" /* number = number@pre + 1 */
		}
	}
}
